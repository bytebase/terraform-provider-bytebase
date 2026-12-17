# Switching from terraform.local? See ../../migration/3.26.0.md before init.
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

resource "bytebase_setting" "approval_flow" {
  name = "settings/WORKSPACE_APPROVAL"
  approval_flow {
    rules {
      flow {
        title       = "Project Owner -> DBA -> Admin"
        description = "Need DBA and workspace admin approval"

        # Approval flow following the step order.
        roles = [
          "roles/projectOwner",
          "roles/workspaceDBA",
          "roles/workspaceAdmin"
        ]
      }

      source    = "CHANGE_DATABASE"
      condition = "resource.environment_id == \"prod\" && statement.affected_rows >= 100"
    }

    rules {
      flow {
        title = "Fallback rule 1"

        # Approval flow following the step order.
        roles = [
          "roles/projectOwner"
        ]
      }

      condition = "resource.project_id == \"new-project\""
    }

    rules {
      flow {
        title = "Fallback rule 2"

        # Approval flow following the step order.
        roles = [
          "roles/workspaceDBA"
        ]
      }

      condition = "true"
    }
  }
}
