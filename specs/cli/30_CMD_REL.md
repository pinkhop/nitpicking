# 30. Commands: `rel`


## `rel add`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> rel add --source <ticket_id> --type <blocked_by|blocks|related_to> --target <ticket_id> [shared-flags]`

**NP-CMD-REL-001:** `rel add` MUST add a directed blocking or symmetric related-to relationship between two tickets:

1.  **Validation:** Require `--source <ticket_id>`, `--type <blocked_by|blocks|related_to>`, `--target <ticket_id>`, and a valid acting caller identity (`NP-FLAGS-002`). Reject self-relationship (`--source` and `--target` resolving to the same normalized `TicketID`) with `validation_error`. After loading workspace state (`NP-ERRORS-004`), for `--type blocked_by` or `--type blocks` (where `--type blocks` normalizes to `blocked_id = target` blocked by `blocker_id = source`), reject any relationship where `source_id` is an ancestor or descendant of `target_id` (`NP-HIERARCHY-001`–`002`). For `--type blocked_by` or `--type blocks`, also reject adding a blocking relationship when the same two tickets already have an active blocking relationship in the opposite direction (`blocker_id` blocked by `blocked_id`) regardless of either ticket's state (including `closed`) — the caller MUST remove the opposing relationship with `rel remove` first — and reject any relationship that would create a directed blocking cycle through at least one other non-deleted, non-closed ticket (where `blocked_id` is already reachable from `blocker_id` along existing active `blocked_by` edges over non-deleted, non-closed tickets, excluding any direct edge between `blocker_id` and `blocked_id` itself). Succeed without requiring claims on either ticket (`NP-CLAIMS-004`).
2.  **Effect:** Normalize the pair to `endpoints = [min(source, target), max(source, target)]` (`NPB1-VALID-001`), and normalize `--type "blocks"` by swapping endpoints (`blocked_id = target`, `blocker_id = source`). If the edge is already active in materialized state (`NPB1-REDUCE-005`), succeed as an idempotent no-op (`NP-WRITES-012`). Otherwise, atomically append one pair-scoped `blocking_set` (`direction` set to `"a_blocked_by_b"` or `"b_blocked_by_a"`) or `related_set` (`state: "present"`) whose `causal_parent` is the winning end of that pair's slot (or `null` when never written) (`NP-WRITES-001`, `NP-WRITES-009`).
3.  **Output (`nit`):** Write a JSON object (`{}` at minimum, `NP-NIT-012`) to `stdout`.
4.  **Output (`nitpicking`):** Confirm that the relationship was added (with canonical ticket IDs if displayed, per `NP-NITPICKING-008`).

| Condition | Category | Exit Code |
| --- | --- | --- |
| For `blocked_by` or `blocks`: ancestor-descendant pair (`NP-HIERARCHY-001`–`002`) | `validation_error` | `2` |

**Note:** The local `rel add` guard tests direct `blocked_by` edges only; a cycle through inherited blocking (as well as any blocking cycle introduced by concurrent CRDT merges across replicas) is reported by `workspace doctor` (`blocker_cycle`, `NP-DIAGNOSTICS-001`).


## `rel remove`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> rel remove --source <ticket_id> --type <blocked_by|blocks|related_to> --target <ticket_id> [shared-flags]`

**NP-CMD-REL-002:** `rel remove` MUST remove an active relationship between two tickets:

1.  **Validation:** Require `--source <ticket_id>`, `--type <blocked_by|blocks|related_to>`, `--target <ticket_id>`, and a valid acting caller identity (`NP-FLAGS-002`). Reject self-relationship (normalized `source_id == target_id`) with `validation_error`, and verify existence of both tickets after opening the workspace (`NP-ERRORS-004`). Succeed without requiring claims on either ticket (`NP-CLAIMS-004`).
2.  **Effect:** If the edge is absent in materialized state (`NPB1-REDUCE-005`), succeed as an idempotent no-op (`NP-WRITES-012`). Otherwise, normalize endpoints as `rel add` does and atomically append one pair-scoped `blocking_set` (`direction: "none"`) or `related_set` (`state: "absent"`) whose `causal_parent` is the winning end of that pair's slot (`NP-WRITES-001`, `NP-WRITES-009`).
3.  **Output (`nit`):** Write a JSON object (`{}` at minimum, `NP-NIT-012`) to `stdout`.
4.  **Output (`nitpicking`):** Confirm that the relationship was removed (with canonical ticket IDs if displayed, per `NP-NITPICKING-008`).


## `rel summary`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> rel summary [--include-closed | --no-include-closed] [shared-flags]`

**NP-CMD-REL-003:** `rel summary` MUST default `--include-closed` to `false` (`NP-FLAGS-009`) and compute active relationships over the included tickets — `open` and `deferred` non-deleted tickets when `--include-closed` is `false`, or all non-deleted tickets when `--include-closed` is `true`:

1.  `hierarchies`: weakly connected components over included tickets with at least one included `parent` edge — active edges whose endpoints are both included (`dangling: false`) plus genuinely dangling edges to deleted or unknown targets (`dangling: true`). `parent` edges to excluded `closed` tickets are omitted rather than marked `dangling: true`. When a component contains a cycle or an edge to a deleted ticket, the implementation chooses its `root_ids` and whether edges referencing the same deleted ticket join components. Order components by smallest canonical included member ID, with each component carrying:
    - `root_ids`: sorted canonical IDs of included members whose `parent` is `null`, genuinely dangling, or excluded;
    - `member_ids`: sorted canonical IDs of included members;
    - `edges`: `{"child_id": "<id>", "parent_id": "<id>", "dangling": <bool>}` sorted by `(child_id, parent_id)` ascending;
    - `has_cycle`: boolean; `has_dangling_parent`: boolean.
2.  `blocking_chains`: weakly connected components of active `blocked_by` edges whose endpoints are both included, ordered by smallest canonical member ID. Each component carries `member_ids` (sorted), `edges` (`{"blocked_id": "<id>", "blocker_id": "<id>"}` sorted by `(blocked_id, blocker_id)` ascending), and `blocker_cycle` (boolean indicating any directed cycle over included `blocked_by` edges in the component, including through `closed` tickets when `--include-closed` is `true`).
3.  `related_clusters`: connected components of active symmetric `related_to` edges whose endpoints are both included, ordered by smallest canonical member ID, each carrying `member_ids` (sorted).
4.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"hierarchies": [...], "blocking_chains": [...], "related_clusters": [...]}`.
5.  **Output (`nitpicking`):** Display the included hierarchies (members, parent-child structure, any dangling parent canonical IDs, and any parent cycles), blocking chains (directed blocking edges and any blocking cycles), and related-ticket clusters, with all displayed ticket IDs in canonical form (`NP-NITPICKING-008`).


## `rel graph`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> rel graph [--include-closed | --no-include-closed] [shared-flags]`

**NP-CMD-REL-004:** `rel graph` MUST default `--include-closed` to `false` (`NP-FLAGS-009`), include `open` and `deferred` non-deleted tickets when `--include-closed` is `false` (or all non-deleted tickets when `--include-closed` is `true`), and compute:

1.  `nodes`: every included ticket sorted by canonical `ticket_id` ascending (dangling `parent` target IDs MUST NOT appear in `nodes`).
2.  `edges`: all edges below sorted by `(edge_type, source_id, target_id)` ascending:
    - each `parent` edge from an included child (`source_id = child_id`, `target_id = parent_id`, `dangling: true` if target is deleted or unknown; `parent` edges to excluded `closed` tickets are omitted when `--include-closed` is `false`);
    - each active `blocked_by` edge whose endpoints are both included (`source_id = blocked_id`, `target_id = blocker_id`, `dangling: false`);
    - one canonical `(min(A, B), max(A, B))` edge per active symmetric `related_to` pair whose endpoints are both included (`dangling: false`).
3.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"nodes": [<TicketSummary>, ...], "edges": [{"edge_type": "parent"|"blocked_by"|"related_to", "source_id": "<id>", "target_id": "<id>", "dangling": <bool>}, ...]}`.
4.  **Output (`nitpicking`):** Display every included ticket (canonical ID, priority, state, claimed status, and title) and every included edge distinguished by relationship type and dangling status, with all displayed ticket IDs in canonical form (`NP-NITPICKING-008`).


## `rel tree`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> rel tree <ticket_id> [--expand <target|siblings|all>] [shared-flags]`

**NP-CMD-REL-005:** `rel tree` MUST require a single target `<ticket_id>` (`NP-TYPES-001`) supplied either as positional `<ticket_id>` (the primary syntax) or via the deprecated `--ticket <ticket_id>` flag, and MUST accept optional `--expand <target|siblings|all>` (default `target`). Both `<ticket_id>` forms MUST participate in prefix validation and prefix-aware upward workspace discovery (`NP-FLAGS-004`–`005`) and behave identically. Supplying both positional `<ticket_id>` and `--ticket <ticket_id>` MUST fail with `validation_error` (exit code `2`), even when both reference the same ticket (with identical or differing case). Supplying neither positional `<ticket_id>` nor `--ticket <ticket_id>`, or supplying extra positional arguments, MUST fail with `validation_error` (exit code `2`). Any other `--expand` value MUST fail with `validation_error`. `rel tree` MUST fail with `not_found` if `<ticket_id>` does not exist or is deleted. Implementations MAY omit deprecated `--ticket` from `--help` output and bare `nit` orientation (`NP-HELP-003`). When `--ticket` is used on a successful invocation, `nitpicking` SHOULD write a deprecation warning to `stderr` while keeping `stdout` clean (`NP-NITPICKING-005`), whereas `nit` MUST write nothing to `stderr` (`NP-NIT-004`).

**NP-CMD-REL-006:** `rel tree` MUST resolve the root and parent-chain anomalies by following `parent` links upward from `<ticket_id>` across non-deleted tickets until reaching a ticket `R` whose `parent` is `null`, missing or deleted, or already encountered earlier on the upward path, and selecting `R` as the tree's `root`:

- if `R.parent` is `null`, set `dangling_parent_id` to `null` and `cycle_detected` to `false`;
- if `R.parent` is non-null and missing or deleted, set `dangling_parent_id` to `R.parent` and `cycle_detected` to `false`;
- if `R.parent` was already encountered earlier on the upward path, set `dangling_parent_id` to `null` and `cycle_detected` to `true`.

**NP-CMD-REL-007:** `rel tree` MUST construct the cycle-safe focused hierarchy tree around `<ticket_id>` as follows. Every ticket on the ancestry path from `root` down to `<ticket_id>` MUST appear once at its path position, with no siblings shown for `root` itself under any `--expand` mode. Every node's `children` array MUST be ordered in default ticket order (`NP-ORDERING-001`). When expanding any node's direct non-deleted children (`NP-HIERARCHY-001`–`002`), `rel tree` MUST omit any child that has already appeared on the path from `root` to `<ticket_id>` or as an ancestor of the current branch so cycle members never duplicate or recurse infinitely. Subtrees MUST expand according to `--expand`:

- **Focused Ticket and Path:** In all three `--expand` modes (`target`, `siblings`, `all`), `root`, every ancestor on the path to `<ticket_id>`, `<ticket_id>` itself, and `<ticket_id>`'s entire non-deleted descendant subtree are expanded (`expanded: true`).
- **`--expand target`:** All non-path siblings (direct siblings of `<ticket_id>` and siblings of path ancestors below `root`) remain compact (`expanded: false`, `children: []`).
- **`--expand siblings`:** Under `--expand siblings`, only the siblings of `<ticket_id>` itself are expanded; siblings of every ancestor stay compact. Direct siblings of `<ticket_id>` and their non-deleted descendant subtrees are expanded (`expanded: true`), while siblings of ancestors strictly above `<ticket_id>`'s parent remain compact (`expanded: false`, `children: []`).
- **`--expand all`:** All sibling subtrees below `root` and their non-deleted descendants are expanded (`expanded: true`).

**NP-CMD-REL-008:** `rel tree` MUST format the focused hierarchy tree constructed in `NP-CMD-REL-005`, `NP-CMD-REL-006`, and `NP-CMD-REL-007` as follows:

1.  **`<TreeNode>` Fields:** Each node in the `nit` tree MUST include at minimum the ten fields below (`NP-NIT-012`):
    - `ticket_id` (string): canonical `TicketID`;
    - `title` (string): ticket title;
    - `priority` (string): `"P0"`–`"P4"`;
    - `state` (string): `"open"`, `"deferred"`, or `"closed"`;
    - `ready` (boolean): computed readiness (`NP-READINESS-004`);
    - `claimed` (boolean): whether the ticket holds an active local claim;
    - `child_count` (non-negative integer): total count of direct non-deleted children of this ticket in the read model (retained even when `children` is `[]` due to compact mode or cycle termination);
    - `focused` (boolean): `true` if and only if this node is the target `<ticket_id>`, and `false` for every other node;
    - `expanded` (boolean): `true` for every node whose children were traversed — `root`, every ancestor on the path to `<ticket_id>`, `<ticket_id>` itself, all descendants of `<ticket_id>`, and every node inside a sibling subtree expanded by `--expand` (including childless nodes and nodes whose cyclic back-edge child was omitted) — and `false` for every non-path sibling kept compact by `--expand` (whose `children` array is `[]`, regardless of `child_count`);
    - `children` (array of `<TreeNode>`): included child nodes ordered in default ticket order (`NP-ORDERING-001`), or `[]` when the node is compact, childless, or has only cycle-omitted children.
2.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"root": <TreeNode>, "focused_id": "<canonical_id>", "dangling_parent_id": "<id>"|null, "cycle_detected": <bool>, "expand": "<target|siblings|all>"}`.
3.  **Output (`nitpicking`):** Display the hierarchy tree with parent-child nesting, showing each included node's canonical ID, priority, state, and title, distinguishing the focused ticket, conveying child counts for compact unexpanded siblings that have children, and indicating any dangling parent canonical ID or detected parent cycle when present (`NP-NITPICKING-008`).
