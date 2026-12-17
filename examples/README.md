# Bytebase Terraform examples

These examples use Terraform 1.11 or later and Bytebase provider 3.26.0.
Upgrading an existing configuration? See the [3.26.0 migration guide](../migration/3.26.0.md)
before applying changes. For the move to keyed IAM `bindings`, see
[3.25.1](../migration/3.25.1.md). If you previously used the approval or
workload identity examples with a local provider build, [check the address
in state](../migration/3.26.0.md#switch-from-a-local-build) before running
`terraform init -upgrade`.

## New in 3.26.0

These examples run independently of the setup example:

- [Data masking](./data_masking/): Hash email addresses, partially mask phone numbers and keep a legacy masking rule in the same policy.
- [Workspace license](./workspace_license/): Install or rotate a license without storing the key in state.

## Run an example

1. Choose a test workspace. Set `BYTEBASE_URL`, `BYTEBASE_SERVICE_ACCOUNT`
   and `BYTEBASE_SERVICE_KEY` in your environment using a
   [service account](https://docs.bytebase.com/integrations/terraform/overview#create-service-account).
   For examples with hardcoded demo credentials, replace the provider block
   with `provider "bytebase" {}` to use these variables. For OIDC, see
   [workload identity authentication](./workload-identity-auth/).
2. Open the example directory and check its README for prerequisites.
   Examples that query sample resources may need [setup](./setup/) first.
3. Run `terraform init`. For masking policies, [import and inspect the
   existing policy](./data_masking/#inspect-the-policy-first) before planning.
   Run `terraform validate` and `terraform plan`.
   Review the plan before running `terraform apply`. Do not manage the same
   workspace policy or setting from more than one example.

## Other examples

- [setup](./setup): Create sample resources in a test workspace.
- [database](./database): List databases and tag nested document fields for masking.
- [environments](./environments): Use the Bytebase provider to query the environment.
- [instances](./instances): Use the Bytebase provider to query the instance.
- [roles](./roles): Use the Bytebase provider to manage instance role in your instance.
- [projects](./projects): Use the Bytebase provider to query projects in your Bytebase instance.
- [iamPolicy](./iamPolicy): Read workspace and project IAM policies, with a keyed resource example.
- [settings](./settings): Configure AI and MCP, and query workspace settings.
- [policies](./policies): Configure standard review policies, and query policies.
- [sharepoint](./sharepoint): Configure shared export credentials and a project destination on a licensed self-hosted server.
- [ai_review](./ai_review): Enable AI SQL review and optionally configure custom review instructions.

## Local development

Run `make install` from the repository root. In a fresh copy of the example,
change the Bytebase provider source from `bytebase/bytebase` or
`registry.terraform.io/bytebase/bytebase` to `terraform.local/bytebase/bytebase`.
Then run `terraform init` in that directory.
