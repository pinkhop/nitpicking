# Nitpicking Core (`core`) Specification Package

This directory holds the language-neutral, black-box specification artifacts for the Nitpicking (`core`) reusable CRDT-backed issue-tracking library.


## Directory Layout

| Path | Status | Purpose |
| --- | --- | --- |
| [`SPEC.md`](./SPEC.md) | Normative | Stand-alone behavioral specification defining the `core` library's public API contracts, data types, validation rules, computed readiness, local claims, diagnostics, and Causal Tree CRDT merge semantics. This file is the sole authoritative source of truth for conformance. |
| [`EXAMPLES.md`](./EXAMPLES.md) | Normative (not comprehensive) | Reading guide for the normative, non-comprehensive example catalog, defining ownership, handcrafted-test workflow, notation conventions, and a worked reading of an example. |
| [`examples/`](./examples/) | Normative (not comprehensive) | Eight self-contained, implementation-neutral YAML example files tracing observable scenarios directly to `CORE-*` requirements in [`SPEC.md`](./SPEC.md). |
| [`CRDT-GUIDE.md`](./CRDT-GUIDE.md) | Non-normative | Illustrated conceptual guide and design rationale walking through the single-parent Causal Tree CRDT, Hybrid Logical Clocks, add-wins labels and relationships, `observed_leaf_ops` on deletion, and workspace merges for readers who are not CRDT specialists. |
| [`crdt-guide/`](./crdt-guide/) | Non-normative | Pikchr diagram source files (`.pikchr`) and rendered light/dark SVG pairs (`-light.svg`, `-dark.svg`) embedded in [`CRDT-GUIDE.md`](./CRDT-GUIDE.md). |


## Why `CRDT-GUIDE.md` Lives Here

In Specification-Driven Development, `SPEC.md` is intentionally terse, formal, and self-contained so independent implementations in different languages can verify conformance without ambiguity. Because operation-based Causal Tree CRDTs introduce non-obvious mechanics — such as why `causal_parent` points to a semantic predecessor rather than the latest chronological write, or why `ticket_delete` carries `observed_leaf_ops` — [`CRDT-GUIDE.md`](./CRDT-GUIDE.md) sits beside [`SPEC.md`](./SPEC.md) as human-oriented onboarding and rationale material.

To keep [`SPEC.md`](./SPEC.md) strictly stand-alone, [`SPEC.md`](./SPEC.md) does not cite or depend on [`CRDT-GUIDE.md`](./CRDT-GUIDE.md); wherever the two ever appear to differ, [`SPEC.md`](./SPEC.md) governs.
