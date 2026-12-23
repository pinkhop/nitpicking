# 28. Commands: `claim`


## `claim list`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> claim list [--state <open|deferred|closed>...] [--label <filter>...] [--priority <P0..P4>...] [--parent <ticket_id>] [--ancestors <none|some>] [--descendants <none|some>] [--ready | --not-ready] [--created-by <author>] [--order-by <spec>...] [shared-flags]`

**NP-CMD-CLAIM-001:** `claim list` MUST list all active local claims matching the supplied filters while omitting all `claim_token` values (`NP-CLAIMS-006`):

1.  **Validation:** Accept optional `--state <open|deferred|closed>...`, `--label <filter>...`, `--priority <P0..P4>...`, `--parent <ticket_id>`, `--ancestors <none|some>`, `--descendants <none|some>`, `--ready | --not-ready`, `--created-by <author>`, and repeatable `--order-by <spec>` (`NP-TYPES-013`). Each filter flag MUST follow the validation, prefix, existence, conflict, dangling-parent, and `parent_cycle` rules defined in `NP-CMD-QUERY-001` (`--claimed` / `--unclaimed` are excluded because `claim list` returns only claimed tickets).
2.  **Effect:** Select all non-deleted tickets from the read model (`NP-READINESS-001`) with `claimed == true` matching all distinct filter dimensions under AND semantics (`NP-CMD-QUERY-001`: repeated `--state` and `--priority` values match any listed value; repeated `--label` values combine under AND semantics).
3.  **Output (`nit`):** Write a JSON array of `<ClaimEntry>` objects (`NP-NIT-009`, `NP-NIT-012`) to `stdout` (`[]` when none match), ordered per `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted).
4.  **Output (`nitpicking`):** When matching claimed tickets exist, display every matching ticket with its canonical ID, priority, state, title, claim author, and claim time (`NP-TYPES-005`–`008`), omitting all `claim_token` values (`NP-CLAIMS-006`), and using `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted) for initial row order when `--order-by` is supplied while presentation and interactive display order remain governed by `NP-NITPICKING-008`. When zero tickets match, display no ticket as a match and SHOULD indicate that no active claims matched.


## `claim acquire`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> claim acquire <ticket_id> [--label <filter>...] [--parent <ticket_id>] [--ancestors <none|some>] [--descendants <none|some>] [--state <open|deferred|closed>...] [--priority <P0..P4>...] [--ready | --not-ready] [--created-by <author>] [shared-flags]`

**NP-CMD-CLAIM-002:** `claim acquire` MUST acquire an exclusive local claim on `<ticket_id>`:

1.  **Validation:** Require positional `<ticket_id>` (`NP-TYPES-001`) and a valid acting caller identity (`NP-FLAGS-002`). Accept optional guardrail filters `--label <filter>...`, `--parent <ticket_id>`, `--ancestors <none|some>`, `--descendants <none|some>`, `--state <open|deferred|closed>...`, `--priority <P0..P4>...`, `--ready | --not-ready`, and `--created-by <author>` (`--claimed` / `--unclaimed` are excluded because acquiring a claim on an already-claimed ticket fails with `claim_conflict`). Each guardrail flag MUST follow the validation, prefix, existence, conflict, dangling-parent, and `parent_cycle` rules defined in `NP-CMD-QUERY-001`, composing distinct guardrail dimensions under AND semantics (OR within repeated `--state` and `--priority`, AND within repeated `--label`). Any prefix mismatch across `<ticket_id>`, `--parent <ticket_id>`, `--prefix` / `NP_PREFIX`, or the resolved workspace MUST fail with `prefix_mismatch` (exit code `5`, per `NP-FLAGS-003`–`005`); a missing or deleted `<ticket_id>` or `--parent <ticket_id>` MUST fail with `not_found` (exit code `3`); failing any supplied guardrail MUST fail with `validation_error` (exit code `2`) without creating a claim.
2.  **Effect:** Atomically create a local claim with a fresh unpredictable `claim_token` (`NP-RANDOMNESS-001`–`002`), `claim_author`, and floored UTC `claimed_at` (`NP-TYPES-005`–`008`, `NP-CONCURRENCY-002`).
3.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"ticket_id": "<canonical_id>", "claim_token": "<secret>", "claim_author": "<author>", "claimed_at": "<timestamp>"}` (`NP-TYPES-005`–`008`).
4.  **Output (`nitpicking`):** Display the claimed ticket's canonical ID, the claim time (`NP-TYPES-005`–`008`), and the one-time secret `claim_token` (`NP-CLAIMS-006`, `NP-NITPICKING-008`).

| Condition | Category | Exit Code |
| --- | --- | --- |
| `<ticket_id>` fails any supplied guardrail filter, or any guardrail flag is invalid, duplicate, or conflicting (including `--parent` + `--ancestors=none` or `--ready` + `--not-ready`) | `validation_error` | `2` |
| `<ticket_id>` or `--parent <ticket_id>` does not exist or is deleted | `not_found` | `3` |
| Prefix mismatch across `<ticket_id>`, `--parent <ticket_id>`, `--prefix` / `NP_PREFIX`, or the resolved workspace | `prefix_mismatch` | `5` |


## `claim next`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> claim next [--label <filter>...] [--parent <ticket_id>] [--ancestors <none|some>] [--priority <P0..P4>...] [--created-by <author>] [shared-flags]`

**NP-CMD-CLAIM-003:** `claim next` MUST select and claim the highest-priority ready ticket matching the supplied filters:

1.  **Validation:** Require a valid acting caller identity (`NP-FLAGS-002`). Accept optional `--label <filter>...`, `--parent <ticket_id>`, `--ancestors <none|some>`, `--priority <P0..P4>...`, and `--created-by <author>`. Each filter flag MUST follow the validation, prefix, existence, conflict, dangling-parent, and `parent_cycle` rules defined in `NP-CMD-QUERY-001` (`--descendants`, `--state`, `--claimed` / `--unclaimed`, and `--ready` / `--not-ready` are excluded because ready tickets are always `open`, unclaimed, leaf-only, and ready). Fail with `no_ready_ticket` (exit code `6`) if zero matching ready tickets exist in the resolved workspace (distinct from `not_found`, exit code `3`, when no workspace is found or `--parent <ticket_id>` does not exist or is deleted).
2.  **Effect:** Atomically select and claim the first non-deleted ticket whose `ready` is `true` and that satisfies all supplied filters under AND semantics (`NP-CMD-QUERY-001`: OR within repeated `--priority`, AND within repeated `--label`) in default ticket order (`NP-ORDERING-001`, `NP-CONCURRENCY-002`), generating a fresh unpredictable `claim_token` (`NP-RANDOMNESS-001`–`002`), `claim_author`, and floored UTC `claimed_at` (`NP-TYPES-005`–`008`).
3.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"ticket_id": "<canonical_id>", "claim_token": "<secret>", "claim_author": "<author>", "claimed_at": "<timestamp>"}` (`NP-TYPES-005`–`008`).
4.  **Output (`nitpicking`):** Display the claimed ticket's canonical ID, the claim time (`NP-TYPES-005`–`008`), and the one-time secret `claim_token` (`NP-CLAIMS-006`, `NP-NITPICKING-008`).


## `claim release`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> claim release <ticket_id> --claim-token <token> [shared-flags]`

**NP-CMD-CLAIM-004:** `claim release` MUST release an active local claim when authorized by `<ticket_id>` and `--claim-token` without emitting `claim_token` (`NP-CLAIMS-006`):

1.  **Validation:** Require positional `<ticket_id>` (`NP-TYPES-001`) and required flag `--claim-token <token>` (`NP-FLAGS-007`). It MUST NOT require `--author` or `NP_AUTHOR` (`NP-FLAGS-002`). Omitting `--claim-token` MUST fail with `validation_error` (`NP-HELP-002`, `NP-ERRORS-001`).
2.  **Effect:** Atomically remove the local claim from `<ticket_id>`.
3.  **Output (`nit`):** Write a JSON object (`{}` at minimum, `NP-NIT-012`) to `stdout`.
4.  **Output (`nitpicking`):** Confirm that the claim was released (with canonical ticket ID if displayed, without revealing any `claim_token`, per `NP-CLAIMS-006` and `NP-NITPICKING-008`).

**Note:** `claim release` is intentionally non-idempotent: retrying a release after a lost response fails with `claim_conflict` because the claim is no longer active.


## `claim break`

- **Availability:** `nitpicking`
- **Synopsis:** `nitpicking claim break <ticket_id> [shared-flags]`

**NP-CMD-CLAIM-005:** `nitpicking claim break` MUST require positional `<ticket_id>` (`NP-TYPES-001`), MUST NOT require `--author` or `NP_AUTHOR` (`NP-FLAGS-002`), and MUST fail with `not_found` if `<ticket_id>` does not exist or is deleted:

1.  **Active Claim Present:** Atomically remove the active local claim without requiring a token, and report on `stdout` that the claim was broken along with the ticket's canonical ID and the prior claim's author and claim time (`NP-TYPES-005`–`008`, `NP-NITPICKING-008`), without revealing any `claim_token` (`NP-CLAIMS-006`).
2.  **No Active Claim:** Succeed idempotently (`NP-EXIT-CODES-003`) and report on `stdout` that the ticket had no active claim (with canonical ticket ID if displayed, per `NP-NITPICKING-008`).
