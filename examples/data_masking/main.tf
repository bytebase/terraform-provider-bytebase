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

# Import the workspace policy first (see README). This is a complete replacement.
# Keep the five IDs seeded by Bytebase 3.26.0, not just the rules being edited.
resource "bytebase_policy" "masking" {
  type = "MASKING_RULE"

  global_masking_policy {
    # Match the bb.email tag in the condition, not as the rule's action.
    # Hash email addresses consistently within each query.
    rules {
      id        = "bb-default-email"
      title     = "Hash email addresses"
      condition = "resource.semantic_type == \"bb.email\""
      algorithm {
        sha256_mask {}
      }
    }

    rules {
      id        = "bb-default-phone"
      title     = "Mask Phone"
      condition = "resource.semantic_type == \"bb.phone\""
      algorithm {
        inner_outer_mask {
          type         = "INNER"
          prefix_len   = 0
          suffix_len   = 4
          substitution = "*"
        }
      }
    }

    rules {
      id        = "bb-default-credit-card"
      title     = "Mask Credit Card"
      condition = "resource.semantic_type == \"bb.credit_card\""
      algorithm {
        inner_outer_mask {
          type         = "INNER"
          prefix_len   = 0
          suffix_len   = 4
          substitution = "*"
        }
      }
    }

    rules {
      id        = "bb-default-bank-account"
      title     = "Mask Bank Account"
      condition = "resource.semantic_type == \"bb.bank_account\""
      algorithm {
        inner_outer_mask {
          type         = "INNER"
          prefix_len   = 0
          suffix_len   = 4
          substitution = "*"
        }
      }
    }

    # Use the legacy equivalent of the seeded full_mask on the last rule.
    rules {
      id            = "bb-default-semantic-type"
      title         = "Mask All Tagged Columns"
      condition     = "resource.semantic_type != \"\""
      semantic_type = "bb.default"
    }
  }
}
