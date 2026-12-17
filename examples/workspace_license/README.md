# Rotate a workspace license

Use [main.tf](main.tf) with Terraform 1.11 or later and a self-hosted
Bytebase workspace. If you already manage `bytebase_workspace`, add the
variable and `license` argument to that configuration instead of managing
the workspace in a second state.

1. [Configure authentication](../README.md#run-an-example). No setup resources
   are required.
2. To keep the installed license, leave `TF_VAR_workspace_license` unset.
   To install or renew a license, supply the current key through that
   environment variable using your secret manager. Do not commit the key.
3. Run `terraform init`, `terraform validate` and `terraform plan` in this directory.
   Review the workspace and subscription changes before running `terraform apply`.
   The input is ephemeral, so supply the same value at plan and apply time,
   including when applying a saved plan.
4. Check `terraform output subscription_plan` and run `terraform plan` again.
   The same key should not trigger another upload. For the next renewal,
   update the secret and repeat the plan and apply.

**After an import or upgrade**, a workspace without a recorded fingerprint
uploads the configured nonempty key once. Verify the key is current before
applying. Terraform stores a sensitive SHA-256 fingerprint, not the key.
Omitting the key does not revoke the license, and changes made in the
Bytebase UI do not trigger a re-upload.

See the [3.26.0 migration guide](../../migration/3.26.0.md) and
[workspace resource](../../docs/resources/workspace.md).
