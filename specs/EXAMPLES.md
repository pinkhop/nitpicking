# Nitpicking CLI (`nitpicking` and `nit`) — Example Catalog

- **Version:** 1.3.0
- **Version Date:** 2026-12-25
- **Status:** Approved
- **Governing Specification:** [Nitpicking CLI Specification](./cli/SPEC.md) (`specs/cli/SPEC.md`), version 1.3.0, dated 2026-12-25


## Purpose and Authority

> [!IMPORTANT]
> **This example catalog is normative, non-comprehensive, and fact-based — not a test harness.** Every example illustrates behavioral facts entailed by the governing specification for a concrete scenario. Read each example, interpret its facts in your own implementation's terms, and translate it into handcrafted tests appropriate for your stack — never treat examples as literal test-harness assertions. Some requirements have no example here, and the specification owner may hold back further examples later. Build against the full specification, and use these examples to confirm your understanding of it.

This catalog is normative but not comprehensive, and it is not an automated conformance test suite. Its scenarios serve two purposes: they clarify gray areas where the specification's prose admits more than one reading, and they illustrate enough of the contract's central behavior — shared CLI invocation, prefix-aware discovery, `nit` JSON floors, `nitpicking` human facts, lenient parsing, hierarchy and readiness rules, local claims, state transitions, queries, diagnostics, and CRDT merges — that handcrafted tests informed by these scenarios build confidence in your implementation's behavior. The governing specification — [`cli/SPEC.md`](./cli/SPEC.md) and the chapters it indexes, version 1.3.0, dated 2026-12-25 — defines the complete conformance contract, including requirements that have no example in this catalog.

This catalog's relaxedness on non-essential CLI surface details — human presentation, argument-parsing habits, exact `nit` error `reason` tokens, and additive `nit` JSON fields — is a deliberate design feature of an implementation-neutral specification, not an oversight or underspecification. Cross-implementation exactness is intentionally not a goal for either `nitpicking` or `nit`: independent implementations relate as Linux and macOS/BSD userlands (or GNU `tar` and BSD `tar`) do, where someone familiar with one can navigate the other and both perform the same operations on compatible data, while scripts and automations target one chosen implementation rather than swapping implementations interchangeably. Tighter stack-specific conventions — closed JSON layouts, flag-parsing habits, terminal layout, or fixed error `reason` taxonomies — belong in an implementation's own design document and test suite rather than in this catalog.

Across this catalog, expectations distinguish between what is fixed across implementations and what each implementation expresses on its own terms (matching [`cli/05_CONVENTIONS_AND_CONFORMANCE.md`](./cli/05_CONVENTIONS_AND_CONFORMANCE.md)):

- **Fixed across Implementations:** The `bundle-format/v1` wire format, durable ticket data, deterministic reduction, and merge convergence; the 45 commands and their effects on data; readiness, hierarchy, and local claim rules; `nit`'s JSON-only, strictly non-interactive, non-destructive character; process exit codes (`0`–`7` in `nitpicking`, `0`–`6` in `nit`); `nit`'s documented required JSON fields and error `category` values; secret `claim_token` redaction; and canonical `TicketID` and `CommentID` form wherever displayed.
- **Flexible per Implementation:** `nitpicking` presentation (layout, prose wording, ANSI styling, display order, timestamp format and precision, and default versus verbose detail), argument-parsing habits (such as `--flag=value` versus `--flag value`, `--no-<flag>` forms, hidden commands or flags, and bare command-group help versus a usage error), additive `nit` JSON fields (including durable or computed/virtual `np-*` labels and extension diagnostic checks), and exact `nit` error `reason` tokens.

Interpret every expected value in your implementation's own terms rather than matching it literally where the specification grants latitude. For example, when a scenario states a precise UTC timestamp such as `"2026-12-01T09:00:00.000Z"` as a fact conveyed by `nitpicking` output and your `nitpicking` implementation renders relative time such as `"4d ago"`, your own test confirms that `"4d ago"` is accurate for that stored UTC instant rather than checking for the literal ISO 8601 string. Similarly, when a `nit` scenario lists required JSON fields, your implementation may also emit additive fields, virtual `np-*` labels, or extension diagnostic findings without conflicting with the example.

Every scenario in this catalog is a direct application entailed by the cited requirements in the CLI specification chapters under [`cli/`](./cli/SPEC.md) (and [`bundle-format/v1/SPEC.md`](./bundle-format/v1/SPEC.md) where operation-model rules apply). If any published example appears to contradict the governing specification, treat the disagreement as a specification-package defect and report it to the specification owner — by opening an issue in this repository citing the example's stable `id` and the conflicting `NP-*` requirement identifiers — rather than resolving the conflict locally.

Tests derived from this catalog provide an additional behavioral check. They supplement — and never replace — the unit, collaboration, boundary, and component blackbox tests an implementation maintains independently of these examples.


## Intended Implementor Workflow

Build your implementation against the CLI specification ([`cli/SPEC.md`](./cli/SPEC.md)), and use this catalog to verify your reading of the contract and identify valuable handcrafted tests. Normative status binds the illustrated behavioral facts (operations, data effects, exit codes, safety guards, and required `nit` fields), not the surface formatting, parser habits, or test structure of your implementation.

1.  Read an example alongside every `NP-*` (and any `NPB1-*`) requirement listed in its `illustrates` field.
2.  Decide whether adding or updating an automated test is worthwhile by weighing existing coverage, behavioral risk, setup cost, execution speed, and long-term maintenance. A scenario may warrant one test, several focused tests, manual verification, or no new test when existing suites already cover the behavior.
3.  Choose the most suitable test level — unit, collaboration, boundary, or blackbox component — for the behavior in question. Although every example is framed in blackbox CLI terms (argument vector, environment, standard streams, exit status, and observable workspace state or appended operations), you do not need to spawn a compiled binary for every scenario. Prefer fast, focused unit and collaboration tests using hand-written fakes or stubs (avoiding mocks) for parsing, readiness, filtering, JSON encoding, and error mapping, and reserve boundary or blackbox CLI invocations for TTY detection, open-pipe `stdin` handling, real filesystem workspace discovery, broken `stdout` pipes, and multi-process locking.
4.  Handcraft your tests in strict Given / When / Then structure with a single execution phase per test, translating each expected fact into checks tailored to your implementation's presentation, JSON additions, and parser conventions while referencing the example's stable `id` (and the relevant `NP-*` identifiers) in a test name or comment where traceability is helpful.


## Ownership and Independence

The specification owner maintains this catalog independently of implementation test suites, and its file layout, YAML structure, and wording are not a runtime interface.

- Do not treat documents containing examples as input to a generic automated test harness.
- Avoid creating tooling to generate automated test code from these examples.
- The specification owner may change the examples' representation language, YAML keys, file organization, and presentation at any time while preserving intellectual traceability through stable example IDs that are never reused.
- Implementation test suites should continue to pass across pure representation changes in this catalog. A change in specified behavior may require updating implementation tests; reorganizing or reformatting these example files should not.

YAML is used here because structured notation makes argument vectors, environment variables, `stdin` payloads, JSON fields, and workspace preconditions concise and readable for human implementors; it does not establish an execution interface. Checking YAML syntax, stable IDs, and requirement links while authoring the catalog is an authoring check, not an implementation test harness.


## How to Read This Catalog

Every example in this catalog is completely self-contained. Each scenario defines its working directory, environment variables (when any are set), pre-existing `.np/` workspace state or operations, separate local claims, `stdin` condition, and invocation arguments locally inside its own `given` and `when` blocks. There is no global setup, no shared fixture file, no inherited scenario default, no cross-example YAML anchor, and no dependency on state left behind by an earlier example. Common conventions explained in this guide govern how to interpret the notation; they never inject hidden setup.

### Catalog Map

The catalog is organized into ten topic files under [`examples/`](./examples/). Each file opens with a top-level `metadata` header (`version`, `version_date`, `status`, and `specification` with `title`, `locations`, `version`, and `version_date`) followed by an `examples` sequence so any file remains self-identifying if read on its own.

| File | Scope | Primary `NP-*` Families |
| --- | --- | --- |
| [`01-cli-invocation-discovery-and-io.yaml`](./examples/01-cli-invocation-discovery-and-io.yaml) | Bare `nit` (including exit `6` / `no_ready_ticket` and `--help` guidance) and `nitpicking` orientation, `--help` / `-h`, shared flags and `NP_*` override precedence, prefix-aware workspace discovery and missing workspaces, missing or invalid `--author`, `--claim-token` scoping, `stdin` JSON / TTY checks, cross-category error precedence, and exit codes `0`–`7`. | `NP-HELP`, `NP-FLAGS`, `NP-EXIT-CODES`, `NP-NIT`, `NP-NITPICKING` |
| [`02-types-parsing-and-validation.yaml`](./examples/02-types-parsing-and-validation.yaml) | Lenient `TicketID` / `CommentID` Crockford Base32 normalization and departure rules, `Priority` normalization and `P2` default, invalid `Prefix`, `Author`, `ClosingReason`, and mixed ID prefixes, `LabelKey` / `LabelValue` / `np-*` reservation, UTC millisecond timestamp formatting across the required `1970`–`9999` UTC range, UTF-8 / RFC 9839 validation, and `LabelFilter` matching. | `NP-TYPES`, `NP-CMD-LABEL`, `NPB1-TYPE` |
| [`03-tickets-create-show-update-history.yaml`](./examples/03-tickets-create-show-update-history.yaml) | `ticket create` (defaults, `--claim`, `state: "closed"` rejection, `parent` preconditions including closed-parent/ancestor rejection and `deferred` parent acceptance), `ticket show` (20-field `<Ticket>` floor, `--include-comments`, and `ancestor_closed` / `ancestor_deferred` / `ancestor_missing` / `ancestor_cycle` in `reasons_not_ready`), `ticket update` (partial patches, tri-state clearing, per-field `field_update` emission, idempotent no-ops), `ticket history` (including incoming relationship projection and `branch_dismiss` entries), and `ticket progress`. | `NP-CMD-TICKET`, `NP-HIERARCHY`, `NP-READINESS`, `NP-WRITES`, `NP-NIT` |
| [`04-ticket-delete-and-state-transitions.yaml`](./examples/04-ticket-delete-and-state-transitions.yaml) | `nitpicking ticket delete` across all states (`open`, `deferred`, `closed`) and `--children <delete\|detach>` guards, `state close` (`closing_reason`, non-closed descendant guard without `--cascade`, claim-gated `--claim-token` auto-release, and atomic `--cascade` over `open` and `deferred` descendants), `nitpicking state close-completed` (optional `--reason`, default and custom closing comments, blank `--reason` rejection, parity filters including `--unclaimed` with `--on-claimed`, `--dry-run`, and single-pass execution), `state defer` (including `--claim-token --retain-claim` and `--cascade` with `--on-claimed fail\|skip`), and `state undefer` single-ticket vs. standalone batch filter modes (including `--unclaimed` + `--on-claimed` under `--cascade`). | `NP-CMD-TICKET`, `NP-CMD-STATE`, `NP-WRITES` |
| [`05-readiness-and-claims.yaml`](./examples/05-readiness-and-claims.yaml) | Leaf-only readiness, simultaneous `reasons_not_ready` tokens, `claim list` parity filters in both `nit` (`<ClaimEntry>`) and `nitpicking`, `claim acquire` guardrails (including guardrail failure without creating a claim), `claim next` parity filters (JSON receipt, `no_ready_ticket` exit `6` vs. `not_found` exit `3`), `claim release` (missing required `--claim-token` failing with `validation_error` exit `2`, mismatched or unexpected token failing with `claim_conflict` exit `4`), `nitpicking claim break`, and token redaction. | `NP-READINESS`, `NP-CLAIMS`, `NP-CMD-CLAIM`, `NP-NIT` |
| [`06-queries-and-views.yaml`](./examples/06-queries-and-views.yaml) | `ready` parity filters, `query list` composable filters (`--ancestors=none\|some`, `--descendants=none\|some`, `--parent` direct-child / dangling / `parent_cycle` / error cases, deprecated `--root` alias and `stderr` behavior, and repeatable `--order-by` sorting), `query blocked` (direct vs. inherited blockers and parity filters), `query closable` (parity filters), `query search` (author matching, `--include-comments`, and parity filters), and `query tally`. | `NP-READINESS`, `NP-CMD-READY`, `NP-CMD-QUERY`, `NP-TYPES`, `NP-FLAGS`, `NP-EXIT-CODES`, `NP-ORDERING`, `NP-NIT`, `NP-NITPICKING` |
| [`07-relationships-labels-and-comments.yaml`](./examples/07-relationships-labels-and-comments.yaml) | `rel add` / `remove` (idempotency, pair-scoped root-level `blocking_set` and `related_set` under `∅`, re-adding a removed edge, self-relationship rejection, ancestor/descendant `blocked_by` rejection, and local blocking-cycle rejection), `rel summary`, `rel graph`, `rel tree` (`--expand target\|siblings\|all` and cycle termination), `label set` / `remove` (including `label set` after `label remove`) / `propagate` / `list` (including `--ancestors=none\|some` and `--descendants=none\|some` scoped aggregation, dangling-parent and `parent_cycle` classification, and flag validation), `comment add`, `comment show`, and `comment search` (body/author matching, comment-specific scope flags, and ticket-level parity filters). | `NP-CMD-REL`, `NP-CMD-LABEL`, `NP-CMD-COMMENT`, `NP-WRITES` |
| [`08-workspace-lifecycle-diagnostics-and-fixes.yaml`](./examples/08-workspace-lifecycle-diagnostics-and-fixes.yaml) | `nitpicking workspace init` (precedence, `already_exists` exit `7`), `workspace info`, `workspace doctor` (diagnostic checks across all 3 categories — `integrity`, `graph_health`, and `lifecycle_hygiene`, including `blocks_descendants`, `closed_ticket_with_non_closed_descendant`, `deferred_ticket_with_open_descendant`, corrupted `.np` diagnosis, and skipped-workspace fallback), `workspace fix` (`--dry-run`, idempotency, `nit` 3-check allowlist), and `nitpicking workspace reset`. | `NP-CMD-WORKSPACE`, `NP-DIAGNOSTICS`, `NP-NIT` |
| [`09-bundles-and-crdt-merge.yaml`](./examples/09-bundles-and-crdt-merge.yaml) | `nitpicking bundle create` (default `<prefix>.npb` and explicit output paths), `bundle restore`, `bundle merge` (`--dry-run` and committed merge, `--tolerance-seconds`, claim preservation, all 6 conflict categories, merge forks won by the greater operation stamp, incoming operations that create no merge fork, `possibly_diverged_comments`, structural anomalies, convergence), malformed bundle / unsupported version / conflicting duplicate `op_id` / `TicketID` collision rejection, `bundle combine`, and `bundle compare` (workspace-vs-bundle and workspace-free bundle-vs-bundle with latest timestamps). | `NP-CMD-BUNDLE`, `NP-MERGE`, `NP-WRITES` |
| [`10-utilities-concurrency-and-determinism.yaml`](./examples/10-utilities-concurrency-and-determinism.yaml) | `author` (seeded determinism vs. unseeded unpredictability), `version` (`spec_version` `"1.3.0"` and `bundle_versions` `[1]`), post-commit `stdout` failure (`storage_error` exit `1` with `context.ticket_id` and no `claim_token`), and concurrent multi-process claim exclusivity. | `NP-CMD-AUTHOR`, `NP-CMD-VERSION`, `NP-CONCURRENCY`, `NP-RANDOMNESS`, `NP-OPERATIONAL-SAFETY` |

### Fixture Preconditions (`given`)

Workspace and environment preconditions inside `given` are concise, human-readable descriptions of the starting state for each scenario rather than a mechanical harness schema. Local claims are always listed separately from durable ticket state.

1.  **State-Level Fixtures (`workspace.state` + `workspace.claims`):** Shorthand for scenarios that do not depend on specific operation IDs, HLC values, or tie-breaking history (readiness, queries, state transitions, claims, and most diagnostics). A singular `workspace` sits at `<cwd>/.np` by default; scenarios placing a workspace elsewhere or across multiple directories use `workspaces: { "<path>": ... }`. Each workspace declares `prefix`, optional `replica_id`, `state.tickets` (using logical field names from [`specs/bundle-format/v1/SPEC.md`](./bundle-format/v1/SPEC.md), including `blocked_by`, `related_to`, and `comments` entries `{ comment_id, author, body, wall_time_ms }`), and optional `claims`.
2.  **Operation-Level Fixtures (`workspace.operations` + `workspace.claims`):** Explicit operation logs for scenarios that depend on operation stamps, HLCs, tie-breaking, tombstones, `ticket history`, post-merge structural anomalies, or merges. Each workspace declares `prefix`, optional `replica_id`, optional `hlc`, an `operations` list of `Operation` records (`op_id`, `causal_parent`, `replica_id`, `hlc`, `wall_time_ms`, `author`, target scope `ticket_id` or `endpoints` — omitted for `branch_dismiss`, `op_type`, `payload`), and optional `claims`.
3.  **Auxiliary Preconditions:**
    - `cwd`: process current working directory for the scenario.
    - `env`: map of environment variables set for the scenario. When `env` is omitted, no `NP_*` environment variables (`NP_WORKSPACE`, `NP_PREFIX`, `NP_AUTHOR`) are set.
    - `stdin`: `{ utf8: "<text>" }` for piped UTF-8 input, or `{ is_tty: true }` for an interactive terminal.
    - `files`: map from filesystem path to either UTF-8 text content or `{ binary_hex: "<lowercase hex bytes>" }` representing raw binary file contents (such as a corrupted or unsupported-version `.npb` file).
    - `bundle_file` (`{ path, bundle }`) and `bundle_files` (mapping path to a `bundle` object `{ bundle_version, prefix, operations }`): valid encoded version `1` bundle files present on disk before invocation.
    - `stdout_condition`: special output-stream condition, such as `"broken_pipe"` for post-commit `stdout` write failure scenarios.

**Fixture Defaults:** In state-level fixtures, omitted ticket fields default to `author: "fixture-author"`, `priority: "P2"`, `state: "open"`, `parent: null`, `description: ""`, `acceptance_criteria: ""`, `labels: {}`, and `wall_time_ms: 1700000000000`. Local claims appear strictly under `workspace.claims` keyed by `ticket_id` (`claim_author`, `claimed_at`, and optional `claim_token` for authorization). Fixture `replica_id` values (such as `"rep-fixture-000000000001"`) are illustrative non-empty printable ASCII identifiers.

**Post-Merge and Externally Imported States:** Fixtures represent valid reduced workspace states reachable through conformant operations _including CRDT merges across independent replicas_ — not solely states reachable through local CLI commands on one replica. In particular, diagnostics, tree, and merge scenarios intentionally construct post-merge states that local CLI guards would reject on a single replica, such as mutual parent cycles, hierarchy depth greater than 5, non-closed descendants under a closed ancestor, blocking cycles, or a closing comment whose `wall_time_ms` differs from `state_set` after independent replica activity. When reproducing those scenarios in your own tests, load the starting state via bundle restore/merge or direct test setup rather than expecting local CLI commands to create it.

### Scenario Execution Notation (`when`)

Each scenario entry carries `id`, `summary`, `illustrates`, optional `observation_note` (practical guidance for boundary, concurrency, or non-deterministic checks), `given`, `when`, `then`, and `because`. Within `when`, an `argv` element is normally a UTF-8 string, or `{ binary_hex: "<lowercase hex bytes>" }` when an example passes raw non-UTF-8 argument bytes:

- **Single Invocation (`cli`, `argv`, optional `stdin`):** Executes one CLI command against the `given` preconditions.
- **Sequential Multi-Invocation (`invocations`):** A list of `{ cli, argv, stdin? }` objects executed sequentially against persistent workspace state within the scenario (mutations committed by invocation _i_ are visible to invocation _i_ + 1, while separate scenarios remain completely independent). Per-invocation `stdin` overrides any scenario-level `given.stdin`.
- **Repeated Invocation (`repeat_invocations: { count, cli, argv }`):** Executes the same invocation `count` times sequentially (for example, to illustrate seeded determinism or unseeded variability).
- **Concurrent Invocation (`concurrent_invocations`):** A list of `{ cli, argv, stdin? }` objects executed concurrently across independent OS processes against the same `.np/` workspace to illustrate atomicity and claim mutual exclusion.

### Scenario Notation (`then`)

Scenarios express expected behavioral facts in `then` (or per-invocation `then.outcomes[*]`) using the human-readable notation documented below. Keys describe what the user, calling script, or workspace observes rather than prescribing closed schemas or verbatim human layouts.

#### Process Exit Codes and Stream Presence

| Notation Key | Scope | What It Communicates |
| --- | --- | --- |
| `exit_status` | Single invocation | Fixed integer process exit code (`0`–`7` in `nitpicking`, `0`–`6` in `nit`). |
| `all_exit_status` | Multi / repeat invocation | Every invocation exits with this fixed integer code. |
| `exactly_one_exit_status` | Concurrent invocation | Exactly one concurrent process exits with this fixed code. |
| `remaining_exit_statuses` | Concurrent invocation | Multiset of fixed exit codes produced by all remaining concurrent processes. |
| `stdout_empty` / `stderr_empty` | Single invocation | When `true`, the respective stream is zero bytes. |
| `all_stderr_empty` | Multi / repeat invocation | Every invocation writes zero bytes to `stderr`. |
| `stderr_non_empty` | Single invocation | When `true`, `stderr` contains a non-empty human-readable error message. |
| `outcomes` | Sequential multi-invocation | Positional list of per-invocation expectation maps corresponding to `when.invocations`. |

#### `nit` JSON Output (`stdout_json`, `stderr_json`)

Per `NP-NIT-012` and `NP-NIT-006`, `nit` JSON payloads follow **floor-not-ceiling** semantics: documented required fields and error `category` values must be present with the stated values or types, while implementations may include additive object fields (such as virtual `np-*` labels, extension diagnostic findings, or extra metadata) and choose their own non-empty `reason` token strings.

| Notation Key | Scope | What It Communicates |
| --- | --- | --- |
| `identical_stdout_json` | Repeat invocation | Parsed `stdout` JSON values across repeated invocations are equal (used for seeded `author` determinism within an implementation). |
| `non_constant_stdout_json` | Repeat invocation | Parsed `stdout` JSON values across repeated invocations are not all identical (illustrating non-reproducible unseeded `author` output per `NP-CMD-AUTHOR-001`). |
| `stdout_json` | `nit` `stdout` | Parses `stdout` as RFC 8259 JSON and states required facts using the nested keys below. |
| `stderr_json` | `nit` `stderr` | Parses `stderr` as a single RFC 8259 JSON error object (`NP-NIT-005`–`006`), always carrying a fixed canonical `category`, a fixed `exit_code` matching `exit_status`, and non-empty `reason`, `title`, and `detail` strings (with implementation-chosen `reason` tokens per `NP-NIT-006` and additive fields permitted per `NP-NIT-012`). Optional nested keys: `context` (required subset of `context` fields, which may also carry `required_non_empty_strings`), `hint_non_empty: true` (non-empty `hint` string per `NP-NIT-002`), `required_non_empty_strings`, `must_not_contain_substring`, and `must_not_leak_claim_token: true`. |

Within `stdout_json`, nested keys communicate these floor-not-ceiling facts:

- `subset_object`: The JSON value is an object containing every listed key with its stated value. Nested objects and object elements inside nested arrays are interpreted recursively under the same floor-not-ceiling subset semantics, permitting additional unspecified keys (including virtual `np-*` labels when `labels: {}` indicates zero user-authored labels).
- `ordered_items`: The JSON value is an array of the stated length and element order, where each object element follows `subset_object` floor-not-ceiling semantics (additive fields on elements are permitted) and each primitive matches its stated value.
- `items_include`: The JSON value is an array containing at least one matching element (in any order, evaluated under `subset_object` semantics for objects) for every listed item; additional elements (such as broader search recall matches under `NP-CMD-QUERY-004` or `NP-CMD-COMMENT-003`) and additive object fields are permitted.
- `findings_include`: Applies to `workspace doctor` `findings`, stating that `findings` contains at least one element matching each listed finding object under `subset_object` semantics while permitting extension diagnostic findings (`NP-NIT-010`).
- `includes_ticket_ids`: The JSON value is an array of ticket objects containing at least one object with each listed canonical `ticket_id`.
- `required_non_empty_strings`: Every listed key exists on the top-level JSON object (or on `stderr_json` / `stderr_json.context`) and holds a non-empty JSON string.
- `omits_keys`: Every listed key is absent from the matched object (for example, confirming that default `ticket show` comment summaries omit `body` per `NP-NIT-008`).
- `must_not_contain_substring`: The serialized stream omits the listed literal secret string (such as a fixture's `claim_token` value).
- `must_not_leak_claim_token`: When `true`, no active or newly generated `claim_token` value appears anywhere in the stream (`NP-CLAIMS-006`).

#### `nitpicking` Human Output, Bare Orientation, and `--help`

Per `NP-NITPICKING-008`, `nitpicking` output keys express **facts the output conveys** (or secrets it must omit) rather than verbatim layout or wording matchers. Whenever `nitpicking` displays a `TicketID` or `CommentID`, it uses canonical form (`NP-NITPICKING-008`).

| Notation Key | Scope | What It Communicates |
| --- | --- | --- |
| `stdout_reports` / `stderr_reports` | Human output (`nitpicking`) | Map or list of semantic facts that the output conveys without prescribing layout, labels, wording, display order, or timestamp precision. A precise UTC timestamp such as `"2026-12-01T09:00:00.000Z"` names the underlying instant; an implementation displaying relative time such as `"4d ago"` satisfies the fact when accurate for that instant (`NP-TYPES-005`–`008`, `NP-NITPICKING-008`). A `null` value (such as `only_in_second_latest_wall_time: null`) means that fact is absent or reported as unset/none. |
| `stdout_contains` / `stdout_contains_all` | `stdout` (human, orientation, `--help`) | Canonical identifiers, required `--help` flag names (`NP-HELP-003`), paths, prefixes, or key facts conveyed on `stdout` without prescribing surrounding prose or layout. |
| `stderr_contains` / `stderr_contains_all` | `stderr` (`nitpicking`) | Canonical identifiers, expected and actual prefixes, offending `op_id`s, or actionable guidance facts conveyed on `stderr` without prescribing surrounding prose. |
| `stdout_contains_per_invocation` | Multi-invocation (`--help`, orientation) | Positional list of required fact/token lists corresponding to `when.invocations`. |
| `stdout_must_not_contain` / `stderr_must_not_contain` | Single invocation | List of literal secret strings (such as fixture `claim_token` values) that must not appear anywhere on the stream (`NP-CLAIMS-006`). |
| `must_not_leak_claim_token` | Single invocation (top-level or JSON) | When `true`, neither `stdout` nor `stderr` reveals any active or newly generated `claim_token` value (`NP-CLAIMS-006`). |

#### Post-Invocation Workspace State (`observable_workspace`)

| Notation Key | What It Communicates |
| --- | --- |
| `appended_operations` | Operations emitted by that invocation (`[]` means zero durable operations were appended). Each item lists expected `op_type`, `ticket_id`, role-based `causal_parent` (for example, `"current winning title operation"`, `"winning end of the env label slot (...)"`, or `"ticket_create"`), and required `payload` fields. Causally dependent child operations follow their `causal_parent` (`NP-WRITES-002`), whereas sibling operation order within one command (such as multiple `label_set` or `field_update` operations) is implementation-defined. |
| `operation_count` | Total count of distinct durable operations in the workspace after the invocation. |
| `claim_count` | Total count of active local claims in the workspace after the invocation. |
| `claimed_tickets` | Canonical `TicketID`s holding active local claims after the invocation. |
| `ticket_states` | Map from canonical `TicketID` to materialized state (`"open"`, `"deferred"`, `"closed"`). |
| `prefix` | Permanent workspace prefix after the invocation. |
| `hlc` | Workspace HLC `{ physical_ms, logical_counter }` where a fixed value is specified (such as `{ physical_ms: 0, logical_counter: 0 }` immediately after `workspace reset` per `NP-WRITES-001`). For ordinary local writes, `NP-WRITES-001` requires strictly increasing HLC values bounded to local wall-clock drift rather than exact literal branch arithmetic. |
| `hlc_physical_ms_at_least` | Lower bound on the workspace HLC's `physical_ms` after integrating future-stamped remote operations (`NP-WRITES-001` item 2). |
| `replica_id_not_equal` | Confirms the workspace's `replica_id` rotated away from the named previous value (for example, after `workspace reset`). |

### Mutation Facts and Role-Based Causal Parents

Because operation IDs and wall-clock timestamps are generated dynamically during CLI execution, `appended_operations` describes the expected **operation type, payload, and causal parent role** (such as `"current winning title operation"` or `"ticket_create"`) rather than literal `op_id` strings. Every role names the winning end of the slot being written (`NPB1-MODEL-004`, `NP-WRITES-002`): a role such as `"current winning title operation"` is the last operation on the title slot's winning path, which is the ticket's `ticket_create` when the slot has never been written. Within a multi-operation command, every causally dependent child operation follows its `causal_parent` (`NP-WRITES-002`), while independent sibling operations may be emitted in any order.

### Worked Reading: `state-close-cascade-fail-on-claimed-atomic-with-context`

Consider `state-close-cascade-fail-on-claimed-atomic-with-context` in [`04-ticket-delete-and-state-transitions.yaml`](./examples/04-ticket-delete-and-state-transitions.yaml), which illustrates `NP-CMD-STATE-001`–`006`, `NP-CMD-STATE-007`, `NP-NIT-005`–`006`, `NP-ERRORS-003`, and `NP-CONCURRENCY-003`:

```yaml
  - id: state-close-cascade-fail-on-claimed-atomic-with-context
    summary: "Cascading close aborts atomically on claimed open or deferred descendants, emitting sorted context.ticket_ids and exit 4."
    illustrates:
      - NP-CMD-STATE-001–006
      - NP-CMD-STATE-007
      - NP-NIT-005–006
      - NP-ERRORS-003
      - NP-CONCURRENCY-003
    given:
      cwd: "/work/repo"
      workspace:
        prefix: "FOO"
        state:
          tickets:
            - { ticket_id: "FOO-aaaaaa", title: "Parent", state: "open" }
            - { ticket_id: "FOO-bbbbbb", title: "Claimed child", state: "open", parent: "FOO-aaaaaa" }
            - { ticket_id: "FOO-cccccc", title: "Claimed grandchild", state: "deferred", parent: "FOO-bbbbbb" }
        claims:
          "FOO-bbbbbb": { claim_author: "agent-2", claimed_at: "2026-12-01T09:00:00.000Z" }
          "FOO-cccccc": { claim_author: "agent-3", claimed_at: "2026-12-01T09:05:00.000Z" }
      stdin:
        utf8: '{"closing_reason":"Parent completed"}'
    when:
      cli: nit
      argv: [state, close, FOO-aaaaaa, --cascade, --author, agent-1]
    then:
      exit_status: 4
      stdout_empty: true
      stderr_json:
        category: "claim_conflict"
        exit_code: 4
        context:
          ticket_ids: ["FOO-bbbbbb", "FOO-cccccc"]
      observable_workspace:
        appended_operations: []
        ticket_states:
          "FOO-aaaaaa": "open"
          "FOO-bbbbbb": "open"
          "FOO-cccccc": "deferred"
    because: >
      Under NP-CMD-STATE-007 item 2, state close --cascade traverses all non-deleted open and
      deferred descendants without stopping beneath claimed descendants, reports both
      FOO-bbbbbb and FOO-cccccc sorted canonically in context.ticket_ids, and aborts
      atomically without mutating workspace state.
```

- **What Is Given:** A workspace at `/work/repo/.np` with prefix `"FOO"`, a three-level parent chain (`FOO-aaaaaa` `open` -> `FOO-bbbbbb` `open` -> `FOO-cccccc` `deferred`), separate local claims on `FOO-bbbbbb` and `FOO-cccccc`, and a valid `stdin` JSON closing reason.
- **What Happens:** `nit state close FOO-aaaaaa --cascade --author agent-1` runs against that workspace.
- **Why the Expected Outcome Follows:** Under `NP-CMD-STATE-007` item 2, `state close --cascade` traverses all non-deleted `open` and `deferred` descendants without stopping at the first claimed child, reports `["FOO-bbbbbb", "FOO-cccccc"]` sorted canonically in `stderr` `context.ticket_ids` (`NP-NIT-005`), exits `4` with `category: "claim_conflict"` and empty `stdout`, and leaves all three tickets in their prior states with zero operations appended (`NP-ERRORS-003`, `NP-CONCURRENCY-003`).
- **Translating This Example to Implementation Tests:** Verify the fixed facts — exit `4`, empty `stdout`, a valid `stderr` JSON error carrying `category: "claim_conflict"`, `exit_code: 4`, non-empty `reason`/`title`/`detail`, and sorted `context.ticket_ids: ["FOO-bbbbbb", "FOO-cccccc"]`, plus zero appended operations and unchanged ticket states — while letting your implementation's own design govern its chosen `reason` token, error prose (`title`, `detail`, optional `hint`), any additive JSON fields, argument-parsing syntax (such as `--author=agent-1` versus `--author agent-1`), and internal `.np/` storage format.
