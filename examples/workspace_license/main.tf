terraform {
  required_version = ">= 1.11"
  required_providers {
    bytebase = {
      source  = "bytebase/bytebase"
      version = "3.26.0"
    }
  }
}

provider "bytebase" {}

variable "workspace_license" {
  description = "Bytebase license key. Leave unset to preserve the installed license."
  type        = string
  sensitive   = true
  ephemeral   = true
  default     = null
}

resource "bytebase_workspace" "current" {
  license = var.workspace_license
}

output "subscription_plan" {
  value = bytebase_workspace.current.subscription[0].plan
}
