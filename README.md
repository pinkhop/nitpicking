# Nitpicking

Nitpicking is a fast, local-first, daemon-free issue tracker built for solo developers and concurrent coding agents. Persistent ticket data is backed by conflict-free replicated data types (CRDTs) so independent workspaces sharing a project prefix can be backed up, restored, and merged deterministically without silent data loss, while active work claims stay strictly local to a workspace.

This repository is built using **Specification-Driven Development (SDD)**: language-neutral, black-box behavioral specifications and normative example catalogs under [`specs/`](./specs/) define the source of truth before and across independent language-stack implementations under `impl/`.


## Two CLIs: `nitpicking` and `np`

Nitpicking ships two executables that share the same `.np/` ticket databases and command hierarchy, each tailored to a distinct audience:

- **`nitpicking` — The Full, Human-Centric Application:** `nitpicking` is _the_ primary tool for human developers and operators. It is designed to grow into the complete, full-featured human CLI — encompassing workspace lifecycle, recovery, permanent deletion, CRDT bundle workflows, readable inspection views, and eventually all day-to-day ticket authoring — with output layout, styling, and terminal ergonomics tailored to humans rather than rigid machine schemas. In version `0.1.0`, `nitpicking` ships its exclusive workspace, recovery, deletion, batch close-completed, and CRDT bundle commands alongside core human-readable views, establishing the shared command hierarchy (`ready`, `ticket`, `state`, `claim`, `query`, `rel`, `workspace`, `bundle`, `version`) so the remaining authoring commands slot in cleanly over time.
- **`np` — The Lite, Agent-Safe Interface:** `np` is a focused companion CLI built specifically for autonomous coding agents and automation scripts interacting with `nitpicking` ticket databases. It adapts I/O for machines (closed-schema RFC 8259 JSON on `stdin`, `stdout`, and `stderr`, plus built-in plain-Markdown bare-invocation orientation) and removes dangerous or privileged commands — workspace initialization, workspace reset, permanent ticket deletion, claim breaking, batch close-completed, and CRDT bundle management — so agents can create, edit, claim, comment on, relate, query, and transition tickets inside a tight, non-destructive trust boundary.

| Dimension | `nitpicking` (The Full Human Tool) | `np` (Lite Agent Interface) |
| --- | --- | --- |
| Role | Primary human-centric application (growing into the complete CLI over time) | Lite, agent-safe interface to `nitpicking` ticket databases |
| Audience | Human developers, operators, and maintainers | Autonomous coding agents and automation scripts |
| Interface | Human-centric UTF-8 output (layout, ANSI/TTY styling, and ergonomics implementation-defined) | Machine-friendly closed-schema RFC 8259 JSON (`stdin`, `stdout`, `stderr`) |
| Trust Boundary | Full operator surface: init, claim inspection and breaking, permanent deletion, batch close-completed, and CRDT bundles | Non-destructive subset; dangerous and privileged commands are permanently removed |
| Command Scope (`v0.1.0`) | Workspace init, claim list/break, ticket delete, batch close-completed, CRDT bundles, and core readable views (full authoring parity planned) | Complete day-to-day agent CRUD, claims, queries, relationships, labels, comments, diagnostics, and allowlisted structural fixes |
| Specification | [`specs/nitpicking/SPEC.md`](./specs/nitpicking/SPEC.md) | [`specs/np/SPEC.md`](./specs/np/SPEC.md) |


## Core Design Principles

- **Single Uniform `ticket` Model:** Every tracked work item is a `ticket` — no built-in `issue` terminology and no built-in `epic` versus `task` distinction. Classification uses ordinary `key:value` labels (with the `np-` key prefix reserved for future built-in capabilities).
- **Bounded Hierarchy and Three Visible States:** Parent-child nesting supports up to five levels with cycle prevention on local mutation. Tickets move across `open`, `deferred`, and `closed`, with irreversible closure and behind-the-scenes tombstones for permanent deletion.
- **Leaf-Only Computed Readiness:** An `open` ticket is `ready` only when it has no existing children, no active claim, no unresolved direct or ancestor blocking dependencies, and exclusively `open` ancestors. Non-ready open tickets report all active `reasons_not_ready` conditions simultaneously.
- **Strictly Local, Non-Expiring Claims:** Any non-deleted ticket can be claimed locally with an unpredictable secret `claim_token` that gates state transitions and deletion while staying outside CRDT state, audit history, and bundles.
- **Deterministic Causal Tree CRDTs and Portable Bundles:** Every durable mutation lives in a workspace-wide single-parent Causal Tree that merges deterministically across same-prefix workspaces and serializes losslessly into the canonical version `1` binary bundle format (`bundle-format/v1`).
- **Zero-Ceremony Local Execution:** Every command runs synchronously in a single process with no background daemon, hosted service, user account, network connection, or version-control hooks.


## Repository Structure

```text
.
├── AGENTS.md                   # Coding-agent orientation and domain invariants
├── LICENSE                     # MIT License
├── README.md                   # Project overview (this file)
├── specs/                      # Authoritative, language-neutral specifications
│   ├── README.md               # Specification index and detailed nitpicking vs. np comparison
│   ├── core/                   # CRDT-backed core library contract (CORE-*) & CRDT guide
│   ├── bundle-format/          # Versioned binary CRDT bundle wire formats (v1: NPB1-*)
│   ├── nitpicking/             # Full, human-centric CLI contract (NTPK-*)
│   └── np/                     # Lite, agent-safe JSON CLI contract (NP-*)
└── impl/                       # Self-contained language/storage stacks (e.g., go-sqlite, rust-sqlite)
```

### Current Status

All four version `0.1.0` specification packages (`core`, `bundle-format/v1`, `nitpicking`, and `np`) and their normative example catalogs are authored in Draft status under [`specs/`](./specs/). Language-stack implementations under `impl/` will follow once stack design decisions are finalized. Start with [`specs/README.md`](./specs/README.md) for the complete specification index and detailed comparison between `nitpicking` and `np`, or [`specs/core/CRDT-GUIDE.md`](./specs/core/CRDT-GUIDE.md) for an illustrated walkthrough of the underlying Causal Tree CRDT.


## License

Released under the [MIT License](./LICENSE).
