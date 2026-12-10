# Nitpicking Specifications (`specs/`)

This directory contains the language-neutral, black-box specifications and normative example catalogs for the Nitpicking issue-tracking ecosystem. Every independently implemented language stack — regardless of programming language, CLI framework, or local storage engine — conforms to the contracts published here.


## Role in Specification-Driven Development

Nitpicking is developed using Specification-Driven Development (SDD): the files under `specs/` are the authoritative source of truth for externally observable behavior, wire formats, and domain invariants, rather than post-hoc documentation written around one implementation.

Each specification package separates three distinct roles:

- **`SPEC.md` (Normative):** A stand-alone, black-box behavioral or wire-format contract defining observable inputs, outputs, state transitions, error categories, ordering, and invariants through stable, category-prefixed requirement identifiers (`CORE-*`, `NPB1-*`, `NTPK-*`, and `NP-*`). Implementations must satisfy every normative requirement without silently inventing, relaxing, or altering externally visible behavior; contract changes start in `SPEC.md`.
- **`EXAMPLES.md` and `examples/` (Normative, Not Comprehensive):** Self-contained, implementation-neutral YAML scenarios and an accompanying reading guide. Every published example binds the expected observable behavior for its scenario, pinning down gray areas and establishing baseline confidence across the specification. Example catalogs are deliberately not comprehensive and are not inputs to automated test harnesses; implementations build against the full `SPEC.md` and verify behavior through handcrafted tests.
- **Companion Guides (Non-normative):** Optional onboarding material, such as [`core/CRDT-GUIDE.md`](./core/CRDT-GUIDE.md), that explains design rationale without imposing conformance obligations. Wherever a guide and a `SPEC.md` ever appear to differ, `SPEC.md` governs.


## Specification Packages

Four specification packages compose the Nitpicking architecture — two foundational contracts (`core` and `bundle-format`) and two driving CLI contracts (`nitpicking` and `np`) built atop them:

| Package | Requirement Prefix | Current Version | Status | Entry Points | Role |
| --- | --- | --- | --- | --- | --- |
| [`core/`](./core/) | `CORE-*` | `0.8.0` (`2026-12-08`) | Draft | [`README.md`](./core/README.md), [`SPEC.md`](./core/SPEC.md), [`EXAMPLES.md`](./core/EXAMPLES.md), [`CRDT-GUIDE.md`](./core/CRDT-GUIDE.md) | Reusable, format-agnostic CRDT-backed issue-tracking library defining workspace lifecycle, ticket CRUD, bounded hierarchy, computed readiness, local-only claims, queries, diagnostics, fixes, and Causal Tree merge semantics. |
| [`bundle-format/`](./bundle-format/) | `NPB1-*` | `0.8.0` (`2026-12-08`) | Draft | [`README.md`](./bundle-format/README.md), [`v1/SPEC.md`](./bundle-format/v1/SPEC.md), [`v1/EXAMPLES.md`](./bundle-format/v1/EXAMPLES.md) | Immutable, versioned binary wire formats for portable full-database CRDT bundles. Version `1` encodes a canonical Core Deterministic CBOR Sequence (RFC 8742 / RFC 8949) with integer-keyed closed maps and strictly ascending operation-stamp order. |
| [`nitpicking/`](./nitpicking/) | `NTPK-*` | `0.8.0` (`2026-12-08`) | Draft | [`README.md`](./nitpicking/README.md), [`SPEC.md`](./nitpicking/SPEC.md), [`EXAMPLES.md`](./nitpicking/EXAMPLES.md), [`examples/`](./nitpicking/examples/) | Primary full, human-centric CLI over `core` and `bundle-format/v1` covering every `core` capability except direct workspace-to-workspace merging (`MergeWorkspace`) — full ticket authoring, state transitions, claims, queries, relationships, labels, comments, workspace init/info/doctor/fix/reset, deletion, batch close-completed, and CRDT bundle workflows. |
| [`np/`](./np/) | `NP-*` | `0.8.0` (`2026-12-08`) | Draft | [`README.md`](./np/README.md), [`SPEC.md`](./np/SPEC.md), [`EXAMPLES.md`](./np/EXAMPLES.md), [`examples/`](./np/examples/) | Lite, agent-safe, JSON-only CLI over `core` for autonomous coding agents and scripts interacting with `nitpicking` ticket databases — providing day-to-day authoring, state transitions, claims, relationships, labels, comments, queries, diagnostics, and allowlisted structural fixes while permanently removing dangerous and privileged operations. |

### How the Packages Layer Together

- **`core/` owns domain truth.** Every uniform `ticket`, three-state lifecycle (`open`, `deferred`, `closed`), leaf-only readiness rule, local non-expiring claim, and single-parent Causal Tree reduction rule lives once in [`core/SPEC.md`](./core/SPEC.md). Live `.np/` storage layouts remain private to each implementation stack.
- **`bundle-format/` owns portable binary interchange.** When a database leaves a live `.np/` workspace for backup, transfer, restoration, or cross-stack merging, [`bundle-format/v1/SPEC.md`](./bundle-format/v1/SPEC.md) defines the exact canonical byte stream so any conformant implementation can read bundles written by any other stack without losing tombstones or causal metadata.
- **`nitpicking/` and `np/` are separate driving adapters.** Both CLIs delegate domain logic to `core`, share `.np/` upward workspace discovery and the same command hierarchy where commands overlap, share primary positional-argument plus named-flag conventions across overlapping commands, and honor shared environment variables (`NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR`), while serving deliberately distinct audiences and trust boundaries.


## Positioning `nitpicking` and `np`

Nitpicking ships two executables whose names match their scope: **`nitpicking`** is _the_ full, human-centric application, and **`np`** is the lite, agent-safe interface to `nitpicking` ticket databases.

- **`nitpicking` (The Full, Human-Centric Application):** `nitpicking` is the primary tool for human developers and operators, exposing the complete human CLI over `core` and `bundle-format/v1` (every `core` capability except direct workspace-to-workspace merging) — encompassing workspace lifecycle, diagnostics, repairs, reset, permanent deletion, CRDT bundle management, human-readable views, and all day-to-day ticket authoring — all shaped around human readability, input freedom, and terminal ergonomics rather than rigid machine schemas. Its command hierarchy (`ready`, `ticket`, `state`, `claim`, `query`, `rel`, `label`, `comment`, `workspace`, `bundle`, `author`, `version`) aligns with `np` wherever commands overlap so muscle memory transfers seamlessly.
- **`np` (The Lite, Agent-Safe Interface):** `np` is a focused companion CLI built specifically for autonomous coding agents and scripts to interact with `nitpicking` ticket databases. Its I/O is machine-friendly (closed-schema RFC 8259 JSON on `stdin`, `stdout`, and `stderr`, plus built-in plain-Markdown bare-invocation orientation), and dangerous or privileged commands — workspace initialization, workspace reset, permanent ticket deletion, claim breaking, batch close-completed, and CRDT bundle operations — are permanently removed so autonomous agents operate inside a safe, auditable, non-destructive trust boundary.

| Dimension | `nitpicking` — The Full Human Tool ([`specs/nitpicking/SPEC.md`](./nitpicking/SPEC.md)) | `np` — Lite Agent Interface ([`specs/np/SPEC.md`](./np/SPEC.md)) |
| --- | --- | --- |
| Role and Scope | Primary, full human-centric application covering all `core` capabilities (except `MergeWorkspace`) and `bundle-format/v1` workflows | Permanently lite, non-destructive interface for autonomous agents working with `nitpicking` ticket databases |
| Primary Audience | Human developers, operators, and maintainers | Autonomous coding agents and automation scripts |
| Input and Output Format | Human-centric UTF-8 output on `stdout` and `stderr` (layout, ANSI/TTY styling, boolean glyphs, displayed timestamp format, authoring input mechanics, and optional interactive views or confirmations left to each implementation; SHOULD NOT require structured content piped on `stdin`) | Machine-friendly RFC 8259 JSON on `stdin`, `stdout`, and `stderr` (plus plain-Markdown bare orientation and `--help`) |
| Conformance Bar | Behavioral floor and required information content (command tree, operational flags, safety guards, exit codes, delegation, exact domain tokens, and deterministic ordering; visual presentation and rich-content input mechanics unconstrained) | Closed JSON schemas, exact field sets, and structured JSON error envelopes |
| Execution Model | Single-process, local-only, synchronous, primary positional argument + named flags (interactive authoring and destructive confirmations optional per implementation) | Single-process, local-only, synchronous, strictly non-interactive, primary positional argument + named flags |
| Privileged and Destructive Operations | Full operator surface: `workspace init`, `workspace reset`, `claim list` / `claim break`, `ticket delete --children=<mode>`, `state close-completed`, and `bundle create` / `restore` / `merge` / `combine` | Permanently removed (no init, delete, claim breaking, batch close-completed, or bundle workflows) |
| Ticket Authoring and Updates | Full authoring (`ticket create` / `update`, `comment add`, `state close` / `defer` / `undefer`, `label *`, `rel *`) with implementation-defined content input | Create, update, comment, label, propagate labels, manage relationships, and transition state (`close`, `defer`, `undefer`) |
| Claim Mechanics | List active claims (omitting tokens), acquire by ID or atomic `claim next` (displaying one-time `claim_token`), release with token, force-release stuck claims via `claim break` without a token, and honor `--claim-token` on all five claim-gated commands | Acquire by ID or atomic `claim next` (returning secret `claim_token`), release with token, and claim-gated transitions |
| Read Views and Diagnostics | Full human-readable query, search, relationship graph/summary/tree, history, progress, `workspace info`, `workspace doctor`, and `workspace fix` | Full query, search, relationship graph/summary, history, progress, `workspace info`, `workspace doctor`, and allowlisted `workspace fix` |
| Exit Codes | `0`–`7` (`0`–`6` identical to `np`, including `6` `no_ready_ticket` on `claim next`; `7` `already_exists` on `workspace init` and `bundle create`/`combine`) | `0`–`6` (`0` success; `1`–`5` `core` error categories; `6` `no_ready_ticket` for idle `claim next`) |

### When to Use Each CLI

- **Use `nitpicking`** for all human-facing work: initializing, inspecting, diagnosing, repairing, or resetting `.np/` workspaces; creating, editing, commenting on, labeling, relating, searching, and transitioning tickets; managing local claims (including breaking stuck claims); permanently deleting tickets with explicit child handling; batch-closing completed parent tickets; and creating, restoring, merging, or combining portable version `1` CRDT bundles.
- **Use `np`** for autonomous coding agents and automation scripts picking up ready work, creating or editing tickets, adding comments or labels, wiring dependencies, transitioning ticket states, searching history or comments, or applying allowlisted structural repairs (`dangling_parent`, `parent_cycle`, `depth_exceeded`).
