package provider

import (
	"context"
	"fmt"
	"slices"
	"testing"

	v1pb "buf.build/gen/go/bytebase/bytebase/protocolbuffers/go/v1"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/pkg/errors"

	"github.com/bytebase/terraform-provider-bytebase/api"
	"github.com/bytebase/terraform-provider-bytebase/provider/internal"
)

// noActivationClient acts as a server without the instance activation field: it
// refuses the field and never returns it.
type noActivationClient struct {
	api.Client
	updateMasks [][]string
}

// checkNoActivation looks the field up by name, so it still compiles once the
// generated message drops it.
func checkNoActivation(instance *v1pb.Instance) error {
	message := instance.ProtoReflect()
	if field := message.Descriptor().Fields().ByName("activation"); field != nil && message.Has(field) {
		return errors.New("the request sets activation")
	}
	return nil
}

func (c *noActivationClient) CreateInstance(ctx context.Context, parent, instanceID string, instance *v1pb.Instance) (*v1pb.Instance, error) {
	if err := checkNoActivation(instance); err != nil {
		return nil, err
	}
	return c.Client.CreateInstance(ctx, parent, instanceID, instance)
}

func (c *noActivationClient) UpdateInstance(ctx context.Context, patch *v1pb.Instance, updateMasks []string) (*v1pb.Instance, error) {
	if slices.Contains(updateMasks, "activation") {
		return nil, errors.New(`unsupported update_mask "activation"`)
	}
	if err := checkNoActivation(patch); err != nil {
		return nil, err
	}
	c.updateMasks = append(c.updateMasks, updateMasks)
	return c.Client.UpdateInstance(ctx, patch, updateMasks)
}

func newNoActivationProvider(t *testing.T) (*noActivationClient, map[string]*schema.Provider) {
	t.Helper()
	config := schema.TestResourceDataRaw(t, NewProvider().Schema, map[string]interface{}{})
	mock, diags := internal.MockProviderConfigure(context.Background(), config)
	if diags.HasError() {
		t.Fatalf("configure the mock client: %v", diags)
	}
	client := &noActivationClient{Client: mock.(api.Client)}
	p := NewProvider()
	p.ConfigureContextFunc = func(context.Context, *schema.ResourceData) (interface{}, diag.Diagnostics) {
		return client, nil
	}
	return client, map[string]*schema.Provider{"bytebase": p}
}

func instanceActivationConfig(id, title, activation string) string {
	if activation != "" {
		activation = "activation = " + activation
	}
	return fmt.Sprintf(`
resource "bytebase_instance" "test" {
  resource_id = "%s"
  title       = "%s"
  engine      = "POSTGRES"
  environment = "environments/test"
  %s

  data_sources {
    id       = "admin"
    type     = "ADMIN"
    username = "bytebase"
    host     = "127.0.0.1"
    port     = "5432"
  }
}
`, id, title, activation)
}

// Each step also fails if a plan after its apply is not empty.
func TestAccInstanceActivationIsIgnored(t *testing.T) {
	for name, activation := range map[string]string{"true": "true", "false": "false", "unset": ""} {
		t.Run(name, func(t *testing.T) {
			client, providers := newNoActivationProvider(t)
			id := "activation-ignored-" + name
			steps := []resource.TestStep{
				{Config: instanceActivationConfig(id, "created", activation)},
				{
					Config: instanceActivationConfig(id, "updated", activation),
					Check: func(*terraform.State) error {
						if len(client.updateMasks) != 1 || !slices.Contains(client.updateMasks[0], "title") {
							return errors.Errorf("update masks = %v, want one update with title", client.updateMasks)
						}
						return nil
					},
				},
			}
			// The state may hold any earlier value, such as the false that older
			// provider versions read from a server without the field.
			for _, other := range []string{"true", "false", ""} {
				steps = append(steps, resource.TestStep{
					Config:   instanceActivationConfig(id, "updated", other),
					PlanOnly: true,
				})
			}
			resource.Test(t, resource.TestCase{Providers: providers, Steps: steps})
		})
	}
}

// Creating an instance that exists updates it instead.
func TestAccInstanceActivationIsIgnoredForExistingInstance(t *testing.T) {
	client, providers := newNoActivationProvider(t)
	const id = "activation-existing"
	environment := "environments/test"
	if _, err := client.CreateInstance(context.Background(), "", id, &v1pb.Instance{
		Title:       "existing",
		Engine:      v1pb.Engine_POSTGRES,
		Environment: &environment,
	}); err != nil {
		t.Fatal(err)
	}
	resource.Test(t, resource.TestCase{
		Providers: providers,
		Steps: []resource.TestStep{{
			Config: instanceActivationConfig(id, "adopted", "true") + `
data "bytebase_instance" "test" {
  resource_id = bytebase_instance.test.resource_id
}
`,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("data.bytebase_instance.test", "activation", "true"),
				func(*terraform.State) error {
					if len(client.updateMasks) != 1 {
						return errors.Errorf("update masks = %v, want one update", client.updateMasks)
					}
					return nil
				},
			),
		}},
	})
}

func TestInstanceActivationDeprecated(t *testing.T) {
	listSchema := dataSourceInstanceList().Schema["instances"].Elem.(*schema.Resource).Schema
	databaseInstanceSchema := getDatabaseInstanceResourceSchema().Elem.(*schema.Resource).Schema
	for name, got := range map[string]*schema.Schema{
		"bytebase_instance":                     resourceInstance().Schema["activation"],
		"data.bytebase_instance":                dataSourceInstance().Schema["activation"],
		"data.bytebase_instance_list.instances": listSchema["activation"],
		"bytebase_database.instance_resource":   databaseInstanceSchema["activation"],
	} {
		if got == nil {
			t.Errorf("%s: activation is missing, so existing configurations fail to parse", name)
		} else if got.Deprecated == "" {
			t.Errorf("%s: activation is not deprecated", name)
		}
	}
}
