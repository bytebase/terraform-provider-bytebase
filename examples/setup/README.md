# Setup examples

_For a real-world walkthrough, see the [Bytebase Terraform tutorials](https://docs.bytebase.com/integrations/terraform/overview)._

Use a test workspace. This setup creates two environments, `test` and `prod`,
with one instance each. It also manages workspace settings and the **entire**
[global masking policy](data_masking.tf). This demo intentionally replaces
the five rules seeded in new Bytebase 3.26 workspaces, including the rule
that masks every other tagged column. Use the [masking example](../data_masking/)
instead to keep the default rule IDs and order. For an existing deployment,
follow the [3.26.0 migration guide](../../migration/3.26.0.md).

The IAM resources use keyed `bindings`, requiring provider 3.25.1 or later.
For an existing setup, follow the [migration guide](../../migration/3.25.1.md)
before changing its IAM configuration.

Before you start, [configure authentication](../README.md#run-an-example)
for your test workspace.

1. Run `terraform init` to install the provider.
2. If the workspace has a masking policy that is not already managed in
   Terraform, replace `WORKSPACE_ID` below and import it first. A create
   plan alone will not show the rules being replaced.

   ```sh
   terraform import bytebase_policy.global_masking_policy 'workspaces/WORKSPACE_ID/policies/MASKING_RULE'
   terraform state show bytebase_policy.global_masking_policy
   ```

3. Run `terraform plan`. Stop if another configuration manages this policy
   or if any replacement is unintended.
4. Run `terraform apply` only after reviewing the changes.
