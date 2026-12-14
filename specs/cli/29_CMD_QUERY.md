# 29. Commands: `query`


## `query list`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> query list [--state <open|deferred|closed>...] [--label <filter>...] [--priority <P0..P4>...] [--parent <ticket_id> | --root] [--claimed | --unclaimed] [--ready | --not-ready] [--created-by <author>] [--order-by <spec>...] [shared-flags]`

**NP-CMD-QUERY-001:** `query list` MUST select all non-deleted tickets from the read model (`NP-READINESS-001`) combining all distinct filter dimensions under AND semantics and accepting optional repeatable `--order-by <spec>` criteria (`NP-TYPES-013`):

1.  `--state` is repeatable (`open`, `deferred`, `closed`; repeated values match any listed state; omitted means unfiltered).
2.  `--label` is repeatable (`NP-TYPES-012`; repeated values combine under AND semantics).
3.  `--priority` is repeatable (`NP-TYPES-003`; repeated values match any listed priority; omitted means unfiltered).
4.  `--parent <ticket_id>` (direct non-deleted children of `<ticket_id>`) and `--root` (tickets whose `parent` is absent; tickets with a dangling `parent` are not roots) are mutually exclusive.
5.  `--claimed` and `--unclaimed` are mutually exclusive.
6.  `--ready` and `--not-ready` are mutually exclusive.
7.  `--created-by <author>` MUST satisfy `NPB1-TYPE-007`, filters by creating `author` using ASCII case-insensitive comparison (`NP-TYPES-010`), and remains independent of `--author` and `NP_AUTHOR` (`NP-FLAGS-002`).
8.  **Output (`nit`):** Write a JSON array of `<TicketSummary>` objects (`NP-NIT-009`, `NP-NIT-012`) to `stdout` (`[]` when none match), ordered per `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted).
9.  **Output (`nitpicking`):** When matching tickets exist, display every matching ticket with its canonical ID, priority, state, readiness status, claimed status, and title (without revealing any `claim_token` per `NP-CLAIMS-006`), using `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted) for initial row order when `--order-by` is supplied while presentation and interactive display order remain governed by `NP-NITPICKING-008`. When zero tickets match, display no ticket as a match and SHOULD indicate that no tickets matched.

| Condition | Category | Exit Code |
| --- | --- | --- |
| Any mutually exclusive pair (`--parent` and `--root`, `--claimed` and `--unclaimed`, or `--ready` and `--not-ready`) | `validation_error` | `2` |


## `query blocked`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> query blocked [--label <filter>...] [--order-by <spec>...] [shared-flags]`

**NP-CMD-QUERY-002:** `query blocked` MUST list all open tickets blocked directly or through an open ancestor along with their unresolved blocker IDs:

1.  **Validation:** Accept zero or more repeatable `--label <filter>` filters (`NP-TYPES-012`) and zero or more repeatable `--order-by <spec>` sort criteria (`NP-TYPES-013`), failing with `validation_error` if invalid.
2.  **Effect:** Select all non-deleted `open` tickets whose `reasons_not_ready` contains `blocked` or `ancestor_blocked` (`NP-READINESS-003`) and that match all supplied `--label` filters under AND semantics. For each ticket, compute its sorted deduplicated `direct_blocker_ids` (unresolved `open` or `deferred` direct blockers, excluding `closed` and deleted tickets) and `inherited_blocker_ids` (unresolved `open` or `deferred` blockers inherited from `open` ancestors, excluding `closed` and deleted tickets and excluding any ID already in `direct_blocker_ids`).
3.  **Output (`nit`):** Write a JSON array of objects (`NP-NIT-012`) to `stdout` (`[]` when none match), ordered per `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted), each containing at minimum `{"ticket_id": "<canonical_id>", "title": "<title>", "priority": "<P0..P4>", "claimed": <bool>, "direct_blocker_ids": [...], "inherited_blocker_ids": [...]}`.
4.  **Output (`nitpicking`):** When matching tickets exist, display every matching ticket with its canonical ID, priority, title, claimed status, and its unresolved direct and inherited blocker canonical IDs distinguished by direct versus inherited origin, using `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted) for initial row order when `--order-by` is supplied while presentation and interactive display order remain governed by `NP-NITPICKING-008`. When zero tickets match, display no ticket as a match and SHOULD indicate that no blocked tickets matched.


## `query closable`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> query closable [--label <filter>...] [--order-by <spec>...] [shared-flags]`

**NP-CMD-QUERY-003:** `query closable` MUST list all open parent tickets whose non-deleted descendants are all closed:

1.  **Validation:** Accept zero or more repeatable `--label <filter>` filters (`NP-TYPES-012`) and zero or more repeatable `--order-by <spec>` sort criteria (`NP-TYPES-013`), failing with `validation_error` if invalid.
2.  **Effect:** Select all non-deleted `open` tickets whose `reasons_not_ready` contains `descendants_closed` (`NP-READINESS-003`, including claimed `open` parents) and that satisfy all supplied `--label` filters under AND semantics.
3.  **Output (`nit`):** Write a JSON array of `<TicketSummary>` objects (`NP-NIT-009`, `NP-NIT-012`) to `stdout` (`[]` when none match), ordered per `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted).
4.  **Output (`nitpicking`):** When matching tickets exist, display every matching ticket with its canonical ID, priority, state, claimed status, and title, using `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted) for initial row order when `--order-by` is supplied while presentation and interactive display order remain governed by `NP-NITPICKING-008`. When zero tickets match, display no ticket as a match and SHOULD indicate that no closable tickets matched.


## `query search`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> query search <query> [--include-comments | --no-include-comments] [--state <open|deferred|closed>...] [--label <filter>...] [shared-flags]`

**NP-CMD-QUERY-004:** `query search` MUST search non-deleted tickets for `<query>` across ticket text fields and optionally comment content:

1.  **Validation:** Require positional `<query>` (`NPB1-TYPE-001`), failing with `validation_error` if empty, whitespace-only, or invalid. Default `--include-comments` to `false` (`NP-FLAGS-009`). Validate repeatable `--state` (OR membership across repeated values) and repeatable `--label` (`NP-TYPES-012`, AND semantics), combining distinct dimensions under AND semantics.
2.  **Effect:** Select non-deleted tickets matching all supplied `--state` and `--label` filters under AND semantics whose searchable content matches `<query>`, returning all matches with no silent truncation or pagination. By default, the search scope covers ticket text fields (`title`, `description`, `acceptance_criteria`, and creating `author`), though implementations MAY support field-scoped query syntax or flags. When `--include-comments` is `false`, comment content MUST be excluded from search; when `--include-comments` is `true`, comment content (such as comment bodies, authors, or other comment metadata chosen by the implementation) is included in scope. Text matching and relevance ranking are entirely implementation-defined.
3.  **Output (`nit`):** Write a JSON array of standard `<TicketSummary>` objects (`NP-NIT-009`, `NP-NIT-012`) to `stdout` (`[]` when none match) with no silent truncation or pagination. Implementations MAY include additive match metadata under `NP-NIT-012` suited to their engine (such as per-field snippets or excerpts for lexical engines or relevance scores for vector/RAG engines).
4.  **Output (`nitpicking`):** When matching tickets exist, display every matching ticket with its canonical ID, priority, state, readiness status, claimed status, and title (`NP-NITPICKING-008`). When zero tickets match, display no ticket as a match and SHOULD indicate that no tickets matched.

**Note:** Default ticket order (`NP-ORDERING-001`) is recommended on ties.


## `query tally`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> query tally [shared-flags]`

**NP-CMD-QUERY-005:** `query tally` MUST compute aggregate workspace counts over all non-deleted tickets in the read model (`NP-READINESS-001`):

1.  **Effect:** Compute `total`, `by_state` (`open`, `deferred`, `closed`), `ready` count, total `claimed` count across all states, and counts for all 12 `reasons_not_ready` tokens (`NP-READINESS-002`–`003`, where `reasons_not_ready.claimed` counts claimed `open` tickets only).
2.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"total": <int>, "by_state": {"open": <int>, "deferred": <int>, "closed": <int>}, "ready": <int>, "claimed": <int>, "reasons_not_ready": {"claimed": <int>, "blocked": <int>, "ancestor_blocked": <int>, "ancestor_closed": <int>, "ancestor_deferred": <int>, "ancestor_missing": <int>, "ancestor_cycle": <int>, "descendants_open": <int>, "descendants_deferred": <int>, "descendants_closed": <int>, "deferred": <int>, "closed": <int>}}`.
3.  **Output (`nitpicking`):** Display total tickets, counts by state (open, deferred, closed), ready count, total active claims across all states, and every non-zero not-ready reason paired with its count, distinguishing total claims across all states from open tickets blocked from readiness by a claim (`NP-NITPICKING-008`).
