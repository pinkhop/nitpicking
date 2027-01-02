# Agents Guide: Nitpicking

This document orients AI coding agents working in the Nitpicking repository. It defines the repository structure, the Specification-Driven Development (SDD) workflow, and the domain invariants that govern every specification and implementation.


## Project Overview

Nitpicking is a fast, local-first, daemon-free issue-tracking ecosystem built for solo developers and multiple concurrent coding agents across platforms (such as Antigravity, Claude Code, and Codex). It comprises an immutable binary bundle wire format (`bundle-format/v1`), the primary full, human-centric command-line application (`nitpicking`), and a lite, agent-safe JSON-only command-line interface (`nit`) for autonomous coding agents and scripts interacting with `nitpicking` ticket databases. Persistent ticket data is backed by conflict-free replicated data types (CRDTs) so same-prefix databases can be merged deterministically, while active work claims stay strictly local to a workspace.

This repository is developed using Specification-Driven Development: black-box behavioral specifications and implementation-neutral example catalogs under `specs/` are the authoritative source of truth, and the pure-Go implementation at the repository root (`cmd/`, `internal/`, `tests/`) conforms to them.


## Repository Layout

The repository combines the language-neutral component contracts under `specs/`, non-normative design documentation under `docs/`, an optional Lean 4 formal verification workspace under `formal/`, and the single-module Go implementation at the repository root:

```text
.
├── .editorconfig               # Cross-editor formatting rules
├── .nitpicking/                # Dogfooded backlog bundle (NP.npb) and project conventions
│   ├── README.md               # Overview of the bundle snapshot and conventions
│   ├── NP.npb                  # Portable CRDT bundle snapshot of this repository's backlog
│   ├── TICKET_CONVENTIONS.md  # Default ticket authoring, labeling, and hygiene conventions
│   └── WORKFLOW.md             # Default ticket-execution workflow for coding agents
├── _typos.toml                 # Project-specific typos spell-check ignores
├── AGENTS.md                   # Agent orientation and repository guardrails
├── LICENSE                     # Project license
├── Makefile                    # Build, test, format, lint, security, and CI targets
├── README.md                   # Project overview, build guide, and quick start
├── go.mod                      # Go module definition (github.com/pinkhop/nitpicking)
├── go.sum                      # Go dependency checksums
├── mise.lock                   # Reproducible mise tool lockfile
├── mise.toml                   # Monorepo toolchain pins (Go and quality tools)
├── cmd/                        # Executable entry points
│   ├── nit/                    # Agent-safe JSON CLI entry point
│   └── nitpicking/             # Full human-centric CLI entry point
├── internal/                   # Pure-Go Ports and Adapters implementation
│   ├── adapters/driven/        # Driven adapters: filesystem/, memory/, sqlite/
│   ├── bundle/                 # Pure-Go Core Deterministic CBOR Sequence (v1) codec
│   ├── configurator/           # Dependency assembly and composition root
│   ├── core/                   # Shared domain core, readiness, claims, HLC, merge, diagnostics
│   ├── crdt/                   # Causal Tree CRDT types, validation, and deterministic reduction
│   └── driving/                # Driving CLI adapters: nit/, nitpicking/ (with ui/), shared/
├── tests/                      # End-to-end verification suites
│   └── blackbox/               # Compiled-binary blackbox tests (-tags blackbox)
├── docs/                       # Non-normative design documentation and guides
│   ├── AGENT_HOOKS.md              # Opt-in guide to blocking nitpicking in coding agents
│   ├── DESIGN.md                   # Implementation design for the Go stack
│   └── NITPICKING_UI_DESIGN.html   # Terminal UI specification and style guide for nitpicking
├── formal/                     # Optional Lean 4 formal verification workspace (non-normative)
│   ├── lean-toolchain          # Pinned Lean 4 toolchain version for elan
│   ├── lakefile.toml           # Zero-dependency Lake build configuration
│   ├── README.md               # Formal verification overview and local workflow
│   ├── THEOREMS.md             # Output reading guide and complete theorem catalog
│   ├── scripts/                # Output formatter and standard-axiom auditor for make verify-formal
│   ├── Nitpicking.lean         # Root module importing all formalization areas
│   └── Nitpicking/             # Namespaced proof areas (BundleV1/, future Core/)
└── specs/                      # Language-neutral contracts (source of truth)
    ├── README.md               # Specification index and nitpicking vs. nit comparison
    ├── AGENTS.md               # Agent navigation map for the specifications
    ├── cli/                    # CLI specification, one chapter per file (NP-*, v1.4.0 Approved)
    │   ├── SPEC.md             # Edition metadata and chapter index
    │   └── NN_STEM.md          # Chapters 01..39, including 12 command chapters (45 leaf commands)
    ├── EXAMPLES.md             # Reading guide and normative CLI example scenarios
    ├── examples/               # YAML scenarios for nitpicking and nit (01..10)
    └── bundle-format/          # Versioned binary wire formats for CRDT bundles
        ├── README.md           # Bundle format version index
        ├── CRDT-GUIDE.md       # Non-normative Causal Tree CRDT guide
        ├── crdt-guide/         # Pikchr sources and rendered light/dark SVGs
        └── v1/                 # Version 1 CBOR Sequence format (NPB1-*, v1.0.0 Approved)
            ├── SPEC.md
            ├── EXAMPLES.md
            └── examples/
```

The `bundle-format/v1` specification package (`specs/bundle-format/v1/`) is published at version `1.0.0` in Approved status, and the CLI specification package (`specs/cli/` and `specs/EXAMPLES.md`) is published at version `1.4.0` in Approved status under `specs/`. Both `nitpicking` and `nit` are implemented in pure Go (`CGO_ENABLED=0`) at the repository root. [`docs/DESIGN.md`](docs/DESIGN.md) defines the private implementation mechanisms for this Go stack — Ports and Adapters architecture, SQLite (`zombiezen.com/go/sqlite`) with WAL mode and FTS5 search indexes, SHA3-256 claim-token digests, three-level HMAC-SHA3-256 tamper detection, the optional Lean 4 formal verification workspace under `formal/` (zero external dependencies, local opt-in only), and [`docs/NITPICKING_UI_DESIGN.html`](docs/NITPICKING_UI_DESIGN.html) for the `nitpicking` terminal UI; both documents and `formal/` are non-normative relative to `specs/`, and the specifications govern wherever they disagree.


## Specification-Driven Development Workflow

1.  **Authoritative Specifications:** Treat the CLI specification under `specs/cli/`, `specs/bundle-format/v1/SPEC.md`, and their accompanying `EXAMPLES.md` and `examples/` catalogs as the single source of truth for required observable behavior. Never silently violate, weaken, or alter a normative requirement in implementation code; update the relevant specification and examples first.
2.  **Stand-Alone, Black-Box Contracts:** Each specification — the CLI specification (`specs/cli/`, one specification split into one chapter per file) and the wire-format specification (`specs/bundle-format/v1/SPEC.md`) — must stand on its own as an implementation-neutral behavioral contract. Within the chaptered CLI specification, `specs/cli/SPEC.md` holds the canonical edition metadata and the chapter index; each chapter is one file named `NN_STEM.md`; the Scope, Assumptions, Constraints, Conventions and Conformance, and Deliberate Omissions chapters apply to every chapter; chapter 39 (`39_REFERENCED_RESOURCES.md`) is the single `Referenced Resources` list covering every resource any chapter cites; and each requirement identifier is named for its defining chapter (`NP-<FAMILY>-<NNN>`, where the family is the chapter's filename stem with underscores written as hyphens). Describe observable inputs, outputs, state transitions, error contracts, and invariants — not internal types, language idioms, or private storage schemas unless externally observable.
3.  **Contract Boundaries:**
    - `specs/bundle-format/v1/` owns canonical value forms, the logical `Bundle` and `Operation` model, Causal Tree structural validity, deterministic reduction rules, and the immutable version `1` Core Deterministic CBOR Sequence wire format for portable full-database CRDT bundles exchanged across workspaces and independent implementation stacks (`NPB1-*`). Cross-implementation exactness is required for `bundle-format/v1` wire encoding, stored ticket data, deterministic reduction, and merge convergence, and `bundle-format/v1` has zero upward dependencies on CLI specifications.
    - `specs/cli/` holds one floor-not-ceiling specification owning the `.np/` workspace model, lenient CLI input parsing, bounded hierarchy and leaf-only readiness rules, local claim mechanics, HLC advancement, `MergeReport` conflict classification, diagnostics (`workspace doctor` reporting `healthy: true` if and only if zero `error`-severity findings exist), and the unified 45-leaf-command catalog (`NP-*`) across both CLIs. Cross-implementation exactness is intentionally not a goal for CLI surface conventions (argument-parsing habits, exact error `reason` tokens, or human presentation):
        - `nitpicking` is _the_ primary full, human-centric CLI exposing all 45 leaf commands, canonical authoring flags (`ticket create`, `ticket update`, `state close`, `comment add`), fixed exit codes (`0`–`7`, with exit `7` for `already_exists` on `workspace init`), and `bundle-format/v1` workflows — intentionally leaving presentation (layout, styling, display order, timestamp format including relative time, and default versus verbose detail), optional richer interactive or editor authoring mechanisms, and optional destructive-operation confirmation prompts (including overwriting existing bundle files) to each implementation, while requiring canonical `TicketID` and `CommentID` form whenever displayed.
        - `nit` is the lite, agent-safe, strictly non-interactive, JSON-only CLI exposing 35 non-destructive leaf commands over `nitpicking` ticket databases: day-to-day ticket authoring, state transitions, dependencies, labels, comments, queries, claims, read-only diagnostics, allowlisted structural fixes, built-in bare-invocation Markdown orientation, and floor-not-ceiling RFC 8259 JSON payloads and error envelopes (guaranteeing documented required fields, fixed error `category` values, and exit codes `0`–`6`, while permitting additive fields and implementation-chosen error `reason` tokens) — permanently excluding dangerous and privileged operations (`workspace init`, `workspace reset`, `ticket delete`, `claim break`, `state close-completed`, and `bundle` workflows).
4.  **Conformance Verification:** Maintain unit, collaboration, boundary, and compiled-binary blackbox test suites (`make test-units`, `make test-boundaries`, `make test-blackbox`, and `make test-all`) alongside handcrafted verification against the specification contracts (`specs/cli/` and `specs/bundle-format/v1/SPEC.md`) and the normative, non-comprehensive example catalogs in `specs/` (treating examples as illustrations of behavioral facts to interpret and apply in the implementation's own terms, never as literal test-harness assertions). Optionally complement Go test suites with machine-checked Lean 4 proofs and differential oracle verification under `formal/` (`make verify-formal` and `make verify-formal-diff`); `formal/` is non-normative and `specs/` remains strictly free of Lean code.


## Issue Tracking with Nitpicking

This repository tracks its own work using Nitpicking in the local, gitignored `.np/` workspace (with portable snapshots published in [`.nitpicking/NP.npb`](.nitpicking/NP.npb); see [`.nitpicking/README.md`](.nitpicking/README.md)).

- **Getting Started with `nit`:** Coding agents interact with the ticket tracker through the agent-safe `nit` CLI. Run bare `nit` (with no arguments) to read its built-in orientation guide, safety rules, JSON conventions, and command reference before issuing tracker commands.
- **Workspace That Needs an Upgrade:** If a `nit` command exits `1` with the `reason` `workspace_upgrade_required`, an older version created the workspace, and `nit` cannot upgrade it. `nit workspace doctor` reports the same condition as a `workspace_integrity` finding, but exits `0`. Do not retry the command, and do not run `nitpicking workspace upgrade` yourself: it breaks every active claim, including those of other agents. Stop tracker work, and tell the user that the workspace needs that command.
- **Creating and Updating Tickets:** Follow [`.nitpicking/TICKET_CONVENTIONS.md`](.nitpicking/TICKET_CONVENTIONS.md) by default, unless instructed otherwise.
- **Picking Up a Ticket:** Follow [`.nitpicking/WORKFLOW.md`](.nitpicking/WORKFLOW.md) by default, unless instructed otherwise.


## Go Implementation Architecture and Commands

Both executables live in one Go module (`github.com/pinkhop/nitpicking`, Go version pinned in [`mise.toml`](mise.toml)) and compile with `CGO_ENABLED=0`:

- **Ports and Adapters:** Entry points in [`cmd/nitpicking/`](cmd/nitpicking/) and [`cmd/nit/`](cmd/nit/) delegate through [`internal/configurator/`](internal/configurator/) to one shared domain core ([`internal/core/`](internal/core/)), Causal Tree CRDT engine ([`internal/crdt/`](internal/crdt/)), hand-rolled Core Deterministic CBOR Sequence codec ([`internal/bundle/`](internal/bundle/)), and driven adapters ([`internal/adapters/driven/sqlite/`](internal/adapters/driven/sqlite/), [`internal/adapters/driven/filesystem/`](internal/adapters/driven/filesystem/), [`internal/adapters/driven/memory/`](internal/adapters/driven/memory/)).
- **Shared SQLite Storage:** Workspace state lives in `.np/replica.npdb` via `zombiezen.com/go/sqlite` (WAL mode, 5-second lock timeout, FTS5 search indexes, SHA3-256 claim-token digests, and three-level HMAC-SHA3-256 tamper detection). Both executables report their CLI release version via the `version` command (defined in [`internal/core/version.go`](internal/core/version.go)), alongside `spec_version` `1.4.0` and `bundle_versions` `[1]`.
- **CLI Adapters and Output Isolation:** Both driving adapters build on `urfave/cli/v3` via [`internal/driving/shared/`](internal/driving/shared/). `nitpicking` renders terminal output with `lipgloss/v2`, parses GFM prose via `goldmark`, and offers inline `--interactive` `huh/v2` forms on `stderr` for `ticket create`, `ticket update`, `comment add`, and `state close`. `nit` emits RFC 8259 JSON and bare-invocation Markdown, and strictly enforces `NP-NIT-011` output isolation: never mention `nitpicking`, `nitpicking`-only commands, or a more privileged companion tool in `nit` output, help text, errors, or diagnostics.
- **Automated Fixes:** Both executables support the three mandatory hierarchy checks in `workspace fix` (`dangling_parent`, `parent_cycle`, `depth_exceeded`). `nitpicking workspace fix search_index` additionally rebuilds the FTS5 search index atomically from verified materialized tables, and `nitpicking workspace fix local_claims` removes the claims that fail verification. Both require confirmation at the terminal before they change anything, and `nit` rejects both with `validation_error`.
- **Makefile Automation:** Use [`Makefile`](Makefile) targets for local development and verification:
    - `make build` / `make build-linux` — compile static `nitpicking` and `nit` binaries into `dist/`.
    - `make test` (`make test-units`), `make test-boundaries`, `make test-blackbox`, `make test-all` — run unit/collaboration (`-race`), boundary (`-tags boundary`), compiled-binary blackbox (`-tags blackbox`), or all test suites.
    - `make format` — format hand-written Go files with `goimports` and `gofumpt`.
    - `make lint` — check formatting and run `go vet`, `staticcheck`, `errcheck`, `ineffassign`, and `exhaustive` across `untagged`, `boundary`, and `blackbox` tag sets, plus `misspell` and `typos` (configured in [`_typos.toml`](_typos.toml)).
    - `make security` — run `gosec` across all three tag sets and `govulncheck`.
    - `make ci` — run the pull-request gate (`lint`, `security`, `test-all`, `build-linux`).
    - `make verify-formal` / `make verify-formal-diff` — opt-in local Lean 4 proof verification (`cd formal && lake build`) and differential oracle cross-checking against `internal/crdt` (requires `elan` and Lean 4; intentionally excluded from `make ci` and GitHub Actions).


## Non-Negotiable Domain Invariants

Do not reintroduce deprecated concepts or violate these product boundaries:

- **Single Entity (`ticket`):** Every tracked work item is a uniform `ticket` identified by a canonical `<PREFIX>-<6-char>` `TicketID` (six lowercase Crockford Base32 characters, `32^6 = 1,073,741,824` values) with `<PREFIX>-<6-char>-c<6-char>` `CommentID`s. There is no built-in `issue` terminology and no built-in `task` versus `epic` role distinction. Users classify tickets with ordinary `key:value` labels. Users must not create, edit, remove, or propagate labels starting with `np-` (ASCII case-insensitive) via CLI commands; implementations (`nitpicking` and `nit`) may attach durable or computed/virtual `np-*` labels (exposed in `ticket show`, `label list`, and `NP-TYPES-012` label filters) without bumping the specification or bundle format version.
- **Bounded Hierarchy and Cycle Prevention:** Parent-child nesting supports up to five levels with cycle prevention on local mutation, and `rel add` rejects introducing local blocking cycles (while `workspace doctor` detects post-merge `parent_cycle` and `blocker_cycle` findings). Permanent deletion via `nitpicking ticket delete` on a parent ticket requires `--children <delete|detach>` (there is no `dangling` mode).
- **Three User-Visible States (`open`, `deferred`, `closed`):**
    - Closure is irreversible; follow-up work creates a new ticket optionally linked via an informational reference.
    - Deletion is not a user-visible state — deleted tickets cannot be listed, viewed, restored, claimed, or interacted with, while internal audit records and CRDT tombstones remain strictly behind the scenes.
    - Ticket states remain independent on `state defer` / `state undefer` (which support opt-in cascading of a state transition `S` → `T` to descendants currently in state `S`) and across CRDT merges. On local `state close`, closing a ticket without `--cascade` requires all non-deleted descendants to already be `closed`; `state close --cascade` closes all non-deleted `open` and `deferred` descendants and fails atomically if any is claimed.
- **Leaf-Only Computed Readiness:** An `open` ticket is `ready` only when it has no existing children, has no active claim, has no unresolved blocking dependencies (direct or inherited through open ancestors), has exclusively `open` ancestors, and has no structural anomalies (`ancestor_missing`, `ancestor_cycle`). Non-ready open tickets expose all active `reasons_not_ready` conditions simultaneously without cross-condition precedence masking, while the upward ancestor walk stops at the nearest non-open, missing, or cyclic ancestor.
- **Local, Protected Claims:** Any ticket (`open`, `deferred`, or `closed`) may be claimed. Claims stay outside CRDT state, audit history, and merges. Secret `claim_token` values are displayed only on the command invocation that creates the claim and cannot be retrieved afterward, while read-only responses expose non-secret claim metadata (`claimed`, `claim_author`, and `claimed_at`). Holding a claim removes an `open` ticket from `ready` and gates state transitions and deletion; editing fields, labels, parent links, comments, and relationships never requires a claim. Claim breaking is exposed to humans via `nitpicking claim break`, while permanently excluded from the agent-safe `nit` CLI.
- **Distinct CLI Trust Boundaries:** `nitpicking` is the full, human-centric CLI with implementation-defined presentation and full operator capabilities; `nit` is the lite, agent-safe, strictly non-interactive, JSON-only interface that intentionally omits human pretty-printed tables, interactive forms, and dangerous or privileged administrative commands, and never references `nitpicking` or `nitpicking`-only capabilities in its output (`NP-NIT-011`).
- **Zero-Ceremony Local Execution:** Every operation completes within a single invocation with no hosted service, user account, background daemon, built-in remote sync, version-control hooks, or coding-agent hooks.


## Engineering and Documentation Standards

- **Formatting:** Follow [`.editorconfig`](.editorconfig) across all files (UTF-8, LF endings, final newline; 2-space default indent, 4-space Markdown indent, tabs for Go, Make, and Git config files).
- **Self-Contained Repository Links:** Never reference, cite, or link to gitignored local-only files from committed documentation, specifications, or code.
- **Toolchain Pins and Spell Checking:** Go and quality tools are pinned in [`mise.toml`](mise.toml) and [`mise.lock`](mise.lock), the optional Lean 4 toolchain is pinned separately in `formal/lean-toolchain` for `elan` (with zero runtime or `go.mod` coupling), and intentional identifier exceptions for `typos` live in [`_typos.toml`](_typos.toml).
- **Commits:** Format commit messages with Conventional Commits (`type(scope): subject`), keeping specification changes, conformance tests, and implementation changes cleanly separated.
