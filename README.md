# Nitpicking

**Local-first, daemon-free issue tracking built for solo developers and concurrent coding agents.**

Nitpicking keeps your project's backlog right alongside your code in a local `.np/` directory — with no hosted service, no user accounts, no background daemon, and no Git hooks. Every command runs synchronously in a single process, computes which leaf tickets are actually ready to work on, protects active work with local non-expiring claims, and stores durable ticket history as a Causal Tree CRDT so independent workspaces with the same project prefix can be captured into portable bundles and merged deterministically.


## Why Nitpicking

Most issue trackers assume either a centralized web service or a handful of ad-hoc Markdown files. Hosted trackers add network latency, browser context switching, and authentication friction when you are working locally with coding agents. Plain Markdown checklists break down once work has dependencies, hierarchies, or multiple agents trying to pick up tasks concurrently without stepping on each other.

Nitpicking is useful when you want structured, dependency-aware work tracking that stays fast and local:

- **Zero-Ceremony Local Workflow:** Initialize a `.np/` workspace in any directory with a permanent project prefix (such as `APP`). Every command finishes synchronously in one process — nothing runs in the background, and nothing dials home.
- **Automatic Leaf-Only Readiness:** Break large efforts into nested tickets up to five levels deep and wire `blocked_by` relationships between them. Nitpicking computes which `open` leaf tickets are actually `ready` — excluding parent tickets, claimed tickets, tickets with unresolved direct or inherited blockers, and tickets under `deferred` or `closed` ancestors.
- **Collision-Free Local Claims:** Claiming a ticket issues a secret `claim_token` that stays strictly local to your workspace. Active claims remove a ticket from the ready queue and guard state transitions and deletion, so concurrent sessions do not duplicate work or close each other's tickets.
- **Deterministic CRDT Merges & Portable Bundles:** Durable ticket history is backed by a single-parent Causal Tree CRDT. Export a workspace to a canonical binary bundle (`bundle-format/v1`) to back it up, restore it elsewhere, or merge same-prefix workspaces across machines without silent data loss.

### Meet `nitpicking` and `np`

Nitpicking ships two command-line executables backed by the same `core` library and `.np/` workspace format, each tailored to a distinct audience and trust boundary:

- **`nitpicking` — The Full Human Application:** `nitpicking` is the primary tool for developers and operators. It exposes the complete workspace lifecycle (`init`, `info`, `doctor`, `fix`, `reset`), ticket authoring (with optional interactive terminal forms), state transitions, local claim management (including listing and breaking stuck claims), permanent deletion with child-handling guards, batch closing of completed parents, queries, relationships, labels, comments, and portable CRDT bundle workflows — all with terminal-friendly human output.
- **`np` — The Lite Agent Interface:** `np` is a focused, JSON-only companion CLI built for autonomous coding agents and scripts working in the same `.np/` workspace. It shares the command hierarchy with `nitpicking` wherever commands overlap, reads structured payloads from `stdin`, emits closed-schema JSON on `stdout` and `stderr`, prints built-in Markdown orientation when invoked bare, and permanently removes destructive or privileged administrative operations (workspace init/reset, permanent deletion, claim breaking, batch close-completed, and bundle workflows).

| Dimension | `nitpicking` (Full Human Tool) | `np` (Lite Agent Interface) |
| --- | --- | --- |
| Audience | Human developers, operators, and maintainers | Autonomous coding agents and automation scripts |
| Interface | Human-readable UTF-8 terminal output and flags or interactive forms | Closed-schema RFC 8259 JSON (`stdin`, `stdout`, `stderr`) plus bare-invocation Markdown orientation |
| Trust Boundary | Full operator surface: `init`, `reset`, `claim list` / `break`, `ticket delete`, `state close-completed`, and `bundle` workflows | Non-destructive day-to-day subset; privileged and destructive commands are permanently omitted |
| Specification | [`specs/nitpicking/SPEC.md`](./specs/nitpicking/SPEC.md) | [`specs/np/SPEC.md`](./specs/np/SPEC.md) |


## Quick Start with `nitpicking`

The walkthrough below creates a workspace, tracks two dependent tickets, claims the unblocked ticket, records a progress comment, and closes it. Set `NP_AUTHOR` once (or pass `--author` on each mutating command) to identify who is making changes.

```shell
export NP_AUTHOR="alex"

# 1. Create a new .np/ workspace with the permanent project prefix APP
nitpicking workspace init APP

# 2. Add the first ticket (note the printed ticket ID, e.g. APP-a1b2c)
nitpicking ticket create \
  --title "Set up database schema" \
  --priority P1

# 3. Add a second ticket (e.g. APP-d3e4f) and mark it blocked by the first
nitpicking ticket create \
  --title "Add user profile endpoint" \
  --priority P2

nitpicking rel add \
  --source APP-d3e4f \
  --type blocked_by \
  --target APP-a1b2c

# 4. List ready tickets — only APP-a1b2c appears because APP-d3e4f is blocked
nitpicking ready

# 5. Claim APP-a1b2c (save the one-time claim_token printed to stdout)
nitpicking claim acquire APP-a1b2c

# 6. Add a comment while working on the ticket
nitpicking comment add \
  --ticket APP-a1b2c \
  --body "Created initial migration and verified rollback."

# 7. Close the ticket using its claim token; APP-d3e4f automatically becomes ready
nitpicking state close APP-a1b2c \
  --claim-token "<claim_token>" \
  --reason "Schema migration merged and tested."
```

Run `nitpicking ready` again and `APP-d3e4f` now appears at the top of the ready queue. For interactive authoring of multi-line descriptions, acceptance criteria, comments, or closing reasons, pass `--interactive` on `ticket create`, `ticket update`, `comment add`, or `state close`.


## Working with Coding Agents Using `np`

Because `np` is self-documenting, an AI coding agent does not need a bespoke integration or MCP server to use your backlog. Invoking `np` with no arguments prints a concise Markdown orientation guide explaining the ticket model, safety rules, JSON conventions, and common commands.

A typical prompt to hand off work to an agent looks like this:

> Run `np` with no arguments to learn the ticket CLI, then generate a session author name with `np author`. Use `np claim next` to pick up the highest-priority ready ticket, inspect it with `np ticket show`, implement the work, and close the ticket with `np state close` using your claim token and a brief closing reason.

Under the hood, the agent runs a deterministic JSON-only loop against the same `.np/` workspace:

```shell
# 1. Learn the CLI contract and generate a session author identity
np
AUTHOR=$(np author --seed agent)

# 2. Atomically claim the next ready ticket (returns ticket_id and secret claim_token)
np claim next --author "$AUTHOR"

# 3. Inspect full ticket details, acceptance criteria, comments, and relationships
np ticket show APP-d3e4f

# 4. Record progress or close the ticket with a GFM closing reason on stdin
np state close APP-d3e4f --author "$AUTHOR" --claim-token "<claim_token>" <<'EOF'
{"closing_reason":"Implemented GET /users/{id} and added integration tests."}
EOF
```

If the ready queue is empty, `np claim next` exits with code `6` (`no_ready_ticket`), letting scripts and agents distinguish an idle queue cleanly from a missing workspace (exit `3`) or a claim conflict (exit `4`). If an agent ever abandons a session without releasing its claim, you can inspect active claims with `nitpicking claim list` and clear the stuck lock with `nitpicking claim break <ticket_id>`.


## Core Design Principles

- **Single Uniform `ticket` Model:** Every tracked work item is a `ticket` — there is no built-in `issue` terminology and no built-in `epic` versus `task` distinction. Classify work with ordinary `key:value` labels (the `np-` key prefix is reserved for future built-in capabilities).
- **Bounded Hierarchy & Three Visible States:** Parent-child nesting supports up to five levels with cycle prevention on local mutation. Tickets move across `open`, `deferred`, and `closed`, with irreversible closure and behind-the-scenes CRDT tombstones for permanent deletion.
- **Simultaneous Non-Masked Readiness:** Non-ready `open` tickets expose every active `reasons_not_ready` condition at once (`has_children`, `claimed`, `blocked_by`, `ancestor_blocked`, `ancestor_deferred`, `ancestor_closed`) rather than hiding causes behind precedence rules.
- **Strictly Local, Non-Expiring Claims:** Claims live outside CRDT history and bundles, never expire automatically, and are redacted from all read-only views.
- **Specification-Driven Development:** Language-neutral behavioral specifications and normative example catalogs under [`specs/`](./specs/) are the authoritative source of truth; implementations under [`impl/`](./impl/) conform to them.


## Building from Source

The reference Go implementation lives under [`impl/golang/`](./impl/golang/). Go `1.27.5` and all formatting, linting, and security tools are pinned in [`mise.toml`](./mise.toml) and [`mise.lock`](./mise.lock).

```shell
# Install the pinned Go toolchain and analyzers (optional if Go 1.27+ is already installed)
mise install

# Build both host binaries (impl/golang/dist/nitpicking and impl/golang/dist/np)
make -C impl/golang build

# Run unit/collaboration (-race), boundary, and compiled binary blackbox suites
make -C impl/golang test-all
```

See [`impl/golang/README.md`](./impl/golang/README.md) for the full list of `Makefile` targets and [`impl/golang/DESIGN.md`](./impl/golang/DESIGN.md) for the Ports & Adapters architecture.


## Repository Structure & Current Status

```text
.
├── AGENTS.md                   # Coding-agent orientation and domain invariants
├── LICENSE                     # MIT License
├── README.md                   # Project overview and quick start (this file)
├── mise.toml                   # Monorepo toolchain and Go analyzer pins
├── mise.lock                   # Reproducible mise tool lockfile
├── specs/                      # Authoritative, language-neutral specifications (v0.8.0)
│   ├── README.md               # Specification index and detailed nitpicking vs. np comparison
│   ├── core/                   # CRDT-backed core library contract (CORE-*) & CRDT guide
│   ├── bundle-format/          # Versioned binary CRDT bundle wire formats (v1: NPB1-*)
│   ├── nitpicking/             # Full, human-centric CLI contract (NTPK-*)
│   └── np/                     # Lite, agent-safe JSON CLI contract (NP-*)
└── impl/                       # Self-contained language implementation stacks
    ├── README.md               # Implementation index and conformance expectations
    └── golang/                 # Go implementation of core, bundle-format/v1, np, and nitpicking
```

All four version `0.8.0` specification packages (`core`, `bundle-format/v1`, `nitpicking`, and `np`) and their normative example catalogs are authored in Draft status under [`specs/`](./specs/). Under [`impl/golang/`](./impl/golang/), the Go `core` library (with `bbolt` and in-memory driven adapters), `bundle-format/v1` CBOR Sequence codec, `np` agent CLI, and `nitpicking` human CLI are all implemented and verified across unit, collaboration, boundary, and compiled binary blackbox test suites.

Start with [`specs/README.md`](./specs/README.md) for the specification index, [`specs/core/CRDT-GUIDE.md`](./specs/core/CRDT-GUIDE.md) for an illustrated walkthrough of the Causal Tree CRDT, or [`impl/README.md`](./impl/README.md) for implementation stack details.


## License

Nitpicking is open-source software released under the MIT License. See [`LICENSE`](./LICENSE) for the full license text.
