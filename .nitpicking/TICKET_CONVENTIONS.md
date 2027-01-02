# Ticket Conventions

Conventions for authoring, labeling, and organizing Nitpicking tickets in this repository. These conventions are designed to keep tickets durable as the codebase evolves and to make queues cleanly filterable for both autonomous coding agents and human-led sessions.


## Author Identity

When an agent supplies its own acting caller identity to Nitpicking (`nit` or `nitpicking`) via `--author` or `NP_AUTHOR` on mutating or claim-acquiring commands (`NP-FLAGS-002`), use a single, stable per-session identifier so every ticket update from a session can be traced back to that session without putting model or machine details into author names. The model, effort level, and harness are recorded as labels instead (see [Work Labels](#work-labels)); machine details are recorded nowhere. Resolve the author name in the following order:

1.  **Assigned Session Name:** If the session was expressly assigned a non-sensitive name (for example, a user-chosen session name in a harness that supports explicit session naming), use that session name. Normalize it only as needed to satisfy `NPB1-TYPE-007` (1–64 Unicode scalar values, no whitespace, and at least one letter or digit — for instance, replacing spaces with hyphens).
2.  **Generated Session Identifier (`nit author`):** If no session name was expressly assigned, run `nit author` once at the start of the session (without a static `--seed`, so each session receives a distinct opaque handle such as `brisk-heron-6cee3ef7`) and reuse that exact identifier for the entire session. Do not regenerate it mid-session, and do not embed model names, model codenames, harness versions, OS usernames, or hostnames in `--author`.

This convention applies only to the agent's own acting identity (`--author` / `NP_AUTHOR`). It does not apply to commands that search or filter by another author (such as `query list --created-by`, `comment search --comment-author`, or inspecting another author's claims or history).


## Ticket Descriptions

Write descriptions around the **"why"** and the **"what"**, not the **"how"**. Code layout, internal APIs, and even architectural boundaries often change between the time a ticket is filed and the time someone picks it up; step-by-step instructions for modifying specific code go stale quickly and can steer an implementor toward an outdated design.

- **Explain the "why":** State the problem, user or agent impact, invariant at risk, or goal motivating the change. Cite relevant requirement IDs (such as `NP-NIT-011` or `NPB1-REDUCE-009`) when a specification contract governs the behavior.
- **Define the "what":** Describe the desired externally observable behavior, boundary conditions, and explicit out-of-scope boundaries so the ticket does not silently expand during implementation.
- **Separate recommendations from requirements:** When you know of key files, existing patterns, algorithms, edge cases, or design trade-offs that an implementor would benefit from considering, include them in a clearly labeled **Recommendations** (or **Recommendations (Non-Binding)**) section so the implementor can verify whether they still apply before acting on them.
- **Mark exploratory placeholders clearly:** When a ticket exists to hold a future design conversation rather than immediate implementation, say so explicitly, state the expected output of the conversation (for example, updating `docs/DESIGN.md` or creating an implementation ticket tree), and create it in the `deferred` state.
- **Keep ticket text public-safe:** Because durable ticket history is periodically exported into `.nitpicking/NP.npb`, use repository-relative paths (such as `.worktrees/<id>`) and avoid pasting absolute local filesystem paths, OS usernames, signing-tool details, secrets, or internal conversation UUIDs into descriptions, acceptance criteria, or comments.


## Acceptance Criteria

Write acceptance criteria so a reviewer — human or agent — can verify completion from observable outcomes without inspecting an internal diff against a checklist of file edits.

- **Focus on outcomes, not file lists:** Specify what must be true when the ticket is done rather than enumerating files to create or functions to edit.
- **Prefer a black-box, behavioral perspective:** Phrase criteria in terms of CLI inputs and outputs, exit codes, error categories, state transitions, invariants, and automated test coverage wherever possible.
- **Keep criteria falsifiable:** Each bullet should clearly pass or fail; avoid vague goals such as "clean up the code" or "improve error handling".
- **Omit criteria on premature placeholders:** Deferred design or conversation tickets do not need acceptance criteria until a concrete deliverable has been agreed upon.


## Labeling Policy

Tickets are classified with `key:value` labels (`NP-TYPES-014`). Every label taxonomy below is intentionally **open-ended**, except where a section says its values are fixed: the listed values are canonical defaults, not closed enumerations. Before inventing a new value, check `nit label list` to avoid accidental synonyms or typos; if no existing value fits an unforeseen situation, introduce a clear lowercase value.

Every ticket should carry **at least** `type`, `worker`, `artifact` (except parent or `delivery:decomposition` tickets whose children span multiple artifacts), and — when CLI-facing — `cli`. Every leaf ticket also carries `tshirt-size` and `complexity`. Add further labels whenever they help slice or triage the backlog. Remember that user-authored label keys must not begin with `np-`.

### Required Label: `type:<value>`

Classifies the nature of the work using the common Conventional Commits types.

| Value | When to Use |
| :--- | :--- |
| `feat` | New user-facing or agent-facing capability, command, flag, or design placeholder for a new feature. |
| `fix` | Defect repair where current behavior violates a specification, design invariant, or user expectation. |
| `test` | Adding, strengthening, or fixing automated tests (unit, collaboration, boundary, or black-box) without changing production behavior. |
| `docs` | Specification clarifications, example catalogs, design guides (`docs/DESIGN.md`, `docs/NITPICKING_UI_DESIGN.html`), `README.md`, or `AGENTS.md`. |
| `refactor` | Internal restructuring that preserves observable behavior. |
| `perf` | Latency, throughput, memory, or startup-time improvements. |
| `build` | Build system, `Makefile`, `mise.toml`, Go module dependencies, or packaging changes. |
| `ci` | Continuous integration pipelines, release automation, and quality gates. |
| `chore` | Routine maintenance that does not fit a narrower category. |
| `style` | Formatting, linting compliance, or purely mechanical cleanup with no semantic change. |

### Required Label: `artifact:<value>`

Classifies the primary artifact kind the ticket changes. This keeps labels single-valued and cleanly aligned with Specification-Driven Development instead of trying to list every internal package or directory touched. Omit `artifact` on parent or `delivery:decomposition` tickets whose children span multiple artifact kinds.

| Value | Typical Scope in This Repository |
| :--- | :--- |
| `spec` | Normative contracts and example catalogs under `specs/` (`specs/cli/`, `specs/bundle-format/`, `specs/examples/`). |
| `design` | Non-normative design docs (`docs/DESIGN.md`, `docs/NITPICKING_UI_DESIGN.html`) and design decision placeholders. |
| `code` | Application implementation, automated tests, and build, CI, or release configuration (`cmd/`, `internal/`, `tests/`, `Makefile`, `mise.toml`, `.github/`). |
| `proof` | Formal verification workspace, Lean 4 proofs, verification runners, and differential oracles (`formal/`). |
| `docs` | General repository documentation and workflow guides (`README.md`, `AGENTS.md`, `formal/README.md`). |

When a single ticket genuinely spans multiple artifact kinds (for example, a spec change with cascading code updates), prefer splitting it into child tickets under a parent with `delivery:decomposition` so each leaf ticket carries one crisp `artifact` value.

### Conditional Label: `cli:<nit|nitpicking|both>`

Include `cli` whenever a ticket affects CLI-facing behavior, flags, output, diagnostics, errors, or CLI documentation. Omit `cli` for purely internal, storage-only, bundle-wire-only, or build/tooling tickets with no CLI surface.

| Value | When to Use |
| :--- | :--- |
| `nit` | Affects only the agent-safe JSON CLI (`nit`). |
| `nitpicking` | Affects only the human-centric CLI (`nitpicking`). |
| `both` | Affects shared CLI behavior, shared flags/errors, or both executables. |

### Required Label: `worker:<agent|pair|human>`

Indicates who can work the ticket so autonomous agents and humans can filter `ready` and `claim next` cleanly. Because Nitpicking label filters support exact `key:value`, key-presence `key:*`, and AND semantics without `NOT` or `OR` (`NP-TYPES-012`), agents filter positively on `worker:agent` — leaving unlabeled tickets safely excluded from unattended pickup.

| Value | Litmus Test | Typical Examples |
| :--- | :--- | :--- |
| `agent` | Clear requirements, objective verification (tests, linters, spec rules), and no open design or taste calls; safe for unattended execution. | Scoped bug fixes, test coverage additions, mechanical doc or ID updates, well-specified feature tickets. |
| `pair` | Human steers judgment, spec ambiguity, trade-offs, or visual taste while an agent actively helps research, draft, prototype, or decompose follow-on tickets. | Design placeholders, resolving conflicting readings of a normative spec, interactive TUI polish. |
| `human` | Agent cannot or should not perform the core action — external side effects, credentials, account administration, or manual off-sandbox verification. | Cutting and signing releases, GitHub or Homebrew settings, rotating secrets, manual testing on external environments. |

Common queue queries:

```shell
# Unattended autonomous agent queue
nit ready --label worker:agent
nit claim next --label worker:agent --author "$AUTHOR"

# Collaborative human + agent queue
nit ready --label worker:pair

# Strictly human-only queue
nit ready --label worker:human
```

### Required Estimate Labels

Every leaf ticket carries two estimates, set when the ticket is filed. Unlike the other taxonomies, these two have fixed values, because tools read them; use the exact lowercase spellings below.

| Label | Values | Estimates |
| :--- | :--- | :--- |
| `tshirt-size` | `xs`, `s`, `m`, `l`, `xl` | The amount of work, relative to other tickets. |
| `complexity` | `trivial`, `low`, `medium`, `high` | How hard the work is to get right. |

The two labels are independent. A mechanical rename across 200 files is `xl` and `trivial`; a one-line fix to merge ordering is `xs` and `high`.

| Complexity | Litmus Test |
| :--- | :--- |
| `trivial` | Mechanical. The ticket says exactly what to change, and no design decision remains. |
| `low` | A well-understood change in one place that follows an existing pattern. |
| `medium` | Needs an understanding of the surrounding code, a choice among known options, or care with edge cases. |
| `high` | Cross-cutting or subtle: invariants, concurrency, merge semantics, or security. The approach is unclear, or a wrong answer would look plausible. |

- **Estimate the ticket's own work:** On a `delivery:decomposition` ticket, estimate the work of decomposing it, not the work of its future children. A parent ticket that only groups its children carries neither label.
- **Split oversized work:** If a ticket is larger than `xl`, break it into child tickets.
- **Estimate before the work starts:** Once work has started, leave the estimates as they are, so that they can be compared with how the work went. If an estimate proves wrong, say so in a comment.
- **Match work to a model:** `complexity` lets a queue be filtered for the model and reasoning level a ticket needs, and both labels feed scheduling and forecasting.

```shell
# Ready tickets that need the most capable model
nit ready --label worker:agent --label complexity:high

# Small, mechanical tickets
nit ready --label worker:agent --label complexity:trivial --label tshirt-size:xs
```

### Optional Label: `delivery:decomposition`

Marks a ticket whose durable intent is to be delivered by decomposing it into child tickets rather than implementing it directly. Because `delivery:decomposition` states **intent** rather than mutable **state**, leave the label on the ticket for its whole life instead of removing or toggling it once children exist.

- **Finding Unscoped Decomposition Tickets:** Use leaf-only readiness (`nit ready --label delivery:decomposition`, and optionally `--label worker:agent` or `--label worker:pair`), which surfaces open `delivery:decomposition` tickets that have no child tickets yet and hides them automatically once children are created.
- **No `task`/`epic` Core Assumption:** Nitpicking omits built-in `epic` roles from its core model so teams can express this intent with an ordinary label without reintroducing `epic` terminology.
- **Park before scoping when blocked or undecided:** If the direction is not ready to break down yet, keep the ticket `deferred` until it is ready for decomposition.
- **Keep child labels crisp:** Each child ticket carries its own `type`, `artifact`, `worker`, `tshirt-size`, `complexity`, and (when CLI-facing) `cli` labels so leaf roll-ups stay accurate. Do not copy `delivery:decomposition` onto implementation children unless a child itself is intended to be further decomposed.
- **Propagate `initiative` and `root` labels:** Whenever decomposing a ticket into child tickets, propagate any `initiative` and/or `root` label present on the parent down to its descendants using `nit label propagate initiative --ticket <parent_id>` and `nit label propagate root --ticket <parent_id>` so deep descendants remain discoverable by cluster and ready-queue filters.

_(Pair `delivery:decomposition` with `worker:pair` when scoping needs human judgment, or `worker:agent` when the breakdown is clear enough for an agent to create the child tickets and dependency links.)_

### Optional Cluster Labels: `initiative:<slug>` and `root:<ticket_id>`

Because `--parent <ticket_id>` matches only direct children (`NP-CMD-QUERY-001`), multi-ticket trees use `initiative:<slug>` (a lowercase slug naming the effort, such as `initiative:workspace-storage`) and/or `root:<ticket_id>` (the canonical uppercase-prefix `TicketID` of the top-level root ticket, bearing in mind that `LabelValue` filtering is case-sensitive per `NP-TYPES-011`) across the root ticket and every descendant:

- **Whole-Cluster & Deep-Queue Queries:** Use `--label initiative:<slug>` or `--label root:<ticket_id>` with `query list` to inspect the entire cluster across states, or with `ready` and `claim next` to select the next ready leaf descendant at any depth up to five levels.
- **Propagation on Further Decomposition:** Whenever any ticket carrying `initiative:<slug>` and/or `root:<ticket_id>` is decomposed into child tickets, propagate those labels to the new children (`nit label propagate initiative --ticket <id>` and/or `nit label propagate root --ticket <id>`). Keep `root:<ticket_id>` pointing to the top-level cluster root rather than overwriting it with an intermediate parent's ID.


### Work Labels

An agent records its progress on a ticket, and its own configuration, in four labels. [`WORKFLOW.md`](./WORKFLOW.md) says when to set each one.

| Label | Values | Records |
| :--- | :--- | :--- |
| `work` | `started`, `paused`, `finished` (fixed) | Where the work stands. |
| `agent-model` | The model's exact identifier, such as `claude-fable-5-2` | Which model did the work. |
| `agent-effort` | The harness's reasoning or effort setting in lowercase, such as `high` | How much reasoning the model was set to use. |
| `agent-harness` | `claude-code`, `codex`, `antigravity` | Which harness ran the model. |

- **`work:started`:** Set when you begin or resume work on a ticket. If the ticket already carries `work:started`, set `work:paused` first and then `work:started`; setting a label to the value it already has records nothing, so the resumption would otherwise leave no trace.
- **`work:paused`:** Set when you stop work on a ticket without finishing it.
- **`work:finished`:** Set when the implementation is complete and verified, before review. It stays in place through review, fixes, and integration.
- **Set the `agent-*` labels with every `work:started`:** Replace whatever values an earlier session left. The ticket's history keeps the earlier values, so each stretch of work stays attributed to the agent that did it.
- **Put no timestamps in values:** Nitpicking stamps every label change; `nit ticket history <ticket_id>` shows when each one happened.
- **Use one spelling per value:** Label values are case-sensitive (`NP-TYPES-011`), so write the model identifier exactly as its provider publishes it. If you cannot determine a value, use `unknown`; do not guess.
- **Record nothing about the machine:** These labels name the model, its effort setting, and the harness, and nothing else. Never put an OS username, hostname, local path, or harness version in a label value.

```shell
# Tickets in progress
nit query list --label work:started

# Work that was started and then abandoned without a pause
nit query list --label work:started --unclaimed
```


## Dependencies & Sequencing

Before finalizing a new ticket, review the existing open tickets (`nit query list` or `nit ready`) in both directions to see whether ordering matters:

1.  **Upstream Blockers:** Check whether implementing an existing ticket first would simplify, clarify, or avoid rework on the new ticket. If so, mark the existing ticket as blocking the new ticket.
2.  **Downstream Beneficiaries:** Check whether implementing the new ticket first would simplify or unblock an existing open ticket. If so, mark the new ticket as blocking that existing ticket.

Use blocking relationships (`rel add --source <blocker> --type blocks --target <blocked>`) deliberately, because an unresolved blocker removes the blocked ticket from `ready` and `claim next`. When two tickets touch the same subsystem or share context without requiring a strict execution order, link them with an informational relationship (`rel add --source <a> --type related_to --target <b>`) instead.


## Backlog Hygiene

- **Use `deferred` for parked ideas:** Keep exploratory placeholders, low-urgency spikes, and intentionally postponed work in `deferred` so `ready` stays focused on actionable queues.
- **Respect leaf-only readiness:** When a ticket is too broad to implement in one pass, break it into focused child tickets; the parent ticket automatically stays out of `ready` until all children are closed. For tickets created specifically to be broken down later, add `delivery:decomposition` (see above).
- **Check existing labels before adding new ones:** Run `nit label list` periodically to keep ad hoc keys and values consistent across the backlog.
