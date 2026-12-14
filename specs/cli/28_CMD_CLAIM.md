# 28. Commands: `claim`


## `claim list`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> claim list [--state <open|deferred|closed>...] [--label <filter>...] [--priority <P0..P4>...] [--order-by <spec>...] [shared-flags]`

**NP-CMD-CLAIM-001:** `claim list` MUST list all active local claims matching the supplied filters while omitting all `claim_token` values (`NP-CLAIMS-006`):

1.  **Validation:** Accept repeatable `--state` (`open`, `deferred`, `closed`), repeatable `--priority` (`NP-TYPES-003`), repeatable `--label` (`NP-TYPES-012`), and repeatable `--order-by <spec>` (`NP-TYPES-013`). Reject invalid values with `validation_error`.
2.  **Effect:** Select all non-deleted tickets from the read model (`NP-READINESS-001`) with `claimed == true` matching all distinct filter dimensions under AND semantics (repeated `--state` and `--priority` values match any listed value; repeated `--label` values combine under AND semantics).
3.  **Output (`nit`):** Write a JSON array of `<ClaimEntry>` objects (`NP-NIT-009`, `NP-NIT-012`) to `stdout` (`[]` when none match), ordered per `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted).
4.  **Output (`nitpicking`):** When matching claimed tickets exist, display every matching ticket with its canonical ID, priority, state, title, claim author, and claim time (`NP-TYPES-005`–`008`), omitting all `claim_token` values (`NP-CLAIMS-006`), and using `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted) for initial row order when `--order-by` is supplied while presentation and interactive display order remain governed by `NP-NITPICKING-008`. When zero tickets match, display no ticket as a match and SHOULD indicate that no active claims matched.


## `claim acquire`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> claim acquire <ticket_id> [--label <filter>...] [shared-flags]`

**NP-CMD-CLAIM-002:** `claim acquire` MUST acquire an exclusive local claim on `<ticket_id>`:

1.  **Validation:** Require positional `<ticket_id>` (`NP-TYPES-001`) and a valid acting caller identity (`NP-FLAGS-002`), and accept zero or more repeatable `--label <filter>` guardrail filters (`NP-TYPES-012`).
2.  **Effect:** Atomically create a local claim with a fresh unpredictable `claim_token` (`NP-RANDOMNESS-001`–`002`), `claim_author`, and floored UTC `claimed_at` (`NP-TYPES-005`–`008`, `NP-CONCURRENCY-002`).
3.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"ticket_id": "<canonical_id>", "claim_token": "<secret>", "claim_author": "<author>", "claimed_at": "<timestamp>"}` (`NP-TYPES-005`–`008`).
4.  **Output (`nitpicking`):** Display the claimed ticket's canonical ID, the claim time (`NP-TYPES-005`–`008`), and the one-time secret `claim_token` (`NP-CLAIMS-006`, `NP-NITPICKING-008`).

| Condition | Category | Exit Code |
| --- | --- | --- |
| `<ticket_id>` fails any supplied `--label` guardrail filter | `validation_error` | `2` |


## `claim next`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> claim next [--label <filter>...] [shared-flags]`

**NP-CMD-CLAIM-003:** `claim next` MUST select and claim the highest-priority ready ticket matching the supplied label filters:

1.  **Validation:** Require a valid acting caller identity (`NP-FLAGS-002`) and accept zero or more repeatable `--label <filter>` filters (`NP-TYPES-012`), failing with `validation_error` if invalid. Fail with `no_ready_ticket` if zero matching ready tickets exist in the resolved workspace (distinct from `not_found` when no workspace is found).
2.  **Effect:** Atomically select and claim the first non-deleted ticket whose `ready` is `true` and that satisfies all supplied `--label` filters under AND semantics in default ticket order (`NP-ORDERING-001`, `NP-CONCURRENCY-002`), generating a fresh unpredictable `claim_token` (`NP-RANDOMNESS-001`–`002`), `claim_author`, and floored UTC `claimed_at` (`NP-TYPES-005`–`008`).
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
