package provider

import (
	"fmt"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/pkg/errors"

	v1pb "buf.build/gen/go/bytebase/bytebase/protocolbuffers/go/v1"

	"github.com/bytebase/terraform-provider-bytebase/provider/internal"
)

func getMCPSetting(computed bool) *schema.Schema {
	capability := &schema.Schema{
		Type:        schema.TypeString,
		Required:    !computed,
		Computed:    computed,
		Description: "The workspace MCP capability ceiling: DISABLED, READ_ONLY, or READ_WRITE. MCP sessions remain bounded by the connected user's permissions.",
	}
	projectScope := &schema.Schema{
		Type:        schema.TypeString,
		Optional:    !computed,
		Computed:    true,
		Description: "Which projects MCP can reach: ALL_PROJECTS, or SELECTED_PROJECTS for only those in allowed_projects. Requires Bytebase 3.27.0 or later.",
	}
	allowedProjects := &schema.Schema{
		Type:        schema.TypeSet,
		Optional:    !computed,
		Computed:    true,
		Description: "The projects MCP can reach under SELECTED_PROJECTS, in projects/{id} format. Requires Bytebase 3.27.0 or later.",
		Elem:        &schema.Schema{Type: schema.TypeString},
	}
	if !computed {
		capability.ValidateFunc = validation.StringInSlice([]string{
			v1pb.MCPSetting_DISABLED.String(),
			v1pb.MCPSetting_READ_ONLY.String(),
			v1pb.MCPSetting_READ_WRITE.String(),
		}, false)
		projectScope.Description += " Omit it to preserve the server's project scope."
		projectScope.ValidateFunc = validation.StringInSlice([]string{
			v1pb.MCPSetting_ALL_PROJECTS.String(),
			v1pb.MCPSetting_SELECTED_PROJECTS.String(),
		}, false)
		allowedProjects.Description += " Required with SELECTED_PROJECTS, and not allowed otherwise."
		allowedProjects.Elem = &schema.Schema{
			Type: schema.TypeString,
			ValidateDiagFunc: internal.ResourceNameValidation(
				fmt.Sprintf("^%s%s$", internal.ProjectNamePrefix, internal.ResourceIDPattern),
			),
		}
	}
	description := "The MCP workspace setting."
	if !computed {
		description += " Removing the Terraform resource disables MCP for the workspace."
	}
	return singletonBlock(computed, description, map[string]*schema.Schema{
		"capability":       capability,
		"project_scope":    projectScope,
		"allowed_projects": allowedProjects,
	})
}

// validateMCPSettingConfig checks that the project scope and list agree. Values
// unknown during planning are checked again on apply.
func validateMCPSettingConfig(mcp cty.Value) error {
	scope, projects := mcp.GetAttr("project_scope"), mcp.GetAttr("allowed_projects")
	if !scope.IsKnown() || !projects.IsKnown() {
		return nil
	}
	hasProjects := !projects.IsNull() && projects.LengthInt() > 0
	if ctyString(mcp, "project_scope") == v1pb.MCPSetting_SELECTED_PROJECTS.String() {
		if !hasProjects {
			return errors.New("mcp.allowed_projects must list at least one project when project_scope is SELECTED_PROJECTS; to block every project, set capability to DISABLED")
		}
		return nil
	}
	if hasProjects {
		return errors.New("mcp.allowed_projects requires project_scope to be SELECTED_PROJECTS")
	}
	return nil
}

// convertToV1MCPSetting returns the setting and its update masks. The project
// scope is sent only when configured, because older servers reject its mask.
func convertToV1MCPSetting(d *schema.ResourceData) (*v1pb.MCPSetting, []string, error) {
	rawConfig := d.GetRawConfig()
	if rawConfig.IsNull() || !rawConfig.IsKnown() {
		return nil, nil, errors.New("mcp block is required when name is settings/MCP")
	}
	mcp, ok := singleBlock(rawConfig, "mcp")
	if !ok {
		return nil, nil, errors.New("mcp block is required when name is settings/MCP")
	}
	if err := validateMCPSettingConfig(mcp); err != nil {
		return nil, nil, err
	}
	capability := v1pb.MCPSetting_Capability(v1pb.MCPSetting_Capability_value[ctyString(mcp, "capability")])
	switch capability {
	case v1pb.MCPSetting_DISABLED, v1pb.MCPSetting_READ_ONLY, v1pb.MCPSetting_READ_WRITE:
	default:
		return nil, nil, errors.New("mcp.capability must be DISABLED, READ_ONLY, or READ_WRITE")
	}
	setting := &v1pb.MCPSetting{Capability: capability}
	updateMasks := []string{"value.mcp.capability"}

	if scope := ctyString(mcp, "project_scope"); scope != "" {
		setting.ProjectScope = v1pb.MCPSetting_ProjectScope(v1pb.MCPSetting_ProjectScope_value[scope])
		updateMasks = append(updateMasks, "value.mcp.project_scope")
	}
	if setting.ProjectScope == v1pb.MCPSetting_SELECTED_PROJECTS {
		for _, project := range mcp.GetAttr("allowed_projects").AsValueSlice() {
			setting.AllowedProjects = append(setting.AllowedProjects, project.AsString())
		}
		updateMasks = append(updateMasks, "value.mcp.allowed_projects")
	}
	return setting, updateMasks, nil
}

func flattenMCPSetting(setting *v1pb.MCPSetting) []interface{} {
	raw := map[string]interface{}{
		"capability":       setting.GetCapability().String(),
		"allowed_projects": setting.GetAllowedProjects(),
	}
	if scope := setting.GetProjectScope(); scope != v1pb.MCPSetting_PROJECT_SCOPE_UNSPECIFIED {
		raw["project_scope"] = scope.String()
	}
	return []interface{}{raw}
}
