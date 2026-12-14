# 26. Commands: `ticket`


## `ticket create`

- **Availability:** `nitpicking`, `nit`
- **Synopsis (nit):** `nit ticket create [--claim | --no-claim] [shared-flags]`
- **Synopsis (nitpicking):** `nitpicking ticket create [--title <text>] [--description <text>] [--acceptance-criteria <text>] [--priority <P0..P4>] [--state <open|deferred>] [--parent <ticket_id>] [--label <key:value>...] [--claim | --no-claim] [content-input] [shared-flags]`

**NP-CMD-TICKET-001:** `ticket create` MUST require a valid acting caller identity (`NP-FLAGS-002`), accept the optional boolean flag `--claim` (default `false`; `NP-FLAGS-009`), and accept ticket fields (`stdin` JSON object in `nit` per `NP-NIT-002`–`003`; canonical authoring flags `--title`, `--description`, `--acceptance-criteria`, `--priority`, `--state`, `--parent`, and repeatable `--label`, optionally paired with an alternative authoring mechanism, in `nitpicking` per `NP-NITPICKING-002`–`004`):

- `title` (`--title <text>` in `nitpicking`): required non-null string once input collection completes (`NPB1-TYPE-006`).
- `description` (`--description <text>` in `nitpicking`): optional string (`null` allowed in `nit` JSON); absent or `null` defaults to `""` (`NPB1-TYPE-006`).
- `acceptance_criteria` (`--acceptance-criteria <text>` in `nitpicking`): optional string (`null` allowed in `nit` JSON); absent or `null` defaults to `""` (`NPB1-TYPE-006`).
- `priority` (`--priority <P0..P4>` in `nitpicking`): optional non-null priority (`NP-TYPES-003`); defaults to `"P2"`.
- `state` (`--state <open|deferred>` in `nitpicking`): optional non-null state, `"open"` or `"deferred"`; defaults to `"open"`.
- `parent` (`--parent <ticket_id>` in `nitpicking`): optional `TicketID` string (`null` allowed in `nit` JSON); absent or `null` creates a root ticket. Any non-null `parent` participates in prefix-aware workspace discovery (`NP-FLAGS-003`–`006`) and MUST satisfy `NP-HIERARCHY-004`.
- `labels` (repeatable `--label <key:value>` in `nitpicking`, each split on the first ASCII `:` into `key` and `value` per `NP-TYPES-014`): optional non-null collection of `key:value` pairs satisfying `NPB1-TYPE-008` and `NP-NIT-007`; defaults to empty.

| Condition | Category | Exit Code |
| --- | --- | --- |
| `state` set to `"closed"`, unknown `nit` JSON key, or duplicate label keys (ASCII case-insensitive) | `validation_error` | `2` |
| `parent` fails `NP-HIERARCHY-004` preconditions 2–6 (undefined depth, depth limit, closed ancestor, or blocking edge) | `validation_error` | `2` |

**NP-CMD-TICKET-002:** On validation success, `ticket create` MUST atomically create the ticket and emit its receipt:

1.  **Effect:** Generate an unpredictable unique canonical `TicketID` (`NPB1-TYPE-003`, `NP-RANDOMNESS-003`) colliding with neither any non-deleted ticket nor any tombstoned ticket in the workspace, and append `ticket_create` (`causal_parent: null`, `wall_time_ms` equal to current floored UTC milliseconds) followed by one `label_set` (`causal_parent` equal to the new `ticket_create.op_id`) per supplied label (`NP-WRITES-001`–`011`). When `--claim` is `true`, atomically acquire an active local claim (`NP-CLAIMS-001`–`004`, `NP-RANDOMNESS-001`–`002`) for the acting caller identity with no observable window in which the ticket is visible as unclaimed.
2.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"ticket_id": "<canonical_id>", "created_at": "<timestamp>"}` when `--claim` is `false`, or `{"ticket_id": "<canonical_id>", "created_at": "<timestamp>", "claim_token": "<secret>", "claim_author": "<author>", "claimed_at": "<timestamp>"}` when `--claim` is `true` (`NP-TYPES-005`–`008`, `NP-CLAIMS-006`).
3.  **Output (`nitpicking`):** Display the created ticket's canonical ID and creation time (`NP-TYPES-005`–`008`, `NP-NITPICKING-008`), plus the claim author, the claim time, and the one-time secret `claim_token` when `--claim` is `true` (`NP-CLAIMS-006`).


## `ticket show`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> ticket show <ticket_id> [--include-comments | --no-include-comments] [shared-flags]`

**NP-CMD-TICKET-003:** `ticket show` MUST display the complete read-model record for a single non-deleted ticket while omitting any `claim_token` (`NP-CLAIMS-006`):

1.  **Validation:** Require positional `<ticket_id>` (`NP-TYPES-001`) and accept optional `--include-comments` (default `false`; `NP-FLAGS-009`). Fail with `not_found` if `<ticket_id>` does not exist or is deleted (`NP-WRITES-013`).
2.  **Effect:** Read the full ticket record from the read model (`NP-READINESS-001`), exposing any durable or virtual `np-*` labels present on the ticket alongside user-defined labels.
3.  **Output (`nit`):** Write a `<Ticket>` JSON object (`NP-NIT-008`, `NP-NIT-012`) to `stdout`, where `comments` elements are summary objects (`comment_id`, `author`, `created_at`, `possibly_diverged_slots`, omitting `body`) by default or full comment objects (`comment_id`, `author`, `body`, `created_at`, `possibly_diverged_slots`) when `--include-comments` is `true`.
4.  **Output (`nitpicking`):** Display the ticket's canonical ID, title, and state by default, and make obtainable all remaining detail facts — priority, creating author, creation time (`NP-TYPES-005`–`008`), child count, description (when non-empty), acceptance criteria (when non-empty), canonical parent ID (when set), all labels (including any durable or virtual `np-*` labels), readiness status and any active reasons the ticket is not ready, claim status (plus claim author and claim time when claimed, without revealing any `claim_token` per `NP-CLAIMS-006`), active blocking and related relationships distinguished by type (omitting deleted targets, with canonical ticket IDs), and all comments (each comment's canonical ID, author, creation time, and any possibly diverged slots per `NPB1-REDUCE-009` when non-empty, plus its body when `--include-comments` is `true`) — with default versus on-request visibility governed by `NP-NITPICKING-008`.


## `ticket update`

- **Availability:** `nitpicking`, `nit`
- **Synopsis (nit):** `nit ticket update <ticket_id> [shared-flags]`
- **Synopsis (nitpicking):** `nitpicking ticket update <ticket_id> [--title <text>] [--description <text> | --clear-description] [--acceptance-criteria <text> | --clear-acceptance-criteria] [--priority <P0..P4>] [--parent <ticket_id> | --clear-parent] [content-input] [shared-flags]`

**NP-CMD-TICKET-004:** `ticket update` MUST require positional `<ticket_id>` (`NP-TYPES-001`) and a valid acting caller identity (`NP-FLAGS-002`), accept partial field updates over `title`, `description`, `acceptance_criteria`, `priority`, and `parent` (`stdin` JSON patch object in `nit` per `NP-NIT-002`–`003`; canonical authoring and tri-state clear flags `--title`, `--description` / `--clear-description`, `--acceptance-criteria` / `--clear-acceptance-criteria`, `--priority`, and `--parent` / `--clear-parent`, optionally paired with an alternative authoring mechanism, in `nitpicking` per `NP-NITPICKING-002`–`004`), and enforce the following rules:

1.  **Patch Completeness and Unknown Keys:** Reject an empty patch (zero fields supplied once input collection completes) or any unknown key.
2.  **`nit` JSON Nullability:** `title` and `priority` MUST reject `null`. `description` and `acceptance_criteria` MUST accept a string or `null`, with both `""` and `null` clearing the field to canonical `""` (`NPB1-TYPE-006`). `parent` MUST accept a `TicketID` string or `null`, with `null` clearing `parent` to `null` and `""` failing validation.
3.  **`nitpicking` Flag Tri-State Semantics:** Omitting a field keeps its current value. `--clear-description` or `--description ""` clears `description` to canonical `""`; `--clear-acceptance-criteria` or `--acceptance-criteria ""` clears `acceptance_criteria` to canonical `""`; `--clear-parent` clears `parent` to `null`; and `--parent ""` MUST fail validation. Passing both a setter flag and its corresponding `--clear-*` flag in the same invocation, or attempting to clear non-nullable `title` or `priority`, MUST fail validation.
4.  **Hierarchy and Claims:** Any non-null `parent` participates in prefix-aware workspace discovery (`NP-FLAGS-003`–`006`) and MUST satisfy `NP-HIERARCHY-004`. Updating a claimed ticket MUST succeed without a claim token (`NP-CLAIMS-004`).

| Condition | Category | Exit Code |
| --- | --- | --- |
| Empty patch, unknown JSON key, `null` on `title` or `priority`, `--parent ""` or `parent: ""`, or conflicting setter and `--clear-*` flags | `validation_error` | `2` |
| Non-null `parent` fails `NP-HIERARCHY-004` preconditions 2–6 | `validation_error` | `2` |

**NP-CMD-TICKET-005:** Once `NP-CMD-TICKET-004` validation passes, `ticket update` MUST apply the update and produce output as follows:

1.  **Effect:** If every supplied field already equals the ticket's current exact value, execute as an idempotent no-op (`NP-WRITES-012`: zero operations emitted, zero HLC advancement). Otherwise, atomically append one `field_update` operation per changed field (`causal_parent` equal to the winning end of that field's slot per `NP-WRITES-004`) (`NP-WRITES-001`–`011`).
2.  **Output (`nit`):** Write a JSON object (`{}` at minimum, `NP-NIT-012`) to `stdout`.
3.  **Output (`nitpicking`):** Confirm that the update succeeded (with canonical ticket ID if displayed, per `NP-NITPICKING-008`).


## `ticket delete`

- **Availability:** `nitpicking`
- **Synopsis:** `nitpicking ticket delete <ticket_id> [--children <delete|detach>] [--claim-token <token>] [shared-flags]`

**NP-CMD-TICKET-006:** `nitpicking ticket delete` MUST require positional `<ticket_id>` (`NP-TYPES-001`) and a valid acting caller identity (`NP-FLAGS-002`), accept optional `--children <delete|detach>` and optional opaque `--claim-token <token>` (`NP-FLAGS-007`), and permit deleting a non-deleted ticket in any state (`open`, `deferred`, or `closed`):

1.  **Leaf Tickets:** If `<ticket_id>` has zero non-deleted children, any valid `--children` value MAY be supplied and MUST be ignored.
2.  **Post-Deletion Invisibility:** Upon deletion, `<ticket_id>` (and any deleted descendants) MUST obey `NP-WRITES-013` (permanently invisible, local claims removed, internal CRDT tombstones preserved, no edge cleanup on unrelated tickets).
3.  **Output (`nitpicking`):** Confirm that the ticket was permanently deleted (with canonical ticket ID if displayed, per `NP-NITPICKING-008`) and, whenever `<ticket_id>` had one or more non-deleted children, convey whether children were deleted or detached.

| Condition | Category | Exit Code |
| --- | --- | --- |
| `--children` value other than `delete` or `detach` | `validation_error` | `2` |
| `<ticket_id>` has one or more non-deleted children and `--children` is omitted; `stderr` MUST provide actionable guidance on choosing child handling (`NP-NITPICKING-006`) | `validation_error` | `2` |

**NP-CMD-TICKET-007:** When `<ticket_id>` has one or more non-deleted children, `nitpicking ticket delete` MUST require `--children <delete|detach>` — failing with `validation_error` if omitted — and execute atomically per `NP-HIERARCHY-001`–`002` and `NP-WRITES-002`–`011`:

1.  **`--children delete`:** Authorize `<ticket_id>`'s own claim first under `NP-CMD-TICKET-006`. If any non-deleted descendant of `<ticket_id>` holds an active local claim, fail atomically with `claim_conflict` identifying every conflicting claimed descendant by canonical `TicketID` on `stderr` (`NP-NITPICKING-006`) without modifying any ticket or claim. Otherwise, atomically emit one `ticket_delete` operation per ticket (for `<ticket_id>` and every non-deleted descendant, each carrying its own `observed_leaf_ops`) and remove their local claims.
2.  **`--children detach`:** Atomically emit `field_update(parent=null)` for every direct non-deleted child (succeeding even when a child is claimed per `NP-CLAIMS-004`) before `ticket_delete` on `<ticket_id>`, removing `<ticket_id>`'s local claim if any.


## `ticket history`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> ticket history <ticket_id> [shared-flags]`

**NP-CMD-TICKET-008:** `ticket history` MUST return the immutable audit history for a single non-deleted ticket:

1.  **Validation:** Require positional `<ticket_id>` (`NP-TYPES-001`). Fail with `not_found` if `<ticket_id>` does not exist or is deleted (`NP-WRITES-013`).
2.  **Effect:** Read the immutable audit history from the operation set (`NPB1-REDUCE-006` item 2), ordered by 4-tuple operation stamp (`NPB1-MODEL-003`) ascending and excluding all local claim acquisitions, releases, and breaks.
3.  **Output (`nit`):** Write a JSON array of audit entry objects (`NP-NIT-012`) to `stdout`, each containing at minimum `op_id` (string), `op_type` (string), `author` (string), `wall_time` (timestamp string per `NP-TYPES-005`–`008`), and `payload` (JSON object):
    - `ticket_create`: `{"title": <string>, "description": <string>, "acceptance_criteria": <string>, "priority": <"P0".."P4">, "state": <"open"|"deferred">, "parent": <canonical_id|null>}`
    - `field_update`: `{"field": <"title"|"description"|"acceptance_criteria"|"priority"|"parent">, "value": <string|null>}`
    - `state_set`: `{"state": <"open"|"deferred"|"closed">}`
    - `label_set`: `{"key": <string>, "value": <string>}`
    - `label_remove`: `{"key": <string>}`
    - `blocking_set`: `{"target_id": <canonical_id>, "direction": <"blocked_by"|"blocks"|"none">}` (projected from `<ticket_id>`'s perspective per `NPB1-REDUCE-006` item 2, where `"blocked_by"` means `<ticket_id>` is blocked by `target_id`, `"blocks"` means `<ticket_id>` blocks `target_id`, and `"none"` clears blocking between the pair)
    - `related_set`: `{"target_id": <canonical_id>, "state": <"present"|"absent">}` (projected from `<ticket_id>`'s perspective per `NPB1-REDUCE-006` item 2)
    - `comment_add`: `{"comment_id": <string>, "body": <string>, "observed_slot_ops": [<op_id>, ...]}`
    - `branch_dismiss`: `{"dismissed_op_id": <string>}` (the dismissed operation's `op_id`, projected onto `<ticket_id>` for both ticket-scoped and incident pair-scoped dismissed operations per `NPB1-REDUCE-006` item 2)
4.  **Output (`nitpicking`):** Display, for every audit entry affecting the ticket, what kind of operation occurred, its author, its timestamp (`NP-TYPES-005`–`008`), and its semantic details (such as initial fields, changed field and value, target state, label key and value, relationship type and canonical peer ticket ID, canonical comment ID and body, or the dismissed operation), with the low-level operation ID available by default or on request (`NP-NITPICKING-008`).


## `ticket progress`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> ticket progress <ticket_id> [shared-flags]`

**NP-CMD-TICKET-009:** `ticket progress` MUST compute descendant completion counts for a single non-deleted ticket:

1.  **Validation:** Require positional `<ticket_id>` (`NP-TYPES-001`). Fail with `not_found` if `<ticket_id>` does not exist or is deleted.
2.  **Effect:** Count all non-deleted descendants of `<ticket_id>` (`NP-HIERARCHY-001`–`002`) partitioned by state (`open`, `deferred`, `closed`), `total` non-deleted descendant count, and `descendants_closed` (`true` if and only if `total > 0` and `open == 0` and `deferred == 0`, regardless of `<ticket_id>`'s own state).
3.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"ticket_id": "<canonical_id>", "open": <int>, "deferred": <int>, "closed": <int>, "total": <int>, "descendants_closed": <bool>}`.
4.  **Output (`nitpicking`):** Display the ticket's canonical ID, its open, deferred, closed, and total non-deleted descendant counts, and whether all descendants are closed (`NP-NITPICKING-008`).
