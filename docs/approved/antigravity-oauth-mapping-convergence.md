---
title: Antigravity OAuth mapping convergence
status: pending
approved_by: pending
created: 2026-12-14
---

## Scope

Apply the same 21-entry Gemini mapping to Antigravity OAuth accounts regardless
of subscription. Keep the existing model-surface activation contract, supplier
exemptions and pricing checks. No public catalog expansion, subscription
override, group edit, credential rotation or account recovery is authorized.

## Prototype and decision

The prod inventory has 20 OAuth accounts: 3 active, 16 error, 1 inactive.
The existing targeted plan fails closed on the last 17. Do not temporarily
activate them. Extend targeted planning and activation with an explicit opt-in
for non-active Antigravity OAuth rows only. Reject an empty ID set, other
platforms/types, deleted rows, unknown states and supplier-managed rows.
Keep ordinary checks, global apply and release gates active-only.

Use the Go owner for the reviewed mapping, not a runtime override. The new
`antigravity_oauth` scope leaves non-OAuth defaults intact. Exclude Argon and its tiers, Flash 3.8
low/medium/high and the two Nano 2 aliases; add Hydrogen sonar, tiered-high,
tiered-xhigh and Nano Banana 3. Route Flash 3.8 to tiered and Carbon to medium.
Keep Hydrogen and Neon bare names on medium. Do not advertise internal tiers.

## Verification

1. Generate the compiled bundle with `account-model-mapping bundle` and check
   the 21 OAuth entries against the candidate. Never activate a runtime preview.
2. Run `apply-accounts --dry-run` with all inventory IDs and the compiled bundle.
   Baseline: three changes, seventeen missing IDs, zero group edits. With
   opt-in expect all twenty accounted for, no missing IDs and no group edits.
3. Bind type, status, scope, observed mapping and requested IDs to the reviewed
   plan and recheck under lock. Abort on drift. Update only the mapping field
   within credentials. Verify exact readback and unchanged status/schedulability.
4. Require an independently priced and probed compiled bundle, reviewed digest
   and production approval before activation. Verify gateway attribution on a
   schedulable account. Roll back using reviewed prior mappings, never by
   restoring whole credentials or changing account state.
