# Nitpicking Agent CLI (`np`) Specification Package

This directory holds the language-neutral, black-box specification artifacts for `np`, the lite, agent-safe JSON-only command-line interface to `nitpicking` ticket databases.


## Directory Layout

| Path | Status | Purpose |
| --- | --- | --- |
| [`SPEC.md`](./SPEC.md) | Normative | Stand-alone behavioral specification defining the `np` CLI command hierarchy, bare-invocation Markdown orientation, closed-schema RFC 8259 JSON I/O contracts, allowlisted structural repairs, and exit-code taxonomy (`NP-*`). |
| [`EXAMPLES.md`](./EXAMPLES.md) | Normative (not comprehensive) | Reading guide for the normative, non-comprehensive example catalog, defining ownership, handcrafted-test workflow, and notation conventions. |
| [`examples/`](./examples/) | Normative (not comprehensive) | Eight self-contained, implementation-neutral YAML example files tracing observable CLI scenarios directly to `NP-*` requirements in [`SPEC.md`](./SPEC.md). |


## Trust Boundary

`np` is built specifically for autonomous coding agents and automation scripts. It shares `.np/` upward workspace discovery, primary positional-argument and named-flag grammar, and overlapping command paths with `nitpicking`, while permanently withholding dangerous and privileged operations — workspace initialization, workspace reset, permanent ticket deletion, claim breaking, batch close-completed, CRDT bundle workflows, bulk import/export, and Agent Skill installation.
