# Nitpicking Human-Oriented CLI (`nitpicking`) — Behavioral Specification

- **Version:** 0.1.0
- **Version Date:** 2026-12-04
- **Status:** Draft


## 1. Purpose

This specification defines the implementation-neutral, black-box behavioral contract for `nitpicking`, the human-oriented command-line interface to the Nitpicking local-first issue-tracking system. Built on the Nitpicking `core` library and the version `1` Nitpicking bundle file format (`bundle-format/v1`), `nitpicking` complements the narrower, agent-safe `np` CLI and mirrors its command hierarchy where commands overlap so `nitpicking` can evolve into the full-featured human companion over time.

In version `0.1.0`, `nitpicking` equips human operators to initialize local `.np/` workspaces, inspect and break stuck local claims, permanently delete tickets with explicit child handling, back up, restore, merge, and combine CRDT bundles, batch-close completed parent tickets, and inspect workspace health, queues, tickets, and hierarchy trees in human-readable form. Day-to-day ticket authoring, editing, commenting, labeling, and relationship editing remain deferred from version `0.1.0` so the initial release stays focused and easy to iterate on.


## 2. Scope

### In Scope

- Executable invocation (`nitpicking`), bare-invocation plain-text orientation, plain-text `--help` / `-h` discovery across the complete command tree, and strict discoverability with zero hidden commands or hidden flags.
- Strictly flag-driven leaf commands (zero positional arguments), shared workspace, prefix, and caller-author flags (`--workspace`, `--prefix`, `--author`) with environment-variable fallbacks (`NP_WORKSPACE`, `NP_PREFIX`, `NP_AUTHOR`), and prefix-aware upward `.np/` workspace discovery.
- Non-interactive command execution that ignores `stdin` and uses explicit operational flags (`--children` on parent deletion, `--overwrite` on existing bundle output files, and `--dry-run` on bundle merge and batch close-completed), human-readable UTF-8 `stdout` and `stderr` output focused on required information content, and a fixed exit-code taxonomy.
- Root-level ready queue inspection (`nitpicking ready`).
- Ticket detail inspection (`nitpicking ticket show`) and permanent ticket deletion across all states with explicit child handling (`nitpicking ticket delete`).
- Single-pass batch closure of completed parent tickets with dry-run preview (`nitpicking state close-completed`).
- Local claim inspection omitting secret claim tokens (`nitpicking claim list`) and tokenless operator claim breaking (`nitpicking claim break`).
- Human-readable ticket listing (`nitpicking query list`) and workspace tally summaries (`nitpicking query tally`).
- Cycle-safe focused hierarchy tree inspection (`nitpicking rel tree`).
- Workspace initialization with a permanent project prefix (`nitpicking workspace init`) and read-only workspace health diagnostics (`nitpicking workspace doctor`).
- Canonical version `1` CRDT bundle creation (`nitpicking bundle create`), destructive restoration (`nitpicking bundle restore`), workspace bundle merging with dry-run preview and conflict/anomaly reporting (`nitpicking bundle merge`), and workspace-free multi-bundle combining (`nitpicking bundle combine`).
- Workspace-free CLI, `core` contract, bundle format, and platform version reporting (`nitpicking version`).

### Out of Scope

- Direct workspace-to-workspace merging (`MergeWorkspace`) and two-step guarded workspace reset (`BeginReset` / `ConfirmReset`).
- Legacy pre-specification database migration, portable plain JSON or JSONL bulk `export` and `import`, and external issue-tracker bridges (such as Jira, GitHub Issues, or Linear).
- Ticket creation, field editing, reparenting, single-ticket state transitions, commenting, label management, relationship editing, `$EDITOR` authoring workflows, and automated structural fixes (`ApplyFix`) in version `0.1.0`.
- Machine-oriented JSON output mode (`--json`), Agent Skill file installation, shell completion scripts, Git merge-conflict drivers, bundle surgery, fleet management, analytics, and local web UIs.
- Background daemons, remote network synchronization, user accounts, authentication servers, and version-control hooks.
- Internal implementation languages, CLI parsing frameworks, terminal rendering or TUI libraries, storage layouts, and packaging formats.


## 3. Assumptions

- The host environment provides a local filesystem supporting atomic file replacement, standard input (`stdin`), standard output (`stdout`), standard error (`stderr`), environment variables, command-line arguments, and integer process exit statuses.
- Operators running `nitpicking` execute within a local human-operator trust boundary appropriate for privileged local actions such as workspace initialization, permanent ticket deletion, claim breaking, batch closing of completed parents, and destructive bundle restoration.
- The underlying `core` implementation enforces CRDT persistence, Hybrid Logical Clock progression, computed readiness, local claim semantics, and cross-process workspace locking as defined in the Nitpicking Core Library (`core`) Behavioral Specification, and the underlying bundle codec enforces canonical version `1` serialization and decoding as defined in the Nitpicking Bundle v1 (`bundle-format/v1`) File Format Specification.
- System wall-clock timestamps are available in Coordinated Universal Time (UTC) when no explicit reference time is supplied.


## 4. Constraints

- **Technology Neutrality:** No requirement in this specification mandates a programming language, runtime, CLI parsing library, terminal rendering library, CBOR library, storage engine, or operating-system package.
- **Zero-Ceremony Local Execution:** Every `nitpicking` invocation runs to completion synchronously within a single process without spawning background daemons, opening network connections, requiring user accounts, or installing or invoking version-control hooks (`NTPK-OPS-004`).
- **Strict CLI Discoverability:** Every functional command, subcommand, and flag appears in `--help` output; hidden commands and hidden flags are prohibited (`NTPK-CLI-004`).
- **Flag-Only Leaf Grammar:** Every required and optional argument on a leaf command is passed via a named flag; positional arguments are not used anywhere in `nitpicking` (`NTPK-CLI-003`, `NTPK-CLI-005`).
- **Non-Interactive Operational Model:** Commands ignore `stdin` and do not require interactive confirmation prompts; operational guards use explicit flags (`NTPK-IO-001`).
- **Scope Boundary for Version `0.1.0` Exclusions:** `nitpicking` omits direct workspace-to-workspace merging and workspace reset (`NTPK-CLI-010`).
- **Boundary Contracts with `core` and `bundle-format/v1`:** All durable ticket semantics, validation rules, hierarchy limits, readiness computation, local claim rules, CRDT reduction, and error categories follow the Nitpicking Core Library (`core`) Behavioral Specification, and all persisted CRDT bundle bytes conform strictly to the Nitpicking Bundle v1 (`bundle-format/v1`) File Format Specification.


## 5. Conventions and Conformance

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in BCP 14 (RFC 2119 and RFC 8174) when, and only when, they appear in all capitals, as shown here.

Within this document, the Purpose section, sections whose headings are marked "(Non-normative)", and passages labeled "Note", "Rationale", or "Example" are non-normative: they explain the requirements and impose no obligations. All other content of this document is normative.

### Conformance Boundary

This specification establishes the behavioral floor for conformance, not the ceiling. A conformant implementation satisfies every applicable normative requirement in this document. An implementation is permitted to provide additional compatible flags, formatting enhancements, or non-conflicting helper subcommands so long as no addition is hidden from `--help`, conflicts with a normative requirement, weakens a required safety guard or guarantee, alters a required interface contract, or violates a stated constraint (such as introducing explicitly excluded capabilities or requiring interactive prompts to complete mutations).

### Presentation Freedom and Output Parity (Non-normative)

`nitpicking` specifies **behavioral guarantees and required information content** — command tree, flag contracts, safety guards, dry-run semantics, workspace discovery, exit codes, delegation to `core` and `bundle-format/v1`, exact `core` domain tokens where applicable, deterministic ordering, and secret omission — rather than visual presentation. Strong parity of output layout or terminal behavior across implementations is intentionally **not** a goal.

Giving implementations wide latitude over how information is rendered is a deliberate feature of this specification:

- **Layout, Styling, and Terminal Ergonomics:** Table borders, column widths, indentation, headings, responsive adaptation to narrow or wide terminal windows, prose phrasing, ANSI styling, TTY detection, and `NO_COLOR` handling are all left to each implementation.
- **Value Presentation:** Implementations choose how to display booleans (for example, `true`/`false`, `yes`/`no`, checkmark and cross glyphs, or colorized badges) and timestamps (for example, RFC 3339 UTC, local time, or human-friendly relative times) as long as the required underlying information is accurately conveyed.
- **Interactive Views Versus Minimal Text:** One implementation may emit bare minimal text, another may render richly styled ANSI tables, and another may present read views through a scrollable TUI or pager on an interactive terminal while emitting plain text when redirected. All of these are welcome and conformant provided they satisfy the behavioral and information-content requirements in Sections 7 and 8.

### Invocation Synopsis Notation

Command synopses in Section 8 use the following conventions:

- `nitpicking <group> <subcommand>` or `nitpicking <command>` shows literal command tokens.
- `<name>` denotes a required flag value; `<a|b|c>` or `<P0..P4>` denotes a required value drawn from the listed literals or range; `<filter>` denotes a label filter (`key:value` or `key:*`).
- `[token]` denotes an optional flag.
- `...` denotes a repeatable flag.
- `a | b` denotes mutually exclusive flag forms.
- `[shared-flags]` denotes the three shared flags (`--workspace`, `--prefix`, `--author`).

### Requirement Identifiers

Every normative requirement carries a unique, stable, category-prefixed identifier of the form `NTPK-<CATEGORY>-<NNN>` (for example, `NTPK-CLI-001` or `NTPK-BUNDLE-003`). Identifiers remain stable across reorganizations and are never reused.


## 6. Command Overview (Non-normative)

The table below summarizes the 9 top-level command entries and 16 leaf commands defined in Section 8. Overlapping commands mirror the `np` command tree (`ready`, `ticket`, `state`, `claim`, `query`, `rel`, `workspace`, `version`), with `bundle` added for CRDT bundle workflows. Every leaf command takes named flags only (zero positional arguments).

| Command Family | Command | Summary |
| --- | --- | --- |
| Root | `nitpicking` | Print concise human-readable operator orientation and exit `0`. |
| Ready Queue | `nitpicking ready` | Display ready leaf tickets in default ticket order (optional repeatable `--label`). |
| Ticket | `nitpicking ticket show` | Display full current ticket detail, readiness, non-secret claim info, relationships, and comments (`--ticket`). |
| Ticket | `nitpicking ticket delete` | Permanently delete a ticket in any state with explicit child handling (`--ticket`, `--children`, optional `--claim-token`). |
| State | `nitpicking state close-completed` | Preview (`--dry-run`) or single-pass batch-close open parent tickets whose descendants are all closed (`--reason`). |
| Claim | `nitpicking claim list` | List tickets holding active local claims with non-secret claim metadata (`claim_author`, `claimed_at`), omitting tokens. |
| Claim | `nitpicking claim break` | Force-release a stuck local claim on a ticket without its `claim_token` (`--ticket`). |
| Query | `nitpicking query list` | Display non-deleted tickets matching composable AND-semantics filters in default ticket order. |
| Query | `nitpicking query tally` | Display workspace-wide ticket counts by state, readiness, claims, and `reasons_not_ready`. |
| Relationships | `nitpicking rel tree` | Display a cycle-safe focused ancestry and descendant hierarchy tree (`--ticket`, optional `--expand-siblings`). |
| Workspace | `nitpicking workspace init` | Initialize a new `.np/` workspace with a permanent project prefix (`--prefix` / `NP_PREFIX`, optional `--workspace` / `NP_WORKSPACE`). |
| Workspace | `nitpicking workspace doctor` | Run read-only workspace health diagnostics and display structured findings (`--stale-deferred-days`, `--reference-time`). |
| Bundle | `nitpicking bundle create` | Serialize the workspace's durable CRDT operations (excluding local claims) into a canonical version `1` bundle file (`--output`). |
| Bundle | `nitpicking bundle restore` | Atomically replace workspace durable state from a version `1` bundle file and clear local claims (`--input`). |
| Bundle | `nitpicking bundle merge` | Preview (`--dry-run`) or merge a same-prefix version `1` bundle into the workspace and report conflicts and anomalies (`--input`). |
| Bundle | `nitpicking bundle combine` | Combine one or more same-prefix version `1` bundles purely in memory without a workspace (`--input...`, `--output`). |
| Version | `nitpicking version` | Display CLI version, `core` contract version, bundle format version, and platform metadata (workspace-free). |


## 7. Shared Semantics and Global Guarantees

These requirements govern executable invocation, help, discoverability, flag and environment-variable resolution, workspace discovery, standard streams, human-readable output information content, exit codes, error precedence, token omission, and operational safety across every `nitpicking` command.

### Executable Invocation, Bare Orientation, and Help

**NTPK-CLI-001:** Invoking `nitpicking` with zero arguments and zero flags (bare `nitpicking`) MUST write concise human-readable operator orientation to `stdout`, write nothing to `stderr`, and exit with code `0` without requiring an existing `.np/` workspace and while ignoring `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation. The orientation text MUST include:

1.  A brief summary of `nitpicking`'s role as the human-oriented CLI over local `.np/` workspaces.
2.  All 9 top-level command entries (`ready`, `ticket`, `state`, `claim`, `query`, `rel`, `workspace`, `bundle`, `version`).
3.  The shared flags and environment variables (`--workspace` / `NP_WORKSPACE`, `--prefix` / `NP_PREFIX`, `--author` / `NP_AUTHOR`).
4.  The flag-only invocation convention (no positional arguments) and instructions to inspect `nitpicking --help` and `nitpicking <group> <subcommand> --help` for command syntax and safety flags.

**NTPK-CLI-002:** Passing `--help` or `-h` on any valid command path (`nitpicking`, any command group such as `nitpicking bundle`, or any leaf command such as `nitpicking ticket delete` or `nitpicking ready`) MUST write plain-text help to `stdout`, write nothing to `stderr`, and exit with code `0` without requiring an existing `.np/` workspace, without requiring missing required flags, without mutating state, and while ignoring `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation. Invoking a command group with zero subcommand arguments and zero flags (such as `nitpicking ticket`, `nitpicking state`, `nitpicking claim`, `nitpicking query`, `nitpicking rel`, `nitpicking workspace`, or `nitpicking bundle`) MUST write that group's plain-text help to `stdout`, write nothing to `stderr`, and exit with code `0` while likewise ignoring `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation.

**NTPK-CLI-003:** Passing an unknown command, unknown subcommand, unknown flag, malformed flag value, missing required flag, any positional argument to a leaf command, or shared flags without a subcommand (such as `nitpicking --workspace /path` or `nitpicking bundle --workspace /path`) MUST NOT execute bare `nitpicking` orientation and MUST instead write a non-empty human-readable diagnostic error to `stderr`, write nothing to `stdout`, and exit with code `2` (`validation_error`).

**NTPK-CLI-004:** Every command, subcommand, and flag supported by `nitpicking` MUST be visible in `--help` output at the corresponding command level (with executable command `--help` listing the shared flags — including accepted-and-ignored shared flags on `bundle combine` and `version` — and the `--no-<flag>` forms for two-state boolean option flags). Implementations MUST NOT include hidden commands, hidden subcommands, or hidden flags.

### Shared Flags, Environment Variables, Flag Syntax, and Workspace Resolution

**NTPK-CLI-005:** `nitpicking` MUST provide three shared flags with corresponding environment variables:

| Shared Flag | Environment Variable | Purpose |
| --- | --- | --- |
| `--workspace <path>` | `NP_WORKSPACE` | Explicit path to a `.np/` workspace directory or its immediate parent project directory (also selects the target directory on `workspace init`). |
| `--prefix <prefix>` | `NP_PREFIX` | Explicit project prefix (`1`–`10` uppercase ASCII letters) guiding prefix-aware upward workspace discovery, prefix validation, and `workspace init`. |
| `--author <name>` | `NP_AUTHOR` | Acting caller identity for durable-mutating ticket commands (`ticket delete` and `state close-completed`). |

Shared flags and environment variables MUST obey the following rules:

1.  **Leaf-Level Placement:** Every executable command in Section 8 MUST accept all three shared flags in any order alongside its command-specific flags, using either `--flag value` or `--flag=value` syntax. Implementations MAY additionally accept shared flags before subcommands.
2.  **Environment Precedence:** A supplied CLI flag overrides its corresponding environment variable. Relative paths supplied via `--workspace`, `NP_WORKSPACE`, `--input`, or `--output` MUST be resolved against the process's current working directory. An empty-string environment variable (`""`) MUST be treated as unset; by contrast, on any executable command in Section 8 other than `bundle combine` and `version`, passing an explicitly empty CLI flag `--workspace ""` MUST fail with `validation_error` (exit `2`) before filesystem inspection or workspace discovery.
3.  **Workspace-Free Commands, Orientation, and Help:** On `nitpicking bundle combine` (`NTPK-BUNDLE-005`) and `nitpicking version` (`NTPK-UTIL-001`), all three shared flags (regardless of value, including `--workspace ""`) and their environment variables MUST be accepted and ignored without validation and without inspecting or opening any `.np/` workspace. Bare `nitpicking` orientation (`NTPK-CLI-001`), bare command-group help, and `--help` / `-h` (`NTPK-CLI-002`) MUST likewise ignore `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation.

**NTPK-CLI-006:** Caller identity (`--author` / `NP_AUTHOR`) MUST obey the following rules:

1.  **Required Commands:** Both durable-mutating ticket commands — `nitpicking ticket delete` (`NTPK-TICKET-002`–`003`) and `nitpicking state close-completed` (`NTPK-STATE-001`–`002`, including when `--dry-run` is set per `CORE-TICKET-013`) — MUST require a valid acting caller identity (`CORE-TYPE-010`) supplied via `--author` or `NP_AUTHOR`. If absent or invalid, the command MUST fail with `validation_error` (exit `2`) before workspace discovery or state mutation.
2.  **Ignored Commands:** All other commands — `ready`, `ticket show`, `claim list`, `claim break`, `query list`, `query tally`, `rel tree`, `workspace init`, `workspace doctor`, `bundle create`, `bundle restore`, `bundle merge`, `bundle combine`, and `version` — MUST NOT require `--author` or `NP_AUTHOR`, MUST accept and ignore them without validation, and MUST NOT apply them as query filters.

**NTPK-CLI-007:** Every executable command in Section 8 other than `workspace init` (`NTPK-WS-001`), `workspace doctor` (`NTPK-WS-002`), `bundle combine`, and `version` MUST resolve its target workspace to a canonical absolute `.np` path using `DiscoverWorkspace` (`CORE-ENV-003`) from the process's current working directory before opening the workspace:

1.  **Explicit `--workspace` / `NP_WORKSPACE`:** Inspect only that explicit path (passing any explicit `--prefix` / `NP_PREFIX` to `DiscoverWorkspace`):
    - fail with `prefix_mismatch` (exit `5`) if the workspace's prefix differs from `--prefix` / `NP_PREFIX`;
    - fail with `not_found` (exit `3`) if no `.np` entry exists at that path;
    - fail with `storage_error` (exit `1`) if an existing `.np` entry is a non-directory file or an unreadable, uninitialized, corrupted, or incompatible `.np/` directory.
2.  **Explicit `--prefix` / `NP_PREFIX` (No `--workspace`):** Verify that any caller-supplied ticket ID (`--ticket` or `--parent`) carries that exact prefix (failing with `prefix_mismatch` and exit `5` otherwise), then pass that prefix to `DiscoverWorkspace` for prefix-aware upward traversal.
3.  **Inferred Prefix from Ticket IDs (Neither `--workspace` nor `--prefix`):** When the invocation supplies a ticket ID (`--ticket` or `--parent`), extract its prefix and pass it to `DiscoverWorkspace` so upward traversal skips readable `.np/` workspaces carrying other prefixes.
4.  **Nearest Workspace (Including Bundle Commands):** When neither `--workspace`, `--prefix`, nor any ticket ID is supplied — explicitly including `bundle create`, `bundle restore`, and `bundle merge` — invoke `DiscoverWorkspace` with no prefix so upward traversal selects the nearest initialized `.np/` workspace. `bundle restore` and `bundle merge` MUST NOT infer a discovery prefix from the incoming bundle's header; any mismatch between the bundle's `prefix` and the resolved workspace's `prefix` MUST fail with `prefix_mismatch` (exit `5`).

**Rationale:** Discovering the nearest `.np/` workspace rather than jumping upward to a parent directory matching an incoming bundle's prefix prevents `bundle restore` or `bundle merge` from silently targeting an outer workspace when an operator accidentally supplies a bundle from another project inside a nested workspace.

**NTPK-CLI-008:** `--claim-token <token>` MUST exist solely as a leaf-command flag on `nitpicking ticket delete`. `--claim-token` MUST NOT be accepted at root or group level, MUST NOT read from any environment variable, and MUST be rejected as an unknown flag (`validation_error`, exit `2`) on all other commands (including `claim break` and `state close-completed`). Whenever `--claim-token` is supplied on `ticket delete` — including an explicitly empty value `--claim-token ""` — its value MUST be passed as an opaque bearer token directly to `core.DeleteTicket` without syntax validation (`CORE-ERR-004`), failing with `claim_conflict` (exit `4`) when mismatched or when supplied on an unclaimed ticket.

**NTPK-CLI-009:** All CLI subcommand names and flag names MUST use lowercase `kebab-case` (for example, `close-completed`, `claim-token`, `dry-run`, `expand-siblings`). All CLI enum values and rendered domain tokens corresponding to `core` tokens defined in `CORE-TYPE-006`–`007`, `CORE-READY-002`–`003`, `CORE-TICKET-012`–`013`, `CORE-TICKET-016`, `CORE-CRDT-002`, `CORE-CRDT-010`, and `CORE-DIAG-001`–`002` (for example, `delete`, `detach`, `dangling`, `fail_on_claimed`, `skip_claimed`, `open`, `deferred`, `closed`, `P0`–`P4`, `blocked_by`, `blocks`, `related_to`, all `reasons_not_ready` tokens, all diagnostic `check_id` / `category` / `severity` tokens, all merge conflict category and scalar field tokens, and all structural anomaly tokens) MUST use exact `core` spellings (exact lowercase, except `priority` input flags which accept `P0`–`P4`, `p0`–`p4`, and `0`–`4` per `CORE-TYPE-006` and display canonical `P0`–`P4`).

**NTPK-CLI-010:** `nitpicking` MUST NOT expose commands or flags that perform direct workspace-to-workspace merging (`MergeWorkspace`), perform workspace reset (`BeginReset` / `ConfirmReset`), or bypass the explicit child-handling guard required by `NTPK-TICKET-003`.

**NTPK-CLI-011:** Boolean flags, presence-only flags, repeatable flags, and dash-leading flag values MUST obey the following rules:

1.  **Two-State Boolean Option Flags:** Every two-state boolean option flag (`--expand-siblings`, `--dry-run`, `--overwrite`) MUST support `--<flag>` (`true`) and `--no-<flag>` (`false`). Passing both `--<flag>` and `--no-<flag>` in the same invocation MUST fail with `validation_error` (exit `2`). Implementations MAY additionally accept `--<flag>=true` and `--<flag>=false`.
2.  **Presence-Only Flags:** The five filter selector flags on `query list` (`--root`, `--claimed`, `--unclaimed`, `--ready`, `--not-ready`) are presence-only flags and do not take `--no-*` forms.
3.  **No Delimiter Splitting:** Each occurrence of a repeatable flag (`--label`, `--state`, `--priority`, and `--input` on `bundle combine`) MUST carry one value; implementations MUST NOT split flag values on commas or other delimiters.
4.  **Dash-Leading Values:** Every value-taking flag MUST accept `--flag=-value` for values beginning with `-` (for example, `nitpicking state close-completed --reason=-cleanup` or `nitpicking query list --created-by=-bot`).

### Standard Streams, Non-Interactive Execution, Human Output, and Exit-Code Taxonomy

**NTPK-IO-001:** Every `nitpicking` command MUST ignore `stdin` (including when connected to an open pipe or a TTY) and MUST NOT block waiting for `stdin` EOF or require interactive confirmation prompts to execute or commit mutations.

**NTPK-IO-002:** On success (exit code `0`), every `nitpicking` command MUST write valid UTF-8 human-readable output conforming to The Unicode Standard (Version 16.0.0) to `stdout` and MUST write nothing to `stderr`. Visual layout, ANSI styling, TTY adaptation, and symbol choices for non-token display indicators (such as booleans) are implementation-defined.

**NTPK-IO-003:** On any failure (any non-zero exit code, except where a post-commit `stdout` write failure occurs per `NTPK-OPS-001`), `nitpicking` MUST write nothing to `stdout` and MUST write a non-empty, valid UTF-8 human-readable error message to `stderr` describing the failure cause. Specifically, `stderr` MUST include the expected and actual prefixes on any `prefix_mismatch` failure, all conflicting `ticket_id` values in sorted canonical order on any batch or descendant `claim_conflict` failure (`NTPK-TICKET-003`, `NTPK-STATE-002`), and actionable guidance naming `--children` when omitted on parent deletion (`NTPK-TICKET-003`).

**NTPK-IO-004:** Every `nitpicking` invocation that terminates normally (rather than via an uncaught OS signal such as `SIGINT`, `SIGTERM`, or `SIGKILL`, which terminates with its platform signal status without guaranteeing `stderr` output while still preserving `NTPK-OPS-003` atomicity) MUST exit with a process exit code matching the taxonomy below:

| Exit Code | Failure Category / Outcome | Triggering Conditions |
| --- | --- | --- |
| `0` | Success | Command completed successfully (including bare `nitpicking`, `--help` / `-h`, group help, `--dry-run` previews, `claim break` on an unclaimed ticket, empty query or claim lists, and `workspace doctor` runs that produce a diagnosis with findings). |
| `1` | `storage_error` | Unreadable, uninitialized, corrupted, tampered, or incompatible `.np/` workspace; missing or non-directory target directory on `workspace init`; unsupported bundle format version (`unsupported_version` per `NPB1-CONF-002` or `CORE-COMPAT-001`); duplicate `op_id` with differing semantic content during restore, merge, or combine; filesystem, directory-as-file, or output I/O failure; lock-contention timeout; or unexpected internal failure. |
| `2` | `validation_error` | CLI grammar and syntax errors (unknown command or flag, unexpected positional argument, missing required flag, mutually exclusive flags, invalid UTF-8); missing or invalid required `--prefix` / `NP_PREFIX` on `workspace init`; missing or invalid required `--author` / `NP_AUTHOR`; invalid prefixes, ticket IDs, fields, labels, priorities, states, reasons, timestamps, or options; missing `--children` on parent deletion; malformed or non-deterministic bundle bytes (`invalid_bundle` per `NPB1-CONF-002`) or invalid Causal Tree operations (`CORE-CRDT-007`–`008`, `CORE-CRDT-012`); and disallowed domain preconditions. |
| `3` | `not_found` | No matching `.np/` workspace found during discovery or explicit `--workspace` lookup (except `workspace doctor`, `NTPK-WS-002`–`003`); target ticket does not exist or is deleted; or a supplied `--input <path>` bundle file does not exist. |
| `4` | `claim_conflict` | Missing, mismatched, or unexpected `--claim-token` on `ticket delete`; claimed descendant blocking `ticket delete --children delete`; or claimed matched parent blocking `state close-completed` under `--claim-mode fail_on_claimed`. |
| `5` | `prefix_mismatch` | Supplied ticket ID prefix, `--prefix` / `NP_PREFIX`, or `bundle.prefix` differs from the target workspace's permanent prefix, or bundles passed to `bundle combine` do not all share the first input bundle's prefix. |
| `6` | `already_exists` | `workspace init` targeting a directory that already contains an initialized `.np/` workspace (`CORE-ENV-002`), or `bundle create` / `bundle combine` targeting an `--output <path>` file that already exists when `--overwrite` is not set. |

**NTPK-IO-005:** When multiple error conditions across different exit codes apply to a single invocation, `nitpicking` MUST evaluate failures in the following deterministic order:

1.  **Workspace-Independent CLI and Value Validation (`validation_error`, Exit `2`):** CLI grammar, unknown/missing/mutually exclusive flags, invalid UTF-8 in arguments or consumed environment variables, and all value validation requiring no workspace state (`CORE-TYPE-*`, `--children` token syntax, `--claim-mode` token syntax, non-empty `--input`/`--output`, non-empty `--workspace` on commands other than `bundle combine` and `version`, required `--prefix` / `NP_PREFIX` on `workspace init`, and required `--author` / `NP_AUTHOR` on `ticket delete` and `state close-completed`; opaque `--claim-token` is excluded per `NTPK-CLI-008`) MUST fail before filesystem inspection, workspace discovery, or state mutation.
2.  **Command-Specific Pipeline:**
    - For `version`: no filesystem or workspace inspection occurs (`NTPK-UTIL-001`).
    - For `workspace doctor`: proceed per `NTPK-WS-002`.
    - For `workspace init`: proceed per `CORE-ENV-001`–`002` (`storage_error` exit `1` for missing/non-directory target or corrupted/non-directory `.np`, `already_exists` exit `6` for an already initialized workspace).
    - For `bundle combine` (workspace-free): check `--output` destination guard (`storage_error` exit `1` if existing directory or missing parent directory, `already_exists` exit `6` if existing file without `--overwrite`), then read and decode each `--input` file in supplied order (`not_found` exit `3` if missing, `storage_error` exit `1` on directory, I/O failure, or `unsupported_version`, `validation_error` exit `2` on `invalid_bundle`), then apply `CORE-CRDT-012` validation (`storage_error` exit `1` unsupported version, `validation_error` exit `2` invalid prefix, `prefix_mismatch` exit `5`, `validation_error` exit `2` invalid operations/Causal Tree, `storage_error` exit `1` conflicting duplicate `op_id`).
    - For all other executable commands in Section 8:
        1.  When `--workspace` / `NP_WORKSPACE` is unset, check consistency between explicit `--prefix` / `NP_PREFIX` and any supplied ticket ID (`prefix_mismatch`, exit `5`, per `NTPK-CLI-007` step 2).
        2.  Execute `DiscoverWorkspace` (`NTPK-CLI-007`) and `Open` (`not_found` exit `3`, `prefix_mismatch` exit `5`, or `storage_error` exit `1`).
        3.  For `bundle create`: check `--output` destination guard (`storage_error` exit `1` if existing directory or missing parent directory, `already_exists` exit `6` if existing file without `--overwrite`), then capture, encode, and atomically write the bundle.
        4.  For `bundle restore` and `bundle merge`: read `--input` (`not_found` exit `3` if missing, `storage_error` exit `1` on directory or I/O failure), decode per `NPB1-CONF-002` (`storage_error` exit `1` on `unsupported_version`, `validation_error` exit `2` on `invalid_bundle`), then apply `CORE-CRDT-007` / `CORE-CRDT-008` validation (`storage_error` exit `1` unsupported version, `validation_error` exit `2` invalid prefix, `prefix_mismatch` exit `5`, `validation_error` exit `2` invalid operations/Causal Tree, `storage_error` exit `1` conflicting duplicate `op_id`).
        5.  For `ready`, `ticket`, `state`, `claim`, `query`, and `rel` commands: apply `CORE-ERR-004` steps 3–6 (`prefix_mismatch` exit `5`, `not_found` exit `3`, domain preconditions `validation_error` exit `2`, then local claim conflicts `claim_conflict` exit `4`).

**NTPK-IO-006:** All text exchanged through CLI arguments, consumed environment variables, `stdout`, and `stderr` MUST be valid UTF-8 sequences of Unicode scalar values conforming to The Unicode Standard (Version 16.0.0) and RFC 9839 Unicode Assignables where required by `CORE-TYPE-002`. Any invalid UTF-8 byte sequence in CLI arguments or consumed environment variables MUST fail with `validation_error` (exit `2`). Stored user-supplied strings MUST be emitted verbatim without silent Unicode normalization or case folding.

**NTPK-IO-007:** Every timestamp input accepted by `nitpicking` (`workspace doctor --reference-time`) MUST accept valid RFC 3339 timestamps carrying an explicit `Z` or `±HH:MM` offset at or after `1970-01-01T00:00:00Z` (floored toward `1970-01-01T00:00:00Z` to whole milliseconds per `CORE-TYPE-014`); malformed timestamps, `:60` leap seconds, and pre-1970 instants MUST fail with `validation_error` (exit `2`). Whenever `nitpicking` displays a timestamp (`created_at`, `claimed_at`, `wall_time`) on `stdout`, it MUST reflect the stored whole-millisecond UTC instant (`CORE-TYPE-014`), while the human-readable display format (such as RFC 3339 UTC, local time, or relative formatting) is implementation-defined.

**NTPK-IO-008:** `nitpicking` MUST NEVER emit, display, or leak any secret `claim_token` value on `stdout` or `stderr` in any command — explicitly including `claim list`, `claim break`, `ticket show`, `query list`, `ticket delete`, `state close-completed`, and all error messages (`CORE-CLAIM-007`, `CORE-ERR-002`).

**NTPK-IO-009:** Wherever Section 8 specifies default ticket order, tickets MUST be ordered deterministically by:

1.  `priority` highest urgency first (`P0`, then `P1`, `P2`, `P3`, `P4`);
2.  `created_at` ascending (oldest parsed UTC instant first);
3.  canonical `ticket_id` ascending (unsigned UTF-8 byte order).

### Pre-Effect Validation, Atomicity, Concurrency, and Interruption Safety

**NTPK-OPS-001:** Every workspace-mutating or file-writing command (`workspace init`, `ticket delete`, `state close-completed`, `claim break`, `bundle create`, `bundle restore`, `bundle merge`, and `bundle combine`) MUST complete all validation (`NTPK-IO-005`) before modifying any durable workspace state, local claim state, or destination bundle file: any failure detected before commit MUST leave the workspace and any pre-existing destination file observably unchanged (`CORE-ERR-003`). Writing a bundle file (`bundle create`, `bundle combine`) MUST use atomic file replacement so that a write failure or interruption never leaves a truncated or partially written bundle at `--output`. If writing the `stdout` summary fails after a workspace mutation or bundle file write has already committed, the committed effect stands and `nitpicking` MUST exit with code `1` (writing a human-readable error message to `stderr` if `stderr` is writable).

**NTPK-OPS-002:** Concurrent invocations of `nitpicking` (and concurrent invocations of other `core`-based tools) targeting the same `.np/` workspace MUST serialize mutations atomically via `core`'s concurrency guarantees (`CORE-CONC-001`–`004`), using `core`'s finite positive default lock-contention timeout, ensuring that lock-contention timeouts fail cleanly with `storage_error` (exit `1`) without corrupting persisted workspace data or local claims.

**NTPK-OPS-003:** Every `nitpicking` invocation MUST delegate durable and local-claim writes atomically to `core` and perform bundle file writes via atomic replacement so that unexpected termination or interruption (`SIGINT` / `SIGTERM`) either commits the complete change or leaves prior workspace state and pre-existing output files intact without corruption.

**NTPK-OPS-004:** Every `nitpicking` invocation MUST run synchronously to completion within a single process without spawning persistent background daemons, opening network connections, requiring user accounts, or installing or invoking version-control hooks.


## 8. Command Behavioral Contracts

Every command below honors all shared invocation, flag, stream, token-omission, ordering, atomicity, and exit-code requirements in Section 7 in addition to its command-specific contract. Unless a requirement mandates a specific domain token or ordering, human-readable presentation (including layout, styling, boolean symbols, timestamp formatting, and prose wording) is implementation-defined provided all required information content is conveyed clearly.

### 8.1 Root Ready Queue (`nitpicking ready`)

#### `nitpicking ready`

Synopsis: `nitpicking ready [--label <filter>...] [shared-flags]`

**NTPK-READY-001:** `nitpicking ready` MUST accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`), invoke `core.ListReady` (`CORE-QUERY-003`), and exit `0` (empty `stderr`):

1.  When one or more ready leaf tickets match every supplied `--label` filter under AND semantics, `stdout` MUST display every matching ticket in default ticket order (`NTPK-IO-009`), showing at minimum each ticket's canonical `ticket_id`, `priority`, and `title`.
2.  When zero ready leaf tickets match, `stdout` MUST NOT display any ticket IDs and SHOULD indicate that no ready tickets matched.

### 8.2 Ticket Commands (`nitpicking ticket`)

#### `nitpicking ticket show`

Synopsis: `nitpicking ticket show --ticket <ticket_id> [shared-flags]`

**NTPK-TICKET-001:** `nitpicking ticket show` MUST require `--ticket <ticket_id>`, invoke `core.GetTicket` (`CORE-QUERY-001`), fail with `not_found` (exit `3`) if `<ticket_id>` does not exist or is deleted, and on success exit `0` (empty `stderr`) writing complete human-readable ticket detail to `stdout` containing at minimum (while omitting all `claim_token` values per `NTPK-IO-008`):

1.  Canonical `ticket_id`, `title`, `priority`, `state`, creating `author`, `created_at` (`NTPK-IO-007`), and `child_count`.
2.  `description` (when non-empty) and `acceptance_criteria` (when non-empty).
3.  `parent` canonical ID (when non-null).
4.  Every attached label `key:value` pair, ordered by lowercase ASCII case-folded key ascending in unsigned ASCII byte order.
5.  Computed `ready` status and, whenever `ready` is `false`, every active `reasons_not_ready` condition token in canonical order (`CORE-READY-002`, `CORE-READY-003`).
6.  Claim status and, whenever claimed, `claim_author` and `claimed_at` (`NTPK-IO-007`).
7.  Active `blocked_by`, `blocks`, and `related_to` relationships clearly distinguished by relationship type (omitting deleted targets, with each type's target IDs ordered by canonical `ticket_id` ascending).
8.  All `comments` in chronological order (`CORE-CRDT-005`), displaying each comment's `author`, `created_at` (`NTPK-IO-007`), and `body`.

#### `nitpicking ticket delete`

Synopsis: `nitpicking ticket delete --ticket <ticket_id> [--children <delete|detach|dangling>] [--claim-token <token>] [shared-flags]`

**NTPK-TICKET-002:** `nitpicking ticket delete` MUST require `--ticket <ticket_id>` and a valid acting caller identity (`NTPK-CLI-006`), accept optional `--children <delete|detach|dangling>` (rejecting any other value with `validation_error` and exit `2` before workspace discovery) and optional opaque `--claim-token <token>` (`NTPK-CLI-008`), and invoke `core.DeleteTicket` (`CORE-TICKET-015`–`017`) on tickets in any state (`open`, `deferred`, or `closed`):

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

### 8.3 State Transition Commands (`nitpicking state`)

#### `nitpicking state close-completed`

Synopsis: `nitpicking state close-completed --reason <text> [--label <filter>...] [--claim-mode <fail_on_claimed|skip_claimed>] [--dry-run | --no-dry-run] [shared-flags]`

**NTPK-STATE-001:** `nitpicking state close-completed` MUST require `--reason <text>` (`CORE-TYPE-013`) and a valid acting caller identity (`NTPK-CLI-006`), accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`, AND semantics), optional `--claim-mode <fail_on_claimed|skip_claimed>` (default `fail_on_claimed`; any other value fails with `validation_error` and exit `2`), and optional `--dry-run | --no-dry-run` (default `false`), validate all parameters even when `--dry-run` is `true`, and invoke `core.CloseCompleted` (`CORE-TICKET-013`) using single-pass selection of `open` tickets whose `reasons_not_ready` already contains `descendants_closed` prior to the call.

**NTPK-STATE-002:** Executing `nitpicking state close-completed` (`NTPK-STATE-001`) MUST observe the following dry-run, execution, and reporting rules:

1.  **Dry-Run Preview (`--dry-run`):** MUST leave workspace state and local claims completely unmodified, MUST NOT fail on claimed candidates regardless of `--claim-mode` (`CORE-TICKET-013`), and MUST exit `0` (empty `stderr`) writing a human-readable preview to `stdout` that clearly indicates dry-run mode, lists every matched candidate `ticket_id` in sorted canonical order (or clearly indicates zero matches), and identifies every claimed candidate `ticket_id` in sorted canonical order (without leaking any `claim_token`).
2.  **Execution (`--no-dry-run` or Omitted):** Under `fail_on_claimed`, if any matched ticket holds an active local claim, MUST fail atomically with `claim_conflict` (exit `4`) naming every conflicting claimed `ticket_id` in sorted canonical order on `stderr` without modifying any ticket or claim. Under `skip_claimed`, MUST atomically close all unclaimed matches with `--reason` as an atomic comment on each closed ticket and leave claimed matches untouched.
3.  **Execution Output:** On successful execution (exit `0`, empty `stderr`), `stdout` MUST list every closed `ticket_id` in sorted canonical order (or clearly indicate zero tickets were closed) and, whenever claimed tickets were skipped under `skip_claimed`, list every skipped `ticket_id` in sorted canonical order.

### 8.4 Local Claim Commands (`nitpicking claim`)

#### `nitpicking claim list`

Synopsis: `nitpicking claim list [--state <open|deferred|closed>...] [--label <filter>...] [--priority <P0..P4>...] [shared-flags]`

**NTPK-CLAIM-001:** `nitpicking claim list` MUST invoke `core.ListTickets` (`CORE-QUERY-002`) with `claimed: true`, combining all distinct filter dimensions and all repeated `--label` filters (`CORE-TYPE-017`) under AND semantics — while repeated `--state` values (`open`, `deferred`, `closed` per `CORE-TYPE-007`) match any listed state (OR / set membership) and repeated `--priority` values (`P0`–`P4`, `p0`–`p4`, or `0`–`4` per `CORE-TYPE-006`) match any listed priority (OR / set membership) — and exit `0` (empty `stderr`):

1.  When matching claimed tickets exist, `stdout` MUST display every matching ticket in default ticket order (`NTPK-IO-009`), showing at minimum each ticket's canonical `ticket_id`, `priority`, `state`, `title`, `claim_author`, and `claimed_at` (`NTPK-IO-007`), while omitting all secret `claim_token` values (`NTPK-IO-008`).
2.  When zero claimed tickets match, `stdout` MUST NOT display any ticket IDs and SHOULD indicate that no active claims matched.

#### `nitpicking claim break`

Synopsis: `nitpicking claim break --ticket <ticket_id> [shared-flags]`

**NTPK-CLAIM-002:** `nitpicking claim break` MUST require `--ticket <ticket_id>`, MUST NOT require `--author` / `NP_AUTHOR` (`NTPK-CLI-006`), MUST reject `--claim-token` as an unknown flag (`NTPK-CLI-008`), and MUST invoke `core.BreakClaim` (`CORE-CLAIM-006`):

1.  If `<ticket_id>` does not exist or is deleted, it MUST fail with `not_found` (exit `3`).
2.  If `<ticket_id>` held an active local claim, it MUST atomically remove that claim without requiring its `claim_token`, exit `0` (empty `stderr`), and report on `stdout` the canonical `ticket_id`, that the claim was broken, and the prior claim's `claim_author` and `claimed_at` (`NTPK-IO-007`), without emitting any `claim_token` (`NTPK-IO-008`).
3.  If `<ticket_id>` had no active local claim, it MUST succeed idempotently with exit `0` (empty `stderr`) and clearly report on `stdout` that `<ticket_id>` had no active claim.

### 8.5 Query Commands (`nitpicking query`)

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

#### `nitpicking query tally`

Synopsis: `nitpicking query tally [shared-flags]`

**NTPK-QUERY-002:** `nitpicking query tally` MUST resolve and open the target workspace (`NTPK-CLI-007`), invoke `core.GetTally` (`CORE-QUERY-013`), and exit `0` (empty `stderr`) writing a human-readable workspace summary to `stdout` containing at minimum:

1.  The total count of non-deleted tickets.
2.  Counts for each of the three states (`open`, `deferred`, and `closed`).
3.  The `ready` ticket count.
4.  The total `claimed` ticket count across all states (`open`, `deferred`, and `closed`).
5.  Every `reasons_not_ready` condition token (`CORE-READY-002`, `CORE-READY-003`) whose count is greater than `0`, paired with its exact count, clearly distinguishing total `claimed` across all states from the `reasons_not_ready` `claimed` count of claimed `open` tickets (implementations MAY additionally display zero-count tokens).

### 8.6 Relationship Commands (`nitpicking rel`)

#### `nitpicking rel tree`

Synopsis: `nitpicking rel tree --ticket <ticket_id> [--expand-siblings | --no-expand-siblings] [shared-flags]`

**NTPK-REL-001:** `nitpicking rel tree` MUST require `--ticket <ticket_id>`, default `--expand-siblings` to `false`, invoke `core.GetTicketTree` (`CORE-QUERY-009`), fail with `not_found` (exit `3`) if `<ticket_id>` does not exist or is deleted, and on success exit `0` (empty `stderr`) writing a cycle-safe human-readable hierarchy tree to `stdout` containing at minimum:

1.  Every displayed node's canonical `ticket_id`, `priority`, `state`, and `title`, arranged in depth-first hierarchy order with children and siblings at every level ordered in default ticket order (`NTPK-IO-009`) and hierarchy nesting visually preserved.
2.  An unambiguous marker distinguishing the focused `<ticket_id>` from ancestors, siblings, and descendants.
3.  When `--expand-siblings` is `false`, compact entries for siblings along the ancestry path (showing their `child_count` when greater than `0`, without expanding their descendant subtrees); when `--expand-siblings` is `true`, full expansion of sibling subtrees. Consistent with `CORE-QUERY-009`, the top ancestor itself MUST NOT list siblings even when `--expand-siblings` is `true`.
4.  Whenever the top ancestor has a dangling `parent`, an explicit dangling-parent indicator displaying that dangling parent ID.
5.  Whenever the upward ancestry walk terminated on a post-merge `parent` cycle, an explicit cycle-detected indicator while terminating cleanly without duplicating ancestry-chain nodes as descendants.

### 8.7 Workspace Commands (`nitpicking workspace`)

#### `nitpicking workspace init`

Synopsis: `nitpicking workspace init [shared-flags]`

**NTPK-WS-001:** `nitpicking workspace init` MUST require a project prefix satisfying `CORE-TYPE-003` (1–10 uppercase ASCII letters) supplied via `--prefix` or `NP_PREFIX` (with `--prefix` overriding `NP_PREFIX`; failing with `validation_error` and exit `2` before filesystem inspection if neither is set or if invalid), select the target project `root_dir` using `--workspace` / `NP_WORKSPACE` (with `--workspace` overriding `NP_WORKSPACE`, defaulting to the current working directory when neither is set, failing with `validation_error` and exit `2` on explicit `--workspace ""`, resolving relative paths against the current working directory, and taking the parent directory as `root_dir` whenever the lexically cleaned path's final segment is `.np` so both `<project>` and `<project>/.np` initialize `<project>/.np`), accept and ignore `--author` and `NP_AUTHOR` without validation (`NTPK-CLI-006`), and delegate to `core.Init(root_dir, prefix)` (`CORE-ENV-001`–`002`):

1.  If `<root_dir>/.np/` already contains an initialized workspace, `nitpicking workspace init` MUST fail with `already_exists` (exit `6`) without modifying existing workspace data.
2.  If `<root_dir>` does not exist or is not a directory, if `<root_dir>/.np` is an existing non-directory file, or if `<root_dir>/.np/` is a non-empty uninitialized or corrupted directory, it MUST fail with `storage_error` (exit `1`).
3.  On success (exit `0`, empty `stderr`), `stdout` MUST display the canonical absolute path to the created `.np` directory, the permanent `prefix`, and the generated workspace `replica_id`.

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

**Note:** Reflecting `core.Diagnose`'s `fixable` status without masking it informs human operators whether an automated `core` remediation exists for a finding, even though `nitpicking` version `0.1.0` does not expose `ApplyFix`.

### 8.8 CRDT Bundle Commands (`nitpicking bundle`)

#### Shared Bundle Format Rules

**NTPK-BUNDLE-001:** Every `nitpicking bundle` command (`create`, `restore`, `merge`, and `combine`) MUST read and write canonical version `1` binary bundles strictly conforming to the Nitpicking Bundle v1 (`bundle-format/v1`) File Format Specification:

1.  Every bundle written by `bundle create` or `bundle combine` MUST satisfy `NPB1-CONF-001` (canonical Core Deterministic CBOR Sequence, tag `55799`, magic `"NPB\0"`, `bundle_version: 1`, strictly ascending 4-tuple operation-stamp order, zero trailing bytes, excluding all local claims and reset tokens).
2.  Every bundle read by `bundle restore`, `bundle merge`, or `bundle combine` MUST be validated by a conformant version `1` reader per `NPB1-CONF-002`: `unsupported_version` MUST map to `storage_error` (exit `1`), and `invalid_bundle` MUST map to `validation_error` (exit `2`), before invoking `core` semantic validation.

#### `nitpicking bundle create`

Synopsis: `nitpicking bundle create --output <path> [--overwrite | --no-overwrite] [shared-flags]`

**NTPK-BUNDLE-002:** `nitpicking bundle create` MUST require `--output <path>` (rejecting `--output ""` with `validation_error` and exit `2`), default `--overwrite` to `false`, resolve and open the target workspace (`NTPK-CLI-007`), and behave as follows:

1.  If the parent directory of `--output <path>` does not exist, `nitpicking bundle create` MUST NOT create it and MUST fail with `storage_error` (exit `1`). If `--output <path>` already exists as a directory, it MUST fail with `storage_error` (exit `1`) without modifying it (even when `--overwrite` is set). If `--output <path>` already exists as a file and `--overwrite` is `false`, it MUST fail with `already_exists` (exit `6`) without modifying it.
2.  Invoke `core.CreateBundle` (`CORE-CRDT-006`), encode the logical `Bundle` per `NTPK-BUNDLE-001`, and write the bytes atomically to `--output <path>` (`NTPK-OPS-001`), leaving workspace durable state and local claims completely unmodified.
3.  On success (exit `0`, empty `stderr`), `stdout` MUST display the output file path, workspace `prefix`, `bundle_version` (`1`), and `operation_count` written.

#### `nitpicking bundle restore`

Synopsis: `nitpicking bundle restore --input <path> [shared-flags]`

**NTPK-BUNDLE-003:** `nitpicking bundle restore` MUST require `--input <path>` (rejecting `--input ""` with `validation_error` and exit `2`) and behave as follows:

1.  Resolve and open the target workspace per `NTPK-CLI-007` (explicit `--workspace`, explicit `--prefix`, or nearest `.np/` workspace — NEVER inferring prefix from the bundle header).
2.  Read `--input <path>` (`not_found` exit `3` if the file does not exist; `storage_error` exit `1` if a directory or unreadable), decode per `NTPK-BUNDLE-001`, and invoke `core.RestoreBundle` (`CORE-CRDT-007`). Any format, prefix, Causal Tree, or conflicting duplicate `op_id` failure MUST leave target workspace durable state and local claims completely unmodified.
3.  On success (exit `0`, empty `stderr`), target workspace durable state is atomically replaced with the bundle's exact operation set, all active local claims and persisted reset tokens are cleared, a fresh `replica_id` is generated, the workspace Hybrid Logical Clock is updated from `(0, 0)` per `CORE-CRDT-007`, and `stdout` MUST report the canonical absolute `.np` target workspace path, `prefix`, restored `operation_count`, and that active local claims were cleared.

#### `nitpicking bundle merge`

Synopsis: `nitpicking bundle merge --input <path> [--dry-run | --no-dry-run] [shared-flags]`

**NTPK-BUNDLE-004:** `nitpicking bundle merge` MUST require `--input <path>` (rejecting `--input ""` with `validation_error` and exit `2`), default `--dry-run` to `false`, resolve and open the target workspace per `NTPK-CLI-007` (NEVER inferring prefix from the bundle header), read and decode `--input <path>` (`not_found` exit `3` if missing; `storage_error` exit `1` on directory, I/O failure, or `unsupported_version`; `validation_error` exit `2` on `invalid_bundle`), and invoke `core.MergeBundle(bundle, {dry_run})` (`CORE-CRDT-008`–`010`):

1.  When `--dry-run` is `true`, all validation and duplicate `op_id` conflict checks MUST execute while leaving durable operations, HLC, materialized ticket state, and local claims completely unmodified.
2.  When `--dry-run` is `false`, the merge MUST commit atomically while preserving active local claims on surviving target tickets (removing a local claim only if the merged state permanently deletes that ticket) and MUST NEVER abort merely because concurrent edits produce conflicts or structural anomalies (`CORE-CRDT-010`).
3.  On success (exit `0`, empty `stderr`), `stdout` MUST display a clear human-readable `MergeReport` containing at minimum:
    - whether the run was a dry-run preview or a committed merge;
    - `operations_added` and `operations_already_present` counts;
    - every entry in `conflicts` in deterministic `CORE-CRDT-010` order `(ticket_id, category, field_or_key)`, showing `ticket_id`, `category`, `field_or_key` (when non-null), and both `local_op` and `incoming_op` (`op_id`, `author`, `wall_time` per `NTPK-IO-007`);
    - every entry in `structural_anomalies` in deterministic `CORE-CRDT-010` order `(anomaly_type, first_ticket_id)`, showing `anomaly_type` and every affected `ticket_id` in sorted canonical order.

#### `nitpicking bundle combine`

Synopsis: `nitpicking bundle combine --input <path>... --output <path> [--overwrite | --no-overwrite] [shared-flags]`

**NTPK-BUNDLE-005:** `nitpicking bundle combine` MUST execute purely in memory without inspecting, requiring, or opening any `.np/` workspace (accepting and ignoring `--workspace`, `--prefix`, `--author`, and `NP_WORKSPACE`, `NP_PREFIX`, `NP_AUTHOR` without validation per `NTPK-CLI-005`–`006`), MUST require at least one `--input <path>` (repeatable, preserving argument order as `[B_1, B_2, ..., B_n]`, rejecting empty `""` paths with `validation_error` and exit `2`) and `--output <path>` (rejecting `--output ""` with `validation_error` and exit `2`), default `--overwrite` to `false`, and behave as follows:

1.  If the parent directory of `--output <path>` does not exist, `nitpicking bundle combine` MUST NOT create it and MUST fail with `storage_error` (exit `1`). If `--output <path>` already exists as a directory, it MUST fail with `storage_error` (exit `1`) without modifying it (even when `--overwrite` is set). If `--output <path>` already exists as a file and `--overwrite` is `false`, it MUST fail with `already_exists` (exit `6`) without modifying it.
2.  Read and decode every `--input <path>` in supplied order (`not_found` exit `3` if missing; `storage_error` exit `1` on directory, I/O failure, or `unsupported_version`; `validation_error` exit `2` on `invalid_bundle`).
3.  Invoke `core.CombineBundles(bundles)` (`CORE-CRDT-012`), encode the resulting canonical merged `Bundle` per `NTPK-BUNDLE-001`, and write it atomically to `--output <path>` (`NTPK-OPS-001`) only after all inputs have been read and combined (so overwriting an input file path when `--overwrite` is set succeeds safely).
4.  On success (exit `0`, empty `stderr`), `stdout` MUST display the output file path, `prefix`, `bundle_version` (`1`), total combined `operation_count`, and the complete `MergeReport` evaluated relative to `B_1`:
    - `operations_added` and `operations_already_present` counts;
    - every entry in `conflicts` in deterministic `CORE-CRDT-010` order `(ticket_id, category, field_or_key)`, showing `ticket_id`, `category`, `field_or_key` (when non-null), and both `local_op` and `incoming_op` (`op_id`, `author`, `wall_time` per `NTPK-IO-007`);
    - every entry in `structural_anomalies` in deterministic `CORE-CRDT-010` order `(anomaly_type, first_ticket_id)`, showing `anomaly_type` and every affected `ticket_id` in sorted canonical order.

### 8.9 Version Command (`nitpicking version`)

#### `nitpicking version`

Synopsis: `nitpicking version [shared-flags]`

**NTPK-UTIL-001:** `nitpicking version` MUST execute without requiring any `.np/` workspace (accepting and ignoring shared flags and `NP_WORKSPACE`, `NP_PREFIX`, `NP_AUTHOR` without validation per `NTPK-CLI-005`–`006`) and MUST exit `0` (empty `stderr`) writing human-readable version information to `stdout` containing at minimum:

- the `nitpicking` CLI Semantic Versioning 2.0.0 version string,
- the supported `core` contract Semantic Versioning 2.0.0 version string (`0.1.0`),
- the supported canonical bundle format version integer (`1`), and
- the target operating system and processor architecture.

Implementations MAY include additional build metadata (such as commit hash or build timestamp).


## 9. Deliberate Omissions

- **Human Output Presentation, Formatting, Styling, and Terminal Ergonomics:** Table borders, column widths, padding, alignment, headings, narrow-versus-wide terminal reflow, ANSI escape handling, TTY detection, `NO_COLOR` behavior, boolean display conventions (such as `true`/`false`, `yes`/`no`, checkmark/cross glyphs, or colored badges), timestamp display formatting on `stdout`, prose phrasing, empty-list wording, and optional interactive TTY pagers or scrollable TUI read views are intentionally left implementation-defined. Conformance verifies exit codes, stream separation, required domain tokens, deterministic ordering, token omission, and required information content — not output layout parity across implementations.
- **Machine-Readable JSON Mode (`--json`):** A normative JSON output mode is intentionally omitted from `nitpicking` version `0.1.0` because `nitpicking` targets human operators while companion agent tooling owns strict JSON schemas; compatible implementations remain free to offer `--json` as an extension under Section 5.
- **CLI Flag-Parser Edge Cases:** Parser edge cases not affecting core invocation — such as repeating non-repeatable flags, interleaving `--help` with invalid flags, or short single-letter aliases beyond `-h` — are intentionally left to standard CLI libraries.
- **Workspace-to-Workspace Merge and Workspace Reset:** Direct `MergeWorkspace` and guarded `BeginReset` / `ConfirmReset` commands are intentionally excluded from `nitpicking` version `0.1.0`.
- **Day-to-Day Ticket Authoring and Automated Fixes:** Ticket creation, editing, commenting, labeling, relationship editing, single-ticket state transitions, `$EDITOR` workflows, and `ApplyFix` are deferred from `nitpicking` version `0.1.0` (while `nitpicking`'s command tree aligns with `np` so these commands can be added smoothly in future versions).
- **Portable Bulk Export/Import, Legacy Migration, and Ecosystem Add-Ons:** Plain JSON/JSONL `export` and `import`, external tracker bridges, legacy database migration, Agent Skill installation, shell completion generators, Git merge-conflict drivers, bundle surgery, and web UIs are intentionally excluded from `nitpicking` version `0.1.0`.
- **Wall-Clock Override:** Aside from `workspace doctor --reference-time`, `nitpicking` intentionally exposes no global clock-override flag or environment variable; conformance verification requiring controlled historical timestamps prepares workspaces externally via `core`.
- **Performance, Bundle Size, and Lock Timeout Bounds:** Normative startup latency, throughput, memory ceilings, maximum bundle file sizes, and default lock-contention timeout durations are intentionally omitted so conformance verification focuses on observable behavioral correctness, safety guards, atomicity, and concurrency safety across stacks.


## 10. Referenced Resources

- **Nitpicking Bundle v1 (`bundle-format/v1`) File Format Specification** — Version `0.1.0` (`2026-12-03`), `specs/bundle-format/v1/SPEC.md`.
- **Nitpicking Core Library (`core`) Behavioral Specification** — Version `0.1.0` (`2026-12-02`), `specs/core/SPEC.md`.
- **RFC 3339** — _Date and Time on the Internet: Timestamps_, IETF RFC 3339 (July 2002), https://www.rfc-editor.org/rfc/rfc3339
- **RFC 9839** — _Unicode Character Repertoire Subsets_, IETF RFC 9839 (August 2025), https://www.rfc-editor.org/rfc/rfc9839
- **Semantic Versioning 2.0.0** — Tom Preston-Werner, _Semantic Versioning 2.0.0_, https://semver.org/spec/v2.0.0.html
- **The Unicode Standard** — Unicode Consortium, _The Unicode Standard, Version 16.0.0_ (September 2024), https://www.unicode.org/versions/Unicode16.0.0/
