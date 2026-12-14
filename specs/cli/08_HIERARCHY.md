# 8. Hierarchy, Depth, and Structural Anomalies

**NP-HIERARCHY-001:** Every parent-child traversal (including upward ancestor walks, downward descendant walks, readiness checks, cascading transitions, label propagation, tree queries, descendant progress, and diagnostics) MUST traverse strictly over **non-deleted** tickets and MUST NOT traverse through a deleted (tombstoned) ticket.

**NP-HIERARCHY-002:** Every upward ancestor walk and downward descendant walk starting from a ticket `T` MUST treat `T` as neither its own ancestor nor its own descendant and MUST terminate every branch safely in the presence of parent cycles without infinite recursion or looping.

**Note:** Although local mutations forbid creating parent cycles (`NP-HIERARCHY-004`), parent cycles can still exist in a workspace — for example, as a result of merging a bundle or restoring a bundle produced by combining two bundles.

**NP-HIERARCHY-003:** Hierarchy depth is defined strictly for non-deleted tickets anchored to a root (a non-deleted ticket whose `parent` is absent):

1.  A non-deleted root ticket has depth `1`.
2.  A non-deleted child of a ticket with defined depth _d_ has depth _d_ + 1.
3.  A non-deleted ticket whose upward `parent` walk encounters a deleted or unknown `parent` (`dangling_parent`) or enters a cycle (`parent_cycle`) has **undefined depth** — it MUST NOT be reported under `depth_exceeded` and MUST NOT be detached by `workspace fix depth_exceeded`.

**NP-HIERARCHY-004:** On any local mutation that sets a non-empty `parent` (`ticket create` or `ticket update`), the command MUST verify all six preconditions below (following `NP-HIERARCHY-001`–`003`). It MUST fail with `not_found` when precondition 1 fails, and MUST fail with `validation_error` when any of preconditions 2–6 fails:

1.  `parent` MUST identify a non-deleted ticket in the same workspace.
2.  `parent` MUST have a defined hierarchy depth under `NP-HIERARCHY-003` (rejecting any `parent` whose upward chain is dangling or cyclic).
3.  `parent` MUST NOT equal the ticket's own `ticket_id` and MUST NOT be a descendant of the ticket (preventing parent cycles).
4.  The resulting depth of the ticket and every non-deleted descendant in its subtree MUST NOT exceed 5 (`depth(parent) + subtree_height(ticket) <= 5`, where a leaf ticket has `subtree_height = 1`).
5.  `parent` MUST NOT be in state `closed` and MUST NOT have any non-deleted `closed` ancestor (applied unconditionally regardless of the child ticket's state).
6.  No active `blocked_by` relationship (`NP-CMD-REL-001`) is permitted in either direction between any ticket in the moved ticket's subtree (including the ticket itself on `ticket update`; on `ticket create`, the new ticket has no existing edges) and any ticket in `parent`'s ancestor chain (including `parent` itself); any such active `blocked_by` relationship MUST be rejected.

**Note:** Local mutations enforce `NP-HIERARCHY-004` and prevent closing a ticket that still has non-closed descendants without `--cascade` (`NP-CMD-STATE-007`), whereas a CRDT merge can introduce a parent cycle, depth greater than 5, a dangling parent, a non-closed descendant under a closed ancestor, or an ancestor-descendant `blocked_by` edge. Detaching a dangling or cyclic ticket (`parent = null`) or reparenting it onto a ticket with a defined hierarchy depth is permitted by `NP-HIERARCHY-004`. Attaching a ticket under a `deferred` parent (with no `closed` ancestor) is intentionally permitted; an `open` child attached under a `deferred` parent reports `ancestor_deferred` in `reasons_not_ready` (`NP-READINESS-003`) and surfaces under `deferred_ticket_with_open_descendant` (`NP-DIAGNOSTICS-001`).
