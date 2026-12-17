package provider

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	v1pb "buf.build/gen/go/bytebase/bytebase/protocolbuffers/go/v1"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/terraform-provider-bytebase/api"
)

func TestMaskingRoundTrip(t *testing.T) {
	for name, alg := range map[string]*v1pb.Algorithm{
		"full": {Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "***"}}},
		"range": {Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{Slices: []*v1pb.Algorithm_RangeMask_Slice{
			{Start: 0, End: 2, Substitution: "*"}, {Start: 3, End: 4, Substitution: "#"},
		}}}},
		"inner": {Mask: &v1pb.Algorithm_InnerOuterMask_{InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
			Type: v1pb.Algorithm_InnerOuterMask_INNER, PrefixLen: 1, SuffixLen: 4, Substitution: "*",
		}}},
		"md5":    {Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: "test"}}},
		"sha256": {Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
	} {
		t.Run(name, func(t *testing.T) {
			policy := &v1pb.MaskingRulePolicy{Rules: []*v1pb.MaskingRulePolicy_MaskingRule{
				{Id: "legacy", Condition: &expr.Expr{Title: "Legacy", Expression: `resource.environment_id == "dev"`}, SemanticType: "bb.default-partial"},
				{Id: "direct", Condition: &expr.Expr{Title: "Direct", Expression: "true"}, Algorithm: alg},
			}}
			setting := &v1pb.SemanticTypeSetting{Types: []*v1pb.SemanticTypeSetting_SemanticType{{Id: "custom", Title: "Custom", Algorithm: alg}}}
			for _, dataSource := range []bool{false, true} {
				// Redacted MD5 data sources are not write payloads. Their
				// actual outputs are checked by TestMaskingDataSourceSaltSensitivity.
				if dataSource && alg.GetMd5Mask() != nil {
					continue
				}
				policyResource, settingResource := resourcePolicy(), resourceSetting()
				if dataSource {
					policyResource, settingResource = dataSourcePolicy(), dataSourceSetting()
				}
				raw, err := flattenGlobalMaskingPolicy(policy, dataSource)
				if err != nil {
					t.Fatal(err)
				}
				d := schema.TestResourceDataRaw(t, policyResource.Schema, nil)
				if err := d.Set("global_masking_policy", raw); err != nil {
					t.Fatal(err)
				}
				got, err := expandMaskingRulePolicy(nil, d.Get("global_masking_policy"))
				if err != nil || !proto.Equal(got, policy) {
					t.Errorf("masking rules changed: %v, %v", got, err)
				}

				types, err := flattenSemanticTypesSetting(setting, dataSource)
				if err != nil {
					t.Fatal(err)
				}
				d = schema.TestResourceDataRaw(t, settingResource.Schema, nil)
				if err := d.Set("semantic_types", types); err != nil {
					t.Fatal(err)
				}
				gotSetting, err := convertToV1SemanticTypeSetting(d)
				if err != nil || !proto.Equal(gotSetting, setting) {
					t.Errorf("semantic type changed: %v, %v", gotSetting, err)
				}
			}
		})
	}
}

type maskingPolicyClient struct {
	api.Client
	policy  *v1pb.Policy
	setting *v1pb.Setting
}

func (*maskingPolicyClient) GetWorkspaceName() string { return "workspaces/test" }
func (c *maskingPolicyClient) GetPolicy(context.Context, string) (*v1pb.Policy, error) {
	return c.policy, nil
}
func (c *maskingPolicyClient) UpsertPolicy(_ context.Context, p *v1pb.Policy, _ []string) (*v1pb.Policy, error) {
	c.policy = p
	return p, nil
}

func (c *maskingPolicyClient) ListPolicies(context.Context, string) (*v1pb.ListPoliciesResponse, error) {
	return &v1pb.ListPoliciesResponse{Policies: []*v1pb.Policy{c.policy}}, nil
}

func (c *maskingPolicyClient) GetSetting(context.Context, string) (*v1pb.Setting, error) {
	return c.setting, nil
}

func (c *maskingPolicyClient) UpsertSetting(_ context.Context, s *v1pb.Setting, _ []string) (*v1pb.Setting, error) {
	c.setting = s
	return s, nil
}

func maskingSetting(types ...*v1pb.SemanticTypeSetting_SemanticType) *v1pb.Setting {
	return &v1pb.Setting{
		Name: "settings/SEMANTIC_TYPES",
		Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_SemanticType{
			SemanticType: &v1pb.SemanticTypeSetting{Types: types},
		}},
	}
}

func TestMaskingDataSourceSaltSensitivity(t *testing.T) {
	keyedIAMTerraform(t)
	md5 := &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: "test-only"}}}
	client := &maskingPolicyClient{
		policy: &v1pb.Policy{
			Name: "workspaces/test/policies/MASKING_RULE", Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: &v1pb.MaskingRulePolicy{
				Rules: []*v1pb.MaskingRulePolicy_MaskingRule{{Id: "hash", Condition: &expr.Expr{Expression: "true"}, Algorithm: md5}},
			}},
		},
		setting: maskingSetting(&v1pb.SemanticTypeSetting_SemanticType{Id: "custom", Title: "Custom", Algorithm: md5}),
	}
	const config = `
data "bytebase_policy" "test" { type = "MASKING_RULE" }
data "bytebase_policy_list" "test" {}
data "bytebase_setting" "test" { name = "settings/SEMANTIC_TYPES" }
output "salts" {
  value = {
    policy = data.bytebase_policy.test.global_masking_policy[0].rules[0].algorithm[0].md5_mask[0].salt
    policy_list = data.bytebase_policy_list.test.policies[0].global_masking_policy[0].rules[0].algorithm[0].md5_mask[0].salt
    setting = one(data.bytebase_setting.test.semantic_types).algorithm[0].md5_mask[0].salt
  }
}
output "type_id" { value = one(data.bytebase_setting.test.semantic_types).id }
`
	keyedIAMRun(t, keyedIAMTestCase{
		ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{{Config: config, Check: func(state *tfjson.State) error {
			if state.Values.Outputs["type_id"].Value != "custom" {
				return errors.New("semantic type ID was lost")
			}
			for name, salt := range state.Values.Outputs["salts"].Value.(map[string]any) {
				if salt != "" && salt != nil {
					return errors.Errorf("%s exposed an MD5 salt", name)
				}
			}
			raw, err := json.Marshal(state.Values)
			if err != nil {
				return err
			}
			if strings.Contains(string(raw), "test-only") {
				return errors.New("MD5 salt was persisted in data source state")
			}
			return nil
		}}},
	})
	if md5.GetMd5Mask().GetSalt() != "test-only" {
		t.Error("redaction mutated the API response")
	}
}

func TestMaskingManagedMD5TypeIDs(t *testing.T) {
	keyedIAMTerraform(t)
	const config = `
resource "bytebase_setting" "test" {
  name = "settings/SEMANTIC_TYPES"
  semantic_types {
    id = "customer"
    title = "Customer"
    algorithm {
      md5_mask { salt = "test-only" }
    }
  }
}
locals {
  type_ids = nonsensitive(toset([for t in bytebase_setting.test.semantic_types : t.id]))
}
output "type_id" { value = one(local.type_ids) }
resource "terraform_data" "per_type" {
  for_each = local.type_ids
  input = each.key
}
`
	client := &maskingPolicyClient{}
	const address = "bytebase_setting.test"
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress:          address,
		ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			{
				Config:      config + `output "salt" { value = one(bytebase_setting.test.semantic_types).algorithm[0].md5_mask[0].salt }`,
				ExpectError: regexp.MustCompile("Output refers to sensitive values"),
			},
			{Config: config, Check: func(state *tfjson.State) error {
				if id := state.Values.Outputs["type_id"]; id.Sensitive || id.Value != "customer" {
					return errors.New("expected only the public type ID")
				}
				return nil
			}},
			{Config: config, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "no-op"))},
		},
	})
	if client.setting.GetValue().GetSemanticType().Types[0].GetAlgorithm().GetMd5Mask().GetSalt() != "test-only" {
		t.Fatal("lost managed salt")
	}
}

func TestMaskingLegacyRangeTypes(t *testing.T) {
	keyedIAMTerraform(t)
	emptyRange := &v1pb.Algorithm{Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{}}}
	client := &maskingPolicyClient{setting: maskingSetting(
		&v1pb.SemanticTypeSetting_SemanticType{Id: "one", Title: "First", Algorithm: emptyRange},
		&v1pb.SemanticTypeSetting_SemanticType{Id: "two", Title: "Second", Algorithm: emptyRange},
	)}
	const data = `
data "bytebase_setting" "read" { name = "settings/SEMANTIC_TYPES" }
`
	const address = "bytebase_setting.test"
	const config = data + `
resource "bytebase_setting" "test" {
  name = "settings/SEMANTIC_TYPES"
  semantic_types {
    id = "one"
    title = "First"
    algorithm {
      range_mask {}
    }
  }
  semantic_types {
    id = "two"
    title = "Second"
    algorithm {
      range_mask {}
    }
  }
}
`
	step := func(hcl, action string) keyedIAMTestStep {
		return keyedIAMTestStep{Config: hcl, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, action))}
	}
	updated := strings.Replace(config, "Second", "Renamed", 1)
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress:          address,
		ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			{Config: data, Check: func(state *tfjson.State) error {
				types := state.Values.RootModule.Resources[0].AttributeValues["semantic_types"].([]any)
				if len(types) != 2 {
					return errors.Errorf("expected two distinct legacy semantic types, got %d", len(types))
				}
				return nil
			}},
			{Config: config, ResourceName: address, ImportState: true, ImportStateID: client.setting.Name},
			step(config, "no-op"),
			{Config: strings.Replace(config, `id = "one"`, `id = "new"`, 1), ExpectError: regexp.MustCompile("requires at least one slice")},
			step(updated, "update"), step(updated, "no-op"),
		},
	})
	types := client.setting.GetValue().GetSemanticType().GetTypes()
	if len(types) != 2 || types[0].Id == types[1].Id || !proto.Equal(types[0].Algorithm, emptyRange) || !proto.Equal(types[1].Algorithm, emptyRange) {
		t.Fatalf("lost legacy range types: %v", types)
	}
}

func TestMaskingImportedFallbackRule(t *testing.T) {
	keyedIAMTerraform(t)
	client := &maskingPolicyClient{}
	const address = "bytebase_policy.test"
	const config = `
resource "bytebase_policy" "test" {
  type = "MASKING_RULE"
  global_masking_policy {
    rules {
      id = "fallback"
      condition = "resource.environment_id == \"dev\""
    }
    rules {
      id = "other"
      condition = "true"
      semantic_type = "bb.default"
    }
  }
}
`
	step := func(hcl, action string) keyedIAMTestStep {
		return keyedIAMTestStep{Config: hcl, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, action))}
	}
	updated := strings.Replace(config, "bb.default", "bb.default-partial", 1)
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress:          address,
		ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			{Config: config, ExpectError: regexp.MustCompile("exactly one of")},
			step(strings.Replace(config, `id = "fallback"`, "id = \"fallback\"\n      semantic_type = \"bb.default\"", 1), "create"),
			{Config: config, ExpectError: regexp.MustCompile("exactly one of")},
			{
				Config: config, ResourceName: address, ImportState: true, ImportStateID: "workspaces/test/policies/MASKING_RULE",
				PreConfig: func() {
					client.policy.GetMaskingRulePolicy().Rules[0].SemanticType = "" //nolint:staticcheck // Simulate an imported legacy fallback rule.
				},
			},
			step(config, "no-op"),
			{Config: strings.Replace(config, "fallback", "different", 1), ExpectError: regexp.MustCompile("exactly one of")},
			step(updated, "update"), step(updated, "no-op"),
		},
	})
	rules := client.policy.GetMaskingRulePolicy().GetRules()
	if len(rules) != 2 || rules[0].Id != "fallback" || rules[0].Algorithm != nil || rules[0].GetSemanticType() != "" { //nolint:staticcheck // Check the legacy fallback.
		t.Fatalf("lost imported fallback: %v", rules)
	}
}

func TestMaskingTerraformPlan(t *testing.T) {
	keyedIAMTerraform(t)
	const address = "bytebase_policy.test"
	config := func(action string) string {
		return `
resource "bytebase_policy" "test" {
 type = "MASKING_RULE"
 global_masking_policy {
   rules {
     id = "legacy"
     condition = "resource.environment_id == \"dev\""
     semantic_type = "bb.default-partial"
   }
   rules {
     id = "second"
     condition = "true"
     ` + action + `
   }
 }
}
`
	}
	legacy := config(`semantic_type = "bb.default"`)
	const sha = `algorithm {
   sha256_mask {}
 }`
	step := func(hcl, action string) keyedIAMTestStep {
		return keyedIAMTestStep{Config: hcl, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, action))}
	}
	client := &maskingPolicyClient{}
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress:          address,
		ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			step(legacy, "create"), step(legacy, "no-op"),
			{Config: config(`semantic_type = "bb.email"`), ExpectError: regexp.MustCompile("bb.email.*tag")},
			{Config: config(`algorithm {
    inner_outer_mask {
      type = "OUTER"
      prefix_len = 4294967297
      suffix_len = 0
      substitution = "*"
    }
  }`), ExpectError: regexp.MustCompile("prefix_len.*2147483647")},
			step(config(sha), "update"), step(config(sha), "no-op"),
			{Config: strings.Replace(legacy, "second", "legacy", 1), ExpectError: regexp.MustCompile("duplicate masking rule id")},
			{Config: config(""), ExpectError: regexp.MustCompile("exactly one of")},
			{Config: config("semantic_type = \"bb.default\"\n" + sha), ExpectError: regexp.MustCompile("exactly one of")},
			{Config: config("algorithm {}"), ExpectError: regexp.MustCompile("exactly one")},
			{Config: config("algorithm {\n range_mask {}\n}"), ExpectError: regexp.MustCompile("requires at least one slice")},
			{Config: config(`algorithm {
    sha256_mask {}
    full_mask { substitution = "*" }
  }`), ExpectError: regexp.MustCompile("exactly one")},
		},
	})
	rules := client.policy.GetMaskingRulePolicy().GetRules()
	if len(rules) != 2 || rules[0].GetSemanticType() != "bb.default-partial" || rules[1].GetAlgorithm().GetSha256Mask() == nil { //nolint:staticcheck // Assert legacy rules survive a sibling update.
		t.Fatalf("unexpected rules: %v", rules)
	}
}

func TestMaskingReservedSemanticTypeIDs(t *testing.T) {
	for _, id := range []string{
		"bb.default", "bb.default-partial", "bb.email", "bb.phone", "bb.person_name",
		"bb.address", "bb.birth_date", "bb.national_id", "bb.credit_card",
		"bb.bank_account", "bb.ip_address", "bb.secret", "bb.sensitive",
	} {
		_, err := convertToV1SemanticType(map[string]any{"id": id, "title": "Old", "description": ""})
		if err == nil || !strings.Contains(err.Error(), id) {
			t.Errorf("expected reserved ID diagnostic for %q, got %v", id, err)
		}
	}
}

func TestMaskingTagOnlyActions(t *testing.T) {
	for _, id := range []string{
		"bb.email", "bb.phone", "bb.person_name", "bb.address", "bb.birth_date",
		"bb.national_id", "bb.credit_card", "bb.bank_account", "bb.ip_address", "bb.secret", "bb.sensitive",
		"bb.default", "bb.default-partial", "bb.custom-email",
	} {
		payload := []any{map[string]any{"rules": []any{map[string]any{
			"id": "test", "title": "Test", "semantic_type": id, "condition": "true",
		}}}}
		_, err := expandMaskingRulePolicy(nil, payload)
		wantError := id != "bb.default" && id != "bb.default-partial" && id != "bb.custom-email"
		if (err != nil) != wantError {
			t.Errorf("action %q: unexpected error result: %v", id, err)
		}
	}
}

func TestMaskingImportedTagOnlyAction(t *testing.T) {
	keyedIAMTerraform(t)
	const address = "bytebase_policy.test"
	const fixed = `
resource "bytebase_policy" "test" {
  type = "MASKING_RULE"
  global_masking_policy {
    rules {
      id = "email"
      condition = "true"
      semantic_type = "customer-email"
    }
  }
}
`
	client := &maskingPolicyClient{policy: &v1pb.Policy{
		Name: "workspaces/test/policies/MASKING_RULE", Type: v1pb.PolicyType_MASKING_RULE, Enforce: true,
		Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: &v1pb.MaskingRulePolicy{
			Rules: []*v1pb.MaskingRulePolicy_MaskingRule{
				{Id: "email", Condition: &expr.Expr{Expression: "true"}, SemanticType: "bb.email"},
			},
		}},
	}}
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress: address, ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			{Config: `data "bytebase_policy" "existing" { type = "MASKING_RULE" }`},
			{Config: fixed, ResourceName: address, ImportState: true, ImportStateID: client.policy.Name},
			// An unchanged action is still unsafe even when the type setting isn't managed here.
			{Config: strings.Replace(fixed, "customer-email", "bb.email", 1), ExpectError: regexp.MustCompile("bb.email.*tag")},
			{Config: fixed, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "update"))},
			{Config: fixed, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "no-op"))},
		},
	})
}

func TestMaskingAlgorithmIntegerBounds(t *testing.T) {
	for _, n := range []int{math.MinInt32, -1, 0, math.MaxInt32} {
		got, err := maskInt32(map[string]any{"start": n}, "start")
		if err != nil || int(got) != n {
			t.Errorf("start = %d: got %d, %v", n, got, err)
		}
	}
	if strconv.IntSize < 64 {
		t.Skip("overflow inputs require 64-bit int")
	}
	for _, field := range []string{"start", "end", "prefix_len", "suffix_len"} {
		for _, n := range []int64{math.MinInt32 - 1, math.MaxInt32 + 1, 4294967297} {
			var mask map[string]any
			if field == "start" || field == "end" {
				slice := map[string]any{"start": -4, "end": -1, "substitution": "*"}
				slice[field] = int(n)
				mask = map[string]any{"range_mask": []any{map[string]any{"slices": []any{slice}}}}
			} else {
				attrs := map[string]any{"type": "INNER", "prefix_len": 0, "suffix_len": 4, "substitution": "*"}
				attrs[field] = int(n)
				mask = map[string]any{"inner_outer_mask": []any{attrs}}
			}
			if _, err := expandMaskingAlgorithm([]any{mask}); err == nil || !strings.Contains(err.Error(), field) {
				t.Errorf("%s = %d: expected a bounds error, got %v", field, n, err)
			}
		}
	}
}

func TestMaskingSemanticTypeRangeBounds(t *testing.T) {
	keyedIAMTerraform(t)
	const config = `
resource "bytebase_setting" "test" {
  name = "settings/SEMANTIC_TYPES"
  semantic_types {
    id = "custom"
    title = "Custom"
    algorithm {
      range_mask {
        slices {
          start = -4
          end = -1
          substitution = "*"
        }
      }
    }
  }
}
`
	client := &maskingPolicyClient{}
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress:          "bytebase_setting.test",
		ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			{Config: strings.Replace(config, "-4", "-2147483649", 1), ExpectError: regexp.MustCompile("start.*2147483647")},
			{Config: config},
			{Config: config, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction("bytebase_setting.test", "no-op"))},
		},
	})
	slice := client.setting.GetValue().GetSemanticType().Types[0].Algorithm.GetRangeMask().Slices[0]
	if slice.Start != -4 || slice.End != -1 {
		t.Fatalf("negative range changed: %v", slice)
	}
}

func TestMaskingSemanticTypeCollision(t *testing.T) {
	keyedIAMTerraform(t)
	const address = "bytebase_setting.test"
	const config = `
resource "bytebase_setting" "test" {
  name = "settings/SEMANTIC_TYPES"
  semantic_types {
    id = "bb.email"
    title = "Email"
    algorithm {
      full_mask { substitution = "***" }
    }
  }
}
`
	client := &maskingPolicyClient{setting: maskingSetting(&v1pb.SemanticTypeSetting_SemanticType{
		Id: "bb.email", Title: "Email", Algorithm: &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "***"}}},
	})}
	renamed := strings.Replace(config, "bb.email", "bb.custom-email", 1)
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress: address, ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			{Config: `data "bytebase_setting" "existing" { name = "settings/SEMANTIC_TYPES" }`},
			{Config: renamed, ResourceName: address, ImportState: true, ImportStateID: client.setting.Name},
			{Config: config, ExpectError: regexp.MustCompile("bb.email.*reserved")},
			{Config: renamed, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "update"))},
			{Config: renamed, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "no-op"))},
		},
	})
	if got := client.setting.GetValue().GetSemanticType().Types[0]; got.Id != "bb.custom-email" || got.Algorithm.GetFullMask().GetSubstitution() != "***" {
		t.Fatalf("lost renamed custom type: %v", got)
	}
}

func TestMaskingLegacyEmptyAlgorithm(t *testing.T) {
	keyedIAMTerraform(t)
	const address = "bytebase_setting.test"
	const config = `
data "bytebase_setting" "read" { name = "settings/SEMANTIC_TYPES" }
output "no_algorithm" { value = length(one(data.bytebase_setting.read.semantic_types).algorithm) == 0 }
resource "bytebase_setting" "test" {
  name = "settings/SEMANTIC_TYPES"
  semantic_types {
    id = "custom"
    title = "Old"
  }
}
`
	client := &maskingPolicyClient{setting: maskingSetting(&v1pb.SemanticTypeSetting_SemanticType{
		Id: "custom", Title: "Old", Algorithm: &v1pb.Algorithm{},
	})}
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress: address, ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			{Config: `data "bytebase_setting" "existing" { name = "settings/SEMANTIC_TYPES" }`},
			{Config: config, ResourceName: address, ImportState: true, ImportStateID: client.setting.Name},
			{Config: config, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "no-op")), Check: func(state *tfjson.State) error {
				if empty, _ := state.Values.Outputs["no_algorithm"].Value.(bool); !empty {
					return errors.New("expected no algorithm in data source")
				}
				return nil
			}},
			{Config: strings.Replace(config, "Old", "New", 1)},
		},
	})
	if got := client.setting.GetValue().GetSemanticType().Types[0]; got.Title != "New" || got.Algorithm != nil {
		t.Fatalf("unexpected legacy type after update: %v", got)
	}
}

func TestMaskingUnknownAlgorithm(t *testing.T) {
	unknown := &v1pb.Algorithm{}
	unknown.ProtoReflect().SetUnknown([]byte{0xfa, 0x07, 0x00}) // Unknown length-delimited field 127.
	if _, err := flattenMaskingAlgorithm(unknown, false); err == nil {
		t.Fatal("unknown mask was silently discarded")
	}
}

func TestMaskingLegacyDuplicateIDs(t *testing.T) {
	keyedIAMTerraform(t)
	const address = "bytebase_policy.test"
	const fixed = `
resource "bytebase_policy" "test" {
  type = "MASKING_RULE"
  global_masking_policy {
    rules {
      id = "same"
      condition = "false"
    }
    rules {
      id = "unique"
      condition = "true"
      semantic_type = "bb.default"
    }
  }
}
`
	client := &maskingPolicyClient{policy: &v1pb.Policy{
		Name: "workspaces/test/policies/MASKING_RULE", Type: v1pb.PolicyType_MASKING_RULE, Enforce: true,
		Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: &v1pb.MaskingRulePolicy{
			Rules: []*v1pb.MaskingRulePolicy_MaskingRule{
				{Id: "same", Condition: &expr.Expr{Expression: "false"}},
				{Id: "same", Condition: &expr.Expr{Expression: "true"}, SemanticType: "bb.default"},
			},
		}},
	}}
	expected := proto.CloneOf(client.policy.GetMaskingRulePolicy())
	// Keep the fallback's original ID when disambiguating the second rule.
	expected.Rules[1].Id = "unique"
	config := strings.Replace(fixed, "unique", "same", 1)
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress: address, ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			{Config: `data "bytebase_policy" "existing" { type = "MASKING_RULE" }`},
			{Config: config, ResourceName: address, ImportState: true, ImportStateID: client.policy.Name},
			{Config: config, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "no-op"))},
			{Config: strings.Replace(config, "false", "true", 1), ExpectError: regexp.MustCompile("duplicate masking rule id")},
			{Config: fixed, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "update"))},
			{Config: fixed, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "no-op"))},
		},
	})
	if got := client.policy.GetMaskingRulePolicy(); !proto.Equal(got, expected) {
		t.Fatalf("renaming changed the ordered policy: %v", got)
	}
}

func TestMaskingDuplicateFallbackRename(t *testing.T) {
	keyedIAMTerraform(t)
	const address = "bytebase_policy.test"
	const fixed = `
resource "bytebase_policy" "test" {
  type = "MASKING_RULE"
  global_masking_policy {
    rules {
      id = "shared"
      condition = "resource.table_name == \"employee\""
    }
    rules {
      id = "renamed"
      condition = "resource.table_name == \"customers\""
    }
    rules {
      id = "other"
      condition = "true"
      semantic_type = "bb.default"
    }
  }
}
`
	client := &maskingPolicyClient{policy: &v1pb.Policy{
		Name: "workspaces/test/policies/MASKING_RULE", Type: v1pb.PolicyType_MASKING_RULE, Enforce: true,
		Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: &v1pb.MaskingRulePolicy{
			Rules: []*v1pb.MaskingRulePolicy_MaskingRule{
				{Id: "shared", Condition: &expr.Expr{Expression: `resource.table_name == "employee"`}},
				{Id: "shared", Condition: &expr.Expr{Expression: `resource.table_name == "customers"`}},
				{Id: "other", Condition: &expr.Expr{Expression: "true"}, SemanticType: "bb.default"},
			},
		}},
	}}
	expected := proto.CloneOf(client.policy.GetMaskingRulePolicy())
	expected.Rules[1].Id = "renamed"
	original := strings.Replace(fixed, "renamed", "shared", 1)
	invalid := regexp.MustCompile("exactly one of")
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress:          address,
		ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			{Config: `data "bytebase_policy" "existing" { type = "MASKING_RULE" }`},
			{Config: original, ResourceName: address, ImportState: true, ImportStateID: client.policy.Name},
			{Config: original, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "no-op"))},
			{Config: strings.Replace(fixed, "customers", "different", 1), ExpectError: invalid},
			{Config: strings.Replace(fixed, "bb.default", "bb.default-partial", 1), ExpectError: invalid},
			{Config: fixed, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "update"))},
			{Config: fixed, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "no-op"))},
			{Config: strings.Replace(fixed, "renamed", "different", 1), ExpectError: invalid},
		},
	})
	if got := client.policy.GetMaskingRulePolicy(); !proto.Equal(got, expected) {
		t.Fatalf("fallback rename changed ordered rules: %v", got)
	}
}

func TestMaskingExample(t *testing.T) {
	keyedIAMTerraform(t)
	raw, err := os.ReadFile("../examples/data_masking/main.tf")
	if err != nil {
		t.Fatal(err)
	}
	// The CLI harness supplies its own provider block.
	_, config, ok := strings.Cut(string(raw), `provider "bytebase" {}`)
	if !ok {
		t.Fatal("missing example provider block")
	}
	const address = "bytebase_policy.masking"
	client := &maskingPolicyClient{}
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress: address, ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			{Config: config},
			{Config: config, ResourceName: address, ImportState: true, ImportStateID: "workspaces/test/policies/MASKING_RULE"},
			{Config: config, ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(address, "no-op"))},
		},
	})
	rules := client.policy.GetMaskingRulePolicy().Rules
	ids := []string{"bb-default-email", "bb-default-phone", "bb-default-credit-card", "bb-default-bank-account", "bb-default-semantic-type"}
	if len(rules) != len(ids) {
		t.Fatalf("expected all five seeded rules, got %d", len(rules))
	}
	for i, id := range ids {
		if rules[i].Id != id {
			t.Errorf("rule %d: expected %s, got %s", i, id, rules[i].Id)
		}
	}
	if rules[0].GetAlgorithm().GetSha256Mask() == nil || rules[4].GetSemanticType() != "bb.default" { //nolint:staticcheck // Exercise the documented legacy action.
		t.Fatal("expected email hashing and a legacy full-mask fallback")
	}
	for _, rule := range rules[1:4] {
		mask := rule.GetAlgorithm().GetInnerOuterMask()
		if mask.GetType() != v1pb.Algorithm_InnerOuterMask_INNER || mask.GetPrefixLen() != 0 || mask.GetSuffixLen() != 4 {
			t.Errorf("expected %s to retain only the last four characters", rule.Id)
		}
	}
}
