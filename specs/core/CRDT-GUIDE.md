# Nitpicking Core CRDT Guide (Non-Normative)

> **Status:** Non-normative conceptual guide and design rationale. For the authoritative behavioral contract, see [`SPEC.md`](./SPEC.md) (Section 8.7).

Nitpicking (`core`) is a local-first issue tracker: multiple developers and coding agents can work offline in separate copies of a workspace, create and edit tickets freely, and later merge their work without a central server or merge-conflict markers. To make merging deterministic and lossless, `core` stores durable ticket history as an **operation-based Causal Tree CRDT** (Conflict-Free Replicated Data Type).

This guide explains the mental model behind that design from first principles — no prior CRDT background required. It walks through how the tree grows, how concurrent edits converge, why each operation carries the fields it does, and how `MergeReport` tells you what happened during a merge.


## 1. Why Store Operations Instead of Snapshots?

If you only store the latest snapshot of each ticket (say, a row with `title`, `priority`, `state`, and `labels`) and try to merge two databases that diverged offline, you immediately lose information you need to merge cleanly:

- If Replica A has `env:dev` and Replica B does not have `env`, did Replica B _delete_ `env:dev`, or did Replica A _add_ `env:dev` after the two replicas split?
- If Replica A has `title: "Fix OAuth"` and Replica B has `title: "Fix login"`, was `"Fix OAuth"` a newer edit on top of `"Fix login"`, or did both happen concurrently?
- If Replica A deleted ticket `PRJ-a1b2c` and Replica B still has `PRJ-a1b2c`, should the ticket disappear or come back to life?

An **operation-based CRDT** avoids those guesses by recording every durable change as an immutable **Operation** record. Merging two workspaces then becomes mathematically simple: **take the set union of their operations (deduplicated by `op_id`), and replay the deterministic reduction rules**. Because set union is commutative (`A ∪ B = B ∪ A`), associative (`(A ∪ B) ∪ C = A ∪ (B ∪ C)`), and idempotent (`A ∪ A = A`), every replica holding the same set of operations automatically computes the exact same tickets — regardless of the order in which bundles arrived.


## 2. The Entire Workspace as One Single-Parent Causal Tree

Every durable mutation in a workspace is a node in **one single rooted, acyclic, single-parent Causal Tree**. Each operation carries a `causal_parent` pointer pointing upward to exactly one earlier operation (or `null` for `ticket_create`, which attaches to the workspace's implicit virtual root `∅`).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/01-workspace-tree-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/01-workspace-tree-light.svg">
  <img alt="The entire workspace modeled as one single-parent Causal Tree rooted at the implicit virtual workspace root ∅" src="./crdt-guide/01-workspace-tree-light.svg">
</picture>

Two deliberate design choices are visible right away in this picture:

1.  **Implicit Virtual Workspace Root (`∅`):** Rather than storing a generated `workspace_init` operation with a random ID, every workspace initialized with prefix `PRJ` agrees implicitly on the same root `∅`. Two developers who initialize `PRJ` workspaces independently on different machines can still merge cleanly into one single tree under `∅`, and delta bundles carrying a brand-new ticket never have to ship a synthetic root record.
2.  **Sub-Tickets Still Attach to `∅`, Not Their Parent Ticket:** Even when `PRJ-d3e4f` is created with `parent: PRJ-a1b2c`, its `ticket_create` attaches to `∅` (`causal_parent: null`), not to `PRJ-a1b2c`'s `ticket_create`. A ticket's `parent` is a _mutable_ field — you can reparent or detach a ticket later — whereas Causal Tree edges are _immutable_ history. Keeping every ticket's causal subtree directly under `∅` keeps mutable hierarchy cleanly separated from immutable causality.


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
- `A@4` (the second `title` update) points to `A@2`, because `A@2` was the winning `title` value that `A@4` replaced.
- `A@3` (`label_set` for `env:dev`) points to `A@1`, because no prior `env` label existed.
- `A@5` (`state_set` to `deferred`) points to `A@1` — **not** to `A@4` — because `A@5` is transitioning the ticket's `state` from `A@1`'s initial `open`, and the earlier `title` edit (`A@4`) did not touch `state`.

Because each independent aspect of a ticket (`title`, `description`, `acceptance_criteria`, `priority`, `parent`, `state`, each label key, each relationship, and comments) forms its own semantic branch off `ticket_create`, editing `title` on Replica A and adding a label on Replica B never look like a conflict: they simply grow side-by-side branches under `ticket_create`.

### What Every Operation Carries

Every operation in a `Bundle` (`CORE-CRDT-002`) carries the same compact envelope:

| Field | Role |
| --- | --- |
| `op_id` | Globally unique printable ASCII ID used for set-union deduplication. |
| `causal_parent` | The single earlier `op_id` this operation acts upon (`null` for `ticket_create`, attaching to `∅`). |
| `replica_id` | Unpredictable ID of the workspace that authored the operation (used as a deterministic tie-breaker). |
| `hlc` | Hybrid Logical Clock `(physical_ms, logical_counter)` capturing causal progression and millisecond wall time. |
| `wall_time` | Author's RFC 3339 UTC timestamp (used for human display, `created_at`, comment ordering, and `stale_deferred`). |
| `author` | Validated `Author` who performed the mutation. |
| `ticket_id` | Canonical `TicketID` matching the bundle's `prefix`. |
| `op_type` and `payload` | One of the nine typed operations summarized below. |

The nine operation types cover every durable change in `core`:

| `op_type` | `causal_parent` Target | Reduction Rule (`CORE-CRDT-005`) |
| --- | --- | --- |
| `ticket_create` | `null` (workspace root `∅`) | Establishes ticket existence; earliest stamp sets `created_at` and creating `author`. |
| `field_update` | Winning op for that scalar field (or canonical `ticket_create`) | Per-field Last-Write-Wins (greatest operation stamp wins). |
| `state_set` | Winning state op (or canonical `ticket_create`) | Monotonic lattice: `closed` beats `open`/`deferred` forever; otherwise LWW between `open` and `deferred`. |
| `ticket_delete` | Winning state op (or canonical `ticket_create`) | Monotonic tombstone: any `ticket_delete` permanently deletes the ticket; payload carries `observed_leaf_ops`. |
| `label_set` | Winning surviving `label_set` for same ASCII case-folded key (or canonical `ticket_create`) | Causal Tree add-wins: survives iff it has no child for that key; greatest surviving stamp wins. |
| `label_remove` | A surviving `label_set` for the same key | Retires the specific `label_set` node it points to. |
| `rel_add` | Canonical `ticket_create` | Causal Tree add-wins: survives iff it has no `rel_remove` child. |
| `rel_remove` | A surviving `rel_add` for the same edge | Retires the specific `rel_add` node it points to. |
| `comment_add` | Canonical `ticket_create` | Grow-only set: immutable comments ordered by `(wall_time, operation stamp)`. |


## 4. Breaking Ties Deterministically: Hybrid Logical Clocks and 4-Tuple Stamps

Plain wall-clock timestamps are notoriously unreliable across machines: Laptop A's clock can run two seconds behind Laptop B's clock, or two operations inside the same atomic call can happen in the exact same millisecond. If a CRDT relied only on raw wall clocks, an edit you made _after_ pulling your teammate's change could still lose to their older edit if your system clock lagged behind theirs.

`core` solves this with a **Hybrid Logical Clock (HLC)** paired into a total **4-tuple operation stamp** (`CORE-CRDT-003`, `CORE-CRDT-004`):

```text
operation stamp = (hlc.physical_ms, hlc.logical_counter, replica_id, op_id)
```

Think of the HLC as a millisecond wall clock that **refuses to go backward**:

- **On a local write:** Take `next_ms = max(prev_ms, now_ms)`. If the clock stayed at `prev_ms` (same millisecond, or local clock ran behind), bump `logical_counter` by `1`; otherwise reset `logical_counter` to `0`.
- **On a merge (`MergeBundle`):** Advance the local HLC past **both** the local HLC and the highest remote HLC across newly integrated operations. That guarantees every future write you make after merging carries a strictly greater stamp than everything you just merged — even if the remote laptop's clock was five minutes fast.
- **When two offline edits land on the exact same `(physical_ms, logical_counter)`:** Lexicographic comparison falls through to `replica_id` and then `op_id` (unsigned UTF-8 byte order). No two distinct operations can ever tie, so every implementation picks the exact same winner.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/03-hlc-and-stamps-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/03-hlc-and-stamps-light.svg">
  <img alt="Concurrent offline title edits breaking ties via 4-tuple operation stamps and advancing the HLC after merge" src="./crdt-guide/03-hlc-and-stamps-light.svg">
</picture>

Notice how the tree also makes **conflict detection** effortless here: `FA` and `FB` are siblings under `ticket_create` — neither is an ancestor of the other — so `MergeReport` flags `concurrent_field_write` for `title`. Later, when Replica A reconciles both edits into `FC` (`"Fix OAuth + SSO"`), `FC` attaches to the winner `FB` and carries a higher HLC counter `(2000, 1)`. When Replica B pulls `FC`, `FB` _is_ a Causal Tree ancestor of `FC`, so B recognizes `FC` as a clean sequential follow-up and reports zero conflict.


## 5. Causal Tree Add-Wins for Labels

Labels are where single-parent Causal Trees really shine compared to naive timestamp merging. Suppose Replica A and Replica B both start with `env:dev` (`L1`). While offline:

- Replica A decides the label is no longer needed and calls `RemoveLabel("env")`, emitting `R1` (`label_remove`, `causal_parent: L1`).
- Concurrently, Replica B updates the label to `env:prod`, emitting `L2` (`label_set`, `causal_parent: L1`).

In a naive "last timestamp wins" map, if `R1` happened one millisecond after `L2`, Replica A's removal of `env:dev` would silently wipe out Replica B's brand-new `env:prod` that Replica A had never seen. In `core`'s Causal Tree, the rule is one sentence (`CORE-CRDT-005` item 4):

> A `label_set` node **survives** if and only if it has **no child** (`label_set` or `label_remove`) for the same key.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/04-add-wins-labels-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/04-add-wins-labels-light.svg">
  <img alt="Causal Tree add-wins semantics for concurrent label removal versus replacement, and two-leaf fork cleanup" src="./crdt-guide/04-add-wins-labels-light.svg">
</picture>

Look at both panels:

- **Panel A (Concurrent Remove vs. Update):** `R1` is a child of `L1`, so `R1` retires `L1` — the exact node Replica A observed. `L2` (`env:prod`) has no children, so `L2` survives ("add-wins"). No version vectors or per-replica dot maps are needed; the single `causal_parent` edge already records what `R1` observed.
- **Panel B (Cleaning Up a Two-Leaf Fork):** Suppose two replicas concurrently changed `env:dev` to `env:staging` (`L2`) and `env:prod` (`L3`). After merging, both `L2` and `L3` are surviving leaves, so `core` exposes the greater stamp (`L3`, `env:prod`) and reports `concurrent_label_write`. If someone later calls `SetLabel("env", "qa")`, `core` atomically attaches `L4` (`env:qa`) under the winning leaf `L3` **and** emits a `label_remove` (`R2`) under the losing leaf `L2`. Retiring both leaves guarantees that if `L4` is ever removed later, the stale `L2` (`env:staging`) cannot resurrect from the dead.


## 6. Relationships (Add-Wins) and Comments (Grow-Only)

Relationships (`blocked_by` and `related_to`) use the exact same leaf-survival pattern as labels, while comments use an even simpler grow-only set:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/05-relationships-and-comments-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/05-relationships-and-comments-light.svg">
  <img alt="Add-wins semantics for symmetric related_to relationships across ticket subtrees and immutable grow-only comments" src="./crdt-guide/05-relationships-and-comments-light.svg">
</picture>

- **Symmetric `related_to`:** Calling `AddRelationship(A, "related_to", B)` emits `rel_add` on `A`'s subtree (`ticket_id = A, target_id = B`). If Replica B concurrently called `AddRelationship(B, "related_to", A)`, that emits a second `rel_add` on `B`'s subtree. The relationship `{A, B}` is active as long as _at least one_ `rel_add` leaf survives on either endpoint's subtree. When someone calls `RemoveRelationship`, `core` emits one `rel_remove` child on every currently surviving `rel_add` leaf across both subtrees.
- **Ticket deletion does not rewrite neighbors:** Deleting ticket `B` emits only `ticket_delete(B)` — it never mutates ticket `A` to delete `A`'s relationship ops. Any relationship targeting a deleted ticket is simply hidden in user-visible views and readiness checks, avoiding cascading cross-ticket mutations during merges.
- **Immutable comments:** Every `comment_add` hangs directly off canonical `ticket_create`. Comments are never edited or deleted individually, so merging comments is pure set union (deduplicated by `comment_id`) sorted by `(wall_time, operation stamp)`.


## 7. Why `ticket_delete` Carries `observed_leaf_ops`

Every per-aspect conflict check (`concurrent_field_write`, `concurrent_state_write`, `concurrent_label_write`, and `superseded_by_close`) lives inside a single branch of a ticket's subtree, so walking `causal_parent` upward tells you with 100% accuracy whether one write knew about another.

`ticket_delete` is the one operation that affects **every** branch of a ticket simultaneously (title, state, labels, relationships, and comments). Because the Causal Tree is strictly single-parent, `ticket_delete`'s `causal_parent` points only to the winning state op (`ticket_create` or winning `state_set`). Without one extra piece of metadata, a single-parent tree could not tell these two scenarios apart:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/06-delete-observed-leaves-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/06-delete-observed-leaves-light.svg">
  <img alt="Side-by-side comparison of sequential delete versus concurrent edit and delete showing how observed_leaf_ops eliminates false positives" src="./crdt-guide/06-delete-observed-leaves-light.svg">
</picture>

- **Left (Scenario 1 — Sequential Delete):** Replica A creates `C`, Replica B adds label `L1` and syncs to A, and then Replica A deletes the ticket (`D`). Because `L1` is a leaf on `PRJ-a1b2c` in A's local workspace when `D` is authored, `D` records `observed_leaf_ops: [L1]`. When B merges `D`, B checks whether `L1` is equal to or an ancestor of any op listed in `D.observed_leaf_ops`. It is — so **zero conflict** is reported.
- **Right (Scenario 2 — Concurrent Edit + Delete):** Replica B adds `L1` offline while Replica A deletes the ticket offline. When A authors `D`, the only leaf A knows is `C`, so `D` records `observed_leaf_ops: [C]`. Now `L1` is **not** equal to or an ancestor of anything in `D.observed_leaf_ops`. Both `A.MergeBundle(B)` and `B.MergeBundle(A)` symmetrically report `superseded_by_delete(D, L1)`.

Why listing only **leaves** is mathematically complete: in any finite acyclic tree, every node you have ever seen is either a leaf or an ancestor of a leaf. Recording the ticket's current leaf `op_id`s inside `ticket_delete`'s payload captures complete knowledge of the entire local subtree — even after prior merged forks (e.g., `observed_leaf_ops: [F1, L1]`) — while keeping every Causal Tree edge and every CRDT state-reduction rule strictly single-parent.

And if **both** replicas deleted the ticket independently, each side's edits were observed by its own `ticket_delete`, so no edit is unobserved by deletion and no spurious conflict fires.

### Why `state_set("closed")` Does Not Need `observed_leaf_ops`

Although closing a ticket is irreversible just like deletion, `state_set("closed")` is only _semi-terminal_ — its scope is strictly single-branch:

1.  **Non-state edits are never suppressed by closure:** A `closed` ticket remains alive and editable. Updating fields (`title`, `description`, `acceptance_criteria`, `priority`, `parent`), setting or removing labels, managing relationships, and appending comments are all valid on a `closed` ticket, so concurrent non-state edits survive a merge alongside `state_set("closed")` without conflict.
2.  **The only operation closure can override is another `state_set`:** Because every `state_set` operation already lives on the ticket's `state` branch (pointing its `causal_parent` to the prior winning state op), checking whether the pre-merge winning state op is a Causal Tree ancestor of `state_set("closed")` is already exact — even after an earlier merged state fork.

By contrast, `ticket_delete` is _cross-branch_: it terminates every branch on the ticket simultaneously, which is why `observed_leaf_ops` exists solely on `ticket_delete`.


## 8. Merging Workspaces, Structural Anomalies, and `TicketID` Collisions

When `MergeBundle` or `MergeWorkspace` merges two same-prefix workspaces, it never aborts because of concurrent edits or conflicting hierarchies. Instead, it unions both operation sets under the shared implicit workspace root `∅`, recomputes every ticket deterministically, leaves local claims on surviving target tickets untouched, and returns a structured `MergeReport` (passing `dry_run: true` previews the exact `MergeReport` without mutating the workspace, letting a human inspect or rewrite a bundle before committing). For workspace-free workflows, `CombineBundles([A, B, C, ...])` performs the same pure merge in memory and returns `{bundle, report}` evaluated relative to `A` against the combined union of everything after it:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./crdt-guide/07-merge-and-collision-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./crdt-guide/07-merge-and-collision-light.svg">
  <img alt="Merging two workspaces under the shared implicit root ∅, including disjoint tickets, shared ticket updates, and a rare TicketID collision" src="./crdt-guide/07-merge-and-collision-light.svg">
</picture>

### What Happens on a 1-in-33,554,432 `TicketID` Collision?

Because 5-character Crockford's Base32 suffixes span 32^5 = 33,554,432 values, independent offline workspaces can theoretically generate the exact same `TicketID` (such as `PRJ-99999` in the diagram above). When they merge:

1.  **The workspace still stays one single rooted tree:** both `ticket_create` operations carry `causal_parent: null` and sit cleanly as siblings under `∅`.
2.  **Deterministic reduction picks one materialized ticket:** the `ticket_create` with the smallest operation stamp supplies `created_at` and creating `author`, while each scalar field (`title`, `priority`, `parent`, etc.) reduces independently by LWW across both creates and any later `field_update`s.
3.  **`MergeReport` flags it loudly:** `MergeReport.conflicts` emits a dedicated `ticket_id_collision` entry pairing the two colliding `ticket_create` operations so a human or administrative tool immediately sees that two independent tickets collided on the same ID rather than mistaking it for an ordinary concurrent edit.

### Why Structural Anomalies Converge Instead of Aborting

Local mutations enforce parent-child invariants (no cycles, depth ≤ 5, existing non-deleted parent), but two valid offline edits can still create an invalid hierarchy when merged — for example, Replica A sets `A.parent = B` while Replica B sets `B.parent = A`, or Replica A deletes `P` while Replica B creates child `C` under `P`.

Aborting the merge would stall collaboration and break CRDT commutativity. Instead, `MergeBundle` always converges, reports every persistent `parent_cycle`, `depth_exceeded`, and `dangling_parent` in `MergeReport.structural_anomalies`, surfaces the condition in readiness (`ancestor_cycle`, `ancestor_missing`) and `Diagnose`, and provides deterministic one-check repairs via `ApplyFix`.


## 9. Why Single-Parent Causal Trees Instead of Version Vectors or Multi-Parent DAGs?

During design, two common CRDT alternatives were considered and intentionally set aside:

- **Version Vectors / Dotted Version Vectors (maps of `replica_id -> counter`):** Tracking a vector map per operation or per ticket grows linearly with the number of workspaces that have ever touched a repo (especially painful when short-lived coding agent sandboxes spin up fresh `replica_id`s). A single-parent Causal Tree keeps every normal operation constant-size: one `causal_parent` string and one `(physical_ms, logical_counter)` HLC pair.
- **Multi-Parent Causal DAGs (every op listing `observed_op_ids`):** Allowing multiple parents on every operation turns a simple tree into a general DAG, complicating validation, history projection, add-wins survival rules, and clean-room implementations across languages. Scoping `observed_leaf_ops` strictly to the payload of `ticket_delete` (a rare terminal event) gives us exact delete conflict detection while keeping the entire CRDT a plain single-parent tree.


## 10. Regenerating the Diagrams

Every diagram in this guide is compiled from its Pikchr source under [`./crdt-guide/`](./crdt-guide/) into paired `-light.svg` and `-dark.svg` files so GitHub renders crisp, theme-matched diagrams in both light and dark modes via `<picture>` elements:

```shell
for src in specs/core/crdt-guide/*.pikchr; do
    base="${src%.pikchr}"
    pikchr --svg-only "$src" > "${base}-light.svg"
    pikchr --svg-only --dark-mode "$src" > "${base}-dark.svg"
done
```
