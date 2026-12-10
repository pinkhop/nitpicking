# Nitpicking CLI (`np`) — Behavioral Specification

- **Version:** 0.8.0
- **Version Date:** 2026-12-08
- **Status:** Draft


## 1. Purpose

This specification defines the implementation-neutral, black-box behavioral contract for `np`, the agent-facing, JSON-only command-line interface to the Nitpicking local-first issue-tracking system. Built on the Nitpicking `core` library, `np` lets solo developers, scripts, and multiple concurrent coding agents across platforms create, organize, query, comment on, claim, and transition tickets inside local `.np/` workspaces without background daemons, network access, version-control hooks, or human terminal formatting.

Administrative and destructive operations — including workspace initialization, workspace reset, ticket deletion, claim breaking, batch closing of completed parents, CRDT bundle backup and restore, database merging, portable bulk import and export, and Agent Skill installation — are intentionally withheld from `np` so autonomous agents operate within a narrow, auditable, non-destructive trust boundary.


## 2. Scope

### In Scope

- Executable invocation (`np`), built-in plain-Markdown agent orientation when invoked with no subcommand or flags, plain-text `--help` / `-h` discovery across the full command tree, and strict discoverability with zero hidden commands or hidden flags.
- Single-role positional primary arguments on designated leaf commands paired with named flags for remaining options, shared workspace, prefix, and caller-author flags (`--workspace`, `--prefix`, `--author`) with environment-variable fallbacks (`NP_WORKSPACE`, `NP_PREFIX`, `NP_AUTHOR`), and prefix-aware upward `.np/` workspace discovery.
- Strictly JSON-only operational input (via `stdin` for commands accepting structured content) and bare RFC 8259 JSON output on `stdout` following command-query separation (write commands return only newly generated or computed outcomes; `ticket show` returns full ticket detail while list and search queries return compact summaries), paired with structured JSON error objects on `stderr` and a fixed workflow exit-code taxonomy.
- Root-level ready queue shortcut (`np ready`), day-to-day ticket creation (with optional atomic claim-on-create), full detail retrieval, partial-update editing, operation-stamp audit history, and descendant progress inspection (`np ticket`).
- Claim-gated ticket state transitions (`np state close`, `np state defer`, `np state undefer`) supporting optional uniform same-state cascading, claim release-or-retain controls, and single-ticket or label-filtered batch undeferral.
- Local work-claim acquisition by ticket ID or atomic priority-ordered pickup from the ready queue, explicit claim release, and strict `claim_token` omission (`np claim`).
- Composable AND-semantics ticket listing, blocked queue, immediate closable-parent listing (`np query closable`), full-text ticket search, and workspace tallies (`np query`).
- Typed directional blocking relationships (`blocked_by`, `blocks`), symmetric informational relationships (`related_to`), grouped relationship summaries, full active relationship graphs, and cycle-safe focused ticket trees (`np rel`).
- Workspace-owned `key:value` labeling with case-insensitive key matching, reserved `np-` key rejection, hierarchical parent-to-descendant label propagation, and label vocabulary discovery (`np label`).
- Append-only ticket comments and scoped comment search (`np comment`).
- Workspace identity inspection, read-only workspace health diagnostics, and strictly restricted per-check structural fixes with `--dry-run` preview (`np workspace`).
- Workspace-free session-author generation (`np author`) and build/version metadata reporting (`np version`).

### Out of Scope

- Workspace initialization (`Init`), workspace reset (`Reset`), permanent ticket deletion (`DeleteTicket` and `--children=<mode>` guards), claim breaking (`BreakClaim`), and batch closing of completed parents (`CloseCompleted`).
- CRDT bundle creation, restoration, and workspace or bundle merging (`CreateBundle`, `RestoreBundle`, `MergeBundle`, `MergeWorkspace`, `CombineBundles`), as well as serialized bundle wire formats.
- Portable bulk JSON export and import, external issue-tracker bridges, and migration from legacy databases.
- Agent Skill file installation, shell completion scripts, human pretty-printed tables, ANSI color layouts, interactive terminal prompts, and interactive forms.
- Background daemons, remote synchronization, network access, user accounts, authentication servers, version-control hooks, and AI agent orchestration.
- Internal implementation languages, CLI parsing frameworks, storage layouts, and packaging formats.


## 3. Assumptions

- The host environment provides a local filesystem, standard input (`stdin`), standard output (`stdout`), standard error (`stderr`), environment variables, command-line arguments, and integer process exit statuses.
- Workspaces operated on by `np` are initialized externally by a conformant tool implementing the Nitpicking `core` library contract (`specs/core/SPEC.md`).
- The underlying `core` implementation enforces CRDT persistence, Hybrid Logical Clock progression, computed readiness, and cross-process workspace locking as defined in the Nitpicking Core Library (`core`) Behavioral Specification (and may additionally provide non-reversible token storage and out-of-band tamper detection).
- Callers running `np` inside automated harnesses or scripts read `stdout`, `stderr`, and the process exit code independently.


## 4. Constraints

- **Technology Neutrality:** No requirement in this specification mandates a programming language, runtime, CLI parsing library, JSON library, storage engine, or operating-system package.
- **Zero-Ceremony Local Execution:** Every `np` invocation runs to completion synchronously within a single process without spawning background daemons, opening network connections, or invoking version-control hooks (`NP-OPS-004`).
- **Strict CLI Discoverability:** Every functional command, subcommand, and flag appears in `--help` output; hidden commands and hidden flags are prohibited (`NP-CLI-004`).
- **Single-Role Positional Primary Arguments:** At most one positional argument role is accepted per leaf command (replacing its primary target flag where designated); remaining arguments use named flags. Missing required positional arguments and unexpected or excess positional arguments fail with `validation_error` (exit `2`) (`NP-CLI-003`, `NP-CLI-005`). Flag-versus-positional ordering is deliberately unspecified per Section 9.
- **JSON-Only Machine Interface:** Every command other than bare `np` orientation and `--help` / `-h` emits valid UTF-8 JSON conforming to RFC 8259 on `stdout` on success or a structured JSON error object on `stderr` on failure, without pretty-printed tables, ANSI escape codes, or interactive prompts (`NP-CLI-001`, `NP-CLI-002`, `NP-IO-004`, `NP-IO-005`).
- **No Destructive or Privileged Administrative Surface:** `np` excludes workspace initialization, workspace reset, ticket deletion, claim breaking, batch close-completed, CRDT bundle backup and restore, database or bundle merging, portable bulk import and export, and Agent Skill installation (`NP-CLI-010`).
- **Boundary Contract with `core`:** All durable ticket semantics, validation rules, hierarchy limits, readiness computation, local claim rules, and error categories follow the Nitpicking Core Library (`core`) Behavioral Specification (Version `0.8.0`).


## 5. Conventions and Conformance

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in BCP 14 (RFC 2119 and RFC 8174) when, and only when, they appear in all capitals, as shown here.

Within this document, the Purpose section, sections whose headings are marked "(Non-normative)", and passages labeled "Note", "Rationale", or "Example" are non-normative: they explain the requirements and impose no obligations. All other content of this document is normative.

### Conformance Boundary

This specification establishes the behavioral floor for conformance, not the ceiling. A conformant implementation satisfies every applicable normative requirement in this document. An implementation is permitted to provide additional compatible flags, flag extensions, or helper subcommands so long as no addition is hidden from `--help`, conflicts with a normative requirement, weakens a required guarantee, alters a required JSON response contract, or violates a stated constraint (such as introducing excluded administrative or destructive capabilities).

Every JSON response object defined in this specification is **closed** (exact documented field set, with no undocumented additive fields) unless a requirement explicitly permits additional fields — specifically `np version` build metadata (`NP-UTIL-002`) and `error.context` (`NP-IO-005`). Conformance compares **parsed JSON values** (types, exact decoded strings, array order, and closed object key sets) rather than raw byte formatting, whitespace, escape-sequence style, or JSON object key order.

**Note:** This specification deliberately leaves peripheral CLI and encoding details unspecified rather than forcing every implementation to be byte-for-byte identical. Conformant `np` implementations are expected to feel familiar rather than identical — much like BSD and GNU `tar` agree on core operations while differing in edge-case flag handling and runtime packaging. Details shaped by standard libraries and host environments (such as flag-parser corner cases, JSON whitespace and escape choices, help layout, and how the `np` command is launched on a given runtime) are expected to vary across stacks so long as the core command tree, JSON contracts, exit codes, and safety boundaries remain consistent.

### Invocation Synopsis Notation

Command synopses in Section 8 use the following conventions:

- `np <group> <subcommand>` or `np <command>` shows literal command tokens.
- `<name>` denotes a required positional argument or required flag value; `<a|b|c>` or `<P0..P4>` denotes a required value drawn from the listed literals or range; `<filter>` denotes a label filter (`key:value` or `key:*`).
- `[<name>]` or `[token]` denotes an optional positional argument or optional flag.
- `...` denotes a repeatable flag.
- `a | b` denotes mutually exclusive argument or flag forms; `(a | b)` denotes a required mutually exclusive choice.
- `[shared-flags]` denotes the three shared flags (`--workspace`, `--prefix`, `--author`).

### Requirement Identifiers

Every normative requirement carries a unique, stable, category-prefixed identifier of the form `NP-<CATEGORY>-<NNN>` (for example, `NP-CLI-001` or `NP-IO-004`). Identifiers remain stable across reorganizations and are never reused.


## 6. Command Overview (Non-normative)

The table below summarizes the 11 top-level command entries and 34 leaf commands defined in Section 8. Sixteen leaf commands accept a single positional primary argument (`<ticket_id>`, `[<ticket_id>]`, `<label>`, `<key>`, `<comment_id>`, `<query>`, or `<check_id>`), while the remaining 18 leaf commands accept named flags only.

| Command Family | Command | Summary |
| --- | --- | --- |
| Root | `np` | Print concise plain-Markdown agent orientation and exit `0`. |
| Ready Queue | `np ready` | List compact summaries of ready leaf tickets in default ticket order. |
| Ticket | `np ticket create` | Create an `open` or `deferred` ticket from `stdin` JSON (optional `--claim`), returning generated ID and timestamp/claim receipt. |
| Ticket | `np ticket show` | Show complete current ticket state, readiness, non-secret claim metadata, relationships, and comment summaries (`<ticket_id>`, optional `--include-comments` for bodies). |
| Ticket | `np ticket update` | Partially update ticket fields or `parent` from `stdin` JSON (`<ticket_id>`) without requiring a claim. |
| Ticket | `np ticket history` | Show immutable operation-stamp audit history of durable mutations affecting a ticket (`<ticket_id>`). |
| Ticket | `np ticket progress` | Show non-deleted descendant counts by state and `descendants_closed` status (`<ticket_id>`). |
| State | `np state close` | Close an `open` or `deferred` ticket using `closing_reason` from `stdin` JSON (`<ticket_id>`, optional `--cascade`). |
| State | `np state defer` | Transition an `open` ticket to `deferred` (`<ticket_id>`, optional `--cascade`). |
| State | `np state undefer` | Transition a `deferred` ticket (`<ticket_id>`) or `--label` matches to `open` (optional `--cascade`). |
| Claim | `np claim acquire` | Acquire an exclusive local claim on a specific ticket (`<ticket_id>`) and return its secret `claim_token`. |
| Claim | `np claim next` | Atomically claim the first ready ticket in default ticket order matching optional label filters. |
| Claim | `np claim release` | Explicitly release an active local claim using `<ticket_id>` and `--claim-token`. |
| Query | `np query list` | List compact summaries of non-deleted tickets matching composable AND-semantics filters. |
| Query | `np query blocked` | List open blocked ticket summaries with direct and inherited unresolved blocker IDs. |
| Query | `np query closable` | List compact summaries of open non-leaf tickets whose `reasons_not_ready` contains `descendants_closed`. |
| Query | `np query search` | Search tickets across text fields (`<query>`, optionally `--include-comments`) and return compact summaries. |
| Query | `np query tally` | Show workspace-wide ticket counts across states, readiness, claims, and `reasons_not_ready` tokens. |
| Relationships | `np rel add` | Add a `blocked_by`, `blocks`, or `related_to` relationship (`--source`, `--type`, `--target`). |
| Relationships | `np rel remove` | Remove a `blocked_by`, `blocks`, or `related_to` relationship (`--source`, `--type`, `--target`). |
| Relationships | `np rel summary` | Show grouped hierarchies, blocking chains, and `related_to` clusters across active tickets (optionally `--include-closed`). |
| Relationships | `np rel graph` | Show the active relationship graph (`nodes` and `edges`; optionally `--include-closed`). |
| Relationships | `np rel tree` | Show cycle-safe focused ancestry and descendant tree (`--ticket`, optional `--expand`). |
| Labels | `np label set` | Attach or replace a workspace-owned `key:value` label on a ticket (`<label>`, `--ticket`). |
| Labels | `np label remove` | Remove a label key from a ticket ASCII case-insensitively (`<key>`, `--ticket`). |
| Labels | `np label propagate` | Propagate a parent ticket's label down to descendants, overwriting differing values for that key (`<key>`, `--ticket`). |
| Labels | `np label list` | Discover all in-use lowercase label keys and value usage counts (total and by state). |
| Comments | `np comment add` | Append an immutable comment from `stdin` JSON to any non-deleted ticket (`--ticket`). |
| Comments | `np comment show` | Retrieve a single comment and its owning ticket ID by comment ID (`<comment_id>`). |
| Comments | `np comment search` | Search comment bodies (`<query>`) scoped by ticket, comment author, label, parent, tree, or `related_to`. |
| Workspace | `np workspace info` | Print resolved `.np` path, permanent prefix, and replica ID. |
| Workspace | `np workspace doctor` | Run read-only workspace health diagnostics and return structured JSON findings. |
| Workspace | `np workspace fix` | Apply one allowlisted, idempotent structural fix (`<check_id>`, optional `--dry-run`). |
| Utilities | `np author` | Generate a valid session author name deterministically (`--seed`) or unpredictably (workspace-free). |
| Utilities | `np version` | Print CLI version, `core` contract version, bundle version, platform, and build metadata (workspace-free). |


## 7. Shared Semantics and Global Guarantees

These requirements govern invocation, help, discoverability, flag and environment-variable resolution, workspace discovery, standard streams, JSON schemas, exit codes, naming, token omission, and operational safety across every `np` command. In this specification, a **leaf command** is any of the 34 executable commands in Section 8 (such as `np ready` or `np ticket show`), and a **workspace-operating command** is any leaf command other than the two workspace-free utility commands (`np author` and `np version`).

### Executable Invocation, Bare Orientation, and Help

**NP-CLI-001:** Invoking `np` with zero arguments and zero flags (bare `np`) MUST write concise plain-Markdown agent orientation to `stdout`, write nothing to `stderr`, and exit with code `0` without requiring an existing `.np/` workspace and while ignoring `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation. The orientation text MUST include:

1.  A brief summary of the local-first `ticket` model, three user-visible states (`open`, `deferred`, `closed`), leaf-only readiness (`ready` and `reasons_not_ready`), and non-expiring local claims — explicitly noting that:
    - closing with an explanation is used instead of deletion because `np` does not delete tickets;
    - lost `claim_token` values cannot be recovered or broken via `np` (only external administrative tooling can break a claim), so callers must reliably capture `stdout` and persist issued tokens;
    - `np claim next` exits with code `6` (`no_ready_ticket`) when the ready queue is empty — distinct from exit `3` (`not_found`) for a missing workspace — so polling agents treat exit `6` as idle rather than a fatal error.
2.  The primary positional-argument plus named-flags invocation style and the JSON-only `stdin` / `stdout` convention, explicitly showing both a single-quoted heredoc example (`<<'EOF'`) and a file-redirection example (`< payload.json`) for feeding JSON on `stdin`.
3.  The shared flags and environment variables (`--workspace` / `NP_WORKSPACE`, `--prefix` / `NP_PREFIX`, `--author` / `NP_AUTHOR`).
4.  The 11 top-level command entries (`ready`, `ticket`, `state`, `claim`, `query`, `rel`, `label`, `comment`, `workspace`, `author`, `version`) and instructions to inspect `np --help` and `np <group> <subcommand> --help` for full syntax and flags.

The bare `np` orientation text SHOULD additionally include a concise getting-started quick-start section highlighting the most commonly used starter commands — listing tickets (`query list`), listing ready tickets (`ready`), showing a ticket (`ticket show`), creating a ticket (`ticket create`), adding a comment (`comment add`), and changing ticket state (`state close`, `state defer`, `state undefer`) — with brief invocation patterns so agents can begin working immediately without exploring every command group first, while keeping exact section heading, phrasing, and layout implementation-defined and staying brief rather than expanding into a full command reference.

**NP-CLI-002:** Passing `--help` or `-h` on any valid command path (`np`, any command group such as `np ticket`, or any leaf command such as `np state close` or `np ready`) MUST write plain-text help to `stdout`, write nothing to `stderr`, and exit with code `0` without requiring an existing `.np/` workspace, without requiring missing required positional arguments, missing required flags, or `stdin` payloads, without mutating state, and while ignoring `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation. Invoking a command group with zero subcommand arguments and zero flags (such as `np ticket` or `np rel`) MUST write that group's plain-text help to `stdout`, write nothing to `stderr`, and exit with code `0` while likewise ignoring `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation.

**NP-CLI-003:** Passing an unknown command, unknown subcommand, unknown flag, malformed flag value, missing required positional argument, missing required flag, an unexpected positional argument on an all-flags leaf command, an excess positional argument on a positional leaf command, or shared flags without a subcommand (such as `np --workspace /path` or `np ticket --workspace /path`) MUST NOT execute bare `np` orientation and MUST instead write a structured JSON error object (`NP-IO-005`) with `category: "validation_error"` to `stderr`, write nothing to `stdout`, and exit with code `2`.

**NP-CLI-004:** Every command, subcommand, positional argument, and flag supported by `np` MUST be visible in `--help` output at the corresponding command level (with leaf `--help` listing the positional argument if any, the shared flags, and the `--no-<flag>` forms for boolean option flags). Implementations MUST NOT include hidden commands, hidden subcommands, or hidden flags.

### Shared Flags, Environment Variables, Flag Syntax, and Workspace Resolution

**NP-CLI-005:** `np` MUST provide three shared flags with corresponding environment variables:

| Shared Flag | Environment Variable | Purpose |
| --- | --- | --- |
| `--workspace <path>` | `NP_WORKSPACE` | Explicit path to a `.np/` workspace directory or its immediate parent project directory. |
| `--prefix <prefix>` | `NP_PREFIX` | Explicit project prefix (`1`–`10` uppercase ASCII letters) guiding prefix-aware upward workspace discovery and prefix validation. |
| `--author <name>` | `NP_AUTHOR` | Acting caller identity for durable-mutating and claim-acquiring commands. |

All shared flags MUST obey the following rules:

1.  **Leaf-Level Placement:** Every leaf command MUST accept all three shared flags alongside its command-specific flags and any positional argument, using either `--flag value` or `--flag=value` syntax. Implementations MAY additionally accept shared flags before subcommands; flag-versus-positional ordering is left to each implementation (Section 9).
2.  **Environment Precedence:** A supplied CLI flag overrides its corresponding environment variable. Relative paths supplied via `--workspace` or `NP_WORKSPACE` MUST be resolved against the process's current working directory. An empty-string environment variable (`""`) MUST be treated as unset; by contrast, passing an explicitly empty CLI flag `--workspace ""` MUST fail with `validation_error` (exit `2`) before workspace discovery.
3.  **Workspace-Free Commands, Orientation, and Help:** On `np author` (`NP-UTIL-001`) and `np version` (`NP-UTIL-002`), all three shared flags and their environment variables MUST be accepted and ignored without validation and without inspecting or opening any `.np/` workspace. Bare `np` orientation (`NP-CLI-001`), bare command-group help, and `--help` / `-h` (`NP-CLI-002`) MUST likewise ignore `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without validation.

**NP-CLI-006:** Caller identity (`--author` / `NP_AUTHOR`) MUST obey the following rules:

1.  **Required Commands:** Every durable-mutating command (`ticket create`, `ticket update`, `state close`, `state defer`, `state undefer`, `rel add`, `rel remove`, `label set`, `label remove`, `label propagate`, `comment add`, `workspace fix`) and every claim-acquiring command (`claim acquire`, `claim next`) MUST require a valid acting caller identity (`CORE-TYPE-010`) supplied via `--author` or `NP_AUTHOR`. If absent or invalid, the command MUST fail with `validation_error` (exit `2`) before mutating state.
2.  **Ignored Commands:** Read-only commands (`ready`, `ticket show`, `ticket history`, `ticket progress`, `query *`, `rel summary`, `rel graph`, `rel tree`, `label list`, `comment show`, `comment search`, `workspace info`, `workspace doctor`) and `claim release` MUST NOT require `--author` or `NP_AUTHOR`, MUST accept and ignore them without validation, and MUST NOT apply them as query filters.

**NP-CLI-007:** Every workspace-operating command other than `workspace doctor` (`NP-WS-002`) MUST resolve its target workspace to a canonical absolute `.np` path using `DiscoverWorkspace` (`CORE-ENV-003`) from the process's current working directory before opening the workspace:

1.  **Explicit `--workspace` / `NP_WORKSPACE`:** Inspect only that explicit path (passing any explicit `--prefix` / `NP_PREFIX` to `DiscoverWorkspace`):
    - fail with `prefix_mismatch` (exit `5`) if the workspace's prefix differs from `--prefix` / `NP_PREFIX`;
    - fail with `not_found` (exit `3`) if no `.np` entry exists at that path;
    - fail with `storage_error` (exit `1`) if an existing `.np` entry is a non-directory file or an unreadable, uninitialized, corrupted, or incompatible `.np/` directory.
2.  **Explicit `--prefix` / `NP_PREFIX` (No `--workspace`):** Verify that every caller-supplied ticket ID (across positional `<ticket_id>`, `--ticket`, `--source`, `--target`, `--parent`, `--tree`, `--related-to`, and non-null JSON `parent`) and every caller-supplied comment ID (positional `<comment_id>`) carries that exact prefix (failing with `prefix_mismatch` and exit `5` otherwise), then pass that prefix to `DiscoverWorkspace` for prefix-aware upward traversal.
3.  **Inferred Prefix from Ticket or Comment IDs (Neither `--workspace` Nor `--prefix`):** When the invocation supplies one or more ticket IDs or comment IDs (via positional `<ticket_id>` / `<comment_id>` or flags), verify that all supplied IDs share the same prefix (failing with `prefix_mismatch` and exit `5` otherwise), then pass that extracted prefix to `DiscoverWorkspace` so upward traversal skips readable `.np/` workspaces carrying other prefixes.
4.  **Nearest Workspace:** When neither `--workspace`, `--prefix`, nor any ticket or comment ID is supplied, invoke `DiscoverWorkspace` with no prefix so upward traversal selects the nearest initialized `.np/` workspace.

**NP-CLI-008:** `--claim-token <token>` MUST exist solely as a leaf-command flag on the four claim-gated commands (`state close`, `state defer`, `state undefer`, `claim release`). `--claim-token` MUST NOT be accepted at root or group level, MUST NOT read from any environment variable, and MUST be rejected as an unknown flag (`validation_error`, exit `2`) on all other commands (including `ticket update`, `rel *`, `label *`, and `comment add`). Whenever `--claim-token` is supplied on one of the four claim-gated commands (except in `state undefer --label` batch mode, which rejects `--claim-token` with `validation_error` and exit `2` per `NP-STATE-004`) — including an explicitly empty value `--claim-token ""` — its value MUST be passed as an opaque bearer token directly to `core` authorization without syntax validation (`CORE-ERR-004`), failing with `claim_conflict` (exit `4`) when mismatched or when supplied on an unclaimed ticket.

**NP-CLI-009:** All CLI subcommand names and flag names MUST use lowercase `kebab-case` (for example, `claim-token`, `dry-run`, `include-comments`). All JSON object keys MUST use lowercase `snake_case`. All CLI enum values and JSON domain tokens corresponding to `core` tokens (`blocked_by`, `blocks`, `related_to`, `dangling_parent`, `parent_cycle`, `depth_exceeded`, `integrity`, `graph_health`, `lifecycle_hygiene`, `error`, `warning`, `info`, `open`, `deferred`, `closed`, `P0`–`P4`) MUST use exact `core` spellings (exact lowercase, except `priority` which accepts `P0`–`P4`, `p0`–`p4`, and `0`–`4` per `CORE-TYPE-006`).

**NP-CLI-010:** `np` MUST NOT expose commands or flags that initialize a workspace, reset a workspace, permanently delete a ticket, break or force-release an active local claim without its `claim_token`, batch-close completed parent tickets, create or restore CRDT bundles, merge workspaces or bundles, perform bulk portable import/export, or install Agent Skill files.

**NP-CLI-011:** Boolean flags, repeatable flags, and dash-leading flag values MUST obey the following rules:

1.  **Boolean Option Flags:** Every two-state boolean option flag (`--claim`, `--retain-claim`, `--cascade`, `--include-comments`, `--include-closed`, `--dry-run`) MUST support `--<flag>` (`true`) and `--no-<flag>` (`false`). Passing both `--<flag>` and `--no-<flag>` in the same invocation MUST fail with `validation_error` (exit `2`). Implementations MAY additionally accept `--<flag>=true` and `--<flag>=false`.
2.  **Filter Selector Flags:** The five filter selectors on `np query list` (`--root`, `--claimed`, `--unclaimed`, `--ready`, `--not-ready`) are presence-only flags (omission means unfiltered) and do not take `--no-*` forms.
3.  **No Delimiter Splitting:** Each occurrence of a repeatable flag (`--label`, `--state`, `--priority`) MUST carry one value; implementations MUST NOT split flag values on commas or other delimiters.
4.  **Dash-Leading Values:** Every value-taking flag MUST accept `--flag=-value` for values beginning with `-` (for example, `np query list --created-by=-bot` or `np author --seed=-x`).

### Standard Input, JSON Payloads, and Non-Interactive Execution

**NP-IO-001:** Every `np` invocation MUST be strictly non-interactive: commands MUST NOT prompt on a terminal or wait for interactive confirmation. The four commands that accept structured prose or patch payloads (`ticket create`, `ticket update`, `comment add`, and `state close`) MUST read their payload strictly as a single UTF-8 JSON object conforming to RFC 8259 from `stdin` (with no file-path input flag and no prose-body CLI flags). All other commands MUST ignore `stdin` and MUST NOT block waiting for EOF.

**NP-IO-002:** When `ticket create`, `ticket update`, `comment add`, or `state close` is invoked with `stdin` connected to an interactive terminal (TTY) or empty (zero bytes or whitespace-only), it MUST fail immediately without blocking, emit a `validation_error` JSON error object (`NP-IO-005`) with a non-empty `hint` showing how to supply JSON on `stdin` to `stderr`, write nothing to `stdout`, and exit with code `2`.

**NP-IO-003:** Every `stdin` JSON payload MUST be valid UTF-8 encoding a single JSON object conforming to RFC 8259 (with member keys in any order) containing no unrecognized field names outside the command's documented schema. Invalid UTF-8, JSON syntax errors, non-object top-level JSON values, wrong field types, or unrecognized field names MUST fail before opening or mutating a workspace with `validation_error` (exit `2`).

### Standard Output, Standard Error, and Exit-Code Taxonomy

**NP-IO-004:** On success (exit code `0`), every command other than bare `np` orientation and `--help` / `-h` MUST write a single valid UTF-8 JSON value conforming to RFC 8259 directly to `stdout` without a uniform success wrapper envelope, MUST NOT emit ANSI escape sequences or non-JSON text, and MUST write nothing to `stderr`. Per RFC 8259, member order within every emitted JSON object (including `Ticket.labels`) is non-normative: implementations MAY emit object keys in any order (including deliberately randomized order), and consumers MUST NOT rely on JSON object member order.

**NP-IO-005:** On any failure (any non-zero exit code), `np` MUST write nothing to `stdout` and MUST write a single valid UTF-8 JSON object conforming to RFC 8259 (with object keys in any order) to `stderr` containing:

- `category`: one of the canonical error category strings (`"validation_error"`, `"not_found"`, `"claim_conflict"`, `"prefix_mismatch"`, `"storage_error"`, or `"no_ready_ticket"`).
- `title`: a non-empty human-readable summary of the error class (exact phrasing implementation-defined per Section 9).
- `detail`: a non-empty factual description of the specific failure.
- `exit_code`: integer matching the process exit code (`NP-IO-006`).
- `context` (optional, omitted when empty): structured object carrying applicable failure details — populating `ticket_ids` (sorted canonical ticket IDs) on `--on-claimed fail` cascade or batch `claim_conflict`, and populating `expected_prefix` and `actual_prefix` on `prefix_mismatch` with the following polarity:
    - when explicit `--workspace` / `NP_WORKSPACE` conflicts with explicit `--prefix` / `NP_PREFIX`: `expected_prefix` is the caller-supplied `--prefix` / `NP_PREFIX` and `actual_prefix` is the workspace's permanent prefix;
    - when a supplied ticket ID conflicts with an opened workspace: `expected_prefix` is the workspace's permanent prefix and `actual_prefix` is the ticket ID's prefix;
    - when a supplied ticket ID conflicts with explicit `--prefix` / `NP_PREFIX` (no `--workspace`): `expected_prefix` is the caller-supplied `--prefix` / `NP_PREFIX` and `actual_prefix` is the ticket ID's prefix;
    - when multiple supplied ticket IDs carry differing prefixes with neither `--workspace` nor `--prefix` set: `expected_prefix` and `actual_prefix` are optional (neither ID is privileged as expected).
    Implementations MAY include additional non-conflicting keys in `context` such as `field`, `flag`, or `command`.
- `hint` (optional, omitted when empty): a concise actionable suggestion for correcting the invocation.

**Example:**

```json
{"category":"no_ready_ticket","title":"No Ready Ticket","detail":"No ready leaf ticket matched the supplied filters.","exit_code":6}
```

**NP-IO-006:** Every `np` invocation that terminates normally (rather than via an uncaught OS signal such as `SIGINT`, `SIGTERM`, or `SIGKILL`, which terminates with its platform signal status without guaranteeing `stderr` JSON output while still preserving `NP-OPS-003` atomicity) MUST exit with a process exit code matching the taxonomy below:

| Exit Code | Error Category / Outcome | Triggering Conditions |
| --- | --- | --- |
| `0` | Success | Command completed successfully (including bare `np`, `--help` / `-h`, group help, idempotent no-op mutations, empty query results, and `workspace doctor` runs that produce a diagnosis with findings). |
| `1` | `storage_error` | Unreadable, uninitialized, corrupted, tampered, or incompatible `.np/` workspace; filesystem or post-commit output I/O failure; lock-contention timeout; or unexpected internal failure. |
| `2` | `validation_error` | CLI grammar and syntax errors (unknown command or flag, missing required positional argument, unexpected or excess positional argument, missing required flag, mutually exclusive flags/arguments, invalid UTF-8); invalid, missing, or unknown-field `stdin` JSON; missing or invalid required `--author` / `NP_AUTHOR`; invalid prefixes, ticket IDs, fields, labels, timestamps, or command options; and disallowed domain preconditions (see Section 8). |
| `3` | `not_found` | No matching `.np/` workspace found during discovery or explicit `--workspace` lookup (except `workspace doctor`, `NP-WS-002` and `NP-WS-003`); target or scoped ticket does not exist or is deleted. |
| `4` | `claim_conflict` | Ticket is already claimed on `claim acquire`; missing or mismatched `--claim-token` on a claimed ticket; `--claim-token` supplied on an unclaimed ticket; claimed ticket blocking `--on-claimed fail` cascade or batch undeferral. |
| `5` | `prefix_mismatch` | Supplied ticket ID prefix or `--prefix` / `NP_PREFIX` differs from the target workspace's permanent prefix, or multiple ticket IDs in one invocation carry different prefixes. |
| `6` | `no_ready_ticket` | `np claim next` found zero ready leaf tickets matching the supplied filters in the resolved workspace. |

**NP-IO-007:** When multiple error conditions across different exit codes apply to a single invocation of a workspace-operating command other than `workspace doctor` (`NP-WS-002`), `np` MUST evaluate failures in the following order:

1.  **Workspace-Independent Input Validation (`validation_error`, exit `2`):** CLI grammar, `stdin` JSON presence and schema (`NP-IO-002`–`003`), and all value validation requiring no workspace state (`CORE-TYPE-*`, `--expand` token syntax per `NP-REL-005`, allowlisted `<check_id>` per `NP-WS-005`, and required `--author` / `NP_AUTHOR`; opaque `--claim-token` is excluded per `NP-CLI-008`) MUST fail before workspace discovery or mutation.
2.  **Cross-ID and Explicit-Prefix Consistency (`prefix_mismatch`, exit `5`):** When `--workspace` / `NP_WORKSPACE` is unset, prefix discrepancies between `--prefix` / `NP_PREFIX` and supplied ticket IDs or across multiple supplied ticket IDs (`NP-CLI-007` steps 2–3).
3.  **Workspace Discovery and Open:** `DiscoverWorkspace` (`NP-CLI-007`) and `Open` (`not_found` exit `3`, `prefix_mismatch` exit `5`, or `storage_error` exit `1`).
4.  **Core Domain and Claim Precedence:** `core` evaluation following `CORE-ERR-004` steps 3–6 (workspace `prefix_mismatch` exit `5`, target/scoped ticket `not_found` exit `3`, domain preconditions `validation_error` exit `2`, then local claim authorization and conflicts `claim_conflict` exit `4` — or `no_ready_ticket` exit `6` on `claim next`).

**NP-IO-008:** Any mutation whose underlying `core` operation is an idempotent no-op (`CORE-TICKET-025` — `ticket update` matching current exact state, `rel add` on an already-active edge, `rel remove` on an absent edge, `label set` with identical exact key casing and value, `label remove` on an absent key, or `workspace fix` when zero matching anomalies exist) MUST succeed with exit code `0`, emit its normal JSON response on `stdout`, and cause zero durable CRDT mutations.

**NP-IO-009:** All text exchanged through CLI arguments, consumed environment variables, `stdin`, `stdout`, and `stderr` MUST be valid UTF-8 sequences of Unicode scalar values conforming to The Unicode Standard (Version 16.0.0) and RFC 9839 Unicode Assignables where required by `CORE-TYPE-002`. Any invalid UTF-8 byte sequence in CLI arguments, consumed environment variables, or `stdin` MUST fail with `validation_error` (exit `2`). Stored user-supplied strings MUST be emitted verbatim without silent Unicode normalization or case folding.

### Data Encoding, Canonical Schemas, Ordering, and Token Omission

**NP-IO-010:** Every timestamp emitted in JSON by `np` (`created_at`, `claimed_at`, `wall_time`) MUST be a valid RFC 3339 UTC string at whole-millisecond precision with a trailing `Z` offset (matching `CORE-TYPE-014`). Every timestamp input accepted by `np` (such as `workspace doctor --reference-time`) MUST accept valid RFC 3339 timestamps with an explicit `Z` or `±HH:MM` offset at or after `1970-01-01T00:00:00Z` (floored toward `1970-01-01T00:00:00Z` to whole milliseconds per `CORE-TYPE-014`); malformed timestamps, `:60` leap seconds, and pre-1970 instants MUST fail with `validation_error` (exit `2`).

**NP-IO-011:** Across all `np` JSON inputs and outputs, ticket `labels` MUST be represented as a JSON object mapping each `LabelKey` string to its `LabelValue` string (for example, `{"area": "auth", "kind": "bug"}`, or `{}` when a ticket has no labels). Per `NP-IO-004`, JSON object key order in `labels` is non-normative on both input and output. On input (`ticket create`), duplicate keys under ASCII case-insensitive comparison (such as `"Env"` and `"env"`) or any non-string label value MUST be rejected with `validation_error` (exit `2`).

**NP-IO-012:** The full canonical `<Ticket>` JSON object — returned solely by `np ticket show` — MUST expose the exact closed 20-field set below (matching `CORE-QUERY-001` and `CORE-READY-001`–`005`):

- `ticket_id` (string: canonical `<PREFIX>-<5-char>`),
- `title` (string),
- `description` (string; `""` when empty),
- `acceptance_criteria` (string; `""` when empty),
- `priority` (string: `"P0"`–`"P4"`),
- `state` (string: `"open"`, `"deferred"`, or `"closed"`),
- `author` (string: creating author),
- `parent` (string or `null`),
- `labels` (JSON object per `NP-IO-011`),
- `created_at` (RFC 3339 UTC timestamp string per `NP-IO-010`),
- `ready` (boolean),
- `reasons_not_ready` (array of condition token strings in canonical `CORE-READY-003` order; `[]` when `ready` is `true`, `["deferred"]` for `deferred`, `["closed"]` for `closed`),
- `claimed` (boolean),
- `claim_author` (string or `null`),
- `claimed_at` (RFC 3339 UTC timestamp string or `null`),
- `blocked_by` (array of canonical ticket ID strings, sorted ascending),
- `blocks` (array of canonical ticket ID strings, sorted ascending),
- `related_to` (array of canonical ticket ID strings, sorted ascending),
- `comments` (array of comment objects in chronological order, where each `comment_id` is canonical `<PREFIX>-<5-char>-c<6-char>`: by default, 3-field summaries `{"comment_id": string, "author": string, "created_at": string}` omitting `"body"`; when `--include-comments` is `true`, 4-field full comment objects `{"comment_id": string, "author": string, "body": string, "created_at": string}`),
- `child_count` (non-negative integer).

**NP-IO-013:** A secret `claim_token` MUST be emitted solely in the `stdout` JSON response of the exact command invocation that acquired the claim (`ticket create --claim`, `claim acquire`, or `claim next`). Every other command and every `stderr` error object MUST omit all `claim_token` fields and MUST NOT emit any `claim_token` value (`CORE-CLAIM-007`).

**NP-IO-014:** Wherever Section 8 specifies default ticket order, tickets MUST be ordered deterministically by:

1.  `priority` highest urgency first (`P0`, then `P1`, `P2`, `P3`, `P4`);
2.  canonical `ticket_id` ascending (unsigned UTF-8 byte order).

**NP-IO-015:** The compact `<TicketSummary>` JSON object — returned in array elements of `np ready`, `np query list`, `np query closable`, `np query search`, and `np rel graph` (`nodes`) — MUST expose the exact closed 6-field set below:

- `ticket_id` (string: canonical `<PREFIX>-<5-char>`),
- `title` (string),
- `priority` (string: `"P0"`–`"P4"`),
- `state` (string: `"open"`, `"deferred"`, or `"closed"`),
- `ready` (boolean),
- `claimed` (boolean).

### Pre-Effect Validation, Atomicity, Concurrency, and Interruption Safety

**NP-OPS-001:** Every mutating or claim-operating command (`ticket create`, `ticket update`, `state *`, `claim acquire`, `claim next`, `claim release`, `rel add`, `rel remove`, `label set`, `label remove`, `label propagate`, `comment add`, and `workspace fix`) MUST complete all validation (`NP-IO-007`) before modifying any durable ticket state or local claim state: any failure detected before `core` commits MUST leave workspace state observably unchanged (`CORE-ERR-003`). If writing the `stdout` success response fails after `core` has already committed a mutation, the committed mutation stands and `np` MUST exit with code `1` (writing a `storage_error` JSON object to `stderr` if `stderr` is writable).

**NP-OPS-002:** Concurrent invocations of `np` from multiple processes targeting the same `.np/` workspace MUST serialize mutations atomically via `core`'s concurrency guarantees (`CORE-CONC-001`–`004`), using `core`'s finite positive default lock-contention timeout, ensuring that at most one concurrent caller can acquire a claim on a given ticket and that lock-contention timeouts fail cleanly with `storage_error` (exit `1`) without corrupting persisted workspace data.

**NP-OPS-003:** Every `np` invocation MUST delegate durable and local-claim writes atomically to `core` so that an unexpected termination or interruption (`SIGINT` / `SIGTERM`) either commits the entire mutation or leaves the prior workspace state intact without partial writes or corrupted files.

**NP-OPS-004:** Every `np` invocation MUST run synchronously to completion within a single process without spawning persistent background daemons, opening network connections, requiring user accounts, or installing or invoking version-control hooks.


## 8. Command Behavioral Contracts

Every command below honors all shared invocation, flag, stream, JSON, token-omission, ordering, and exit-code requirements in Section 7 in addition to its command-specific contract.

### 8.1 Root Ready Shortcut (`np ready`)

#### `np ready`

Synopsis: `np ready [--label <filter>...] [shared-flags]`

**NP-READY-001:** `np ready` MUST accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`), invoke `ListReady` (`CORE-QUERY-003`), and emit a JSON array of `<TicketSummary>` objects (`NP-IO-015`) for all ready leaf tickets matching every supplied filter under AND semantics, ordered in default ticket order (`NP-IO-014`), to `stdout` with exit code `0` (`[]` when none are ready). Its observable behavior MUST be identical to `np query list --ready` with the same `--label` and shared flags. Its `--help` text SHOULD describe what the command returns directly without framing it as an alias.

### 8.2 Ticket Commands (`np ticket`)

#### `np ticket create`

Synopsis: `np ticket create [--claim | --no-claim] [shared-flags]`

**NP-TICKET-001:** `np ticket create` MUST require a valid acting caller identity (`NP-CLI-006`), read a single JSON object from `stdin` (`NP-IO-001`–`003`), and accept only the fields below (rejecting unknown keys with `validation_error` and exit `2`):

- `title` (required non-null string, `CORE-TYPE-008`),
- `description` (optional string or `null`; absent or `null` defaults to `""`),
- `acceptance_criteria` (optional string or `null`; absent or `null` defaults to `""`),
- `priority` (optional non-null string matching `CORE-TYPE-006`; defaults to `"P2"`),
- `state` (optional non-null string: `"open"` or `"deferred"`, defaulting to `"open"`; `"closed"` MUST fail with `validation_error` and exit `2`),
- `parent` (optional ticket ID string or `null`; absent or `null` creates a root ticket; non-null `parent` follows `CORE-TICKET-006` and participates in prefix-aware discovery per `NP-CLI-007`),
- `labels` (optional non-null JSON object per `NP-IO-011`; defaults to `{}`).

**NP-TICKET-002:** On success, `np ticket create` MUST persist the ticket atomically via `CreateTicket` (`CORE-TICKET-001`–`003`), exit `0`, and write a closed JSON object to `stdout`:

1.  When `--claim` is absent or `--no-claim` is passed, `stdout` MUST contain `{"ticket_id": "<canonical_id>", "created_at": "<RFC3339>"}`.
2.  When `--claim` is set, `np ticket create` MUST atomically create the ticket and acquire an active local claim on it for the acting caller identity, and `stdout` MUST contain `{"ticket_id": "<canonical_id>", "created_at": "<RFC3339>", "claim_token": "<secret>", "claimed_at": "<RFC3339>"}`.

**Example:**

```shell
np ticket create --author agent-1 --claim <<'EOF'
{
  "title": "Validate token expiry boundary",
  "priority": "P1",
  "description": "Reject expired JWTs cleanly.",
  "acceptance_criteria": "Unit and integration tests pass.",
  "labels": {
    "area": "auth",
    "kind": "bug"
  }
}
EOF
```

#### `np ticket show`

Synopsis: `np ticket show <ticket_id> [--include-comments] [shared-flags]`

**NP-TICKET-003:** `np ticket show` MUST require positional `<ticket_id>`, accept optional two-state `--include-comments` / `--no-include-comments` (default `false`, per `NP-CLI-011`), invoke `GetTicket` (`CORE-QUERY-001`), and emit the bare `<Ticket>` JSON object (`NP-IO-012`, omitting any `claim_token` per `NP-IO-013`) to `stdout` with exit code `0`. By default (`--include-comments` omitted or `--no-include-comments`), each element of `comments` MUST expose strictly the 3-field summary `{"comment_id", "author", "created_at"}` (omitting `"body"`); when `--include-comments` is `true`, each element of `comments` MUST expose all 4 fields `{"comment_id", "author", "body", "created_at"}`. If `<ticket_id>` does not exist or is deleted, it MUST fail with `not_found` (exit `3`).

#### `np ticket update`

Synopsis: `np ticket update <ticket_id> [shared-flags]`

**NP-TICKET-004:** `np ticket update` MUST require positional `<ticket_id>` and a valid acting caller identity (`NP-CLI-006`), read a single non-empty JSON patch object from `stdin` (`NP-IO-001`–`003`), invoke `UpdateTicket` (`CORE-TICKET-004`–`006`), and accept only `"title"`, `"description"`, `"acceptance_criteria"`, `"priority"`, and `"parent"`:

1.  An empty JSON object (`{}`) or any unrecognized key MUST fail with `validation_error` (exit `2`).
2.  Omitted fields MUST leave the ticket's existing values unchanged.
3.  Explicit `null` MUST clear `"description"` (to `""`), `"acceptance_criteria"` (to `""`), or `"parent"` (to `null`); explicit `null` on `"title"` or `"priority"` MUST fail with `validation_error` (exit `2`).
4.  Updating a claimed ticket MUST succeed without a claim token (`CORE-TICKET-005`).
5.  On success (including idempotent no-op patches per `NP-IO-008`), `np ticket update` MUST write `{}` to `stdout` and exit `0`.

#### `np ticket history`

Synopsis: `np ticket history <ticket_id> [shared-flags]`

**NP-TICKET-005:** `np ticket history` MUST require positional `<ticket_id>`, invoke `GetHistory` (`CORE-TICKET-024`), and emit a JSON array of audit entry objects in deterministic operation-stamp order (`CORE-CRDT-004`) to `stdout` with exit code `0`, excluding all local claim acquisitions, releases, and breaks (`CORE-TICKET-024`, `CORE-CLAIM-002`). Each entry object MUST carry the exact closed fields `op_id` (string), `op_type` (string), `author` (string), `wall_time` (RFC 3339 UTC string per `NP-IO-010`), and `payload` (JSON object), matching `CORE-CRDT-002` and `CORE-CRDT-005`:

| `op_type` | `payload` Fields |
| --- | --- |
| `ticket_create` | `{"title": <string>, "description": <string>, "acceptance_criteria": <string>, "priority": <"P0".."P4">, "state": <"open"\|"deferred">, "parent": <canonical_id\|null>}` |
| `field_update` | `{"field": <"title"\|"description"\|"acceptance_criteria"\|"priority"\|"parent">, "value": <string\|null>}` |
| `state_set` | `{"state": <"open"\|"deferred"\|"closed">}` |
| `label_set` | `{"key": <string>, "value": <string>}` |
| `label_remove` | `{"key": <string>}` |
| `rel_add` | `{"rel_type": <"blocked_by"\|"blocks"\|"related_to">, "target_id": <canonical_id>}` (incoming edges targeting `<ticket_id>` project per `CORE-CRDT-005`) |
| `rel_remove` | `{"rel_type": <"blocked_by"\|"blocks"\|"related_to">, "target_id": <canonical_id>}` (using the same incoming projection as `rel_add`) |
| `comment_add` | `{"comment_id": <string>, "body": <string>}` |

If `<ticket_id>` does not exist or is deleted, `np ticket history` MUST fail with `not_found` (exit `3`).

#### `np ticket progress`

Synopsis: `np ticket progress <ticket_id> [shared-flags]`

**NP-TICKET-006:** `np ticket progress` MUST require positional `<ticket_id>`, invoke `GetDescendantProgress` (`CORE-QUERY-011`), and emit `{"ticket_id": "<canonical_id>", "open": <int>, "deferred": <int>, "closed": <int>, "total": <int>, "descendants_closed": <bool>}` to `stdout` with exit code `0`. If `<ticket_id>` does not exist or is deleted, it MUST fail with `not_found` (exit `3`).

### 8.3 State Transition Commands (`np state`)

#### Shared State Transition Rules

**NP-STATE-001:** Every `np state` subcommand (`close`, `defer`, `undefer`) MUST enforce the following shared rules:

1.  Require a valid acting caller identity (`NP-CLI-006`).
2.  Enforce irreversible closure, disallow same-state transitions (`CORE-TICKET-008`), and keep ticket states independent by default (`CORE-TICKET-007`).
3.  On success (exit code `0`), emit `{"transitioned_ids": [...], "skipped_claimed_ids": [...]}` to `stdout` with both arrays sorted by canonical `ticket_id` ascending.
4.  For a claimed target ticket named by `<ticket_id>` (whether or not `--cascade` is set), require its matching `--claim-token <token>` (`CORE-TICKET-010`, checked before any `--cascade` descendant claim scan under `CORE-TICKET-012`) and release the claim automatically unless `--retain-claim` is set.
5.  For an unclaimed target ticket named by `<ticket_id>` (whether or not `--cascade` is set), setting `--retain-claim` MUST fail with `validation_error` (exit `2`) and passing `--claim-token` MUST fail with `claim_conflict` (exit `4`) (`CORE-TICKET-010`; `validation_error` takes precedence if both are supplied per `CORE-ERR-004`). Passing `--no-retain-claim` sets retain-claim to `false` and succeeds on an unclaimed ticket.

#### `np state close`

Synopsis: `np state close <ticket_id> [--claim-token <token>] [--retain-claim | --no-retain-claim] [--cascade | --no-cascade] [--on-claimed <fail|skip>] [shared-flags]`

**NP-STATE-002:** `np state close` MUST require positional `<ticket_id>`, read a single JSON object from `stdin` (`NP-IO-001`–`003`) containing strictly the required string field `"closing_reason"` (`CORE-TYPE-013`), and invoke `TransitionState` (`target_state: "closed"`, `CORE-TICKET-008`–`012`):

1.  `closing_reason` MUST be recorded atomically as a comment on every closed ticket (`CORE-TICKET-009`, `CORE-TICKET-011`).
2.  When `--cascade` is set, `--on-claimed` (default `fail`; valid values `fail` and `skip`, mapped to `core` `claim_mode` values `fail_on_claimed` and `skip_claimed` respectively) governs claimed same-state descendants per `CORE-TICKET-012`.
3.  Passing `--on-claimed` when `--cascade` is absent or `--no-cascade` is set MUST fail with `validation_error` (exit `2`).
4.  Attempting to close an already `closed` ticket MUST fail with `validation_error` (exit `2`).

**Example:**

```shell
np state close FOO-a1b2c --author agent-1 --claim-token "$TOKEN" <<'EOF'
{
  "closing_reason": "Implemented fix and verified with conformance tests."
}
EOF
```

#### `np state defer`

Synopsis: `np state defer <ticket_id> [--claim-token <token>] [--retain-claim | --no-retain-claim] [--cascade | --no-cascade] [--on-claimed <fail|skip>] [shared-flags]`

**NP-STATE-003:** `np state defer` MUST require positional `<ticket_id>`, invoke `TransitionState` (`target_state: "deferred"`, `CORE-TICKET-008`–`012`), and apply `--claim-token`, `--retain-claim` / `--no-retain-claim`, `--cascade` / `--no-cascade`, and `--on-claimed` identically to `NP-STATE-001` and `NP-STATE-002` (failing with `validation_error` and exit `2` if `--on-claimed` is passed without `--cascade` or if `<ticket_id>` is not currently `open`).

#### `np state undefer`

Synopsis: `np state undefer (<ticket_id> | --label <filter>...) [--claim-token <token>] [--retain-claim | --no-retain-claim] [--cascade | --no-cascade] [--on-claimed <fail|skip>] [shared-flags]`

**NP-STATE-004:** `np state undefer` MUST support two mutually exclusive selection forms — an optional positional `[<ticket_id>]` or repeatable `--label <filter>...` (failing with `validation_error` and exit `2` if neither positional `<ticket_id>` nor `--label` is provided, or if both are provided):

1.  **Single-Ticket Mode (`<ticket_id>`):** Delegates to `TransitionState` (`target_state: "open"`, `CORE-TICKET-008`–`012`), honoring `--claim-token`, `--retain-claim` / `--no-retain-claim`, `--cascade` / `--no-cascade`, and `--on-claimed` (failing with `validation_error` and exit `2` if `--on-claimed` is passed without `--cascade`, or if `<ticket_id>` is not currently `deferred`).
2.  **Label Batch Mode (`--label <filter>...`):** Delegates to `BatchUndefer` (`CORE-TICKET-014`), supporting `--cascade` / `--no-cascade` and `--on-claimed` (default `fail`; valid values `fail` and `skip`, mapped to `core` `claim_mode` values `fail_on_claimed` and `skip_claimed`; valid with or without `--cascade`), and mapping `undeferred_ids` to `transitioned_ids` in the uniform `NP-STATE-001` response. Passing `--claim-token`, `--retain-claim`, or `--no-retain-claim` in label batch mode MUST fail with `validation_error` (exit `2`). When `--label` filters match zero `deferred` tickets, `np state undefer` MUST exit `0` and emit `{"transitioned_ids": [], "skipped_claimed_ids": []}`.

**Note:** Label batch mode delegates to `BatchUndefer`, which operates over an arbitrary set of tickets where no single `--claim-token` can authorize multiple claims; `--on-claimed` therefore applies to directly matched claimed tickets even when `--cascade` is false, while `--claim-token` and `--retain-claim` apply only when targeting a specific ticket.

### 8.4 Local Claim Commands (`np claim`)

#### `np claim acquire`

Synopsis: `np claim acquire <ticket_id> [--label <filter>...] [shared-flags]`

**NP-CLAIM-001:** `np claim acquire` MUST require positional `<ticket_id>` and a valid acting caller identity (`NP-CLI-006`), accept zero or more repeatable `--label <filter>` guardrail filters (`CORE-TYPE-017`), and invoke `ClaimByID` (`CORE-CLAIM-003`). On success, it MUST exit `0` and write `{"claim_token": "<secret>", "claimed_at": "<RFC3339>"}` to `stdout`. Missing or deleted tickets fail with `not_found` (exit `3`), unmatched `--label` guardrails fail with `validation_error` (exit `2`), and already-claimed tickets fail with `claim_conflict` (exit `4`).

#### `np claim next`

Synopsis: `np claim next [--label <filter>...] [shared-flags]`

**NP-CLAIM-002:** `np claim next` MUST require a valid acting caller identity (`NP-CLI-006`), accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`), and invoke `ClaimNextReady` (`CORE-CLAIM-004`) to atomically claim the first ready leaf ticket matching all filters in default ticket order (`NP-IO-014`). On success, it MUST exit `0` and write `{"ticket_id": "<canonical_id>", "claim_token": "<secret>", "claimed_at": "<RFC3339>"}` to `stdout`. If no matching ready ticket exists in the resolved workspace, `np claim next` MUST map `ClaimNextReady`'s `not_found` outcome to `category: "no_ready_ticket"` and exit with code `6` (distinct from exit `3` `not_found` when no workspace is found).

#### `np claim release`

Synopsis: `np claim release <ticket_id> --claim-token <token> [shared-flags]`

**NP-CLAIM-003:** `np claim release` MUST require positional `<ticket_id>` and `--claim-token <token>` (`NP-CLI-008`), MUST NOT require `--author` / `NP_AUTHOR` (`NP-CLI-006`), and MUST invoke `ReleaseClaim` (`CORE-CLAIM-005`). On success, it MUST exit `0` and write `{}` to `stdout` without emitting `claim_token`. Missing or deleted tickets fail with `not_found` (exit `3`); unclaimed tickets or mismatched tokens fail with `claim_conflict` (exit `4`).

### 8.5 Query and Search Commands (`np query`)

#### `np query list`

Synopsis: `np query list [--state <open|deferred|closed>...] [--label <filter>...] [--priority <P0..P4>...] [--parent <ticket_id> | --root] [--claimed | --unclaimed] [--ready | --not-ready] [--created-by <author>] [shared-flags]`

**NP-QUERY-001:** `np query list` MUST invoke `ListTickets` (`CORE-QUERY-002`) combining all distinct filter dimensions and all repeated `--label` filters under AND semantics — while repeated `--state` values match any listed state (OR / set membership) and repeated `--priority` values match any listed priority (OR / set membership) — and emit a JSON array of `<TicketSummary>` objects (`NP-IO-015`) in default ticket order (`NP-IO-014`) to `stdout` with exit code `0` (`[]` when no tickets match):

1.  `--state` is repeatable (`open`, `deferred`, `closed`; repeated values match any listed state; omitted means unfiltered).
2.  `--label` is repeatable (`key:value` or `key:*` per `CORE-TYPE-017`; repeated values combine under AND semantics).
3.  `--priority` is repeatable (`P0`–`P4`, `p0`–`p4`, or `0`–`4` per `CORE-TYPE-006`; repeated values match any listed priority; omitted means unfiltered).
4.  `--parent <ticket_id>` (direct non-deleted children of `<ticket_id>`; a valid same-prefix unknown or deleted `<ticket_id>` returns `[]` per `CORE-QUERY-002`) and `--root` (tickets whose `parent` is `null`; tickets with a dangling `parent` are not roots) are mutually exclusive; supplying both MUST fail with `validation_error` (exit `2`).
5.  `--claimed` and `--unclaimed` are mutually exclusive; supplying both MUST fail with `validation_error` (exit `2`).
6.  `--ready` and `--not-ready` are mutually exclusive; supplying both MUST fail with `validation_error` (exit `2`).
7.  `--created-by <author>` MUST satisfy `CORE-TYPE-010`, filters by the ticket's creating author, and MUST remain independent of `--author` / `NP_AUTHOR` (`NP-CLI-006`).

**Note:** Consistent with `CORE-QUERY-002`, `--parent` here acts as a list filter (returning `[]` for an unknown or deleted same-prefix ID), whereas `--parent` on `np comment search` (`NP-COMMENT-002`) acts as an explicit resource scope and fails with `not_found`.

#### `np query blocked`

Synopsis: `np query blocked [--label <filter>...] [shared-flags]`

**NP-QUERY-002:** `np query blocked` MUST accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`), invoke `ListBlocked` (`CORE-QUERY-004`), and emit a JSON array of objects `{"ticket_id": "<canonical_id>", "title": "<title>", "priority": "<P0..P4>", "claimed": <bool>, "direct_blocker_ids": [...], "inherited_blocker_ids": [...]}` (with both blocker arrays sorted by canonical `ticket_id` ascending and deduplicated) in default ticket order (`NP-IO-014`) to `stdout` with exit code `0` (`[]` when none are blocked).

#### `np query closable`

Synopsis: `np query closable [--label <filter>...] [shared-flags]`

**NP-QUERY-003:** `np query closable` MUST accept zero or more repeatable `--label <filter>` filters (`CORE-TYPE-017`) and emit a JSON array of `<TicketSummary>` objects (`NP-IO-015`) for all non-deleted `open` tickets whose `reasons_not_ready` contains `descendants_closed` (`CORE-READY-003`) and that satisfy every supplied `--label` filter under AND semantics, ordered in default ticket order (`NP-IO-014`), to `stdout` with exit code `0` (`[]` when none match). Claimed `open` parent tickets whose `reasons_not_ready` contains `descendants_closed` MUST be included.

**Rationale:** Returning strictly those open parent tickets whose descendants are already all closed ensures agents inspect each parent with `np ticket show` and deliberately close one hierarchy layer at a time rather than auto-closing parents in bulk.

#### `np query search`

Synopsis: `np query search <query> [--include-comments | --no-include-comments] [--state <open|deferred|closed>...] [--label <filter>...] [shared-flags]`

**NP-QUERY-004:** `np query search` MUST require positional `<query>` (failing with `validation_error` and exit `2` if empty or whitespace-only per `CORE-QUERY-005`), default `--include-comments` to `false`, combine `--state` (repeated values matching any listed state under OR / set-membership semantics) and repeatable `--label` filters (combining under AND semantics) with each other under AND semantics, invoke `SearchTickets` (`CORE-QUERY-005`), and emit a JSON array of `<TicketSummary>` objects (`NP-IO-015`, with no implicit result limit or pagination) for all matching tickets to `stdout` with exit code `0` (`[]` when none match). Result ordering is implementation-defined (per Section 9 of the Nitpicking Core Library (`core`) Behavioral Specification).

**Note:** When no relevance score distinguishes two matches, ordering results in default ticket order (`NP-IO-014`) is recommended for readability.

#### `np query tally`

Synopsis: `np query tally [shared-flags]`

**NP-QUERY-005:** `np query tally` MUST invoke `GetTally` (`CORE-QUERY-013`) and emit `{"total": <int>, "by_state": {"open": <int>, "deferred": <int>, "closed": <int>}, "ready": <int>, "claimed": <int>, "reasons_not_ready": {"claimed": <int>, "blocked": <int>, "ancestor_blocked": <int>, "ancestor_closed": <int>, "ancestor_deferred": <int>, "ancestor_missing": <int>, "ancestor_cycle": <int>, "descendants_open": <int>, "descendants_deferred": <int>, "descendants_closed": <int>, "deferred": <int>, "closed": <int>}}` to `stdout` with exit code `0`, where top-level `claimed` counts claimed tickets across all states (`open`, `deferred`, `closed`) while `reasons_not_ready.claimed` counts claimed `open` tickets only.

### 8.6 Relationship and Hierarchy Commands (`np rel`)

#### `np rel add`

Synopsis: `np rel add --source <ticket_id> --type <blocked_by|blocks|related_to> --target <ticket_id> [shared-flags]`

**NP-REL-001:** `np rel add` MUST require `--source <ticket_id>`, `--type <blocked_by|blocks|related_to>`, `--target <ticket_id>`, and a valid acting caller identity (`NP-CLI-006`), invoke `AddRelationship` (`CORE-TICKET-018`–`019`, succeeding idempotently per `NP-IO-008` without requiring claims), and write `{}` to `stdout` with exit code `0`.

#### `np rel remove`

Synopsis: `np rel remove --source <ticket_id> --type <blocked_by|blocks|related_to> --target <ticket_id> [shared-flags]`

**NP-REL-002:** `np rel remove` MUST require `--source <ticket_id>`, `--type <blocked_by|blocks|related_to>`, `--target <ticket_id>`, and a valid acting caller identity (`NP-CLI-006`), invoke `RemoveRelationship` (`CORE-TICKET-018`–`019`, succeeding idempotently per `NP-IO-008` without requiring claims), and write `{}` to `stdout` with exit code `0`.

#### `np rel summary`

Synopsis: `np rel summary [--include-closed | --no-include-closed] [shared-flags]`

**NP-REL-003:** `np rel summary` MUST default `--include-closed` to `false`, compute the active relationship summary over the visible vertex set — all non-deleted `open` and `deferred` tickets when `--include-closed` is `false`, or all non-deleted tickets (`open`, `deferred`, and `closed`) per `GetRelationshipSummary` (`CORE-QUERY-008`) when `--include-closed` is `true` — and emit `{"hierarchies": [...], "blocking_chains": [...], "related_clusters": [...]}` to `stdout` with exit code `0`:

1.  `hierarchies` partitions visible tickets participating in at least one retained `parent` edge — active `parent` edges between two visible tickets (`dangling: false`) plus genuinely dangling `parent` edges from a visible ticket to a deleted or unknown target (`dangling: true`) — into weakly connected components strictly over **visible** vertices per `CORE-HIER-001`, ordered by smallest canonical visible member ID. A `parent` edge from a visible ticket to an existing `closed` ticket excluded when `--include-closed` is `false` MUST be omitted (never marked `dangling: true`), and visible tickets with no retained `parent` edges MUST be omitted from `hierarchies`. Each dangling `parent` edge remains attached to its originating visible ticket's component without connecting two visible tickets that happen to reference the same deleted or unknown `parent_id`. Each entry MUST carry:
    - `root_ids`: sorted canonical IDs of visible members whose `parent` is `null`, genuinely dangling, or excluded (`closed` when `--include-closed` is `false`) (`[]` when `has_cycle` is `true` so every member has a visible parent within the component);
    - `member_ids`: sorted canonical IDs of all visible tickets in the component;
    - `edges`: array of `{"child_id": "<id>", "parent_id": "<id>", "dangling": <bool>}` sorted by `(child_id, parent_id)` ascending;
    - `has_cycle`: boolean;
    - `has_dangling_parent`: boolean.
2.  `blocking_chains` partitions visible tickets participating in retained active `blocked_by` edges (where both endpoints are in the visible vertex set), ordered by smallest canonical member ID. Each entry MUST carry `member_ids` (sorted canonical IDs), `edges` (array of `{"blocked_id": "<id>", "blocker_id": "<id>"}` sorted by `(blocked_id, blocker_id)` ascending), and `blocker_cycle` (boolean indicating whether any directed cycle exists over retained `blocked_by` edges in the component).
3.  `related_clusters` partitions visible tickets participating in retained active symmetric `related_to` edges (where both endpoints are in the visible vertex set), ordered by smallest canonical member ID, and each entry MUST carry `member_ids` (sorted canonical IDs).

**Note:** When `--include-closed` is `false`, a CLI built over `core` can derive the filtered summary directly from `GetGraph` (`CORE-QUERY-012`) — which already returns every non-deleted ticket's `state` alongside all active edges and their `dangling` flags — without altering `core`'s contract.

#### `np rel graph`

Synopsis: `np rel graph [--include-closed | --no-include-closed] [shared-flags]`

**NP-REL-004:** `np rel graph` MUST default `--include-closed` to `false`, invoke `GetGraph` (`CORE-QUERY-012`), filter to the visible vertex set — all non-deleted `open` and `deferred` tickets when `--include-closed` is `false`, or all non-deleted tickets (`open`, `deferred`, and `closed`) when `--include-closed` is `true` — and emit `{"nodes": [...], "edges": [...]}` to `stdout` with exit code `0`, where:

- `nodes` contains one `<TicketSummary>` (`NP-IO-015`) for every ticket in the visible vertex set, sorted by canonical `ticket_id` ascending (dangling `parent` target IDs MUST NOT appear in `nodes`).
- `edges` contains `{"edge_type": "parent"|"blocked_by"|"related_to", "source_id": "<id>", "target_id": "<id>", "dangling": <bool>}` sorted by `(edge_type, source_id, target_id)` ascending, including:
    - every active `parent` edge whose `source_id` is in the visible vertex set and whose `target_id` is either in the visible vertex set (`dangling: false`) or genuinely dangling (`dangling: true`; an active `parent` edge targeting an existing `closed` ticket excluded when `--include-closed` is `false` MUST be omitted rather than marked `dangling: true`);
    - every active directional `blocked_by` edge whose `source_id` and `target_id` are both in the visible vertex set (`dangling: false`);
    - one canonical `(min(A, B), max(A, B))` edge (`dangling: false`) per active symmetric `related_to` pair where both `A` and `B` are in the visible vertex set.

#### `np rel tree`

Synopsis: `np rel tree --ticket <ticket_id> [--expand <target|siblings|all>] [shared-flags]`

**NP-REL-005:** `np rel tree` MUST require `--ticket <ticket_id>`, accept optional `--expand <target|siblings|all>` (default `target`; any other value MUST fail with `validation_error` and exit `2` before workspace discovery), invoke `GetTicketTree` (`CORE-QUERY-009`), and emit `{"root": <TreeNode>, "focused_id": "<canonical_id>", "dangling_parent_id": "<id>"|null, "cycle_detected": <bool>, "expand": "<target|siblings|all>"}` to `stdout` with exit code `0`:

1.  Each `<TreeNode>` MUST carry the exact closed fields `{"ticket_id": "<id>", "title": "<title>", "priority": "<P0..P4>", "state": "<state>", "ready": <bool>, "claimed": <bool>, "child_count": <int>, "focused": <bool>, "expanded": <bool>, "children": [<TreeNode>, ...]}`.
2.  `expanded` and branch expansion MUST follow the `--expand` mode (consistent with `CORE-QUERY-009`, the top ancestor itself MUST NOT list siblings under any `--expand` mode):
    - `expanded: false` (with `children: []`) for compact unexpanded sibling summaries along the ancestry path: all non-path siblings along the ancestry path when `--expand` is `target`, and non-path siblings strictly above the focused ticket's parent when `--expand` is `siblings`;
    - `expanded: true` for every node on the ancestry path (including the root and focused node), every descendant of the focused node, every node inside an expanded direct-sibling subtree of the focused ticket when `--expand` is `siblings`, and every node inside every expanded sibling subtree below the top ancestor when `--expand` is `all` (including leaf nodes and cycle-terminated nodes whose cyclic child is already visited and omitted from `children`).
3.  Children at every level MUST be ordered in default ticket order (`NP-IO-014`).
4.  If `<ticket_id>` does not exist or is deleted, `np rel tree` MUST fail with `not_found` (exit `3`).

**Note:** A compact unexpanded sibling has `expanded: false` and `children: []` even when `child_count > 0`, whereas a cycle-terminated node has `expanded: true` alongside top-level `cycle_detected: true`. When `--expand` is `siblings`, a CLI built over `core` can request the full tree via `GetTicketTree(ticket_id, true)` and collapse non-path branches strictly above the focused ticket's parent without altering `core`'s contract.

**Example:** For root `FOO-r00t1` with children `FOO-s1b01` (having 2 children) and focused `FOO-f0c01` (having leaf child `FOO-1eaf1`), `np rel tree --ticket FOO-f0c01` (default `--expand target`) marks `FOO-r00t1`, `FOO-f0c01`, and `FOO-1eaf1` with `expanded: true`, while `FOO-s1b01` has `child_count: 2`, `expanded: false`, and `children: []`. If `FOO-f0c01` were nested under an intermediate parent `FOO-p0001` whose sibling was `FOO-aunt1`, `--expand siblings` would expand `FOO-f0c01`'s direct siblings while keeping `FOO-aunt1` compact, and `--expand all` would expand both `FOO-aunt1` and `FOO-f0c01`'s direct siblings.

### 8.7 Label Commands (`np label`)

#### `np label set`

Synopsis: `np label set <label> --ticket <ticket_id> [shared-flags]`

**NP-LABEL-001:** `np label set` MUST require positional `<label>` (in `<key:value>` form), `--ticket <ticket_id>`, and a valid acting caller identity (`NP-CLI-006`), split `<label>` on the first ASCII colon (`:`) into `key` and `value` (failing with `validation_error` and exit `2` if no colon is present), invoke `SetLabel` (`CORE-TICKET-021`, succeeding idempotently per `NP-IO-008` without requiring a claim), and write `{}` to `stdout` with exit code `0`.

#### `np label remove`

Synopsis: `np label remove <key> --ticket <ticket_id> [shared-flags]`

**NP-LABEL-002:** `np label remove` MUST require positional `<key>`, `--ticket <ticket_id>`, and a valid acting caller identity (`NP-CLI-006`), invoke `RemoveLabel` (`CORE-TICKET-021`, matching `key` ASCII case-insensitively and succeeding idempotently when absent per `NP-IO-008` without requiring a claim), and write `{}` to `stdout` with exit code `0`.

#### `np label propagate`

Synopsis: `np label propagate <key> --ticket <ticket_id> [shared-flags]`

**NP-LABEL-003:** `np label propagate` MUST require positional `<key>`, `--ticket <ticket_id>`, and a valid acting caller identity (`NP-CLI-006`), and invoke `PropagateLabel` (`CORE-TICKET-022`):

1.  Missing or deleted `<ticket_id>` MUST fail with `not_found` (exit `3`); a `<ticket_id>` lacking a label matching `<key>` ASCII case-insensitively MUST fail with `validation_error` (exit `2`).
2.  Propagation sets the parent's stored `key:value` on every non-deleted descendant that does not already carry that matching `key:value` (overwriting any differing value for that key on descendants and skipping descendants that already match, including key-case variants per `CORE-TICKET-022`).
3.  On success, `np label propagate` MUST exit `0` and write `{"updated_ids": [...], "skipped_ids": [...]}` to `stdout` with both arrays sorted by canonical `ticket_id` ascending.

#### `np label list`

Synopsis: `np label list [shared-flags]`

**NP-LABEL-004:** `np label list` MUST invoke `ListLabels` (`CORE-QUERY-007`) and emit a JSON array of objects `{"key": "<lowercase_ascii_key>", "values": [{"value": "<value>", "total": <int>, "open": <int>, "deferred": <int>, "closed": <int>}, ...]}` — where `total` equals `open + deferred + closed` — ordered by lowercase ASCII case-folded `key` ascending in unsigned ASCII byte order and by `(total descending, value ascending in unsigned UTF-8 byte order)` within each key's `values` list to `stdout` with exit code `0` (`[]` when no labels are attached to non-deleted tickets).

### 8.8 Comment Commands (`np comment`)

#### `np comment add`

Synopsis: `np comment add --ticket <ticket_id> [shared-flags]`

**NP-COMMENT-001:** `np comment add` MUST require `--ticket <ticket_id>` and a valid acting caller identity (`NP-CLI-006`), read a single JSON object from `stdin` (`NP-IO-001`–`003`) containing strictly the required string field `"body"` (`CORE-TYPE-013`), invoke `AddComment` (`CORE-TICKET-023`, succeeding on `open`, `deferred`, and `closed` tickets without requiring a claim), and write `{"comment_id": "<canonical_comment_id>", "created_at": "<RFC3339>"}` (where `<canonical_comment_id>` has the form `<PREFIX>-<5-char>-c<6-char>` per `CORE-TYPE-018`) to `stdout` with exit code `0`.

**Example:**

```shell
np comment add --ticket FOO-a1b2c --author agent-1 <<'EOF'
{
  "body": "Reproduced race condition under parallel worker runs."
}
EOF
```

#### `np comment show`

Synopsis: `np comment show <comment_id> [shared-flags]`

**NP-COMMENT-003:** `np comment show` MUST require positional `<comment_id>`, parse and normalize `<comment_id>` per `CORE-TYPE-019` (failing with `validation_error` and exit `2` on invalid syntax, failing with `prefix_mismatch` and exit `5` on prefix mismatch, and participating in prefix-aware upward discovery per `NP-CLI-007`), and invoke `GetComment` (`CORE-QUERY-014`). If the comment or its owning ticket does not exist or is deleted, it MUST fail with `not_found` (exit `3`). On success, it MUST exit `0` and emit `{"ticket_id": "<canonical_ticket_id>", "comment": {"comment_id": "<canonical_comment_id>", "author": "<author>", "body": "<body>", "created_at": "<RFC3339>"}}` to `stdout` (omitting any `claim_token` per `NP-IO-013`).

#### `np comment search`

Synopsis: `np comment search <query> [--ticket <ticket_id>] [--comment-author <author>] [--label <filter>...] [--parent <ticket_id>] [--tree <ticket_id>] [--related-to <ticket_id>] [shared-flags]`

**NP-COMMENT-002:** `np comment search` MUST require positional `<query>` (`CORE-QUERY-006`) and invoke `SearchComments` (`CORE-QUERY-006`) combining all supplied scope flags under AND semantics:

1.  Any supplied `--comment-author <author>` MUST satisfy `CORE-TYPE-010`, filters strictly by comment author, and MUST remain independent of `--author` / `NP_AUTHOR` (`NP-CLI-006`).
2.  If any explicitly supplied `--ticket`, `--parent`, `--tree`, or `--related-to` ticket ID does not exist or is deleted, `np comment search` MUST fail with `not_found` (exit `3`).
3.  On success, it MUST exit `0` and emit a JSON array of all matching objects `{"ticket_id": "<canonical_ticket_id>", "comment": {"comment_id": "<canonical_comment_id>", "author": "<author>", "body": "<body>", "created_at": "<RFC3339>"}}` (with no implicit result limit or pagination) to `stdout` (`[]` when no comments match). Result ordering is implementation-defined (per Section 9 of the Nitpicking Core Library (`core`) Behavioral Specification).

**Note:** Consistent with `CORE-QUERY-006`, `--parent` here acts as an explicit resource scope (failing with `not_found` on an unknown or deleted ID), unlike `np query list --parent` (`NP-QUERY-001`). When no relevance score distinguishes two matches, ordering by `(created_at, ticket_id, comment_id)` ascending is recommended.

### 8.9 Workspace Commands (`np workspace`)

#### `np workspace info`

Synopsis: `np workspace info [shared-flags]`

**NP-WS-001:** `np workspace info` MUST resolve and open the target workspace (`NP-CLI-007`), invoke `WorkspaceInfo` (`CORE-ENV-006`), and write `{"workspace_path": "<canonical_abs_path>", "prefix": "<PREFIX>", "replica_id": "<replica_id>"}` to `stdout` with exit code `0`, where `<canonical_abs_path>` is the canonical absolute path to `<project>/.np`.

#### `np workspace doctor`

Synopsis: `np workspace doctor [--stale-deferred-days <positive_int>] [--reference-time <RFC3339>] [shared-flags]`

**NP-WS-002:** `np workspace doctor` MUST validate all options before inspecting the filesystem and MUST resolve its target without failing early on a corrupted `.np/` directory:

1.  **Options:** Validate any explicit `--prefix` / `NP_PREFIX` (`CORE-TYPE-003`), `--stale-deferred-days` (default `30`; MUST be a positive integer `>= 1` per `CORE-DIAG-001`), and `--reference-time` (default current UTC time; MUST satisfy `NP-IO-010`), failing with `validation_error` (exit `2`) on any invalid value.
2.  **Explicit `--workspace` / `NP_WORKSPACE`:**
    - If `--prefix` / `NP_PREFIX` is also set and the workspace at that path is readable with a different prefix, fail with `prefix_mismatch` (exit `5`).
    - Otherwise pass that explicit path (resolved against the current working directory when relative) directly to `Diagnose` (`CORE-DIAG-001`).
3.  **Upward Traversal (`--workspace` / `NP_WORKSPACE` Unset):** Walk upward from the current working directory (applying `--prefix` / `NP_PREFIX` matching per `CORE-ENV-003` when set):
    - If an encountered `.np` entry is a non-directory file or an unreadable, uninitialized, corrupted, tampered, or incompatible `.np/` directory, pass that `.np` path directly to `Diagnose` rather than aborting with `storage_error`.
    - If a readable workspace matches (or no `--prefix` / `NP_PREFIX` was set), pass that `.np` path to `Diagnose`.
    - If traversal reaches the filesystem root without finding a matching workspace, `np workspace doctor` MUST NOT pass the current working directory to `Diagnose` (which could inspect a skipped different-prefix workspace); instead it MUST emit a diagnostic report (`NP-WS-003`) with `healthy: false`, `workspace_path` set to the canonical current working directory, and a single `workspace_integrity` finding (`category: "integrity"`, `severity: "error"`, `ticket_ids: []`, `fixable: false`).

**NP-WS-003:** `np workspace doctor` MUST be strictly read-only and MUST exit with code `0` whenever a diagnostic report is produced (including when findings are present). Option validation failures exit `2` (`validation_error`), explicit `--workspace` prefix mismatches exit `5` (`prefix_mismatch`), and unexpected storage/I/O or lock-contention failures that cannot produce a diagnosis exit `1` (`storage_error`). On exit `0`, `stdout` MUST contain `{"workspace_path": "<path>", "healthy": <bool>, "findings": [...]}` where:

- `workspace_path` is determined as follows:
    - when an existing `.np` entry (valid, uninitialized, corrupted, or non-directory) was inspected, the canonical absolute path to that `.np` entry;
    - when explicit `--workspace` / `NP_WORKSPACE` was supplied and no `.np` entry exists at that path, the target `.np` path formed by resolving the explicit path against the current working directory to a lexically cleaned absolute path (canonicalizing symlinks on the target directory when it exists) and appending `/.np` if the final path segment is not already `.np`;
    - when upward traversal (`--workspace` / `NP_WORKSPACE` unset) reached the filesystem root without finding a matching workspace (`NP-WS-002` item 3), the canonical current working directory;
- `healthy` is `true` if and only if `findings` is empty (`[]`);
- each finding object carries `check_id`, `category` (`integrity`, `graph_health`, or `lifecycle_hygiene`), `severity` (`error`, `warning`, or `info`), `ticket_ids`, `message`, `why_it_matters`, `remediation`, and `fixable`, ordered deterministically per `CORE-DIAG-002`. `np workspace doctor` MAY surface additional extension checks exposed by `core`, and MUST set `fixable: false` for any check outside `NP-WS-005`'s allowlist.

#### `np workspace fix`

Synopsis: `np workspace fix <check_id> [--dry-run | --no-dry-run] [shared-flags]`

**NP-WS-004:** `np workspace fix` MUST enforce the following contract:

1.  Require positional `<check_id>` and a valid acting caller identity (`NP-CLI-006`, validated even when `--dry-run` is set or zero findings exist).
2.  Default `--dry-run` to `false` and MUST NOT provide a blanket "fix all" flag or mode.
3.  Invoke `ApplyFix` (`CORE-DIAG-003`) for `<check_id>` and write `{"applied_count": <int>, "modified_tickets": [{"ticket_id": "<id>", "cleared_parent_id": "<parent_id>"}, ...]}` to `stdout` with exit code `0`, where `modified_tickets` is sorted by canonical `ticket_id` ascending (listing planned repairs when `--dry-run` is `true` and applied repairs when `--dry-run` is `false`), and `applied_count` is `0` when `--dry-run` is `true` and equals the length of `modified_tickets` when `--dry-run` is `false`.

**NP-WS-005:** To protect the agent-facing trust boundary, `np workspace fix` MUST allowlist strictly the three non-destructive, claim-respecting structural checks `dangling_parent`, `parent_cycle`, and `depth_exceeded`. Invoking `np workspace fix` with any other `<check_id>` (including unknown identifiers, non-fixable checks, or any additional extension check exposed by an underlying `core` implementation) MUST fail before opening or mutating a workspace with `validation_error` (exit `2`). `np workspace fix` MUST NOT break, release, or expose any local claim, delete any ticket, bypass claim authorization on state transitions, or rewrite raw workspace storage.

### 8.10 Workspace-Free Utility Commands (`np author`, `np version`)

#### `np author`

Synopsis: `np author [--seed <string>] [shared-flags]`

**NP-UTIL-001:** `np author` MUST execute without requiring any `.np/` workspace (`NP-CLI-005`), validate any supplied `--seed <string>` against RFC 9839 Unicode Assignables (`CORE-TYPE-002`, accepting `--seed ""` as a valid distinct seed), invoke `GenerateSessionAuthor` (`CORE-DET-002`), and emit `{"author": "<valid_author>"}` to `stdout` with exit code `0`, where `<valid_author>` satisfies `CORE-TYPE-010`:

1.  When `--seed` is provided, repeated invocations with the identical seed MUST return the identical `author` value within a given implementation (cross-implementation determinism is not guaranteed), and over any sample of 100 distinct seeds, at least 50 distinct valid `author` values MUST be produced.
2.  When `--seed` is omitted, output is intentionally not reproducible: each invocation MUST draw from an unpredictable randomness source such that over any sample of 100 unseeded invocations, at least 50 distinct valid `author` values are produced.

#### `np version`

Synopsis: `np version [shared-flags]`

**NP-UTIL-002:** `np version` MUST execute without requiring any `.np/` workspace (`NP-CLI-005`) and MUST write a JSON object to `stdout` with exit code `0` containing at minimum:

- `version`: Semantic Versioning 2.0.0 string identifying the `np` CLI version,
- `core_contract_version`: Semantic Versioning 2.0.0 string identifying the supported `core` contract version,
- `bundle_version`: integer identifying the supported canonical bundle contract version (`1`),
- `os`: non-empty string identifying the target operating system,
- `arch`: non-empty string identifying the target processor architecture.

Implementations MAY include additional non-conflicting build metadata fields (such as `commit` or `build_time`).

**Note:** `bundle_version` reports the canonical CRDT bundle contract supported by the underlying `core` library so operators and agents can verify version compatibility with companion administrative tools.


## 9. Deliberate Omissions

- **Flag-Versus-Positional Argument Ordering:** Where flags must appear relative to positional arguments or subcommands, and how parsers handle dash-leading positional values (such as `--` end-of-options markers), are intentionally left unspecified and delegated to each implementation's CLI parser conventions.
- **JSON Formatting, Escaping, and Parser Corner Cases:** Insignificant whitespace, single-line vs. multi-line formatting, RFC 8259 string-escape style, duplicate-key decoding, and CLI parser edge cases (such as repeating non-repeatable flags or combining `--help` with invalid flags) are intentionally left to standard JSON and CLI libraries; conformance compares parsed JSON values.
- **Wall-Clock Override:** `np` intentionally exposes no global clock-override flag or environment variable (aside from `workspace doctor --reference-time`); conformance tests requiring controlled historical timestamps or exact same-millisecond ties prepare fixture workspaces externally via `core`.
- **Performance, Payload Size, and Lock Timeout Bounds:** Normative process startup, command latency, memory thresholds, maximum `stdin` payload sizes, and default lock-contention timeout durations are intentionally omitted so conformance verification focuses on observable CLI correctness, stream separation, token omission, and concurrency safety across diverse stacks.
- **Administrative and Destructive Operations:** Workspace initialization, workspace reset, ticket deletion, claim breaking, batch close-completed, CRDT bundle backup/restore, database/bundle merging, portable bulk import/export, and Agent Skill installation are intentionally excluded from `np` and allocated to separate administrative tooling built over `core`.
- **Multi-Ticket Shared Claim Tokens:** Claiming multiple tickets under a single shared `claim_token` is intentionally omitted from `v0.8.0`; `np claim acquire` operates on one ticket at a time.
- **Alternative Stdin Input Modes (`--input`, `--markdown`):** File-path input flags and raw-Markdown `stdin` flags are intentionally omitted so every command accepting prose or patches follows a single unambiguous `stdin` JSON contract.
- **Additional Root-Level Command Aliases:** Beyond `np ready`, top-level aliases for other nested leaf commands are intentionally omitted to keep the root command tree minimal and unambiguous.
- **Human Formatting, Interactive Forms, and Shell Completions:** Pretty terminal tables, ANSI color styling, interactive confirmation prompts, and shell completion generators are intentionally excluded.
- **Exact Prose Wording and Help Layout:** Beyond required structural fields, error categories, exit codes, and salient required guidance items (`NP-IO-002`, `NP-IO-005`), exact natural-language phrasing and layout of `--help` / `-h` text, bare command-group help output, and error `title` / `detail` / `hint` strings are intentionally left implementation-defined; conformance verifies presence of required commands, flags, and guidance rather than a fixed layout. Bare `np` Markdown orientation (`NP-CLI-001`) is governed directly by its normative requirements — including its required syntax examples (`<<'EOF'`, `< payload.json`), shared flags and environment variables, and top-level command entries (with the exact heading, phrasing, and layout of its recommended getting-started quick-start section remaining implementation-defined) — rather than this `--help` layout omission.


## 10. Referenced Resources

- **Nitpicking Core Library (`core`) — Behavioral Specification** — Version `0.8.0` (`2026-12-08`), `specs/core/SPEC.md`.
- **RFC 3339** — _Date and Time on the Internet: Timestamps_, IETF RFC 3339 (July 2002), https://www.rfc-editor.org/rfc/rfc3339
- **RFC 8259** — _The JavaScript Object Notation (JSON) Data Interchange Format_, IETF RFC 8259 (December 2017), https://www.rfc-editor.org/rfc/rfc8259
- **RFC 9839** — _Unicode Character Repertoire Subsets_, IETF RFC 9839 (August 2025), https://www.rfc-editor.org/rfc/rfc9839
- **Semantic Versioning 2.0.0** — Tom Preston-Werner, _Semantic Versioning 2.0.0_, https://semver.org/spec/v2.0.0.html
- **The Unicode Standard** — Unicode Consortium, _The Unicode Standard, Version 16.0.0_ (September 2024), https://www.unicode.org/versions/Unicode16.0.0/
