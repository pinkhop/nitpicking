# Nitpicking Human-Oriented CLI (`nitpicking`) Specification Package

This directory holds the language-neutral, black-box specification artifacts for `nitpicking`, the primary full, human-centric command-line application in the Nitpicking ecosystem.


## Directory Layout

| Path | Status | Purpose |
| --- | --- | --- |
| [`SPEC.md`](./SPEC.md) | Normative | Stand-alone behavioral specification defining the `nitpicking` CLI command hierarchy, flags, environment-variable precedence, safety guards, human-readable output requirements, and exit-code taxonomy (`NTPK-*`). |
| [`EXAMPLES.md`](./EXAMPLES.md) | Normative (not comprehensive) | Reading guide for the normative, non-comprehensive example catalog, defining ownership, handcrafted-test workflow, and notation conventions. |
| [`examples/`](./examples/) | Normative (not comprehensive) | Nine self-contained, implementation-neutral YAML example files tracing observable CLI scenarios directly to `NTPK-*` requirements in [`SPEC.md`](./SPEC.md). |


## Scope in Version `0.8.0`

`nitpicking` is the complete human-facing CLI over `core` and `bundle-format/v1`, mirroring `np`'s command hierarchy wherever commands overlap. In version `0.8.0`, [`SPEC.md`](./SPEC.md) specifies all 44 leaf commands across 12 top-level entries — covering every `core` capability except direct workspace-to-workspace merging (`MergeWorkspace`): ticket creation, inspection, editing, deletion (`--children=<mode>`), history, and progress; state transitions (`close`, `defer`, `undefer`, and batch `close-completed`); local claims (`list`, `acquire`, `next`, `release`, `break`); queries, search, and tallies; relationships, labels, and comments; workspace lifecycle (`init`, `info`, `doctor`, `fix`, `reset`); portable version `1` CRDT bundle workflows (`create`, `restore`, `merge`, `combine`); and workspace-free `author` and `version` utilities.
