package provider

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"google.golang.org/protobuf/proto"

	v1pb "buf.build/gen/go/bytebase/bytebase/protocolbuffers/go/v1"
)

func TestMCPSettingCapabilityValidation(t *testing.T) {
	r := resourceSetting()
	if r.Schema["mcp"] == nil {
		t.Fatal("mcp setting schema is missing")
	}
	field := r.Schema["mcp"].Elem.(*schema.Resource).Schema["capability"]
	if !field.Required {
		t.Fatal("mcp.capability must be explicitly configured")
	}
	for _, value := range []string{"DISABLED", "READ_ONLY", "READ_WRITE"} {
		if _, errs := field.ValidateFunc(value, "mcp.0.capability"); len(errs) != 0 {
			t.Fatalf("capability %q rejected: %v", value, errs)
		}
	}
	for _, value := range []string{"", "CAPABILITY_UNSPECIFIED", "METADATA_ONLY", "INVALID"} {
		if _, errs := field.ValidateFunc(value, "mcp.0.capability"); len(errs) == 0 {
			t.Fatalf("unsupported capability %q accepted", value)
		}
	}
	for _, r := range []*schema.Resource{r, dataSourceSetting()} {
		if diags := r.Schema["name"].ValidateDiagFunc("settings/MCP", nil); diags.HasError() {
			t.Fatalf("settings/MCP name rejected: %v", diags)
		}
	}
}

func TestMCPSettingRequiresBlock(t *testing.T) {
	r := resourceSetting()
	raw := map[string]interface{}{"name": "settings/MCP"}
	config := terraform.NewResourceConfigRaw(raw)
	value, err := schema.JSONMapToStateValue(raw, r.CoreConfigSchema())
	if err != nil {
		t.Fatal(err)
	}
	config.CtyValue = value
	if _, err := r.Diff(context.Background(), &terraform.InstanceState{RawConfig: value}, config, nil); err == nil {
		t.Fatal("settings/MCP accepted without mcp block")
	}
}

func TestMCPSettingLifecycle(t *testing.T) {
	var state *terraform.InstanceState
	for _, tc := range []struct {
		capability string
		want       v1pb.MCPSetting_Capability
	}{
		{capability: "READ_WRITE", want: v1pb.MCPSetting_READ_WRITE},
		{capability: "READ_ONLY", want: v1pb.MCPSetting_READ_ONLY},
		{capability: "DISABLED", want: v1pb.MCPSetting_DISABLED},
	} {
		client := &settingTestClient{response: mcpSettingResponse(tc.want)}
		raw := map[string]interface{}{
			"name": "settings/MCP",
			"mcp":  []interface{}{map[string]interface{}{"capability": tc.capability}},
		}
		state = applySettingTestConfig(t, raw, state, client)
		if got := client.patch.GetValue().GetMcp(); got == nil || got.GetCapability() != tc.want {
			t.Fatalf("MCP patch = %v, want %s", got, tc.capability)
		}
		if !reflect.DeepEqual(client.masks, []string{"value.mcp.capability"}) {
			t.Fatalf("MCP masks = %v, want capability-only mask", client.masks)
		}
		if got := state.Attributes["mcp.0.capability"]; got != tc.capability {
			t.Fatalf("MCP capability state = %q, want %q", got, tc.capability)
		}
		if diff := settingTestDiff(t, raw, state); diff != nil && !diff.Empty() {
			t.Fatalf("MCP read causes perpetual diff: %#v", diff.Attributes)
		}
	}
}

func TestMCPSettingRead(t *testing.T) {
	for _, r := range []*schema.Resource{resourceSetting(), dataSourceSetting()} {
		d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{"name": "settings/MCP"})
		d.SetId("settings/MCP")
		client := &settingTestClient{response: mcpSettingResponse(v1pb.MCPSetting_READ_ONLY)}
		if diags := r.ReadContext(context.Background(), d, client); diags.HasError() {
			t.Fatalf("read MCP setting: %v", diags)
		}
		if got := d.Get("mcp.0.capability"); got != "READ_ONLY" {
			t.Fatalf("MCP capability = %v, want READ_ONLY", got)
		}
	}
}

func TestMCPSettingDestroyDisables(t *testing.T) {
	state := &terraform.InstanceState{ID: "settings/MCP", Attributes: map[string]string{
		"name": "settings/MCP", "mcp.#": "1", "mcp.0.capability": "READ_WRITE",
	}}
	client := &settingTestClient{response: mcpSettingResponse(v1pb.MCPSetting_READ_WRITE)}
	updated, diags := resourceSetting().Apply(context.Background(), state, &terraform.InstanceDiff{Destroy: true}, client)
	if diags.HasError() {
		t.Fatalf("destroy MCP setting: %v", diags)
	}
	if updated != nil {
		t.Fatalf("destroy retained Terraform state: %v", updated)
	}
	if got := client.patch.GetValue().GetMcp(); got == nil || got.GetCapability() != v1pb.MCPSetting_DISABLED {
		t.Fatalf("destroy MCP patch = %v, want DISABLED", got)
	}
	if !reflect.DeepEqual(client.masks, []string{"value.mcp.capability"}) {
		t.Fatalf("destroy MCP masks = %v, want capability-only mask", client.masks)
	}
}

func TestMCPSettingProjectScope(t *testing.T) {
	config := func(attrs map[string]interface{}) map[string]interface{} {
		attrs["capability"] = "READ_ONLY"
		return map[string]interface{}{"name": "settings/MCP", "mcp": []interface{}{attrs}}
	}
	var state *terraform.InstanceState
	for _, tc := range []struct {
		name  string
		attrs map[string]interface{}
		saved *v1pb.MCPSetting
		patch *v1pb.MCPSetting
		masks []string
	}{
		{
			name:  "selected",
			attrs: map[string]interface{}{"project_scope": "SELECTED_PROJECTS", "allowed_projects": []interface{}{"projects/a", "projects/b"}},
			saved: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/b", "projects/a"}},
			patch: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/a", "projects/b"}},
			masks: []string{"value.mcp.capability", "value.mcp.project_scope", "value.mcp.allowed_projects"},
		},
		{
			name:  "one removed",
			attrs: map[string]interface{}{"project_scope": "SELECTED_PROJECTS", "allowed_projects": []interface{}{"projects/a"}},
			saved: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/a"}},
			patch: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/a"}},
			masks: []string{"value.mcp.capability", "value.mcp.project_scope", "value.mcp.allowed_projects"},
		},
		{
			name:  "all",
			attrs: map[string]interface{}{"project_scope": "ALL_PROJECTS"},
			saved: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_ALL_PROJECTS},
			patch: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_ALL_PROJECTS},
			masks: []string{"value.mcp.capability", "value.mcp.project_scope"},
		},
	} {
		raw := config(tc.attrs)
		tc.saved.Capability = v1pb.MCPSetting_READ_ONLY
		tc.patch.Capability = v1pb.MCPSetting_READ_ONLY
		client := &settingTestClient{response: mcpSettingResponse(v1pb.MCPSetting_READ_ONLY)}
		client.response.GetValue().Value = &v1pb.SettingValue_Mcp{Mcp: tc.saved}
		state = applySettingTestConfig(t, raw, state, client)
		if got := client.patch.GetValue().GetMcp(); !proto.Equal(got, tc.patch) {
			t.Fatalf("%s: patch = %v, want %v", tc.name, got, tc.patch)
		}
		if !reflect.DeepEqual(client.masks, tc.masks) {
			t.Fatalf("%s: masks = %v, want %v", tc.name, client.masks, tc.masks)
		}
		if diff := settingTestDiff(t, raw, state); diff != nil && !diff.Empty() {
			t.Fatalf("%s: perpetual diff: %#v", tc.name, diff.Attributes)
		}
	}
}

func TestMCPSettingPreservesUnmanagedProjectScope(t *testing.T) {
	raw := map[string]interface{}{"name": "settings/MCP", "mcp": []interface{}{map[string]interface{}{"capability": "READ_ONLY"}}}
	client := &settingTestClient{response: &v1pb.Setting{
		Name: "settings/MCP",
		Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: &v1pb.MCPSetting{
			Capability: v1pb.MCPSetting_READ_ONLY, ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/a"},
		}}},
	}}
	state := applySettingTestConfig(t, raw, nil, client)
	if !reflect.DeepEqual(client.masks, []string{"value.mcp.capability"}) {
		t.Fatalf("masks = %v, want capability only", client.masks)
	}
	if got := state.Attributes["mcp.0.project_scope"]; got != "SELECTED_PROJECTS" {
		t.Fatalf("project scope state = %q", got)
	}
	if diff := settingTestDiff(t, raw, state); diff != nil && !diff.Empty() {
		t.Fatalf("a scope set outside Terraform causes a diff: %#v", diff.Attributes)
	}
}

func TestMCPSettingProjectScopeValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		scope   string
		project string
		wantErr string
	}{
		{name: "neither"},
		{name: "all", scope: `project_scope = "ALL_PROJECTS"`},
		{name: "all with empty list", scope: `project_scope = "ALL_PROJECTS"`, project: `allowed_projects = []`},
		{name: "selected", scope: `project_scope = "SELECTED_PROJECTS"`, project: `allowed_projects = ["projects/a"]`},
		{name: "selected project created in the same apply", scope: `project_scope = "SELECTED_PROJECTS"`, project: `allowed_projects = [bytebase_project.new.name]`},
		{name: "selected without list", scope: `project_scope = "SELECTED_PROJECTS"`, wantErr: "must list at least one project"},
		{name: "selected with empty list", scope: `project_scope = "SELECTED_PROJECTS"`, project: `allowed_projects = []`, wantErr: "must list at least one project"},
		{name: "all with list", scope: `project_scope = "ALL_PROJECTS"`, project: `allowed_projects = ["projects/a"]`, wantErr: "requires project_scope"},
		{name: "list without scope", project: `allowed_projects = ["projects/a"]`, wantErr: "requires project_scope"},
		{name: "unspecified scope", scope: `project_scope = "PROJECT_SCOPE_UNSPECIFIED"`, wantErr: "expected mcp.0.project_scope to be one of"},
		{name: "bare project id", scope: `project_scope = "SELECTED_PROJECTS"`, project: `allowed_projects = ["a"]`, wantErr: "Resource id not match"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			step := resource.TestStep{
				Config: fmt.Sprintf(`
resource "bytebase_project" "new" {
  resource_id = "new-project"
  title       = "New project"
}

resource "bytebase_setting" "mcp" {
  name = "settings/MCP"
  mcp {
    capability = "READ_ONLY"
    %s
    %s
  }
}
`, tc.scope, tc.project),
			}
			if tc.wantErr != "" {
				step.ExpectError = regexp.MustCompile(strings.ReplaceAll(regexp.QuoteMeta(tc.wantErr), " ", `\s+`))
			}
			resource.Test(t, resource.TestCase{
				PreCheck:  func() { testAccPreCheck(t) },
				Providers: testAccProviders,
				Steps:     []resource.TestStep{step},
			})
		})
	}
}

func mcpSettingResponse(capability v1pb.MCPSetting_Capability) *v1pb.Setting {
	return &v1pb.Setting{
		Name:  "settings/MCP",
		Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Mcp{Mcp: &v1pb.MCPSetting{Capability: capability}}},
	}
}
