# Nitpicking Specifications (`specs/`)

This directory contains the language-neutral, black-box behavioral specifications, durable data-model and wire-format contracts, and normative example catalogs for the Nitpicking local-first issue-tracking ecosystem. Every independently implemented language stack — regardless of programming language, CLI framework, or local storage engine — conforms to the contracts published here.


## Role in Specification-Driven Development

Nitpicking is developed using Specification-Driven Development (SDD): the files under `specs/` are the authoritative source of truth for externally observable behavior, durable Causal Tree semantics, wire formats, and domain invariants, rather than post-hoc documentation written around one implementation.

Each specification separates three distinct roles:

- **Specifications (Normative):** Black-box behavioral contracts defining required observable inputs, outputs, state transitions, error categories, exit codes, and invariants through stable requirement identifiers (`NP-*` and `NPB1-*`). Each specification — the CLI specification (`cli/`, one chapter per file) and the wire-format specification (`bundle-format/v1/SPEC.md`) — stands on its own as a complete behavioral contract, with `cli/SPEC.md` holding the canonical edition metadata and chapter index for the CLI specification and its chapter 39 serving as the single `Referenced Resources` list for all chapters. Cross-implementation exactness is required for `bundle-format/v1` wire encoding, stored ticket data, deterministic reduction, and merge convergence, whereas the CLI specification sets a floor rather than a ceiling and intentionally leaves CLI surface conventions (argument-parsing habits, exact error `reason` tokens, and human presentation) flexible. Implementations must satisfy every normative requirement without silently violating or weakening the contract; changes to normative behavior start in the specifications.
- **`EXAMPLES.md` and `examples/` (Normative, Not Comprehensive):** Self-contained, implementation-neutral YAML scenarios and an accompanying reading guide. Published examples are normative, non-comprehensive illustrations of behavioral facts — clarifying gray areas and establishing baseline confidence across the specification — that implementors interpret and apply in their own implementation's terms, never literal test-harness assertions. Example catalogs are deliberately not comprehensive and are not inputs to automated test harnesses; implementations build against the full specifications and verify behavior through handcrafted tests.
- **Companion Guides (Non-normative):** Conceptual onboarding material, such as [`bundle-format/CRDT-GUIDE.md`](./bundle-format/CRDT-GUIDE.md), explaining design rationale without imposing conformance obligations. Wherever a guide and a specification ever appear to differ, the specification governs.


## Specification Map and Reading Order

| Document | Requirement Prefix | Current Version | Status | Role |
| --- | --- | --- | --- | --- |
| [`bundle-format/v1/SPEC.md`](./bundle-format/v1/SPEC.md) | `NPB1-*` | `1.0.0` (`2026-12-13`) | Approved | Canonical value forms, logical `Bundle` and `Operation` model, Causal Tree structural validity, deterministic reduction rules, and Core Deterministic CBOR Sequence (RFC 8742 / RFC 8949) wire format for version `1` bundles. |
| [`bundle-format/v1/EXAMPLES.md`](./bundle-format/v1/EXAMPLES.md) | `NPB1-*` | `1.0.0` (`2026-12-13`) | Approved | Reading guide and YAML scenarios ([`bundle-format/v1/examples/`](./bundle-format/v1/examples/)) for version `1` wire encoding, decoding, structural validity, reduction, and merge convergence. |
| [`bundle-format/CRDT-GUIDE.md`](./bundle-format/CRDT-GUIDE.md) | _(Non-normative)_ | — | — | First-principles conceptual guide to the single-parent Causal Tree CRDT, HLCs, winning-path reduction of fields, labels, and relationships, alternatives and branch dismissal, `observed_leaf_ops`, and merge convergence (diagrams in [`bundle-format/crdt-guide/`](./bundle-format/crdt-guide/)). |
| [`cli/SPEC.md`](./cli/SPEC.md) | `NP-*` | `1.0.2` (`2026-12-20`) | Approved | The CLI specification, one chapter per file: canonical edition metadata and chapter index, layered workspace state model, conformance unit and bar, lenient input parsing, hierarchy and readiness rules, local claims, HLC advancement and causal operation emission, `MergeReport` conflict classification, diagnostics, shared CLI contract, the distinct `nit` and `nitpicking` interface boundaries, and 12 command chapters covering all 45 leaf commands across `nitpicking` and `nit`. |
| [`EXAMPLES.md`](./EXAMPLES.md) | `NP-*`, `NPB1-*` | `1.0.2` (`2026-12-20`) | Approved | Reading guide and YAML scenarios ([`examples/`](./examples/)) illustrating behavioral facts for both `nitpicking` and `nit`. |

### Recommended Reading Order

1.  **For durable data model, CRDT reduction, or bundle codec work:** Start with [`bundle-format/CRDT-GUIDE.md`](./bundle-format/CRDT-GUIDE.md) (non-normative orientation), then read [`bundle-format/v1/SPEC.md`](./bundle-format/v1/SPEC.md) and [`bundle-format/v1/EXAMPLES.md`](./bundle-format/v1/EXAMPLES.md).
2.  **For CLI behavior, readiness, claims, or diagnostics:** Start from [`cli/SPEC.md`](./cli/SPEC.md) and read the shared chapters first, then consult the command chapters for individual commands and [`EXAMPLES.md`](./EXAMPLES.md) for concrete scenarios.

### How the Specifications Relate

Dependencies run strictly in one direction: the chapters indexed by [`cli/SPEC.md`](./cli/SPEC.md) together form the CLI specification and reference [`bundle-format/v1/SPEC.md`](./bundle-format/v1/SPEC.md) for canonical value forms, the logical `Bundle` and `Operation` schemas, structural validity, deterministic reduction, and version `1` wire encoding, while `bundle-format/v1` stands completely on its own with zero upward dependencies. The conformance unit for the CLI specification is a distribution providing both `nitpicking` and `nit` operating concurrently on one shared `.np/` workspace store; workspaces move between independent implementation stacks exclusively through version `1` bundles.


## Positioning `nitpicking` and `nit`

Nitpicking ships two executables whose names match their scope: **`nitpicking`** is _the_ full, human-centric application, and **`nit`** is the lite, agent-safe interface to `nitpicking` ticket databases.

| Dimension | `nitpicking` — The Full Human Tool | `nit` — Lite Agent Interface |
| --- | --- | --- |
| Role and Scope | Primary, full human-centric application exposing all 45 leaf commands and version `1` bundle workflows | Permanently lite, non-destructive interface exposing 35 leaf commands over `nitpicking` ticket databases |
| Primary Audience | Human developers, operators, and maintainers | Autonomous coding agents and automation scripts |
| Input and Output Format | Human-centric UTF-8 output on `stdout` and `stderr`, with canonical authoring flags on `ticket create`, `ticket update`, `state close`, and `comment add` (layout, styling, display order, timestamp format including relative time, optional interactive/editor authoring mechanisms, and optional destructive confirmations left to each implementation; `SHOULD NOT` require structured `stdin`) | Strictly non-interactive RFC 8259 JSON on `stdin`, `stdout`, and `stderr` (plus plain-Markdown bare orientation and `--help`) |
| Conformance Bar | Floor-not-ceiling behavioral contract and required facts to convey (command tree, flags, safety guards, fixed exit codes); presentation (layout, styling, display order, timestamp format including relative time, and optional confirmations) is implementation-defined, with canonical ticket IDs and comment IDs whenever displayed | Floor-not-ceiling JSON-only, strictly non-interactive, non-destructive contract: required documented fields, fixed error categories, and fixed exit codes (`0`–`6`); additive JSON fields and implementation-chosen error `reason` tokens are permitted |
| Privileged and Destructive Operations | Full operator surface: `ticket delete --children <delete\|detach>`, `state close-completed`, `claim break`, `workspace init`, `workspace reset`, and `bundle create` / `restore` / `merge` / `combine` / `compare` | Permanently removed (no delete, batch close-completed, claim break, init, reset, or bundle workflows) |
| Claim Mechanics | `claim list`, `claim acquire`, `claim next`, `claim release`, `claim break`, and `--claim-token` on 5 claim-gated commands | `claim list`, `claim acquire`, `claim next`, `claim release`, and `--claim-token` on 4 claim-gated commands |
| Workspace Repairs | Mandatory 3 checks plus optional compatible fixable extension checks | Strictly allowlisted to `dangling_parent`, `parent_cycle`, and `depth_exceeded` (extension checks report `fixable: false`) |
| Exit Codes | `0`–`7` (`0` success; `1`–`5` error categories; `6` `no_ready_ticket`; `7` `already_exists` on `workspace init`) | `0`–`6` (`0`–`6` identical to `nitpicking`; exit `7` unreachable) |
