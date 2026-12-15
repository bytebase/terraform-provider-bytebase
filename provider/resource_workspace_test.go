package provider

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"testing"

	v1pb "buf.build/gen/go/bytebase/bytebase/protocolbuffers/go/v1"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/pkg/errors"

	"github.com/bytebase/terraform-provider-bytebase/api"
)

const workspaceAddress = "bytebase_workspace.test"

func TestWorkspaceLicenseTerraformPlan(t *testing.T) {
	keyedIAMTerraform(t)
	client := &workspaceLicenseClient{}
	const (
		first   = `resource "bytebase_workspace" "test" { license = "key-a" }`
		renewed = `resource "bytebase_workspace" "test" { license = "key-b" }`
		renamed = `
resource "bytebase_workspace" "test" {
  license = "key-b"
  title   = "Renamed"
  logo    = "data:image/png;base64,dGVzdA=="
}`
	)
	failed := client.step(renewed, "update")
	failed.PreConfig = func() {
		client.mu.Lock()
		defer client.mu.Unlock()
		client.failNext = true
	}
	failed.ExpectError = regexp.MustCompile("license upload failed")
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress:          workspaceAddress,
		ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			client.step(first, "create", "key-a"),
			client.step(first, "no-op", "key-a"),
			failed,
			// A failed upload must not record the new fingerprint or prevent a retry.
			client.step(renewed, "update", "key-a", "key-b"),
			client.step(renewed, "no-op", "key-a", "key-b"),
			client.step(renamed, "update", "key-a", "key-b"),
			client.step(`resource "bytebase_workspace" "test" {}`, "no-op", "key-a", "key-b"),
			client.step(`resource "bytebase_workspace" "test" { license = "" }`, "no-op", "key-a", "key-b"),
		},
	})
}

func TestWorkspaceLicenseMissingFingerprint(t *testing.T) {
	keyedIAMTerraform(t)
	client := &workspaceLicenseClient{}
	const config = `resource "bytebase_workspace" "test" { license = "key-a" }`
	const unknown = `
resource "bytebase_test_value" "key" {}
resource "bytebase_workspace" "test" { license = bytebase_test_value.key.id }
`
	keyedIAMRun(t, keyedIAMTestCase{
		ResourceAddress:          workspaceAddress,
		ProtoV6ProviderFactories: keyedIAMFactories(client, false),
		Steps: []keyedIAMTestStep{
			client.step(`resource "bytebase_workspace" "test" {}`, "create"),
			// Imports and upgrades have no local fingerprint. Upload once to establish it.
			{
				Config:        config,
				ResourceName:  workspaceAddress,
				ImportState:   true,
				ImportStateID: client.GetWorkspaceName(),
			},
			client.step(config, "update", "key-a"),
			client.step(config, "no-op", "key-a"),
			client.step(unknown, "update", "key-a", "alice"),
			client.step(unknown, "no-op", "key-a", "alice"),
		},
	})
}

type workspaceLicenseClient struct {
	api.Client
	mu       sync.Mutex
	title    string
	logo     string
	uploads  []string
	failNext bool
}

func (c *workspaceLicenseClient) step(config, action string, uploads ...string) keyedIAMTestStep {
	return keyedIAMTestStep{
		Config:           config,
		ConfigPlanChecks: keyedIAMPreApply(keyedIAMExpectAction(workspaceAddress, action)),
		Check: func(state *tfjson.State) error {
			c.mu.Lock()
			defer c.mu.Unlock()
			if !slices.Equal(c.uploads, uploads) {
				return errors.Errorf("expected uploads %v, got %v", uploads, c.uploads)
			}
			for _, r := range state.Values.RootModule.Resources {
				if r.Address != workspaceAddress {
					continue
				}
				if r.AttributeValues["license"] != nil {
					return errors.New("write-only license persisted in state")
				}
				sub := r.AttributeValues["subscription"].([]any)[0].(map[string]any)
				if sub["seats"] != json.Number(strconv.Itoa(len(uploads))) {
					return errors.Errorf("subscription was not refreshed: got %v seats", sub["seats"])
				}
				if len(uploads) > 0 {
					want := fmt.Sprintf("%x", sha256.Sum256([]byte(uploads[len(uploads)-1])))
					if r.AttributeValues["license_fingerprint"] != want {
						return errors.New("expected fingerprint of last successful upload")
					}
				}
				return nil
			}
			return errors.New("workspace missing from state")
		},
	}
}

func (*workspaceLicenseClient) GetWorkspaceName() string { return "workspaces/test" }

func (c *workspaceLicenseClient) GetWorkspace(context.Context, string) (*v1pb.Workspace, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return &v1pb.Workspace{Name: c.GetWorkspaceName(), Title: c.title, Logo: c.logo}, nil
}

func (c *workspaceLicenseClient) UpdateWorkspace(_ context.Context, patch *v1pb.Workspace, _ []string) (*v1pb.Workspace, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.title, c.logo = patch.Title, patch.Logo
	return patch, nil
}

func (c *workspaceLicenseClient) GetSubscription(context.Context) (*v1pb.Subscription, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.subscription(), nil
}

func (c *workspaceLicenseClient) subscription() *v1pb.Subscription {
	return &v1pb.Subscription{Plan: v1pb.PlanType_ENTERPRISE, Seats: int32(len(c.uploads))}
}

func (c *workspaceLicenseClient) UploadLicense(_ context.Context, key string) (*v1pb.Subscription, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failNext {
		c.failNext = false
		return nil, errors.New("license upload failed")
	}
	c.uploads = append(c.uploads, key)
	return c.subscription(), nil
}
