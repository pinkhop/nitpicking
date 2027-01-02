# Nitpicking

**Local-first, daemon-free issue tracking built for solo developers and concurrent coding agents.**

Nitpicking keeps your project's backlog right alongside your code in a local `.np/` directory — with no hosted service, no user accounts, no background daemon, and no Git or coding-agent hooks. Every command runs synchronously in a single process, computes which leaf tickets are actually ready to work on, protects active work with local claims, and stores durable ticket history as a Causal Tree CRDT so independent workspaces with the same project prefix can be captured into portable bundles and merged deterministically.


## Why Nitpicking

Most issue trackers assume either a centralized web service or a handful of ad-hoc Markdown files. Hosted trackers add network latency, browser context switching, and authentication friction when you are working locally with coding agents. Plain Markdown checklists break down once work has dependencies, hierarchies, or multiple agents trying to pick up tasks concurrently without stepping on each other.

Nitpicking is useful when you want structured, dependency-aware work tracking that stays fast and local:

- **Zero-Ceremony Local Workflow:** Initialize a `.np/` workspace in any directory with a permanent project prefix (such as `APP`). Every command finishes synchronously in one process — nothing runs in the background, and nothing dials home.
- **Automatic Leaf-Only Readiness:** Break large efforts into nested tickets up to five levels deep and wire `blocked_by` relationships between them. Nitpicking computes which `open` leaf tickets are actually `ready` — excluding parent tickets, claimed tickets, tickets with unresolved direct or inherited blockers, tickets under `deferred` or `closed` ancestors, and tickets with structural hierarchy anomalies.
- **Collision-Free Local Claims:** Claiming a ticket issues a secret `claim_token` that stays strictly local to your workspace. Active claims remove a ticket from the ready queue and guard state transitions and deletion, so concurrent sessions do not duplicate work or close each other's tickets.
- **Deterministic CRDT Merges and Portable Bundles:** Durable ticket history is backed by a single-parent Causal Tree CRDT. Export a workspace to a canonical binary bundle (`bundle-format/v1`) to back it up, restore it elsewhere, or merge same-prefix workspaces across machines without silent data loss.

### Meet `nitpicking` and `nit`

Nitpicking ships two command-line executables sharing one `.np/` workspace format, each tailored to a distinct audience and trust boundary:

- **`nitpicking` — The Full Human Application:** `nitpicking` is the primary tool for developers and operators. It exposes all 45 specified leaf commands and the additional `workspace upgrade` command, across the complete workspace lifecycle (`init`, `info`, `doctor`, `fix`, `upgrade`, `reset`), ticket authoring via canonical flags and inline `--interactive` terminal forms, state transitions, local claim management (including breaking stuck claims), permanent deletion with `--children <delete|detach>` guards, batch closing of completed parents, queries, relationships, labels, comments, and portable CRDT bundle workflows — all with terminal-friendly human output.
- **`nit` — The Lite Agent Interface:** `nit` is a focused, strictly non-interactive, JSON-only companion CLI built for autonomous coding agents and scripts working in the same `.np/` workspace. It shares the command hierarchy with `nitpicking` across 35 non-destructive leaf commands (including `claim list`, `claim acquire`, `claim next`, and `claim release`), reads structured payloads from `stdin`, emits RFC 8259 JSON on `stdout` and `stderr` (guaranteeing documented required fields, fixed error categories, and exit codes `0`–`6` while permitting additive fields and implementation-chosen error `reason` tokens), prints built-in Markdown orientation when invoked bare, and permanently removes destructive or privileged administrative operations (workspace init/upgrade/reset, permanent deletion, claim breaking, batch close-completed, and bundle workflows).

| Dimension | `nitpicking` (Full Human Tool) | `nit` (Lite Agent Interface) |
| --- | --- | --- |
| Audience | Human developers, operators, and maintainers | Autonomous coding agents and automation scripts |
| Interface | Human-readable UTF-8 terminal output (styled with lipgloss and GFM Markdown rendering) with canonical authoring flags and inline `--interactive` terminal forms | Strictly non-interactive, floor-not-ceiling RFC 8259 JSON (`stdin`, `stdout`, `stderr`) plus bare-invocation Markdown orientation |
| Trust Boundary | Full operator surface: `workspace init` / `upgrade` / `reset`, `claim break`, `ticket delete --children <delete\|detach>`, `state close-completed`, `workspace fix search_index` / `local_claims`, and `bundle` workflows | Non-destructive day-to-day subset (including `claim list`); privileged and destructive commands are permanently omitted |
| Specification | [`specs/cli/SPEC.md`](./specs/cli/SPEC.md) | [`specs/cli/SPEC.md`](./specs/cli/SPEC.md) |


## Building from Source

Both `nitpicking` and `nit` are implemented in pure Go (`CGO_ENABLED=0`) in a single module at the repository root. Tool versions (Go `1.27.5` and all linters/scanners) are pinned in [`mise.toml`](./mise.toml) and [`mise.lock`](./mise.lock).

```shell
# Install pinned Go and quality tools (optional if Go 1.27.5 is already installed)
mise install

# Build both static binaries into dist/nitpicking and dist/nit
make build

# Run unit, boundary, and compiled-binary blackbox test suites
make test-all

# Run the full pull-request gate (lint, security, all tests, Linux cross-build)
make ci
```

Run `make help` to list every build, format, lint, security, and test target.

### Optional Formal Verification (Lean 4)

Contributors with [`elan`](https://github.com/leanprover/elan) installed can optionally run the machine-checked Lean 4 proofs for the `bundle-format/v1` Causal Tree CRDT and cross-check Go's `internal/crdt` engine against the compiled Lean differential oracle:

```shell
# Build and verify all Lean 4 proofs with plain-English theorem summaries and standard-axiom checks
make verify-formal

# Compile the native Lean crdt-oracle and cross-check Go's internal/crdt validation and reduction
make verify-formal-diff
```

Both targets are strictly local and opt-in (excluded from `make ci` and GitHub Actions, with zero Go runtime or `go.mod` coupling). See [`formal/THEOREMS.md`](./formal/THEOREMS.md) for a guide to reading verification output and the complete catalog of proven theorems, or [`formal/README.md`](./formal/README.md) for workspace setup.


## Quick Start with `nitpicking`

The walkthrough below demonstrates the `v1.4.0` CLI workflow — creating a workspace, tracking two dependent tickets, claiming the unblocked ticket, recording a progress comment, and closing it. Set `NP_AUTHOR` once (or pass `--author` on each mutating command) to identify who is making changes.

```shell
export NP_AUTHOR="alex"

# 1. Create a new .np/ workspace with the permanent project prefix APP
nitpicking workspace init APP

# 2. Add the first ticket (note the printed 6-char ticket ID, e.g. APP-a1b2c3)
nitpicking ticket create \
  --title "Set up database schema" \
  --priority P1

# 3. Add a second ticket (e.g. APP-d3e4f5) and mark it blocked by the first
nitpicking ticket create \
  --title "Add user profile endpoint" \
  --priority P2

nitpicking rel add \
  --source APP-d3e4f5 \
  --type blocked_by \
  --target APP-a1b2c3

# 4. List ready tickets — only APP-a1b2c3 appears because APP-d3e4f5 is blocked
nitpicking ready

# 5. Claim APP-a1b2c3 (save the one-time claim_token printed to stdout)
nitpicking claim acquire APP-a1b2c3

# 6. Add a comment while working on the ticket
nitpicking comment add APP-a1b2c3 \
  --body "Created initial migration and verified rollback."

# 7. Close the ticket using its claim token; APP-d3e4f5 automatically becomes ready
nitpicking state close APP-a1b2c3 \
  --claim-token "<claim_token>" \
  --reason "Schema migration merged and tested."
```

Run `nitpicking ready` again and `APP-d3e4f5` now appears at the top of the ready queue. The canonical authoring flags above (`--title`, `--priority`, `--body`, `--reason`, and so on) work across every conformant `nitpicking` implementation; this Go implementation also provides inline `--interactive` terminal forms (with `ctrl+e` external-editor support in multiline fields) on `ticket create`, `ticket update`, `comment add`, and `state close`, pre-populated with any authoring flags already supplied.

### Upgrading an Older Workspace

A workspace created by an older version of Nitpicking can have an older storage schema. Almost every command that opens such a workspace fails without changing it:

```text
error[storage_error]: workspace schema version 1 requires upgrade to version 2
  Exit code: 1
  Hint: Run nitpicking workspace upgrade to upgrade this workspace to the current schema.
```

To upgrade it, run this command from the project directory in an interactive terminal, and type the confirmation code that it shows:

```shell
nitpicking workspace upgrade
```

The upgrade keeps all tickets and their history, but breaks every active claim, so agents that held one must claim their tickets again. An older `nitpicking` or `nit` cannot open the upgraded workspace, so update both executables everywhere you use it.


## Working with Coding Agents Using `nit`

Because `nit` is self-documenting, an AI coding agent does not need a bespoke integration or MCP server to use your backlog. Invoking `nit` with no arguments prints a concise Markdown orientation guide explaining the ticket model, safety rules, JSON conventions, and common commands.

A typical prompt to hand off work to an agent looks like this:

> Run `nit` with no arguments to learn the ticket CLI, then generate a session author name with `nit author`. Use `nit claim next` to pick up the highest-priority ready ticket, inspect it with `nit ticket show`, implement the work, and close the ticket with `nit state close` using your claim token and a brief closing reason.

Under the hood, the agent runs a deterministic JSON-only loop against the same `.np/` workspace:

```shell
# 1. Learn the CLI contract and generate a session author identity (returns {"author": "..."})
nit
AUTHOR=$(nit author --seed agent | jq -r .author)

# 2. Atomically claim the next ready ticket (returns ticket_id and secret claim_token)
nit claim next --author "$AUTHOR"

# 3. Inspect full ticket details, acceptance criteria, comments, and relationships
nit ticket show APP-d3e4f5

# 4. Close the ticket with a closing reason on stdin
nit state close APP-d3e4f5 --author "$AUTHOR" --claim-token "<claim_token>" <<'EOF'
{"closing_reason":"Implemented GET /users/{id} and added integration tests."}
EOF
```

If the ready queue is empty, `nit claim next` exits with code `6` (`no_ready_ticket`), emitting a structured JSON error envelope with `category` and `reason` codes so scripts and agents can distinguish an idle queue cleanly from a missing workspace (exit `3`, `not_found`) or a claim conflict (exit `4`, `claim_conflict`). If an agent ever abandons a session without releasing its claim, you can inspect active claims with `nitpicking claim list` and clear the stuck lock with `nitpicking claim break <ticket_id>`.

`nit` cannot upgrade a workspace. If an agent reports exit code `1` with the `reason` `workspace_upgrade_required`, [upgrade the workspace](#upgrading-an-older-workspace) yourself, and then let the agent continue.

For a working example of how this repository dogfoods Nitpicking — including our current ticket conventions, agent workflow, and an inspectable CRDT bundle of this project's own backlog — see [`.nitpicking/README.md`](./.nitpicking/README.md).

### Optional: Keep Agents Away from `nitpicking`

Agents should use `nit`, but nothing stops one from running `nitpicking` if it is installed on the same machine. If you want a guardrail, you can add a `PreToolUse` hook to your own agent configuration that denies `nitpicking` commands and leaves `nit` alone. [`docs/AGENT_HOOKS.md`](./docs/AGENT_HOOKS.md) has a script to copy and the configuration for Claude Code, Codex, and Antigravity.

These hooks are strictly opt-in: Nitpicking does not install or manage them. They catch accidental use, but they are not a sandbox.


## Core Design Principles

- **Single Uniform `ticket` Model:** Every tracked work item is a `ticket` with a canonical `<PREFIX>-<6-char>` Crockford Base32 ID — there is no built-in `issue` terminology and no built-in `epic` versus `task` distinction. Classify work with ordinary `key:value` labels; users cannot create, edit, remove, or propagate `np-*` labels via CLI commands, while implementations may attach durable or virtual `np-*` system labels surfaced in `ticket show`, `label list`, and label filters.
- **Bounded Hierarchy and Three Visible States:** Parent-child nesting supports up to five levels with cycle prevention on local mutation, `rel add` rejects introducing local blocking cycles, and `nitpicking ticket delete` requires `--children <delete|detach>` when deleting a parent. Tickets move across `open`, `deferred`, and `closed`, with irreversible closure (requiring non-deleted descendants to already be `closed` on local `state close` unless `--cascade` is passed) and behind-the-scenes CRDT tombstones for permanent deletion.
- **Simultaneous Non-Masked Readiness:** Non-ready `open` tickets expose every active `reasons_not_ready` condition at once (`claimed`, `blocked`, `ancestor_blocked`, `ancestor_closed`, `ancestor_deferred`, `ancestor_missing`, `ancestor_cycle`, `descendants_open`, `descendants_deferred`, `descendants_closed`) rather than hiding causes behind precedence rules.
- **Strictly Local, Protected Claims:** Claims live outside CRDT history and bundles. Secret `claim_token` values are displayed only on the command invocation that creates the claim and cannot be retrieved afterward, while read-only views expose non-secret claim metadata (`claimed`, `claim_author`, and `claimed_at`).
- **Health Diagnostics and Allowlisted Repairs:** `workspace doctor` reports `healthy: true` if and only if zero `error`-severity findings exist, and `workspace fix` repairs structural anomalies (`dangling_parent`, `parent_cycle`, `depth_exceeded`) in both CLIs, plus two storage repairs in `nitpicking`: `search_index` rebuilds the SQLite FTS5 search index, and `local_claims` removes the claims that fail verification and keeps the others.
- **Specification-Driven Development:** Language-neutral behavioral specifications and normative example catalogs under [`specs/`](./specs/) are the authoritative source of truth; the pure-Go implementation in this repository conforms to them, and any future implementation stack can conform to the same contracts.


## Repository Structure and Current Status

```text
.
├── .editorconfig               # Cross-editor formatting rules
├── .nitpicking/                # Dogfooded backlog bundle (NP.npb) and project conventions
│   ├── README.md               # Guide to the bundle snapshot and published conventions
│   ├── NP.npb                  # Portable CRDT bundle snapshot of this repository's backlog
│   ├── TICKET_CONVENTIONS.md  # Current ticket authoring, labeling, and hygiene conventions
│   └── WORKFLOW.md             # Current agent ticket-execution workflow
├── _typos.toml                 # Project-specific typos spell-check ignores
├── AGENTS.md                   # Coding-agent orientation and domain invariants
├── LICENSE                     # MIT License
├── Makefile                    # Build, test, format, lint, security, and CI targets
├── README.md                   # Project overview and quick start (this file)
├── go.mod                      # Go module definition (github.com/pinkhop/nitpicking)
├── go.sum                      # Go dependency checksums
├── mise.toml                   # Monorepo toolchain pins
├── mise.lock                   # Reproducible mise tool lockfile
├── cmd/                        # Executable entry points (nitpicking and nit)
├── internal/                   # Pure-Go Ports and Adapters core, CRDT, CBOR bundle codec, adapters, and UI
├── tests/                      # Compiled-binary blackbox test suite
├── docs/                       # Non-normative design documentation and guides
│   ├── AGENT_HOOKS.md              # Opt-in guide to blocking nitpicking in coding agents
│   ├── DESIGN.md                   # Implementation design for the Go stack
│   └── NITPICKING_UI_DESIGN.html   # Terminal UI specification and style guide for nitpicking
├── formal/                     # Optional Lean 4 formal verification workspace (non-normative)
│   ├── README.md               # Formal verification setup and local opt-in workflow
│   ├── THEOREMS.md             # Guide to verification output and catalog of proven theorems
│   ├── Nitpicking.lean         # Root module importing every active proof area
│   └── Nitpicking/             # Namespaced proof areas (BundleV1/ CRDT proofs and crdt-oracle)
└── specs/                      # Authoritative, language-neutral specifications
    ├── README.md               # Specification index and detailed nitpicking vs. nit comparison
    ├── AGENTS.md               # Agent navigation map for the specifications
    ├── cli/                    # CLI specification: SPEC.md index plus one chapter per file (12 command chapters, 45 leaf commands)
    ├── EXAMPLES.md             # Reading guide and normative CLI example scenarios
    ├── examples/               # YAML scenarios for nitpicking and nit (01..10)
    └── bundle-format/          # Versioned binary CRDT bundle wire formats (v1: NPB1-*, v1.0.0 Approved)
```

The `bundle-format/v1` specification package ([`specs/bundle-format/v1/`](./specs/bundle-format/v1/)) is published at version `1.0.0` and the CLI specification package ([`specs/cli/`](./specs/cli/SPEC.md) and [`specs/EXAMPLES.md`](./specs/EXAMPLES.md)) is published at version `1.4.0` in Approved status under [`specs/`](./specs/). Both `nitpicking` and `nit` are implemented in pure Go (`CGO_ENABLED=0`, reporting their release version via the `version` command alongside `spec_version` `1.4.0` and `bundle_versions` `[1]`) at the repository root using Ports and Adapters — sharing one domain core, Causal Tree CRDT engine, Core Deterministic CBOR Sequence bundle codec, and SQLite storage adapter (WAL mode, FTS5 search indexes, SHA3-256 claim-token digests, and three-level HMAC-SHA3-256 tamper detection) as described in [`docs/DESIGN.md`](./docs/DESIGN.md) and [`docs/NITPICKING_UI_DESIGN.html`](./docs/NITPICKING_UI_DESIGN.html) (both non-normative relative to `specs/`).

Start with [`specs/README.md`](./specs/README.md) for the specification index, [`specs/bundle-format/CRDT-GUIDE.md`](./specs/bundle-format/CRDT-GUIDE.md) for an illustrated walkthrough of the Causal Tree CRDT, [`formal/THEOREMS.md`](./formal/THEOREMS.md) for the Lean 4 formal verification guide and theorem catalog, or [`.nitpicking/README.md`](./.nitpicking/README.md) to explore this project's own backlog bundle and workflow conventions.


## License

Nitpicking is open-source software released under the MIT License. See [`LICENSE`](./LICENSE) for the full license text.
