# 27. Commands: `state`


## Shared State Transition Rules (`close`, `defer`, `undefer`)

**NP-CMD-STATE-001:** Every `state` transition subcommand (`close`, `defer`, `undefer`) MUST enforce the following validation, state-transition, and single-ticket claim rules:

1.  **Caller Identity:** Require a valid acting caller identity (`NP-FLAGS-002`).
2.  **State Independence and Allowed Transitions:** Keep ticket states independent by default on `state defer`, `state undefer`, and CRDT merges (never rejecting a defer or undefer transition merely because a parent or descendant is in another state), while enforcing the local non-closed-descendant guard on `state close` (`NP-CMD-STATE-007`). Enforce irreversible closure: any transition from `closed` (including `closed` -> `closed`) MUST fail with `validation_error`. Disallow same-state transitions: `open` -> `open` or `deferred` -> `deferred` MUST fail with `validation_error`.
3.  **Claimed Target Ticket:** For a claimed target ticket named by `<ticket_id>` (whether or not `--cascade` is set), require its matching `--claim-token <token>` (`NP-FLAGS-007`), checked before any `--cascade` descendant claim scan and failing with `claim_conflict` if absent or mismatched, and release the claim automatically upon transition unless `--retain-claim` is set.
4.  **Unclaimed Target Ticket:** For an unclaimed target ticket named by `<ticket_id>` (whether or not `--cascade` is set), setting `--retain-claim` MUST fail with `validation_error` and passing `--claim-token` MUST fail with `claim_conflict`; `validation_error` takes precedence if both are supplied (`NP-ERRORS-004`). When `--no-retain-claim` is supported (`NP-FLAGS-009`), passing it sets retain-claim to `false` and succeeds on an unclaimed ticket.

**Note:** State transitions are intentionally non-idempotent: retrying `state close` after a lost response fails with `validation_error` because the ticket is already `closed`; the caller confirms the outcome with `ticket show`.

**NP-CMD-STATE-002:** When `--cascade` is set on `state defer` or `state undefer`, starting from `<ticket_id>` transitioning from pre-transition state _S_ (`open` for `defer`, `deferred` for `undefer`) to target state _T_, the command MUST traverse downward through direct non-deleted children (`NP-HIERARCHY-001`–`002`), targeting each child currently in state _S_ and continuing into its children while **stopping descent** at any child whose current state is not _S_. (Cascading on `state close` is governed separately by `NP-CMD-STATE-007`.)

**NP-CMD-STATE-003:** Under `--cascade` on `state defer` or `state undefer` with `--on-claimed fail` (default), if any targeted descendant holds an active local claim, the command MUST fail atomically with `claim_conflict` without modifying any ticket or claim, reporting all claimed descendants across the full state-_S_ cascade subtree without stopping descent beneath claimed descendants. Claimed descendant IDs MUST be sorted in `context.ticket_ids` in `nit` (`NP-NIT-005`) and identified by canonical ID on `stderr` in `nitpicking` (`NP-NITPICKING-006`).

**NP-CMD-STATE-004:** Under `--cascade` on `state defer` or `state undefer` with `--on-claimed skip`, the command MUST skip any claimed targeted descendant, **stop descending** beneath it, and record its canonical `ticket_id` in `skipped_claimed_ids` while transitioning the root and remaining unclaimed branches not beneath a skipped ticket.

**NP-CMD-STATE-005:** On `state defer` and single-ticket `state undefer`, passing `--on-claimed` when `--cascade` is absent (or disabled via `--no-cascade`) has no effect; the implementation MAY reject it with `validation_error`. In `state undefer` batch mode, `--on-claimed` is valid with or without `--cascade` (`NP-CMD-STATE-011`).

**NP-CMD-STATE-006:** Every `state` transition subcommand (`close`, `defer`, `undefer`) MUST produce its `nit` JSON success payload as a JSON object (`NP-NIT-012`) on `stdout` containing at minimum `{"transitioned_ids": [...], "skipped_claimed_ids": [...]}` with both arrays sorted by canonical `ticket_id` ascending (`skipped_claimed_ids` is always `[]` on `state close`). In `nitpicking`, every `state` transition subcommand MUST report the transitioned tickets (and any skipped claimed tickets) using canonical ticket IDs without revealing any `claim_token` (`NP-CLAIMS-006`, `NP-NITPICKING-008`).


## `state close`

- **Availability:** `nitpicking`, `nit`
- **Synopsis (nit):** `nit state close <ticket_id> [--claim-token <token>] [--retain-claim | --no-retain-claim] [--cascade | --no-cascade] [shared-flags]`
- **Synopsis (nitpicking):** `nitpicking state close <ticket_id> [--reason <text>] [--claim-token <token>] [--retain-claim | --no-retain-claim] [--cascade | --no-cascade] [content-input] [shared-flags]`

**NP-CMD-STATE-007:** `state close` MUST transition `<ticket_id>` (and, when `--cascade` is `true`, every non-deleted `open` or `deferred` descendant) to `closed`:

1.  **Validation:** Require positional `<ticket_id>` (`NP-TYPES-001`) and a valid `ClosingReason` (`NP-TYPES-004` — supplied in `nit` via `stdin` JSON `{"closing_reason": "<text>"}` per `NP-NIT-002`–`003`, or in `nitpicking` via `--reason <text>` or an alternative authoring mechanism per `NP-NITPICKING-002`–`004`). Enforce `NP-CMD-STATE-001`: `<ticket_id>` MUST currently be `open` or `deferred`.
2.  **Descendant Guard and Cascade:**
    - When `--cascade` is `false` (default): `state close` MUST succeed only when `<ticket_id>` has zero non-deleted descendants or every non-deleted descendant (`NP-HIERARCHY-001`–`002`) is already `closed`. If any non-deleted `open` or `deferred` descendant exists, `state close` MUST fail with `validation_error` without mutating workspace state.
    - When `--cascade` is `true`: traverse all non-deleted descendants of `<ticket_id>` (`NP-HIERARCHY-001`–`002`, continuing through intermediate `open`, `deferred`, and `closed` descendants) and target every non-deleted descendant currently in state `open` or `deferred`. After authorizing `<ticket_id>`'s own claim per `NP-CMD-STATE-001`, if any targeted non-closed descendant holds an active local claim, `state close --cascade` MUST fail atomically with `claim_conflict` without mutating any ticket or claim, reporting every claimed targeted descendant (`context.ticket_ids` in sorted canonical order in `nit` per `NP-NIT-005`; canonical IDs on `stderr` in `nitpicking` per `NP-NITPICKING-006`).
3.  **Effect:** Atomically emit `state_set("closed")` and an ordinary `comment_add` (`body` equal to the closing reason, with matching `author` and `wall_time_ms`; there is no dedicated closing-reason field on the ticket record) for `<ticket_id>` and every cascaded `open` or `deferred` descendant (`NP-WRITES-001`–`011`). Already-`closed` descendants remain unmodified and are excluded from `transitioned_ids`. Update or release `<ticket_id>`'s claim per `NP-CMD-STATE-001`.
4.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"transitioned_ids": [...], "skipped_claimed_ids": []}` with `transitioned_ids` sorted by canonical `ticket_id` ascending (`NP-CMD-STATE-006`).
5.  **Output (`nitpicking`):** Report every closed ticket using canonical ticket IDs without revealing any `claim_token` (`NP-CLAIMS-006`, `NP-NITPICKING-008`).

| Condition | Category | Exit Code |
| --- | --- | --- |
| Unknown `nit` JSON key | `validation_error` | `2` |
| `<ticket_id>` is already `closed`, `--retain-claim` set on an unclaimed `<ticket_id>`, or `--cascade` is `false` while any non-deleted `open` or `deferred` descendant exists | `validation_error` | `2` |

**Rationale:** Recording the closing reason as an ordinary comment avoids a separate wire field while preserving an audit trail of why each ticket closed. Although requiring a closing comment can feel burdensome on routine completions, coding agents occasionally close tickets mistakenly, and the recorded rationale is invaluable when diagnosing why an agent closed a ticket unexpectedly.


## `state close-completed`

- **Availability:** `nitpicking`
- **Synopsis:** `nitpicking state close-completed [--reason <text>] [--label <filter>...] [--parent <ticket_id>] [--ancestors <none|some>] [--priority <P0..P4>...] [--unclaimed] [--created-by <author>] [--on-claimed <fail|skip>] [--dry-run | --no-dry-run] [shared-flags]`

**NP-CMD-STATE-008:** `nitpicking state close-completed` MUST validate options and select closable parent tickets in a single pass:

1.  **Validation:** Require a valid acting caller identity (`NP-FLAGS-002`). Accept optional `--reason <text>` on both committed and `--dry-run` invocations: when omitted, the default closing reason SHOULD be `Closed because all descendant tickets are closed.` (implementations MAY use another descriptive non-empty value satisfying `NP-TYPES-004`); when explicitly supplied, `--reason <text>` MUST be validated per `NP-TYPES-004`, rejecting empty or whitespace-only values with `validation_error` (exit code `2`) even when `--dry-run` is `true`. Accept optional `--label <filter>...`, `--parent <ticket_id>`, `--ancestors <none|some>`, `--priority <P0..P4>...`, presence-only `--unclaimed` (`NP-FLAGS-009`), `--created-by <author>`, `--on-claimed <fail|skip>` (default `fail`; any other value fails with `validation_error`), and `--dry-run` (default `false`; `NP-FLAGS-009`). Each filter flag MUST follow the validation, prefix, existence, conflict, dangling-parent, and `parent_cycle` rules defined in `NP-CMD-QUERY-001` (`--descendants`, `--state`, `--claimed`, and `--ready` / `--not-ready` are excluded). Combining `--unclaimed` with `--on-claimed <fail|skip>` MUST be allowed (not an error); because directly matched tickets are all unclaimed, `--on-claimed` has no claimed direct matches to act on. Validate all parameters and filters (including `--parent` syntax, prefix, existence, and `--parent` + `--ancestors=none` conflicts) even when `--dry-run` is `true`.
2.  **Effect:** Perform a single-pass selection of all non-deleted `open` tickets whose computed `reasons_not_ready` already contains `descendants_closed` (`NP-READINESS-003`) prior to the call and that match all supplied filters under AND semantics (`NP-CMD-QUERY-001`: OR within repeated `--priority`, AND within repeated `--label`).

**NP-CMD-STATE-009:** Executing `nitpicking state close-completed` (`NP-CMD-STATE-008`) MUST observe the following rules:

1.  **Dry-Run Preview (`--dry-run`):** Leave workspace state and local claims completely unmodified. It MUST NOT fail on claimed candidates regardless of `--on-claimed`.
2.  **Output (`nitpicking`, `--dry-run`):** Indicate dry-run preview mode, report every matched candidate ticket using canonical ticket IDs (or indicate that zero candidates matched), and identify which candidates hold active local claims without revealing any `claim_token` (`NP-CLAIMS-006`, `NP-NITPICKING-008`).
3.  **Effect (`--dry-run` Omitted or `false`):** Under `--on-claimed fail`, if any matched ticket holds an active local claim, fail atomically with `claim_conflict` identifying every conflicting claimed ticket by canonical ID on `stderr` (`NP-NITPICKING-006`) without modifying any ticket or claim; when no match is claimed, atomically emit `state_set("closed")` and an ordinary `comment_add` (`body` equal to the supplied `--reason` or the default closing reason per `NP-CMD-STATE-008`) for every match (`NP-WRITES-001`–`011`). Under `--on-claimed skip`, atomically emit `state_set("closed")` and an ordinary `comment_add` (`body` equal to the supplied `--reason` or the default closing reason per `NP-CMD-STATE-008`) for all unclaimed matches (`NP-WRITES-001`–`011`), leaving claimed matches untouched.
4.  **Output (`nitpicking`, `--dry-run` Omitted or `false`):** Report every closed ticket and every skipped claimed ticket using canonical ticket IDs (or indicate that zero tickets were closed) without revealing any `claim_token` (`NP-CLAIMS-006`, `NP-NITPICKING-008`).


## `state defer`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> state defer <ticket_id> [--claim-token <token>] [--retain-claim | --no-retain-claim] [--cascade | --no-cascade] [--on-claimed <fail|skip>] [shared-flags]`

**NP-CMD-STATE-010:** `state defer` MUST transition `<ticket_id>` (and any cascaded `open` descendants) to `deferred`:

1.  **Validation:** Require positional `<ticket_id>` (`NP-TYPES-001`) and enforce `NP-CMD-STATE-001`, `NP-CMD-STATE-002`, and `NP-CMD-STATE-003`–`005`. `<ticket_id>` MUST currently be `open`; `deferred` or `closed` MUST fail with `validation_error`.
2.  **Effect:** Atomically emit `state_set("deferred")` for `<ticket_id>` and every cascaded `open` descendant (`NP-WRITES-001`–`011`). Update or release `<ticket_id>`'s claim per `NP-CMD-STATE-001`.
3.  **Output (`nit`):** Write a JSON object to `stdout` per `NP-CMD-STATE-006` (`{"transitioned_ids": [...], "skipped_claimed_ids": [...]}` sorted ascending).
4.  **Output (`nitpicking`):** Report every deferred ticket and, when claimed descendants were skipped under `--on-claimed skip`, every skipped ticket using canonical ticket IDs without revealing any `claim_token` (`NP-CLAIMS-006`, `NP-NITPICKING-008`).

| Condition | Category | Exit Code |
| --- | --- | --- |
| `<ticket_id>` is already `deferred` or `closed`, or `--retain-claim` set on an unclaimed `<ticket_id>` | `validation_error` | `2` |


## `state undefer`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> state undefer (<ticket_id> | [--label <filter>...] [--parent <ticket_id>] [--ancestors <none|some>] [--descendants <none|some>] [--priority <P0..P4>...] [--unclaimed] [--created-by <author>]) [--claim-token <token>] [--retain-claim | --no-retain-claim] [--cascade | --no-cascade] [--on-claimed <fail|skip>] [shared-flags]`

**NP-CMD-STATE-011:** `state undefer` MUST support two mutually exclusive selection forms — an optional positional `[<ticket_id>]` (single-ticket mode) or at least one batch filter selector from `--label <filter>...`, `--parent <ticket_id>`, `--ancestors <none|some>`, `--descendants <none|some>`, `--priority <P0..P4>...`, `--unclaimed`, and `--created-by <author>` (batch mode) — failing with `validation_error` (exit code `2`) if neither `<ticket_id>` nor any batch filter selector is provided, or if both `<ticket_id>` and any batch filter selector are provided (`--state`, `--claimed`, and `--ready` / `--not-ready` are excluded):

1.  **Single-Ticket Mode (`<ticket_id>`):** Enforce `NP-CMD-STATE-001`, `NP-CMD-STATE-002`, and `NP-CMD-STATE-003`–`005`. `<ticket_id>` MUST currently be `deferred`; `open` or `closed` MUST fail with `validation_error`. Atomically emit `state_set("open")` for `<ticket_id>` and every cascaded `deferred` descendant (`NP-WRITES-001`–`011`), updating or releasing `<ticket_id>`'s claim per `NP-CMD-STATE-001`.
2.  **Batch Mode (One or More Batch Filter Selectors):**
    - **Validation:** Every supported batch filter flag (`--label`, `--parent`, `--ancestors`, `--descendants`, `--priority`, `--unclaimed`, `--created-by`) MAY stand alone as a batch selector and MUST follow the validation, prefix, existence, conflict, dangling-parent, and `parent_cycle` rules defined in `NP-CMD-QUERY-001`. Validate `--on-claimed <fail|skip>` (default `fail`, valid with or without `--cascade`) and `--cascade` (`NP-FLAGS-009`). Combining `--unclaimed` with `--on-claimed <fail|skip>` MUST be allowed (not an error); directly matched tickets are all unclaimed, while under `--cascade`, `--on-claimed` still governs any claimed `deferred` descendants encountered during traversal. Passing `--claim-token`, `--retain-claim`, or `--no-retain-claim` MUST fail with `validation_error` (exit code `2`) because a single claim token cannot authorize an arbitrary multi-ticket batch and there is no single target claim to retain.
    - **Effect:** Select all non-deleted `deferred` tickets matching all supplied batch filter selectors under AND semantics (`NP-CMD-QUERY-001`: OR within repeated `--priority`, AND within repeated `--label`). When `--cascade` is `true`, also target their `deferred` descendants per `NP-CMD-STATE-002` and `NP-CMD-STATE-003`–`005`; each directly matched unclaimed `deferred` ticket MUST still undefer and cascade independently even if an ancestor was skipped due to a claim. Under `--on-claimed fail`, any claimed targeted ticket fails atomically with `claim_conflict` reporting all claimed IDs (`context.ticket_ids` sorted canonically in `nit` per `NP-NIT-005`; canonical IDs on `stderr` in `nitpicking` per `NP-NITPICKING-006`). Otherwise, atomically emit `state_set("open")` for all transitioned tickets (`NP-WRITES-001`–`011`).
3.  **Output (`nit`):** Write a JSON object to `stdout` per `NP-CMD-STATE-006` (`{"transitioned_ids": [], "skipped_claimed_ids": []}` when zero `deferred` tickets match in batch mode).
4.  **Output (`nitpicking`):** Report every undeferred ticket (or indicate that zero tickets were undeferred in empty batch mode) and, whenever claimed tickets were skipped under `--on-claimed skip`, every skipped ticket using canonical ticket IDs without revealing any `claim_token` (`NP-CLAIMS-006`, `NP-NITPICKING-008`).

| Condition | Category | Exit Code |
| --- | --- | --- |
| Neither `<ticket_id>` nor any batch filter supplied, both `<ticket_id>` and a batch filter supplied, `--claim-token` / `--retain-claim` / `--no-retain-claim` supplied in batch mode, or invalid/conflicting batch filter flags (including `--parent` + `--ancestors=none`) | `validation_error` | `2` |
| `<ticket_id>` is already `open` or `closed`, or `--retain-claim` set on an unclaimed `<ticket_id>` (single-ticket mode) | `validation_error` | `2` |
| `<ticket_id>` or `--parent <ticket_id>` does not exist or is deleted | `not_found` | `3` |
| `<ticket_id>` or `--parent <ticket_id>` prefix mismatches `--prefix` / `NP_PREFIX` or the resolved workspace | `prefix_mismatch` | `5` |
