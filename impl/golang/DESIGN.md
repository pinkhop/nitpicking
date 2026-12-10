# Nitpicking Go Implementation — Design Document

- **Version:** 0.8.0
- **Version Date:** 2026-12-09
- **Status:** Draft
- **Module Path:** `github.com/pinkhop/nitpicking/impl/golang`
- **Target Go Version:** Go `1.27.4` (pinned in repository root `mise.toml` and synchronized with `impl/golang/go.mod`)
- **Scope:** `core` library ([`specs/core/SPEC.md`](../../specs/core/SPEC.md)), `bundle-format/v1` codec ([`specs/bundle-format/v1/SPEC.md`](../../specs/bundle-format/v1/SPEC.md)), `np` agent-safe CLI ([`specs/np/SPEC.md`](../../specs/np/SPEC.md)), and `nitpicking` human-centric CLI ([`specs/nitpicking/SPEC.md`](../../specs/nitpicking/SPEC.md) and [`NITPICKING_UI_DESIGN.html`](./NITPICKING_UI_DESIGN.html))


## Purpose and Scope

This document defines the software architecture, package layout, dependency boundaries, persistence strategy, CLI driving-adapter architecture, and verification plan for the Go implementation of Nitpicking under `impl/golang/`. It translates the language-neutral behavioral contracts in [`specs/core/SPEC.md`](../../specs/core/SPEC.md) (`CORE-*`), [`specs/bundle-format/v1/SPEC.md`](../../specs/bundle-format/v1/SPEC.md) (`NPB1-*`), [`specs/np/SPEC.md`](../../specs/np/SPEC.md) (`NP-*`), and [`specs/nitpicking/SPEC.md`](../../specs/nitpicking/SPEC.md) (`NTPK-*`) into a concrete, idiomatic Go module structured with the Ports & Adapters (Hexagonal) Architecture. Because [`specs/nitpicking/SPEC.md`](../../specs/nitpicking/SPEC.md) intentionally leaves visual presentation, TTY/pipe adaptation, and rich-content authoring input mechanics implementation-defined, the Go implementation's presentation contract is specified in [`NITPICKING_UI_DESIGN.html`](./NITPICKING_UI_DESIGN.html).

This design covers the reusable `core` implementation, its public driving-side API, value validators, and configurator under `pkg/`, its internal driven-port contracts and adapters (`bbolt`, `memstore`, `memsearch`, `wallclock`, and `idgen`), the standalone `bundle-format/v1` CBOR Sequence codec under `pkg/codecs/bundlev1/`, the agent-safe `np` CLI under `cmd/np/` and `internal/driving/np/`, and the full human-centric `nitpicking` CLI under `cmd/nitpicking/` and `internal/driving/nitpicking/`.

The specifications under `specs/` remain the sole authoritative source of truth for observable behavior. Whenever any implementation detail conflicts with a normative requirement in `specs/`, the specification governs.


## Architectural Style: Go API-First Ports & Adapters

The Go module is classified as a **mixed module**: it ships first-party executables (`cmd/np/` and `cmd/nitpicking/`) while also exposing a clean public Go surface under `pkg/` so external Go callers and future driving adapters (such as a local web UI or external-tracker bridge) can assemble and drive Nitpicking without importing `internal/` packages.

Because Go interfaces are satisfied implicitly and belong in the consuming package, this implementation follows an **API-first** Go Ports & Adapters architecture rather than pre-declaring separate `ports/` packages:

1.  **Core Owns Domain Truth and Defines Driven Ports (`internal/core/`):** All domain invariants, Causal Tree CRDT operation emission and reduction, Hybrid Logical Clock progression, leaf-only readiness evaluation, hierarchy traversal, local claim rules, diagnostics, and automated fixes live inside `internal/core/`. Pure standard-library `CORE-TYPE-*` value parsers and validators (RFC 9839 Unicode Assignables, Crockford's Base32 ticket ID parsing, prefixes, authors, priorities, states, labels, titles, non-whitespace text, and whole-millisecond UTC timestamps) live in `pkg/nitpicking/` so driving adapters can validate workspace-independent inputs before workspace discovery without importing `internal/core/`, while `internal/core/validation/` delegates to them and retains `golang.org/x/text`-backed Unicode comparison keys and search recall matching. Because `internal/core/` is the consumer of external capabilities, it defines its driven-port interfaces (`ForStoringWorkspaces`, `ForSearchingTickets`, `ForReadingTime`, and `ForGeneratingIDs`) together with their driven-port request, result, and failure types. It never imports concrete adapters or infrastructure libraries.
2.  **Driven Adapters Satisfy Core Contracts Implicitly (`internal/adapters/driven/`):** Driven adapters own their storage schemas, indexing engines, query execution, locking, and transaction mechanics. Each adapter imports `internal/core/` only as needed for driven-port contract types (and `pkg/nitpicking/` for shared domain value types) and satisfies the relevant `For<ThingPortDoes>` interface(s) implicitly. Because `internal/core/` programs exclusively against its consumer-defined driven ports, swapping persistence engines or replacing the inverted-token search index with an independent full-text or embedding+vector search engine requires zero changes to `internal/core/`.
3.  **Public Driving-Side API and Assembly (`pkg/nitpicking/` and `pkg/configurator/`):** `internal/core/` exposes its driving-side operations concretely rather than pre-defining driving-port interfaces. For external callers and first-party driving adapters alike, `pkg/nitpicking/` exposes the caller-facing domain value types, pure `CORE-TYPE-*` validators and parsers, request and result types, logical CRDT bundle types, and structured error categories, while `pkg/configurator/` accepts typed `Settings`, assembles `internal/core/` with concrete driven adapters, and returns the assembled public driving-side API handle (thin shims delegating to `internal/core/` without exposing any `internal/` types or driven-port details).
4.  **Driving Adapters Define Minimal Local Driving Ports (`internal/driving/` and External Callers):** Each driving adapter defines only the narrow driving-port interface(s) covering the exact subset of the public driving-side API it invokes, accepts those local interfaces rather than concrete application types, and uses them as its seam for test doubles. When an entry point wires the assembled application from `pkg/configurator/` into a driving adapter, the Go compiler verifies interface satisfaction at build time. For `np`, this enforces its non-destructive trust boundary at compile time: `internal/driving/np/` simply never declares privileged operations in its local driving-port interfaces.

```text
           External Go Callers        cmd/nitpicking            cmd/np
           (define narrow             (internal/driving/        (internal/driving/
            driving ports)             nitpicking/ narrow        np/ non-destructive
                 │                     driving ports)            driving ports)
                 └───────────────────────────┬───────────────────────────┘
                                             │ wired via
                                             ▼
                                ┌─────────────────────────┐
                                │   pkg/configurator/     │
                                │  (Settings & Assembly)  │
                                └────────────┬────────────┘
                                             │ returns public
                                             │ driving-side API
                                             ▼
┌────────────────────────┐      ┌─────────────────────────┐
│  pkg/codecs/bundlev1/  │      │     internal/core/      │
│   (Standalone CBOR     │      │  Domain Invariants,     │
│    Sequence Codec)     │      │  Concrete Driving API,  │
└───────────┬────────────┘      │  & Driven Port Contracts│
            │ uses              │  (ForStoringWorkspaces, │
            ▼                   │   ForSearchingTickets,  │
┌────────────────────────┐      │   ForReadingTime,       │
│    pkg/nitpicking/     │◄─────┤   ForGeneratingIDs)     │
│  (Public Domain, CRDT, │      └────────────▲────────────┘
│   & Error Value Types) │                   │ satisfied implicitly by
└────────────────────────┘                   │
                                ┌────────────┴────────────────────────────┐
                                │        internal/adapters/driven/        │
                                │  bbolt/ · memstore/ · memsearch/ ·      │
                                │  wallclock/ · idgen/                    │
                                └─────────────────────────────────────────┘
```

### Factory and Open Workspace Handle Lifecycle

Because [`specs/core/SPEC.md`](../../specs/core/SPEC.md) distinguishes workspace-free operations (`Init`, `DiscoverWorkspace`, `Open`, `Diagnose`, `CombineBundles`, and `GenerateSessionAuthor`) from handle-scoped operations on an initialized `.np/` workspace (including idempotent `Close` per `CORE-ENV-005` and cross-workspace `MergeWorkspace` per `CORE-CRDT-011`), assembly follows a two-tier **Factory and Open Workspace Handle** pattern:

- `pkg/configurator/` accepts typed `Settings` (selecting the persistence backend, search backend, and optional overrides) and returns the assembled top-level public application handle exposing workspace-free operations (`Init`, `DiscoverWorkspace`, `Open`, `Diagnose`, `CombineBundles`, and `GenerateSessionAuthor`).
- Calling `Open` delegates per-workspace backend initialization through `internal/core/`'s driven-port interfaces (keeping all concrete adapter construction inside driven adapters wired by `pkg/configurator/`) and returns an assembled open workspace handle exposing all workspace-scoped operations (`WorkspaceInfo`, `Reset`, ticket/relationship/label/comment/claim/fix mutations, queries/views/history, bundle operations, and idempotent `Close`).
- For `MergeWorkspace`, the operation accepts a minimal consumer-defined bundle-source interface (for example, providing the source workspace's canonical path and logical bundle snapshot) that any open workspace handle satisfies implicitly, preserving strict isolation while supporting deadlock-free snapshot-then-merge execution (`CORE-CRDT-011`).

### Error Translation across Port Boundaries

Driven adapters translate engine-native errors (`bbolt` lock timeouts, I/O errors, corruption, or version mismatches) into structured driven-port failure classifications defined in `internal/core/`. `internal/core/` translates every driven-port failure into the six normative `core` error categories defined in `CORE-ERR-001` (`not_found`, `claim_conflict`, `validation_error`, `prefix_mismatch`, `already_exists`, and `storage_error`), preserving underlying failures strictly as wrapped diagnostic causes and never leaking secret tokens (`claim_token`) into error values (`CORE-ERR-002`, `CORE-CLAIM-007`).

Driving callers inspect the structured error category programmatically rather than inspecting underlying adapter causes, cleanly distinguishing caller problems (`validation_error`, `not_found`, `prefix_mismatch`, `claim_conflict`, `already_exists`) from black-box storage or internal faults (`storage_error`).


## Package Layout

The directory tree below maps out every package in the Go implementation and its architectural responsibility without prescribing individual source files or exported symbol signatures. Packages are named by what they provide rather than generic container names (avoiding `models`, `utils`, `helpers`, or `common`), and tool pins live in the repository root `mise.toml` in keeping with monorepo conventions.

```text
<repo-root>/
├── mise.toml                                         # Root monorepo tool pins (exact Go 1.27.4 + direct analysis tools)
├── mise.lock                                         # Reproducible mise tool lockfile
└── impl/
    └── golang/
        ├── DESIGN.md                                 # This design document
        ├── Makefile                                  # Standard Go quality, test, and build targets
        ├── go.mod                                    # Module definition (go 1.27.4, synced with root mise.toml)
        ├── go.sum                                    # Dependency checksums
        ├── cmd/                                      # Executable entry points
        │   ├── np/                                   # Lite, agent-safe JSON-only CLI binary and //go:build blackbox suite
        │   └── nitpicking/                           # Full, human-centric CLI binary and //go:build blackbox suite
        ├── pkg/                                      # Public contracts, standalone codecs, and assembly
        │   ├── nitpicking/                           # Caller-facing domain, CRDT bundle, request/result (including
        │   │                                         # DeleteTicketResult), error types, and pure stdlib CORE-TYPE-* validators
        │   ├── codecs/
        │   │   └── bundlev1/                         # Standalone NPB1 Core Deterministic CBOR Sequence codec (`package bundlev1`)
        │   └── configurator/                         # Public Settings, dependency assembly, and assembled public driving-side API
        └── internal/                                 # Private implementation, driven adapters, and CLI driving adapters
            ├── core/                                 # Domain logic, concrete driving-side API, and consumer-defined driven-port
            │   │                                     # interfaces (ForStoringWorkspaces, ForSearchingTickets, ForReadingTime,
            │   │                                     # ForGeneratingIDs) with their driven contract types
            │   ├── validation/                       # Delegates CORE-TYPE-* checks to pkg/nitpicking/; owns Unicode NFC/folding
            │   │                                     # comparison keys and CORE-QUERY-005 whole-word recall matching
            │   ├── causaltree/                       # Causal Tree op emission, reduction, HLC, merge, and conflicts
            │   ├── hierarchy/                        # Cycle-safe traversals, depth rules, and readiness evaluation
            │   └── diagnostics/                      # Health checks (CORE-DIAG-001) and idempotent fixes (CORE-DIAG-003)
            ├── adapters/
            │   └── driven/                           # Driven adapters satisfying internal/core interfaces implicitly
            │       ├── bbolt/                        # Production bbolt + CBOR persistence + inverted-token search adapter
            │       ├── memstore/                     # Canonical in-memory behavioral adapter for ForStoringWorkspaces
            │       ├── memsearch/                    # Canonical in-memory behavioral adapter for ForSearchingTickets
            │       ├── wallclock/                    # Production host UTC wall-clock adapter for ForReadingTime
            │       └── idgen/                        # Production ID, token, and session-author generator for ForGeneratingIDs
            └── driving/                              # Internal CLI driving adapters; each defines minimal local
                │                                     # driving-port interfaces over pkg/nitpicking/ types
                ├── np/                               # Self-contained agent-safe JSON CLI adapter (NP-*, non-destructive subset)
                └── nitpicking/                       # Self-contained human-centric CLI adapter (NTPK-*, full 44-leaf surface)
                    ├── render/                       # Stateless 8-pattern renderers, wrapped GFM prose, ANSI/NO_COLOR/16-color, width, and TSV
                    └── forms/                        # Inline charmbracelet/huh forms on stderr behind AuthoringPrompter
```

### Dependency Direction Rules

To keep the module free of circular imports and preserve strict hexagonal boundaries:

- `pkg/nitpicking/` has zero internal or third-party dependencies beyond the Go standard library (including its pure `CORE-TYPE-*` validators and parsers).
- `pkg/codecs/bundlev1/` imports `pkg/nitpicking/` and `github.com/fxamacker/cbor/v2`; it does not import `pkg/configurator/` or `internal/`.
- `internal/core/` (and its focused subpackages `validation/`, `causaltree/`, `hierarchy/`, and `diagnostics/`) imports `pkg/nitpicking/`, standard-library packages, and `golang.org/x/text`; it never imports `internal/adapters/`, `internal/driving/`, or `pkg/configurator/`.
- `internal/adapters/driven/*` import `internal/core/` (only for the driven-port contract types), `pkg/nitpicking/`, and their respective integration libraries (`go.etcd.io/bbolt` and `github.com/fxamacker/cbor/v2`), satisfying `internal/core/`'s driven-port interfaces implicitly.
- `pkg/configurator/` imports `pkg/nitpicking/`, `internal/core/`, and `internal/adapters/driven/*` to assemble the dependency graph and expose the public driving-side API via thin wrappers over `internal/core/` (keeping concrete core handles in unexported fields so no `internal/` type appears in any exported `pkg/` signature).
- `internal/driving/np/` and `internal/driving/nitpicking/` (as well as external driving adapters in other Go modules) import `pkg/nitpicking/`, standard-library packages, and `github.com/urfave/cli/v3`, defining their minimal driving-port interfaces locally; neither ever imports `internal/core/`, `internal/adapters/`, or `pkg/configurator/`. `internal/driving/nitpicking/` additionally imports `pkg/codecs/bundlev1/` for CRDT bundle encoding and decoding, uses `github.com/yuin/goldmark` in `internal/driving/nitpicking/render/` for TTY GFM prose rendering, and isolates `charmbracelet/huh` inside `internal/driving/nitpicking/forms/` behind a consumer-defined `AuthoringPrompter` interface.
- Executable entry points under `cmd/` (`cmd/np/` and `cmd/nitpicking/`) call `pkg/configurator/` to obtain the assembled application, wire OS streams and TTY/terminal-width detection (`golang.org/x/term`), and inject the application into the driving adapter.

### Command-Line Applications Overview

- **`cmd/np/` and `internal/driving/np/`:** Wires the assembled application from `pkg/configurator/` into the self-contained `internal/driving/np/` adapter, whose local driving-port interfaces declare only the agent-safe, non-destructive operations (`NP-*`) — permanently excluding workspace initialization, reset, permanent ticket deletion, claim breaking, batch close-completed, and bundle operations at compile time.
- **`cmd/nitpicking/` and `internal/driving/nitpicking/`:** Wires the assembled application from `pkg/configurator/` and the codec in `pkg/codecs/bundlev1/` into the self-contained `internal/driving/nitpicking/` adapter, whose local driving-port interfaces cover the full 44-leaf human-centric operator surface (`NTPK-*`) while permanently excluding `MergeWorkspace` at compile time (`NTPK-CLI-010`). Keeping `internal/driving/nitpicking/` separate from `internal/driving/np/` avoids premature coupling between divergent JSON and human-UI adapters; small pure helpers (such as RFC 3339 `--reference-time` parsing) are extracted only where genuine, non-speculative duplication warrants it.


## Core Domain and CRDT Implementation (`internal/core/`)

`internal/core/` owns every behavioral rule in [`specs/core/SPEC.md`](../../specs/core/SPEC.md) without delegating business invariants to storage adapters.

### Validation, Identifiers, and Unicode Semantics

- **Pre-Mutation Precedence (`CORE-ERR-003`, `CORE-ERR-004`):** Every driving operation enforces the deterministic validation precedence order (closed handle/storage availability, input syntax and RFC 9839 checks, prefix matching, ticket existence, domain preconditions, and local claim authorization) before entering a mutating commit. Secret bearer tokens (`claim_token`) bypass `CORE-TYPE-002` syntax validation to avoid token format-oracle leakage.
- **RFC 9839 Unicode Assignables (`CORE-TYPE-002`):** Pure standard-library validators in `pkg/nitpicking/` verify valid UTF-8 and reject surrogates, permanent noncharacters, `U+007F` DEL, C1 controls (`U+0080`–`U+009F`), and C0 controls other than `\t`, `\n`, and `\r`, while preserving caller-supplied UTF-8 bytes verbatim without normalization or case folding. `internal/core/validation/` delegates to `pkg/nitpicking/` so `core` and driving adapters share a single canonical implementation.
- **Crockford's Base32 Ticket IDs (`CORE-TYPE-004`, `CORE-TYPE-005`):** Parsing in `pkg/nitpicking/` validates `<PREFIX>-<RAW_SUFFIX>` without stripping internal hyphens or trimming whitespace, rejects `u`/`U`, checks the workspace prefix for `prefix_mismatch`, and folds `I`/`L` → `1` and `O` → `0`.
- **Full Unicode Equivalence and Case Folding (`CORE-TYPE-015`, `CORE-TYPE-016`):** Stored strings are preserved byte-for-byte. For `Author` comparisons and `LabelValue` comparisons (filtering, label propagation, and `ListLabels` bucketing), `internal/core/validation/` computes canonical comparison keys using `golang.org/x/text` (NFC canonical normalization and full Unicode case folding for `Author`; NFC canonical normalization while preserving case for `LabelValue`; ASCII lowercase folding for `LabelKey`). Both raw strings and derived comparison keys can be stored by persistence adapters so indexed lookups honor Unicode equivalence without scanning the database in memory.
- **Whole-Millisecond UTC Timestamps (`CORE-TYPE-014`, `CORE-DET-001`):** Every observed timestamp from `ForReadingTime`, an incoming bundle, or a CLI option is validated via `pkg/nitpicking/` to be at or after `1970-01-01T00:00:00Z` and floored toward the Unix epoch to whole milliseconds.

### Causal Tree CRDT Engine (`internal/core/causaltree/`)

The Causal Tree subsystem implements the single-parent workspace-wide Causal Tree rooted at the implicit virtual root `∅` (`CORE-CRDT-001`–`012`; see also [`specs/core/CRDT-GUIDE.md`](../../specs/core/CRDT-GUIDE.md)):

- **Operation Emission and HLC Advancement (`CORE-CRDT-002`, `CORE-CRDT-003`):** Every mutating operation emits one or more immutable `Operation` records in the spec's canonical order, advancing the workspace HLC `(physical_ms, logical_counter)` sequentially per emitted operation and wiring each operation's `causal_parent` to the exact semantic predecessor node (and recording sorted `observed_leaf_ops` on `ticket_delete`). Idempotent no-ops (`CORE-TICKET-025`) emit zero operations and leave the HLC unchanged.
- **Incremental and Full Reduction (`CORE-CRDT-005`):** On ordinary local writes, `internal/core/causaltree/` applies the newly emitted operation(s) to derive the updated materialized ticket projection (scalar LWW fields, monotonic `closed`/tombstone lattice, add-wins surviving labels and relationships, deduplicated grow-only comments, and audit history) and persists both the durable operations and the updated materialized records atomically through `ForStoringWorkspaces`. On `RestoreBundle`, `MergeBundle`, and `MergeWorkspace`, the engine validates the full Causal Tree structure (`CORE-CRDT-007`), detects conflicting duplicate `op_id` records, computes the deterministic conflict, operation-count (`operations_added`, `operations_already_present`, and `operations_local_only`), and structural-anomaly `MergeReport` (`CORE-CRDT-010`), advances the HLC, and updates affected materialized projections atomically.
- **Workspace-Free `CombineBundles` (`CORE-CRDT-012`):** Executes purely inside `internal/core/causaltree/` over the supplied logical bundles without touching any workspace persistence or search adapter.

### Hierarchy Traversal, Readiness, Diagnostics, and Fixes

- **Cycle-Safe Traversal (`CORE-HIER-001`–`003`):** Every upward ancestor walk and downward descendant walk traverses exclusively non-deleted tickets and tracks a `visited` set initialized to the starting ticket (or full ancestry chain for `GetTicketTree`) so post-merge parent cycles terminate safely without infinite loops or duplicate nodes.
- **Simultaneous Computed Readiness (`CORE-READY-001`–`005`):** Every returned ticket carries `ready` and the complete, non-masked, canonically ordered `reasons_not_ready` slice evaluated across local claim status, direct unresolved blockers, open-ancestor inherited blockers, nearest non-open/missing/cyclic ancestor status, and descendant states.
- **Diagnostics and Allowlisted Fixes (`CORE-DIAG-001`–`003`):** `Diagnose` inspects workspace storage directly via `ForStoringWorkspaces` without requiring a prior `Open`, surfacing unreadable, incompatible, or corrupted storage cleanly as a single `workspace_integrity` finding (`fixable: false`) rather than an unhandled error, and evaluating all twelve health checks across integrity, dependency graph health, and lifecycle hygiene. `ApplyFix` implements the three mandatory idempotent single-check remediations (`dangling_parent`, `parent_cycle`, and `depth_exceeded`) with `dry_run` preview and audit comments.


## Driven Ports and Persistence Architecture

`internal/core/` defines one driven-port interface (`For<ThingPortDoes>`) per external capability, keeping the core completely decoupled from storage engines, indexing engines, and OS facilities.

### Driven Port Catalog

| Driven Port Interface (in `internal/core/`) | Responsibility | Production Adapter | Canonical In-Memory Adapter | Future Extension |
| --- | --- | --- | --- | --- |
| `ForStoringWorkspaces` | Workspace `.np/` discovery, init, open/close, integrity verification, cross-process locking, atomic read/write scopes, durable CRDT operation log, materialized ticket/label/relationship/comment persistence and structured queries, and local claims. | `adapters/driven/bbolt` | `adapters/driven/memstore` | Alternative KV or encrypted store |
| `ForSearchingTickets` | Filtered text search across tickets (`SearchTickets`) and scoped comments (`SearchComments`) honoring the `CORE-QUERY-005` / `CORE-QUERY-006` recall floor, plus domain-level index-maintenance operations (upsert ticket/comment, delete ticket, rebuild workspace index). | `adapters/driven/bbolt` | `adapters/driven/memsearch` | Dedicated FTS or embedding+vector adapter |
| `ForReadingTime` | Current UTC wall-clock instant (`CORE-DET-001`), supporting system wall-clock time as well as caller-supplied static or dynamic clocks. | `adapters/driven/wallclock` | None (stateless; tests supply small test-local stubs when deterministic time is needed) | N/A |
| `ForGeneratingIDs` | Generation of workspace `replica_id`, `claim_token`, 5-character Crockford's Base32 `TicketID` suffixes, 6-character Crockford's Base32 `CommentID` suffixes, globally unique `op_id` values, and seeded or unseeded session authors (`CORE-DET-002`–`005`), expressed strictly in terms of the IDs produced rather than the underlying generation mechanism. | `adapters/driven/idgen` | None (stateless with no external I/O; tests use `idgen` directly or small test-local stubs for collision scenarios) | N/A |

Only the stateful, behaviorally rich ports (`ForStoringWorkspaces` and `ForSearchingTickets`) maintain canonical in-memory adapters (`memstore/` and `memsearch/`). The two stateless utility ports (`ForReadingTime` and `ForGeneratingIDs`) perform no external I/O and hold no internal state, so collaboration tests can use `idgen` directly or provide tiny test-local stubs when deterministic control (such as fixed timestamps or forced `TicketID` suffix collisions under `CORE-TICKET-002`) is needed.

### Implementation-Neutral Atomic Scope (`CORE-CONC-001`–`004`)

Multi-step operations such as `CreateTicket` with `claim: true`, `ClaimNextReady`, cascading `TransitionState`, `DeleteTicket`, `MergeBundle`, `RestoreBundle`, and `Reset` must execute atomically across durable operations, materialized ticket records, workspace metadata/HLC, and local claims without ever exposing `bbolt` transactions or file handles to `internal/core/`.

`ForStoringWorkspaces` achieves this with an implementation-neutral **atomic read/write scope**:

- The core invokes a read-only or read-write scoped execution method on the open workspace persistence adapter, passing a callback that receives domain-level repository interfaces scoped to that atomic operation.
- Inside the adapter, a read scope executes against a consistent snapshot (ensuring every handle sees committed updates from other handles and OS processes per `CORE-CONC-001`), and a write scope acquires the adapter's write lock up to the configured lock-contention timeout (`CORE-CONC-004`), starts a storage transaction, commits if the callback returns `nil`, and rolls back completely on any error or panic.
- Structured queries (filtered `ListTickets`, `ListReady`, `ListBlocked`, `ListLabels`, `GetTally`, `GetGraph`, `GetRelationshipSummary`, `GetTicketTree`, `GetDescendantProgress`, and `GetHistory`) execute through `ForStoringWorkspaces` query operations rather than loading all workspace tickets into memory in `internal/core/`.

### Search Port Coordination (`ForSearchingTickets`)

Search is modeled as an independent driven port so the search implementation can evolve independently of the primary store — starting with the `bbolt`-backed inverted-token index today and supporting an independent full-text engine or an embedding+vector store later without touching `internal/core/`:

- **Core-Driven Index Maintenance:** `ForSearchingTickets` defines both query operations (`SearchTickets`, `SearchComments`) and domain-level index-maintenance operations (upserting ticket text/metadata, indexing appended comments, removing deleted tickets, and rebuilding the full workspace search index).
- **Post-Commit Synchronization without Cross-Engine Lock Deadlock:** `internal/core/` updates `ForSearchingTickets` immediately after the persistence write scope commits (and triggers a full index rebuild on `RestoreBundle`, `Reset`, and bulk `MergeBundle`/`MergeWorkspace` updates). Keeping search index writes outside the persistence write transaction avoids `bbolt` exclusive-lock self-deadlock when both adapters share the same `.np/` database file and cleanly supports non-transactional external search or vector stores later.
- **Consistency and Drift Recovery:** The search adapter tracks a monotonic workspace index generation (or operation watermark) so if a process crashes in the narrow window between persistence commit and search index update, subsequent search operations or workspace diagnostics can detect staleness and trigger a deterministic rebuild from materialized persisted state.
- **Filter Enforcement and Recall Floor (`CORE-QUERY-005`, `CORE-QUERY-006`):** Every search adapter enforces non-deleted visibility, `include_comments`, state/label/comment-scope filters, and the exact ASCII case-insensitive whole-word recall floor. Additional tokenization, stemming, substring, or semantic/vector recall and relevance ranking remain adapter-specific capabilities behind the port.


## `bbolt` + CBOR Persistence and Search Adapter (`internal/adapters/driven/bbolt/`)

The production adapter satisfies both `ForStoringWorkspaces` and `ForSearchingTickets` using [`go.etcd.io/bbolt`](https://github.com/etcd-io/bbolt) (embedded B+tree key-value store with ACID read/write transactions and OS file locking) paired with [`github.com/fxamacker/cbor/v2`](https://github.com/fxamacker/cbor/v2) Core Deterministic CBOR encoding.

### Design Principles for the `bbolt` Adapter

- **Single `bbolt` Database File in `.np/`:** All workspace state — workspace metadata, integrity MACs, durable CRDT operations, materialized tickets, tombstones, local claims, and inverted-token search buckets — resides in `.np/local-v1.npdb` (`0o600`). Database files follow the `local-v<version>.npdb` naming convention to distinguish live local storage from portable `.npb` snapshot bundles, avoid revealing the underlying storage technology in the filename, and encode the storage engine/format version. Legacy SQLite workspace files are not migrated in place; existing workspaces migrate cleanly via portable `bundle create` and `bundle restore` (`bundle-format/v1`).
- **Per-Operation Short-Lived Locking (`CORE-CONC-001`–`005`):** Rather than holding a persistent file handle open across the lifetime of a `Workspace` handle, the adapter opens `local-v1.npdb` per operation with `ReadOnly: true` (shared OS `flock`) for `DiscoverWorkspace`, `Open` validation, `InReadTx`, `LoadDiagnosticSnapshot`, and search queries, and `ReadOnly: false` (exclusive OS `flock` bounded by `lockTimeout` and `ctx` deadline) for `Init`, `InWriteTx`, and search index updates. Releasing the `flock` between transactions lets multiple intra-process handles and independent OS processes interleave reads and writes concurrently without idle lock starvation, while `bbolt` transactions guarantee full ACID atomicity and rollback on error or panic.
- **Non-Reversible Secret Token Storage (`CORE-CLAIM-008`):** Active `claim_token` values are persisted strictly as 32-byte SHA-256 digests (`TokenSHA256`) and verified with constant-time comparison (`crypto/subtle`), never as plaintext tokens.
- **Keyed HMAC-SHA256 Tamper Detection (`CORE-CLAIM-009`):** `Init` generates a 32-byte random per-workspace salt stored in `meta["workspace"]`. Every `InWriteTx` atomically computes an HMAC-SHA256 over all authoritative buckets (`meta["workspace"]`, `operations`, `op_by_ticket`, `op_ids`, `tickets`, `tombstones`, `claims`) using a key derived from the application integrity key and the workspace salt, storing the digest in `meta["integrity_mac"]`. `DiscoverWorkspace`, `Open`, `InReadTx`, `InWriteTx`, and `Diagnose` verify the MAC on read, surfacing out-of-band modification as `storage_error` on `Open`/operations and `workspace_integrity` (`fixable: false`) in `Diagnose`.
- **Independent Search Buckets & Drift Recovery:** Search buckets (`search_meta`, `search_docs`, `search_terms`) live outside the authoritative HMAC boundary so post-commit search index updates and generation-based drift rebuilds execute cleanly without altering authoritative CRDT or claim state.

### Bucket Overview

| Bucket Name | Key Format | Value Contents & Purpose |
| --- | --- | --- |
| `meta` | `"workspace"`, `"integrity_mac"` | Canonical CBOR `storedMeta` (`format_version`, `bundle_version`, `prefix`, `replica_id`, `hlc`, `mutation_seq`, `integrity_salt`) and 32-byte HMAC-SHA256 digest. |
| `operations` | `[8B PhysicalMS][8B LogicalCounter][ReplicaID][0x00][OpID]` | Canonical CBOR `Operation` records ordered lexicographically by the 4-tuple operation stamp (`CORE-CRDT-004`). |
| `op_by_ticket` | `<ticket_id>\x00<stamp_key>` | Empty value secondary index enabling prefix scans of a single ticket's operations in 4-tuple order. |
| `op_ids` | `<op_id>` | `<stamp_key>` uniqueness guard preventing duplicate `op_id` insertion. |
| `tickets` | `<ticket_id>` | Canonical CBOR `MaterializedTicket` (verbatim text fields, canonical Unicode comparison keys, labels, relationships, comments, and CRDT leaf/winning metadata). |
| `tombstones` | `<ticket_id>` | Single-byte marker (`0x01`) for permanently deleted ticket IDs used by `HasTicketID` collision checks. |
| `claims` | `<ticket_id>` | Canonical CBOR `ClaimRecord` (`token_sha256`, `author`, `claimed_at_ms`) excluded from bundles and audit history. |
| `search_meta` | `"generation"` | Canonical CBOR `int64` `mutation_seq` watermark for drift detection. |
| `search_docs` | `<ticket_id>` | Canonical CBOR `SearchDocument` for fast filter evaluation and whole-word verification. |
| `search_terms` | `<ascii_folded_word>\x00<ticket_id>` | Single-byte field mask (`0x01` ticket text, `0x02` comments) for inverted-token candidate narrowing. |


## Standalone Bundle Format Codec (`pkg/codecs/bundlev1/`)

[`specs/bundle-format/v1/SPEC.md`](../../specs/bundle-format/v1/SPEC.md) defines an immutable binary wire format (`NPB1-*`) over `core`'s logical `Bundle` and `Operation` types. Because it is a pure, stateless wire codec rather than an application with external I/O dependencies, it lives as a standalone public library package at `pkg/codecs/bundlev1/` (`package bundlev1`) without hexagonal port wrappers. Grouping wire codecs under `pkg/codecs/` makes their role obvious on sight and keeps future format versions (such as `bundlev2/`) neatly isolated from top-level `pkg/` packages.

### Implementation Strategy

- **CBOR Engine (`github.com/fxamacker/cbor/v2`):** Encoding and decoding use `fxamacker/cbor/v2` configured strictly for RFC 8949 Section 4.2 Core Deterministic Encoding (preferred shortest integer/length widths, definite lengths only, canonical ascending key order, duplicate-key rejection, and strict integer/UTF-8 validation).
- **Fast Header-Prefix Inspector (`NPB1-HDR-002`):** Before invoking general CBOR map decoding on Item `0`, the decoder runs a thin manual byte-level prefix check verifying tag `55799` (`0xD9 0xD9 0xF7`), a definite-length map header with at least two entries, key `0` equal to the 4-byte magic `"NPB\0"` (`h'4E504200'`), and key `1` holding a deterministic unsigned integer `bundle_version` in `0..2^53-1`. Any `bundle_version != 1` fails immediately with `unsupported_version` without parsing the rest of Item `0` or reading further bytes.
- **Strict Version `1` Profile Enforcement (`NPB1-FRAME-001`–`006`, `NPB1-OP-001`–`004`):** Both encoder and decoder enforce the closed integer-keyed map schemas, `0..2^53-1` integer bounds, RFC 3629 UTF-8 and RFC 9839 Unicode Assignables, disallowed CBOR types (floats, booleans, negative integers, `undefined`, extra tags, and unexpected `null` or `bstr`), exact `1 + operation_count` CBOR Sequence framing with zero trailing bytes, and strictly ascending 4-tuple operation-stamp ordering.
- **Opaque Rejection Categories (`NPB1-CONF-002`):** Every format-level failure maps cleanly to either `unsupported_version` or `invalid_bundle`, leaving domain validation (`CORE-TYPE-003`–`013`) and Causal Tree integrity (`CORE-CRDT-007`–`008`) to `internal/core/`.


## Agent-Safe CLI Implementation (`cmd/np/` and `internal/driving/np/`)

[`specs/np/SPEC.md`](../../specs/np/SPEC.md) defines `np` as a strict, non-interactive, JSON-only command-line interface operating within a narrow, non-destructive trust boundary. The Go implementation splits `np` into a minimal executable entry point (`cmd/np/`) and a self-contained driving adapter (`internal/driving/np/`). Keeping `internal/driving/np/` self-contained avoids speculative shared-CLI abstractions before `nitpicking` is built, because the two CLIs diverge sharply in output format, error handling, and `stdin` semantics.

### Compile-Time Trust Boundary and Driving-Port Wiring

`internal/driving/np/` never imports `internal/core/`, `internal/adapters/`, or `pkg/configurator/`. Instead, it defines narrow local driving-port interfaces strictly over `pkg/nitpicking/` types:

- **Top-Level Application Port:** Declares only `DiscoverWorkspace`, `Open`, `Diagnose`, and `GenerateSessionAuthor`, omitting `Init` and `CombineBundles`.
- **Non-Destructive Workspace Port:** Composes small operation-group interfaces covering only the agent-safe `np` operations — `Close`, `WorkspaceInfo`, `CreateTicket`, `UpdateTicket`, `GetTicket`, `GetHistory`, `GetDescendantProgress`, `TransitionState`, `BatchUndefer`, `ClaimByID`, `ClaimNextReady`, `ReleaseClaim`, `ListTickets`, `ListReady`, `ListBlocked`, `SearchTickets`, `GetTally`, `AddRelationship`, `RemoveRelationship`, `GetRelationshipSummary`, `GetGraph`, `GetTicketTree`, `SetLabel`, `RemoveLabel`, `PropagateLabel`, `ListLabels`, `AddComment`, `SearchComments`, and `ApplyFix`. All excluded administrative and destructive methods (`Reset`, `DeleteTicket`, `BreakClaim`, `CloseCompleted`, `CreateBundle`, `RestoreBundle`, `MergeBundle`, `MergeWorkspace`) are omitted at compile time (`NP-CLI-010`).
- **Thin `Open`-Only Bridge in `cmd/np/`:** Because Go interface method return types are invariant (`*configurator.App.Open` returns `*configurator.Workspace` rather than an interface), `cmd/np/` wraps `*configurator.App` in a minimal bridge struct that forwards `Open` and returns `*configurator.Workspace` directly as `internal/driving/np/`'s `Workspace` interface. The Go compiler still verifies `*configurator.Workspace` satisfaction with zero per-method wrapper boilerplate.
- **Injectable Runtime Environment:** `internal/driving/np/` accepts an explicit runtime struct carrying `Stdin`, `StdinIsTTY`, `Stdout`, `Stderr`, `Getenv`, `Getwd`, and optional build-info overrides so every command, TTY rejection, environment-variable precedence rule, and post-commit write failure can be exercised deterministically in parallel in-process tests. `cmd/np/` binds `os.Stdin`, `os.Stdout`, `os.Stderr`, `os.Getenv`, `os.Getwd`, computes `StdinIsTTY` via `golang.org/x/term.IsTerminal` (avoiding `/dev/null` false positives from `os.ModeCharDevice`), cancels context on `SIGINT`/`SIGTERM` via `signal.NotifyContext`, and calls `os.Exit` with the integer exit code returned by the driving adapter.

### Command Tree, Grammar, and `urfave/cli/v3` Integration

`internal/driving/np/` builds the full 11-entry, 33-leaf command hierarchy using `github.com/urfave/cli/v3`, configured to enforce every `NP-CLI-*` grammar guarantee cleanly:

- **Zero Hidden Surface (`NP-CLI-004`):** Every command, subcommand, and flag appears in `--help` at its command level. `urfave/cli/v3`'s built-in `help` subcommand remains enabled and visible in `--help` as an allowed helper subcommand under the specification's floor-not-ceiling conformance boundary (like `--help`/`-h`, it requires no workspace and ignores `NP_*`).
- **Bare Orientation and Help (`NP-CLI-001`, `NP-CLI-002`):** Invoking bare `np` (zero arguments and zero flags) writes the normative plain-Markdown agent orientation (covering the `ticket` model, three states, leaf readiness, non-expiring claims and unrecoverable tokens, `claim next` exit `6` vs. exit `3`, GFM prose fields `description`, `acceptance_criteria`, `closing_reason`, and comment `body`, primary positional-argument plus named-flag syntax with both `<<'EOF'` heredoc and `< payload.json` redirection examples, shared flags and `NP_*` variables, a concise `Quick Start` section highlighting `query list`, `ready`, `ticket show`, `ticket create`, `comment add`, and `state close` / `state defer` / `state undefer`, and the 11 top-level entries) to `stdout` and exits `0` without touching any workspace or validating `NP_*`. Passing `--help`/`-h` on any valid path, invoking the `help` subcommand, or invoking any command group with zero arguments and zero flags writes plain-text help to `stdout` and exits `0`, likewise ignoring `NP_*`.
- **Leaf-Only Shared Flags (`NP-CLI-005`, `NP-CLI-006`):** The three shared flags (`--workspace` / `NP_WORKSPACE`, `--prefix` / `NP_PREFIX`, `--author` / `NP_AUTHOR`) are attached strictly at leaf level (never at root or group level), keeping root and group `--help` uncluttered and ensuring invocations such as `np --workspace /path` or `np ticket --workspace /path` fail cleanly as grammar errors (`NP-CLI-003`). Empty environment variables (`""`) are treated as unset, while an explicit `--workspace ""` fails with `validation_error` (exit `2`). Read-only commands, `claim release`, `np author`, and `np version` accept and ignore `--author` / `NP_AUTHOR` without validation.
- **Strict Grammar Interception (`NP-CLI-003`, `NP-CLI-009`):** Unknown commands, unknown subcommands, unknown flags, malformed flag values, missing required positional arguments, missing required flags, and unexpected or excess positional arguments are intercepted before `urfave/cli/v3` prints plain text or exits, routing every failure through `np`'s structured JSON `stderr` error serializer (`validation_error`, exit `2`) with `stdout` empty.
- **Boolean, Repeatable, Dash-Leading, and Claim-Token Flags (`NP-CLI-008`, `NP-CLI-011`):** Every two-state boolean option flag (`--claim`, `--retain-claim`, `--cascade`, `--include-comments`, `--include-closed`, `--dry-run`) registers both `--<flag>` and `--no-<flag>` visibly in leaf `--help` and rejects conflicting pairs with `validation_error` (exit `2`). The five `query list` filter selectors (`--root`, `--claimed`, `--unclaimed`, `--ready`, `--not-ready`) are presence-only flags with explicit mutual-exclusion validation. Repeatable flags (`--label`, `--state`, `--priority`) preserve one value per flag occurrence without comma or delimiter splitting, and value-taking flags accept `--flag=-value`. `--claim-token` is declared solely on `state close`, `state defer`, `state undefer`, and `claim release` with no environment-variable fallback and is passed opaquely to `core` without `CORE-TYPE-002` validation.

### Pre-Discovery Validation, Workspace Discovery, and `workspace doctor`

Every workspace-operating command other than `workspace doctor` follows `NP-IO-007`'s four-stage precedence pipeline strictly:

1.  **Workspace-Independent Input Validation (`validation_error`, exit `2`):** Before inspecting the filesystem, `np` validates CLI grammar, `stdin` JSON presence and closed schema (`NP-IO-002`–`003`), required `--author` / `NP_AUTHOR`, allowlisted `<check_id>` values for `workspace fix` (`dangling_parent`, `parent_cycle`, `depth_exceeded` per `NP-WS-005`), and all `CORE-TYPE-*` values via `pkg/nitpicking/`'s pure stdlib validators and parsers (explicitly excluding opaque `--claim-token`).
2.  **Cross-ID and Explicit-Prefix Consistency (`prefix_mismatch`, exit `5`):** When `--workspace` / `NP_WORKSPACE` is unset, `np` checks that all supplied ticket IDs (across positional `<ticket_id>`, `--ticket`, `--source`, `--target`, `--parent`, `--tree`, `--related-to`, and non-null JSON `parent`) share one prefix and match any explicit `--prefix` / `NP_PREFIX` (`NP-CLI-007` steps 2–3).
3.  **Workspace Discovery and Open:** `np` resolves relative `--workspace` / `NP_WORKSPACE` paths against `Getwd()`, invokes `DiscoverWorkspace` with the explicit or inferred prefix, and opens the workspace with `core`'s default finite lock-contention timeout (`NP-OPS-002`). To align with `NP-IO-005`'s prefix-mismatch polarity, `bbolt` and `memstore` report `ExpectedPrefix` as the caller-supplied `--prefix` and `ActualPrefix` as the workspace's permanent prefix whenever explicit override discovery detects a prefix conflict.
4.  **Core Domain and Claim Evaluation:** `np` invokes the command's narrow `Workspace` method, closes the handle cleanly via `defer`, and translates `core` errors following `CORE-ERR-004` (mapping `ClaimNextReady`'s `not_found` outcome to `no_ready_ticket`, exit `6`).

Two commands have specialized orchestration over the public API:

- **`np workspace doctor` (`NP-WS-002`, `NP-WS-003`):** Validates `--prefix`, `--stale-deferred-days` (`>= 1`), and `--reference-time` (RFC 3339 with explicit `Z` or `±HH:MM` offset, rejecting `:60` leap seconds and pre-1970 instants, floored to whole UTC milliseconds per `NP-IO-010`) before inspecting the filesystem. With explicit `--workspace`, it probes the target via `DiscoverWorkspace` (`OverridePath` + optional `Prefix`) to fail with `prefix_mismatch` (exit `5`) when readable with a different prefix, and otherwise calls `Diagnose` directly — computing `workspace_path` as the canonical existing `.np` path or the normalized `<resolved-target>/.np` path when missing. With `--workspace` unset, it walks upward from `cwd` probing each candidate `.np` directory with `DiscoverWorkspace` (`OverridePath` = candidate, `Prefix` = optional explicit prefix): readable matching workspaces and encountered non-directory or corrupted `.np` entries (`storage_error`) are passed directly to `Diagnose`, readable `prefix_mismatch` workspaces are skipped, and reaching the filesystem root without a match emits a report with `workspace_path` set to the canonical `cwd`, `healthy: false`, and a single `workspace_integrity` finding. Any finding outside `NP-WS-005`'s three-check allowlist is emitted with `fixable: false`.
- **`np query closable` (`NP-QUERY-003`):** Calls `ListTickets` with `States: [open]` and the supplied `--label` filters, then retains tickets whose `ReasonsNotReady` contains `descendants_closed` (preserving default ticket order and including claimed open parents).

### Non-Interactive `stdin` Decoding, Closed JSON Output, and Error Taxonomy

- **Strict `stdin` Handling (`NP-IO-001`–`003`, `NP-IO-009`):** Only `ticket create`, `ticket update`, `comment add`, and `state close` inspect `stdin`; every other command ignores `stdin` completely so invocations with open pipes never block. When `StdinIsTTY` is true or the raw bytes are empty or whitespace-only, those four commands fail immediately with `validation_error` (exit `2`) and a non-empty `hint` demonstrating heredoc or file redirection. Raw bytes are verified with `utf8.Valid`, decoded as strictly one RFC 8259 JSON object with no trailing tokens and zero unrecognized keys, distinguishing omitted vs. explicit `null` fields on `ticket create` and `ticket update` (clearing `description`, `acceptance_criteria`, and `parent` on `null` while rejecting `null` on `title` and `priority`), rejecting empty `{}` patches on `ticket update`, and validating `labels` as a JSON object with string values and no ASCII case-insensitive duplicate keys (`NP-IO-011`).
- **Compact Closed-Schema JSON Output (`NP-IO-004`, `NP-IO-010`–`015`):** Both `stdout` success values and `stderr` error objects are encoded as compact single-line UTF-8 JSON with a trailing newline and HTML escaping disabled (`SetEscapeHTML(false)`), preserving `<`, `>`, and `&` verbatim in ticket prose. Every command marshals a dedicated closed-schema DTO (`<Ticket>` 20 fields for `ticket show`, `<TicketSummary>` 6 fields for `ready`, `query list`, `query closable`, `query search`, and `rel graph` nodes, and minimal receipts for mutations), formatting all timestamps as RFC 3339 UTC whole-millisecond strings (`2006-01-02T15:04:05.000Z`) and `labels` as JSON objects (`{}` when empty). Secret `claim_token` fields appear solely on the response DTOs for `ticket create --claim`, `claim acquire`, and `claim next`, enforcing `NP-IO-013` structurally across every other response and `stderr`.
- **Structured `stderr` Errors, Context, and Exit Codes (`NP-IO-005`–`006`, `NP-OPS-001`):** On any non-zero exit, `stdout` remains empty and `stderr` receives a single JSON object containing `category`, `title`, `detail`, `exit_code`, optional `context` (omitted when empty; carrying sorted `ticket_ids` on cascade/batch `claim_conflict`, `expected_prefix` and `actual_prefix` on `prefix_mismatch`, plus optional `field`, `flag`, and `command` keys when available), and optional `hint`. Exit codes map one-to-one to `0` (success), `1` (`storage_error`), `2` (`validation_error`), `3` (`not_found`), `4` (`claim_conflict`), `5` (`prefix_mismatch`), and `6` (`no_ready_ticket`). If writing `stdout` fails after `core` has already committed a mutation, the committed mutation stands and `np` exits `1` (attempting to write a `storage_error` JSON object to `stderr` if writable).

### Version and Build Provenance (`NP-UTIL-002`)

`np version` executes without inspecting any workspace or `NP_*` variables and emits a JSON object containing the five required fields — `version` (pinned to the SemVer 2.0.0 constant `CLIVersion = "0.8.0"`, preferring a valid SemVer `Main.Version` when compiled from a tagged module release rather than `(devel)`), `core_contract_version` (`nitpicking.ContractVersion`), `bundle_version` (`nitpicking.BundleVersion`), `os` (`runtime.GOOS`), and `arch` (`runtime.GOARCH`) — along with optional build provenance fields (`vcs_revision`, `vcs_time`, `vcs_modified`, and `go_version`) read from `runtime/debug.ReadBuildInfo()` when present (`-buildvcs=true`, never `-ldflags -X`).


## Human-Centric CLI Implementation (`cmd/nitpicking/` and `internal/driving/nitpicking/`)

[`specs/nitpicking/SPEC.md`](../../specs/nitpicking/SPEC.md) defines `nitpicking` as the complete, human-centric CLI covering all 44 leaf commands across 12 top-level entries while intentionally leaving visual presentation, TTY/pipe adaptation, and rich-content authoring input mechanics implementation-defined (`NTPK-*`). In the Go stack, those presentation and input contracts are specified normatively in [`NITPICKING_UI_DESIGN.html`](./NITPICKING_UI_DESIGN.html), and the implementation is split into a minimal executable entry point (`cmd/nitpicking/`) and a self-contained driving adapter (`internal/driving/nitpicking/`).

### Compile-Time Trust Boundary, Package Seams, and Runtime Injection

`internal/driving/nitpicking/` never imports `internal/core/`, `internal/adapters/`, or `pkg/configurator/`. Instead, it defines narrow local driving-port interfaces strictly over `pkg/nitpicking/` types and decomposes presentation and interactive form concerns along clean seams:

- **Top-Level Application and Full-Operator Workspace Ports (`NTPK-CLI-010`):** `App` declares `Init`, `DiscoverWorkspace`, `Open`, `Diagnose`, `CombineBundles`, and `GenerateSessionAuthor`. `Workspace` composes every workspace-scoped operation needed across the 44 leaf commands — including `Reset`, `DeleteTicket` (returning `DeleteTicketResult`), `BreakClaim`, `CloseCompleted`, `CreateBundle`, `RestoreBundle`, and `MergeBundle` — while permanently omitting `MergeWorkspace` at compile time (`NTPK-CLI-010`).
- **Thin `Open`-Only Bridge in `cmd/nitpicking/`:** Matching `cmd/np/`, `cmd/nitpicking/` wraps `*configurator.App` in a minimal bridge struct forwarding `Open` so `*configurator.Workspace` satisfies `internal/driving/nitpicking/`'s `Workspace` interface directly at compile time with zero per-method wrapper boilerplate.
- **Internal Package Decomposition:**
    - `internal/driving/nitpicking/`: Owns the 12-entry, 44-leaf `github.com/urfave/cli/v3` command hierarchy, flag validation, workspace discovery, exit-code mapping (`0`–`7`), and atomic bundle file I/O (`pkg/codecs/bundlev1/`).
    - `internal/driving/nitpicking/render/`: Owns pure, stateless renderers implementing all eight layout patterns, wrapped GFM prose rendering (`github.com/yuin/goldmark`), semantic ANSI color tokens, `NO_COLOR` / `CLICOLOR_FORCE` / 16-color degradation, display-cell width truncation (`--trunc` / `--no-trunc`), and headerless untruncated TSV output for piped `stdout` from [`NITPICKING_UI_DESIGN.html`](./NITPICKING_UI_DESIGN.html).
    - `internal/driving/nitpicking/forms/`: Isolates `charmbracelet/huh` (inline Bubble Tea + Lip Gloss forms on `stderr`, never an alternate-screen TUI) behind a consumer-defined `AuthoringPrompter` interface owned by `internal/driving/nitpicking/`, keeping raw terminal mode out of non-interactive code paths and enabling deterministic form stubs in collaboration tests.
- **Injectable Runtime Environment:** `internal/driving/nitpicking/` accepts a `Runtime` struct carrying `App`, `Stdin`, `StdinIsTTY`, `Stdout`, `StdoutIsTTY`, `Stderr`, `StderrIsTTY`, `TermWidth`, `Getenv`, `Getwd`, `BuildInfo`, and `Prompter`. `cmd/nitpicking/` wires OS streams, detects `StdinIsTTY` / `StdoutIsTTY` / `StderrIsTTY` via `golang.org/x/term.IsTerminal`, queries terminal width via `golang.org/x/term.GetSize` (defaulting to `80` columns when unavailable), cancels context on `SIGINT`/`SIGTERM` via `signal.NotifyContext`, and exits with the returned integer exit code.

### Command Tree, Authoring Inputs, and Non-Interactive Destructive Policy

`internal/driving/nitpicking/` mirrors `np`'s command tree wherever commands overlap (`ready`, `ticket`, `state`, `claim`, `query`, `rel`, `label`, `comment`, `workspace`, `author`, `version`), adds `bundle` (`create`, `restore`, `merge`, `combine`), and adds operator subcommands (`ticket delete`, `state close-completed`, `claim list`, `claim break`, `workspace init`, `workspace reset`):

- **Zero Hidden Surface and Positional Primary Arguments (`NTPK-CLI-001`–`005`, `NTPK-CLI-009`, `NTPK-CLI-011`):** Every command, subcommand, positional argument, shared flag, and `--no-<flag>` boolean form appears visibly in `--help`. Bare `nitpicking` prints the plain-text orientation covering all 12 top-level entries, all 3 shared flags/`NP_*` variables, and `--help` guidance without inspecting any workspace or `NP_*`. Top-level `nitpicking --help` / `-h` (via `CustomRootCommandHelpTemplate`) appends a terse `COMMON COMMANDS:` hint surfacing `workspace init <your-project-prefix>`, `query list`, `ready`, `ticket show`, `ticket create`, `comment add`, and `state close` / `state defer` / `state undefer`. Shared flags (`--workspace`/`NP_WORKSPACE`, `--prefix`/`NP_PREFIX`, `--author`/`NP_AUTHOR`) are attached strictly at leaf level, `--claim-token` exists solely on the five claim-gated commands (`ticket delete`, `state close`, `state defer`, `state undefer`, `claim release`, `NTPK-CLI-008`), repeatable flags (`--label`, `--state`, `--priority`, `--input`) preserve one value per occurrence, and value-taking flags accept `--flag=-value`.
- **Direct-Flag Authoring and Opt-In `--interactive` Forms (`NTPK-IO-001`):** Non-interactive flag mode is the default across all 44 commands, ignoring `stdin` completely so open pipes never block. `ticket create`, `ticket update`, `comment add`, and `state close` accept named authoring flags (`--title`, `--description`, `--acceptance-criteria`, `--priority`, `--state`, `--label`, `--parent`, `--body`, `--reason`), with `ticket update` supporting tri-state partial updates via `--clear-parent`, `--clear-description`, and `--clear-acceptance-criteria` (mutually exclusive with their setters). Passing `--interactive` (compatible `SPEC.md` Section 5 extension) requires both `stdin` and `stderr` to be TTYs — failing immediately with `validation_error` (exit `2`) otherwise — and launches an inline `charmbracelet/huh` form on `stderr` with `ctrl+e` `$EDITOR` handoff and `WithAccessible(true)` fallback (`TERM=dumb` or `ACCESSIBLE=1`).
- **Compatible Section 5 Extensions:** Beyond `--interactive` and direct authoring / `--clear-*` flags, `nitpicking` exposes `--trunc` / `--no-trunc` on tabular views (`ready`, `query list`, `query closable`) and `--oneline` on `ticket history` — all documented in `--help` (`NTPK-CLI-004`) and detailed in [`NITPICKING_UI_DESIGN.html`](./NITPICKING_UI_DESIGN.html).
- **Non-Interactive Destructive Operations:** Destructive commands (`ticket delete`, `workspace reset`, `bundle restore`) execute non-interactively without TTY confirmation prompts while strictly enforcing normative safety guards (`--children <delete|detach|dangling>`, `--overwrite`, and `--claim-token`). `ticket delete` renders its Action-Delta Table atomically from `core.DeleteTicket`'s `DeleteTicketResult`; `workspace init` calls `Init` followed by `Open` + `WorkspaceInfo` to display path, prefix, and `replica_id`; and `workspace reset` calls `Reset` followed by `WorkspaceInfo` to display the newly rotated `replica_id`.

### Pre-Discovery Precedence, Bundle I/O, Presentation, and Errors

- **Four-Stage Precedence and `0`–`7` Exit Taxonomy (`NTPK-IO-004`–`005`):** Every command validates workspace-independent CLI grammar, UTF-8, `CORE-TYPE-*` values, `--children`/`--on-claimed`/`--expand` tokens, and required `--author` / `[<prefix>]` / `<input_path>` / `--input` / `--output` (and non-empty `[<output_path>]` when supplied) before filesystem inspection (`validation_error`, exit `2`), followed by cross-ID/explicit-prefix checks (`prefix_mismatch`, exit `5`), `DiscoverWorkspace` + `Open` (`not_found` exit `3`, `prefix_mismatch` exit `5`, `storage_error` exit `1`), and core execution (`claim_conflict` exit `4`, `no_ready_ticket` exit `6` on `claim next`, `already_exists` exit `7` on `workspace init` or un-overwritten `[<output_path>]` (default `<prefix>.npb`) / `--output`). `workspace doctor` follows `NTPK-WS-002`–`003`, preserving `core.Diagnose`'s `fixable` boolean and `remediation` prose verbatim.
- **CRDT Bundle Workflows (`NTPK-BUNDLE-001`–`005`, `NTPK-CLI-007`):** `bundle create`, `bundle restore`, and `bundle merge` always resolve the nearest workspace via `DiscoverWorkspace` (never jumping to an incoming bundle's header prefix); `bundle combine` executes purely in memory without touching any workspace. `bundle create` (`[<output_path>]`, defaulting to `<prefix>.npb` in the current working directory from the opened workspace's permanent prefix when omitted) and `bundle combine` (`--output`) guard the destination path before encoding (existing directory or missing parent → `storage_error` exit `1`; existing file without `--overwrite` → `already_exists` exit `7`) and write atomically via a temporary file in the destination's parent directory followed by `os.Rename` (`NTPK-OPS-001`). `bundlev1` decode rejections map `unsupported_version` to `storage_error` (exit `1`) and `invalid_bundle` to `validation_error` (exit `2`). `bundle merge` and `bundle combine` render any conflicts and structural anomalies first, followed by a bottom `Summary` section (`added`, `already in workspace`/`<first-input>`, and `in workspace only`/`<first-input> only`, plus conflict and anomaly totals) directly above any `Hint:` and mode banner per [`NITPICKING_UI_DESIGN.html`](./NITPICKING_UI_DESIGN.html).
- **TTY, Pipe/TSV, Color Degradation, and `stderr` Diagnostics:** Output formatting obeys strict precedence (`NO_COLOR` disables all ANSI escapes on `stdout` and `stderr` above `CLICOLOR_FORCE`; `TERM=dumb` disables ANSI and switches `huh` to accessible mode; piped `stdout` without `CLICOLOR_FORCE` emits untruncated, headerless tab-separated fields or verbatim borderless prose). Ticket `description`, `acceptance_criteria`, `closing_reason`, and comment `body` are treated as GitHub Flavored Markdown (GFM) — persisted and emitted verbatim UTF-8 by `core` and `np`, while `nitpicking` (`ticket show`, `ticket history`, `comment show`, and `comment search`) renders them as word-wrapped GFM on a TTY (capped at 96 columns, preserving section or timeline-rail indentation, hanging list indents, single line breaks, link URLs, and literal `<placeholder>` text) and verbatim UTF-8 when piped. On any failure, `stdout` remains empty (except post-commit `stdout` write failures per `NTPK-OPS-001`), `stderr` emits `error[<category>]: <summary>` with structured context (`expected_prefix` / `actual_prefix`, sorted `ticket_ids`, `Exit code`, and `Hint:`) without ever leaking `claim_token`, and `nitpicking version` reports `-buildvcs=true` build provenance (`NTPK-UTIL-001`).


## Third-Party Dependencies

Dependencies stay minimal and follow the project's Go library conventions:

| Dependency | Purpose | Scope |
| --- | --- | --- |
| Go `1.27.4` Standard Library (`uuid`, `log/slog`, `crypto/rand`, `crypto/sha256`, `crypto/subtle`, `encoding/json`, `runtime/debug`) | UUID generation, structured diagnostics logging, cryptographic randomness for `idgen/`, constant-time digest verification, RFC 8259 JSON encoding/decoding, and VCS build provenance. | Module-wide |
| `go.etcd.io/bbolt` | Embedded B+tree key-value storage engine with ACID transactions and OS file locking for workspace persistence and inverted-token search. | `internal/adapters/driven/bbolt/` |
| `github.com/fxamacker/cbor/v2` | Core Deterministic CBOR Sequence encoding/decoding for `bundle-format/v1` and CBOR entity serialization for `bbolt`. | `pkg/codecs/bundlev1/` and `internal/adapters/driven/bbolt/` |
| `golang.org/x/text` | Unicode NFC canonical normalization and full Unicode case folding for `CORE-TYPE-015` and `CORE-TYPE-016` comparisons. | `internal/core/validation/` |
| `github.com/urfave/cli/v3` | Command, subcommand, and flag parsing for `np` and `nitpicking`. | `internal/driving/np/` and `internal/driving/nitpicking/` |
| `github.com/yuin/goldmark` | Zero-dependency CommonMark + GFM AST parser for TTY prose wrapping and rendering (`description`, `acceptance_criteria`, `closing_reason`, comment `body`). | `internal/driving/nitpicking/render/` |
| `charm.land/huh/v2` & `charm.land/lipgloss/v2` | Inline Bubble Tea + Lip Gloss authoring forms on `stderr` (with `WithAccessible(true)` fallback) for opt-in `nitpicking --interactive`. | `internal/driving/nitpicking/forms/` |
| `golang.org/x/term` | Reliable OS terminal detection (`term.IsTerminal`) and viewport width queries (`term.GetSize`). | `cmd/np/` and `cmd/nitpicking/` |
| `github.com/google/go-cmp` | Deep structural diffing in automated tests (`cmp.Diff`). | Tests only |


## Testing, Conformance, and Tooling Plan

### Four-Layer Test Pyramid and Conformance Strategy

Automated verification follows red/green TDD, strict Given/When/Then structure (one `When` phase per test, local per-test data, no shared mutable fixtures), stdlib `testing` with `go-cmp` (no `testify`), and hand-written fakes/stubs/spies (no mock frameworks or code generators):

1.  **Unit Tests (Default, Parallel):** Fast, in-process tests covering pure units inside `pkg/nitpicking/`, `internal/core/validation/`, `internal/core/causaltree/`, `internal/core/hierarchy/`, `internal/core/diagnostics/`, `pkg/codecs/bundlev1/`, `internal/driving/np/` (JSON decoding/encoding helpers, error mapping, flag validation, and discovery logic), and `internal/driving/nitpicking/` (flag validation, bundle I/O helpers, and `render/` layout verification across 60/80/120-column viewports, 10-character prefixes, `NO_COLOR`, 16-color degradation, and piped TSV). Bundle codec tests include exact byte-vector verification against [`specs/bundle-format/v1/EXAMPLES.md`](../../specs/bundle-format/v1/EXAMPLES.md) and round-trip equivalence (`NPB1-CONF-003`).
2.  **Collaboration Tests (Default, Parallel):**
    - **`core` Conformance (`package core_test`):** Sociable tests written in an external test package (`package core_test`) assembling `internal/core/` with `internal/adapters/driven/memstore/`, `internal/adapters/driven/memsearch/`, and `internal/adapters/driven/idgen/` (or small test-local clock/ID stubs) without introducing import cycles. These verify end-to-end `core` behavioral contracts (`CORE-*`), Causal Tree merge commutativity/associativity/idempotency, conflict reporting, readiness combinations, claims, diagnostics, and fixes without touching the filesystem, tracing directly to every normative `CORE-*` requirement and every published scenario in [`specs/core/EXAMPLES.md`](../../specs/core/EXAMPLES.md).
    - **`np` CLI Conformance (`internal/driving/np/`):** Fast, parallel in-process tests exercising all 33 `np` leaf commands, bare orientation, `--help` / group help, strict flag grammar, `stdin` JSON schema validation, closed-schema JSON encoding, token omission, `workspace doctor` discovery, and cross-exit-code precedence against both hand-written driving-port fakes and `configurator.BackendMemory`, tracing directly to `NP-*` requirements and [`specs/np/EXAMPLES.md`](../../specs/np/EXAMPLES.md) without spawning subprocesses.
    - **`nitpicking` CLI Conformance (`internal/driving/nitpicking/`):** Fast, parallel in-process tests exercising all 44 `nitpicking` leaf commands, bare orientation, `--help` / group help, strict flag grammar, direct-flag and tri-state `--clear-*` authoring, stubbed `AuthoringPrompter` `--interactive` flows, `bundlev1` bundle creation/restoration/merging/combining, `workspace doctor` discovery, and `0`–`7` exit-code precedence against hand-written driving-port fakes and `configurator.BackendMemory`, tracing directly to `NTPK-*` requirements and [`specs/nitpicking/EXAMPLES.md`](../../specs/nitpicking/EXAMPLES.md) without spawning subprocesses.
3.  **Boundary Tests (`//go:build boundary`, Opt-In):** Real-filesystem and real-`bbolt` tests exercising `internal/adapters/driven/bbolt/`, `internal/adapters/driven/wallclock/`, and `internal/adapters/driven/idgen/` against temporary `.np/` directories — covering `flock` concurrency, multi-process lock contention and timeout (`CORE-CONC-001`–`004`), atomic rollback on failure, SHA-256 token verification (`CORE-CLAIM-008`), HMAC tamper detection (`CORE-CLAIM-009`), inverted-token search recall and drift recovery, upward `.np/` workspace discovery, corruption/incompatible-version handling, and statistical randomness checks (`CORE-DET-002`–`004`).
4.  **Blackbox Component Tests (`//go:build blackbox`, Opt-In):** End-to-end tests under `cmd/np/` and `cmd/nitpicking/` spawning the compiled `dist/np` and `dist/nitpicking` binaries against real temporary `bbolt` `.np/` workspaces (prepared via `pkg/configurator/`). These provide end-to-end binary smoke coverage plus OS-level behaviors that cannot be fully proven in process: real pseudo-terminal (PTY) `stdin` / `--interactive` checks, open-pipe non-blocking `stdin` ignoring, piped TSV vs. TTY rendering, `NO_COLOR=1`, symlinked `.np/` upward discovery, atomic bundle file replacement, broken `stdout` pipe post-commit handling (`NP-OPS-001` / `NTPK-OPS-001`), multi-process concurrent `claim acquire` / `claim next` races (`NP-OPS-002` / `NTPK-OPS-002`), and `-buildvcs=true` `version` metadata (`NP-UTIL-002` / `NTPK-UTIL-001`).

### Go Tooling and Quality Gates

Because this repository is a multi-stack monorepo, developer tools are pinned once in the **repository root** `mise.toml` (`lockfile = true`, with `mise.lock` committed beside it, never `go.mod` `tool` directives) and kept in exact sync with `impl/golang/go.mod`. A subproject overrides a tool in its own `mise.toml`/`mise.lock` only when it genuinely needs a different version. Quality checks inside `impl/golang/` are orchestrated through a standard `Makefile` invoking direct tools (never `golangci-lint`):

- **Pinned Tools (Root `mise.toml`):** exact `go` (`1.27.4`, matching `impl/golang/go.mod`), `goimports`, `gofumpt`, `staticcheck`, `errcheck`, `ineffassign`, `exhaustive`, `go-errorlint`, `gosec`, `govulncheck`, `misspell`, and `typos` (plus standard-library `go vet ./...`).
- **Go 1.27 `go-errorlint` Exclusion:** `go-errorlint` is pinned in `mise.toml` but intentionally omitted from the `lint` target while its pinned release (`v1.8.0`) cannot load packages compiled by Go `1.27.4`; it will be enabled with `-errorf` once a compatible release ships.
- **Per-Build-Tag-Set Analysis (`ANALYSIS_TAG_SETS`):** Every type-checked analyzer (`go vet`, `staticcheck`, `errcheck`, `ineffassign`, `exhaustive`, and `gosec`) runs once per build-tag set used by the module (`untagged`, `boundary`, and `blackbox`), passing `-tags` or `GOFLAGS=-tags=...` as required by each tool.
- **Standard `Makefile` Targets:** `build` (compiles `dist/np` and `dist/nitpicking` with `CGO_ENABLED=0`, `-buildvcs=true`, `-ldflags='-s -w'`, `-mod=readonly`, `-tags='netgo,osusergo'`, `-trimpath`), `build-linux` (cross-compiles `dist/np.linux-<arch>` and `dist/nitpicking.linux-<arch>`), `ci` (`lint`, `security`, `test-units`, and `build-linux`), `clean`, `dependencies-upgrade`, `format`, `help`, `lint`, `security`, `security-gosec`, `security-govulncheck`, `test` (alias for `test-units` with reminder to run `test-all`), `test-all` (`test-units`, `test-boundaries`, and `test-blackbox`), `test-blackbox` (depends on `build`), `test-boundaries`, and `test-units`.
- **Build Provenance:** Executables compile with `-buildvcs=true` and read provenance via `runtime/debug.ReadBuildInfo()` rather than `-ldflags -X`.
