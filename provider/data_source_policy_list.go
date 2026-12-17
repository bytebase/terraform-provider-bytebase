package provider

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/bytebase/terraform-provider-bytebase/api"
	"github.com/bytebase/terraform-provider-bytebase/provider/internal"
)

func dataSourcePolicyList() *schema.Resource {
	return &schema.Resource{
		Description: "The policy data source list.",
		ReadContext: dataSourcePolicyListRead,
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
			"policies": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"type": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The policy type.",
						},
						"name": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The policy full name",
						},
						"inherit_from_parent": {
							Type:        schema.TypeBool,
							Computed:    true,
							Description: "Decide if the policy should inherit from the parent.",
						},
						"enforce": {
							Type:        schema.TypeBool,
							Computed:    true,
							Description: "Decide if the policy is enforced.",
						},
						"masking_exemption_policy": getMaskingExemptionPolicySchema(true),
						"global_masking_policy":    getGlobalMaskingPolicySchema(true),
						"rollout_policy":           getRolloutPolicySchema(true),
						"query_data_policy":        getDataQueryPolicySchema(true),
						"review_rule_policy":       getReviewRulePolicySchema(true),
						"review_ai_policy":         getReviewAIPolicySchema(true),
					},
				},
			},
		},
	}
}

func dataSourcePolicyListRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(api.Client)

	parent := internal.ResolveWorkspaceParent(d.Get("parent").(string), c.GetWorkspaceName())

	response, err := c.ListPolicies(ctx, parent)
	if err != nil {
		return diag.FromErr(err)
	}

	policies := make([]map[string]interface{}, 0)
	for _, policy := range response.Policies {
		if !isSupportedPolicyType(policy.Type) {
			continue
		}
		raw := make(map[string]interface{})
		raw["name"] = policy.Name
		raw["type"] = policy.Type.String()
		raw["inherit_from_parent"] = policy.InheritFromParent
		raw["enforce"] = policy.Enforce

		key, payload, diags := flattenPolicyPayload(policy, true)
		if diags != nil {
			return diags
		}
		raw[key] = payload

		policies = append(policies, raw)
	}

	if err := d.Set("policies", policies); err != nil {
		return diag.FromErr(err)
	}

	d.SetId(strconv.FormatInt(time.Now().Unix(), 10))
	return nil
}
