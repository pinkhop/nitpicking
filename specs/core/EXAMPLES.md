# Nitpicking Core Library (`core`) — Example Catalog

**Version:** 0.1.0 &nbsp;|&nbsp; **Version Date:** 2026-12-02 &nbsp;|&nbsp; **Status:** Draft

**Governing Specification:** [Nitpicking Core Library (`core`) — Behavioral Specification](./SPEC.md) (`specs/core/SPEC.md`), version 0.1.0, dated 2026-12-02


## Purpose and Authority

> [!IMPORTANT]
> **This example catalog is normative but not comprehensive.** Every example shows how the specification requires the implementation to behave in that scenario; behavior that differs does not conform. Some requirements have no example here, and the specification owner may hold back further examples to assess conformance later. Passing every example does not mean your implementation is complete. Build against the full specification, and use these examples to confirm your understanding of it.

This catalog is normative but not comprehensive, and it is not a conformance test suite: it does not define when an implementation is complete, and it is not input for an automated test harness. Its scenarios serve two purposes: they pin down gray areas where the specification's prose admits more than one reasonable reading, and they cover enough of the contract's central behavior — normal operations, boundaries, rejections, readiness interactions, CRDT merges, and diagnostics — that passing handcrafted tests derived from every example gives a baseline of confidence in the illustrated behavior. The governing specification — [Nitpicking Core Library (`core`) — Behavioral Specification](./SPEC.md), version 0.1.0, dated 2026-12-02 — defines the complete conformance contract, including requirements that have no example in this catalog.

Every scenario in this catalog is a direct application entailed by the cited requirements in [`SPEC.md`](./SPEC.md). Clarifying scenarios — those resolving prose that permits multiple reasonable readings through an owner-confirmed interpretation — carry a top-level `clarification` block naming the ambiguity and stating the owner's binding reading.

If any published example appears to contradict [`SPEC.md`](./SPEC.md), treat the disagreement as a specification-package defect and report it to the specification owner — by opening an issue in this repository citing the example's stable `id` and the conflicting `CORE-*` requirement identifiers — rather than resolving the conflict locally by choosing either reading.

Tests derived from this catalog provide an additional behavioral check. They supplement — and never replace — the unit, collaboration, boundary, and component blackbox tests an implementation should maintain independently of these examples.


## Intended Implementor Workflow

Build your implementation against [`SPEC.md`](./SPEC.md), and use this catalog to verify your reading of the contract and identify valuable handcrafted tests. Normative status binds the observable behavior of the implementation, not the structure or layer of your tests: an implementation must behave as every example specifies, while you remain free to verify each behavior at whichever test level fits best or to rely on existing test coverage.

1.  Read an example alongside every `CORE-*` requirement listed in its `illustrates` field.
2.  Decide whether adding or updating an automated test is worthwhile by weighing existing coverage, behavioral risk, setup cost, execution speed, and long-term maintenance. A scenario may warrant one test, several focused tests, manual verification, or no new test when existing suites already cover the behavior.
3.  Choose the most suitable test level — unit, collaboration, boundary, or blackbox component — for the behavior in question. Although every example is written in blackbox terms against the public library contract, you do not need to run a full filesystem or multi-process harness for every scenario. Prefer fast, focused unit and collaboration tests for pure domain rules such as `TicketID` parsing, readiness evaluation, HLC advancement, and Causal Tree CRDT reduction, and reserve boundary tests for filesystem discovery, workspace integrity, locking, and cross-process concurrency.
4.  Handcraft your tests using fixtures and assertions controlled by the implementation, referencing the example's stable `id` (and the relevant `CORE-*` identifiers) in a test name or comment where traceability is helpful.


## Ownership and Independence

The specification owner maintains this catalog independently of implementation test suites, and its file layout, YAML structure, and wording are not a runtime interface.

- Implementors MUST NOT treat documents containing examples as input to a generic automated test harness.
- Implementors SHOULD NOT create tooling to generate automated test code from these examples.
- The specification owner may change the examples' representation language, YAML keys, file organization, and presentation at any time while preserving intellectual traceability through stable example IDs that are never reused.
- Implementation test suites should continue to pass across pure representation changes in this catalog. A change in specified behavior may require updating implementation tests; reorganizing or reformatting these example files should not.

YAML is used here because structured notation makes preconditions, operations, timestamps, and Causal Tree fixtures concise and unambiguous for human readers; it does not establish an execution interface. Checking YAML syntax, stable IDs, requirement links, and timestamp arithmetic while authoring the catalog is an authoring check, not an implementation test harness.


## How to Read This Catalog

Every example in this catalog is completely self-contained. Each scenario defines all relevant preconditions, workspace configuration, clocks, tickets, relationships, local claims, and bundles locally inside its own `given` block. There is no global setup, no shared fixture file, no inherited scenario default, no cross-example YAML anchor, and no dependency on state left behind by an earlier example. Common conventions explained in this guide govern how to interpret the notation; they never inject hidden setup.

### Catalog Map

The catalog is organized into eight topic files under [`examples/`](./examples/), each carrying the same catalog and governing-specification metadata header so any file remains identifiable if read on its own.

| File | Scope | Primary `CORE-*` Categories |
| --- | --- | --- |
| [`01-types-and-errors.yaml`](./examples/01-types-and-errors.yaml) | Text encoding, RFC 9839 validation, `TicketID` parsing, priorities, labels, timestamps, error precedence, redaction, clocks, and `GenerateSessionAuthor`. | `CORE-TYPE`, `CORE-ERR`, `CORE-DET`, `CORE-COMPAT` |
| [`02-workspace-lifecycle.yaml`](./examples/02-workspace-lifecycle.yaml) | `Init`, prefix-aware `DiscoverWorkspace`, `Open` and `Close`, `WorkspaceInfo`, `BeginReset` and `ConfirmReset`, cross-handle visibility, and lock contention. | `CORE-ENV`, `CORE-CONC`, `CORE-COMPAT` |
| [`03-ticket-lifecycle.yaml`](./examples/03-ticket-lifecycle.yaml) | `CreateTicket`, `UpdateTicket`, hierarchy guards, `TransitionState` cascades, `CloseCompleted`, `BatchUndefer`, `DeleteTicket` child modes, and no-op idempotency. | `CORE-TICKET`, `CORE-HIER`, `CORE-CONC` |
| [`04-relationships-labels-comments.yaml`](./examples/04-relationships-labels-comments.yaml) | `AddRelationship`, `RemoveRelationship`, `SetLabel`, `RemoveLabel`, `PropagateLabel`, `AddComment`, and `GetHistory`. | `CORE-TICKET`, `CORE-TYPE`, `CORE-CRDT` |
| [`05-readiness-and-claims.yaml`](./examples/05-readiness-and-claims.yaml) | Leaf-only computed readiness (`ready` and simultaneous `reasons_not_ready`), `ClaimByID`, `ClaimNextReady`, `ReleaseClaim`, `BreakClaim`, redaction, and claim atomicity. | `CORE-READY`, `CORE-CLAIM`, `CORE-HIER`, `CORE-CONC` |
| [`06-queries-and-views.yaml`](./examples/06-queries-and-views.yaml) | `GetTicket`, `ListTickets`, `ListReady`, `ListBlocked`, `SearchTickets`, `SearchComments`, `ListLabels`, `GetRelationshipSummary`, `GetTicketTree`, `GetDescendantProgress`, `GetGraph`, and `GetTally`. | `CORE-QUERY`, `CORE-READY`, `CORE-HIER` |
| [`07-bundles-and-crdt-merge.yaml`](./examples/07-bundles-and-crdt-merge.yaml) | Canonical Causal Tree bundles, HLC advancement, 4-tuple tie-breaking, CRDT reduction, `CreateBundle`, `RestoreBundle`, `MergeBundle`, `MergeWorkspace`, and `CombineBundles`. | `CORE-CRDT`, `CORE-CONC`, `CORE-COMPAT` |
| [`08-diagnostics-and-fixes.yaml`](./examples/08-diagnostics-and-fixes.yaml) | Read-only `Diagnose` checks, aggregation and deterministic ordering, and named idempotent `ApplyFix` remediations. | `CORE-DIAG`, `CORE-HIER`, `CORE-DET` |

Some requirements in [`SPEC.md`](./SPEC.md) — such as storage-level hardening recommendations (`CORE-CLAIM-008`, `CORE-CLAIM-009`), language-binding portability (`CORE-COMPAT-002`), and large-sample statistical randomness testing (`CORE-DET-004`) — are intentionally left without dedicated catalog entries; they remain binding parts of the specification.

### Structure of an Example

Every example follows strict Given / When / Then structure with a single execution phase so each scenario validates one cohesive behavior without chaining follow-up actions after assertions.

- **`id`:** A unique, stable kebab-case identifier scoped to the catalog. IDs remain unchanged across reorganizations or reformatting, and retired IDs are never reused. When an obsolete ID must remain visible to prevent reuse, only a `Retired` tombstone appears, with no prior content, reason, or successor mapping.
- **`summary`:** A single-sentence description of the scenario.
- **`illustrates`:** The `CORE-*` requirement identifiers from [`SPEC.md`](./SPEC.md) that the scenario puts into action. Listing an identifier traces the scenario to that requirement without claiming exhaustive coverage of it.
- **`given`:** All preconditions needed before the action runs — such as workspace prefix, clock instant, pre-existing tickets, active local claims, handles, filesystem entries, or input bundles. `given` establishes state only and is not the behavior under test.
- **`when`:** The single library operation (with its pseudocode `operation` name and `input`) being exercised. A handful of relational, sampling, ownership, or concurrency scenarios — such as merge commutativity, seeded or unseeded session-author checks, caller-ownership checks, or concurrent claim races — express their single behavior as one cohesive execution (`merge_orders`, `comparison_calls`, `repeat_consecutive_calls`, `steps`, or `concurrent_calls`) with no assertions interleaved between steps.
- **`then`:** Observable expectations only, evaluated after `when` finishes. Expectations appear under `result`, `outcome`, or `error` (the direct outcome of the call) and observable post-state keys such as `observable_workspace`, `observable_ticket`, `observable_tickets`, `observable_history`, `observable_bundle`, or `observable_filesystem`, describing what subsequent public library calls or filesystem inspections observe without prescribing private storage layouts. Abstract post-state predicates under `observable_workspace` — such as `hlc`, `active_reset_token_cleared`, `active_reset_token_unchanged`, and `deleted_ticket_ids` — summarize externally witnessable workspace state without implying extra fields on `WorkspaceInfo()`.
- **`because`:** Concise derivation explaining non-obvious outcomes such as error-precedence resolution, HLC arithmetic, 4-tuple stamp tie-breaking, or Causal Tree node survival.
- **`observation_note`:** Present only on scenarios whose external observation carries notable setup or execution cost — such as multi-process lock contention, concurrent claim races, or randomness-sample checks — so implementors can choose an appropriate verification strategy.

### Notation, Types, and Comparison Rules

- **Pseudocode API Mapping:** Operation names, parameter names, and record field names mirror the language-neutral pseudocode in [`SPEC.md`](./SPEC.md) Section 5 and Section 8. Implementations map these to idiomatic language constructs while preserving every observable semantic.
- **YAML Value Quoting:** Timestamps (`"2026-12-01T12:00:00.000Z"`), version strings (`"0.1.0"`), numeric-looking strings (`"3"`, `"404"`), and boolean-like strings are quoted so YAML parsers never coerce them into native dates, numbers, or booleans. All timestamps are UTC RFC 3339 instants, including `Z`-terminated fractional-precision forms such as `"2026-12-01T10:00:00Z"` versus `"2026-12-01T10:00:00.000Z"` where parsed-instant comparison differs from raw ASCII string order.
- **Absent vs. `null` vs. `""`:** In `UpdateTicket` patches, an omitted key means the caller did not supply that field (leave unchanged), whereas explicit `null` means the caller explicitly cleared the field. In ticket records and bundle operations, `parent: null` represents an absent parent, while `description: ""` and `acceptance_criteria: ""` represent empty text fields.
- **Partial vs. Exact Expectations:** When a `then` block lists a subset of ticket or workspace fields (for example, asserting `ready`, `reasons_not_ready`, and `blocked_by` without repeating `title` or `description`), omitted fields are unconstrained by that assertion and remain governed by [`SPEC.md`](./SPEC.md) — they do not forbid fields the contract permits or requires. Explicit human-readable predicate markers — tailored to each topic file rather than forming a fixed schema — express subset, exclusion, set-equality, or unchanged-state expectations whenever the contract allows variation (such as `includes_ticket_ids`, `excludes_ticket_ids`, `includes_results`, `excludes_comment_ids`, `operation_op_id_set`, `edges_set`, `unchanged: true`, and `unmodified: true`).
- **Ordered Sequences vs. Sets:** Where [`SPEC.md`](./SPEC.md) mandates deterministic order — such as `reasons_not_ready` canonical order, `ListReady`/`ClaimNextReady` queue order, `GetTicket.labels`, `GetHistory`, `GetGraph`, `MergeReport.conflicts`, and `Diagnose` findings — expected lists are ordered and exact in order. Where [`SPEC.md`](./SPEC.md) defines an unordered set (such as `bundle.operations` or edges within a `blocking_chains` component) or leaves ordering implementation-defined (such as relevance-ranked `SearchTickets` results), expectations use set or membership markers (`operation_op_id_set`, `edges_set`, `includes_ticket_ids`, `excludes_ticket_ids`) rather than asserting rank order.
- **Errors and Redaction:** `error` expectations assert the required `category` from `CORE-ERR-001`, a non-empty descriptive message (`message_non_empty: true` or `message` with `non_empty` / `non_empty_string`), applicable language-neutral structured context (`structured_context` or `context`, without prescribing host-language field names), and secret redaction (`redaction`, `omits_claim_tokens: true`, or `must_not_contain` for active or supplied `claim_token` and reset `confirmation_token` values). Exact diagnostic prose is never prescribed.
- **Unpredictable Identifiers and Tokens:** For generated `TicketID` suffixes, `claim_token` values, `replica_id` values, `confirmation_token` values, `comment_id` values, and `op_id` values, expectations assert format syntax, uniqueness, non-collision, or inequality with prior values rather than hardcoded random strings.
- **Implementation-Defined Latitude:** Expectations preserve every deliberate area of latitude in [`SPEC.md`](./SPEC.md), including broader search matching and relevance ranking beyond the whole-word recall floor (`CORE-QUERY-005`, `CORE-QUERY-006`), optional non-ASCII Unicode normalization and case folding (`CORE-TYPE-015`, `CORE-TYPE-016`), non-empty prose in diagnostic findings (`CORE-DIAG-002`), and optional additional fixable checks in `ApplyFix` (`CORE-DIAG-003`, marked with `fixable_type: "boolean"` where `SPEC.md` leaves fixability open).

### Worked Reading: `ready-closed-and-deleted-blockers-ignored`

Consider [`ready-closed-and-deleted-blockers-ignored`](./examples/05-readiness-and-claims.yaml) from [`05-readiness-and-claims.yaml`](./examples/05-readiness-and-claims.yaml), which illustrates `CORE-READY-003`, `CORE-READY-005`, `CORE-TICKET-020`, and `CORE-QUERY-001`:

```yaml
  - id: ready-closed-and-deleted-blockers-ignored
    summary: "Direct and inherited blocked_by edges targeting closed or deleted tickets do not trigger blocked or ancestor_blocked."
    illustrates:
      - CORE-READY-003
      - CORE-READY-005
      - CORE-TICKET-020
      - CORE-QUERY-001
    given:
      workspace:
        prefix: "APP"
        tickets:
          - id: "APP-c0001"
            title: "Closed direct blocker"
            state: "closed"
            priority: "P2"
            parent: null
            blocked_by: []
            claim: null
            created_at: "2026-12-01T08:00:00.000Z"
          - id: "APP-c0002"
            title: "Closed ancestor blocker"
            state: "closed"
            priority: "P2"
            parent: null
            blocked_by: []
            claim: null
            created_at: "2026-12-01T08:05:00.000Z"
          - id: "APP-p0001"
            title: "Open parent with resolved and deleted blockers"
            state: "open"
            priority: "P2"
            parent: null
            blocked_by:
              - "APP-c0002"
              - "APP-d0001"
            claim: null
            created_at: "2026-12-01T08:10:00.000Z"
          - id: "APP-t0001"
            title: "Open leaf with resolved and deleted blockers"
            state: "open"
            priority: "P2"
            parent: "APP-p0001"
            blocked_by:
              - "APP-c0001"
              - "APP-d0001"
            claim: null
            created_at: "2026-12-01T08:15:00.000Z"
        deleted_tickets:
          - id: "APP-d0001"
            note: "Previously existed and was permanently deleted (tombstoned); edges targeting APP-d0001 remain in CRDT history as inactive."
    when:
      operation: GetTicket
      input:
        ticket_id: "APP-t0001"
    then:
      result:
        id: "APP-t0001"
        state: "open"
        blocked_by:
          - "APP-c0001"
        ready: true
        reasons_not_ready: []
    because: "Only non-deleted open or deferred targets trigger blocked or ancestor_blocked (CORE-READY-003, CORE-READY-005). The closed non-deleted target APP-c0001 remains visible in GetTicket.blocked_by without blocking readiness, while the deleted target APP-d0001 is omitted from both user-visible relationships and blocking calculations (CORE-TICKET-020, CORE-QUERY-001)."
```

Reading the four parts of this scenario shows how every catalog entry maps to observable contract behavior:

- **What Is Given:** A workspace with prefix `"APP"` contains four non-deleted tickets and one permanently deleted (tombstoned) ticket `"APP-d0001"`. Open leaf `"APP-t0001"` sits under open parent `"APP-p0001"`. Both `"APP-t0001"` and `"APP-p0001"` have historical `blocked_by` edges targeting a `closed` ticket (`"APP-c0001"` and `"APP-c0002"`, respectively) and the deleted ticket `"APP-d0001"`. Neither `"APP-t0001"` nor `"APP-p0001"` is claimed, and `"APP-t0001"` has no children.
- **What Happens:** The caller invokes a single read operation, `GetTicket("APP-t0001")`.
- **Why the Expected Outcome Follows:** Under `CORE-READY-003` and `CORE-READY-005`, only a `blocked_by` edge targeting a non-deleted `open` or `deferred` ticket activates `blocked` or `ancestor_blocked`. Because `"APP-c0001"` and `"APP-c0002"` are `closed` and `"APP-d0001"` is deleted, neither condition holds, leaving `reasons_not_ready: []` and `ready: true`. Simultaneously, `CORE-TICKET-020` and `CORE-QUERY-001` require omitting deleted targets (`"APP-d0001"`) from user-visible `blocked_by` lists while keeping non-deleted `closed` targets (`"APP-c0001"`) visible in `GetTicket.blocked_by`.
- **What the Example Leaves Unconstrained:** The `then.result` block names only the five fields central to this scenario (`id`, `state`, `blocked_by`, `ready`, `reasons_not_ready`). Other required `GetTicket` fields (`title`, `description`, `acceptance_criteria`, `priority`, `author`, `parent`, `labels`, `created_at`, redacted claim metadata, `blocks`, `related_to`, `comments`, `child_count`) are still required by `CORE-QUERY-001` but are not re-asserted here. Likewise, the example does not prescribe how the implementation stores tombstones, caches readiness, or represents the `GetTicket` struct in any host programming language.
