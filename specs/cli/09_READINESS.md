# 9. Read Model, Computed Readiness, and `reasons_not_ready`

**NP-READINESS-001:** For any workspace state, every ticket read command MUST derive from one mutually consistent read model covering materialized fields (`ticket_id`, `title`, `description`, `acceptance_criteria`, `priority`, `state`, `author`, `parent`, `labels`, `created_at`, active `blocked_by`, `blocks`, and `related_to`, and chronological `comments`), computed properties (`ready`, `reasons_not_ready`, and `child_count`), and non-secret local claim metadata (`claimed`, `claim_author`, and `claimed_at`), while omitting `claim_token` (`NP-CLAIMS-006`). Specifically, `ticket show` exposes the complete 20-field `<Ticket>` view (`NP-NIT-008`), list and graph node views (`ready`, `query list`, `query closable`, and `rel graph` `nodes`) expose the 7-field `<TicketSummary>` projection (`NP-NIT-009`), and specialized read commands (`claim list`, `query blocked`, `query search`, `query tally`, `ticket progress`, `rel summary`, and `rel tree`) expose the specific subsets or aggregates defined for each command in its command chapter.

**NP-READINESS-002:** For non-open tickets, computed readiness MUST populate as follows:

1.  A `deferred` ticket MUST report `ready: false` and `reasons_not_ready: ["deferred"]`.
2.  A `closed` ticket MUST report `ready: false` and `reasons_not_ready: ["closed"]`.

**NP-READINESS-003:** For an `open` ticket, an implementation MUST evaluate every condition in the table below simultaneously — without cross-condition precedence masking, following `NP-HIERARCHY-001` and `NP-HIERARCHY-002`, while the upward ancestor walk stops at the nearest non-open, missing, or cyclic ancestor — and include every applicable token in `reasons_not_ready` in deterministic canonical order:

| Canonical Order | Condition Token | Active When |
| --- | --- | --- |
| 1 | `claimed` | The ticket currently holds an active local claim (`NP-CLAIMS-008`). |
| 2 | `blocked` | The ticket has at least one direct `blocked_by` relationship targeting a non-deleted ticket whose state is `open` or `deferred`. |
| 3 | `ancestor_blocked` | At least one `open` ancestor reached by walking `parent` links upward from the ticket (stopping before any non-open, missing, or previously encountered cyclic ancestor per `NP-HIERARCHY-002`) has at least one direct `blocked_by` relationship targeting a non-deleted ticket whose state is `open` or `deferred`. |
| 4 | `ancestor_closed` | Walking `parent` links upward encounters a non-open, missing, or cyclic ancestor, and the nearest such ancestor is a non-deleted `closed` ticket. |
| 5 | `ancestor_deferred` | Walking `parent` links upward encounters a non-open, missing, or cyclic ancestor, and the nearest such ancestor is a non-deleted `deferred` ticket. |
| 6 | `ancestor_missing` | Walking `parent` links upward encounters a `parent` identifier that does not match any non-deleted ticket (deleted or unknown) before any non-open or cyclic ancestor. |
| 7 | `ancestor_cycle` | Walking `parent` links upward repeats an already-encountered ticket — including the starting ticket itself — before reaching a root, non-open, or missing ancestor. |
| 8 | `descendants_open` | At least one non-deleted descendant (`NP-HIERARCHY-001`–`002`) is in state `open`. |
| 9 | `descendants_deferred` | At least one non-deleted descendant is in state `deferred`. |
| 10 | `descendants_closed` | The ticket has at least one non-deleted descendant, and every non-deleted descendant is in state `closed`. |

**NP-READINESS-004:** Across all ticket states, `ready` MUST equal `true` if and only if `reasons_not_ready` is empty (`[]`). An `open` ticket with at least one non-deleted child MUST NOT report `ready: true`; if all children of an `open` parent are deleted, the ticket becomes a leaf (zero non-deleted children) again and MUST report `ready: true` when no other condition in `NP-READINESS-003` is active.

**NP-READINESS-005:** A `blocked_by` edge targeting a `closed` or deleted ticket MUST NOT trigger `blocked` or `ancestor_blocked`. An `open` ticket with both `open` and `deferred` descendants MUST report both `descendants_open` and `descendants_deferred` simultaneously. An `open` ticket with both a direct unresolved blocker and an open ancestor's unresolved blocker MUST report both `blocked` and `ancestor_blocked` simultaneously.
