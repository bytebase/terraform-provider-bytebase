# Read the current workspace.
data "bytebase_workspace" "current" {}

output "workspace_name" {
  value = data.bytebase_workspace.current.name
}

output "workspace_plan" {
  value = data.bytebase_workspace.current.subscription[0].plan
}

# Set TF_VAR_workspace_license only when Terraform should manage the license.
variable "workspace_license" {
  type      = string
  sensitive = true
  ephemeral = true
  default   = null
}

resource "bytebase_workspace" "main" {
  title = "My Workspace"
  # The branding logo as a data URI (e.g. data:image/png;base64,...).
  # logo = "data:image/png;base64,..."

  # A null value preserves the installed license.
  license = var.workspace_license
}
