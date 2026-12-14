# Nitpicking CRDT Guide (Non-Normative)

> **Status:** Non-normative conceptual guide and design rationale. For the authoritative operation model, validity rules, and reduction contract, see [`v1/SPEC.md`](./v1/SPEC.md); for HLC advancement, merge conflict reporting, diagnostics, and repairs, see the CLI specification ([`cli/SPEC.md`](../cli/SPEC.md)).

Nitpicking is a local-first issue tracker: multiple developers and coding agents can work offline in separate copies of a workspace, create and edit tickets freely, and later merge their work without a central server or merge-conflict markers. To make merging deterministic and lossless, Nitpicking stores durable ticket history as an **operation-based Causal Tree CRDT** (Conflict-Free Replicated Data Type).

This guide explains the mental model behind that design from first principles — no prior CRDT background required. It walks through how the tree grows, how concurrent edits converge on one value, how the values that lost stay available for review, why each operation carries the fields it does, and how `MergeReport` tells you what happened during a merge.


## 1. Why Store Operations Instead of Snapshots?

If you only store the latest snapshot of each ticket (say, a row with `title`, `priority`, `state`, and `labels`) and try to merge two databases that diverged offline, you immediately lose information you need to merge cleanly:

- If Replica A has `env:dev` and Replica B does not have `env`, did Replica B _delete_ `env:dev`, or did Replica A _add_ `env:dev` after the two replicas split?
- If Replica A has `title: "Fix OAuth"` and Replica B has `title: "Fix login"`, was `"Fix OAuth"` a newer edit on top of `"Fix login"`, or did both happen concurrently?
- If Replica A deleted ticket `PRJ-a1b2c3` and Replica B still has `PRJ-a1b2c3`, should the ticket disappear or come back to life?

An **operation-based CRDT** avoids those guesses by recording every durable change as an immutable **Operation** record. Merging two workspaces then becomes mathematically simple: **take the set union of their operations (deduplicated by `op_id`), and replay the deterministic reduction rules**. Because set union is commutative (`A ∪ B = B ∪ A`), associative (`(A ∪ B) ∪ C = A ∪ (B ∪ C)`), and idempotent (`A ∪ A = A`), every replica holding the same set of operations automatically computes the exact same tickets — regardless of the order in which bundles arrived.


## 2. The Entire Workspace as One Single-Parent Causal Tree

Every durable mutation in a workspace is a node in **one single rooted, acyclic, single-parent Causal Tree**. Each operation carries a `causal_parent` pointer pointing upward to exactly one earlier operation (or `null` for `ticket_create`, which attaches to the workspace's implicit virtual root `∅`).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/01-workspace-tree-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/01-workspace-tree-light.svg">
  <img alt="The entire workspace modeled as one single-parent Causal Tree rooted at the implicit virtual workspace root ∅" src="./crdt-guide/01-workspace-tree-light.svg">
</picture>

Three deliberate design choices are visible right away in this picture:

1.  **Implicit Virtual Workspace Root (`∅`):** Rather than storing a generated `workspace_init` operation with a random ID, every workspace initialized with prefix `PRJ` agrees implicitly on the same root `∅`. Two developers who initialize `PRJ` workspaces independently on different machines can still merge cleanly into one single tree under `∅`, and full-database bundles from independently initialized workspaces carrying brand-new tickets never have to ship a synthetic root record.
2.  **Sub-Tickets Still Attach to `∅`, Not Their Parent Ticket:** Even when `PRJ-d3e4f5` is created with `parent: PRJ-a1b2c3`, its `ticket_create` attaches to `∅` (`causal_parent: null`), not to `PRJ-a1b2c3`'s `ticket_create`. A ticket's `parent` is a _mutable_ field — you can reparent or detach a ticket later — whereas Causal Tree edges are _immutable_ history. Keeping every ticket's causal subtree directly under `∅` keeps mutable hierarchy cleanly separated from immutable causality.
3.  **Pair-Scoped Relationships Also Attach Directly to `∅`:** Relationships (`blocking_set` and `related_set`) are facts about a _pair_ of tickets `[ticket_a, ticket_b]` (`ticket_a < ticket_b`), not a property owned by one arbitrary endpoint. Hanging their initial operations directly off `∅` (`causal_parent: null`) treats both endpoints symmetrically, lets ticket snapshots (`comment_add`, `ticket_delete`) observe all incident relationships equally, and lets concurrent initial relationship writes merge as ordinary competing children of `∅`.


## 3. How the Tree Grows: Semantic Parents, Not Chronological Chains

A common first misconception about Causal Trees is assuming that `causal_parent` points to "whatever operation happened most recently anywhere on the ticket." In a Causal Tree, `causal_parent` instead points to **the specific earlier operation that the new mutation semantically acts upon**.

Watch a single ticket grow across three steps on Replica A:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/02-tree-growth-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/02-tree-growth-light.svg">
  <img alt="Step-by-step growth of one ticket's Causal Tree across three mutations on Replica A" src="./crdt-guide/02-tree-growth-light.svg">
</picture>

Trace the arrows in Step 3:

- `A@2` (`field_update` for `title`) points to `A@1` (`ticket_create`), because `A@1` wrote the initial `title`.
- `A@4` (the second `title` update) points to `A@2`, because `A@2` wrote the `title` value that `A@4` replaced.
- `A@3` (`label_set` for `env:dev`) points to `A@1`, because no prior `env` label existed.
- `A@5` (`state_set` to `deferred`) points to `A@1` — **not** to `A@4` — because `A@5` is transitioning the ticket's `state` from `A@1`'s initial `open`, and the earlier `title` edit (`A@4`) did not touch `state`.

Each independently resolved part of a ticket or ticket pair is called a **slot** (`NPB1-MODEL-004`): each scalar field (`title`, `description`, `acceptance_criteria`, `priority`, `parent`), the lifecycle `state`, each label key, and each pair-scoped relationship edge. Because every ticket slot forms its own semantic branch off `ticket_create` (while relationship slots root at `∅`), editing `title` on Replica A and adding a label on Replica B never look like a conflict: they simply grow side-by-side branches under `ticket_create`. Comments are not a slot at all; they are a grow-only set (Section 6).

### What Every Operation Carries

Every operation in a `Bundle` (`NPB1-MODEL-002`) carries the same compact envelope:

| Field | Role |
| --- | --- |
| `op_id` | Globally unique printable ASCII ID used for set-union deduplication. |
| `causal_parent` | The single earlier `op_id` this operation acts upon (`null` for `ticket_create`, attaching to `∅`). |
| `replica_id` | Unpredictable ID of the workspace that authored the operation (used as a deterministic tie-breaker). |
| `hlc` | Hybrid Logical Clock `(physical_ms, logical_counter)` capturing causal progression and millisecond wall time. |
| `wall_time_ms` | Author's non-negative integer milliseconds since the Unix epoch UTC (`1970-01-01T00:00:00Z`, per `NPB1-MODEL-002` and `NPB1-TYPE-010`), used for `created_at` and comment ordering (CLI tools display and accept RFC 3339 UTC timestamps). |
| `author` | Validated `Author` who performed the mutation. |
| `ticket_id` or `endpoints` | Target scope by `op_type`: canonical `TicketID` for ticket-scoped operations, ordered `[ticket_a, ticket_b]` (`ticket_a < ticket_b`) for pair-scoped relationship operations, or omitted for `branch_dismiss` (derived from `causal_parent`). |
| `op_type` and `payload` | One of the ten typed operations summarized below. |

The ten operation types cover every durable change in Nitpicking:

| `op_type` | Local CLI `causal_parent` (`NP-WRITES-002`–`010`) | Valid `causal_parent` (`NPB1-VALID-002`) | Reduction Rule (`NPB1-REDUCE-001`–`009`) |
| --- | --- | --- | --- |
| `ticket_create` | `null` (workspace root `∅`) | `null` (workspace root `∅`) | Establishes ticket existence (at most one per `TicketID`) and sets `created_at` and creating `author`. Starts the winning path of every ticket-scoped slot. |
| `field_update` | Winning end of that field's slot | `ticket_create` or any earlier `field_update` for the same `field` | Winning path: the field's value is the one written by the slot's winning end. |
| `state_set` | Winning end of the lifecycle state slot | `ticket_create` or any earlier `state_set` with `state != "closed"` | `closed` anywhere in the subtree wins forever; otherwise the winning path decides between `open` and `deferred`. |
| `ticket_delete` | Winning end of the lifecycle state slot | `ticket_create` or any earlier `state_set` | Monotonic tombstone: any `ticket_delete` permanently deletes the ticket; payload carries `observed_leaf_ops` (ticket subtree + incident relationship leaves). |
| `label_set` | Winning end of that key's slot | `ticket_create`, or any earlier `label_set` or `label_remove` with matching ASCII case-folded `key` | Winning path: the label is present with this `(key, value)` when this operation is the slot's winning end. |
| `label_remove` | Winning end of that key's slot (the `label_set` holding the current value) | Any earlier `label_set` with matching ASCII case-folded `key` | Winning path: the label is absent when this operation is the slot's winning end. |
| `blocking_set` | Winning end of `{A, B}`'s blocking slot (`null` at `∅` if never written) | `null` (when `direction != "none"`) or an earlier `blocking_set` for the same `endpoints` with a differing `direction` | Winning path from `∅`: `"a_blocked_by_b"`, `"b_blocked_by_a"`, or `"none"`. Opposing directions compete in one slot, preventing 2-ticket cycles. |
| `related_set` | Winning end of `{A, B}`'s related-to slot (`null` at `∅` if never written) | `null` (when `state == "present"`) or an earlier `related_set` for the same `endpoints` with a differing `state` | Winning path from `∅`: `"present"` or `"absent"`. |
| `comment_add` | The ticket's `ticket_create` | The ticket's `ticket_create` | Grow-only set ordered by `(wall_time_ms, operation stamp)`; payload carries `observed_slot_ops` to detect possibly diverged context (`NPB1-REDUCE-009`). |
| `branch_dismiss` | Not emitted by any CLI command | Any earlier `field_update`, `state_set`, `label_set`, `label_remove`, `blocking_set`, `related_set`, or `comment_add` | Marks a losing slot end (`NPB1-REDUCE-008`) or a comment with possibly diverged context (`NPB1-REDUCE-009`) as reviewed; never changes a value (Section 7). |

Notice the distinction between **local CLI authoring** (`NP-WRITES-002`–`010`) and **bundle format validation** (`NPB1-VALID-002`). When a local CLI command writes a slot, it attaches exactly one operation to that slot's winning end in the local workspace, so sequential edits chain cleanly and the new value becomes the slot's value. After concurrent offline work is merged, however, an operation authored on another replica can legitimately sit on a branch that lost (for example, a `field_update` whose ancestor lost a fork to a greater stamp). Bundle validation (`NPB1-VALID-002`) therefore checks only matching operation type and field, key, or `endpoints` compatibility (plus strict HLC monotonicity and non-redundant relationship transitions), never whether `causal_parent` is on the winning path.


## 4. Breaking Ties Deterministically: Hybrid Logical Clocks and 4-Tuple Stamps

Plain wall-clock timestamps are notoriously unreliable across machines: Laptop A's clock can run two seconds behind Laptop B's clock, or two operations inside the same atomic call can happen in the exact same millisecond. If a CRDT relied only on raw wall clocks, an edit you made _after_ pulling your teammate's change could still lose to their older edit if your system clock lagged behind theirs.

Nitpicking solves this with a **Hybrid Logical Clock (HLC)** paired into a total **4-tuple operation stamp** (`NPB1-MODEL-003`):

```text
operation stamp = (hlc.physical_ms, hlc.logical_counter, replica_id, op_id)
```

Think of the HLC as a millisecond wall clock that **refuses to go backward**:

- **On a local write:** Take `next_ms = max(prev_ms, now_ms)`. If the clock stayed at `prev_ms` (same millisecond, or local clock ran behind), bump `logical_counter` by `1`; otherwise reset `logical_counter` to `0`.
- **On a merge (`bundle merge`):** Advance the local HLC past **both** the local HLC and the highest remote HLC across newly integrated operations. That guarantees every future write you make after merging carries a strictly greater stamp than everything you just merged — even if the remote laptop's clock was five minutes fast.
- **When two offline edits land on the exact same `(physical_ms, logical_counter)`:** Lexicographic comparison falls through to `replica_id` and then `op_id` (unsigned UTF-8 byte order). No two distinct operations can ever tie, so every implementation picks the exact same winner.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/03-hlc-and-stamps-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/03-hlc-and-stamps-light.svg">
  <img alt="Concurrent offline title edits breaking ties via 4-tuple operation stamps and advancing the HLC after merge" src="./crdt-guide/03-hlc-and-stamps-light.svg">
</picture>

Notice how the tree also makes **conflict detection** effortless here: `FA` and `FB` both write the `title` slot and share the parent `ticket_create`, one from each side of the merge, so `MergeReport` flags `concurrent_field_write` for `title`. Later, when Replica A reconciles both edits into `FC` (`"Fix OAuth + SSO"`), `FC` attaches to the winner `FB` and carries a higher HLC counter `(2000, 1)`. When Replica B pulls `FC`, it attaches to the end of B's own winning path, so B recognizes `FC` as a clean sequential follow-up and reports zero conflict.


## 5. One Rule for Every Slot: Walk the Winning Path

Every slot — a scalar field, the lifecycle state, a label key, or a relationship edge — resolves to exactly one value, and the rule that picks it is a walk down the tree (`NPB1-MODEL-004`):

1.  Start at the slot's root: the ticket's `ticket_create` for a ticket slot, or `∅` for a relationship slot.
2.  Look at the current operation's **competing children**: the children that write this same slot. Children that write other slots (or no slot, such as `comment_add`) are ignored.
3.  If there are none, stop. This operation is the slot's **winning end**, and the slot's value is whatever it wrote.
4.  Otherwise, step into the competing child with the **greatest** operation stamp and repeat from step 2.

Each step compares only siblings: the operations that wrote the same slot against the same parent. Nothing beneath a sibling is consulted when choosing between siblings, and once a sibling loses, its whole branch stops contributing to the slot's value — including operations beneath it that carry later stamps than anything on the winning path.

Labels show both halves of the rule. Suppose Replica A and Replica B both start with `env:dev` (`L1`) and then work offline:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/04-winning-path-labels-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/04-winning-path-labels-light.svg">
  <img alt="Resolving a label slot by walking the winning path: a remove competing with a set at one fork, and a later-stamped operation beneath a losing branch" src="./crdt-guide/04-winning-path-labels-light.svg">
</picture>

- **Panel A (Remove vs. Set at One Fork):** Replica A calls `label remove` for `env`, emitting `R1` (`label_remove`, `causal_parent: L1`). Concurrently, Replica B updates the label to `env:prod`, emitting `L2` (`label_set`, `causal_parent: L1`). Both write the `env` slot under `L1`, so they are competing children, and the greater stamp wins whichever kind of operation it belongs to. Here `L2` carries the greater stamp, so the label is present as `env:prod` (`NPB1-REDUCE-004`). Had `R1` carried the greater stamp, the label would be absent.
- **Panel B (Later Stamps Beneath a Losing Branch):** Replica A changes `env:dev` to `env:staging` (`L2`, stamp 5) and later to `env:qa` (`L4`, stamp 20), while Replica B changes it to `env:prod` (`L3`, stamp 10). The walk reaches `L1`, compares its two competing children `L2` and `L3`, and steps into `L3`. `L3` has no competing children, so the value is `env:prod`. `L4` is never compared with anything: it sits beneath the sibling that lost.

Panel B is the deliberate cost of the rule: a merge can replace a newer local value (`env:qa`) with an older remote one (`env:prod`), because the decision was made one level up, between `L2` and `L3`. In exchange, every replica resolves every slot with the same short walk, no operation ever has to be cleaned up after a merge, and the values that lost remain in the tree where they can be reviewed (Section 7).

The same walk resolves the other slot kinds:

- **Scalar Fields (`NPB1-REDUCE-002`):** The value is the one written by the winning end: a `field_update`, or the `ticket_create` payload when the field was never updated.
- **Lifecycle State (`NPB1-REDUCE-003`):** A `state_set("closed")` anywhere in the ticket's subtree closes the ticket on every replica, even on a branch that lost; closure is irreversible. Only when no such operation exists does the walk decide between `open` and `deferred`.
- **Relationships (`NPB1-REDUCE-005`):** Each canonical ticket pair `{A, B}` (`A < B`) has two independent slots rooted at `∅`: a unified blocking slot (`"none"`, `"a_blocked_by_b"`, or `"b_blocked_by_a"`) and a `related_to` slot (`"absent"` or `"present"`), each resolved by walking its winning path from `∅` (Section 6).

### Writes Always Extend the Winning Path

A local command that writes a slot emits exactly one operation and attaches it to the slot's winning end (`NP-WRITES-002`–`010`). The new operation is that end's only competing child, so the walk steps into it and the value just written becomes the slot's value. A label that was removed and is set again chains onto the `label_remove`; a relationship written for the first time attaches to `∅` (`causal_parent: null`) and subsequent changes chain onto its winning end. Commands never touch branches that lost.


## 6. Root-Level Pair Relationships and Comments with `observed_slot_ops`

Relationships (`blocking_set` and `related_set`) live in pair-scoped slots rooted directly at `∅` (`causal_parent: null`), while comments remain a grow-only set carrying `observed_slot_ops`:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/05-relationships-and-comments-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/05-relationships-and-comments-light.svg">
  <img alt="Root-level pair relationship slots under ∅ preventing 2-cycles, and comments with observed_slot_ops and branch_dismiss" src="./crdt-guide/05-relationships-and-comments-light.svg">
</picture>

- **Symmetric Pair Slots Under `∅`:** Every `blocking_set` and `related_set` carries `endpoints: [ticket_a, ticket_b]` with `ticket_a < ticket_b`. Initial writes attach directly to `∅` (`causal_parent: null`), so two replicas concurrently linking the same pair produce ordinary competing children of `∅` (never a collision like duplicate `ticket_create`). Both endpoints see the exact same relationship history projected from their own perspective (`NPB1-REDUCE-006`).
- **One Unified Blocking Slot Eliminates 2-Cycles:** Because `a_blocked_by_b`, `b_blocked_by_a`, and `none` share one blocking slot per pair `{A, B}`, two replicas that concurrently add opposing blocking directions compete directly at `∅`: the greater stamp wins and the opposing direction surfaces as an unreviewed alternative (`NPB1-REDUCE-008`) instead of forming a 2-ticket deadlock. Meanwhile `related_set` occupies its own independent slot under `∅` so adding `related_to` never conflicts with `blocking_set`.
- **Ticket Deletion Does Not Rewrite Neighbors:** Deleting ticket `B` emits only `ticket_delete(B)` — it never mutates ticket `A` or emits relationship operations. Any relationship where either endpoint is deleted is symmetrically omitted from active views, readiness calculations, and alternatives.
- **Immutable Comments and Possible Context Divergence:** Every `comment_add` hangs directly off `ticket_create` and carries `observed_slot_ops`: the sorted winning ends of all mutated ticket slots and active incident relationship slots observed when the comment was authored (excluding prior comments so payload size stays bounded by mutated slots). Because comments are prose, the CRDT cannot prove a comment is inaccurate, but `NPB1-REDUCE-009` deterministically detects when a comment _might_ refer to diverged context — either because a slot it observed lost a fork (or an observed active edge lost its peer to deletion), or because an unobserved winning write carries an earlier HLC than the comment — and `branch_dismiss` targeting `comment_add` lets a reviewer clear its unreviewed status.


## 7. Alternatives and Branch Dismissal

Picking one winner per slot keeps every replica in agreement, but the value that lost may be the one a human actually wants. The tree keeps enough structure to answer "what else could this have been?" without any extra bookkeeping (`NPB1-REDUCE-008`).

An **end** of a slot is an operation with no competing children: the last word on its own branch. The winning path stops at the **winning end**; every other end is a **losing end**. Each losing end expresses an outcome some replica arrived at and that the merge set aside. Take one `env` label whose tree is `create → {prod@10 | staging@5 → {qa@20 | dev@30}}`:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/06-alternatives-and-dismissal-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/06-alternatives-and-dismissal-light.svg">
  <img alt="A label slot with one winning end and two losing ends, before and after each losing end is marked with a branch_dismiss operation" src="./crdt-guide/06-alternatives-and-dismissal-light.svg">
</picture>

- **Panel A (After the Merge):** The walk compares `prod` (stamp 10) with `staging` (stamp 5) and stops at `prod`, the current value. The losing branch has two ends, `qa` and `dev`, so the slot has two **alternatives** and is **in conflict**. `staging` is not an alternative: its own author replaced it, so it is history rather than an outcome anyone ended on.
- **Panel B (After Review):** A reviewer who looks at an alternative and rejects it records that decision as a `branch_dismiss` operation whose `causal_parent` is the losing end. The operation has an empty payload; its envelope already records who dismissed the end (`author`) and when (`wall_time_ms`). A losing end with a `branch_dismiss` child is a **dismissed end** and is no longer an alternative. Once every losing end is dismissed, the slot is **settled**.

Three properties make dismissal safe to merge:

1.  **Dismissal Never Changes a Value:** A `branch_dismiss` writes no slot, so it is never a competing child and the walk never sees it. It only ever matters beneath a losing end. A reviewer who prefers an alternative adopts it with an ordinary write on the winning path (for example, `label set env:qa`), and separately dismisses the ends that were reviewed.
2.  **Every End Is Reviewed on Its Own:** Dismissing `qa` says nothing about `dev`. A slot stays in conflict until each losing end, including each end beneath a fork inside a losing branch, has been dismissed.
3.  **New Work Resurfaces:** If the replica that wrote `qa` later writes `env:uat` beneath it, `qa` gains a competing child and stops being an end. Its dismissal no longer matters, and `uat` is a fresh, undismissed losing end. A reviewer is never silently opted out of an outcome they have not seen.

Alternatives work the same way for every slot kind: a losing end can express a field value, a state, a label value or the label's absence, a blocking direction (`"none"`, `"a_blocked_by_b"`, or `"b_blocked_by_a"`), or a related-to state (`"absent"` or `"present"`). A closed ticket's lifecycle state has no alternatives because nothing can compete with closure, and a relationship slot has no alternatives once either endpoint is deleted. Finally, `branch_dismiss` can also target a `comment_add` to mark its possibly diverged context (`NPB1-REDUCE-009`) as reviewed without changing or hiding the comment.


## 8. Why `ticket_delete` Carries `observed_leaf_ops`

Every per-slot conflict check (`concurrent_field_write`, `concurrent_state_write`, `concurrent_label_write`, `concurrent_relationship_write`, and `superseded_by_close`) looks at one slot of a ticket's subtree, where the tree shape alone tells you with 100% accuracy whether one write knew about another.

`ticket_delete` is the one operation that affects **every** branch of a ticket simultaneously (title, state, labels, relationships, and comments). Because the Causal Tree is strictly single-parent, `ticket_delete`'s `causal_parent` points only to the winning end of the lifecycle state slot (`ticket_create` or a `state_set`). Without one extra piece of metadata, a single-parent tree could not tell these two scenarios apart:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/07-delete-observed-leaves-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/07-delete-observed-leaves-light.svg">
  <img alt="Side-by-side comparison of sequential delete versus concurrent edit and delete showing how observed_leaf_ops eliminates false positives" src="./crdt-guide/07-delete-observed-leaves-light.svg">
</picture>

- **Left (Scenario 1 — Sequential Delete):** Replica A creates `C`, Replica B adds label `L1` and syncs to A, and then Replica A deletes the ticket (`D`). Because `L1` is a leaf on `PRJ-a1b2c3` in A's local workspace when `D` is authored, `D` records `observed_leaf_ops: [L1]`. When B merges `D`, B checks whether `L1` is equal to or an ancestor of any op listed in `D.observed_leaf_ops`. It is — so **zero conflict** is reported.
- **Right (Scenario 2 — Concurrent Edit + Delete):** Replica B adds `L1` offline while Replica A deletes the ticket offline. When A authors `D`, the only leaf A knows is `C`, so `D` records `observed_leaf_ops: [C]`. Now `L1` is **not** equal to or an ancestor of anything in `D.observed_leaf_ops`. Merging in either direction symmetrically reports `superseded_by_delete(D, L1)`.

Why listing only **leaves** when authoring a local deletion (`NP-WRITES-006`) is mathematically complete: in any finite acyclic tree, every node you have ever seen is either a leaf or an ancestor of a leaf. Recording every leaf, ignoring `branch_dismiss` (both in the ticket's own subtree and in incident relationship slots), inside `ticket_delete`'s payload captures complete knowledge of everything affecting that ticket — even after prior merged forks (for example, `observed_leaf_ops: [F1, L1]`) — while keeping every Causal Tree edge and every CRDT state-reduction rule strictly single-parent. At the bundle validation layer (`NPB1-VALID-002`), however, entries in `observed_leaf_ops` do not have to remain leaves: later concurrent writes or merges can attach children beneath a recorded `op_id` (as in Scenario 2 above, where `C` is no longer a leaf once `L1` is merged). Bundle validation therefore requires only that each entry reference an existing non-`ticket_delete` operation targeting the same ticket or an incident relationship slot with a strictly smaller HLC (and that `ticket_delete.causal_parent` equals or is an ancestor of at least one entry).

And if **both** replicas deleted the ticket independently, each side's edits were observed by its own `ticket_delete`, so no edit is unobserved by deletion and no spurious conflict fires.

### Why `state_set("closed")` Does Not Need `observed_leaf_ops`

Although closing a ticket is irreversible just like deletion, `state_set("closed")` is only _semi-terminal_ — its scope is strictly single-branch:

1.  **Non-state edits are never suppressed by closure:** A `closed` ticket remains alive and editable. Updating fields (`title`, `description`, `acceptance_criteria`, `priority`, `parent`), setting or removing labels, managing relationships, and appending comments are all valid on a `closed` ticket, so concurrent non-state edits merge alongside `state_set("closed")` without conflict.
2.  **The only operation closure can override is another `state_set`:** Because every `state_set` operation already lives in the ticket's lifecycle state slot (pointing its `causal_parent` to the slot's winning end when it was written), checking whether the pre-merge winning end is a Causal Tree ancestor of `state_set("closed")` is already exact — even after an earlier merged state fork.

By contrast, `ticket_delete` is _cross-branch_: it terminates every branch on the ticket simultaneously, which is why `observed_leaf_ops` exists solely on `ticket_delete`.


## 9. Merging Workspaces, Structural Anomalies, and `TicketID` Collisions

When `nitpicking bundle merge` merges a same-prefix bundle into a workspace, it never aborts because of concurrent edits or conflicting hierarchies. Instead, it unions both operation sets under the shared implicit workspace root `∅`, recomputes every ticket deterministically, leaves local claims on surviving target tickets untouched, and reports a structured `MergeReport` (passing `--dry-run` previews the exact `MergeReport` without mutating the workspace, letting a human inspect or rewrite a bundle before committing). For workspace-free workflows, `nitpicking bundle combine` performs the same pure merge in memory over `[A, B, C, ...]` and reports outcomes relative to `A` against the combined union of everything after it:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/08-merge-and-collision-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/08-merge-and-collision-light.svg">
  <img alt="Merging two workspaces under the shared implicit root ∅, including disjoint tickets, shared ticket updates, and a rare TicketID collision" src="./crdt-guide/08-merge-and-collision-light.svg">
</picture>

### How `MergeReport` Finds Concurrent Writes

The four `concurrent_*` conflict categories share one test, the **merge fork** (`NP-MERGE-005`). For each slot, walk the winning path as it stood before the merge. If some operation on that path has both a competing child that was already present and a competing child that the merge brought in, the two sides wrote the same slot against the same parent without seeing each other. `MergeReport` names the greatest-stamp child from each side as `local_op` and `incoming_op`, and the greater stamp of the two is the `winner`, which is also the branch the post-merge walk steps into.

| Category | Slot |
| --- | --- |
| `concurrent_field_write` | A scalar field |
| `concurrent_state_write` | The lifecycle state of a ticket that is not closed after the merge |
| `concurrent_label_write` | A label key |
| `concurrent_relationship_write` | A canonical pair's `blocking` or `related_to` slot under `∅` |

An incoming operation that attaches to the pre-merge winning end is a clean follow-up, not a fork. An incoming operation that attaches beneath a branch that had already lost before the merge cannot change the value, so it is not reported either; it shows up as an alternative instead (Section 7).

### What Happens on a 1-in-1,073,741,824 Pairwise `TicketID` Collision?

Because 6-character Crockford's Base32 suffixes span `32^6 = 1,073,741,824` values, each pair of independently generated tickets has a 1-in-1,073,741,824 chance of colliding. Across larger offline divergences, birthday-paradox odds grow with the product of the two offline ticket counts (roughly ~0.00093% when merging two workspaces that each created 100 offline tickets, ~0.093% at 1,000 × 1,000, and ~2.30% at 5,000 × 5,000), so small offline divergences remain overwhelmingly collision-free. When two independent tickets do share the exact same `TicketID` (such as `PRJ-999999` in the diagram above):

1.  **At most one `ticket_create` per `TicketID` is valid:** Two unrelated tickets MUST NEVER collapse into one blended ticket, and silently discarding one ticket's subtree would either cause data loss or break CRDT associativity. Under `NPB1-VALID-002` item 1 and `NPB1-VALID-004`, any single bundle carrying multiple distinct `ticket_create` operations for the same `TicketID` is structurally invalid, and any cross-bundle union producing a `TicketID` collision is invalid as well.
2.  **Every `nitpicking bundle` command fails closed:** `bundle merge` (including `--dry-run`), `bundle combine`, and `bundle compare` all reject the collision with `validation_error` (exit `2`), reporting the colliding `TicketID`(s) without mutating workspace state, local claims, or destination files.
3.  **Resolution happens outside `nitpicking`:** Re-keying one of the colliding tickets in a bundle changes its `TicketID` (and any `parent`, `blocked_by`, `related_to`, or external references to it), so remediation belongs in an explicit external recovery tool rather than inside `nitpicking`.

### Why Structural Anomalies Converge Instead of Aborting

Local mutations enforce parent-child invariants (no cycles, depth ≤ 5, existing non-deleted parent), but two valid offline edits can still create an invalid hierarchy when merged — for example, Replica A sets `A.parent = B` while Replica B sets `B.parent = A`, or Replica A deletes `P` while Replica B creates child `C` under `P`.

Aborting the merge would stall collaboration and break CRDT commutativity. Instead, merging always converges, reports every persistent `parent_cycle`, `depth_exceeded`, and `dangling_parent` in `MergeReport.structural_anomalies`, surfaces the condition in readiness (`ancestor_cycle`, `ancestor_missing`) and `workspace doctor`, and provides deterministic one-check repairs via `workspace fix`.


## 10. Properties of Single-Parent Causal Trees

Compared to version vectors and general multi-parent DAGs, the single-parent Causal Tree structure has two defining architectural properties:

- **Constant-Size Operation Envelopes (vs. Version Vectors / Dotted Version Vectors):** Tracking a `replica_id -> counter` map per operation or per ticket grows linearly with the number of workspaces that have ever touched a repo (especially noticeable when short-lived coding agent sandboxes spin up fresh `replica_id`s). A single-parent Causal Tree keeps every normal operation constant-size: one `causal_parent` string and one `(physical_ms, logical_counter)` HLC pair.
- **Simple Tree Validation and Reduction (vs. Multi-Parent Causal DAGs):** Allowing multiple parents on every operation turns a simple tree into a general DAG, complicating validation, history projection, slot reduction, and clean-room implementations across languages. Scoping `observed_leaf_ops` strictly to the payload of `ticket_delete` (a terminal event) provides exact delete conflict detection while keeping the entire CRDT a plain single-parent tree.


## 11. Regenerating the Diagrams

Every diagram in this guide is compiled from its Pikchr source under [`./crdt-guide/`](./crdt-guide/) into paired `-light.svg` and `-dark.svg` files so GitHub renders crisp, theme-matched diagrams in both light and dark modes via `<picture>` elements:

```shell
for src in specs/bundle-format/crdt-guide/*.pikchr; do
    base="${src%.pikchr}"
    pikchr --svg-only "$src" > "${base}-light.svg"
    pikchr --svg-only --dark-mode "$src" > "${base}-dark.svg"
done
```
