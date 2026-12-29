package provider

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"

	v1pb "buf.build/gen/go/bytebase/bytebase/protocolbuffers/go/v1"

	"github.com/bytebase/terraform-provider-bytebase/api"
	"github.com/bytebase/terraform-provider-bytebase/provider/internal"
)

func dataSourceInstanceList() *schema.Resource {
	return &schema.Resource{
		Description:        "The instance data source list.",
		ReadWithoutTimeout: dataSourceInstanceListRead,
		Schema: map[string]*schema.Schema{
			"parent": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "The parent project in projects/{project} format. Omit to list workspace-owned instances.",
				ValidateDiagFunc: internal.ResourceNameValidation(
					fmt.Sprintf("^%s%s$", internal.ProjectNamePrefix, internal.ResourceIDPattern),
				),
			},
			"query": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "Filter instances by name or resource id with wildcard",
			},
			"environment": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "The environment full name. Filter instances by environment.",
				ValidateDiagFunc: internal.ResourceNameValidation(
					fmt.Sprintf("^%s%s$", internal.EnvironmentNamePrefix, internal.ResourceIDPattern),
				),
			},
			"project": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "The project full name. Filter instances by project.",
				ValidateDiagFunc: internal.ResourceNameValidation(
					fmt.Sprintf("^%s%s$", internal.ProjectNamePrefix, internal.ResourceIDPattern),
				),
			},
			"host": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "Filter instances by host.",
			},
			"port": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "Filter instances by port.",
			},
			"state": {
				Type:     schema.TypeString,
				Optional: true,
				Default:  v1pb.State_ACTIVE.String(),
				ValidateFunc: validation.StringInSlice([]string{
					v1pb.State_ACTIVE.String(),
					v1pb.State_DELETED.String(),
				}, false),
				Description: "Filter instances by state. Default ACTIVE.",
			},
			"engines": {
				Type:     schema.TypeSet,
				Optional: true,
				Elem: &schema.Schema{
					Type:         schema.TypeString,
					ValidateFunc: internal.EngineValidation,
				},
				Description: "Filter instances by engines.",
			},
			"instances": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"parent": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The parent project in projects/{project} format. Empty for a workspace-owned instance.",
						},
						"resource_id": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The instance unique resource id.",
						},
						"name": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The instance full name in instances/{resource id} or projects/{project}/instances/{resource id} format.",
						},
						"environment": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: `The environment name for your instance in "environments/{resource id}" format.`,
						},
						"title": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The instance title.",
						},
						"activation": {
							Type:        schema.TypeBool,
							Computed:    true,
							Deprecated:  instanceActivationReadDeprecated,
							Description: "Always true. Every registered instance gets the features of the plan.",
						},
						"state": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The lifecycle state of the instance.",
						},
						"engine": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The instance engine. Supported engines: MYSQL, POSTGRES, TIDB, SNOWFLAKE, CLICKHOUSE, MONGODB, REDIS, ORACLE, SPANNER, MSSQL, REDSHIFT, MARIADB, OCEANBASE, STARROCKS, DORIS, HIVE, ELASTICSEARCH, BIGQUERY, DYNAMODB, DATABRICKS, COCKROACHDB, COSMOSDB, TRINO, CASSANDRA.",
						},
						"engine_version": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The engine version.",
						},
						"external_link": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The external console URL managing this instance (e.g. AWS RDS console, your in-house DB instance console)",
						},
						"sync_interval": {
							Type:        schema.TypeInt,
							Computed:    true,
							Description: "How often the instance is synced in seconds. Default 0, means never sync.",
						},
						"labels":         getInstanceLabelsSchema(false),
						"sync_databases": getSyncDatabasesSchema(true),
						"last_sync_time": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The last time the instance was synced.",
						},
						"roles": getInstanceRolesSchema(),
						"data_sources": {
							Type:     schema.TypeSet,
							Computed: true,
							Elem: &schema.Resource{
								Schema: getDataSourceComputedSchema(),
							},
							Set: dataSourceHash,
						},
					},
				},
			},
		},
	}
}

func dataSourceInstanceListRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(api.Client)

	// Warning or errors can be collected in a slice type
	var diags diag.Diagnostics

	filter := &api.InstanceFilter{
		Parent:      d.Get("parent").(string),
		Query:       d.Get("query").(string),
		Environment: d.Get("environment").(string),
		Project:     d.Get("project").(string),
		Host:        d.Get("host").(string),
		Port:        d.Get("port").(string),
	}
	stateString := d.Get("state").(string)
	stateValue, ok := v1pb.State_value[stateString]
	if ok {
		filter.State = v1pb.State(stateValue)
	}

	engines := d.Get("engines").(*schema.Set)
	for _, engine := range engines.List() {
		engineString := engine.(string)
		engineValue, ok := v1pb.Engine_value[engineString]
		if ok {
			filter.Engines = append(filter.Engines, v1pb.Engine(engineValue))
		}
	}

	response, err := c.ListInstance(ctx, filter)
	if err != nil {
		return diag.FromErr(err)
	}

	instances := make([]map[string]interface{}, 0)
	for _, instance := range response {
		parent, instanceID, err := internal.GetInstanceParentAndID(instance.Name)
		if err != nil {
			return diag.FromErr(err)
		}

		ins := make(map[string]interface{})
		ins["parent"] = parent
		ins["resource_id"] = instanceID
		ins["title"] = instance.Title
		ins["name"] = instance.Name
		ins["activation"] = true
		ins["state"] = instance.State.String()
		ins["engine"] = instance.Engine.String()
		ins["engine_version"] = instance.EngineVersion
		ins["external_link"] = instance.ExternalLink
		if v := instance.Environment; v != nil {
			ins["environment"] = *v
		}
		if v := instance.GetSyncInterval(); v != nil {
			ins["sync_interval"] = v.GetSeconds()
		}
		ins["labels"] = instance.Labels
		if v := instance.LastSyncTime; v != nil {
			ins["last_sync_time"] = v.AsTime().UTC().Format(time.RFC3339)
		}
		ins["roles"] = flattenInstanceRoles(instance.Roles)
		ins["sync_databases"] = flattenSyncDatabases(instance.SyncDatabases)

		dataSources, err := flattenDataSourceList(d, instance.DataSources, instance.Engine)
		if err != nil {
			return diag.FromErr(err)
		}
		ins["data_sources"] = schema.NewSet(dataSourceHash, dataSources)

		instances = append(instances, ins)
	}

	if err := d.Set("instances", instances); err != nil {
		return diag.FromErr(err)
	}

	// always refresh
	d.SetId(strconv.FormatInt(time.Now().Unix(), 10))

	return diags
}
