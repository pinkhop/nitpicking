# Nitpicking Formal Verification (Lean 4)

This directory holds optional, machine-checked Lean 4 formalizations for high-invariant domain algorithms in Nitpicking, beginning with the `bundle-format/v1` Causal Tree CRDT. Everything here is non-normative relative to [`../specs/`](../specs/); see [`../docs/DESIGN.md`](../docs/DESIGN.md) for the full design rationale and abstraction boundary.


## Prerequisites

Install [`elan`](https://github.com/leanprover/elan) (the Lean toolchain manager). Lake reads [`lean-toolchain`](lean-toolchain) automatically and provisions the pinned Lean 4 release on first build.


## Workspace Layout

The workspace is structured to support multiple independent proof areas:

- [`lean-toolchain`](lean-toolchain) — Pinned Lean 4 toolchain version for `elan`.
- [`lakefile.toml`](lakefile.toml) — Zero-dependency Lake package configuration with `warningAsError = true`.
- [`Nitpicking.lean`](Nitpicking.lean) — Root library aggregator importing every active proof area.
- [`Nitpicking/BundleV1.lean`](Nitpicking/BundleV1.lean) and [`Nitpicking/BundleV1/`](Nitpicking/BundleV1/) — Formalization of the `bundle-format/v1` Causal Tree CRDT, starting with [`Stamp.lean`](Nitpicking/BundleV1/Stamp.lean) (`HLC` and 4-tuple operation stamp total order per `NPB1-MODEL-003`).
- Future proof areas (such as `Nitpicking/Core/`) add sibling modules under `Nitpicking/` and register themselves in [`Nitpicking.lean`](Nitpicking.lean).


## Running Verification

From the repository root, build all proof areas with:

```shell
make verify-formal
```

Or run Lake directly inside `formal/`:

```shell
cd formal && lake build
```

To force a clean rebuild and inspect `#print axioms` output across every module:

```shell
cd formal && lake clean && lake build
```


## Guardrails and Policy

- **Zero External Dependencies:** Modules depend only on Lean 4 core and `Std`. Do not add `[[require]]` entries (such as Mathlib) to [`lakefile.toml`](lakefile.toml).
- **No `sorry` and Standard Axioms Only:** Warnings are treated as errors (`warningAsError = true`), so any `sorry` fails the build. Key theorems check `#print axioms` to confirm they rely only on standard Lean axioms (`propext`, `Classical.choice`, and `Quot.sound`).
- **Total Well-Founded Definitions:** Specification functions must terminate without `partial`.
- **Local Opt-In Only:** `make verify-formal` is intentionally excluded from `make ci` and GitHub Actions, and `formal/` has zero coupling to `go.mod`, `go.sum`, or `CGO_ENABLED=0` Go builds.
