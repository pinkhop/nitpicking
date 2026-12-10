# Nitpicking Implementations (`impl/`)

This directory contains self-contained, language-specific implementation stacks of the Nitpicking issue-tracking ecosystem. Each subdirectory under `impl/` is an independent build root that implements and verifies conformance against the language-neutral contracts under [`specs/`](../specs/).


## Stack Layout & Standards

- **Independent Build Roots:** Each stack manages its own dependencies, build configuration, test suites, and internal architecture while sharing repository-level tool pins in [`mise.toml`](../mise.toml) where appropriate.
- **Authoritative Specifications:** Every stack must conform to the black-box behavioral and wire-format contracts in [`specs/`](../specs/). Whenever an implementation detail diverges from a normative requirement, the specification governs.
- **Verification Expectations:** Each stack maintains unit, collaboration, and boundary tests alongside handcrafted conformance verification against the specifications and normative example catalogs in [`specs/`](../specs/).


## Available Stacks

| Stack | Directory | Target Runtime | Current Scope | Status | Entry Points |
| --- | --- | --- | --- | --- | --- |
| Go + bbolt / In-Memory | [`golang/`](./golang/) | Go `1.27.5` (`go.mod` `1.27.4`) | `core` library, `bundle-format/v1` codec, `np` CLI, and `nitpicking` CLI | Implemented (`v0.8.0`) | [`README.md`](./golang/README.md), [`DESIGN.md`](./golang/DESIGN.md), [`Makefile`](./golang/Makefile) |
