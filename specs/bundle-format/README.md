# Nitpicking Operation Model and Bundle Format (`bundle-format`)

This directory holds the language-neutral specifications for Nitpicking's durable operation model, Causal Tree reduction rules, and binary bundle wire formats — the opaque binary byte streams that serialize the complete Causal Tree operation set of a single-prefix Nitpicking database for cross-stack backup, restore, and merge workflows.

Each format version lives in its own versioned subdirectory (`v1/`, `v2/`, and so on) with a self-contained specification (`SPEC.md`), example-catalog reading guide (`EXAMPLES.md`), and example files (`examples/`). Separating versions by directory keeps every published wire format immutable and lets future format versions coexist alongside older ones without ambiguity.


## Format Versions

Only version `1` exists at present:

| Format Version | Directory | Spec Version | Status | Artifacts | Summary |
| --- | --- | --- | --- | --- | --- |
| `1` | [`v1/`](./v1/) | `1.0.0` | Approved | [`SPEC.md`](./v1/SPEC.md), [`EXAMPLES.md`](./v1/EXAMPLES.md), [`examples/`](./v1/examples/) | Canonical value forms, logical operation model, Causal Tree validity and reduction rules, and CBOR Sequence (RFC 8742) wire encoding using Core Deterministic Encoding (RFC 8949) with closed integer-keyed maps and strictly ascending 4-tuple operation-stamp order. |


## Companion Guide (Non-Normative)

- [`CRDT-GUIDE.md`](./CRDT-GUIDE.md) — First-principles conceptual guide to the single-parent Causal Tree CRDT, Hybrid Logical Clocks, winning-path reduction of fields, labels, and relationships, alternatives and branch dismissal, `observed_leaf_ops`, and merge convergence (diagrams in [`crdt-guide/`](./crdt-guide/)).
