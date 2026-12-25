# 29. Commands: `query`


## `query list`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> query list [--state <open|deferred|closed>...] [--label <filter>...] [--priority <P0..P4>...] [--parent <ticket_id>] [--ancestors <none|some> | --root] [--descendants <none|some>] [--claimed | --unclaimed] [--ready | --not-ready] [--created-by <author>] [--order-by <spec>...] [shared-flags]`

**NP-CMD-QUERY-001:** `query list` MUST select all non-deleted tickets from the read model (`NP-READINESS-001`) combining all distinct filter dimensions under AND semantics and accepting optional repeatable `--order-by <spec>` criteria (`NP-TYPES-013`):

1.  `--state` is repeatable (`open`, `deferred`, `closed`; repeated values match any listed state; omitted means unfiltered).
2.  `--label` is repeatable (`NP-TYPES-012`; repeated values combine under AND semantics).
3.  `--priority` is repeatable (`NP-TYPES-003`; repeated values match any listed priority; omitted means unfiltered).
4.  Hierarchy filters compose under AND semantics across `--parent <ticket_id>`, `--ancestors <none|some>` (and its deprecated alias `--root`), and `--descendants <none|some>`:
    - `--parent <ticket_id>` validates `<ticket_id>` syntax (`NP-TYPES-001`, failing with `validation_error`, exit code `2`), participates in prefix validation and upward workspace discovery (`NP-FLAGS-004`–`005`, failing with `prefix_mismatch`, exit code `5`), fails with `not_found` (exit code `3`) if `<ticket_id>` does not exist or is deleted, and matches direct non-deleted children strictly (`T.parent == P`) even if `P` itself has a dangling `parent` or belongs to a `parent_cycle`. Combining `--parent <ticket_id>` with `--ancestors=none` (or `--root`) MUST fail with `validation_error` (exit code `2`) explaining the conflict; combining `--parent <ticket_id>` with `--ancestors=some` is redundant and MUST be accepted.
    - `--ancestors <none|some>` is a single-occurrence closed-enum value flag (not a two-state boolean flag under `NP-FLAGS-009`) using exact canonical lowercase values `none` or `some` (`NP-FLAGS-008`). `--ancestors=none` selects non-deleted tickets whose `parent` is absent; `--ancestors=some` selects non-deleted tickets whose `parent` references an existing non-deleted ticket. Tickets with a dangling `parent` (a non-null `parent` referencing a missing or deleted ticket) match neither `--ancestors=none` nor `--ancestors=some`.
    - `--descendants <none|some>` is a single-occurrence closed-enum value flag (not a two-state boolean flag under `NP-FLAGS-009`) using exact canonical lowercase values `none` or `some` (`NP-FLAGS-008`). `--descendants=none` selects non-deleted tickets with zero non-deleted descendants (`NP-HIERARCHY-001`–`002`, matching `ticket progress` `total == 0` under `NP-CMD-TICKET-009`, covering both standalone and nested childless tickets); `--descendants=some` selects non-deleted tickets with one or more non-deleted descendants (`total > 0`).
    - Tickets belonging to a `parent_cycle` have both an existing non-deleted `parent` and one or more non-deleted descendants, so they match both `--ancestors=some` and `--descendants=some` and are excluded whenever either flag is `none`.
    - Supplying a value outside `none` or `some` for `--ancestors` or `--descendants`, or supplying `--ancestors` or `--descendants` more than once, MUST fail with `validation_error` (exit code `2`, overriding the permissive repeated-flag latitude in `NP-ERRORS-005`).
    - `--root` is a deprecated presence-only alias (`NP-FLAGS-009`) treated identically to `--ancestors=none` (excluding dangling-parent tickets, rejecting `--root` combined with `--parent <ticket_id>` as `validation_error`, and rejecting `--root` combined with any `--ancestors` flag as a duplicate-flag `validation_error` with exit code `2`; repeating `--root` alone without `--ancestors` remains governed by `NP-ERRORS-005` like the other presence-only flags). Implementations MAY omit `--root` from `--help` output and bare `nit` orientation (`NP-HELP-003`). When `--root` is used on a successful invocation, `nitpicking` SHOULD write a deprecation warning to `stderr` while keeping `stdout` clean (`NP-NITPICKING-005`), whereas `nit` MUST write nothing to `stderr` (`NP-NIT-004`).
5.  `--claimed` and `--unclaimed` are mutually exclusive.
6.  `--ready` and `--not-ready` are mutually exclusive.
7.  `--created-by <author>` MUST satisfy `NPB1-TYPE-007`, filters by creating `author` using ASCII case-insensitive comparison (`NP-TYPES-010`), and remains independent of `--author` and `NP_AUTHOR` (`NP-FLAGS-002`).
8.  **Output (`nit`):** Write a JSON array of `<TicketSummary>` objects (`NP-NIT-009`, `NP-NIT-012`) to `stdout` (`[]` when none match), ordered per `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted).
9.  **Output (`nitpicking`):** When matching tickets exist, display every matching ticket with its canonical ID, priority, state, readiness status, claimed status, and title (without revealing any `claim_token` per `NP-CLAIMS-006`), using `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted) for initial row order when `--order-by` is supplied while presentation and interactive display order remain governed by `NP-NITPICKING-008`. When zero tickets match, display no ticket as a match and SHOULD indicate that no tickets matched.

| Condition | Category | Exit Code |
| --- | --- | --- |
| Invalid `--parent` syntax, invalid `--ancestors` or `--descendants` value (outside `none` or `some`), or duplicate occurrence of `--ancestors` (including `--root` combined with `--ancestors`) or `--descendants` | `validation_error` | `2` |
| Any conflicting or mutually exclusive pair (`--parent` and `--ancestors=none` or `--root`, `--claimed` and `--unclaimed`, or `--ready` and `--not-ready`) | `validation_error` | `2` |
| `--parent <ticket_id>` does not exist or is deleted | `not_found` | `3` |
| `--parent <ticket_id>` prefix mismatches `--prefix` / `NP_PREFIX` or the resolved workspace | `prefix_mismatch` | `5` |


## `query blocked`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> query blocked [--label <filter>...] [--parent <ticket_id>] [--ancestors <none|some>] [--descendants <none|some>] [--priority <P0..P4>...] [--claimed | --unclaimed] [--created-by <author>] [--order-by <spec>...] [shared-flags]`

**NP-CMD-QUERY-002:** `query blocked` MUST list all open tickets blocked directly or through an open ancestor along with their unresolved blocker IDs:

1.  **Validation:** Accept optional `--label <filter>...`, `--parent <ticket_id>`, `--ancestors <none|some>`, `--descendants <none|some>`, `--priority <P0..P4>...`, `--claimed | --unclaimed`, `--created-by <author>`, and repeatable `--order-by <spec>` (`NP-TYPES-013`). Each filter flag MUST follow the validation, prefix, existence, conflict, dangling-parent, and `parent_cycle` rules defined in `NP-CMD-QUERY-001` (`--state` and `--ready` / `--not-ready` are excluded because matching tickets are always `open` and not ready).
2.  **Effect:** Select all non-deleted `open` tickets whose `reasons_not_ready` contains `blocked` or `ancestor_blocked` (`NP-READINESS-003`) and that match all supplied filters under AND semantics (`NP-CMD-QUERY-001`: OR within repeated `--priority`, AND within repeated `--label`). For each ticket, compute its sorted deduplicated `direct_blocker_ids` (unresolved `open` or `deferred` direct blockers, excluding `closed` and deleted tickets) and `inherited_blocker_ids` (unresolved `open` or `deferred` blockers inherited from `open` ancestors, excluding `closed` and deleted tickets and excluding any ID already in `direct_blocker_ids`).
3.  **Output (`nit`):** Write a JSON array of objects (`NP-NIT-012`) to `stdout` (`[]` when none match), ordered per `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted), each containing at minimum `{"ticket_id": "<canonical_id>", "title": "<title>", "priority": "<P0..P4>", "claimed": <bool>, "direct_blocker_ids": [...], "inherited_blocker_ids": [...]}`.
4.  **Output (`nitpicking`):** When matching tickets exist, display every matching ticket with its canonical ID, priority, title, claimed status, and its unresolved direct and inherited blocker canonical IDs distinguished by direct versus inherited origin, using `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted) for initial row order when `--order-by` is supplied while presentation and interactive display order remain governed by `NP-NITPICKING-008`. When zero tickets match, display no ticket as a match and SHOULD indicate that no blocked tickets matched.


## `query closable`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> query closable [--label <filter>...] [--parent <ticket_id>] [--ancestors <none|some>] [--priority <P0..P4>...] [--claimed | --unclaimed] [--created-by <author>] [--order-by <spec>...] [shared-flags]`

**NP-CMD-QUERY-003:** `query closable` MUST list all open parent tickets whose non-deleted descendants are all closed:

1.  **Validation:** Accept optional `--label <filter>...`, `--parent <ticket_id>`, `--ancestors <none|some>`, `--priority <P0..P4>...`, `--claimed | --unclaimed`, `--created-by <author>`, and repeatable `--order-by <spec>` (`NP-TYPES-013`). Each filter flag MUST follow the validation, prefix, existence, conflict, dangling-parent, and `parent_cycle` rules defined in `NP-CMD-QUERY-001` (`--descendants`, `--state`, and `--ready` / `--not-ready` are excluded because matching tickets are always `open`, not ready, and have closed descendants).
2.  **Effect:** Select all non-deleted `open` tickets whose `reasons_not_ready` contains `descendants_closed` (`NP-READINESS-003`, including claimed `open` parents) and that satisfy all supplied filters under AND semantics (`NP-CMD-QUERY-001`: OR within repeated `--priority`, AND within repeated `--label`).
3.  **Output (`nit`):** Write a JSON array of `<TicketSummary>` objects (`NP-NIT-009`, `NP-NIT-012`) to `stdout` (`[]` when none match), ordered per `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted).
4.  **Output (`nitpicking`):** When matching tickets exist, display every matching ticket with its canonical ID, priority, state, claimed status, and title, using `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted) for initial row order when `--order-by` is supplied while presentation and interactive display order remain governed by `NP-NITPICKING-008`. When zero tickets match, display no ticket as a match and SHOULD indicate that no closable tickets matched.


## `query search`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> query search <query> [--include-comments | --no-include-comments] [--state <open|deferred|closed>...] [--label <filter>...] [--priority <P0..P4>...] [--parent <ticket_id>] [--ancestors <none|some>] [--descendants <none|some>] [--claimed | --unclaimed] [--ready | --not-ready] [--created-by <author>] [shared-flags]`

**NP-CMD-QUERY-004:** `query search` MUST search non-deleted tickets for `<query>` across ticket text fields and optionally comment content:

1.  **Validation:** Require positional `<query>` (`NPB1-TYPE-001`), failing with `validation_error` if empty, whitespace-only, or invalid. Default `--include-comments` to `false` (`NP-FLAGS-009`). Accept optional `--state <open|deferred|closed>...`, `--label <filter>...`, `--priority <P0..P4>...`, `--parent <ticket_id>`, `--ancestors <none|some>`, `--descendants <none|some>`, `--claimed | --unclaimed`, `--ready | --not-ready`, and `--created-by <author>`. Each filter flag MUST follow the validation, prefix, existence, conflict, dangling-parent, and `parent_cycle` rules defined in `NP-CMD-QUERY-001`.
2.  **Effect:** Select non-deleted tickets matching all supplied filters under AND semantics (`NP-CMD-QUERY-001`: OR within repeated `--state` and `--priority`, AND within repeated `--label`) whose searchable content matches `<query>`, returning all matches with no silent truncation or pagination. By default, the search scope covers ticket text fields (`title`, `description`, `acceptance_criteria`, and creating `author`), though implementations MAY support field-scoped query syntax or flags. When `--include-comments` is `false`, comment content MUST be excluded from search; when `--include-comments` is `true`, comment content (such as comment bodies, authors, or other comment metadata chosen by the implementation) is included in scope. Text matching and relevance ranking are entirely implementation-defined.
3.  **Output (`nit`):** Write a JSON array of standard `<TicketSummary>` objects (`NP-NIT-009`, `NP-NIT-012`) to `stdout` (`[]` when none match) with no silent truncation or pagination. Implementations MAY include additive match metadata under `NP-NIT-012` suited to their engine (such as per-field snippets or excerpts for lexical engines or relevance scores for vector/RAG engines).
4.  **Output (`nitpicking`):** When matching tickets exist, display every matching ticket with its canonical ID, priority, state, readiness status, claimed status, and title (`NP-NITPICKING-008`). When zero tickets match, display no ticket as a match and SHOULD indicate that no tickets matched.

**Note:** Default ticket order (`NP-ORDERING-001`) is recommended on ties.


## `query tally`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> query tally [shared-flags]`

**NP-CMD-QUERY-005:** `query tally` MUST compute aggregate workspace counts over all non-deleted tickets in the read model (`NP-READINESS-001`):

1.  **Effect:** Compute `total`, `by_state` (`open`, `deferred`, `closed`), `ready` count, total `claimed` count across all states, counts for all 12 `reasons_not_ready` tokens (`NP-READINESS-002`–`003`, where `reasons_not_ready.claimed` counts claimed `open` tickets only), and `comments` counts (`total` and `by_state`: `open`, `deferred`, `closed`) over all comments belonging to non-deleted tickets in the read model (`NP-READINESS-001`). Comments belonging to deleted tickets MUST be excluded from both `comments.total` and `comments.by_state`. Each comment is counted solely under its owning ticket's current state (so transitioning a ticket's state moves its comment count to the new state). An empty workspace or a state with no comments reports `0`, and `comments.total == comments.by_state.open + comments.by_state.deferred + comments.by_state.closed`.
2.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"total": <int>, "by_state": {"open": <int>, "deferred": <int>, "closed": <int>}, "ready": <int>, "claimed": <int>, "comments": {"total": <int>, "by_state": {"open": <int>, "deferred": <int>, "closed": <int>}}, "reasons_not_ready": {"claimed": <int>, "blocked": <int>, "ancestor_blocked": <int>, "ancestor_closed": <int>, "ancestor_deferred": <int>, "ancestor_missing": <int>, "ancestor_cycle": <int>, "descendants_open": <int>, "descendants_deferred": <int>, "descendants_closed": <int>, "deferred": <int>, "closed": <int>}}`.
3.  **Output (`nitpicking`):** Display total tickets, counts by state (open, deferred, closed), ready count, total active claims across all states, total comments and comment counts by owning ticket state (open, deferred, closed; displaying `0` when empty and clearly distinguished from ticket counts), and every non-zero not-ready reason paired with its count, distinguishing total claims across all states from open tickets blocked from readiness by a claim (`NP-NITPICKING-008`).
