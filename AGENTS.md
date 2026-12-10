# Agents Guide: Nitpicking

This document orients AI coding agents working in the Nitpicking repository. It defines the repository structure, the Specification-Driven Development (SDD) workflow, and the domain invariants that govern every specification and implementation.


## Project Overview

Nitpicking is a fast, local-first, daemon-free issue-tracking ecosystem built for solo developers and multiple concurrent coding agents across platforms (such as Antigravity, Claude Code, and Codex). It comprises a reusable CRDT-backed core library (`core`), an immutable binary bundle wire format (`bundle-format/v1`), the primary full, human-centric command-line application (`nitpicking`), and a lite, agent-safe JSON-only command-line interface (`np`) for autonomous coding agents and scripts interacting with `nitpicking` ticket databases. Persistent ticket data is backed by conflict-free replicated data types (CRDTs) so same-prefix databases can be merged deterministically, while active work claims stay strictly local to a workspace.

This repository is developed using Specification-Driven Development: black-box behavioral specifications and implementation-neutral example catalogs under `specs/` are the authoritative source of truth, and implementations under `impl/` conform to them.


## Repository Layout

The repository separates language-neutral component contracts from language-specific implementation stacks:

```text
.
├── .editorconfig               # Cross-editor formatting rules
├── AGENTS.md                   # Agent orientation and repository guardrails
├── LICENSE                     # Project license
├── README.md                   # Project overview and nitpicking vs. np positioning
├── mise.lock                   # Reproducible mise tool lockfile
├── mise.toml                   # Monorepo toolchain and Go analyzer pins
├── specs/                      # Language-neutral contracts (source of truth)
│   ├── README.md               # Specification index and nitpicking vs. np comparison
│   ├── core/                   # Reusable CRDT-backed core library contract (CORE-*)
│   │   ├── README.md
│   │   ├── SPEC.md
│   │   ├── EXAMPLES.md
│   │   ├── CRDT-GUIDE.md
│   │   ├── crdt-guide/         # Pikchr sources and rendered light/dark SVGs
│   │   └── examples/
│   ├── bundle-format/          # Versioned binary wire formats for CRDT bundles
│   │   ├── README.md
│   │   └── v1/                 # Version 1 CBOR Sequence format (NPB1-*)
│   │       ├── SPEC.md
│   │       ├── EXAMPLES.md
│   │       └── examples/
│   ├── nitpicking/             # Primary full, human-centric CLI contract (NTPK-*)
│   │   ├── README.md
│   │   ├── SPEC.md
│   │   ├── EXAMPLES.md
│   │   └── examples/
│   └── np/                     # Lite, agent-safe JSON-only CLI contract (NP-*)
│       ├── README.md
│       ├── SPEC.md
│       ├── EXAMPLES.md
│       └── examples/
└── impl/                       # Self-contained language/storage stacks
    ├── README.md               # Implementation index and conformance expectations
    └── golang/                 # Go + bbolt / In-Memory stack (core, bundlev1, np, nitpicking)
        ├── AGENTS.md
        ├── README.md
        ├── DESIGN.md
        ├── NITPICKING_UI_DESIGN.html
        ├── Makefile
        ├── go.mod
        ├── cmd/                # CLI entry points (np and nitpicking)
        ├── pkg/                # Public domain types, bundlev1 codec, and configurator
        └── internal/           # Core domain logic, driven adapters, and CLI driving adapters
```

All four version `0.8.0` specification packages (`core`, `bundle-format/v1`, `nitpicking`, and `np`) are authored in Draft status under `specs/`. Under `impl/golang/`, all four components — `core`, `bundle-format/v1`, the `np` CLI, and the `nitpicking` CLI — are implemented and tested across unit, collaboration, boundary, and compiled binary blackbox suites. Future executables (such as a local web UI or external-tracker bridges) and additional language stacks follow the same `specs/<component>/` and `impl/<stack>/` layout.


## Specification-Driven Development Workflow

1.  **Authoritative Specifications:** Treat `specs/<component>/SPEC.md` and its accompanying `EXAMPLES.md` and `examples/` catalog as the single source of truth for observable behavior. Never silently invent, alter, or relax externally visible behavior in implementation code; update the relevant specification and examples first.
2.  **Stand-Alone, Black-Box Contracts:** Each `SPEC.md` must stand on its own as an implementation-neutral behavioral contract. Describe observable inputs, outputs, state transitions, error contracts, and invariants — not internal types, language idioms, or private storage schemas unless externally observable.
3.  **Component Boundaries:**
    - `specs/core/` owns format-agnostic domain behavior and invariants: persistent CRDT ticket storage, composable ticket CRUD and query primitives, deterministic same-prefix database merging, CRDT-fidelity replica snapshot/restore (preserving tombstones and causal metadata while excluding local claims), computed readiness, local-only claim mechanics (including library-level claim breaking), and diagnostics.
    - `specs/bundle-format/` owns versioned, immutable binary wire formats for portable full-database CRDT bundles exchanged across workspaces and across independent implementation stacks (`v1/` uses canonical Core Deterministic CBOR Sequences).
    - `specs/nitpicking/` owns _the_ primary full, human-centric CLI built atop `core` and `bundle-format/v1`, covering all 44 leaf commands across every `core` capability except direct workspace-to-workspace merging (`MergeWorkspace`) while sharing the command hierarchy with `np` wherever commands overlap: full ticket authoring, state transitions, claims (including `claim list` and `claim break`), queries, relationships, labels, comments, workspace lifecycle (`init`, `info`, `doctor`, `fix`, `reset`), permanent ticket deletion (`--children=<mode>` guards), batch closing of completed parents (`state close-completed`), portable CRDT bundle creation/restoration/merging/combining, and workspace-free `author` and `version` utilities — intentionally leaving visual presentation, styling, rich-content authoring input mechanics, and optional destructive-operation confirmation prompts to each implementation.
    - `specs/np/` owns the lite, agent-safe JSON-only CLI built atop `core` for autonomous coding agents and scripts interacting with `nitpicking` ticket databases: day-to-day ticket authoring, state transitions, dependencies, labels, comments, queries, claims, read-only diagnostics, allowlisted structural fixes, built-in bare-invocation Markdown orientation, closed JSON I/O contracts, and exit codes — permanently excluding dangerous and privileged operations (workspace initialization, workspace reset, permanent ticket deletion, claim breaking, batch close-completed, CRDT bundle backup/restore/merge/combine, bulk import/export, and Agent Skill installation).
4.  **Conformance Verification:** Every stack under `impl/<stack>/` must maintain unit, collaboration, boundary, and (where applicable) blackbox tests alongside handcrafted conformance verification against the `SPEC.md` contracts and normative example catalogs in `specs/`.


## Non-Negotiable Domain Invariants

Do not reintroduce deprecated concepts or violate these product boundaries:

- **Single Entity (`ticket`):** Every tracked work item is a uniform `ticket`. There is no built-in `issue` terminology and no built-in `task` versus `epic` role distinction. Users classify tickets with ordinary `key:value` labels, where the `np-` label key prefix is reserved for future built-in capabilities and all other keys carry zero special system handling.
- **Bounded Hierarchy:** Parent-child nesting supports up to five levels with cycle prevention on mutation.
- **Three User-Visible States (`open`, `deferred`, `closed`):**
    - Closure is irreversible; follow-up work creates a new ticket optionally linked via an informational reference.
    - Deletion is not a user-visible state — deleted tickets cannot be listed, viewed, restored, claimed, or interacted with, while internal audit records and CRDT tombstones remain strictly behind the scenes.
    - Ticket states are independent by default (no cross-ticket state invariants that would conflict with CRDT merges), with uniform opt-in cascading of a state transition `S` → `T` to descendants currently in state `S`.
- **Leaf-Only Computed Readiness:** An `open` ticket is `ready` only when it has no existing children, has no active claim, has no unresolved blocking dependencies (direct or inherited through open ancestors), and has exclusively `open` ancestors. Non-ready open tickets expose all active `reasons_not_ready` conditions simultaneously rather than masking them behind precedence rules.
- **Local, Non-Expiring, Protected Claims:** Any ticket (`open`, `deferred`, or `closed`) may be claimed. Claims do not expire automatically, stay outside CRDT state, audit history, and merges, and are redacted from all read-only responses. Holding a claim removes an `open` ticket from `ready` and gates state transitions and deletion; editing fields, labels, parent links, comments, and relationships never requires a claim. Claim breaking is supported in `core` and exposed to humans via `nitpicking`, while permanently excluded from the agent-safe `np` CLI.
- **Distinct CLI Trust Boundaries:** `nitpicking` is the full, human-centric CLI with implementation-defined presentation and full operator capabilities; `np` is the lite, agent-safe JSON-only interface that intentionally omits human pretty-printed tables, interactive forms, and dangerous or privileged administrative commands.
- **Zero-Ceremony Local Execution:** Every operation completes within a single invocation with no hosted service, user account, background daemon, built-in remote sync, or version-control hooks.


## Engineering and Documentation Standards

- **Formatting:** Follow [`.editorconfig`](.editorconfig) across all files (UTF-8, LF endings, final newline; 2-space default indent, 4-space Markdown indent, tabs for Go, Make, and Git config files).
- **Self-Contained Repository Links:** Never reference, cite, or link to gitignored local-only files from committed documentation, specifications, or code.
- **Toolchain & Quality Checks:** Go `1.27.5` (targeting `go 1.27.4` in `impl/golang/go.mod`) and repository analysis tools are pinned in [`mise.toml`](mise.toml) and [`mise.lock`](mise.lock). When working in `impl/golang/`, run checks from `impl/golang/` via [`Makefile`](impl/golang/Makefile) (`make test-all`, `make lint`, `make security`, and `make ci`).
- **Commits:** Format commit messages with Conventional Commits (`type(scope): subject`), keeping specification changes, conformance tests, and implementation changes cleanly separated.
