package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/bytebase/terraform-provider-bytebase/api"
	"github.com/bytebase/terraform-provider-bytebase/provider/internal"
)

const instanceActivationReadDeprecated = "Stop reading this field. Every registered instance gets the features of the plan, so it is always true."

func dataSourceInstance() *schema.Resource {
	return &schema.Resource{
		Description:        "The instance data source.",
		ReadWithoutTimeout: dataSourceInstanceRead,
		Schema: map[string]*schema.Schema{
			"parent": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "The parent project in projects/{project} format. Omit for a workspace-owned instance.",
				ValidateDiagFunc: internal.ResourceNameValidation(
					fmt.Sprintf("^%s%s$", internal.ProjectNamePrefix, internal.ResourceIDPattern),
				),
			},
			"resource_id": {
				Type:         schema.TypeString,
				Required:     true,
				ValidateFunc: internal.ResourceIDValidation,
				Description:  "The instance unique resource id.",
			},
			"environment": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: `The environment name for your instance in "environments/{resource id}" format.`,
			},
			"name": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The instance full name in instances/{resource id} or projects/{project}/instances/{resource id} format.",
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
			"labels": getInstanceLabelsSchema(false),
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
			"list_all_databases": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "List all databases in this instance. If false, will only list 500 databases.",
			},
			"databases":      getDatabasesSchema(true),
			"sync_databases": getSyncDatabasesSchema(true),
		},
	}
}

// getDataSourceComputedSchema returns the schema for data_sources in data source (read-only).
func getDataSourceComputedSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The unique data source id in this instance.",
		},
		"type": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The data source type. Should be ADMIN or READ_ONLY.",
		},
		"username": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The connection user name used by Bytebase to perform DDL and DML operations.",
		},
		"host": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Host or socket for your instance, or the account name if the instance type is Snowflake.",
		},
		"port": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The port for your instance.",
		},
		"database": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The database for the instance, you can set this if the engine type is POSTGRES.",
		},
		"password": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "The connection user password used by Bytebase to perform DDL and DML operations.",
		},
		"external_secret": getExternalSecretSchema(),
		"use_ssl": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Enable SSL connection.",
		},
		"ssl_ca": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "The CA certificate.",
		},
		"ssl_cert": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "The client certificate.",
		},
		"ssl_key": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "The client key.",
		},
		"ssl_ca_path": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Filesystem path to the CA certificate on the Bytebase server.",
		},
		"ssl_cert_path": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Filesystem path to the client certificate on the Bytebase server.",
		},
		"ssl_key_path": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Filesystem path to the client private key on the Bytebase server.",
		},
		"ssl_ca_set": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether an inline CA certificate has been configured.",
		},
		"ssl_cert_set": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether an inline client certificate has been configured.",
		},
		"ssl_key_set": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether an inline client private key has been configured.",
		},
		"ssl_ca_path_set": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether a CA certificate path has been configured.",
		},
		"ssl_cert_path_set": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether a client certificate path has been configured.",
		},
		"ssl_key_path_set": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Whether a client private key path has been configured.",
		},
		"verify_tls_certificate": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Enable TLS certificate verification for SSL connections.",
		},
		// MongoDB-specific
		"srv": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Use DNS SRV record for MongoDB connection.",
		},
		"authentication_database": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The database to authenticate against for MongoDB.",
		},
		"replica_set": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The replica set name for MongoDB.",
		},
		"direct_connection": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Use direct connection to MongoDB node.",
		},
		"additional_addresses": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "Additional addresses for MongoDB replica set.",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"host": {Type: schema.TypeString, Computed: true},
					"port": {Type: schema.TypeString, Computed: true},
				},
			},
		},
		// Oracle-specific
		"sid": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Oracle System Identifier (SID).",
		},
		"service_name": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Oracle service name.",
		},
		// SSH Tunneling
		"ssh_host": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "SSH tunnel server hostname.",
		},
		"ssh_port": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "SSH tunnel server port.",
		},
		"ssh_user": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "SSH tunnel username.",
		},
		"ssh_password": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "SSH tunnel password.",
		},
		"ssh_private_key": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "SSH tunnel private key.",
		},
		// Authentication
		"authentication_type": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Authentication type: PASSWORD, GOOGLE_CLOUD_SQL_IAM, AWS_RDS_IAM, AZURE_IAM.",
		},
		"cloud_sql_ip_type": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Cloud SQL IP type.",
		},
		"authentication_private_key": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "PKCS#8 private key for authentication.",
		},
		"authentication_private_key_passphrase": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "Passphrase for encrypted private key.",
		},
		// Redis-specific
		"redis_type": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Redis deployment type: STANDALONE, SENTINEL, CLUSTER.",
		},
		"master_name": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Redis Sentinel master name.",
		},
		"master_username": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Redis Sentinel master username.",
		},
		"master_password": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "Redis Sentinel master password.",
		},
		// Cloud-specific
		"region": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "AWS region for IAM auth.",
		},
		"warehouse_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Databricks warehouse ID.",
		},
		"project_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "GCP project ID.",
		},
		"instance_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "GCP instance ID.",
		},
		// IAM Credentials
		"azure_credential": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "Azure IAM credential.",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"tenant_id":     {Type: schema.TypeString, Computed: true},
					"client_id":     {Type: schema.TypeString, Computed: true},
					"client_secret": {Type: schema.TypeString, Computed: true, Sensitive: true},
				},
			},
		},
		"aws_credential": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "AWS IAM credential.",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"access_key_id":     {Type: schema.TypeString, Computed: true},
					"secret_access_key": {Type: schema.TypeString, Computed: true, Sensitive: true},
					"session_token":     {Type: schema.TypeString, Computed: true, Sensitive: true},
					"role_arn":          {Type: schema.TypeString, Computed: true},
					"external_id":       {Type: schema.TypeString, Computed: true},
				},
			},
		},
		"gcp_credential": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "GCP IAM credential (service account JSON).",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"content": {Type: schema.TypeString, Computed: true, Sensitive: true},
				},
			},
		},
		// SASL Config
		"sasl_config": {
			Type:        schema.TypeList,
			Computed:    true,
			Description: "SASL authentication configuration for HIVE.",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"kerberos": {
						Type:     schema.TypeList,
						Computed: true,
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"primary":                {Type: schema.TypeString, Computed: true},
								"instance":               {Type: schema.TypeString, Computed: true},
								"realm":                  {Type: schema.TypeString, Computed: true},
								"keytab":                 {Type: schema.TypeString, Computed: true, Sensitive: true},
								"kdc_host":               {Type: schema.TypeString, Computed: true},
								"kdc_port":               {Type: schema.TypeString, Computed: true},
								"kdc_transport_protocol": {Type: schema.TypeString, Computed: true},
							},
						},
					},
				},
			},
		},
		// Extra connection parameters
		"extra_connection_parameters": {
			Type:        schema.TypeMap,
			Computed:    true,
			Description: "Extra connection parameters as key-value pairs.",
			Elem:        &schema.Schema{Type: schema.TypeString},
		},
	}
}

func getExternalSecretSchema() *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeList,
		Computed:    true,
		Description: "The external secret to get the database password. Learn more: https://docs.bytebase.com/get-started/connect/overview#secret-manager-integration",
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"vault": {
					Type:        schema.TypeList,
					Computed:    true,
					Description: "The Valut to get the database password. Reference doc https://developer.hashicorp.com/vault/api-docs/secret/kv/kv-v2",
					Elem: &schema.Resource{
						Schema: map[string]*schema.Schema{
							"url": {
								Type:        schema.TypeString,
								Computed:    true,
								Description: "The Vault URL.",
							},
							"token": {
								Type:        schema.TypeString,
								Computed:    true,
								Sensitive:   true,
								Description: "The root token without TTL. Learn more: https://developer.hashicorp.com/vault/docs/commands/operator/generate-root",
							},
							"token_type": {
								Type:        schema.TypeString,
								Computed:    true,
								Description: "How to interpret the token field. PLAIN (the literal token value, default), ENVIRONMENT (the name of an environment variable on the Bytebase server holding the token), or FILE (a path to a file on the Bytebase server holding the token).",
							},
							"vault_ssl_ca": {
								Type:        schema.TypeString,
								Computed:    true,
								Sensitive:   true,
								Description: "The inline PEM CA certificate for verifying the Vault server.",
							},
							"vault_ssl_cert": {
								Type:        schema.TypeString,
								Computed:    true,
								Sensitive:   true,
								Description: "The inline PEM client certificate for mutual TLS authentication with Vault.",
							},
							"vault_ssl_key": {
								Type:        schema.TypeString,
								Computed:    true,
								Sensitive:   true,
								Description: "The inline PEM client private key for mutual TLS authentication with Vault.",
							},
							"skip_vault_tls_verification": {
								Type:        schema.TypeBool,
								Computed:    true,
								Description: "Whether to skip TLS certificate verification when Bytebase connects to Vault.",
							},
							"app_role": {
								Type:        schema.TypeList,
								Computed:    true,
								Description: "The Vault app role to get the password.",
								Elem: &schema.Resource{
									Schema: map[string]*schema.Schema{
										"role_id": {
											Type:        schema.TypeString,
											Computed:    true,
											Sensitive:   true,
											Description: "The app role id.",
										},
										"secret": {
											Type:        schema.TypeString,
											Computed:    true,
											Sensitive:   true,
											Description: "The secret id for the role without ttl.",
										},
										"secret_type": {
											Type:        schema.TypeString,
											Computed:    true,
											Description: "The secret id type, can be PLAIN (plain text for the secret) or ENVIRONMENT (envirionment name for the secret).",
										},
									},
								},
							},
							"engine_name": {
								Type:        schema.TypeString,
								Computed:    true,
								Description: "The name for secret engine.",
							},
							"secret_name": {
								Type:        schema.TypeString,
								Computed:    true,
								Description: "The secret name in the engine to store the password.",
							},
							"password_key_name": {
								Type:        schema.TypeString,
								Computed:    true,
								Description: "The key name for the password.",
							},
						},
					},
				},
				"aws_secrets_manager": {
					Type:        schema.TypeList,
					Computed:    true,
					Description: "The AWS Secrets Manager to get the database password. Reference doc https://docs.aws.amazon.com/secretsmanager/latest/userguide/intro.html",
					Elem: &schema.Resource{
						Schema: map[string]*schema.Schema{
							"secret_name": {
								Type:        schema.TypeString,
								Computed:    true,
								Description: "The secret name to store the password.",
							},
							"password_key_name": {
								Type:        schema.TypeString,
								Computed:    true,
								Description: "The key name for the password.",
							},
						},
					},
				},
				"gcp_secret_manager": {
					Type:        schema.TypeList,
					Computed:    true,
					Description: "The GCP Secret Manager to get the database password. Reference doc https://cloud.google.com/secret-manager/docs",
					Elem: &schema.Resource{
						Schema: map[string]*schema.Schema{
							"secret_name": {
								Type:        schema.TypeString,
								Computed:    true,
								Description: "The secret name should be like \"projects/{project-id}/secrets/{secret-id}\".",
							},
						},
					},
				},
			},
		},
	}
}

func dataSourceInstanceRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	c := m.(api.Client)
	instanceName := internal.FormatInstanceName(d.Get("parent").(string), d.Get("resource_id").(string))

	ins, err := c.GetInstance(ctx, instanceName)
	if err != nil {
		return diag.FromErr(err)
	}

	d.SetId(ins.Name)
	if err := d.Set("activation", true); err != nil {
		return diag.Errorf("cannot set activation for instance: %s", err.Error())
	}

	return setInstanceMessage(ctx, c, d, ins)
}
