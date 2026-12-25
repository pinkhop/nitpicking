# Nitpicking Implementation Design

This document instructs implementers of the Go stack that conforms to the specifications under [`specs/`](../specs/). The specifications define required observable behavior; this document chooses the private mechanisms that deliver it. Where the two disagree, the specifications govern.


## Module, Architecture, and Build

- **Module Layout:** Both executables, `nitpicking` and `nit`, live in a single Go module at the repository root (`.`), with entry points at `./cmd/nitpicking/` and `./cmd/nit/`. The Go toolchain version is pinned in [`mise.toml`](../mise.toml).
- **Pure Go:** Dependencies are pure Go, and both executables build with `CGO_ENABLED=0`. A dependency that requires cgo is acceptable only when no pure-Go library can meet a specification requirement.
- **Architecture:** Follow Ports and Adapters (`./cmd/<name>/`, `./internal/configurator/`, `./internal/core/`, `./internal/adapters/driven/...`, `./internal/driving/...`). Both executables share one core and one SQLite storage adapter so they apply identical locking, hashing, and integrity rules to the shared `.np/` workspace (`NP-MODEL-002`). The `bundle-format/v1` codec and CRDT reduction live as internal packages within the module.
- **Libraries and Codecs:**
    - SQLite: [`zombiezen.com/go/sqlite`](https://pkg.go.dev/zombiezen.com/go/sqlite) (pure Go, without `database/sql`).
    - CLI parsing: [`github.com/urfave/cli/v3`](https://pkg.go.dev/github.com/urfave/cli/v3).
    - Interactive forms and terminal styling (`nitpicking`): [`charm.land/huh/v2`](https://pkg.go.dev/charm.land/huh/v2) and [`charm.land/lipgloss/v2`](https://pkg.go.dev/charm.land/lipgloss/v2).
    - GFM Markdown parsing (`nitpicking`): [`github.com/yuin/goldmark`](https://pkg.go.dev/github.com/yuin/goldmark) with its GFM extension, parsed to an AST and walked by a lightweight custom TTY renderer.
    - `bundle-format/v1` CBOR: a hand-rolled, minimal pure-Go Core Deterministic CBOR Sequence encoder and decoder implementing the exact wire subset in [`specs/bundle-format/v1/SPEC.md`](../specs/bundle-format/v1/SPEC.md) (enforcing `NPB1-HDR-002` `unsupported_version` precedence, Core Deterministic rules, closed integer maps, and RFC 9839 Unicode Assignables).
- **Versioning and Provenance:** Declare the CLI version as a package variable (`CLIVersion`) in `internal/core/version.go`, and inject the release version from Git tags at build time via `-ldflags -X` in `.goreleaser.yaml`. When no version is injected (such as local `make build`, `go build`, or `go test` runs), fall back to the Go module version from `runtime/debug.ReadBuildInfo()` when it is a valid Semantic Versioning 2.0.0 string, and otherwise to `0.0.0-dev`, so `version` always satisfies `NP-CMD-VERSION-001` alongside `spec_version` `1.2.0` and `bundle_versions` `[1]` (`NP-FLAGS-010`). Compile with `-buildvcs=true` and read commit and dirty-tree provenance at run time via `runtime/debug.ReadBuildInfo()`.


## Storage

### Engine and Layout

Workspace state lives in one SQLite database file at `.np/replica.npdb`, accessed through [`zombiezen.com/go/sqlite`](https://pkg.go.dev/zombiezen.com/go/sqlite). The database holds durable ticket operations, materialized read tables (tickets, labels, relationships, comments, and derived reduction state), local claims, workspace metadata, and SQLite FTS5 search indexes.

- **Schema Version:** Store the schema version in SQLite `PRAGMA user_version` and check it before MAC verification, so a database created by a newer schema version fails cleanly with `workspace_incompatible` (`storage_error`, exit `1`) even if table layouts or MAC encodings change (`NP-FLAGS-010`).
- **Atomic Initialization:** `workspace init` creates and initializes `.np/replica.npdb` atomically — including inside an existing empty `.np/` directory (`NP-CMD-WORKSPACE-001`) — so an interrupted initialization never leaves a half-initialized workspace (`NP-CONCURRENCY-003`).

### Journal Mode and Locking

- **Journal Mode:** The database runs in write-ahead log (WAL) mode, so readers never wait for a writer. The `-wal` and `-shm` sidecar files stay in `.np/` beside the database.
- **Lock-Contention Timeout:** Every connection sets a SQLite busy timeout equal to `lock_timeout`. When the timeout expires, the command fails with the lock-timeout kind of `storage_error` (exit `1`) and leaves the workspace unchanged (`NP-CONCURRENCY-004`).

| Parameter      | Default   | Meaning                                                   |
|----------------|-----------|-----------------------------------------------------------|
| `lock_timeout` | 5 seconds | Longest wait for a database lock held by another process. |

### Transactions

- **One Transaction per Command:** Each command performs all of its reads and writes in a single transaction, so an interrupted command leaves either the complete change or the prior state (`NP-CONCURRENCY-003`).
- **Mutating Commands:** A command that may write opens its transaction with `BEGIN IMMEDIATE`. Taking the write lock before the first read makes check-then-write sequences such as `claim acquire` and `claim next` atomic across processes (`NP-CONCURRENCY-002`).
- **Read-Only Commands:** A read-only command opens a deferred read transaction, which gives it one consistent snapshot for the whole invocation (`NP-READINESS-001`).

### Full-Text Search (FTS5)

`query search` and `comment search` query SQLite FTS5 virtual tables synchronized with the materialized ticket and comment tables (keeping comment text excluded when `--include-comments` is `false`).

- **MAC Exemption:** FTS5 virtual tables and their internal SQLite shadow tables are exempt from the three-level MACs below.
- **Tamper-Evident Reads:** Every search query fetches and MAC-verifies each matched row from the protected materialized tables before returning results, so tampering with returned ticket or comment records is still caught.
- **Consistency Verification and Rebuild:** `workspace doctor` checks FTS5 index consistency against the MAC-verified materialized tables strictly read-only (`NP-DIAGNOSTICS-001`). Mutating commands keep FTS5 synchronized inside their transaction; `workspace reset`, `bundle restore`, `bundle merge`, and `nitpicking workspace fix search_index` rebuild it atomically from the verified materialized tables.

### Failure Kinds

Every storage failure exits `1` as `storage_error`. The shared storage package classifies each failure into one of five kinds, so both executables report the same kind for the same condition and a caller can tell a retryable lock timeout from a permanent failure (`NP-NIT-006`, `NP-NITPICKING-006`).

| Kind                 | Detected By                                                                         | `nit` `reason`           | Retryable |
|----------------------|-------------------------------------------------------------------------------------|--------------------------|-----------|
| Lock timeout         | SQLite reports `SQLITE_BUSY` after the busy timeout expires.                        | `lock_timeout`           | Yes       |
| Tamper check failed  | A row MAC, bucket MAC, or table MAC does not verify.                                | `workspace_tampered`     | No        |
| Corrupt workspace    | SQLite reports `SQLITE_CORRUPT` or `SQLITE_NOTADB`, or a required table is missing. | `workspace_corrupt`      | No        |
| Incompatible version | The stored schema version is above what the executable supports (`NP-FLAGS-010`).   | `workspace_incompatible` | No        |
| Other I/O            | Any other filesystem or SQLite error.                                               | `io_error`               | No        |

- **`nit`:** The error envelope carries the kind's `reason` token and an additive boolean `retryable` field.
- **`nitpicking`:** A lock timeout reports that the workspace is busy and that the command can be retried. Every other kind reports that workspace storage is damaged or unusable and directs the user to `nitpicking workspace doctor`.


## Claim Tokens

A `claim_token` is never stored. Each claim row holds a one-way digest of the token beside `claim_author` and `claimed_at`.

- **Digest:** The stored value is the SHA3-256 digest of the canonical `ticket_id` and the token bytes, each prefixed with its length. Binding the ticket ID into the digest means a digest copied to another ticket's claim never verifies.
- **No Key Stretching:** Tokens carry at least 128 bits of entropy from a cryptographic source (`NP-RANDOMNESS-001`), so a single SHA3-256 pass resists guessing without a slow password hash.
- **Opaque Input:** Hash the presented token bytes exactly as supplied, with no trimming or normalization (`NP-FLAGS-007`).
- **Exposure:** The plaintext token exists only in memory and on `stdout` of the command that creates the claim (`NP-CLAIMS-006`). Never write it to the database, a log, an error message, or a diagnostic finding.

### Claim Authorization

One function in the shared storage package authorizes every command that accepts `--claim-token`. It takes the target ticket and an optional token, and it runs after prefix, existence, and domain validation have passed (`NP-ERRORS-004`).

| Ticket    | Token Presented | Result                                                                    | `nit` `reason`         |
|-----------|-----------------|---------------------------------------------------------------------------|------------------------|
| Unclaimed | No              | Authorized.                                                               | —                      |
| Unclaimed | Yes             | `claim_conflict` (exit `4`).                                              | `ticket_not_claimed`   |
| Claimed   | No              | `claim_conflict` (exit `4`).                                              | `claim_token_required` |
| Claimed   | Yes             | Authorized when the digests match; otherwise `claim_conflict` (exit `4`). | `claim_token_mismatch` |

- **Digest Comparison:** Compute the digest of the presented token for the target ticket and compare it with the stored digest in constant time (`NP-FLAGS-007`).
- **Absent Is Not Empty:** Carry the token as an optional value, never as an empty-string sentinel. `--claim-token ""` presents a real token that mismatches; an omitted flag presents no token (`NP-FLAGS-007`).
- **Required-Token Error:** When a claimed ticket is presented no token, the error reports the claim's non-secret `claim_author` and `claimed_at`, so the caller learns whose claim blocks the command (`NP-ERRORS-002`).
- **`claim release`:** Omitting `--claim-token` on `claim release` fails argument validation with `validation_error` (exit `2`) before authorization runs (`NP-CMD-CLAIM-004`).


## Tamper Detection

The database is not encrypted, so any tool that speaks SQLite can read and modify it. Tamper detection makes such modification visible: a write that bypasses the two executables leaves message authentication codes (MACs) that no longer verify.

### Integrity Key

- **MAC Algorithm:** Every MAC is HMAC-SHA3-256.
- **Key Derivation:** The integrity key is derived with HKDF-SHA3-256 from an application secret compiled into both executables and a per-workspace salt.
- **Workspace Salt:** The salt is 32 random bytes from a cryptographic source, stored as a row of the workspace metadata table. Keeping the salt in the database lets a command replace the salt and every MAC that depends on it in one transaction.
- **Key Bootstrap:** A command reads the salt row before it can verify anything, derives the integrity key, and then verifies the salt row like any other protected row before trusting further data. An altered salt yields a key under which the salt row's own MAC fails.

### Salt Lifecycle

| Command           | Salt       | Effect on MACs                                                                                    |
|-------------------|------------|---------------------------------------------------------------------------------------------------|
| `workspace init`  | Generated. | Computed for the new metadata rows and for each empty protected table.                            |
| `workspace reset` | Replaced.  | Every MAC is recomputed under the new key, so rows copied from a pre-reset database never verify. |
| `bundle restore`  | Unchanged. | Maintained as for any other write.                                                                |

`workspace reset` verifies the workspace metadata table under the old key before it writes, so a tampered `prefix` is never re-authenticated under the new key. It does not verify the rows it discards. Inside its transaction it then deletes every row outside the metadata table along with the stored bucket MACs for those rows, writes the new salt and metadata, and recomputes the metadata row MACs, the metadata bucket MACs, and the table MAC of every protected table.

### Three Levels of MACs

Every table that a command reads — other than the FTS5 virtual and shadow tables exempted in [Full-Text Search (FTS5)](#full-text-search-fts5) and the two integrity tables below — is a protected table. Each protected table carries three levels of MACs.

1.  **Row MAC:** Each row stores a MAC over the table name, the primary key, and every other column in a fixed column order. Each value is encoded with a type tag and a length prefix, so `NULL`, an empty value, and adjacent values never collide.
2.  **Bucket MAC:** Each row belongs to one bucket, chosen by reducing the SHA3-256 digest of its primary key modulo `bucket_count`. A bucket MAC covers the table name, the bucket number, and the row MACs of the bucket's rows in primary-key order. An empty bucket has a MAC computed over zero row MACs and need not be stored.
3.  **Table MAC:** Each protected table has one MAC over the table name, `bucket_count`, and all bucket MACs in bucket-number order.

Bucket MACs and table MACs are stored in two dedicated integrity tables. Those tables carry no row MACs of their own, because every value in them is itself verified against the data it covers.

| Parameter      | Default | Meaning                                |
|----------------|---------|----------------------------------------|
| `bucket_count` | 1,024   | Number of buckets per protected table. |

### Verification on Read

- **Row Read by Primary Key:** Verify the row MAC, then the bucket MAC of the row's bucket, then the table MAC.
- **Absent Row:** When a lookup by primary key finds no row, verify the bucket that key maps to and the table MAC. This check is what detects a deleted row, such as a claim removed to imitate `claim break`.
- **Rows Found by Another Predicate:** Verify each returned row and its bucket as above. A row deleted from a bucket that the query does not touch goes unnoticed until a command verifies that bucket or `workspace doctor` runs.

### Maintenance on Write

All of the following steps run inside the command's transaction.

1.  Verify the bucket MAC of every bucket the command will change, including the row MAC of each row in those buckets. Recomputing a bucket MAC without this step would give a tampered row a valid MAC.
2.  Apply the row changes and store each new row MAC.
3.  Recompute the bucket MAC of each changed bucket.
4.  Recompute the table MAC of each changed table.

### Failure Handling

- **Commands:** A failed verification aborts the command with the tamper-check kind of `storage_error` (exit `1`) before any write.
- **`workspace doctor`:** The doctor verifies every row MAC, bucket MAC, and table MAC in the database, and checks FTS5 index consistency against the verified materialized tables. It reports one `error`-severity `workspace_integrity` finding per protected table that fails, with empty `ticket_ids` and a `message` that names the table and counts its failing rows and buckets (`NP-DIAGNOSTICS-002`). When the database cannot be opened or the workspace metadata table fails verification, ticket data cannot be trusted, and the doctor reports a single `workspace_integrity` finding (`NP-DIAGNOSTICS-001`). When the protected tables verify cleanly but the FTS5 index has drifted, the doctor reports an `error`-severity `search_index` finding (`category: "integrity"`, empty `ticket_ids`, `fixable: true` in `nitpicking`, `fixable: false` in `nit`). Lock-contention timeouts during `workspace doctor` exit `1` (`storage_error`) rather than emitting a diagnostic report (`NP-CMD-WORKSPACE-004`).

### Limits

- **Whole-Database Rollback:** Replacing the database file with an older copy is not detected, because the older copy is internally consistent.
- **Whole-Table Rollback:** Replacing one table together with its bucket MACs and table MAC with an older copy made under the same salt is not detected, because no MAC binds one table to another. `workspace reset` invalidates earlier copies by replacing the salt; `bundle restore` does not.
- **Key Extraction:** A party that extracts the application secret from an executable can compute valid MACs. The mechanism detects edits made with general-purpose tools; it does not resist a determined attacker.
- **Confidentiality:** Database content is readable without the key. Nothing stored is secret, since claim tokens are stored only as digests.


## Domain Policies and Scope

- **Timestamp Ceiling:** Support UTC timestamps through `9999-12-31T23:59:59.999Z` (`253402300799999` ms), matching the CLI specification floor, and reject timestamps above that ceiling (`NP-TYPES-005`–`008`, `NP-WRITES-001`, `NP-CMD-BUNDLE-001`).
- **Built-In `np-*` Labels:** Define no built-in durable or virtual `np-*` labels in v1. Preserve, reduce, display, and filter any durable `np-*` labels that arrive through bundles (`NP-TYPES-012`, `NP-CMD-TICKET-003`).
- **Hybrid Logical Clock:** Advance the workspace HLC using the standard HLC update rule described in [`specs/cli/37_IMPLEMENTATION_APPROACHES.md`](../specs/cli/37_IMPLEMENTATION_APPROACHES.md) inside each mutating transaction (`NP-WRITES-001`).
- **Automated Fixes (`workspace fix`):** Implement the three mandatory parent-hierarchy fixes (`dangling_parent`, `parent_cycle`, `depth_exceeded`) in both executables (`NP-DIAGNOSTICS-003`), plus one `nitpicking`-only `search_index` check that atomically rebuilds the FTS5 index from the MAC-verified materialized tables (emitting no CRDT operations and leaving local claims untouched). `nit workspace fix search_index` fails with `validation_error` (`NP-NIT-010`). None of the specification's seven optional checks are implemented as automated fixes in v1.
- **Bundle File Atomicity:** For `bundle create` and `bundle combine`, write the complete encoded bundle to a temporary file in the destination directory, sync it to disk, and atomically rename it into place so interrupted writes never corrupt or truncate a destination file (`NP-CONCURRENCY-003`, `NP-OPERATIONAL-SAFETY-001`).
- **Author Name Generation (`author`):** Generate valid `Author` values (`NPB1-TYPE-007`) in the form `<adjective>-<noun>-<xxx>`, combining 256 distinct lowercase ASCII adjectives, 256 distinct lowercase ASCII nouns, and 3 lowercase Crockford Base32 characters (`0`–`9` and `a`–`z`, excluding `i`, `l`, `o`, and `u`) for `2,147,483,648` total combinations (31 bits) (`NP-CMD-AUTHOR-001`).
    - **Seeded and Unseeded Modes:** When `--seed` is supplied (including `--seed ""` as a valid distinct seed), derive the adjective, noun, and 3-character suffix deterministically from the seed within the same implementation version. When `--seed` is omitted, draw them from an unpredictable randomness source.
    - **Uniqueness Goal:** The design target is making it extremely unlikely that two sessions working on the same workspace during the same couple of days receive the same name — rather than aiming for global uniqueness or strict all-time uniqueness within a workspace. Thirty-one bits still come fairly close to practical workspace-lifetime uniqueness, and 65,536 word pairs keep names visually distinct even when a reader only glances at the words.


## CLI Conventions

- **Flag Parsing:** Using `urfave/cli/v3`, both executables accept flags both before and after positional arguments, support `--no-<flag>` companions for two-state boolean flags (rejecting `--<flag>` and `--no-<flag>` together with `validation_error`), reject unknown flags and extra positional arguments, and print group help with exit `0` when a command group is invoked bare (`NP-HELP-001`, `NP-FLAGS-009`).
- **`nit` JSON Floor and Error Reasons:** Emit the specification's required JSON field floor without success wrapper envelopes (`NP-NIT-004`, `NP-NIT-012`), adding only `retryable` on `storage_error` envelopes and build provenance (`commit`, `dirty`) on `version`. Use stable `snake_case` `reason` tokens (`NP-NIT-006`, including `stdout_write_failed` for post-commit `stdout` failures per `NP-OPERATIONAL-SAFETY-001`).
- **`nit` Output Isolation:** Never mention the `nitpicking` executable, `nitpicking`-only commands, or any insinuation that a more powerful or companion version of the tool exists anywhere in `nit`'s output — including bare `nit` orientation, `--help` and group-help text, error messages and `hint` fields, and `workspace doctor` diagnostic messages and `remediation` fields (excluding user-authored ticket or comment data echoed from the workspace) (`NP-NIT-011`). Direct unrecoverable or restricted situations (such as a lost `claim_token`, a drifted search index, or corrupted metadata) to a human operator rather than to another CLI.
- **Implementer Discretion:** Exact SQLite table DDL, MAC binary serialization framing, `claim_token`/`replica_id`/`op_id` string formats, and exact `nit` error `reason` spellings outside the tables in this document are left to implementer judgment provided they satisfy the specifications and the invariants above.


## Terminal UI for `nitpicking`

`nitpicking` renders its human-facing output according to [`NITPICKING_UI_DESIGN.html`](NITPICKING_UI_DESIGN.html). That design assigns a layout pattern to each of the 45 leaf commands and defines color use and degradation, viewport scaling, error presentation, and non-TTY output.

- **Precedence:** The specifications leave presentation to each implementation, and the UI design fills that space. Where the UI design and a specification disagree on observable behavior, the specification governs — in particular, `ticket create --claim` must display `claim_author` alongside claim time and `claim_token` (`NP-CMD-TICKET-002`), and `ticket history` must display `comment_id` on `comment_add` entries and render `branch_dismiss` entries (`NP-CMD-TICKET-008`).
- **Interactive Authoring (`--interactive`):** Implement inline `charmbracelet/huh` forms on `stderr` for `ticket create`, `ticket update`, `comment add`, and `state close`. Enable `huh`'s built-in `ExternalEditor(true)` (`ctrl+e`) only insofar as `huh` provides it out of the box; do not write custom `$EDITOR` handoff plumbing.
- **Markdown Rendering:** Parse GFM ticket and comment prose with `github.com/yuin/goldmark` (with its GFM extension) and walk the AST with a lightweight custom TTY renderer enforcing the UI design's 96-column wrap cap, 2-space indent, preserved line breaks and link URLs, literal `<placeholder>` rendering, and `NO_COLOR` safety.
- **Scope:** The UI design applies only to `nitpicking`. `nit` emits JSON and bare-invocation Markdown as the specifications define, with no styling.


## Formal Verification (Lean 4)

The repository supports optional, machine-checked Lean 4 proofs and differential verification under `formal/` for high-invariant domain algorithms, starting with the `bundle-format/v1` Causal Tree CRDT reduction. Like the rest of this document, everything under `formal/` is non-normative relative to [`specs/`](../specs/); where a formalization and a specification disagree, the specification governs, and any specification defect uncovered during proving is updated in `specs/` first.

### Workspace Layout and Namespace Structure

Formal verification lives in a standalone top-level Lake workspace under `formal/`, structured to accommodate multiple independent proof areas as coverage grows:

- **Workspace Root:** `formal/lean-toolchain` pins the Lean 4 toolchain version for `elan`; `formal/lakefile.toml` configures the Lake package and compiler options; `formal/README.md` documents local setup and verification commands; `formal/THEOREMS.md` explains how to read verification output and catalogs every proven theorem and differential check; `formal/scripts/` holds the `make verify-formal` output formatter and axiom auditor; and `formal/.lake/` holds local build artifacts and is gitignored (never committed).
- **Multi-Area Namespace:** `formal/Nitpicking.lean` is the root aggregator importing every active proof area so a single `lake build` verifies all formalizations. Each subsystem lives under its own area module and directory:
    - `formal/Nitpicking/BundleV1.lean` and `formal/Nitpicking/BundleV1/` (`Stamp.lean`, `Slot.lean`, `Validation.lean`, `Reduce.lean`, `Convergence.lean`, `CommentDivergence.lean`, `Differential.lean`, and the standalone `OracleMain.lean` executable wrapper) formalize the `bundle-format/v1` Causal Tree CRDT.
    - Future high-invariant proof areas (such as `formal/Nitpicking/Core/` for leaf-only readiness, cycle-safe hierarchy walks, automated `workspace fix` post-conditions, or canonical CBOR framing) add sibling modules under `formal/Nitpicking/` and register themselves in `formal/Nitpicking.lean`. No separate Hybrid Logical Clock warm-up proof is required.

### Zero-Dependency Policy and Completeness Guardrails

- **Zero External Dependencies:** Proof modules depend only on Lean 4 core and `Std`. External Lake packages — specifically Mathlib — are prohibited, keeping builds fast, deterministic, and free of third-party cache churn.
- **Warnings as Errors and Zero `sorry`:** `formal/lakefile.toml` enables warnings-as-errors (`warningAsError`), so any unfinished `sorry` declaration fails `lake build`.
- **Standard Axioms Only:** Key theorems are checked with `#print axioms` to confirm they rely exclusively on Lean's standard axioms (`propext`, `Classical.choice`, and `Quot.sound`), with zero `sorryAx` or custom axioms.
- **Total Well-Founded Definitions:** Specification functions — including the generic slot walk (`NPB1-MODEL-004`) and comment ancestor walk (`NPB1-REDUCE-009`) — must be total and well-founded (never `partial`), proving termination from strict HLC monotonicity (`NPB1-VALID-002`).

### Abstraction Boundary

- **Modeled Verbatim:** Structural validity rules (`NPB1-VALID-002`–`004`, including unique `op_id`, parent existence, strict HLC monotonicity, deduplicated merge unions, and merge-union validity sufficiency) and full Causal Tree reduction (`NPB1-MODEL-003`–`004`, `NPB1-REDUCE-001`–`009`) are formalized verbatim against [`specs/bundle-format/v1/SPEC.md`](../specs/bundle-format/v1/SPEC.md). This covers the 4-tuple operation stamp strict total order, the polymorphic generic slot walk (`competingChildren`, `winningPath`, `winningEnd`, `losingEnds`, and `alternatives`), all ten `op_type` variants, tombstones, `"closed"` precedence, `branch_dismiss` semantics, endpoint deletion suppression, convergence across valid merge unions (commutativity, associativity, idempotence, and list-order invariance), and comment `possibly_diverged_slots` invariants.
- **Left Abstract:** Lexical `NPB1-TYPE-*` syntax rules (such as Crockford Base32 identifier grammar, RFC 9839 Unicode Assignables, length ceilings, and timestamp range bounds) remain abstract in Lean, because Go unit and boundary tests already cover them thoroughly. Two reduction-affecting lexical rules are modeled verbatim as exceptions:
    - Unsigned UTF-8 byte order on string components of the 4-tuple operation stamp (`NPB1-MODEL-003`).
    - ASCII-only case-folding on label keys while preserving the winning operation's original key casing (`NPB1-REDUCE-004`).

### Differential Oracle Strategy

- **Native Lean Oracle:** `formal/Nitpicking/BundleV1/Differential.lean` compiles into a standalone native executable using Lean 4 core's built-in `Lean.Data.Json` (preserving the zero-dependency policy). It reads JSON operation sets and bundles from `stdin` and writes reduced slot outcomes and structural validation results to `stdout`.
- **Go Cross-Check Harness:** An opt-in Go fuzz and boundary test harness drives the compiled oracle and compares its results against `internal/crdt`'s `crdt.Reduce`, `crdt.ValidateBundle`, and `crdt.ValidateMergeUnion`, catching translation drift between the specification, the proven Lean model, and the Go implementation.

### Local Opt-In Workflow

- **`make verify-formal`:** Runs `formal/scripts/verify-formal.sh`, which builds every proof area imported by `formal/Nitpicking.lean` via `cd formal && lake build` (`warningAsError = true`, zero `sorry`), formats each verified module and `#print axioms` check with a plain-English summary from `formal/scripts/theorem-descriptions.tsv`, and exits non-zero if any theorem depends on an axiom outside `{propext, Classical.choice, Quot.sound}`.
- **`make verify-formal-diff`:** Builds the native Lean differential oracle and runs the opt-in Go differential harness against `internal/crdt`.
- **Excluded from CI:** Both targets are strictly local and opt-in for contributors with `elan` and Lean 4 installed. They are intentionally excluded from `make ci` and GitHub Actions so routine pull requests do not re-prove unchanged specifications or require Lean toolchain provisioning in CI.

### Out-of-Scope and Isolation Boundaries

- **Specification Purity:** [`specs/`](../specs/) remains strictly prose, CDDL, and YAML; never embed Lean code or proof dependencies inside specification files.
- **Zero Go Runtime or Build Coupling:** `formal/` stays outside `cmd/`, `internal/`, and `tests/`, with zero effect on `go.mod`, `go.sum`, `CGO_ENABLED=0` static builds, or the `nitpicking` and `nit` executables.
- **Excluded Subsystems:** Do not formalize CLI flag parsing and command dispatch (`internal/driving/`), terminal UI rendering or interactive forms, SQLite WAL/FTS5/filesystem persistence and tamper-detection plumbing (`internal/adapters/driven/sqlite/`), or cryptographic primitives (SHA3-256, HMAC-SHA3-256, and HKDF-SHA3-256).
