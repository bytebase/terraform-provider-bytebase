terraform {
  required_version = ">= 1.11"
  required_providers {
    bytebase = {
      version = "3.26.0"
      # For local development, please use "terraform.local/bytebase/bytebase" instead
      source = "registry.terraform.io/bytebase/bytebase"
    }
  }
}

provider "bytebase" {
  # You need to replace the account and key with your Bytebase service account.
  service_account = "terraform@service.bytebase.com"
  service_key     = "bbs_BxVIp7uQsARl8nR92ZZV"
  # The Bytebase service URL. You can use the external URL in production.
  # Check the docs about external URL: https://www.bytebase.com/docs/get-started/install/external-url
  url = "https://bytebase.example.com"
}

data "bytebase_policy" "masking_exemption_policy" {
  parent = "projects/project-sample"
  type   = "MASKING_EXEMPTION"
}

output "masking_exemption_policy" {
  value = data.bytebase_policy.masking_exemption_policy
}

data "bytebase_policy" "global_masking_policy" {
  # parent defaults to workspace when not specified.
  type = "MASKING_RULE"
}

output "global_masking_policy" {
  value     = data.bytebase_policy.global_masking_policy
  sensitive = true
}

resource "bytebase_policy" "review_rules" {
  parent = "projects/project-sample"
  type   = "REVIEW_RULE"

  review_rule_policy {
    # This is the complete enabled set, not additions to the workspace policy.
    # SYNTAX must be included for any standard review rule to run.
    rules = ["SYNTAX", "REQUIRE_WHERE", "REQUIRE_PRIMARY_KEY"]
  }
}

data "bytebase_policy" "review_rules" {
  parent     = "projects/project-sample"
  type       = "REVIEW_RULE"
  depends_on = [bytebase_policy.review_rules]
}

data "bytebase_policy_list" "project" {
  parent     = "projects/project-sample"
  depends_on = [bytebase_policy.review_rules]
}

output "review_rules" {
  value = data.bytebase_policy.review_rules.review_rule_policy
}

output "project_policy_types" {
  value = [for policy in data.bytebase_policy_list.project.policies : policy.type]
}
