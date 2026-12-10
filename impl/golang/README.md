# Nitpicking Go Implementation (`impl/golang`)

This directory holds the Go implementation of Nitpicking (`github.com/pinkhop/nitpicking/impl/golang`), structured using an API-first Ports & Adapters (Hexagonal) architecture.


## Current Scope & Status

| Component | Specification | Status | Location |
| --- | --- | --- | --- |
| `core` Library | [`specs/core/SPEC.md`](../../specs/core/SPEC.md) | Implemented | [`internal/core/`](./internal/core/), [`pkg/nitpicking/`](./pkg/nitpicking/), [`pkg/configurator/`](./pkg/configurator/), [`internal/adapters/driven/`](./internal/adapters/driven/) |
| `bundle-format/v1` Codec | [`specs/bundle-format/v1/SPEC.md`](../../specs/bundle-format/v1/SPEC.md) | Implemented | [`pkg/codecs/bundlev1/`](./pkg/codecs/bundlev1/) |
| `nitpicking` CLI | [`specs/nitpicking/SPEC.md`](../../specs/nitpicking/SPEC.md) | Implemented | [`cmd/nitpicking/`](./cmd/nitpicking/), [`internal/driving/nitpicking/`](./internal/driving/nitpicking/) |
| `np` CLI | [`specs/np/SPEC.md`](../../specs/np/SPEC.md) | Implemented | [`cmd/np/`](./cmd/np/), [`internal/driving/np/`](./internal/driving/np/) |

See [`DESIGN.md`](./DESIGN.md) for the full architecture, port contracts, persistence layout, and verification design, and [`NITPICKING_UI_DESIGN.html`](./NITPICKING_UI_DESIGN.html) for the Go `nitpicking` CLI presentation and authoring contract.


## Prerequisites

Go `1.27.5` (targeting `go 1.27.4` in [`go.mod`](./go.mod)) and all formatting, linting, spelling, and security tools are pinned in the repository root [`mise.toml`](../../mise.toml) and [`mise.lock`](../../mise.lock). Run `mise install` from the repository root to provision the exact toolchain.


## Package Layout

```text
impl/golang/
├── AGENTS.md                       # Go-specific agent guardrails and workflow
├── DESIGN.md                       # Architecture, port boundaries, and storage design
├── NITPICKING_UI_DESIGN.html       # Presentation and authoring UI contract for nitpicking
├── Makefile                        # Standard test, lint, security, and CI targets
├── go.mod                          # Module definition (go 1.27.4)
├── go.sum                          # Dependency checksums
├── cmd/
│   ├── nitpicking/                 # Full human-centric CLI binary and //go:build blackbox suite
│   └── np/                         # Agent-safe JSON-only CLI binary and //go:build blackbox suite
├── pkg/
│   ├── nitpicking/                 # Public domain value, request/result, bundle, error types, and validators
│   ├── codecs/
│   │   └── bundlev1/               # Canonical NPB1 Core Deterministic CBOR Sequence codec
│   └── configurator/               # Public Settings and dependency assembly
└── internal/
    ├── core/                       # Domain invariants, Causal Tree CRDT, readiness, claims, and driven ports
    ├── adapters/
    │   └── driven/                 # Driven adapters: bbolt, memstore, memsearch, wallclock, idgen
    └── driving/
        ├── nitpicking/             # Full human-centric CLI driving adapter (NTPK-*), render/, and forms/
        └── np/                     # Agent-safe JSON CLI driving adapter (NP-*)
```


## Common Commands

Run all commands from `impl/golang/`:

```shell
make help             # List every documented Makefile target
make build            # Compile dist/np and dist/nitpicking for the host platform
make build-linux      # Cross-compile dist/np and dist/nitpicking for Linux
make test             # Run unit and collaboration tests under -race
make test-boundaries  # Run I/O adapter boundary tests (-tags boundary)
make test-blackbox    # Run compiled binary blackbox tests (-tags blackbox)
make test-all         # Run unit, boundary, and blackbox suites
make format           # Format Go files with goimports and gofumpt
make lint             # Check formatting, go vet, staticcheck, errcheck, ineffassign, exhaustive, misspell, typos
make security         # Run gosec and govulncheck
make ci               # Run the PR gate: lint, security, test-units, and build-linux
```
