# Nitpicking CLI (`np`) — Example Catalog

**Version:** 0.8.0 &nbsp;|&nbsp; **Version Date:** 2026-12-08 &nbsp;|&nbsp; **Status:** Draft

**Governing Specification:** [Nitpicking CLI (`np`) — Behavioral Specification](./SPEC.md) (`specs/np/SPEC.md`), version 0.8.0, dated 2026-12-08


## Purpose and Authority

> [!IMPORTANT]
> **This example catalog is normative but not comprehensive.** Every example shows how the specification requires the implementation to behave in that scenario; behavior that differs does not conform. Some requirements have no example here, and the specification owner may hold back further examples to assess conformance later. Passing every example does not mean your implementation is complete. Build against the full specification, and use these examples to confirm your understanding of it.

This catalog is normative but not comprehensive, and it is not a conformance test suite: it does not define when an implementation is complete, and it is not input for an automated test harness. Its scenarios serve two purposes: they pin down gray areas where the specification's prose admits more than one reasonable reading, and they cover enough of the contract's central behavior — command grammar, prefix-aware discovery, `stdin`/`stdout`/`stderr` JSON contracts, exit-code precedence, CQRS receipts, claim gating, query filters, diagnostics, and workspace-free utilities — that passing handcrafted tests derived from every example gives a baseline of confidence in the illustrated behavior. The governing specification — [Nitpicking CLI (`np`) — Behavioral Specification](./SPEC.md), version 0.8.0, dated 2026-12-08 — defines the complete conformance contract, including requirements that have no example in this catalog.

Every scenario in this catalog is a direct application entailed by the cited requirements in [`SPEC.md`](./SPEC.md). Clarifying scenarios — those resolving prose that permits multiple reasonable readings through an owner-confirmed interpretation — carry a top-level `clarification` block naming the ambiguity and stating the owner's binding reading.

If any published example appears to contradict [`SPEC.md`](./SPEC.md), treat the disagreement as a specification-package defect and report it to the specification owner — by opening an issue in this repository citing the example's stable `id` and the conflicting `NP-*` requirement identifiers — rather than resolving the conflict locally by choosing either reading.

Tests derived from this catalog provide an additional behavioral check. They supplement — and never replace — the unit, collaboration, boundary, and component blackbox tests an implementation should maintain independently of these examples.


## Intended Implementor Workflow

Build your implementation against [`SPEC.md`](./SPEC.md), and use this catalog to verify your reading of the contract and identify valuable handcrafted tests. Normative status binds the observable behavior of the implementation, not the structure or layer of your tests: an implementation must behave as every example specifies, while you remain free to verify each behavior at whichever test level fits best or to rely on existing test coverage.

1.  Read an example alongside every `NP-*` requirement listed in its `illustrates` field.
2.  Decide whether adding or updating an automated test is worthwhile by weighing existing coverage, behavioral risk, setup cost, execution speed, and long-term maintenance. A scenario may warrant one test, several focused tests, manual verification, or no new test when existing suites already cover the behavior.
3.  Choose the most suitable test level — unit, collaboration, boundary, or blackbox component — for the behavior in question. Although every example is framed in blackbox CLI terms (argument vector, environment, standard streams, exit status, and observable workspace state), you do not need to spawn a compiled binary for every scenario. Prefer fast, focused unit and collaboration tests using hand-written fakes or stubs (avoiding mocks) for flag parsing, command dispatch, `stdin` JSON decoding, closed-schema JSON encoding, and error-to-exit-code mapping, and reserve boundary or blackbox CLI invocations for TTY detection, open-pipe `stdin` handling, real filesystem workspace discovery, broken `stdout` pipes, and multi-process locking.
4.  Handcraft your tests in strict Given / When / Then structure with a single execution phase per test, keeping fixtures and assertions under the implementation's control and referencing the example's stable `id` (and the relevant `NP-*` identifiers) in a test name or comment where traceability is helpful.


## Ownership and Independence

The specification owner maintains this catalog independently of implementation test suites, and its file layout, YAML structure, and wording are not a runtime interface.

- Implementors MUST NOT treat documents containing examples as input to a generic automated test harness.
- Implementors SHOULD NOT create tooling to generate automated test code from these examples.
- The specification owner may change the examples' representation language, YAML keys, file organization, and presentation at any time while preserving intellectual traceability through stable example IDs that are never reused.
- Implementation test suites should continue to pass across pure representation changes in this catalog. A change in specified behavior may require updating implementation tests; reorganizing or reformatting these example files should not.

YAML is used here because structured notation makes argument vectors, environment variables, `stdin` payloads, parsed JSON outputs, and workspace preconditions concise and unambiguous for human readers; it does not establish an execution interface. Checking YAML syntax, stable IDs, and requirement links while authoring the catalog is an authoring check, not an implementation test harness.


## How to Read This Catalog

Every example in this catalog is completely self-contained. Each scenario defines its working directory, environment variables, filesystem or workspace state, `stdin` condition, and invocation arguments locally inside its own `given` and `when` blocks. There is no global setup, no shared fixture file, no inherited scenario default, no cross-example YAML anchor, and no dependency on state left behind by an earlier example. Common conventions explained in this guide govern how to interpret the notation; they never inject hidden setup.

### Catalog Map

The catalog is organized into eight topic files under [`examples/`](./examples/), each carrying the same catalog and governing-specification metadata header so any file remains identifiable if read on its own.

| File | Scope | Primary `NP-*` Categories |
| --- | --- | --- |
| [`01-cli-invocation-and-discovery.yaml`](./examples/01-cli-invocation-and-discovery.yaml) | Bare `np` orientation (including the recommended getting-started quick-start section), `--help` and group help, positional/all-flags grammar, shared flags and `NP_*` precedence, `--author` rules, prefix-aware workspace discovery, `--claim-token` scoping, boolean/repeatable/dash-leading flags, and excluded administrative commands. | `NP-CLI` |
| [`02-io-errors-and-safety.yaml`](./examples/02-io-errors-and-safety.yaml) | Non-interactive `stdin` TTY and empty checks, JSON object validation, invalid UTF-8 rejection, open-pipe ignoring, `labels` input validation, verbatim Unicode preservation, cross-exit-code error precedence, post-commit `stdout` write failure, and concurrent claim races. | `NP-IO`, `NP-OPS` |
| [`03-tickets-and-history.yaml`](./examples/03-tickets-and-history.yaml) | `ticket create` (defaults, `--claim` with `created_at`, `state: "closed"` rejection, `parent` prefix discovery), `ticket show` (20-field closed schema, default comment summaries vs. `--include-comments`, and token omission), `ticket update` (partial patches, `null` clearing, claimed edits, idempotent no-ops), `ticket history`, and `ticket progress`. | `NP-TICKET`, `NP-IO` |
| [`04-state-transitions.yaml`](./examples/04-state-transitions.yaml) | `state close` (`closing_reason`, auto-release vs. `--retain-claim`, `--cascade` with `--on-claimed fail` and `skip`), unclaimed `--retain-claim`/`--claim-token` precedence, `state defer`, and `state undefer` single-ticket vs. label batch modes. | `NP-STATE`, `NP-CLI`, `NP-IO` |
| [`05-claims-and-ready.yaml`](./examples/05-claims-and-ready.yaml) | `np ready` default ordering and `--label` AND filtering, `claim acquire` minimal receipt and `--label` guardrails, `claim next` atomic pickup and exit `6` (`no_ready_ticket`) vs. exit `3` (`not_found`), and `claim release` without `--author` and with opaque empty `--claim-token`. | `NP-READY`, `NP-CLAIM`, `NP-IO` |
| [`06-queries-and-views.yaml`](./examples/06-queries-and-views.yaml) | `query list` composable filters, `--parent` filter vs. `--root` exclusion of dangling parents, mutually exclusive flags, `--created-by` independence, `query blocked`, `query closable` (including claimed open parents), `query search`, and `query tally`. | `NP-QUERY`, `NP-CLI`, `NP-IO` |
| [`07-relationships-labels-comments.yaml`](./examples/07-relationships-labels-comments.yaml) | `rel add`/`remove` (idempotency and claimed tickets), `rel summary`, `rel graph`, `rel tree` (compact siblings and cycle termination), `label set`/`remove`/`propagate`/`list`, `comment add`, `comment show` (Crockford normalization, prefix discovery, deleted/missing/invalid errors), and `comment search` resource-scope errors. | `NP-REL`, `NP-LABEL`, `NP-COMMENT` |
| [`08-workspace-and-utilities.yaml`](./examples/08-workspace-and-utilities.yaml) | `workspace info`, `workspace doctor` (exit `0` on findings, `--reference-time` offset/flooring, corrupted `.np` diagnosis, skipped-workspace root fallback, explicit prefix mismatch), `workspace fix` (`--dry-run`, claim preservation, allowlist enforcement), `np author`, and `np version`. | `NP-WS`, `NP-UTIL`, `NP-CLI` |

Some requirements in [`SPEC.md`](./SPEC.md) — such as naming conventions checked statically across the entire CLI (`NP-CLI-009`), crash and `SIGINT`/`SIGTERM` mid-write interruption atomicity (`NP-OPS-003`), absence of background daemons, network sockets, and version-control hooks (`NP-OPS-004`), and large-sample statistical randomness thresholds for unseeded `np author` (`NP-UTIL-001` item 2) — are intentionally left without dedicated catalog entries because witnessing them reliably requires static inspection, fault injection, or statistical sampling rather than single-invocation examples; they remain binding parts of the specification.

### Structure of an Example

Every example follows strict Given / When / Then structure with a single execution phase so each scenario validates one cohesive behavior without chaining follow-up commands after assertions.

- **`id`:** A unique, stable kebab-case identifier scoped to the catalog. IDs remain unchanged across reorganizations or reformatting, and retired IDs are never reused. When an obsolete ID must remain visible to prevent reuse, only a `Retired` tombstone appears, with no prior content, reason, or successor mapping.
- **`summary`:** A single-sentence description of the scenario.
- **`illustrates`:** The `NP-*` requirement identifiers from [`SPEC.md`](./SPEC.md) that the scenario puts into action. Listing an identifier traces the scenario to that requirement without claiming exhaustive coverage of it.
- **`given`:** All preconditions needed before the invocation runs — working directory (`cwd`), environment variables (`env`), pre-existing `.np/` workspaces (prepared externally via `core`) or filesystem entries, `stdin` contents or terminal/pipe state, and any standing I/O condition such as `stdout_condition`. `given` establishes state only and is not the behavior under test.
- **`when`:** The single CLI invocation (`invocation` with an exact `argv` array). Concurrency, repeatability, and end-to-end round-trip scenarios express their single cohesive behavior as `concurrent_invocations`, `repeat_invocations`, or `sequential_invocations` with no assertions interleaved between calls.
- **`then`:** Observable expectations only, evaluated after `when` finishes — process exit code (`exit_status` or `all_exit_status`), `stdout` and `stderr` stream assertions (`stdout_json`, `stderr_json`, `stdout_text`, `stdout_empty`, `stderr_empty`), and independent post-state workspace observations (`observable_workspace`) describing what subsequent `core` inspections observe without chaining another `np` invocation inside `then`.
- **`because`:** Concise derivation explaining non-obvious outcomes such as cross-exit-code error precedence, prefix-aware upward discovery, claim-gating rules, or RFC 3339 millisecond flooring.
- **`observation_note`:** Present only on scenarios whose external observation carries notable setup or execution cost — such as broken `stdout` pipes or multi-process claim races — so implementors can choose an appropriate boundary or blackbox verification strategy.

### Notation, Types, and Comparison Rules

- **Argument Vectors and Portable Paths:** Invocations specify `argv` as an explicit array of strings so shell quoting never obscures flags, empty strings (`""`), whitespace-only values, or dash-leading values (`--seed=-x`). Paths such as `/work/repo` and `/work/repo/.np` are portable abstract paths rather than host-specific OS locations.
- **Parsed JSON Comparison:** `stdout_json` and `stderr_json` compare **parsed RFC 8259 JSON values** — JSON types, exact decoded Unicode strings, array element order, and closed vs. extensible object key sets — never raw byte formatting, insignificant whitespace, single-line vs. multi-line layout, RFC 8259 escape style, or JSON object key order (`NP-IO-004`, `NP-IO-005`).
- **Closed vs. Extensible Object Expectations:** Because JSON objects defined by [`SPEC.md`](./SPEC.md) are closed unless a requirement explicitly allows additive keys, expectations distinguish exact schemas from extensible or partial assertions:
    - `exact_object` and `exact_array` require the exact closed field set and exact ordered elements shown (with JSON object key order still unconstrained).
    - `exact_keys` paired with `field_constraints` asserts an exact closed key set when field values are generated dynamically (such as `ticket_id`, `claim_token`, `comment_id`, `created_at`, and `claimed_at`).
    - `required_fields_with_extra_allowed` (for `np version`, `NP-UTIL-002`) asserts required keys while permitting additional non-conflicting metadata fields.
    - `subset_object`, `includes_items`, `excludes_ticket_ids`, and `findings_match_ordered_subset` assert required entries without forbidding fields or extension findings that the contract permits or requires elsewhere.
- **Errors, Streams, and Prose Latitude:** Failure expectations under `stderr_json` assert `category`, `exit_code`, non-empty `title` and `detail` (plus non-empty `hint` where `NP-IO-002` requires one), required `context` keys (allowing optional additive keys per `NP-IO-005`), and token omission (`must_not_contain_substring` / `must_not_contain_substrings`). Exact wording and layout of `--help` text, bare command-group help, and error prose are intentionally unconstrained; bare `np` Markdown orientation remains bound by its normative content and syntax-example requirements in `NP-CLI-001` (while its recommended getting-started quick-start section carries `SHOULD` strength with implementation-defined heading, phrasing, and layout).
- **YAML Value Quoting and `null` Semantics:** Timestamps (`"2026-12-01T09:00:00.000Z"`), version strings (`"0.8.0"`), numeric-looking strings (`"0"`, `"10"`), and empty strings (`""`) are quoted so YAML parsers do not coerce them. Inside `stdin.utf8` payloads for `ticket create` and `ticket update`, an omitted key leaves the default or existing field untouched, whereas explicit JSON `null` clears optional nullable fields (`description`, `acceptance_criteria`, `parent`) and is rejected on non-nullable fields (`title`, `priority`).
- **Implementation-Defined Latitude:** Expectations preserve every deliberate area of latitude in [`SPEC.md`](./SPEC.md), including implementation-defined search result order (`NP-QUERY-004`, `NP-COMMENT-002`), additive build metadata on `np version` (`NP-UTIL-002`), additive `error.context` keys (`NP-IO-005`), extension findings on `workspace doctor` (constrained only to `fixable: false` when outside `NP-WS-005`'s allowlist), and stack-driven CLI parser and JSON serialization differences described in Section 5 and Section 9 of [`SPEC.md`](./SPEC.md).

### Worked Reading: `state-close-cascade-fail-on-claimed-atomic-with-context`

Consider [`state-close-cascade-fail-on-claimed-atomic-with-context`](./examples/04-state-transitions.yaml) from [`04-state-transitions.yaml`](./examples/04-state-transitions.yaml), which illustrates `NP-STATE-001`, `NP-STATE-002`, `NP-IO-005`, and `NP-OPS-001`:

```yaml
  - id: state-close-cascade-fail-on-claimed-atomic-with-context
    summary: "Cascading close with default --on-claimed fail aborts atomically on a claimed same-state descendant, emitting sorted context.ticket_ids and exit 4."
    illustrates:
      - NP-STATE-001
      - NP-STATE-002
      - NP-IO-005
      - NP-OPS-001
    given:
      cwd: "/work/repo"
      workspaces:
        - path: "/work/repo/.np"
          prefix: "APP"
          tickets:
            - id: "APP-p0001"
              title: "Open parent"
              state: "open"
              priority: "P2"
              author: "alice"
              parent: null
              created_at: "2026-12-01T08:00:00.000Z"
              claim: null
            - id: "APP-c0002"
              title: "Claimed open child Z"
              state: "open"
              priority: "P2"
              author: "alice"
              parent: "APP-p0001"
              created_at: "2026-12-01T08:05:00.000Z"
              claim:
                author: "agent-2"
                token: "tok-c2"
                claimed_at: "2026-12-01T08:06:00.000Z"
            - id: "APP-c0001"
              title: "Claimed open child A"
              state: "open"
              priority: "P2"
              author: "alice"
              parent: "APP-p0001"
              created_at: "2026-12-01T08:07:00.000Z"
              claim:
                author: "agent-3"
                token: "tok-c1"
                claimed_at: "2026-12-01T08:08:00.000Z"
            - id: "APP-c0003"
              title: "Unclaimed open child"
              state: "open"
              priority: "P2"
              author: "alice"
              parent: "APP-p0001"
              created_at: "2026-12-01T08:09:00.000Z"
              claim: null
      env:
        NP_AUTHOR: "agent-1"
      stdin:
        utf8: '{"closing_reason":"Cancelling parent scope."}'
    when:
      invocation:
        argv:
          - "np"
          - "state"
          - "close"
          - "APP-p0001"
          - "--cascade"
    then:
      exit_status: 4
      stdout_empty: true
      stderr_json:
        category: "claim_conflict"
        title:
          non_empty_string: true
        detail:
          non_empty_string: true
        exit_code: 4
        context:
          subset_object:
            ticket_ids: ["APP-c0001", "APP-c0002"]
        must_not_contain_substrings: ["tok-c1", "tok-c2"]
      observable_workspace:
        tickets:
          - id: "APP-p0001"
            state: "open"
          - id: "APP-c0001"
            state: "open"
          - id: "APP-c0002"
            state: "open"
          - id: "APP-c0003"
            state: "open"
    because: "Under NP-STATE-002 item 2, --cascade defaults --on-claimed to fail (core fail_on_claimed), which rejects the cascade with claim_conflict (exit 4), populates sorted context.ticket_ids per NP-IO-005, and leaves all tickets unchanged per NP-OPS-001."
```

Reading the four parts of this scenario shows how every catalog entry maps to observable CLI behavior:

- **What Is Given:** A workspace at `/work/repo/.np` with prefix `"APP"` contains an unclaimed `open` parent (`"APP-p0001"`) and three `open` children: two claimed (`"APP-c0002"` and `"APP-c0001"`, created in reverse ID order) and one unclaimed (`"APP-c0003"`). Caller identity `"agent-1"` is supplied via `NP_AUTHOR`, and a valid `closing_reason` JSON object is fed on `stdin`.
- **What Happens:** The caller runs a single invocation, `np state close APP-p0001 --cascade`, without passing `--on-claimed`.
- **Why the Expected Outcome Follows:** Under `NP-STATE-002` item 2, `--cascade` defaults `--on-claimed` to `fail` (`core` `fail_on_claimed`). Because two same-state descendants hold active claims, the command aborts with `category: "claim_conflict"` and exit status `4`, writes nothing to `stdout`, and populates `context.ticket_ids` in sorted ascending canonical order (`["APP-c0001", "APP-c0002"]`) per `NP-IO-005` while omitting both secret claim tokens (`NP-IO-013`). Under `NP-OPS-001`, neither the unclaimed parent (`"APP-p0001"`) nor the unclaimed child (`"APP-c0003"`) is closed.
- **What the Example Leaves Unconstrained:** The `stderr_json` assertion does not prescribe exact prose for `title` or `detail`, does not prescribe whether optional `hint` is present, permits additional non-conflicting keys inside `context` (via `subset_object`), and does not constrain JSON whitespace, escaping, or object key order. Likewise, an implementor may verify the cascade rejection and error-context mapping in a fast collaboration test against a fake or in-memory `core` alongside a thin CLI boundary test for `stderr` and exit status `4`.
