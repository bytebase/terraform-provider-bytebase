# Mask tagged columns

New Bytebase 3.26 workspaces start with five global rules. [main.tf](main.tf)
keeps their IDs and order, changes email masking to SHA-256 and uses the
legacy `bb.default` action for the equivalent final full mask. No setup
example is required.

| Column tag | First matching rule | Result |
| --- | --- | --- |
| `bb.email` | `bb-default-email` | SHA-256 hash with a new salt per query |
| `bb.phone` | `bb-default-phone` | Show the last four characters |
| `bb.credit_card` | `bb-default-credit-card` | Show the last four characters |
| `bb.bank_account` | `bb-default-bank-account` | Show the last four characters |
| Any other nonempty tag | `bb-default-semantic-type` | Full masking via `bb.default` |

The last-four rules fully mask strings of four characters or fewer.
Untagged columns do not match. The last rule takes precedence over an
algorithm attached to a custom semantic type.

Use `bb.email` and similar tags on columns and in rule **conditions**.
Putting `semantic_type = "bb.email"` on a rule instead would stop evaluation
without masking the value. For a legacy action, use `bb.default`,
`bb.default-partial` or a custom type with a masking algorithm.

## Inspect the policy first

Use a test workspace with masking enabled. Terraform writes the **entire
ordered list**, even when the plan says `create`. A create can overwrite
existing rules without showing them in the plan.

If another Terraform configuration already manages the policy, edit that
configuration instead. Otherwise, [configure authentication](../README.md#run-an-example)
and run the following in this directory. Replace `WORKSPACE_ID` with your
Bytebase workspace ID. Skip the import and state inspection only if you
have confirmed there is no policy.

```sh
terraform init
terraform import bytebase_policy.masking 'workspaces/WORKSPACE_ID/policies/MASKING_RULE'
terraform state show bytebase_policy.masking
```

Import populates state, **not** HCL. Compare the rules with [main.tf](main.tf)
and include all rules you want to keep, preserving their order. For an
existing custom policy, adapt just the email rule rather than replacing
the list. If fallback rules share an ID, [resolve the duplicates](../../migration/3.26.0.md#keep-or-extend-your-masking-rules)
in a separate ID-only apply before making other changes.

## Try it

1. Run `terraform validate` and `terraform plan`. Review the full policy,
   then run `terraform apply` only if the changes are intentional.
2. Tag test columns in Bytebase or edit the corresponding `columns` blocks
   in your existing `bytebase_database` catalog. Built-in tags need no
   `bytebase_setting` declaration.

   ```hcl
   columns {
     name          = "email"
     semantic_type = "bb.email"
   }
   columns {
     name          = "phone"
     semantic_type = "bb.phone"
   }
   ```

3. Apply any catalog edits, then query the tagged columns as a user without
   a masking exemption. Compare the results with the table and run
   `terraform plan` again to check for unexpected changes.
