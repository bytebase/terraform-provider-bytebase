package provider

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/type/expr"

	v1pb "buf.build/gen/go/bytebase/bytebase/protocolbuffers/go/v1"

	"github.com/bytebase/terraform-provider-bytebase/api"
	"github.com/bytebase/terraform-provider-bytebase/provider/internal"
)

func resourcePolicy() *schema.Resource {
	return &schema.Resource{
		Description:   "The policy resource.",
		CreateContext: resourcePolicyCreate,
		ReadContext:   resourcePolicyRead,
		UpdateContext: resourcePolicyUpdate,
		DeleteContext: resourcePolicyDelete,
		CustomizeDiff: customizePolicyDiff,
		Importer: &schema.ResourceImporter{
			StateContext: func(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
				parent, policyType, err := internal.GetPolicyParentAndType(d.Id())
				if err != nil {
					return nil, err
				}
				if err := d.Set("parent", parent); err != nil {
					return nil, err
				}
				if err := d.Set("type", policyType.String()); err != nil {
					return nil, err
				}
				return []*schema.ResourceData{d}, nil
			},
		},
		Schema: map[string]*schema.Schema{
			"parent": {
				Type:     schema.TypeString,
				Optional: true,
				Computed: true,
				ValidateDiagFunc: internal.ResourceNameValidation(
					// allow empty to default to workspace
					"^$",
					// workspace policy
					fmt.Sprintf("^%s%s$", internal.WorkspaceNamePrefix, internal.ResourceIDPattern),
					// environment policy
					fmt.Sprintf("^%s%s$", internal.EnvironmentNamePrefix, internal.ResourceIDPattern),
					// instance policy
					fmt.Sprintf("^%s%s$", internal.InstanceNamePrefix, internal.ResourceIDPattern),
					// project policy
					fmt.Sprintf("^%s%s$", internal.ProjectNamePrefix, internal.ResourceIDPattern),
					// database policy
					fmt.Sprintf(`^%s%s/%s\S+$`, internal.InstanceNamePrefix, internal.ResourceIDPattern, internal.DatabaseIDPrefix),
				),
				Description: "The policy parent name for the policy, support workspaces/{workspace id}, projects/{resource id}, environments/{resource id}, instances/{resource id}, or instances/{resource id}/databases/{database name}. Defaults to the workspace if not specified.",
			},
			"type": {
				Type:         schema.TypeString,
				Required:     true,
				ValidateFunc: validation.StringInSlice(supportedPolicyTypes(), false),
				Description:  "The policy type.",
			},
			"name": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The policy full name",
			},
			"enforce": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     true,
				Description: "Decide if the policy is enforced.",
			},
			"inherit_from_parent": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Decide if the policy should inherit from the parent.",
			},
			"masking_exemption_policy": getMaskingExemptionPolicySchema(false),
			"global_masking_policy":    getGlobalMaskingPolicySchema(false),
			"rollout_policy":           getRolloutPolicySchema(false),
			"query_data_policy":        getDataQueryPolicySchema(false),
			"review_rule_policy":       getReviewRulePolicySchema(false),
			"review_ai_policy":         getReviewAIPolicySchema(false),
		},
	}
}

func resourcePolicyRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(api.Client)
	policyName := d.Id()

	// Self-heal legacy dirty state where the id was written with an empty parent
	// (e.g. "/policies/MASKING_RULE") because c.GetWorkspaceName() was empty at create time.
	if strings.HasPrefix(policyName, "/"+internal.PolicyNamePrefix) {
		policyName = c.GetWorkspaceName() + policyName
		d.SetId(policyName)
	}

	policy, err := c.GetPolicy(ctx, policyName)
	if err != nil {
		// Check if the resource was deleted outside of Terraform
		if internal.IsNotFoundError(err) {
			tflog.Warn(ctx, fmt.Sprintf("Resource %s not found, removing from state", policyName))
			// Remove from state to trigger recreation on next apply
			d.SetId("")
			return nil
		}
		return diag.FromErr(err)
	}

	return setPolicyMessage(d, policy, false)
}

func resourcePolicyDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(api.Client)
	return internal.ResourceDelete(ctx, d, c.DeletePolicy)
}

func resourcePolicyCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(api.Client)

	parent := internal.ResolveWorkspaceParent(d.Get("parent").(string), c.GetWorkspaceName())
	if err := d.Set("parent", parent); err != nil {
		return diag.Errorf("cannot set parent: %s", err.Error())
	}
	policyName := fmt.Sprintf("%s/%s%s", parent, internal.PolicyNamePrefix, d.Get("type").(string))

	_, policyType, err := internal.GetPolicyParentAndType(policyName)
	if err != nil {
		return diag.FromErr(err)
	}
	if err := validateReviewPolicyParent(policyType, parent); err != nil {
		return diag.FromErr(err)
	}
	if err := validateReviewPolicyBlocks(policyType, func(field string) bool {
		return len(d.Get(field).([]interface{})) > 0
	}); err != nil {
		return diag.FromErr(err)
	}

	patch := &v1pb.Policy{
		Name:              policyName,
		InheritFromParent: d.Get("inherit_from_parent").(bool),
		Enforce:           d.Get("enforce").(bool),
		Type:              policyType,
	}
	updateMasks := []string{}

	switch policyType {
	case v1pb.PolicyType_MASKING_EXEMPTION:
		maskingExemptionPolicy, err := convertToMaskingExemptionPolicy(d)
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_MaskingExemptionPolicy{
			MaskingExemptionPolicy: maskingExemptionPolicy,
		}
		updateMasks = append(updateMasks, "masking_exemption_policy")
	case v1pb.PolicyType_MASKING_RULE:
		maskingRulePolicy, err := expandMaskingRulePolicy(nil, d.Get("global_masking_policy"))
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_MaskingRulePolicy{
			MaskingRulePolicy: maskingRulePolicy,
		}
		updateMasks = append(updateMasks, "masking_rule_policy")
	case v1pb.PolicyType_ROLLOUT_POLICY:
		if !strings.HasPrefix(policyName, internal.EnvironmentNamePrefix) {
			return diag.Errorf("policy %v only support environment resource", policyName)
		}
		rolloutPolicy, err := convertToRolloutPolicy(d)
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_RolloutPolicy{
			RolloutPolicy: rolloutPolicy,
		}
		updateMasks = append(updateMasks, "rollout_policy")
	case v1pb.PolicyType_DATA_QUERY:
		if !strings.HasPrefix(parent, internal.WorkspaceNamePrefix) && !strings.HasPrefix(policyName, internal.ProjectNamePrefix) {
			return diag.Errorf("policy %v only support workspace or project resource", policyName)
		}
		queryDataPolicy, err := convertToQueryDataPolicy(ctx, c, d, policyName)
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_QueryDataPolicy{
			QueryDataPolicy: queryDataPolicy,
		}
		updateMasks = append(updateMasks, "query_data_policy")
	case v1pb.PolicyType_REVIEW_RULE:
		reviewRulePolicy, err := convertToReviewRulePolicy(d)
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_ReviewRulePolicy{ReviewRulePolicy: reviewRulePolicy}
		updateMasks = append(updateMasks, "review_rule_policy")
	case v1pb.PolicyType_REVIEW_AI:
		reviewAIPolicy, err := expandReviewAIPolicy(d.Get("review_ai_policy"))
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_ReviewAiPolicy{ReviewAiPolicy: reviewAIPolicy}
		updateMasks = append(updateMasks, "review_ai_policy")
	default:
		return diag.Errorf("unsupport policy type: %v", policyName)
	}

	rawConfig := d.GetRawConfig()
	if config := rawConfig.GetAttr("inherit_from_parent"); !config.IsNull() {
		updateMasks = append(updateMasks, "inherit_from_parent")
	}
	if config := rawConfig.GetAttr("enforce"); !config.IsNull() {
		updateMasks = append(updateMasks, "enforce")
	}

	var diags diag.Diagnostics
	p, err := c.UpsertPolicy(ctx, patch, updateMasks)
	if err != nil {
		diags = append(diags, diag.Diagnostic{
			Severity: diag.Error,
			Summary:  "Failed to upsert policy",
			Detail:   fmt.Sprintf("Upsert policy %s failed, error: %v", policyName, err),
		})
		return diags
	}

	d.SetId(p.Name)

	// The API forces enforce=true on creation. Set false in a separate update
	// when requested, retaining the created ID if the second operation fails.
	if policyType == v1pb.PolicyType_REVIEW_AI && !patch.GetEnforce() && p.GetEnforce() {
		if _, err := c.UpsertPolicy(ctx, &v1pb.Policy{Name: p.GetName(), Type: policyType, Enforce: false}, []string{"enforce"}); err != nil {
			return diag.FromErr(errors.Wrap(err, "AI review policy was created but could not be disabled"))
		}
	}

	diag := resourcePolicyRead(ctx, d, m)
	if diag != nil {
		diags = append(diags, diag...)
	}

	return diags
}

func resourcePolicyUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(api.Client)
	policyName := d.Id()

	parent, policyType, err := internal.GetPolicyParentAndType(policyName)
	if err != nil {
		return diag.FromErr(err)
	}
	if err := validateReviewPolicyParent(policyType, parent); err != nil {
		return diag.FromErr(err)
	}

	if d.HasChange("type") || d.HasChange("parent") {
		return diag.Errorf("cannot change policy type or parent")
	}
	if err := validateReviewPolicyBlocks(policyType, func(field string) bool {
		return len(d.Get(field).([]interface{})) > 0
	}); err != nil {
		return diag.FromErr(err)
	}

	patch := &v1pb.Policy{
		Name:              policyName,
		InheritFromParent: d.Get("inherit_from_parent").(bool),
		Enforce:           d.Get("enforce").(bool),
		Type:              policyType,
	}

	updateMasks := []string{}
	if d.HasChange("inherit_from_parent") {
		updateMasks = append(updateMasks, "inherit_from_parent")
	}
	if d.HasChange("enforce") {
		updateMasks = append(updateMasks, "enforce")
	}

	if d.HasChange("masking_exemption_policy") {
		updateMasks = append(updateMasks, "masking_exemption_policy")
		maskingExemptionPolicy, err := convertToMaskingExemptionPolicy(d)
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_MaskingExemptionPolicy{
			MaskingExemptionPolicy: maskingExemptionPolicy,
		}
	}
	if d.HasChange("global_masking_policy") {
		updateMasks = append(updateMasks, "masking_rule_policy")
		maskingRulePolicy, err := expandMaskingRulePolicy(d.GetChange("global_masking_policy"))
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_MaskingRulePolicy{
			MaskingRulePolicy: maskingRulePolicy,
		}
	}
	if d.HasChange("rollout_policy") {
		updateMasks = append(updateMasks, "rollout_policy")
		rolloutPolicy, err := convertToRolloutPolicy(d)
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_RolloutPolicy{
			RolloutPolicy: rolloutPolicy,
		}
	}
	if d.HasChange("query_data_policy") {
		updateMasks = append(updateMasks, "query_data_policy")
		queryDataPolicy, err := convertToQueryDataPolicy(ctx, c, d, policyName)
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_QueryDataPolicy{
			QueryDataPolicy: queryDataPolicy,
		}
	}
	if d.HasChange("review_rule_policy") {
		updateMasks = append(updateMasks, "review_rule_policy")
		reviewRulePolicy, err := convertToReviewRulePolicy(d)
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_ReviewRulePolicy{ReviewRulePolicy: reviewRulePolicy}
	}
	if d.HasChange("review_ai_policy") {
		reviewAIPolicy, err := expandReviewAIPolicy(d.Get("review_ai_policy"))
		if err != nil {
			return diag.FromErr(err)
		}
		patch.Policy = &v1pb.Policy_ReviewAiPolicy{ReviewAiPolicy: reviewAIPolicy}
		updateMasks = append(updateMasks, "review_ai_policy")
	}

	var diags diag.Diagnostics
	if len(updateMasks) > 0 {
		if _, err := c.UpsertPolicy(ctx, patch, updateMasks); err != nil {
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Error,
				Summary:  "Failed to upsert policy",
				Detail:   fmt.Sprintf("Upsert policy %s failed, error: %v", policyName, err),
			})
			return diags
		}
	}

	diag := resourcePolicyRead(ctx, d, m)
	if diag != nil {
		diags = append(diags, diag...)
	}

	return diags
}

func maskingRules(value any) []any {
	blocks, _ := value.([]any)
	if len(blocks) != 1 {
		return nil
	}
	block, _ := blocks[0].(map[string]any)
	rules, _ := block["rules"].([]any)
	return rules
}

// Allow fallback IDs to change only when resolving duplicates in an otherwise
// identical ordered list. An ID-only repair cannot introduce a new fallback.
func isDuplicateIDRepair(previous, next []any) bool {
	if len(previous) != len(next) {
		return false
	}
	counts := make(map[string]int)
	for _, item := range previous {
		counts[item.(map[string]any)["id"].(string)]++
	}
	renamed := false
	for i, item := range previous {
		old := item.(map[string]any)
		rule := next[i].(map[string]any)
		if old["id"] != rule["id"] {
			if counts[old["id"].(string)] < 2 || counts[rule["id"].(string)] != 0 {
				return false
			}
			old = maps.Clone(old)
			old["id"] = rule["id"]
			renamed = true
		}
		if !reflect.DeepEqual(old, rule) {
			return false
		}
	}
	return renamed
}

func expandMaskingRulePolicy(previous, value any) (*v1pb.MaskingRulePolicy, error) {
	ruleList := maskingRules(value)
	if ruleList == nil {
		return nil, errors.New("invalid global_masking_policy")
	}
	// Older policies could repeat IDs. A later duplicate must not hide an
	// earlier fallback or empty range when the other rules are renamed.
	fallbacks := make(map[string]bool)
	emptyRanges := make(map[string]bool)
	previousRules := maskingRules(previous)
	repair := isDuplicateIDRepair(previousRules, ruleList)
	for _, item := range previousRules {
		rule := item.(map[string]any)
		id := rule["id"].(string)
		algorithm, err := expandMaskingAlgorithm(rule["algorithm"])
		if err != nil {
			continue
		}
		if semanticType, _ := rule["semantic_type"].(string); semanticType == "" && algorithm == nil {
			fallbacks[id] = true
		}
		if emptyRangeMask(algorithm) {
			emptyRanges[id] = true
		}
	}

	policy := &v1pb.MaskingRulePolicy{}
	seen := map[string]bool{}

	for _, rule := range ruleList {
		rawRule := rule.(map[string]interface{})
		id := rawRule["id"].(string)
		if seen[id] {
			return nil, errors.Errorf("duplicate masking rule id %q", id)
		}
		seen[id] = true
		algorithm, err := expandMaskingAlgorithm(rawRule["algorithm"])
		if err != nil {
			return nil, errors.Wrapf(err, "masking rule %q", id)
		}
		semanticType, _ := rawRule["semantic_type"].(string)
		if err := validateMaskingAction(semanticType); err != nil {
			return nil, errors.Wrapf(err, "masking rule %q", id)
		}
		if (semanticType != "" && algorithm != nil) || (semanticType == "" && algorithm == nil && !fallbacks[id] && !repair) {
			return nil, errors.Errorf("masking rule %q must set exactly one of semantic_type or algorithm", id)
		}
		if emptyRangeMask(algorithm) && !emptyRanges[id] {
			return nil, errors.Errorf("masking rule %q: range_mask requires at least one slice", id)
		}
		title := rawRule["title"].(string)
		policy.Rules = append(policy.Rules, &v1pb.MaskingRulePolicy_MaskingRule{
			Id:           id,
			SemanticType: semanticType,
			Algorithm:    algorithm,
			Condition: &expr.Expr{
				Title:      title,
				Expression: rawRule["condition"].(string),
			},
		})
	}

	return policy, nil
}

func convertToV1Exemptions(rawSchema interface{}) ([]*v1pb.MaskingExemptionPolicy_Exemption, error) {
	rawExemption := rawSchema.(map[string]interface{})

	expressions := []string{}
	rawExpression := rawExemption["raw_expression"].(string)

	if rawExpression != "" {
		expressions = append(expressions, rawExpression)
	} else {
		databaseFullName := rawExemption["database"].(string)
		if databaseFullName != "" {
			instanceID, databaseName, err := internal.GetInstanceDatabaseID(databaseFullName)
			if err != nil {
				return nil, errors.Wrapf(err, "invalid database full name: %v", databaseFullName)
			}
			expressions = append(
				expressions,
				fmt.Sprintf(`resource.instance_id == "%s"`, instanceID),
				fmt.Sprintf(`resource.database_name == "%s"`, databaseName),
			)

			if schema, ok := rawExemption["schema"].(string); ok && schema != "" {
				expressions = append(expressions, fmt.Sprintf(`resource.schema_name == "%s"`, schema))
			}
			if table, ok := rawExemption["table"].(string); ok && table != "" {
				expressions = append(expressions, fmt.Sprintf(`resource.table_name == "%s"`, table))
			}

			if rawColumns, ok := rawExemption["columns"].(*schema.Set); ok && rawColumns.Len() > 0 {
				columnNames := []string{}
				for _, column := range rawColumns.List() {
					columnNames = append(columnNames, fmt.Sprintf(`"%s"`, column.(string)))
				}
				expressions = append(expressions, fmt.Sprintf(`resource.column_name in [%s]`, strings.Join(columnNames, ", ")))
			}
		}

		if expire, ok := rawExemption["expire_timestamp"].(string); ok && expire != "" {
			formattedTime, err := time.Parse(time.RFC3339, expire)
			if err != nil {
				return nil, errors.Wrapf(err, "invalid time: %v", expire)
			}
			expressions = append(expressions, fmt.Sprintf(`%s < timestamp("%s")`, internal.CELAttributeRequestTime, formattedTime.Format(time.RFC3339)))
		}
	}

	reason := rawExemption["reason"].(string)

	rawMembers, ok := rawExemption["members"].(*schema.Set)
	if !ok || rawMembers.Len() == 0 {
		return nil, errors.Errorf("invalid members in masking_exemption_policy.exemptions")
	}

	// Note: The "actions" field is deprecated in the new API and is ignored.
	// The new API doesn't support per-member actions.

	members := []string{}
	for _, rawMember := range rawMembers.List() {
		member := rawMember.(string)
		members = append(members, member)
	}

	exemption := &v1pb.MaskingExemptionPolicy_Exemption{
		Members: members,
		Condition: &expr.Expr{
			Title:      reason,
			Expression: strings.Join(expressions, " && "),
		},
	}

	return []*v1pb.MaskingExemptionPolicy_Exemption{exemption}, nil
}

func convertToMaskingExemptionPolicy(d *schema.ResourceData) (*v1pb.MaskingExemptionPolicy, error) {
	rawList, ok := d.Get("masking_exemption_policy").([]interface{})
	if !ok || len(rawList) != 1 {
		return nil, errors.Errorf("invalid masking_exemption_policy")
	}

	raw := rawList[0].(map[string]interface{})
	exemptionList, ok := raw["exemptions"].(*schema.Set)
	if !ok {
		return nil, errors.Errorf("invalid exemptions")
	}

	policy := &v1pb.MaskingExemptionPolicy{}

	for _, raw := range exemptionList.List() {
		exemptions, err := convertToV1Exemptions(raw)
		if err != nil {
			return nil, err
		}
		policy.Exemptions = append(policy.Exemptions, exemptions...)
	}
	return policy, nil
}

func convertToRolloutPolicy(d *schema.ResourceData) (*v1pb.RolloutPolicy, error) {
	rawList, ok := d.Get("rollout_policy").([]interface{})
	if !ok || len(rawList) != 1 {
		return nil, errors.Errorf("invalid rollout_policy")
	}

	raw := rawList[0].(map[string]interface{})
	policy := &v1pb.RolloutPolicy{
		Automatic: raw["automatic"].(bool),
	}

	roles, ok := raw["roles"].(*schema.Set)
	if !ok {
		return policy, nil
	}

	for _, rawRole := range roles.List() {
		role := rawRole.(string)
		policy.Roles = append(policy.Roles, role)
	}

	return policy, nil
}

func convertToQueryDataPolicy(ctx context.Context, c api.Client, d *schema.ResourceData, policyName string) (*v1pb.QueryDataPolicy, error) {
	rawList, ok := d.Get("query_data_policy").([]interface{})
	if !ok || len(rawList) != 1 {
		return nil, errors.Errorf("invalid query_data_policy")
	}

	raw := rawList[0].(map[string]interface{})
	if raw["disable_export"].(bool) {
		return nil, errors.New("disable_export=true is no longer supported. Remove it and manage export authorization with bb.sql.export; use disable_download to hide Download in the SQL Editor")
	}
	policy := &v1pb.QueryDataPolicy{
		DisableDownload:      raw["disable_download"].(bool),
		DisableCopyData:      raw["disable_copy_data"].(bool),
		MaximumResultRows:    int32(raw["maximum_result_rows"].(int)),
		AllowAdminDataSource: raw["allow_admin_data_source"].(bool),
	}
	if config := d.GetRawConfig(); config.IsKnown() && !config.IsNull() {
		if block, ok := singleBlock(config, "query_data_policy"); ok {
			if value := block.GetAttr("disable_download"); value.IsKnown() && !value.IsNull() {
				return policy, nil
			}
		}
	}
	// A query_data_policy write replaces the whole payload, including flags
	// introduced by the server migration or changed since the last refresh.
	current, err := c.GetPolicy(ctx, policyName)
	if err != nil {
		if connect.CodeOf(err) != connect.CodeNotFound {
			return nil, errors.Wrap(err, "cannot preserve the existing disable_download value")
		}
		return policy, nil
	}
	policy.DisableDownload = current.GetQueryDataPolicy().GetDisableDownload()
	return policy, nil
}
