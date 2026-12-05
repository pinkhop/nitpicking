# Nitpicking Bundle Format (`bundle-format`)

This directory holds the language-neutral file format specifications for Nitpicking binary bundles — the opaque binary byte streams that serialize the complete Causal Tree operation set of a single-prefix Nitpicking database for cross-stack backup, restore, and merge workflows.

Each format version lives in its own versioned subdirectory (`v1/`, `v2/`, and so on) with a self-contained specification (`SPEC.md`), example-catalog reading guide (`EXAMPLES.md`), and example files (`examples/`). Separating versions by directory keeps every published wire format immutable and lets future format versions coexist alongside older ones without ambiguity.


## Format Versions

Only version `1` exists at present:

| Version | Directory | Status | Artifacts | Summary |
| --- | --- | --- | --- | --- |
| `1` | [`v1/`](./v1/) | Draft | [`SPEC.md`](./v1/SPEC.md), [`EXAMPLES.md`](./v1/EXAMPLES.md), [`examples/`](./v1/examples/) | Canonical CBOR Sequence (RFC 8742) encoding using Core Deterministic CBOR (RFC 8949), closed integer-keyed maps, and strictly ascending 4-tuple operation-stamp order. |
