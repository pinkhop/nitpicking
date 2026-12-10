# Agents Guide: Go Implementation (`impl/golang`)

This guide supplements the repository-level [AGENTS.md](../../AGENTS.md) with Go-specific guardrails for `impl/golang/`. Read [DESIGN.md](DESIGN.md) before changing package boundaries, ports, or persistence, and treat [the specifications](../../specs/) as the sole source of truth for observable behavior.


## Architecture & Package Boundaries

The Go module (`github.com/pinkhop/nitpicking/impl/golang`, pinned to Go `1.27.5` in [`mise.toml`](../../mise.toml) with `go 1.27.4` in [`go.mod`](go.mod)) uses an API-first Ports & Adapters architecture (see [DESIGN.md](DESIGN.md) and [README.md](README.md)):

- **`internal/core/` Owns Domain Truth:** All domain invariants, Causal Tree CRDT mechanics, readiness evaluation, claims, diagnostics, and fixes live here. `internal/core/` defines its consumer-side driven ports (`ForStoringWorkspaces`, `ForSearchingTickets`, `ForReadingTime`, and `ForGeneratingIDs`) and must never import concrete adapters or infrastructure libraries.
- **`pkg/nitpicking/` & `pkg/codecs/bundlev1/`:** `pkg/nitpicking/` exposes caller-facing domain, bundle, request/result, and error types plus pure standard-library `CORE-TYPE-*` validators/parsers. `pkg/codecs/bundlev1/` is the standalone `bundle-format/v1` CBOR Sequence codec.
- **`pkg/configurator/` Assembles Dependencies:** `pkg/configurator/` is the single assembly point wiring `internal/core/` with concrete driven adapters from `internal/adapters/driven/` and returning the public driving-side API handle.
- **Driving Adapters Define Narrow Local Ports:** `internal/driving/np/` and `internal/driving/nitpicking/` accept minimal local driving-port interfaces strictly over `pkg/nitpicking/` rather than concrete core types. For `np`, omitting privileged methods from its local interfaces enforces its non-destructive trust boundary at compile time; for `nitpicking`, omitting `MergeWorkspace` enforces `NTPK-CLI-010` at compile time.
- **`nitpicking` Presentation & Interactive Form Seams:** The human-centric CLI under `cmd/nitpicking/` and `internal/driving/nitpicking/` isolates pure terminal/pipe rendering in `internal/driving/nitpicking/render/` and interactive `huh` forms in `internal/driving/nitpicking/forms/` (behind `AuthoringPrompter`), following [NITPICKING_UI_DESIGN.html](NITPICKING_UI_DESIGN.html). [Makefile](Makefile) builds both binaries via `APPS := np nitpicking`.


## Verification & Tooling Workflow

Run all commands from `impl/golang/` using [Makefile](Makefile) rather than bare `go test` or `go vet`:

- **Three Test Build-Tag Sets:** Tests are partitioned across `untagged` (`make test`, unit and collaboration tests under `-race`), `-tags boundary` (`make test-boundaries`, adapter I/O tests), and `-tags blackbox` (`make test-blackbox`, compiled binary blackbox tests). Use `make test-all` to run all three.
- **Full Static Analysis & Security:** `make lint` and `make security` run across every tag set in `ANALYSIS_TAG_SETS` (`untagged`, `boundary`, `blackbox`) using the `mise`-pinned tools in [../../mise.toml](../../mise.toml).
- **Pre-Commit Gate:** Run `make format` and `make ci` (lint, security, unit tests, and Linux cross-build) before considering Go changes complete.
