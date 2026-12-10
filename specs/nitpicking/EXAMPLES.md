# Nitpicking Human-Oriented CLI (`nitpicking`) — Example Catalog

**Version:** 0.8.0 &nbsp;|&nbsp; **Version Date:** 2026-12-08 &nbsp;|&nbsp; **Status:** Draft

**Governing Specification:** [Nitpicking Human-Oriented CLI (`nitpicking`) — Behavioral Specification](./SPEC.md) (`specs/nitpicking/SPEC.md`), version 0.8.0, dated 2026-12-08


## Purpose and Authority

> [!IMPORTANT]
> **This example catalog is normative but not comprehensive.** Every example shows how the specification requires the implementation to behave in that scenario; behavior that differs does not conform. Some requirements have no example here, and the specification owner may hold back further examples to assess conformance later. Passing every example does not mean your implementation is complete. Build against the full specification, and use these examples to confirm your understanding of it.

This catalog is normative but not comprehensive, and it is not a conformance test suite: it does not define when an implementation is complete, and it is not input for an automated test harness. Its scenarios serve two purposes: they pin down gray areas where the specification's prose admits more than one reasonable reading, and they cover enough of the contract's central behavior — command grammar, shared flags and `NP_*` precedence, prefix-aware discovery, human-output information content, implementation-defined authoring inputs, exit-code precedence, claim-token visibility and redaction, ticket authoring and state transitions, parent-deletion child modes, batch close-completed, local claims, queries, relationships, labels, comments, workspace lifecycle (including `fix` and `reset`), and canonical version `1` CRDT bundle workflows — that passing handcrafted tests derived from every example gives a baseline of confidence in the illustrated behavior. The governing specification — [Nitpicking Human-Oriented CLI (`nitpicking`) — Behavioral Specification](./SPEC.md), version 0.8.0, dated 2026-12-08 — defines the complete conformance contract, including requirements that have no example in this catalog.

Every scenario in this catalog is a direct application entailed by the cited requirements in [`SPEC.md`](./SPEC.md). When present, clarifying scenarios — those resolving prose that permits multiple reasonable readings through an owner-confirmed interpretation — carry a top-level `clarification` block naming the ambiguity and stating the owner's binding reading.

If any published example appears to contradict [`SPEC.md`](./SPEC.md), treat the disagreement as a specification-package defect and report it to the specification owner — by opening an issue in this repository citing the example's stable `id` and the conflicting `NTPK-*` requirement identifiers — rather than resolving the conflict locally by choosing either reading.

Tests derived from this catalog provide an additional behavioral check. They supplement — and never replace — the unit, collaboration, boundary, and component blackbox tests an implementation should maintain independently of these examples.


## Intended Implementor Workflow

Build your implementation against [`SPEC.md`](./SPEC.md), and use this catalog to verify your reading of the contract and identify valuable handcrafted tests. Normative status binds the observable behavior of the implementation, not the structure or layer of your tests: an implementation must behave as every example specifies, while you remain free to verify each behavior at whichever test level fits best or to rely on existing test coverage.

1.  Read an example alongside every `NTPK-*` requirement listed in its `illustrates` field.
2.  Decide whether adding or updating an automated test is worthwhile by weighing existing coverage, behavioral risk, setup cost, execution speed, and long-term maintenance. A scenario may warrant one test, several focused tests, manual verification, or no new test when existing suites already cover the behavior.
3.  Choose the most suitable test level — unit, collaboration, boundary, or blackbox component — for the behavior in question. Although every example is framed in blackbox CLI terms (argument vector, environment, standard streams, exit status, bundle files, and observable workspace state), you do not need to spawn a compiled binary for every scenario. Prefer fast, focused unit and collaboration tests using hand-written fakes or stubs (avoiding mocks) for flag parsing, command dispatch, human-output rendering, error-to-exit-code mapping, and `MergeReport` formatting, and reserve boundary or blackbox CLI invocations for open-pipe and TTY `stdin` ignoring, real filesystem workspace discovery, atomic bundle file replacement, unwritable `stdout` streams (or closed pipes with `SIGPIPE` ignored), and multi-process locking.
4.  Handcraft your tests in strict Given / When / Then structure with a single execution phase per test, keeping fixtures and assertions under the implementation's control and referencing the example's stable `id` (and the relevant `NTPK-*` identifiers) in a test name or comment where traceability is helpful.


## Ownership and Independence

The specification owner maintains this catalog independently of implementation test suites, and its file layout, YAML structure, and wording are not a runtime interface.

- Implementors MUST NOT treat documents containing examples as input to a generic automated test harness.
- Implementors SHOULD NOT create tooling to generate automated test code from these examples.
- The specification owner may change the examples' representation language, YAML keys, file organization, and presentation at any time while preserving intellectual traceability through stable example IDs that are never reused.
- Implementation test suites should continue to pass across pure representation changes in this catalog. A change in specified behavior may require updating implementation tests; reorganizing or reformatting these example files should not.

YAML is used here because structured notation makes argument vectors, environment variables, stream conditions, workspace preconditions, bundle inputs, and behavioral output predicates concise and unambiguous for human readers; it does not establish an execution interface. Checking YAML syntax, stable IDs, and requirement links while authoring the catalog is an authoring check, not an implementation test harness.


## How to Read This Catalog

Every example in this catalog is completely self-contained. Each scenario defines its working directory, environment variables, filesystem entries, pre-existing `.np/` workspaces, bundle inputs, stream conditions (`stdin`, `stdout_condition`), and invocation arguments locally inside its own `given` and `when` blocks. There is no global setup, no shared fixture file, no inherited scenario default, no cross-example YAML anchor, and no dependency on state left behind by an earlier example. Common conventions explained in this guide govern how to interpret the notation; they never inject hidden setup.

### Catalog Map

The catalog is organized into nine topic files under [`examples/`](./examples/), each carrying the same catalog and governing-specification metadata header so any file remains identifiable if read on its own.

| File | Scope | Primary `NTPK-*` Categories |
| --- | --- | --- |
| [`01-cli-invocation-and-discovery.yaml`](./examples/01-cli-invocation-and-discovery.yaml) | Bare `nitpicking` orientation (all 12 top-level entries), top-level `--help` common-commands hint, `--help` / `-h` and bare group help, positional/all-flags grammar, shared flags and `NP_*` precedence (including `workspace init` honoring `[<prefix>]`, `--prefix`, `NP_PREFIX`, and `NP_WORKSPACE`), `--author` required vs. ignored rules, prefix-aware upward discovery, explicit `--workspace` and corrupted `.np/` errors, `--claim-token` scoping, boolean/presence-only/repeatable/dash-leading flags, and excluded `workspace merge`. | `NTPK-CLI` |
| [`02-io-streams-errors-and-safety.yaml`](./examples/02-io-streams-errors-and-safety.yaml) | Read-only open `stdin` pipe handling, `stderr` context rules, multi-error precedence across exit codes (such as exit `2` ahead of `1` and `4`), invalid UTF-8 rejection and verbatim Unicode emission, RFC 3339 `--reference-time` validation, `claim_token` redaction, post-commit `stdout` write failure, and concurrent workspace access. | `NTPK-IO`, `NTPK-OPS` |
| [`03-workspace-init-and-doctor.yaml`](./examples/03-workspace-init-and-doctor.yaml) | `workspace init` (CWD default, positional `[<prefix>]` / `--prefix` / `NP_PREFIX`, `--workspace` / `NP_WORKSPACE` including `.np` path normalization, `already_exists` exit `7`, missing target directory, existing `.np` file, invalid prefix) and `workspace doctor` (healthy report, findings ordered with `--reference-time` flooring and unmasked `fixable` status, corrupted `.np` diagnosis, missing explicit `--workspace` path normalization, root fallback, prefix mismatch). | `NTPK-WS`, `NTPK-IO` |
| [`04-read-views-and-ready.yaml`](./examples/04-read-views-and-ready.yaml) | `ready` (default order, `--label` AND filtering, empty queue), `query list` (composable OR/AND filters, `--parent` vs. `--root`, mutual exclusions, `--created-by` independence), `query tally` (states, ready, total vs. open `claimed`, empty workspace), `ticket show` (complete fields, sorted labels, `reasons_not_ready`, non-secret claim info, distinguished relationships, chronological comment summaries vs. `--include-comments`), and `rel tree` (focused marker, compact vs. expanded siblings, top-ancestor sibling rule, dangling parent, cycle detection). | `NTPK-READY`, `NTPK-QUERY`, `NTPK-TICKET`, `NTPK-REL`, `NTPK-IO` |
| [`05-ticket-deletion-and-close-completed.yaml`](./examples/05-ticket-deletion-and-close-completed.yaml) | `ticket delete` (leaf across states, invalid `--children`, claim-token gating including empty token, parent missing `--children`, `delete` atomic success and claimed-descendant conflict, `detach` with claimed child, `dangling` leaving `ancestor_missing`, post-delete invisibility) and `state close-completed` (`--dry-run` preview and validation, single-pass `--label` execution, `--on-claimed fail` atomic abort, `--on-claimed skip`, zero matches). | `NTPK-TICKET`, `NTPK-STATE`, `NTPK-CLI`, `NTPK-OPS` |
| [`06-claims-list-and-break.yaml`](./examples/06-claims-list-and-break.yaml) | `claim list` (default order, non-secret `claim_author` and `claimed_at`, token omission, `--state`/`--priority`/`--label` filters, empty list) and `claim break` (tokenless force-release without `--author`, `--claim-token` rejected, idempotent unclaimed break, missing/deleted ticket `not_found`). | `NTPK-CLAIM`, `NTPK-CLI`, `NTPK-IO` |
| [`07-bundles-and-version.yaml`](./examples/07-bundles-and-version.yaml) | `bundle create` (canonical version `1` bytes excluding claims, default `<prefix>.npb` output path in CWD when `[<output_path>]` is omitted including cross-directory `--workspace`, empty `""` validation error, overwrite guard exit `7`, missing parent/directory errors), `bundle restore` (atomic replace clearing claims, nearest-workspace discovery refusing header prefix jump, format/semantic errors), `bundle merge` (`--dry-run` preview, committed merge preserving/removing claims, `MergeReport` conflicts and anomalies, idempotency), `bundle combine` (workspace-free multi-bundle and single-bundle merge, safe `--overwrite` on input path), and `version` (workspace-free metadata). | `NTPK-BUNDLE`, `NTPK-UTIL`, `NTPK-OPS` |
| [`08-authoring-and-state-transitions.yaml`](./examples/08-authoring-and-state-transitions.yaml) | `ticket create` (multi-line fields and atomic `--claim`), `ticket update` (claimed ticket without token, partial update and clearing nullable `parent`), `ticket history` (durable ops excluding claims), `ticket progress`, `state close` (claim-gated cascade with `--on-claimed skip`), `state undefer` (`--label` batch rejecting `--claim-token`), and `comment show` (comment-ID prefix discovery and normalization). | `NTPK-TICKET`, `NTPK-STATE`, `NTPK-COMMENT`, `NTPK-IO` |
| [`09-claims-queries-rels-labels-workspace-and-author.yaml`](./examples/09-claims-queries-rels-labels-workspace-and-author.yaml) | `claim next` (empty ready queue exit `6` `no_ready_ticket`), `claim acquire` (one-time token visibility and label guardrail), `query blocked` (direct vs. inherited blockers), `label propagate`, `workspace fix --dry-run`, `workspace reset` (wiping datastore while preserving prefix and rotating `replica_id`), and `author --seed` (workspace-free deterministic generation). | `NTPK-CLAIM`, `NTPK-QUERY`, `NTPK-LABEL`, `NTPK-WS`, `NTPK-UTIL` |

Some requirements in [`SPEC.md`](./SPEC.md) — specifically crash and `SIGINT`/`SIGTERM` mid-write interruption atomicity (`NTPK-OPS-003`), absence of background daemons, network sockets, user accounts, and version-control hooks (`NTPK-OPS-004`), and lock-contention timeouts under `NTPK-OPS-002` — have no examples in this catalog because witnessing them reliably requires fault injection, timing orchestration, or runtime instrumentation. Likewise, whole-CLI static naming conformance (`NTPK-CLI-009`) is sampled across individual command examples rather than audited exhaustively in a single scenario. All of these requirements remain binding parts of the specification.

### Structure of an Example

Every example follows strict Given / When / Then structure with a single execution phase so each scenario validates one cohesive behavior without chaining follow-up commands after assertions.

- **`id`:** A unique, stable kebab-case identifier scoped to the catalog. IDs remain unchanged across reorganizations or reformatting, and retired IDs are never reused. When an obsolete ID must remain visible to prevent reuse, only a `Retired` tombstone appears, with no prior content, reason, or successor mapping.
- **`summary`:** A single-sentence description of the scenario.
- **`illustrates`:** The `NTPK-*` requirement identifiers from [`SPEC.md`](./SPEC.md) that the scenario puts into action. Listing an identifier traces the scenario to that requirement without claiming exhaustive coverage of it.
- **`given`:** All preconditions needed before the invocation runs — working directory (`cwd`), environment variables (`env`), filesystem entries (`filesystem`), pre-existing `.np/` workspaces (`workspaces`, prepared externally via `core`), pre-existing bundle files (`bundles`, serialized per `bundle-format/v1`), and standing stream conditions (`stdin`, `stdout_condition`). `given` establishes state only and is not the behavior under test.
- **`when`:** The single CLI invocation (`invocation` with an exact `argv` array). Concurrency scenarios express their single cohesive behavior as `concurrent_invocations` with no assertions interleaved between calls.
- **`then`:** Observable expectations only, evaluated after `when` finishes — process exit code (`exit_status` or `all_exit_status`), stream assertions (`stdout_text`, `stderr_text`, `stdout_empty`, `stderr_empty`), independent filesystem and bundle observations (`observable_files`), and independent post-state workspace observations (`observable_workspace` / `observable_workspaces`) describing what subsequent `core` inspections observe without chaining another `nitpicking` invocation inside `then`.
- **`because`:** Concise derivation explaining non-obvious outcomes such as multi-error precedence, nearest-workspace bundle discovery, claim-gating rules, or RFC 3339 millisecond flooring.
- **`observation_note`:** Present only on scenarios whose external observation carries notable setup or execution cost — such as unwritable `stdout` streams (or closed pipes with `SIGPIPE` ignored), TTY `stdin` checks, raw non-UTF-8 environment variables, or multi-process locking — so implementors can choose an appropriate boundary or blackbox verification strategy.

### Notation, Types, and Comparison Rules

- **Argument Vectors and Portable Paths:** Invocations specify `argv` as an explicit array of strings so shell quoting never obscures flags, empty strings (`""`), whitespace-only values, or dash-leading values (`--reason=-cleanup`). Paths such as `/work/repo` and `/work/repo/.np` are portable abstract paths rather than host-specific OS locations.
- **Information-Content Output Predicates (No Layout or Styling Parity):** Because `nitpicking` deliberately leaves visual presentation, ANSI/TTY styling, boolean symbols, timestamp display format, and terminal ergonomics to each implementation (Section 5 of [`SPEC.md`](./SPEC.md)), expectations under `stdout_text` and `stderr_text` assert required information content rather than layout snapshots:
    - `non_empty: true` and `valid_utf8: true` require non-empty valid UTF-8 text.
    - `must_contain_substrings` asserts exact required tokens (such as canonical ticket IDs, exact `core` domain tokens, file paths, or integer counts).
    - `must_not_contain_substrings` forbids leaked or excluded strings (such as secret `claim_token` values, deleted ticket IDs, or filtered-out tickets).
    - `ordered_substrings` asserts that listed tokens appear in the given relative order (verifying default ticket order, sorted `ticket_ids`, deterministic `Diagnose` finding order, chronological comments, or deterministic `MergeReport` ordering without fixing table layout).
    - `must_cover_topics` states required semantic facts whose visual presentation is implementation-defined (such as boolean status rendered as text, glyphs, or badges; stored timestamps rendered in UTC, local, or relative format; dry-run preview indicators; overall health; or active claims cleared).
    - `must_mention_flags`, `must_not_offer_flags`, and `must_mention_subcommands` assert discoverability in `--help` output (`NTPK-CLI-004`), where `must_not_offer_flags` forbids listing a flag as an accepted option without forbidding incidental prose referencing it.
- **Bundle File Assertions:** Expectations under `observable_files` verify canonical `bundle-format/v1` compliance (`NPB1-CONF-001` — tag `55799`, magic `"NPB\0"`, `bundle_version: 1`, Core Deterministic CBOR, strictly ascending 4-tuple stamp order, zero trailing bytes), decoded `prefix`, `operation_count`, operation contents, exclusion of local claims, or exact byte preservation of untouched files on failure.
- **YAML Value Quoting and Timestamps:** Timestamps (`"2026-12-01T09:00:00.000Z"`), version strings (`"0.8.0"`), numeric-looking strings (`"0"`, `"10"`), and empty strings (`""`) are quoted so YAML parsers do not coerce them. Stored instants in `given` and `observable_workspace` use exact RFC 3339 UTC strings; displayed timestamps on `stdout` may use any human-readable format accurately reflecting the stored instant (`NTPK-IO-007`).
- **Implementation-Defined Latitude:** Expectations preserve every deliberate area of latitude in [`SPEC.md`](./SPEC.md), including layout, ANSI/TTY styling, `NO_COLOR` behavior, responsive terminal reflow, boolean symbols, displayed timestamp format, optional interactive TTY read views, implementation-defined rich-content input mechanisms (`content_input` in authoring examples), optional destructive-operation confirmation prompts, exact error and empty-list prose wording, optional zero-count `reasons_not_ready` rows in `query tally`, optional additive build metadata in `version`, and parser edge cases listed in Section 9 of [`SPEC.md`](./SPEC.md).

### Worked Reading: `bundle-merge-dry-run-conflicts-and-anomalies`

Consider [`bundle-merge-dry-run-conflicts-and-anomalies`](./examples/07-bundles-and-version.yaml) from [`07-bundles-and-version.yaml`](./examples/07-bundles-and-version.yaml), which illustrates `NTPK-BUNDLE-001`, `NTPK-BUNDLE-004`, `NTPK-IO-002`, `NTPK-IO-007`, `NTPK-IO-008`, and `NTPK-OPS-001`:

```yaml
  - id: bundle-merge-dry-run-conflicts-and-anomalies
    summary: "bundle merge --dry-run previews a same-prefix version 1 bundle merge, reports counts, deterministic conflicts, and structural anomalies without mutating workspace state or local claims."
    illustrates:
      - NTPK-BUNDLE-001
      - NTPK-BUNDLE-004
      - NTPK-IO-002
      - NTPK-IO-007
      - NTPK-IO-008
      - NTPK-OPS-001
    given:
      cwd: "/work/repo"
      workspaces:
        - path: "/work/repo/.np"
          prefix: "APP"
          replica_id: "rep-local"
          hlc: [1796115600000, 2]
          operations:
            - op_id: "op-create-a"
              causal_parent: null
              replica_id: "rep-base"
              hlc: [1796112000000, 0]
              wall_time: "2026-12-01T08:00:00.000Z"
              author: "alice"
              ticket_id: "APP-a0001"
              op_type: "ticket_create"
              payload:
                title: "Initial title"
                description: ""
                acceptance_criteria: ""
                priority: "P2"
                state: "open"
                parent: null
            - op_id: "op-create-b"
              causal_parent: null
              replica_id: "rep-base"
              hlc: [1796112001000, 0]
              wall_time: "2026-12-01T08:00:01.000Z"
              author: "alice"
              ticket_id: "APP-b0002"
              op_type: "ticket_create"
              payload:
                title: "Second ticket"
                description: ""
                acceptance_criteria: ""
                priority: "P2"
                state: "open"
                parent: null
            - op_id: "op-local-title"
              causal_parent: "op-create-a"
              replica_id: "rep-local"
              hlc: [1796115600000, 0]
              wall_time: "2026-12-01T09:00:00.000Z"
              author: "alice"
              ticket_id: "APP-a0001"
              op_type: "field_update"
              payload:
                field: "title"
                value: "Local title"
            - op_id: "op-local-parent"
              causal_parent: "op-create-a"
              replica_id: "rep-local"
              hlc: [1796115600000, 1]
              wall_time: "2026-12-01T09:00:00.000Z"
              author: "alice"
              ticket_id: "APP-a0001"
              op_type: "field_update"
              payload:
                field: "parent"
                value: "APP-b0002"
          claims:
            - ticket_id: "APP-a0001"
              author: "agent-local"
              token: "tok-local-secret"
              claimed_at: "2026-12-01T09:05:00.000Z"
      bundles:
        - path: "/work/incoming.npb"
          format: "bundle-format/v1"
          bundle_version: 1
          prefix: "APP"
          operations:
            - op_id: "op-create-a"
              causal_parent: null
              replica_id: "rep-base"
              hlc: [1796112000000, 0]
              wall_time: "2026-12-01T08:00:00.000Z"
              author: "alice"
              ticket_id: "APP-a0001"
              op_type: "ticket_create"
              payload:
                title: "Initial title"
                description: ""
                acceptance_criteria: ""
                priority: "P2"
                state: "open"
                parent: null
            - op_id: "op-create-b"
              causal_parent: null
              replica_id: "rep-base"
              hlc: [1796112001000, 0]
              wall_time: "2026-12-01T08:00:01.000Z"
              author: "alice"
              ticket_id: "APP-b0002"
              op_type: "ticket_create"
              payload:
                title: "Second ticket"
                description: ""
                acceptance_criteria: ""
                priority: "P2"
                state: "open"
                parent: null
            - op_id: "op-remote-title"
              causal_parent: "op-create-a"
              replica_id: "rep-remote"
              hlc: [1796115700000, 0]
              wall_time: "2026-12-01T09:01:40.000Z"
              author: "bob"
              ticket_id: "APP-a0001"
              op_type: "field_update"
              payload:
                field: "title"
                value: "Remote title"
            - op_id: "op-remote-parent"
              causal_parent: "op-create-b"
              replica_id: "rep-remote"
              hlc: [1796115701000, 0]
              wall_time: "2026-12-01T09:01:41.000Z"
              author: "bob"
              ticket_id: "APP-b0002"
              op_type: "field_update"
              payload:
                field: "parent"
                value: "APP-a0001"
      env: {}
    when:
      invocation:
        argv:
          - "nitpicking"
          - "bundle"
          - "merge"
          - "/work/incoming.npb"
          - "--dry-run"
    then:
      exit_status: 0
      stderr_empty: true
      stdout_text:
        non_empty: true
        valid_utf8: true
        must_cover_topics:
          - "clearly indicates dry-run preview mode (no workspace changes committed)"
          - "reports operations_added equal to 2, operations_already_present equal to 2, and operations_local_only equal to 2"
          - "displays wall_time for both op-local-title (2026-12-01T09:00:00.000Z instant) and op-remote-title (2026-12-01T09:01:40.000Z instant) in implementation-defined format"
          - "reports the parent_cycle structural anomaly listing affected tickets APP-a0001 and APP-b0002 in sorted canonical order"
        must_contain_substrings:
          - "APP-a0001"
          - "concurrent_field_write"
          - "title"
          - "op-local-title"
          - "alice"
          - "op-remote-title"
          - "bob"
          - "parent_cycle"
          - "APP-b0002"
        must_not_contain_substrings:
          - "tok-local-secret"
      observable_workspace:
        path: "/work/repo/.np"
        operation_ids: ["op-create-a", "op-create-b", "op-local-title", "op-local-parent"]
        hlc: [1796115600000, 2]
        tickets:
          - id: "APP-a0001"
            title: "Local title"
            parent: "APP-b0002"
            claimed: true
            claim_author: "agent-local"
          - id: "APP-b0002"
            parent: null
    because: "NTPK-BUNDLE-004 invokes core.MergeBundle with dry_run: true, computing the exact MergeReport in memory (2 newly integrated ops, 2 already present, 2 local-only, concurrent_field_write on APP-a0001.title, and post-merge parent_cycle across sorted [APP-a0001, APP-b0002]) and printing it as valid UTF-8 without modifying operations, HLC, materialized state, or active local claims (and omitting tok-local-secret per NTPK-IO-008)."
```

Reading the four parts of this scenario shows how every catalog entry maps to observable CLI behavior:

- **What Is Given:** A workspace at `/work/repo/.np` (prefix `"APP"`) holds two tickets (`"APP-a0001"` and `"APP-b0002"`), a local title edit (`"Local title"`), a local parent link (`APP-a0001 -> APP-b0002`), and an active local claim on `"APP-a0001"` with secret token `"tok-local-secret"`. A canonical version `1` bundle at `/work/incoming.npb` carries the shared base creates plus a concurrent title edit by `"bob"` and a reciprocal parent link (`APP-b0002 -> APP-a0001`).
- **What Happens:** The operator runs a single preview invocation: `nitpicking bundle merge /work/incoming.npb --dry-run`.
- **Why the Expected Outcome Follows:** Under `NTPK-BUNDLE-004`, `--dry-run` validates and decodes the version `1` bundle (`NTPK-BUNDLE-001`), computes the merged state in memory without committing, and exits `0` with empty `stderr`. `stdout` clearly identifies dry-run mode, reports `operations_added: 2`, `operations_already_present: 2`, and `operations_local_only: 2`, surfaces the `concurrent_field_write` conflict on `"APP-a0001"` (`"title"`, showing both `"op-local-title"` by `"alice"` and `"op-remote-title"` by `"bob"` with their stored timestamps), and surfaces the `parent_cycle` structural anomaly listing `["APP-a0001", "APP-b0002"]` in canonical sorted order, while omitting `"tok-local-secret"` (`NTPK-IO-008`). The workspace's durable operations, HLC, materialized title/parent, and active local claim remain completely untouched.
- **What the Example Leaves Unconstrained:** The `stdout_text` predicate does not dictate table borders, column widths, indentation, section headings, ANSI styling, displayed timestamp formatting (`NTPK-IO-007`), or exact wording for counts and dry-run labels. Likewise, an implementor may verify `MergeReport` formatting in a fast unit test against a stubbed report alongside a focused boundary test exercising the real `bundle-format/v1` decoder.
