# Nitpicking Human-Oriented CLI (`nitpicking`) — Behavioral Specification

- **Version:** 0.8.0
- **Version Date:** 2026-12-08
- **Status:** Draft


## 1. Purpose

This specification defines the implementation-neutral, black-box behavioral contract for `nitpicking`, the primary full, human-oriented command-line interface to the Nitpicking local-first issue-tracking system. Built on the Nitpicking `core` library and the version `1` Nitpicking bundle file format (`bundle-format/v1`), `nitpicking` exposes every `core` capability (except direct workspace-to-workspace merging) and every version `1` CRDT bundle workflow while mirroring `np`'s command hierarchy wherever commands overlap.

`nitpicking` equips human developers and operators to initialize, inspect, diagnose, repair, and reset local `.np/` workspaces; create, inspect, update, transition, label, relate, comment on, search, and permanently delete tickets; acquire, list, release, and break local claims; batch-close completed parent tickets; generate session author names; and create, restore, merge, and combine portable version `1` CRDT bundles — all with implementation-defined human presentation and authoring ergonomics.


## 2. Scope

### In Scope

- Executable invocation (`nitpicking`), bare-invocation plain-text orientation, plain-text `--help` / `-h` discovery across the complete command tree, and strict discoverability with zero hidden commands or hidden flags.
- Single-role positional primary arguments on designated leaf commands paired with named flags for remaining options, shared workspace, prefix, and caller-author flags (`--workspace`, `--prefix`, `--author`) with environment-variable fallbacks (`NP_WORKSPACE`, `NP_PREFIX`, `NP_AUTHOR`), and prefix-aware upward `.np/` workspace discovery.
- Implementation-defined human-readable UTF-8 `stdout` and `stderr` output focused on required information content, implementation-defined rich-content authoring inputs and optional destructive-operation confirmation prompts, and a fixed exit-code taxonomy (`0`–`7`) aligned 1-to-1 with `np` across `0`–`6`.
- Root-level ready queue inspection (`nitpicking ready`).
- Ticket creation with optional atomic claim-on-create, full detail inspection, partial-update editing, permanent deletion across all states with explicit child handling, immutable operation-stamp audit history, and descendant progress inspection (`nitpicking ticket`).
- Claim-gated single-ticket and cascading state transitions (`close`, `defer`, `undefer` including label-filtered batch undeferral) and single-pass batch closure of completed parent tickets with dry-run preview (`nitpicking state`).
- Local work-claim listing omitting secret claim tokens, claim acquisition by ticket ID or atomic priority-ordered pickup from the ready queue, explicit claim release, and tokenless operator claim breaking (`nitpicking claim`).
- Composable AND-semantics ticket listing, blocked queue inspection, immediate closable-parent listing, full-text ticket search, and workspace tally summaries (`nitpicking query`).
- Typed directional blocking relationships (`blocked_by`, `blocks`), symmetric informational relationships (`related_to`), grouped relationship summaries, full active relationship graphs, and cycle-safe focused hierarchy trees (`nitpicking rel`).
- Workspace-owned `key:value` labeling with case-insensitive key matching, reserved `np-` key rejection, hierarchical parent-to-descendant label propagation, and label vocabulary discovery (`nitpicking label`).
- Append-only ticket comments, single-comment inspection, and scoped comment search (`nitpicking comment`).
- Workspace initialization with a permanent project prefix, workspace identity inspection, read-only workspace health diagnostics, per-check structural repairs with `--dry-run` preview, and destructive workspace reset (`nitpicking workspace`).
- Canonical version `1` CRDT bundle creation, destructive restoration, workspace bundle merging with dry-run preview and conflict/anomaly reporting, and workspace-free multi-bundle combining (`nitpicking bundle`).
- Workspace-free session-author generation (`nitpicking author`) and CLI, `core` contract, bundle format, and platform version reporting (`nitpicking version`).

### Out of Scope

- Direct workspace-to-workspace merging (`MergeWorkspace`).
- Legacy pre-specification database migration, portable plain JSON or JSONL bulk `export` and `import`, and external issue-tracker bridges (such as Jira, GitHub Issues, or Linear).
- Agent Skill file installation, shell completion scripts, Git merge-conflict drivers, bundle surgery, fleet management, analytics, and local web UIs.
- Background daemons, remote network synchronization, user accounts, authentication servers, and version-control hooks.
- Internal implementation languages, CLI parsing frameworks, terminal rendering or TUI libraries, storage layouts, and packaging formats.


## 3. Assumptions

- The host environment provides a local filesystem supporting atomic file replacement, standard input (`stdin`), standard output (`stdout`), standard error (`stderr`), environment variables, command-line arguments, and integer process exit statuses.
- Operators running `nitpicking` execute within a local human-operator trust boundary appropriate for privileged local actions such as workspace initialization, workspace reset, permanent ticket deletion, claim breaking, batch closing of completed parents, and destructive bundle restoration.
- The underlying `core` implementation enforces CRDT persistence, Hybrid Logical Clock progression, computed readiness, local claim semantics, and cross-process workspace locking as defined in the Nitpicking Core Library (`core`) Behavioral Specification, and the underlying bundle codec enforces canonical version `1` serialization and decoding as defined in the Nitpicking Bundle v1 (`bundle-format/v1`) File Format Specification.
- System wall-clock timestamps are available in Coordinated Universal Time (UTC) when no explicit reference time is supplied.


## 4. Constraints

- **Technology Neutrality:** No requirement in this specification mandates a programming language, runtime, CLI parsing library, terminal rendering library, CBOR library, storage engine, or operating-system package.
- **Zero-Ceremony Local Execution:** Every `nitpicking` invocation runs to completion synchronously within a single process without spawning background daemons, opening network connections, requiring user accounts, or installing or invoking version-control hooks (`NTPK-OPS-004`).
- **Strict CLI Discoverability:** Every functional command, subcommand, and flag appears in `--help` output; hidden commands and hidden flags are prohibited (`NTPK-CLI-004`).
- **Single-Role Positional Primary Arguments:** At most one positional argument role is accepted per leaf command (replacing its primary target flag where designated, except `workspace init` which retains `--prefix` as a fallback); remaining arguments use named flags. Missing required positional arguments and unexpected or excess positional arguments fail with `validation_error` (exit `2`) (`NTPK-CLI-003`, `NTPK-CLI-005`). Flag-versus-positional ordering is deliberately unspecified per Section 9.
- **Scope Boundary for Excluded Operations:** `nitpicking` omits direct workspace-to-workspace merging (`MergeWorkspace`) and enforces the explicit child-handling guard on parent deletion (`NTPK-CLI-010`).
- **Boundary Contracts with `core` and `bundle-format/v1`:** All durable ticket semantics, validation rules, hierarchy limits, readiness computation, local claim rules, CRDT reduction, and error categories follow the Nitpicking Core Library (`core`) Behavioral Specification, and all persisted CRDT bundle bytes conform strictly to the Nitpicking Bundle v1 (`bundle-format/v1`) File Format Specification.


## 5. Conventions and Conformance

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in BCP 14 (RFC 2119 and RFC 8174) when, and only when, they appear in all capitals, as shown here.

Within this document, the Purpose section, sections whose headings are marked "(Non-normative)", and passages labeled "Note", "Rationale", or "Example" are non-normative: they explain the requirements and impose no obligations. All other content of this document is normative.

### Conformance Boundary

This specification establishes the behavioral floor for conformance, not the ceiling. A conformant implementation satisfies every applicable normative requirement in this document. An implementation is permitted to provide additional compatible flags, formatting enhancements, authoring workflows, confirmation prompts, or non-conflicting helper subcommands so long as no addition is hidden from `--help`, conflicts with a normative requirement, weakens a required safety guard or guarantee, alters a required interface contract, or violates a stated constraint (such as introducing explicitly excluded capabilities).

### Presentation, Input, and Interaction Freedom (Non-normative)

`nitpicking` specifies **behavioral guarantees and required information content** — command tree, operational flag contracts, safety guards, dry-run semantics, workspace discovery, exit codes, delegation to `core` and `bundle-format/v1`, exact `core` domain tokens where applicable, deterministic ordering, and secret redaction — rather than visual presentation or authoring UX. Strong parity of output layout, terminal behavior, or rich-content entry mechanics across implementations is intentionally **not** a goal.

Giving implementations wide latitude over human interaction is a deliberate feature of this specification:

- **Layout, Styling, and Terminal Ergonomics:** Table borders, column widths, indentation, headings, responsive adaptation to narrow or wide terminal windows, prose phrasing, ANSI styling, TTY detection, and `NO_COLOR` handling are all left to each implementation.
- **Value Presentation:** Implementations choose how to display booleans (for example, `true`/`false`, `yes`/`no`, checkmark and cross glyphs, or colorized badges) and timestamps (for example, RFC 3339 UTC, local time, or human-friendly relative times) as long as the required underlying information is accurately conveyed.
- **Interactive Views Versus Minimal Text:** One implementation may emit bare minimal text, another may render richly styled ANSI tables, and another may present read views through a scrollable TUI or pager on an interactive terminal while emitting plain text when redirected. All of these are welcome and conformant provided they satisfy the behavioral and information-content requirements in Sections 7 and 8.
- **Rich Authoring Input Mechanics:** For the four commands accepting free-form or multi-field human content (`ticket create`, `ticket update`, `state close`, and `comment add`), this specification pins down the shared operational flags matching `np` (`--claim`, `--ticket` on `comment add`, `--claim-token`, `--retain-claim`, `--cascade`, `--on-claimed`) while deliberately leaving how the user supplies content fields (named flags, `$EDITOR` templates, interactive terminal forms, file paths, or combinations thereof) to each implementation, provided multi-line values are supported and every accepted flag appears in `--help`.
- **Destructive-Operation Confirmations:** Implementations may choose whether or not to prompt for confirmation before destructive operations (such as `ticket delete`, `workspace reset`, or `bundle restore`). This specification neither encourages nor discourages interactive confirmation prompts; normative flag guards (`--children` on parent deletion and `--overwrite` on existing bundle output files) apply regardless.

### Invocation Synopsis Notation

Command synopses in Section 8 use the following conventions:

- `nitpicking <group> <subcommand>` or `nitpicking <command>` shows literal command tokens.
- `<name>` denotes a required positional argument or required flag value; `<a|b|c>` or `<P0..P4>` denotes a required value drawn from the listed literals or range; `<filter>` denotes a label filter (`key:value` or `key:*`).
- `[<name>]` or `[token]` denotes an optional positional argument or optional flag.
- `...` denotes a repeatable flag.
- `a | b` denotes mutually exclusive argument or flag forms; `(a | b)` denotes a required mutually exclusive choice.
- `[shared-flags]` denotes the three shared flags (`--workspace`, `--prefix`, `--author`).
- `[content-input]` denotes implementation-defined input flags or interactive mechanisms used to supply free-form or multi-field content on `ticket create`, `ticket update`, `state close`, and `comment add` (`NTPK-IO-001`).

### Requirement Identifiers

Every normative requirement carries a unique, stable, category-prefixed identifier of the form `NTPK-<CATEGORY>-<NNN>` (for example, `NTPK-CLI-001` or `NTPK-BUNDLE-003`). Identifiers remain stable across reorganizations and are never reused.


## 6. Command Overview (Non-normative)

The table below summarizes the 12 top-level command entries and 44 leaf commands defined in Section 8. Overlapping commands mirror the `np` command tree (`ready`, `ticket`, `state`, `claim`, `query`, `rel`, `label`, `comment`, `workspace`, `author`, `version`), with `bundle` added for CRDT bundle workflows and operator subcommands (`ticket delete`, `state close-completed`, `claim list`, `claim break`, `workspace init`, `workspace reset`) slotted into their matching groups. Twenty-two leaf commands accept a single positional primary argument (`<ticket_id>`, `[<ticket_id>]`, `<label>`, `<key>`, `<comment_id>`, `<query>`, `[<prefix>]`, `<check_id>`, `[<output_path>]`, or `<input_path>`), while the remaining 22 leaf commands accept named flags only.

| Command Family | Command | Summary |
| --- | --- | --- |
| Root | `nitpicking` | Print concise human-readable operator orientation and exit `0`. |
| Ready Queue | `nitpicking ready` | Display ready leaf tickets in default ticket order (optional repeatable `--label`). |
| Ticket | `nitpicking ticket create` | Create an `open` or `deferred` ticket with optional atomic `--claim` and implementation-defined content input. |
| Ticket | `nitpicking ticket show` | Display full current ticket detail, readiness, non-secret claim info, relationships, and comment summaries (`<ticket_id>`, optional `--include-comments` for bodies). |
| Ticket | `nitpicking ticket update` | Partially update ticket fields or `parent` (`<ticket_id>`) without requiring a claim using implementation-defined content input. |
| Ticket | `nitpicking ticket delete` | Permanently delete a ticket in any state with explicit child handling (`<ticket_id>`, `--children`, optional `--claim-token`). |
| Ticket | `nitpicking ticket history` | Display immutable operation-stamp audit history of durable mutations affecting a ticket (`<ticket_id>`). |
| Ticket | `nitpicking ticket progress` | Display non-deleted descendant counts by state and `descendants_closed` status (`<ticket_id>`). |
| State | `nitpicking state close` | Close an `open` or `deferred` ticket with a closing reason (`<ticket_id>`, optional `--claim-token`, `--retain-claim`, `--cascade`, `--on-claimed`). |
| State | `nitpicking state close-completed` | Preview (`--dry-run`) or single-pass batch-close open parent tickets whose descendants are all closed (`--reason`). |
| State | `nitpicking state defer` | Transition an `open` ticket to `deferred` (`<ticket_id>`, optional `--claim-token`, `--retain-claim`, `--cascade`, `--on-claimed`). |
| State | `nitpicking state undefer` | Transition a `deferred` ticket (`<ticket_id>`) or `--label` matches to `open` (optional `--claim-token`, `--retain-claim`, `--cascade`, `--on-claimed`). |
| Claim | `nitpicking claim list` | List tickets holding active local claims with non-secret claim metadata (`claim_author`, `claimed_at`), omitting tokens. |
| Claim | `nitpicking claim acquire` | Acquire an exclusive local claim on a specific ticket (`<ticket_id>`) and display its one-time secret `claim_token`. |
| Claim | `nitpicking claim next` | Atomically claim the first ready ticket in default ticket order matching optional label filters and display its `claim_token`. |
| Claim | `nitpicking claim release` | Explicitly release an active local claim using `<ticket_id>` and `--claim-token`. |
| Claim | `nitpicking claim break` | Force-release a stuck local claim on a ticket without its `claim_token` (`<ticket_id>`). |
| Query | `nitpicking query list` | Display non-deleted tickets matching composable AND-semantics filters in default ticket order. |
| Query | `nitpicking query blocked` | Display open blocked tickets with direct and inherited unresolved blocker IDs. |
| Query | `nitpicking query closable` | Display open non-leaf tickets whose `reasons_not_ready` contains `descendants_closed`. |
| Query | `nitpicking query search` | Search tickets across text fields (`<query>`, optionally `--include-comments`, `--state`, `--label`). |
| Query | `nitpicking query tally` | Display workspace-wide ticket counts by state, readiness, claims, and `reasons_not_ready`. |
| Relationships | `nitpicking rel add` | Add a `blocked_by`, `blocks`, or `related_to` relationship (`--source`, `--type`, `--target`). |
| Relationships | `nitpicking rel remove` | Remove a `blocked_by`, `blocks`, or `related_to` relationship (`--source`, `--type`, `--target`). |
| Relationships | `nitpicking rel summary` | Display grouped hierarchies, blocking chains, and `related_to` clusters across active tickets (optionally `--include-closed`). |
| Relationships | `nitpicking rel graph` | Display the active relationship graph (`nodes` and `edges`; optionally `--include-closed`). |
| Relationships | `nitpicking rel tree` | Display a cycle-safe focused ancestry and descendant hierarchy tree (`--ticket`, optional `--expand`). |
| Labels | `nitpicking label set` | Attach or replace a workspace-owned `key:value` label on a ticket (`<label>`, `--ticket`). |
| Labels | `nitpicking label remove` | Remove a label key from a ticket ASCII case-insensitively (`<key>`, `--ticket`). |
| Labels | `nitpicking label propagate` | Propagate a parent ticket's label down to descendants, overwriting differing values for that key (`<key>`, `--ticket`). |
| Labels | `nitpicking label list` | Discover all in-use lowercase label keys and value usage counts (total and by state). |
| Comments | `nitpicking comment add` | Append an immutable comment to any non-deleted ticket (`--ticket`) using implementation-defined content input. |
| Comments | `nitpicking comment show` | Display a single comment and its owning ticket ID by comment ID (`<comment_id>`). |
| Comments | `nitpicking comment search` | Search comment bodies (`<query>`) scoped by ticket, comment author, label, parent, tree, or `related_to`. |
| Workspace | `nitpicking workspace init` | Initialize a new `.np/` workspace with a permanent project prefix (`[<prefix>]`, `--prefix` / `NP_PREFIX`, optional `--workspace` / `NP_WORKSPACE`). |
| Workspace | `nitpicking workspace info` | Display resolved `.np` path, permanent prefix, and replica ID. |
| Workspace | `nitpicking workspace doctor` | Run read-only workspace health diagnostics and display structured findings (`--stale-deferred-days`, `--reference-time`). |
| Workspace | `nitpicking workspace fix` | Preview (`--dry-run`) or apply one named, idempotent structural fix (`<check_id>`). |
| Workspace | `nitpicking workspace reset` | Atomically clear all tickets, operations, tombstones, and claims while preserving the workspace prefix and generating a fresh `replica_id`. |
| Bundle | `nitpicking bundle create` | Serialize the workspace's durable CRDT operations (excluding local claims) into a canonical version `1` bundle file (`[<output_path>]`, defaulting to `<prefix>.npb` in the current directory). |
| Bundle | `nitpicking bundle restore` | Atomically replace workspace durable state from a version `1` bundle file and clear local claims (`<input_path>`). |
| Bundle | `nitpicking bundle merge` | Preview (`--dry-run`) or merge a same-prefix version `1` bundle into the workspace and report conflicts and anomalies (`<input_path>`). |
| Bundle | `nitpicking bundle combine` | Combine one or more same-prefix version `1` bundles purely in memory without a workspace (`--input...`, `--output`). |
| Utilities | `nitpicking author` | Generate a valid session author name deterministically (`--seed`) or unpredictably (workspace-free). |
| Utilities | `nitpicking version` | Display CLI version, `core` contract version, bundle format version, and platform metadata (workspace-free). |


## 7. Shared Semantics and Global Guarantees

These requirements govern executable invocation, help, discoverability, flag and environment-variable resolution, workspace discovery, standard streams, human-readable output information content, authoring input freedom, exit codes, error precedence, token redaction, idempotent no-ops, and operational safety across every `nitpicking` command.

### Executable Invocation, Bare Orientation, and Help

**NTPK-CLI-001:** Invoking `nitpicking` with zero arguments and zero flags (bare `nitpicking`) MUST write concise human-readable operator orientation to `stdout`, write nothing to `stderr`, and exit with code `0` without requiring an existing `.np/` workspace and while ignoring `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation. The orientation text MUST include:

1.  A brief summary of `nitpicking`'s role as the human-oriented CLI over local `.np/` workspaces.
2.  All 12 top-level command entries (`ready`, `ticket`, `state`, `claim`, `query`, `rel`, `label`, `comment`, `workspace`, `bundle`, `author`, `version`).
3.  The shared flags and environment variables (`--workspace` / `NP_WORKSPACE`, `--prefix` / `NP_PREFIX`, `--author` / `NP_AUTHOR`).
4.  The primary positional-argument plus named-flags invocation convention and instructions to inspect `nitpicking --help` and `nitpicking <group> <subcommand> --help` for command syntax and safety flags.

**NTPK-CLI-002:** Passing `--help` or `-h` on any valid command path (`nitpicking`, any command group such as `nitpicking bundle` or `nitpicking label`, or any leaf command such as `nitpicking ticket delete` or `nitpicking ready`) MUST write plain-text help to `stdout`, write nothing to `stderr`, and exit with code `0` without requiring an existing `.np/` workspace, without requiring missing required positional arguments, missing required flags, or authoring input, without mutating state, and while ignoring `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation. Top-level `nitpicking --help` and `nitpicking -h` output SHOULD additionally include a terse common-commands hint naming `workspace init` (with a positional prefix placeholder), `query list`, `ready`, `ticket show`, `ticket create`, `comment add`, `state close`, `state defer`, and `state undefer`, while keeping exact section heading and wording implementation-defined. Invoking a command group with zero subcommand arguments and zero flags (such as `nitpicking ticket`, `nitpicking state`, `nitpicking claim`, `nitpicking query`, `nitpicking rel`, `nitpicking label`, `nitpicking comment`, `nitpicking workspace`, or `nitpicking bundle`) SHOULD write that group's plain-text help to `stdout`, write nothing to `stderr`, and exit with code `0` while likewise ignoring `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation.

**NTPK-CLI-003:** Passing an unknown command, unknown subcommand, unknown flag, malformed flag value, missing required positional argument, missing required flag, an unexpected positional argument on an all-flags leaf command, an excess positional argument on a positional leaf command, or shared flags without a subcommand (such as `nitpicking --workspace /path` or `nitpicking bundle --workspace /path`) MUST NOT execute bare `nitpicking` orientation and MUST instead write a non-empty human-readable diagnostic error to `stderr`, write nothing to `stdout`, and exit with code `2` (`validation_error`).

**NTPK-CLI-004:** Every command, subcommand, positional argument, and flag supported by `nitpicking` (including any implementation-defined content-input flags or confirmation flags) MUST be visible in `--help` output at the corresponding command level (with executable command `--help` listing the positional argument if any, the shared flags — including accepted-and-ignored shared flags on `bundle combine`, `author`, and `version` — and the `--no-<flag>` forms for two-state boolean option flags). Implementations MUST NOT include hidden commands, hidden subcommands, or hidden flags.

### Shared Flags, Environment Variables, Flag Syntax, and Workspace Resolution

**NTPK-CLI-005:** `nitpicking` MUST provide three shared flags with corresponding environment variables:

| Shared Flag | Environment Variable | Purpose |
| --- | --- | --- |
| `--workspace <path>` | `NP_WORKSPACE` | Explicit path to a `.np/` workspace directory or its immediate parent project directory (also selects the target directory on `workspace init`). |
| `--prefix <prefix>` | `NP_PREFIX` | Explicit project prefix (`1`–`10` uppercase ASCII letters) guiding prefix-aware upward workspace discovery, prefix validation, and `workspace init`. |
| `--author <name>` | `NP_AUTHOR` | Acting caller identity for durable-mutating and claim-acquiring commands. |

Shared flags and environment variables MUST obey the following rules:

1.  **Leaf-Level Placement:** Every executable command in Section 8 MUST accept all three shared flags alongside its command-specific flags and any positional argument, using either `--flag value` or `--flag=value` syntax. Implementations MAY additionally accept shared flags before subcommands; flag-versus-positional ordering is left to each implementation (Section 9).
2.  **Environment Precedence:** A supplied CLI flag overrides its corresponding environment variable. Relative paths supplied via `--workspace`, `NP_WORKSPACE`, `<input_path>`, `[<output_path>]`, `--input`, or `--output` — as well as the default `<prefix>.npb` filename when `bundle create` omits `<output_path>` — MUST be resolved against the process's current working directory. An empty-string environment variable (`""`) MUST be treated as unset; by contrast, on any executable command in Section 8 other than `bundle combine`, `author`, and `version`, passing an explicitly empty CLI flag `--workspace ""` MUST fail with `validation_error` (exit `2`) before filesystem inspection or workspace discovery.
3.  **Workspace-Free Commands, Orientation, and Help:** On `nitpicking bundle combine` (`NTPK-BUNDLE-005`), `nitpicking author` (`NTPK-UTIL-002`), and `nitpicking version` (`NTPK-UTIL-001`), all three shared flags (regardless of value, including `--workspace ""`) and their environment variables MUST be accepted and ignored without validation and without inspecting or opening any `.np/` workspace. Bare `nitpicking` orientation (`NTPK-CLI-001`), bare command-group help, and `--help` / `-h` (`NTPK-CLI-002`) MUST likewise ignore `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation.

**NTPK-CLI-006:** Caller identity (`--author` / `NP_AUTHOR`) MUST obey the following rules:

1.  **Required Commands:** Every durable-mutating ticket/workspace-fix command (`ticket create`, `ticket update`, `ticket delete`, `state close`, `state close-completed` including when `--dry-run` is set per `CORE-TICKET-013`, `state defer`, `state undefer`, `rel add`, `rel remove`, `label set`, `label remove`, `label propagate`, `comment add`, and `workspace fix` including when `--dry-run` is set per `CORE-DIAG-003`) and every claim-acquiring command (`claim acquire` and `claim next`) MUST require a valid acting caller identity (`CORE-TYPE-010`) supplied via `--author` or `NP_AUTHOR`. If absent or invalid, the command MUST fail with `validation_error` (exit `2`) before workspace discovery or state mutation.
2.  **Ignored Commands:** All other commands — `ready`, `ticket show`, `ticket history`, `ticket progress`, `claim list`, `claim release`, `claim break`, `query list`, `query blocked`, `query closable`, `query search`, `query tally`, `rel summary`, `rel graph`, `rel tree`, `label list`, `comment show`, `comment search`, `workspace init`, `workspace info`, `workspace doctor`, `workspace reset`, `bundle create`, `bundle restore`, `bundle merge`, `bundle combine`, `author`, and `version` — MUST NOT require `--author` or `NP_AUTHOR`, MUST accept and ignore them without validation, and MUST NOT apply them as query filters.

**NTPK-CLI-007:** Every executable command in Section 8 other than `workspace init` (`NTPK-WS-001`), `workspace doctor` (`NTPK-WS-002`), `bundle combine`, `author`, and `version` MUST resolve its target workspace to a canonical absolute `.np` path using `DiscoverWorkspace` (`CORE-ENV-003`) from the process's current working directory before opening the workspace:

1.  **Explicit `--workspace` / `NP_WORKSPACE`:** Inspect only that explicit path (passing any explicit `--prefix` / `NP_PREFIX` to `DiscoverWorkspace`):
    - fail with `prefix_mismatch` (exit `5`) if the workspace's prefix differs from `--prefix` / `NP_PREFIX`;
    - fail with `not_found` (exit `3`) if no `.np` entry exists at that path;
    - fail with `storage_error` (exit `1`) if an existing `.np` entry is a non-directory file or an unreadable, uninitialized, corrupted, or incompatible `.np/` directory.
2.  **Explicit `--prefix` / `NP_PREFIX` (No `--workspace`):** Verify that every caller-supplied ticket ID (across positional `<ticket_id>`, `--ticket`, `--source`, `--target`, `--parent`, `--tree`, `--related-to`, and any non-null `parent` supplied via `ticket create` or `ticket update`) and every caller-supplied comment ID (positional `<comment_id>`) carries that exact prefix (failing with `prefix_mismatch` and exit `5` otherwise), then pass that prefix to `DiscoverWorkspace` for prefix-aware upward traversal.
3.  **Inferred Prefix from Ticket or Comment IDs (Neither `--workspace` nor `--prefix`):** When the invocation supplies one or more ticket IDs or comment IDs (via positional `<ticket_id>` / `<comment_id>` or flags), verify that all supplied IDs share the same prefix (failing with `prefix_mismatch` and exit `5` otherwise), then pass that extracted prefix to `DiscoverWorkspace` so upward traversal skips readable `.np/` workspaces carrying other prefixes.
4.  **Nearest Workspace (Including Bundle Commands and `workspace reset`):** When neither `--workspace`, `--prefix`, nor any ticket or comment ID is supplied — explicitly including `workspace reset`, `bundle create`, `bundle restore`, and `bundle merge` — invoke `DiscoverWorkspace` with no prefix so upward traversal selects the nearest initialized `.np/` workspace. `bundle restore` and `bundle merge` MUST NOT infer a discovery prefix from the incoming bundle's header; any mismatch between the bundle's `prefix` and the resolved workspace's `prefix` MUST fail with `prefix_mismatch` (exit `5`).

**Rationale:** Discovering the nearest `.np/` workspace rather than jumping upward to a parent directory matching an incoming bundle's prefix prevents `bundle restore` or `bundle merge` from silently targeting an outer workspace when an operator accidentally supplies a bundle from another project inside a nested workspace.

**NTPK-CLI-008:** `--claim-token <token>` MUST exist solely as a leaf-command flag on the five claim-gated commands (`ticket delete`, `state close`, `state defer`, `state undefer`, and `claim release`). `--claim-token` MUST NOT be accepted at root or group level, MUST NOT read from any environment variable, and MUST be rejected as an unknown flag (`validation_error`, exit `2`) on all other commands (including `ticket update`, `claim break`, `state close-completed`, `rel *`, `label *`, and `comment add`). Whenever `--claim-token` is supplied on one of the five claim-gated commands (except in `state undefer --label` batch mode, which rejects `--claim-token` with `validation_error` and exit `2` per `NTPK-STATE-006`) — including an explicitly empty value `--claim-token ""` — its value MUST be passed as an opaque bearer token directly to `core` authorization without syntax validation (`CORE-ERR-004`), failing with `claim_conflict` (exit `4`) when mismatched or when supplied on an unclaimed ticket.

**NTPK-CLI-009:** All CLI subcommand names and flag names MUST use lowercase `kebab-case` (for example, `close-completed`, `claim-token`, `dry-run`, `stale-deferred-days`, `include-comments`, `include-closed`, `retain-claim`, `created-by`, `comment-author`, `related-to`). All CLI enum values and rendered domain tokens corresponding to `core` tokens defined in `CORE-TYPE-006`–`007`, `CORE-READY-002`–`003`, `CORE-TICKET-016`, `CORE-CRDT-002`, `CORE-CRDT-010`, and `CORE-DIAG-001`–`002` (for example, `delete`, `detach`, `dangling`, `open`, `deferred`, `closed`, `P0`–`P4`, `blocked_by`, `blocks`, `related_to`, all `reasons_not_ready` tokens, all diagnostic `check_id` / `category` / `severity` tokens, all merge conflict category and scalar field tokens, all audit `op_type` tokens, and all structural anomaly tokens) MUST use exact `core` spellings (exact lowercase, except `priority` input flags which accept `P0`–`P4`, `p0`–`p4`, and `0`–`4` per `CORE-TYPE-006` and display canonical `P0`–`P4`).

**NTPK-CLI-010:** `nitpicking` MUST NOT expose commands or flags that perform direct workspace-to-workspace merging (`MergeWorkspace`) or bypass the explicit child-handling guard required by `NTPK-TICKET-003`.

**NTPK-CLI-011:** Boolean flags, presence-only flags, repeatable flags, and dash-leading flag values MUST obey the following rules:

1.  **Two-State Boolean Option Flags:** Every two-state boolean option flag (`--claim`, `--retain-claim`, `--cascade`, `--dry-run`, `--overwrite`, `--include-comments`, `--include-closed`) MUST support `--<flag>` (`true`) and `--no-<flag>` (`false`). Passing both `--<flag>` and `--no-<flag>` in the same invocation MUST fail with `validation_error` (exit `2`). Implementations MAY additionally accept `--<flag>=true` and `--<flag>=false`.
2.  **Presence-Only Flags:** The five filter selector flags on `query list` (`--root`, `--claimed`, `--unclaimed`, `--ready`, `--not-ready`) are presence-only flags and do not take `--no-*` forms.
3.  **No Delimiter Splitting:** Each occurrence of a repeatable flag (`--label`, `--state`, `--priority`, and `--input` on `bundle combine`) MUST carry one value; implementations MUST NOT split flag values on commas or other delimiters.
4.  **Dash-Leading Values:** Every value-taking flag MUST accept `--flag=-value` for values beginning with `-` (for example, `nitpicking state close-completed --reason=-cleanup`, `nitpicking query list --created-by=-bot`, or `nitpicking author --seed=-x`).

### Input Freedom, Standard Streams, Human Output, and Exit-Code Taxonomy

**NTPK-IO-001:** Implementations SHOULD NOT require structured content (such as JSON, YAML, or TOML) piped on `stdin` for any `nitpicking` command. For commands accepting free-form or multi-field human content (`ticket create`, `ticket update`, `state close`, and `comment add`), implementations MUST provide a documented (`--help`-visible) mechanism that accepts single-line and multi-line values (and tri-state keep, replace, and clear semantics on `ticket update`); the choice of input mechanism (such as named flags, interactive terminal forms, `$EDITOR` templates, or file inputs) is implementation-defined. Implementations MAY prompt for interactive confirmation before executing destructive operations (such as `ticket delete`, `workspace reset`, or `bundle restore`); any additional flags introduced for content entry or confirmation handling MUST satisfy `NTPK-CLI-004` and MUST NOT bypass normative safety guards (`--children` on parent deletion and `--overwrite` on existing bundle output files).

**NTPK-IO-002:** On success (exit code `0`), every `nitpicking` command MUST write valid UTF-8 human-readable output conforming to The Unicode Standard (Version 16.0.0) to `stdout` and MUST write nothing to `stderr` (except that interactive authoring UI or confirmation prompts, when used during an invocation, MAY render to `stderr` or the controlling terminal while keeping `stdout` clean for the command's result). Visual layout, ANSI styling, TTY adaptation, and symbol choices for non-token display indicators (such as booleans) are implementation-defined.

**NTPK-IO-003:** On any failure (any non-zero exit code, except where a post-commit `stdout` write failure occurs per `NTPK-OPS-001`), `nitpicking` MUST write nothing to `stdout` and MUST write a non-empty, valid UTF-8 human-readable error message to `stderr` describing the failure cause. Specifically, `stderr` MUST include the expected and actual prefixes on any `prefix_mismatch` failure, all conflicting `ticket_id` values in sorted canonical order on any batch or descendant `claim_conflict` failure (`NTPK-TICKET-003`, `NTPK-STATE-002`, `NTPK-STATE-004`–`006`), and actionable guidance naming `--children` when omitted on parent deletion (`NTPK-TICKET-003`).

**NTPK-IO-004:** Every `nitpicking` invocation that terminates normally (rather than via an uncaught OS signal such as `SIGINT`, `SIGTERM`, or `SIGKILL`, which terminates with its platform signal status without guaranteeing `stderr` output while still preserving `NTPK-OPS-003` atomicity) MUST exit with a process exit code matching the taxonomy below:

| Exit Code | Failure Category / Outcome | Triggering Conditions |
| --- | --- | --- |
| `0` | Success | Command completed successfully (including bare `nitpicking`, `--help` / `-h`, group help, `--dry-run` previews, idempotent no-op mutations, `claim break` on an unclaimed ticket, empty query or claim lists, and `workspace doctor` runs that produce a diagnosis with findings). |
| `1` | `storage_error` | Unreadable, uninitialized, corrupted, tampered, or incompatible `.np/` workspace; missing or non-directory target directory on `workspace init`; unsupported bundle format version (`unsupported_version` per `NPB1-CONF-002` or `CORE-COMPAT-001`); duplicate `op_id` with differing semantic content during restore, merge, or combine; filesystem, directory-as-file, or output I/O failure; lock-contention timeout; or unexpected internal failure. |
| `2` | `validation_error` | CLI grammar and syntax errors (unknown command or flag, missing required positional argument, unexpected or excess positional argument, missing required flag, mutually exclusive flags/arguments, invalid UTF-8); missing or invalid required `[<prefix>]` / `--prefix` / `NP_PREFIX` on `workspace init`; missing or invalid required `--author` / `NP_AUTHOR`; missing or invalid authoring content fields; invalid prefixes, ticket IDs, comment IDs, fields, labels, priorities, states, reasons, timestamps, or options; missing `--children` on parent deletion; malformed or non-deterministic bundle bytes (`invalid_bundle` per `NPB1-CONF-002`) or invalid Causal Tree operations (`CORE-CRDT-007`–`008`, `CORE-CRDT-012`); and disallowed domain preconditions. |
| `3` | `not_found` | No matching `.np/` workspace found during discovery or explicit `--workspace` lookup (except `workspace doctor`, `NTPK-WS-002`–`003`); target or scoped ticket or comment does not exist or is deleted; or a supplied `<input_path>` / `--input <path>` bundle file does not exist. |
| `4` | `claim_conflict` | Ticket is already claimed on `claim acquire`; missing, mismatched, or unexpected `--claim-token` on a claim-gated command; claimed descendant blocking `ticket delete --children delete`; or claimed ticket blocking `--on-claimed fail` cascade, batch undeferral, or `state close-completed`. |
| `5` | `prefix_mismatch` | Supplied ticket ID prefix, comment ID prefix, `--prefix` / `NP_PREFIX`, or `bundle.prefix` differs from the target workspace's permanent prefix; multiple supplied ticket or comment IDs in one invocation carry different prefixes; or bundles passed to `bundle combine` do not all share the first input bundle's prefix. |
| `6` | `no_ready_ticket` | `nitpicking claim next` found zero ready leaf tickets matching the supplied filters in the resolved workspace. |
| `7` | `already_exists` | `workspace init` targeting a directory that already contains an initialized `.np/` workspace (`CORE-ENV-002`), or `bundle create` / `bundle combine` targeting an output file (`<output_path>`, default `<prefix>.npb`, or `--output <path>`) that already exists when `--overwrite` is not set. |

**NTPK-IO-005:** When multiple error conditions across different exit codes apply to a single invocation, `nitpicking` MUST evaluate failures in the following deterministic order:

1.  **Workspace-Independent CLI and Value Validation (`validation_error`, Exit `2`):** CLI grammar, unknown/missing/mutually exclusive flags or positional arguments, invalid UTF-8 in arguments, authoring content, or consumed environment variables, and all value validation requiring no workspace state (`CORE-TYPE-*`, `--children` token syntax, `--on-claimed` token syntax, `--expand` token syntax, non-empty `<input_path>`/`--input`/`--output` and non-empty `<output_path>` when supplied, non-empty `--workspace` on commands other than `bundle combine`, `author`, and `version`, required `[<prefix>]` / `--prefix` / `NP_PREFIX` on `workspace init`, and required `--author` / `NP_AUTHOR` per `NTPK-CLI-006`; opaque `--claim-token` is excluded per `NTPK-CLI-008`) MUST fail before filesystem inspection, workspace discovery, or state mutation.
2.  **Command-Specific Pipeline:**
    - For `author` and `version`: no filesystem or workspace inspection occurs (`NTPK-UTIL-001`–`002`).
    - For `workspace doctor`: proceed per `NTPK-WS-002`.
    - For `workspace init`: proceed per `CORE-ENV-001`–`002` (`storage_error` exit `1` for missing/non-directory target or corrupted/non-directory `.np`, `already_exists` exit `7` for an already initialized workspace).
    - For `bundle combine` (workspace-free): check `--output` destination guard (`storage_error` exit `1` if existing directory or missing parent directory, `already_exists` exit `7` if existing file without `--overwrite`), then read and decode each `--input` file in supplied order (`not_found` exit `3` if missing, `storage_error` exit `1` on directory, I/O failure, or `unsupported_version`, `validation_error` exit `2` on `invalid_bundle`), then apply `CORE-CRDT-012` validation (`storage_error` exit `1` unsupported version, `validation_error` exit `2` invalid prefix, `prefix_mismatch` exit `5`, `validation_error` exit `2` invalid operations/Causal Tree, `storage_error` exit `1` conflicting duplicate `op_id`).
    - For all other executable commands in Section 8:
        1.  When `--workspace` / `NP_WORKSPACE` is unset, check consistency between explicit `--prefix` / `NP_PREFIX` and any supplied ticket or comment IDs, or across multiple supplied IDs (`prefix_mismatch`, exit `5`, per `NTPK-CLI-007` steps 2–3).
        2.  Execute `DiscoverWorkspace` (`NTPK-CLI-007`) and `Open` (`not_found` exit `3`, `prefix_mismatch` exit `5`, or `storage_error` exit `1`).
        3.  For `bundle create`: resolve the destination output path (`<output_path>` if supplied, or `<prefix>.npb` in the current working directory using the opened workspace's permanent `prefix` if omitted), check the destination guard (`storage_error` exit `1` if existing directory or missing parent directory, `already_exists` exit `7` if existing file without `--overwrite`), then capture, encode, and atomically write the bundle.
        4.  For `bundle restore` and `bundle merge`: read `<input_path>` (`not_found` exit `3` if missing, `storage_error` exit `1` on directory or I/O failure), decode per `NPB1-CONF-002` (`storage_error` exit `1` on `unsupported_version`, `validation_error` exit `2` on `invalid_bundle`), then apply `CORE-CRDT-007` / `CORE-CRDT-008` validation (`storage_error` exit `1` unsupported version, `validation_error` exit `2` invalid prefix, `prefix_mismatch` exit `5`, `validation_error` exit `2` invalid operations/Causal Tree, `storage_error` exit `1` conflicting duplicate `op_id`).
        5.  For `ready`, `ticket`, `state`, `claim`, `query`, `rel`, `label`, `comment`, and `workspace info` / `fix` / `reset` commands: apply `CORE-ERR-004` steps 3–6 (`prefix_mismatch` exit `5`, `not_found` exit `3`, domain preconditions `validation_error` exit `2`, then local claim conflicts `claim_conflict` exit `4` — or `no_ready_ticket` exit `6` on `claim next`).

**NTPK-IO-006:** All text exchanged through CLI arguments, authoring inputs, consumed environment variables, `stdout`, and `stderr` MUST be valid UTF-8 sequences of Unicode scalar values conforming to The Unicode Standard (Version 16.0.0) and RFC 9839 Unicode Assignables where required by `CORE-TYPE-002`. Any invalid UTF-8 byte sequence in CLI arguments, authoring inputs, or consumed environment variables MUST fail with `validation_error` (exit `2`). Stored user-supplied strings MUST be emitted verbatim without silent Unicode normalization or case folding.

**NTPK-IO-007:** Every timestamp input accepted by `nitpicking` (`workspace doctor --reference-time`) MUST accept valid RFC 3339 timestamps carrying an explicit `Z` or `±HH:MM` offset at or after `1970-01-01T00:00:00Z` (floored toward `1970-01-01T00:00:00Z` to whole milliseconds per `CORE-TYPE-014`); malformed timestamps, `:60` leap seconds, and pre-1970 instants MUST fail with `validation_error` (exit `2`). Whenever `nitpicking` displays a timestamp (`created_at`, `claimed_at`, `wall_time`) on `stdout`, it MUST reflect the stored whole-millisecond UTC instant (`CORE-TYPE-014`), while the human-readable display format (such as RFC 3339 UTC, local time, or relative formatting) is implementation-defined.

**NTPK-IO-008:** A secret `claim_token` MUST be emitted solely on `stdout` of the exact command invocation that acquired the claim (`ticket create --claim`, `claim acquire`, or `claim next`). Every other command — explicitly including `claim list`, `claim break`, `claim release`, `ticket show`, `ticket history`, `query list`, `ticket delete`, and all `state *` commands — and every `stderr` error message MUST NEVER emit, display, or leak any secret `claim_token` value (`CORE-CLAIM-007`, `CORE-ERR-002`).

**NTPK-IO-009:** Wherever Section 8 specifies default ticket order, tickets MUST be ordered deterministically by:

1.  `priority` highest urgency first (`P0`, then `P1`, `P2`, `P3`, `P4`);
2.  canonical `ticket_id` ascending (unsigned UTF-8 byte order).

**NTPK-IO-010:** Any mutation whose underlying `core` operation is an idempotent no-op (`CORE-TICKET-025` — `ticket update` matching current exact state, `rel add` on an already-active edge, `rel remove` on an absent edge, `label set` with identical exact key casing and value, `label remove` on an absent key, `claim break` on an unclaimed ticket, or `workspace fix` when zero matching anomalies exist) MUST succeed with exit code `0` (empty `stderr`), emit a clear human-readable confirmation on `stdout`, and cause zero durable CRDT mutations.

### Pre-Effect Validation, Atomicity, Concurrency, and Interruption Safety

**NTPK-OPS-001:** Every workspace-mutating, claim-operating, or file-writing command (`ticket create`, `ticket update`, `ticket delete`, `state *`, `claim acquire`, `claim next`, `claim release`, `claim break`, `rel add`, `rel remove`, `label set`, `label remove`, `label propagate`, `comment add`, `workspace init`, `workspace fix`, `workspace reset`, `bundle create`, `bundle restore`, `bundle merge`, and `bundle combine`) MUST complete all validation (`NTPK-IO-005`) before modifying any durable workspace state, local claim state, or destination bundle file: any failure detected before commit MUST leave the workspace and any pre-existing destination file observably unchanged (`CORE-ERR-003`). Writing a bundle file (`bundle create`, `bundle combine`) MUST use atomic file replacement so that a write failure or interruption never leaves a truncated or partially written bundle at the destination output path (`<output_path>`, default `<prefix>.npb`, or `--output`). If writing the `stdout` summary fails after a workspace mutation or bundle file write has already committed, the committed effect stands and `nitpicking` MUST exit with code `1` (writing a human-readable error message to `stderr` if `stderr` is writable).

**NTPK-OPS-002:** Concurrent invocations of `nitpicking` (and concurrent invocations of other `core`-based tools) targeting the same `.np/` workspace MUST serialize mutations atomically via `core`'s concurrency guarantees (`CORE-CONC-001`–`004`), using `core`'s finite positive default lock-contention timeout, ensuring that at most one concurrent caller can acquire a claim on a given ticket and that lock-contention timeouts fail cleanly with `storage_error` (exit `1`) without corrupting persisted workspace data or local claims.

**NTPK-OPS-003:** Every `nitpicking` invocation MUST delegate durable and local-claim writes atomically to `core` and perform bundle file writes via atomic replacement so that unexpected termination or interruption (`SIGINT` / `SIGTERM`) either commits the complete change or leaves prior workspace state and pre-existing output files intact without corruption.

**NTPK-OPS-004:** Every `nitpicking` invocation MUST run synchronously to completion within a single process without spawning persistent background daemons, opening network connections, requiring user accounts, or installing or invoking version-control hooks.


## 8. Command Behavioral Contracts

Every command below honors all shared invocation, flag, stream, token-redaction, ordering, atomicity, and exit-code requirements in Section 7 in addition to its command-specific contract. Unless a requirement mandates a specific domain token or ordering, human-readable presentation (including layout, styling, boolean symbols, timestamp formatting, and prose wording) is implementation-defined provided all required information content is conveyed clearly.

### 8.1 Root Ready Queue (`nitpicking ready`)

#### `nitpicking ready`

Synopsis: `nitpicking ready [--label <filter>...] [shared-flags]`

**NTPK-READY-001:** `nitpicking ready` MUST accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`), invoke `core.ListReady` (`CORE-QUERY-003`), and exit `0` (empty `stderr`):

1.  When one or more ready leaf tickets match every supplied `--label` filter under AND semantics, `stdout` MUST display every matching ticket in default ticket order (`NTPK-IO-009`), showing at minimum each ticket's canonical `ticket_id`, `priority`, and `title`.
2.  When zero ready leaf tickets match, `stdout` MUST NOT display any ticket IDs and SHOULD indicate that no ready tickets matched.

### 8.2 Ticket Commands (`nitpicking ticket`)

#### `nitpicking ticket create`

Synopsis: `nitpicking ticket create [--claim | --no-claim] [content-input] [shared-flags]`

**NTPK-TICKET-004:** `nitpicking ticket create` MUST require a valid acting caller identity (`NTPK-CLI-006`), accept optional two-state `--claim` / `--no-claim` (default `false`, per `NTPK-CLI-011`), and accept ticket content via an implementation-defined mechanism (`NTPK-IO-001`) supporting all fields below (validating each field against `CORE-TYPE-*` and failing with `validation_error` and exit `2` on missing required fields or invalid values):

- `title` (required non-empty string, `CORE-TYPE-008`),
- `description` (optional string, supporting multi-line values; defaults to `""`),
- `acceptance_criteria` (optional string, supporting multi-line values; defaults to `""`),
- `priority` (optional value matching `CORE-TYPE-006`: `P0`–`P4`, `p0`–`p4`, or `0`–`4`; defaults to `P2`),
- `state` (optional value: `open` or `deferred`, defaulting to `open`; `closed` MUST fail with `validation_error` and exit `2`),
- `parent` (optional canonical or valid ticket ID; absent creates a root ticket; when supplied, follows `CORE-TICKET-006` and participates in prefix-aware discovery per `NTPK-CLI-007`),
- `labels` (optional collection of workspace-owned `key:value` pairs satisfying `CORE-TYPE-011`–`012`; duplicate keys under ASCII case-insensitive comparison MUST fail with `validation_error` and exit `2`; defaults to empty).

**NTPK-TICKET-005:** On success, `nitpicking ticket create` MUST persist the ticket atomically via `core.CreateTicket` (`CORE-TICKET-001`–`003`) and exit `0` (empty `stderr`):

1.  When `--claim` is `false`, `stdout` MUST display at minimum the newly generated canonical `ticket_id` and `created_at` (`NTPK-IO-007`).
2.  When `--claim` is `true`, `nitpicking ticket create` MUST atomically create the ticket and acquire an active local claim on it for the acting caller identity, and `stdout` MUST display at minimum the canonical `ticket_id`, `created_at`, `claimed_at`, and the one-time secret `claim_token` (`NTPK-IO-008`).

#### `nitpicking ticket show`

Synopsis: `nitpicking ticket show <ticket_id> [--include-comments | --no-include-comments] [shared-flags]`

**NTPK-TICKET-001:** `nitpicking ticket show` MUST require positional `<ticket_id>`, accept optional two-state `--include-comments` / `--no-include-comments` (default `false`, per `NTPK-CLI-011`), invoke `core.GetTicket` (`CORE-QUERY-001`), fail with `not_found` (exit `3`) if `<ticket_id>` does not exist or is deleted, and on success exit `0` (empty `stderr`) writing complete human-readable ticket detail to `stdout` containing at minimum (while omitting all `claim_token` values per `NTPK-IO-008`):

1.  Canonical `ticket_id`, `title`, `priority`, `state`, creating `author`, `created_at` (`NTPK-IO-007`), and `child_count`.
2.  `description` (when non-empty) and `acceptance_criteria` (when non-empty).
3.  `parent` canonical ID (when non-null).
4.  Every attached label `key:value` pair, ordered by lowercase ASCII case-folded key ascending in unsigned ASCII byte order.
5.  Computed `ready` status and, whenever `ready` is `false`, every active `reasons_not_ready` condition token in canonical order (`CORE-READY-002`, `CORE-READY-003`).
6.  Claim status and, whenever claimed, `claim_author` and `claimed_at` (`NTPK-IO-007`).
7.  Active `blocked_by`, `blocks`, and `related_to` relationships clearly distinguished by relationship type (omitting deleted targets, with each type's target IDs ordered by canonical `ticket_id` ascending).
8.  All `comments` in chronological order (`CORE-CRDT-005`), displaying each comment's canonical `comment_id` (`CORE-TYPE-018`), `author`, and `created_at` (`NTPK-IO-007`) by default (omitting comment bodies when `--include-comments` is `false`), and additionally displaying each comment's `body` when `--include-comments` is `true`.

#### `nitpicking ticket update`

Synopsis: `nitpicking ticket update <ticket_id> [content-input] [shared-flags]`

**NTPK-TICKET-006:** `nitpicking ticket update` MUST require positional `<ticket_id>` and a valid acting caller identity (`NTPK-CLI-006`), accept partial field updates over `title`, `description`, `acceptance_criteria`, `priority`, and `parent` via an implementation-defined mechanism (`NTPK-IO-001`), and invoke `core.UpdateTicket` (`CORE-TICKET-004`–`006`):

1.  Invoking `ticket update` with zero fields specified to update or clear MUST fail with `validation_error` (exit `2`).
2.  Unspecified fields MUST remain unchanged; `description`, `acceptance_criteria`, and `parent` MUST each support setting a new value (multi-line for `description` and `acceptance_criteria`) as well as explicitly clearing the field (`""` for `description`/`acceptance_criteria`, `null` for `parent`). Attempting to clear non-nullable `title` or `priority` MUST fail with `validation_error` (exit `2`).
3.  A supplied non-null `parent` participates in prefix-aware discovery (`NTPK-CLI-007`) and enforces hierarchy preconditions (`CORE-TICKET-006`).
4.  Updating a claimed ticket MUST succeed without a claim token (`CORE-TICKET-005`), and `--claim-token` MUST be rejected as an unknown flag (`NTPK-CLI-008`).
5.  Missing or deleted `<ticket_id>` MUST fail with `not_found` (exit `3`).
6.  On success (including idempotent no-op patches per `NTPK-IO-010`), `nitpicking ticket update` MUST exit `0` (empty `stderr`) and confirm the update to `<ticket_id>` on `stdout`.

#### `nitpicking ticket delete`

Synopsis: `nitpicking ticket delete <ticket_id> [--children <delete|detach|dangling>] [--claim-token <token>] [shared-flags]`

**NTPK-TICKET-002:** `nitpicking ticket delete` MUST require positional `<ticket_id>` and a valid acting caller identity (`NTPK-CLI-006`), accept optional `--children <delete|detach|dangling>` (rejecting any other value with `validation_error` and exit `2` before workspace discovery) and optional opaque `--claim-token <token>` (`NTPK-CLI-008`), and invoke `core.DeleteTicket` (`CORE-TICKET-015`–`017`) on tickets in any state (`open`, `deferred`, or `closed`):

1.  If `<ticket_id>` does not exist or is deleted, it MUST fail with `not_found` (exit `3`).
2.  If `<ticket_id>` holds an active local claim and `--claim-token` is absent or mismatched, or if `<ticket_id>` is unclaimed and `--claim-token` is supplied, it MUST fail with `claim_conflict` (exit `4`) without mutating state and without leaking any `claim_token`.
3.  If `<ticket_id>` is a leaf ticket (zero non-deleted children), any valid `--children` value MAY be supplied and MUST be ignored cleanly.
4.  Upon deletion, `<ticket_id>` (and any deleted descendants) MUST become permanently invisible across all user-visible queries and views while removing any active local claims held on deleted tickets and preserving internal CRDT tombstones behind the scenes (`CORE-TICKET-017`).
5.  On success (exit `0`, empty `stderr`), `stdout` MUST confirm permanent deletion of the canonical `<ticket_id>` and, whenever the deleted ticket had one or more non-deleted children (`NTPK-TICKET-003`), clearly report the applied child-handling mode (`delete`, `detach`, or `dangling`).

**NTPK-TICKET-003:** When `<ticket_id>` has one or more non-deleted children, `nitpicking ticket delete` MUST enforce explicit child handling (`CORE-TICKET-016`):

1.  If `--children` is omitted, it MUST fail with `validation_error` (exit `2`) without mutating state and write an error message to `stderr` indicating that `--children` (`delete`, `detach`, or `dangling`) is required.
2.  `--children delete` MUST atomically delete `<ticket_id>` and all non-deleted descendants (terminating safely on cycles); if any non-deleted descendant holds an active local claim, it MUST fail atomically with `claim_conflict` (exit `4`) naming every conflicting claimed descendant `ticket_id` in sorted canonical order on `stderr` without modifying any ticket or claim.
3.  `--children detach` MUST atomically clear `parent` on every direct non-deleted child (succeeding even when a child is claimed per `CORE-TICKET-005`) and permanently delete `<ticket_id>`.
4.  `--children dangling` MUST permanently delete only `<ticket_id>`, leaving every direct child untouched with its dangling `parent` reference.

#### `nitpicking ticket history`

Synopsis: `nitpicking ticket history <ticket_id> [shared-flags]`

**NTPK-TICKET-007:** `nitpicking ticket history` MUST require positional `<ticket_id>`, invoke `core.GetHistory` (`CORE-TICKET-024`), fail with `not_found` (exit `3`) if `<ticket_id>` does not exist or is deleted, and on success exit `0` (empty `stderr`) writing the immutable durable audit trail to `stdout` in deterministic operation-stamp order (`CORE-CRDT-004`), excluding all local claim acquisitions, releases, and breaks (`CORE-TICKET-024`, `CORE-CLAIM-002`). For every audit entry, `stdout` MUST display at minimum:

1.  `op_id`, exact `op_type` token (`ticket_create`, `field_update`, `state_set`, `label_set`, `label_remove`, `rel_add`, `rel_remove`, `comment_add` per `CORE-CRDT-002`), `author`, and `wall_time` (`NTPK-IO-007`).
2.  The operation's semantic payload matching `CORE-CRDT-002` and `CORE-CRDT-005` (created field values on `ticket_create`; `field` token and value on `field_update`; target `state` token on `state_set`; `key` and `value` on `label_set` or `key` on `label_remove`; `rel_type` token and canonical `target_id` on `rel_add`/`rel_remove` with incoming edge projection per `CORE-CRDT-005`; and `comment_id` and `body` on `comment_add`).

#### `nitpicking ticket progress`

Synopsis: `nitpicking ticket progress <ticket_id> [shared-flags]`

**NTPK-TICKET-008:** `nitpicking ticket progress` MUST require positional `<ticket_id>`, invoke `core.GetDescendantProgress` (`CORE-QUERY-011`), fail with `not_found` (exit `3`) if `<ticket_id>` does not exist or is deleted, and on success exit `0` (empty `stderr`) writing descendant progress to `stdout` containing at minimum canonical `ticket_id`, non-deleted descendant counts for `open`, `deferred`, `closed`, and `total`, and `descendants_closed` status.

### 8.3 State Transition Commands (`nitpicking state`)

#### Shared State Transition Rules (`close`, `defer`, `undefer`)

**NTPK-STATE-003:** Every `nitpicking state` transition subcommand (`close`, `defer`, `undefer`) MUST enforce the following shared rules:

1.  Require a valid acting caller identity (`NTPK-CLI-006`).
2.  Enforce irreversible closure, disallow same-state transitions (`CORE-TICKET-008`), and keep ticket states independent by default (`CORE-TICKET-007`).
3.  For a claimed target ticket named by `<ticket_id>` (whether or not `--cascade` is set), require its matching `--claim-token <token>` (`CORE-TICKET-010`, checked before any `--cascade` descendant claim scan under `CORE-TICKET-012`) and release the claim automatically unless `--retain-claim` is set.
4.  For an unclaimed target ticket named by `<ticket_id>` (whether or not `--cascade` is set), setting `--retain-claim` MUST fail with `validation_error` (exit `2`) and passing `--claim-token` MUST fail with `claim_conflict` (exit `4`) (`CORE-TICKET-010`; `validation_error` takes precedence if both are supplied per `CORE-ERR-004`). Passing `--no-retain-claim` sets retain-claim to `false` and succeeds on an unclaimed ticket.
5.  On success (exit `0`, empty `stderr`), `stdout` MUST list every transitioned `ticket_id` in sorted canonical order (or clearly indicate zero tickets were transitioned in empty batch undeferral) and, whenever claimed tickets were skipped under `--on-claimed skip`, list every skipped `ticket_id` in sorted canonical order without leaking any `claim_token` (`NTPK-IO-008`).

#### `nitpicking state close`

Synopsis: `nitpicking state close <ticket_id> [--claim-token <token>] [--retain-claim | --no-retain-claim] [--cascade | --no-cascade] [--on-claimed <fail|skip>] [content-input] [shared-flags]`

**NTPK-STATE-004:** `nitpicking state close` MUST require positional `<ticket_id>` and a valid non-empty closing reason (`CORE-TYPE-013`, supporting multi-line text) supplied via an implementation-defined mechanism (`NTPK-IO-001`), and invoke `core.TransitionState` (`target_state: "closed"`, `CORE-TICKET-008`–`012`):

1.  The closing reason MUST be recorded atomically as a comment on every closed ticket (`CORE-TICKET-009`, `CORE-TICKET-011`).
2.  When `--cascade` is set, `--on-claimed` (default `fail`; valid values `fail` and `skip`, mapped to `core` `claim_mode` values `fail_on_claimed` and `skip_claimed` respectively; any other value fails with `validation_error` and exit `2`) governs claimed same-state descendants per `CORE-TICKET-012`. Under `--on-claimed fail`, any claimed same-state descendant MUST fail atomically with `claim_conflict` (exit `4`) naming every conflicting descendant `ticket_id` in sorted canonical order on `stderr`.
3.  Passing `--on-claimed` when `--cascade` is absent or `--no-cascade` is set MUST fail with `validation_error` (exit `2`).
4.  Attempting to close an already `closed` ticket MUST fail with `validation_error` (exit `2`).

#### `nitpicking state close-completed`

Synopsis: `nitpicking state close-completed --reason <text> [--label <filter>...] [--on-claimed <fail|skip>] [--dry-run | --no-dry-run] [shared-flags]`

**NTPK-STATE-001:** `nitpicking state close-completed` MUST require `--reason <text>` (`CORE-TYPE-013`) and a valid acting caller identity (`NTPK-CLI-006`), accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`, AND semantics), optional `--on-claimed <fail|skip>` (default `fail`; mapped to `core` `claim_mode` values `fail_on_claimed` and `skip_claimed` respectively; any other value fails with `validation_error` and exit `2`), and optional `--dry-run | --no-dry-run` (default `false`), validate all parameters even when `--dry-run` is `true`, and invoke `core.CloseCompleted` (`CORE-TICKET-013`) using single-pass selection of `open` tickets whose `reasons_not_ready` already contains `descendants_closed` prior to the call.

**NTPK-STATE-002:** Executing `nitpicking state close-completed` (`NTPK-STATE-001`) MUST observe the following dry-run, execution, and reporting rules:

1.  **Dry-Run Preview (`--dry-run`):** MUST leave workspace state and local claims completely unmodified, MUST NOT fail on claimed candidates regardless of `--on-claimed` (`CORE-TICKET-013`), and MUST exit `0` (empty `stderr`) writing a human-readable preview to `stdout` that clearly indicates dry-run mode, lists every matched candidate `ticket_id` in sorted canonical order (or clearly indicates zero matches), and identifies every claimed candidate `ticket_id` in sorted canonical order (without leaking any `claim_token`).
2.  **Execution (`--no-dry-run` or Omitted):** Under `--on-claimed fail`, if any matched ticket holds an active local claim, MUST fail atomically with `claim_conflict` (exit `4`) naming every conflicting claimed `ticket_id` in sorted canonical order on `stderr` without modifying any ticket or claim. Under `--on-claimed skip`, MUST atomically close all unclaimed matches with `--reason` as an atomic comment on each closed ticket and leave claimed matches untouched.
3.  **Execution Output:** On successful execution (exit `0`, empty `stderr`), `stdout` MUST list every closed `ticket_id` in sorted canonical order (or clearly indicate zero tickets were closed) and, whenever claimed tickets were skipped under `--on-claimed skip`, list every skipped `ticket_id` in sorted canonical order.

#### `nitpicking state defer`

Synopsis: `nitpicking state defer <ticket_id> [--claim-token <token>] [--retain-claim | --no-retain-claim] [--cascade | --no-cascade] [--on-claimed <fail|skip>] [shared-flags]`

**NTPK-STATE-005:** `nitpicking state defer` MUST require positional `<ticket_id>`, invoke `core.TransitionState` (`target_state: "deferred"`, `CORE-TICKET-008`–`012`), and apply `--claim-token`, `--retain-claim` / `--no-retain-claim`, `--cascade` / `--no-cascade`, and `--on-claimed` identically to `NTPK-STATE-003` and `NTPK-STATE-004` (failing with `validation_error` and exit `2` if `--on-claimed` is passed without `--cascade` or if `<ticket_id>` is not currently `open`).

#### `nitpicking state undefer`

Synopsis: `nitpicking state undefer (<ticket_id> | --label <filter>...) [--claim-token <token>] [--retain-claim | --no-retain-claim] [--cascade | --no-cascade] [--on-claimed <fail|skip>] [shared-flags]`

**NTPK-STATE-006:** `nitpicking state undefer` MUST support two mutually exclusive selection forms — an optional positional `[<ticket_id>]` or repeatable `--label <filter>...` (failing with `validation_error` and exit `2` if neither positional `<ticket_id>` nor `--label` is provided, or if both are provided):

1.  **Single-Ticket Mode (`<ticket_id>`):** Delegates to `core.TransitionState` (`target_state: "open"`, `CORE-TICKET-008`–`012`), honoring `--claim-token`, `--retain-claim` / `--no-retain-claim`, `--cascade` / `--no-cascade`, and `--on-claimed` (failing with `validation_error` and exit `2` if `--on-claimed` is passed without `--cascade`, or if `<ticket_id>` is not currently `deferred`).
2.  **Label Batch Mode (`--label <filter>...`):** Delegates to `core.BatchUndefer` (`CORE-TICKET-014`), supporting `--cascade` / `--no-cascade` and `--on-claimed` (default `fail`; valid values `fail` and `skip`, mapped to `core` `claim_mode` values `fail_on_claimed` and `skip_claimed`; valid with or without `--cascade`). Passing `--claim-token`, `--retain-claim`, or `--no-retain-claim` in label batch mode MUST fail with `validation_error` (exit `2`). Under `--on-claimed fail`, any conflicting claimed ticket MUST fail atomically with `claim_conflict` (exit `4`) naming every conflicting `ticket_id` in sorted canonical order on `stderr`. When `--label` filters match zero `deferred` tickets, `nitpicking state undefer` MUST exit `0` (empty `stderr`) and report that zero tickets were undeferred without displaying ticket IDs.

### 8.4 Local Claim Commands (`nitpicking claim`)

#### `nitpicking claim list`

Synopsis: `nitpicking claim list [--state <open|deferred|closed>...] [--label <filter>...] [--priority <P0..P4>...] [shared-flags]`

**NTPK-CLAIM-001:** `nitpicking claim list` MUST invoke `core.ListTickets` (`CORE-QUERY-002`) with `claimed: true`, combining all distinct filter dimensions and all repeated `--label` filters (`CORE-TYPE-017`) under AND semantics — while repeated `--state` values (`open`, `deferred`, `closed` per `CORE-TYPE-007`) match any listed state (OR / set membership) and repeated `--priority` values (`P0`–`P4`, `p0`–`p4`, or `0`–`4` per `CORE-TYPE-006`) match any listed priority (OR / set membership) — and exit `0` (empty `stderr`):

1.  When matching claimed tickets exist, `stdout` MUST display every matching ticket in default ticket order (`NTPK-IO-009`), showing at minimum each ticket's canonical `ticket_id`, `priority`, `state`, `title`, `claim_author`, and `claimed_at` (`NTPK-IO-007`), while omitting all secret `claim_token` values (`NTPK-IO-008`).
2.  When zero claimed tickets match, `stdout` MUST NOT display any ticket IDs and SHOULD indicate that no active claims matched.

#### `nitpicking claim acquire`

Synopsis: `nitpicking claim acquire <ticket_id> [--label <filter>...] [shared-flags]`

**NTPK-CLAIM-003:** `nitpicking claim acquire` MUST require positional `<ticket_id>` and a valid acting caller identity (`NTPK-CLI-006`), accept zero or more repeatable `--label <filter>` guardrail filters (`CORE-TYPE-017`), and invoke `core.ClaimByID` (`CORE-CLAIM-003`). Missing or deleted tickets MUST fail with `not_found` (exit `3`), unmatched `--label` guardrails MUST fail with `validation_error` (exit `2`), and already-claimed tickets MUST fail with `claim_conflict` (exit `4`). On success (exit `0`, empty `stderr`), `stdout` MUST display at minimum the canonical `ticket_id`, `claimed_at` (`NTPK-IO-007`), and the one-time secret `claim_token` (`NTPK-IO-008`).

#### `nitpicking claim next`

Synopsis: `nitpicking claim next [--label <filter>...] [shared-flags]`

**NTPK-CLAIM-004:** `nitpicking claim next` MUST require a valid acting caller identity (`NTPK-CLI-006`), accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`), and invoke `core.ClaimNextReady` (`CORE-CLAIM-004`) to atomically claim the first ready leaf ticket matching all filters in default ticket order (`NTPK-IO-009`). On success (exit `0`, empty `stderr`), `stdout` MUST display at minimum the claimed canonical `ticket_id`, `claimed_at` (`NTPK-IO-007`), and the one-time secret `claim_token` (`NTPK-IO-008`). If no matching ready ticket exists in the resolved workspace, `nitpicking claim next` MUST map `ClaimNextReady`'s `not_found` outcome to `no_ready_ticket` and exit with code `6` (writing a diagnostic to `stderr` and nothing to `stdout`, distinct from exit `3` `not_found` when no workspace is found).

#### `nitpicking claim release`

Synopsis: `nitpicking claim release <ticket_id> --claim-token <token> [shared-flags]`

**NTPK-CLAIM-005:** `nitpicking claim release` MUST require positional `<ticket_id>` and `--claim-token <token>` (`NTPK-CLI-008`), MUST NOT require `--author` / `NP_AUTHOR` (`NTPK-CLI-006`), and MUST invoke `core.ReleaseClaim` (`CORE-CLAIM-005`). Missing or deleted tickets MUST fail with `not_found` (exit `3`); unclaimed tickets or mismatched tokens MUST fail with `claim_conflict` (exit `4`). On success (exit `0`, empty `stderr`), `stdout` MUST confirm that the claim on canonical `<ticket_id>` was released without emitting any `claim_token` (`NTPK-IO-008`).

#### `nitpicking claim break`

Synopsis: `nitpicking claim break <ticket_id> [shared-flags]`

**NTPK-CLAIM-002:** `nitpicking claim break` MUST require positional `<ticket_id>`, MUST NOT require `--author` / `NP_AUTHOR` (`NTPK-CLI-006`), MUST reject `--claim-token` as an unknown flag (`NTPK-CLI-008`), and MUST invoke `core.BreakClaim` (`CORE-CLAIM-006`):

1.  If `<ticket_id>` does not exist or is deleted, it MUST fail with `not_found` (exit `3`).
2.  If `<ticket_id>` held an active local claim, it MUST atomically remove that claim without requiring its `claim_token`, exit `0` (empty `stderr`), and report on `stdout` the canonical `ticket_id`, that the claim was broken, and the prior claim's `claim_author` and `claimed_at` (`NTPK-IO-007`), without emitting any `claim_token` (`NTPK-IO-008`).
3.  If `<ticket_id>` had no active local claim, it MUST succeed idempotently with exit `0` (empty `stderr`) and clearly report on `stdout` that `<ticket_id>` had no active claim.

### 8.5 Query and Search Commands (`nitpicking query`)

#### `nitpicking query list`

Synopsis: `nitpicking query list [--state <open|deferred|closed>...] [--label <filter>...] [--priority <P0..P4>...] [--parent <ticket_id> | --root] [--claimed | --unclaimed] [--ready | --not-ready] [--created-by <author>] [shared-flags]`

**NTPK-QUERY-001:** `nitpicking query list` MUST invoke `core.ListTickets` (`CORE-QUERY-002`) combining all distinct filter dimensions and all repeated `--label` filters under AND semantics — while repeated `--state` values match any listed state (OR / set membership) and repeated `--priority` values match any listed priority (OR / set membership) — and exit `0` (empty `stderr`):

1.  `--state` is repeatable (`open`, `deferred`, `closed`; omitted means unfiltered).
2.  `--label` is repeatable (`key:value` or `key:*` per `CORE-TYPE-017`; repeated values combine under AND semantics).
3.  `--priority` is repeatable (`P0`–`P4`, `p0`–`p4`, or `0`–`4` per `CORE-TYPE-006`; omitted means unfiltered).
4.  `--parent <ticket_id>` (direct non-deleted children of `<ticket_id>`; a valid same-prefix unknown or deleted `<ticket_id>` matches zero tickets per `CORE-QUERY-002`) and `--root` (tickets whose `parent` is absent; tickets with a dangling `parent` are not roots) are mutually exclusive; supplying both MUST fail with `validation_error` (exit `2`).
5.  `--claimed` and `--unclaimed` are mutually exclusive; supplying both MUST fail with `validation_error` (exit `2`).
6.  `--ready` and `--not-ready` are mutually exclusive; supplying both MUST fail with `validation_error` (exit `2`).
7.  `--created-by <author>` MUST satisfy `CORE-TYPE-010`, filters by the ticket's creating author, and MUST remain independent of `--author` / `NP_AUTHOR` (`NTPK-CLI-006`).
8.  When matching tickets exist, `stdout` MUST display every matching ticket in default ticket order (`NTPK-IO-009`), showing at minimum each ticket's canonical `ticket_id`, `priority`, `state`, readiness status, claimed status, and `title` (omitting all `claim_token` values per `NTPK-IO-008`). When zero tickets match, `stdout` MUST NOT display any ticket IDs and SHOULD indicate that no tickets matched.

#### `nitpicking query blocked`

Synopsis: `nitpicking query blocked [--label <filter>...] [shared-flags]`

**NTPK-QUERY-003:** `nitpicking query blocked` MUST accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`), invoke `core.ListBlocked` (`CORE-QUERY-004`), and exit `0` (empty `stderr`):

1.  When matching open blocked tickets exist, `stdout` MUST display every matching ticket in default ticket order (`NTPK-IO-009`), showing at minimum each ticket's canonical `ticket_id`, `priority`, `title`, claimed status, and its deduplicated `direct_blocker_ids` and `inherited_blocker_ids` (each ordered by canonical `ticket_id` ascending and clearly distinguished by direct versus inherited origin).
2.  When zero blocked tickets match, `stdout` MUST NOT display any ticket IDs and SHOULD indicate that no blocked tickets matched.

#### `nitpicking query closable`

Synopsis: `nitpicking query closable [--label <filter>...] [shared-flags]`

**NTPK-QUERY-004:** `nitpicking query closable` MUST accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`) and select all non-deleted `open` tickets whose `reasons_not_ready` contains `descendants_closed` (`CORE-READY-003`) and that satisfy every supplied `--label` filter under AND semantics (including claimed `open` parents), exiting `0` (empty `stderr`):

1.  When matching closable parent tickets exist, `stdout` MUST display every matching ticket in default ticket order (`NTPK-IO-009`), showing at minimum each ticket's canonical `ticket_id`, `priority`, `state`, claimed status, and `title`.
2.  When zero closable parent tickets match, `stdout` MUST NOT display any ticket IDs and SHOULD indicate that no closable tickets matched.

#### `nitpicking query search`

Synopsis: `nitpicking query search <query> [--include-comments | --no-include-comments] [--state <open|deferred|closed>...] [--label <filter>...] [shared-flags]`

**NTPK-QUERY-005:** `nitpicking query search` MUST require positional `<query>` (failing with `validation_error` and exit `2` if empty or whitespace-only per `CORE-QUERY-005`), default `--include-comments` to `false`, combine `--state` (repeated values matching any listed state under OR / set-membership semantics) and repeatable `--label` filters (combining under AND semantics) with each other under AND semantics, invoke `core.SearchTickets` (`CORE-QUERY-005`, with no implicit result limit or pagination), and exit `0` (empty `stderr`):

1.  When matching tickets exist, `stdout` MUST display every matching ticket showing at minimum each ticket's canonical `ticket_id`, `priority`, `state`, readiness status, claimed status, and `title`. Result ordering is implementation-defined (default ticket order `NTPK-IO-009` is recommended when no relevance score distinguishes two matches).
2.  When zero tickets match, `stdout` MUST NOT display any ticket IDs and SHOULD indicate that no tickets matched.

#### `nitpicking query tally`

Synopsis: `nitpicking query tally [shared-flags]`

**NTPK-QUERY-002:** `nitpicking query tally` MUST resolve and open the target workspace (`NTPK-CLI-007`), invoke `core.GetTally` (`CORE-QUERY-013`), and exit `0` (empty `stderr`) writing a human-readable workspace summary to `stdout` containing at minimum:

1.  The total count of non-deleted tickets.
2.  Counts for each of the three states (`open`, `deferred`, and `closed`).
3.  The `ready` ticket count.
4.  The total `claimed` ticket count across all states (`open`, `deferred`, and `closed`).
5.  Every `reasons_not_ready` condition token (`CORE-READY-002`, `CORE-READY-003`) whose count is greater than `0`, paired with its exact count, clearly distinguishing total `claimed` across all states from the `reasons_not_ready` `claimed` count of claimed `open` tickets (implementations MAY additionally display zero-count tokens).

### 8.6 Relationship and Hierarchy Commands (`nitpicking rel`)

#### `nitpicking rel add`

Synopsis: `nitpicking rel add --source <ticket_id> --type <blocked_by|blocks|related_to> --target <ticket_id> [shared-flags]`

**NTPK-REL-002:** `nitpicking rel add` MUST require `--source <ticket_id>`, `--type <blocked_by|blocks|related_to>`, `--target <ticket_id>`, and a valid acting caller identity (`NTPK-CLI-006`), invoke `core.AddRelationship` (`CORE-TICKET-018`–`019`, succeeding idempotently per `NTPK-IO-010` without requiring claims), exit `0` (empty `stderr`), and confirm the relationship (`--source`, `--type`, `--target`) on `stdout`.

#### `nitpicking rel remove`

Synopsis: `nitpicking rel remove --source <ticket_id> --type <blocked_by|blocks|related_to> --target <ticket_id> [shared-flags]`

**NTPK-REL-003:** `nitpicking rel remove` MUST require `--source <ticket_id>`, `--type <blocked_by|blocks|related_to>`, `--target <ticket_id>`, and a valid acting caller identity (`NTPK-CLI-006`), invoke `core.RemoveRelationship` (`CORE-TICKET-018`–`019`, succeeding idempotently per `NTPK-IO-010` without requiring claims), exit `0` (empty `stderr`), and confirm the removal (`--source`, `--type`, `--target`) on `stdout`.

#### `nitpicking rel summary`

Synopsis: `nitpicking rel summary [--include-closed | --no-include-closed] [shared-flags]`

**NTPK-REL-004:** `nitpicking rel summary` MUST default `--include-closed` to `false`, compute the active relationship summary over the visible vertex set — all non-deleted `open` and `deferred` tickets when `--include-closed` is `false`, or all non-deleted tickets (`open`, `deferred`, and `closed`) per `core.GetRelationshipSummary` (`CORE-QUERY-008`) when `--include-closed` is `true` — and exit `0` (empty `stderr`) writing a human-readable topology summary to `stdout` containing at minimum:

1.  **Hierarchies:** Every weakly connected component over visible tickets participating in at least one retained `parent` edge (active visible edges plus genuinely dangling `parent` edges; omitting `parent` edges pointing to an existing `closed` ticket excluded when `--include-closed` is `false`), ordered by smallest canonical visible member ID, showing every visible member ID, parent-child structure, and explicit indicators whenever a component has a `dangling_parent` (with the dangling parent ID) or `parent_cycle`.
2.  **Blocking Chains:** Every weakly connected component over visible tickets participating in retained active `blocked_by` edges (both endpoints visible), ordered by smallest canonical member ID, showing directional blocking edges and an explicit `blocker_cycle` indicator whenever a directed cycle exists in the component.
3.  **Related Clusters:** Every connected component over visible tickets participating in retained active symmetric `related_to` edges (both endpoints visible), ordered by smallest canonical member ID, showing every member ID in sorted canonical order.

#### `nitpicking rel graph`

Synopsis: `nitpicking rel graph [--include-closed | --no-include-closed] [shared-flags]`

**NTPK-REL-005:** `nitpicking rel graph` MUST default `--include-closed` to `false`, invoke `core.GetGraph` (`CORE-QUERY-012`), filter to the visible vertex set — all non-deleted `open` and `deferred` tickets when `--include-closed` is `false`, or all non-deleted tickets (`open`, `deferred`, and `closed`) when `--include-closed` is `true` — and exit `0` (empty `stderr`) writing a human-readable graph view to `stdout` containing at minimum:

1.  Every visible ticket node ordered by canonical `ticket_id` ascending, showing canonical `ticket_id`, `priority`, `state`, claimed status, and `title` (dangling `parent` target IDs MUST NOT appear as ticket nodes).
2.  Every retained active edge clearly distinguished by type (`parent`, `blocked_by`, and canonical symmetric `related_to`): `parent` edges targeting visible tickets or genuinely dangling targets (explicitly marking dangling targets and omitting `parent` edges to excluded `closed` tickets when `--include-closed` is `false`), plus `blocked_by` and `related_to` edges where both endpoints are in the visible vertex set.

#### `nitpicking rel tree`

Synopsis: `nitpicking rel tree --ticket <ticket_id> [--expand <target|siblings|all>] [shared-flags]`

**NTPK-REL-001:** `nitpicking rel tree` MUST require `--ticket <ticket_id>`, accept optional `--expand <target|siblings|all>` (default `target`; any other value MUST fail with `validation_error` and exit `2` before workspace discovery), invoke `core.GetTicketTree` (`CORE-QUERY-009`), fail with `not_found` (exit `3`) if `<ticket_id>` does not exist or is deleted, and on success exit `0` (empty `stderr`) writing a cycle-safe human-readable hierarchy tree to `stdout` containing at minimum:

1.  Every displayed node's canonical `ticket_id`, `priority`, `state`, and `title`, arranged in depth-first hierarchy order with children and siblings at every level ordered in default ticket order (`NTPK-IO-009`) and hierarchy nesting visually preserved.
2.  An unambiguous marker distinguishing the focused `<ticket_id>` from ancestors, siblings, and descendants.
3.  Branch expansion matching `--expand` (consistent with `CORE-QUERY-009`, the top ancestor itself MUST NOT list siblings under any `--expand` mode):
    - when `--expand` is `target`, compact entries for all non-path siblings along the ancestry path (showing their `child_count` when greater than `0`, without expanding their descendant subtrees);
    - when `--expand` is `siblings`, full expansion of the focused ticket's direct siblings' descendant subtrees while keeping higher-level ancestors' siblings compact (showing their `child_count` when greater than `0`, without expanding their descendant subtrees);
    - when `--expand` is `all`, full expansion of all sibling subtrees at every level below the top ancestor.
4.  Whenever the top ancestor has a dangling `parent`, an explicit dangling-parent indicator displaying that dangling parent ID.
5.  Whenever the upward ancestry walk terminated on a post-merge `parent` cycle, an explicit cycle-detected indicator while terminating cleanly without duplicating ancestry-chain nodes as descendants.

### 8.7 Label Commands (`nitpicking label`)

#### `nitpicking label set`

Synopsis: `nitpicking label set <label> --ticket <ticket_id> [shared-flags]`

**NTPK-LABEL-001:** `nitpicking label set` MUST require positional `<label>` (in `<key:value>` form), `--ticket <ticket_id>`, and a valid acting caller identity (`NTPK-CLI-006`), split `<label>` on the first ASCII colon (`:`) into `key` and `value` (failing with `validation_error` and exit `2` if no colon is present), invoke `core.SetLabel` (`CORE-TICKET-021`, succeeding idempotently per `NTPK-IO-010` without requiring a claim), exit `0` (empty `stderr`), and confirm the label attached to canonical `<ticket_id>` on `stdout`.

#### `nitpicking label remove`

Synopsis: `nitpicking label remove <key> --ticket <ticket_id> [shared-flags]`

**NTPK-LABEL-002:** `nitpicking label remove` MUST require positional `<key>`, `--ticket <ticket_id>`, and a valid acting caller identity (`NTPK-CLI-006`), invoke `core.RemoveLabel` (`CORE-TICKET-021`, matching `key` ASCII case-insensitively and succeeding idempotently when absent per `NTPK-IO-010` without requiring a claim), exit `0` (empty `stderr`), and confirm removal of `<key>` from canonical `<ticket_id>` on `stdout`.

#### `nitpicking label propagate`

Synopsis: `nitpicking label propagate <key> --ticket <ticket_id> [shared-flags]`

**NTPK-LABEL-003:** `nitpicking label propagate` MUST require positional `<key>`, `--ticket <ticket_id>`, and a valid acting caller identity (`NTPK-CLI-006`), and invoke `core.PropagateLabel` (`CORE-TICKET-022`):

1.  Missing or deleted `<ticket_id>` MUST fail with `not_found` (exit `3`); a `<ticket_id>` lacking a label matching `<key>` ASCII case-insensitively MUST fail with `validation_error` (exit `2`).
2.  Propagation sets the parent's stored `key:value` on every non-deleted descendant that does not already carry that matching `key:value` (overwriting any differing value for that key on descendants and skipping descendants that already match, including key-case variants per `CORE-TICKET-022`).
3.  On success (exit `0`, empty `stderr`), `stdout` MUST report every updated `ticket_id` in sorted canonical order and every skipped `ticket_id` in sorted canonical order (or clearly indicate zero descendants were affected).

#### `nitpicking label list`

Synopsis: `nitpicking label list [shared-flags]`

**NTPK-LABEL-004:** `nitpicking label list` MUST invoke `core.ListLabels` (`CORE-QUERY-007`) and exit `0` (empty `stderr`):

1.  When one or more labels are attached to non-deleted tickets, `stdout` MUST display every lowercase ASCII key ordered ascending in unsigned ASCII byte order, and within each key every value ordered by `(total descending, value ascending in unsigned UTF-8 byte order)`, showing at minimum each value's `total`, `open`, `deferred`, and `closed` counts (where `total == open + deferred + closed`).
2.  When no labels are attached to non-deleted tickets, `stdout` SHOULD indicate that no labels are in use.

### 8.8 Comment Commands (`nitpicking comment`)

#### `nitpicking comment add`

Synopsis: `nitpicking comment add --ticket <ticket_id> [content-input] [shared-flags]`

**NTPK-COMMENT-001:** `nitpicking comment add` MUST require `--ticket <ticket_id>`, a valid acting caller identity (`NTPK-CLI-006`), and a valid non-empty comment body (`CORE-TYPE-013`, supporting multi-line text) supplied via an implementation-defined mechanism (`NTPK-IO-001`), invoke `core.AddComment` (`CORE-TICKET-023`, succeeding on `open`, `deferred`, and `closed` tickets without requiring a claim), fail with `not_found` (exit `3`) if `<ticket_id>` does not exist or is deleted, and on success exit `0` (empty `stderr`) displaying at minimum the generated canonical `comment_id` (`<PREFIX>-<5-char>-c<6-char>` per `CORE-TYPE-018`) and `created_at` (`NTPK-IO-007`) on `stdout`.

#### `nitpicking comment show`

Synopsis: `nitpicking comment show <comment_id> [shared-flags]`

**NTPK-COMMENT-002:** `nitpicking comment show` MUST require positional `<comment_id>`, parse and normalize `<comment_id>` per `CORE-TYPE-019` (failing with `validation_error` and exit `2` on invalid syntax, failing with `prefix_mismatch` and exit `5` on prefix mismatch, and participating in prefix-aware upward discovery per `NTPK-CLI-007`), and invoke `core.GetComment` (`CORE-QUERY-014`). If the comment or its owning ticket does not exist or is deleted, it MUST fail with `not_found` (exit `3`). On success (exit `0`, empty `stderr`), `stdout` MUST display at minimum the owning canonical `ticket_id`, canonical `comment_id`, `author`, `created_at` (`NTPK-IO-007`), and complete `body` (omitting any `claim_token` per `NTPK-IO-008`).

#### `nitpicking comment search`

Synopsis: `nitpicking comment search <query> [--ticket <ticket_id>] [--comment-author <author>] [--label <filter>...] [--parent <ticket_id>] [--tree <ticket_id>] [--related-to <ticket_id>] [shared-flags]`

**NTPK-COMMENT-003:** `nitpicking comment search` MUST require positional `<query>` (failing with `validation_error` and exit `2` if empty or whitespace-only per `CORE-QUERY-006`) and invoke `core.SearchComments` (`CORE-QUERY-006`, with no implicit result limit or pagination) combining all supplied scope flags under AND semantics:

1.  Any supplied `--comment-author <author>` MUST satisfy `CORE-TYPE-010`, filters strictly by comment author, and MUST remain independent of `--author` / `NP_AUTHOR` (`NTPK-CLI-006`).
2.  If any explicitly supplied `--ticket`, `--parent`, `--tree`, or `--related-to` ticket ID does not exist or is deleted, `nitpicking comment search` MUST fail with `not_found` (exit `3`).
3.  On success (exit `0`, empty `stderr`), when matching comments exist, `stdout` MUST display every match showing at minimum its owning canonical `ticket_id`, canonical `comment_id`, `author`, `created_at` (`NTPK-IO-007`), and matching comment body or excerpt (result ordering is implementation-defined; `(created_at, ticket_id, comment_id)` ascending is recommended when no relevance score distinguishes two matches). When zero comments match, `stdout` MUST NOT display any comment or ticket IDs and SHOULD indicate that no comments matched.

### 8.9 Workspace Commands (`nitpicking workspace`)

#### `nitpicking workspace init`

Synopsis: `nitpicking workspace init [<prefix>] [shared-flags]`

**NTPK-WS-001:** `nitpicking workspace init` MUST require a project prefix satisfying `CORE-TYPE-003` (1–10 uppercase ASCII letters) resolved in strict precedence order — positional `[<prefix>]` first, then `--prefix`, then `NP_PREFIX` (failing with `validation_error` and exit `2` before filesystem inspection if none is set or if the selected value is invalid, including an explicitly empty positional `""`), select the target project `root_dir` using `--workspace` / `NP_WORKSPACE` (with `--workspace` overriding `NP_WORKSPACE`, defaulting to the current working directory when neither is set, failing with `validation_error` and exit `2` on explicit `--workspace ""`, resolving relative paths against the current working directory, and taking the parent directory as `root_dir` whenever the lexically cleaned path's final segment is `.np` so both `<project>` and `<project>/.np` initialize `<project>/.np`), accept and ignore `--author` and `NP_AUTHOR` without validation (`NTPK-CLI-006`), and delegate to `core.Init(root_dir, prefix)` (`CORE-ENV-001`–`002`):

1.  If `<root_dir>/.np/` already contains an initialized workspace, `nitpicking workspace init` MUST fail with `already_exists` (exit `7`) without modifying existing workspace data.
2.  If `<root_dir>` does not exist or is not a directory, if `<root_dir>/.np` is an existing non-directory file, or if `<root_dir>/.np/` is a non-empty uninitialized or corrupted directory, it MUST fail with `storage_error` (exit `1`).
3.  On success (exit `0`, empty `stderr`), `stdout` MUST display the canonical absolute path to the created `.np` directory, the permanent `prefix`, and the generated workspace `replica_id`.

#### `nitpicking workspace info`

Synopsis: `nitpicking workspace info [shared-flags]`

**NTPK-WS-004:** `nitpicking workspace info` MUST resolve and open the target workspace (`NTPK-CLI-007`), invoke `core.WorkspaceInfo` (`CORE-ENV-006`), and exit `0` (empty `stderr`) writing at minimum the canonical absolute `.np` workspace path, the permanent `prefix`, and the current `replica_id` to `stdout`.

#### `nitpicking workspace doctor`

Synopsis: `nitpicking workspace doctor [--stale-deferred-days <positive_int>] [--reference-time <RFC3339>] [shared-flags]`

**NTPK-WS-002:** `nitpicking workspace doctor` MUST validate all options before inspecting the filesystem and MUST resolve its target without failing early on a corrupted `.np/` directory:

1.  **Options:** Validate any explicit `--prefix` / `NP_PREFIX` (`CORE-TYPE-003`), `--stale-deferred-days` (default `30`; MUST be a positive integer `>= 1` per `CORE-DIAG-001`), and `--reference-time` (default current UTC time; MUST satisfy `NTPK-IO-007`), failing with `validation_error` (exit `2`) on any invalid value.
2.  **Explicit `--workspace` / `NP_WORKSPACE`:**
    - If `--prefix` / `NP_PREFIX` is also set and the workspace at that path is readable with a different prefix, fail with `prefix_mismatch` (exit `5`).
    - Otherwise, pass that explicit path (resolved against the current working directory when relative) directly to `core.Diagnose` (`CORE-DIAG-001`).
3.  **Upward Traversal (`--workspace` / `NP_WORKSPACE` Unset):** Walk upward from the current working directory (applying `--prefix` / `NP_PREFIX` matching per `CORE-ENV-003` when set):
    - If an encountered `.np` entry is a non-directory file or an unreadable, uninitialized, corrupted, tampered, or incompatible `.np/` directory, pass that `.np` path directly to `core.Diagnose` rather than aborting with `storage_error`.
    - If a readable workspace matches (or no `--prefix` / `NP_PREFIX` was set), pass that `.np` path to `core.Diagnose`.
    - If traversal reaches the filesystem root without finding a matching workspace, `nitpicking workspace doctor` MUST NOT pass the current working directory to `core.Diagnose` (which could inspect a skipped different-prefix workspace); instead, it MUST emit a diagnostic report (`NTPK-WS-003`) showing the canonical current working directory as the inspected path and a single `workspace_integrity` finding (`category: integrity`, `severity: error`, no ticket IDs, not fixable).

**NTPK-WS-003:** `nitpicking workspace doctor` MUST be strictly read-only and MUST exit with code `0` (empty `stderr`) whenever a diagnostic report is produced (including when findings are present). Option validation failures exit `2` (`validation_error`), explicit `--workspace` prefix mismatches exit `5` (`prefix_mismatch`), and unexpected storage/I/O or lock-contention failures that cannot produce a diagnosis exit `1` (`storage_error`). On exit `0`, `stdout` MUST include:

1.  The inspected workspace path:
    - when an existing `.np` entry (valid, uninitialized, corrupted, or non-directory) was inspected, the canonical absolute path to that `.np` entry;
    - when explicit `--workspace` / `NP_WORKSPACE` was supplied and no `.np` entry exists at that path, the target `.np` path formed by resolving the explicit path against the current working directory to a lexically cleaned absolute path (canonicalizing symlinks on the target directory when it exists) and appending `/.np` if the final path segment is not already `.np`;
    - when upward traversal (`--workspace` / `NP_WORKSPACE` unset) reached the filesystem root without finding a matching workspace (`NTPK-WS-002` item 3), the canonical current working directory.
2.  An unambiguous overall health indicator (clearly conveying healthy when zero findings exist, or unhealthy together with the finding count when findings exist).
3.  Every diagnostic finding in deterministic `CORE-DIAG-002` order (`severity` rank `error` > `warning` > `info`, then `check_id` ascending, then first `ticket_id` ascending), conveying for each finding its `severity`, `category`, `check_id`, every affected `ticket_id` in sorted canonical order (when non-empty), `message`, `why_it_matters`, `remediation`, and whether `core.Diagnose` reports the finding as fixable (`CORE-DIAG-002`, reflecting `core`'s `fixable` boolean without masking it, rendered in whatever human-readable form the implementation chooses).

#### `nitpicking workspace fix`

Synopsis: `nitpicking workspace fix <check_id> [--dry-run | --no-dry-run] [shared-flags]`

**NTPK-WS-005:** `nitpicking workspace fix` MUST enforce the following contract:

1.  Require positional `<check_id>` and a valid acting caller identity (`NTPK-CLI-006`, validated even when `--dry-run` is `true` or zero findings exist).
2.  Default `--dry-run` to `false` and MUST NOT provide a blanket "fix all" flag or mode (`CORE-DIAG-003`).
3.  Delegate to `core.ApplyFix(check_id, author, dry_run)` (`CORE-DIAG-003`), supporting at minimum the three mandatory structural checks `dangling_parent`, `parent_cycle`, and `depth_exceeded` (and any additional compatible fixable extension checks exposed by `core` with `fixable: true` in `Diagnose`), and failing with `validation_error` (exit `2`) on unknown or non-fixable `<check_id>` values.
4.  When `--dry-run` is `true`, leave workspace state and local claims unmodified and exit `0` (empty `stderr`) writing a human-readable preview to `stdout` clearly indicating dry-run mode and listing every planned modification (`ticket_id` and repair detail such as `cleared_parent_id`) in sorted canonical `ticket_id` order (or clearly indicating zero planned repairs).
5.  When `--dry-run` is `false`, commit the fix atomically (succeeding idempotently per `NTPK-IO-010` when zero findings exist) and exit `0` (empty `stderr`) reporting the applied count and every modified `ticket_id` (and repair detail) in sorted canonical order on `stdout`.

#### `nitpicking workspace reset`

Synopsis: `nitpicking workspace reset [shared-flags]`

**NTPK-WS-006:** `nitpicking workspace reset` MUST resolve and open the target workspace (`NTPK-CLI-007`), accept and ignore `--author` and `NP_AUTHOR` without validation (`NTPK-CLI-006`), and delegate to `core.Reset()` (`CORE-ENV-009`):

1.  Atomically clear all durable operations, tickets, internal deletion markers (tombstones), comments, relationships, audit history, and active local claims, generate a fresh `replica_id`, reset the Hybrid Logical Clock to `(0, 0)`, and preserve the workspace's permanent `prefix`.
2.  On success (exit `0`, empty `stderr`), `stdout` MUST display at minimum the canonical absolute `.np` workspace path, the preserved permanent `prefix`, and the newly generated `replica_id`.

### 8.10 CRDT Bundle Commands (`nitpicking bundle`)

#### Shared Bundle Format Rules

**NTPK-BUNDLE-001:** Every `nitpicking bundle` command (`create`, `restore`, `merge`, and `combine`) MUST read and write canonical version `1` binary bundles strictly conforming to the Nitpicking Bundle v1 (`bundle-format/v1`) File Format Specification:

1.  Every bundle written by `bundle create` or `bundle combine` MUST satisfy `NPB1-CONF-001` (canonical Core Deterministic CBOR Sequence, tag `55799`, magic `"NPB\0"`, `bundle_version: 1`, strictly ascending 4-tuple operation-stamp order, zero trailing bytes, excluding all local claims).
2.  Every bundle read by `bundle restore`, `bundle merge`, or `bundle combine` MUST be validated by a conformant version `1` reader per `NPB1-CONF-002`: `unsupported_version` MUST map to `storage_error` (exit `1`), and `invalid_bundle` MUST map to `validation_error` (exit `2`), before invoking `core` semantic validation.

#### `nitpicking bundle create`

Synopsis: `nitpicking bundle create [<output_path>] [--overwrite | --no-overwrite] [shared-flags]`

**NTPK-BUNDLE-002:** `nitpicking bundle create` MUST accept an optional positional `[<output_path>]` (rejecting an explicitly supplied `""` with `validation_error` and exit `2` before workspace discovery per `NTPK-IO-005`), default `--overwrite` to `false`, resolve and open the target workspace (`NTPK-CLI-007`), and resolve the destination path to `<output_path>` (resolved against the process's current working directory per `NTPK-CLI-005`) when supplied or to `<prefix>.npb` in the process's current working directory using the opened workspace's permanent `prefix` (for example, `FOO.npb` when the workspace prefix is `FOO`) when omitted. It MUST behave as follows:

1.  If the parent directory of the destination path does not exist, `nitpicking bundle create` MUST NOT create it and MUST fail with `storage_error` (exit `1`). If the destination path already exists as a directory, it MUST fail with `storage_error` (exit `1`) without modifying it (even when `--overwrite` is set). If the destination path already exists as a file and `--overwrite` is `false`, it MUST fail with `already_exists` (exit `7`) without modifying it.
2.  Invoke `core.CreateBundle` (`CORE-CRDT-006`), encode the logical `Bundle` per `NTPK-BUNDLE-001`, and write the bytes atomically to the destination path (`NTPK-OPS-001`), leaving workspace durable state and local claims completely unmodified.
3.  On success (exit `0`, empty `stderr`), `stdout` MUST display the destination output file path (including `<prefix>.npb` when defaulted), workspace `prefix`, `bundle_version` (`1`), and `operation_count` written.
4.  `nitpicking bundle create --help` MUST document that `<output_path>` is optional and defaults to `<prefix>.npb` in the current working directory (`NTPK-CLI-004`).

#### `nitpicking bundle restore`

Synopsis: `nitpicking bundle restore <input_path> [shared-flags]`

**NTPK-BUNDLE-003:** `nitpicking bundle restore` MUST require positional `<input_path>` (rejecting `""` with `validation_error` and exit `2`) and behave as follows:

1.  Resolve and open the target workspace per `NTPK-CLI-007` (explicit `--workspace`, explicit `--prefix`, or nearest `.np/` workspace — NEVER inferring prefix from the bundle header).
2.  Read `<input_path>` (`not_found` exit `3` if the file does not exist; `storage_error` exit `1` if a directory or unreadable), decode per `NTPK-BUNDLE-001`, and invoke `core.RestoreBundle` (`CORE-CRDT-007`). Any format, prefix, Causal Tree, or conflicting duplicate `op_id` failure MUST leave target workspace durable state and local claims completely unmodified.
3.  On success (exit `0`, empty `stderr`), target workspace durable state is atomically replaced with the bundle's exact operation set, all active local claims are cleared, a fresh `replica_id` is generated, the workspace Hybrid Logical Clock is updated from `(0, 0)` per `CORE-CRDT-007`, and `stdout` MUST report the canonical absolute `.np` target workspace path, `prefix`, restored `operation_count`, and that active local claims were cleared.

#### `nitpicking bundle merge`

Synopsis: `nitpicking bundle merge <input_path> [--dry-run | --no-dry-run] [shared-flags]`

**NTPK-BUNDLE-004:** `nitpicking bundle merge` MUST require positional `<input_path>` (rejecting `""` with `validation_error` and exit `2`), default `--dry-run` to `false`, resolve and open the target workspace per `NTPK-CLI-007` (NEVER inferring prefix from the bundle header), read and decode `<input_path>` (`not_found` exit `3` if missing; `storage_error` exit `1` on directory, I/O failure, or `unsupported_version`; `validation_error` exit `2` on `invalid_bundle`), and invoke `core.MergeBundle(bundle, {dry_run})` (`CORE-CRDT-008`–`010`):

1.  When `--dry-run` is `true`, all validation and duplicate `op_id` conflict checks MUST execute while leaving durable operations, HLC, materialized ticket state, and local claims completely unmodified.
2.  When `--dry-run` is `false`, the merge MUST commit atomically while preserving active local claims on surviving target tickets (removing a local claim only if the merged state permanently deletes that ticket) and MUST NEVER abort merely because concurrent edits produce conflicts or structural anomalies (`CORE-CRDT-010`).
3.  On success (exit `0`, empty `stderr`), `stdout` MUST display a clear human-readable `MergeReport` containing at minimum:
    - whether the run was a dry-run preview or a committed merge;
    - `operations_added`, `operations_already_present`, and `operations_local_only` counts;
    - every entry in `conflicts` in deterministic `CORE-CRDT-010` order `(ticket_id, category, field_or_key)`, showing `ticket_id`, `category`, `field_or_key` (when non-null), both `local_op` and `incoming_op` (`op_id`, `author`, `wall_time` per `NTPK-IO-007`), and clearly indicating which side (`local` or `incoming`) won (`winner` per `CORE-CRDT-010`);
    - every entry in `structural_anomalies` in deterministic `CORE-CRDT-010` order `(anomaly_type, first_ticket_id)`, showing `anomaly_type` and every affected `ticket_id` in sorted canonical order.

#### `nitpicking bundle combine`

Synopsis: `nitpicking bundle combine --input <path>... --output <path> [--overwrite | --no-overwrite] [shared-flags]`

**NTPK-BUNDLE-005:** `nitpicking bundle combine` MUST execute purely in memory without inspecting, requiring, or opening any `.np/` workspace (accepting and ignoring `--workspace`, `--prefix`, `--author`, and `NP_WORKSPACE`, `NP_PREFIX`, `NP_AUTHOR` without validation per `NTPK-CLI-005`–`006`), MUST require at least one `--input <path>` (repeatable, preserving argument order as `[B_1, B_2, ..., B_n]`, rejecting empty `""` paths with `validation_error` and exit `2`) and `--output <path>` (rejecting `--output ""` with `validation_error` and exit `2`), default `--overwrite` to `false`, and behave as follows:

1.  If the parent directory of `--output <path>` does not exist, `nitpicking bundle combine` MUST NOT create it and MUST fail with `storage_error` (exit `1`). If `--output <path>` already exists as a directory, it MUST fail with `storage_error` (exit `1`) without modifying it (even when `--overwrite` is set). If `--output <path>` already exists as a file and `--overwrite` is `false`, it MUST fail with `already_exists` (exit `7`) without modifying it.
2.  Read and decode every `--input <path>` in supplied order (`not_found` exit `3` if missing; `storage_error` exit `1` on directory, I/O failure, or `unsupported_version`; `validation_error` exit `2` on `invalid_bundle`).
3.  Invoke `core.CombineBundles(bundles)` (`CORE-CRDT-012`), encode the resulting canonical merged `Bundle` per `NTPK-BUNDLE-001`, and write it atomically to `--output <path>` (`NTPK-OPS-001`) only after all inputs have been read and combined (so overwriting an input file path when `--overwrite` is set succeeds safely).
4.  On success (exit `0`, empty `stderr`), `stdout` MUST display the output file path, `prefix`, `bundle_version` (`1`), total combined `operation_count`, and the complete `MergeReport` evaluated relative to `B_1`:
    - `operations_added`, `operations_already_present`, and `operations_local_only` counts;
    - every entry in `conflicts` in deterministic `CORE-CRDT-010` order `(ticket_id, category, field_or_key)`, showing `ticket_id`, `category`, `field_or_key` (when non-null), both `local_op` and `incoming_op` (`op_id`, `author`, `wall_time` per `NTPK-IO-007`), and clearly indicating which side (`local` or `incoming`) won (`winner` per `CORE-CRDT-010`);
    - every entry in `structural_anomalies` in deterministic `CORE-CRDT-010` order `(anomaly_type, first_ticket_id)`, showing `anomaly_type` and every affected `ticket_id` in sorted canonical order.

### 8.11 Workspace-Free Utility Commands (`nitpicking author`, `nitpicking version`)

#### `nitpicking author`

Synopsis: `nitpicking author [--seed <string>] [shared-flags]`

**NTPK-UTIL-002:** `nitpicking author` MUST execute without requiring any `.np/` workspace (accepting and ignoring shared flags and `NP_WORKSPACE`, `NP_PREFIX`, `NP_AUTHOR` without validation per `NTPK-CLI-005`–`006`), validate any supplied `--seed <string>` against RFC 9839 Unicode Assignables (`CORE-TYPE-002`, accepting `--seed ""` as a valid distinct seed), invoke `core.GenerateSessionAuthor` (`CORE-DET-002`), and exit `0` (empty `stderr`) writing a valid author string satisfying `CORE-TYPE-010` to `stdout`:

1.  When `--seed` is provided, repeated invocations with the identical seed MUST produce the identical `author` value within a given implementation (cross-implementation determinism is not guaranteed), and over any sample of 100 distinct seeds, at least 50 distinct valid `author` values MUST be produced.
2.  When `--seed` is omitted, output is intentionally not reproducible: each invocation MUST draw from an unpredictable randomness source such that over any sample of 100 unseeded invocations, at least 50 distinct valid `author` values MUST be produced.

#### `nitpicking version`

Synopsis: `nitpicking version [shared-flags]`

**NTPK-UTIL-001:** `nitpicking version` MUST execute without requiring any `.np/` workspace (accepting and ignoring shared flags and `NP_WORKSPACE`, `NP_PREFIX`, `NP_AUTHOR` without validation per `NTPK-CLI-005`–`006`) and MUST exit `0` (empty `stderr`) writing human-readable version information to `stdout` containing at minimum:

- the `nitpicking` CLI Semantic Versioning 2.0.0 version string,
- the supported `core` contract Semantic Versioning 2.0.0 version string (`0.8.0`),
- the supported canonical bundle format version integer (`1`), and
- the target operating system and processor architecture.

Implementations MAY include additional build metadata (such as commit hash or build timestamp).


## 9. Deliberate Omissions

- **Human Output Presentation, Formatting, Styling, and Terminal Ergonomics:** Table borders, column widths, padding, alignment, headings, narrow-versus-wide terminal reflow, ANSI escape handling, TTY detection, `NO_COLOR` behavior, boolean display conventions (such as `true`/`false`, `yes`/`no`, checkmark/cross glyphs, or colored badges), timestamp display formatting on `stdout`, prose phrasing, empty-list wording, and optional interactive TTY pagers or scrollable TUI read views are intentionally left implementation-defined. Conformance verifies exit codes, stream separation, required domain tokens, deterministic ordering, token redaction, and required information content — not output layout parity across implementations.
- **Rich Authoring Input Mechanics and Destructive-Operation Confirmations:** How users supply free-form or multi-field content on `ticket create`, `ticket update`, `state close`, and `comment add` (named flags, interactive forms, `$EDITOR` templates, or file inputs) and whether destructive operations prompt for interactive confirmation are intentionally left implementation-defined (`NTPK-IO-001`).
- **Flag-Versus-Positional Argument Ordering:** Where flags must appear relative to positional arguments or subcommands, and how parsers handle dash-leading positional values (such as `--` end-of-options markers), are intentionally left unspecified and delegated to each implementation's CLI parser conventions.
- **CLI Flag-Parser Edge Cases:** Parser edge cases not affecting core invocation — such as repeating non-repeatable flags, interleaving `--help` with invalid flags, or short single-letter aliases beyond `-h` — are intentionally left to standard CLI libraries.
- **Workspace-to-Workspace Merge:** Direct `MergeWorkspace` is intentionally excluded from `nitpicking` version `0.8.0`.
- **Portable Bulk Export/Import, Legacy Migration, and Ecosystem Add-Ons:** Plain JSON/JSONL `export` and `import`, external tracker bridges, legacy database migration, Agent Skill installation, shell completion generators, Git merge-conflict drivers, bundle surgery, and web UIs are intentionally excluded from `nitpicking` version `0.8.0`.
- **Wall-Clock Override:** Aside from `workspace doctor --reference-time`, `nitpicking` intentionally exposes no global clock-override flag or environment variable; conformance verification requiring controlled historical timestamps prepares workspaces externally via `core`.
- **Performance, Bundle Size, and Lock Timeout Bounds:** Normative startup latency, throughput, memory ceilings, maximum bundle file sizes, and default lock-contention timeout durations are intentionally omitted so conformance verification focuses on observable behavioral correctness, safety guards, atomicity, and concurrency safety across stacks.


## 10. Referenced Resources

- **Nitpicking Bundle v1 (`bundle-format/v1`) File Format Specification** — Version `0.8.0` (`2026-12-08`), `specs/bundle-format/v1/SPEC.md`.
- **Nitpicking Core Library (`core`) Behavioral Specification** — Version `0.8.0` (`2026-12-08`), `specs/core/SPEC.md`.
- **RFC 3339** — _Date and Time on the Internet: Timestamps_, IETF RFC 3339 (July 2002), https://www.rfc-editor.org/rfc/rfc3339
- **RFC 9839** — _Unicode Character Repertoire Subsets_, IETF RFC 9839 (August 2025), https://www.rfc-editor.org/rfc/rfc9839
- **Semantic Versioning 2.0.0** — Tom Preston-Werner, _Semantic Versioning 2.0.0_, https://semver.org/spec/v2.0.0.html
- **The Unicode Standard** — Unicode Consortium, _The Unicode Standard, Version 16.0.0_ (September 2024), https://www.unicode.org/versions/Unicode16.0.0/
