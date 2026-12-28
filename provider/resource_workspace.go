package provider

import (
	"context"
	"crypto/sha256"
	"fmt"

	v1pb "buf.build/gen/go/bytebase/bytebase/protocolbuffers/go/v1"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/bytebase/terraform-provider-bytebase/api"
)

func resourceWorkspace() *schema.Resource {
	return &schema.Resource{
		Description:   "The workspace resource.",
		CreateContext: resourceWorkspaceUpdate,
		ReadContext:   resourceWorkspaceRead,
		UpdateContext: resourceWorkspaceUpdate,
		DeleteContext: resourceWorkspaceDelete,
		CustomizeDiff: customizeWorkspaceDiff,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The workspace full name in workspaces/{id} format.",
			},
			"title": {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				Description: "The workspace title.",
			},
			"logo": {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				Description: "The branding logo as a data URI (e.g. data:image/png;base64,...).",
			},
			"license": {
				Type:        schema.TypeString,
				Optional:    true,
				WriteOnly:   true,
				Description: "Write-only workspace license key. Terraform uploads new or changed keys without storing them in state. Omitting the key or setting it to an empty string preserves the installed license. After import or upgrade from a version without `license_fingerprint`, Terraform uploads the configured key once. Check that it is current before applying.",
			},
			"license_fingerprint": {
				Type:        schema.TypeString,
				Computed:    true,
				Sensitive:   true,
				Description: "SHA-256 fingerprint of the last license uploaded by this resource. It tracks configuration changes, not license changes made outside Terraform.",
			},
			"subscription": {
				Type:        schema.TypeList,
				Computed:    true,
				Description: "The current subscription of the workspace.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"plan": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The current plan. One of FREE, TEAM, ENTERPRISE, CLOUD.",
						},
						"seats": {
							Type:        schema.TypeInt,
							Computed:    true,
							Description: "The number of licensed seats.",
						},
						"instances": {
							Type:        schema.TypeInt,
							Computed:    true,
							Description: "The number of licensed instances.",
						},
						"expires_time": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The expiration time of the subscription.",
						},
						"trialing": {
							Type:        schema.TypeBool,
							Computed:    true,
							Description: "Whether the subscription is in trial.",
						},
					},
				},
			},
		},
	}
}

func workspaceLicenseFingerprint(license string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(license)))
}

func customizeWorkspaceDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	config := d.GetRawConfig()
	if config.IsNull() {
		return nil
	}
	// The write-only key itself is always null in both planned and prior state.
	license := config.GetAttr("license")
	if !license.IsKnown() {
		if err := d.SetNewComputed("license_fingerprint"); err != nil {
			return err
		}
	} else {
		if license.IsNull() || license.AsString() == "" {
			return nil
		}
		fingerprint := workspaceLicenseFingerprint(license.AsString())
		if fingerprint == d.Get("license_fingerprint") {
			return nil
		}
		if err := d.SetNew("license_fingerprint", fingerprint); err != nil {
			return err
		}
	}
	return d.SetNewComputed("subscription")
}

func resourceWorkspaceRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(api.Client)

	workspaceName := d.Id()
	workspace, err := c.GetWorkspace(ctx, workspaceName)
	if err != nil {
		return diag.FromErr(err)
	}

	if diags := setWorkspace(d, workspace); diags.HasError() {
		return diags
	}

	subscription, err := c.GetSubscription(ctx)
	if err != nil {
		return diag.FromErr(err)
	}

	return setSubscription(d, subscription)
}

func resourceWorkspaceUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(api.Client)

	var license string
	if d.HasChange("license_fingerprint") {
		// Don't let the SDK persist the planned fingerprint if any write fails.
		d.Partial(true)
		value, diags := d.GetRawConfigAt(cty.GetAttrPath("license"))
		if diags.HasError() {
			return diags
		}
		if !value.IsKnown() || value.IsNull() || value.AsString() == "" ||
			workspaceLicenseFingerprint(value.AsString()) != d.Get("license_fingerprint") {
			return diag.Errorf("The workspace license changed after planning. Run terraform plan again.")
		}
		license = value.AsString()
	}

	workspaceName := c.GetWorkspaceName()
	if d.Id() != "" {
		workspaceName = d.Id()
	}

	patch := &v1pb.Workspace{
		Name: workspaceName,
	}
	var updateMasks []string

	if d.HasChange("title") {
		patch.Title = d.Get("title").(string)
		updateMasks = append(updateMasks, "title")
	}
	if d.HasChange("logo") {
		patch.Logo = d.Get("logo").(string)
		updateMasks = append(updateMasks, "logo")
	}

	if len(updateMasks) > 0 {
		workspace, err := c.UpdateWorkspace(ctx, patch, updateMasks)
		if err != nil {
			return diag.FromErr(err)
		}
		d.SetId(workspace.Name)
		if diags := setWorkspace(d, workspace); diags.HasError() {
			return diags
		}
	} else {
		d.SetId(workspaceName)
		workspace, err := c.GetWorkspace(ctx, workspaceName)
		if err != nil {
			return diag.FromErr(err)
		}
		if diags := setWorkspace(d, workspace); diags.HasError() {
			return diags
		}
	}

	if license != "" {
		if _, err := c.UploadLicense(ctx, license); err != nil {
			return diag.FromErr(err)
		}
		d.Partial(false)
	}

	subscription, err := c.GetSubscription(ctx)
	if err != nil {
		return diag.FromErr(err)
	}

	return setSubscription(d, subscription)
}

func resourceWorkspaceDelete(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
	// Workspace cannot be deleted, just remove from state.
	d.SetId("")
	return nil
}

func setWorkspace(d *schema.ResourceData, workspace *v1pb.Workspace) diag.Diagnostics {
	if err := d.Set("name", workspace.Name); err != nil {
		return diag.Errorf("cannot set name: %s", err.Error())
	}
	if err := d.Set("title", workspace.Title); err != nil {
		return diag.Errorf("cannot set title: %s", err.Error())
	}
	if err := d.Set("logo", workspace.Logo); err != nil {
		return diag.Errorf("cannot set logo: %s", err.Error())
	}
	return nil
}

func setSubscription(d *schema.ResourceData, subscription *v1pb.Subscription) diag.Diagnostics {
	sub := map[string]interface{}{
		"plan":      subscription.GetPlan().String(),
		"seats":     int(subscription.GetSeats()),
		"instances": int(subscription.GetInstances()),
		"trialing":  subscription.GetTrialing(),
	}
	if v := subscription.GetExpiresTime(); v != nil {
		sub["expires_time"] = v.AsTime().Format("2006-01-02T15:04:05Z")
	} else {
		sub["expires_time"] = ""
	}

	if err := d.Set("subscription", []interface{}{sub}); err != nil {
		return diag.Errorf("cannot set subscription: %s", err.Error())
	}
	return nil
}
