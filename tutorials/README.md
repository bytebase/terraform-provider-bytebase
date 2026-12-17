# Corresponding Tutorials

These configurations select provider 3.26.0. Part 7 uses keyed IAM `bindings`,
introduced in 3.25.1. Follow the [migration guide](../migration/3.25.1.md) when
upgrading an existing configuration from legacy `iam_policy` blocks.

Part 8 uses existing semantic-type masking rules. See the
[inline masking example](../examples/data_masking/) for the new syntax.
[Workspace settings](9-workspace.tf) can optionally rotate a license using
`TF_VAR_workspace_license`. Check the [3.26.0 upgrade guide](../migration/3.26.0.md)
before applying to an existing workspace.

- Part 1: [Manage Environments with Terraform](https://docs.bytebase.com/tutorials/manage-environments-with-terraform) - Set up environments with policies
- Part 2: [Manage Databases with Terraform](https://docs.bytebase.com/tutorials/manage-databases-with-terraform) - Register database instances
- Part 3: [Manage Projects with Terraform](https://docs.bytebase.com/tutorials/manage-projects-with-terraform) - Organize databases into projects
- Part 4: [Manage Bytebase Settings with Terraform](https://docs.bytebase.com/tutorials/manage-general-settings-with-terraform) - Configure workspace profile and approval policies
- Part 5: [Manage SQL Review Rules with Terraform](https://docs.bytebase.com/tutorials/manage-sql-review-rules-with-terraform) - Define SQL review policies
- Part 6: [Manage Users and Groups with Terraform](https://docs.bytebase.com/tutorials/manage-users-and-groups-with-terraform) - Set up dummy users and groups
- Part 7: [Manage Database Access Control with Terraform](https://docs.bytebase.com/tutorials/manage-database-access-control-with-terraform) - Define permissions
- Part 8: [Manage Data Masking with Terraform](https://docs.bytebase.com/tutorials/manage-data-masking-with-terraform) - Protect sensitive data
