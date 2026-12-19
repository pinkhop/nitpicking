# Nitpicking Formal Verification (Lean 4)

This directory holds optional, machine-checked Lean 4 formalizations for high-invariant domain algorithms in Nitpicking, beginning with the `bundle-format/v1` Causal Tree CRDT. Everything here is non-normative relative to [`../specs/`](../specs/); see [`THEOREMS.md`](THEOREMS.md) for the complete theorem catalog and guide to reading verification output, and [`../docs/DESIGN.md`](../docs/DESIGN.md) for the architectural rationale and abstraction boundary.


## Prerequisites

Install [`elan`](https://github.com/leanprover/elan) (the Lean toolchain manager). Lake reads [`lean-toolchain`](lean-toolchain) automatically and provisions the pinned Lean 4 release on first build.


## Workspace Layout

The workspace is structured to support multiple independent proof areas:

- [`lean-toolchain`](lean-toolchain) — Pinned Lean 4 toolchain version for `elan`.
- [`lakefile.toml`](lakefile.toml) — Zero-dependency Lake package configuration with `warningAsError = true` and the `crdt-oracle` executable target.
- [`THEOREMS.md`](THEOREMS.md) — Detailed guide explaining how to read verification output, what Lean 4's axioms mean, every proven theorem and witness across `formal/`, and the Go differential-oracle harness.
- [`scripts/verify-formal.sh`](scripts/verify-formal.sh) and [`scripts/theorem-descriptions.tsv`](scripts/theorem-descriptions.tsv) — Wrapper invoked by `make verify-formal` that formats `lake build` output with plain-English theorem summaries and enforces standard Lean 4 axioms only.
- [`Nitpicking.lean`](Nitpicking.lean) — Root library aggregator importing every active proof area.
- [`Nitpicking/BundleV1.lean`](Nitpicking/BundleV1.lean) and [`Nitpicking/BundleV1/`](Nitpicking/BundleV1/) — Complete `bundle-format/v1` Causal Tree CRDT formalization across seven library modules (`Stamp.lean`, `Slot.lean`, `Validation.lean`, `Reduce.lean`, `Convergence.lean`, `CommentDivergence.lean`, and `Differential.lean`) plus the standalone executable wrapper [`OracleMain.lean`](Nitpicking/BundleV1/OracleMain.lean) for `crdt-oracle`.
- Future proof areas (such as `Nitpicking/Core/`) add sibling modules under `Nitpicking/` and register themselves in [`Nitpicking.lean`](Nitpicking.lean).


## Running Verification

From the repository root, build all proof areas with human-readable summaries and automated standard-axiom enforcement:

```shell
make verify-formal
```

Build the native Lean differential oracle (`crdt-oracle`) and cross-check Go's `internal/crdt` engine against the proven Lean model:

```shell
make verify-formal-diff
```

You can also invoke Lake directly inside `formal/` (for example, to see raw compiler diagnostics or force a clean rebuild):

```shell
cd formal && lake build
cd formal && lake clean && lake build
```

For a walkthrough of `Built` versus `Replayed` output, `#print axioms` lines, standard versus forbidden axioms, and every proven theorem, read [`THEOREMS.md`](THEOREMS.md).


## Guardrails and Policy

- **Zero External Dependencies:** Modules depend only on Lean 4 core and `Std`. Do not add `[[require]]` entries (such as Mathlib) to [`lakefile.toml`](lakefile.toml).
- **No `sorry` and Standard Axioms Only:** Warnings are treated as errors (`warningAsError = true`), so any `sorry` or compiler warning fails `lake build`. Key theorems run `#print axioms`, and `make verify-formal` exits non-zero if any theorem depends on an axiom outside `{propext, Classical.choice, Quot.sound}`.
- **Total Well-Founded Definitions:** Specification functions must terminate without `partial`.
- **Local Opt-In Only:** `make verify-formal` and `make verify-formal-diff` are intentionally excluded from `make ci` and GitHub Actions, and `formal/` has zero coupling to `go.mod`, `go.sum`, or `CGO_ENABLED=0` Go builds.
