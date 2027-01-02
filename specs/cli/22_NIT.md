# 22. `nit` Interface

These requirements define the machine-oriented JSON contract and non-destructive trust boundary specific to `nit`.

**NP-NIT-001:** Invoking `nit` with zero arguments and zero flags (bare `nit`) MUST write plain-Markdown agent orientation to `stdout`, write nothing to `stderr`, and exit with code `0` without requiring an existing `.np/` workspace and while ignoring `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` without domain validation. The orientation text MUST include:

1.  A brief summary of the local-first `ticket` model, three user-visible states (`open`, `deferred`, `closed`), leaf-only readiness (`ready` and `reasons_not_ready`), and local claims — explicitly noting that:
    - closing with an explanation is used instead of deletion because `nit` does not delete tickets;
    - lost `claim_token` values cannot be recovered or broken via `nit`, so callers must reliably capture `stdout` and persist issued tokens (a stuck claim requires human-operator intervention);
    - `nit claim next` exits with code `6` (`no_ready_ticket`) when the ready queue is empty — distinct from exit `3` (`not_found`) for a missing workspace — so polling agents treat exit `6` as idle rather than a fatal error.
2.  The invocation style (positional arguments and named flags) and the JSON-only `stdin` and `stdout` convention, including how to supply JSON payloads on `stdin` for commands that read `stdin`.
3.  The shared flags and environment variables (`--workspace` / `NP_WORKSPACE`, `--prefix` / `NP_PREFIX`, `--author` / `NP_AUTHOR`).
4.  The 11 top-level command entries (`ready`, `ticket`, `state`, `claim`, `query`, `rel`, `label`, `comment`, `workspace`, `author`, `version`) and instructions to inspect `nit --help` and `nit <group> <subcommand> --help` for full syntax and flags.

The bare `nit` orientation text SHOULD additionally include a getting-started quick-start section highlighting `query list`, `ready`, `ticket show`, `ticket create`, `comment add`, and `state close` / `defer` / `undefer` while staying brief rather than expanding into a full command reference.

**NP-NIT-002:** Every `nit` invocation MUST be strictly non-interactive: `nit` MUST NOT prompt on a terminal or wait for interactive confirmation. The four `nit` commands accepting structured prose or patch payloads (`ticket create`, `ticket update`, `comment add`, and `state close`) MUST read their payload strictly as a single UTF-8 JSON object conforming to RFC 8259 from `stdin` (with no file-path input flag and no prose-body CLI flags). When invoked with `stdin` connected to an interactive terminal (TTY) or empty (zero bytes or whitespace-only), those four commands MUST fail immediately without blocking, emit a `validation_error` JSON error object (`NP-NIT-005`–`006`) with a non-empty `hint` showing how to supply JSON on `stdin` to `stderr`, write nothing to `stdout`, and exit with code `2`. All other `nit` commands MUST ignore `stdin` and MUST NOT block waiting for EOF.

**NP-NIT-003:** Every `nit` `stdin` JSON payload MUST be valid UTF-8 encoding a single JSON object conforming to RFC 8259 (with member keys in any order) containing no unrecognized field names outside the command's documented schema. Invalid UTF-8, JSON syntax errors, non-object top-level JSON values, wrong field types, or unrecognized field names MUST fail with `validation_error` without mutating workspace state (`NP-ERRORS-003`).

**NP-NIT-004:** On success (exit code `0`), every `nit` command other than bare `nit` orientation, bare group help, and `--help` / `-h` MUST write a single valid UTF-8 JSON value conforming to RFC 8259 directly to `stdout` without a uniform success wrapper envelope, MUST NOT emit ANSI escape sequences or non-JSON text, and MUST write nothing to `stderr`. Per RFC 8259, an implementation MAY emit JSON object members (including `Ticket.labels`) in any order.

**Note:** Consumers should not rely on JSON object member order.

**NP-NIT-005:** On any failure (any non-zero exit code), `nit` MUST write nothing to `stdout` (except where a `stdout` write itself failed per `NP-OPERATIONAL-SAFETY-001`) and, whenever `stderr` is writable, MUST write a single valid UTF-8 JSON object conforming to RFC 8259 to `stderr` containing at minimum:

- `category`: one of the six canonical error categories reachable in `nit` — `"storage_error"`, `"validation_error"`, `"not_found"`, `"claim_conflict"`, `"prefix_mismatch"`, or `"no_ready_ticket"`.
- `reason`: a non-empty machine-readable string chosen by the implementation identifying the specific failure condition (`NP-NIT-006`).
- `title`: a non-empty human-readable summary of the error class.
- `detail`: a non-empty factual description of the specific failure.
- `exit_code`: integer matching the process exit code (`NP-EXIT-CODES-001`).
- `context` (optional, omitted when empty): structured object carrying applicable failure details:
    - MUST populate `ticket_id` when a referenced ticket is not found, and when a post-commit `stdout` failure follows ticket creation or claim acquisition (`ticket create`, `claim acquire`, `claim next`) — and MUST NOT include any `claim_token` (`NP-CLAIMS-006`);
    - MUST populate `comment_id` when a referenced comment is not found;
    - MUST populate `ticket_ids` (sorted canonical ticket IDs) when claimed tickets block a cascading or batch operation;
    - MUST populate `expected_prefix` and `actual_prefix` on `prefix_mismatch` with the two differing prefixes; `expected_prefix` and `actual_prefix` are optional when neither an opened workspace nor an explicit `--prefix` / `NP_PREFIX` establishes an expected side.
- `hint` (optional, omitted when empty; required and non-empty on TTY or empty `stdin` per `NP-NIT-002`): an actionable suggestion for correcting the invocation.

**NP-NIT-006:** Every failure condition reachable in `nit` MUST emit the exact `(category, exit_code)` pair defined in `NP-ERRORS-001` (`storage_error` -> `1`, `validation_error` -> `2`, `not_found` -> `3`, `claim_conflict` -> `4`, `prefix_mismatch` -> `5`, `no_ready_ticket` -> `6`) and a non-empty machine-readable `reason` string. Exact `reason` token spellings are implementation-defined rather than standardized across implementations; within a single implementation, each distinct failure condition SHOULD emit a stable, descriptive `snake_case` token so callers targeting that implementation can distinguish sub-causes (for example, distinguishing a retryable lock timeout from workspace corruption under `storage_error`).

**Example:** Illustrative `reason` tokens per category (non-normative):

| Category (`exit_code`) | Illustrative `reason` Tokens |
| --- | --- |
| `storage_error` (`1`) | `lock_timeout`, `workspace_corrupted`, `unsupported_version`, `stdout_write_failed`, `io_error` |
| `validation_error` (`2`) | `invalid_cli_syntax`, `invalid_stdin_json`, `missing_author`, `invalid_value`, `invalid_flag_combination`, `already_closed`, `same_state_transition`, `hierarchy_violation`, `blocker_cycle`, `non_closed_descendants`, `self_relationship`, `label_mismatch`, `missing_label`, `disallowed_fix_check`, `invalid_retain_claim` |
| `not_found` (`3`) | `workspace_not_found`, `ticket_not_found`, `comment_not_found` |
| `claim_conflict` (`4`) | `already_claimed`, `claim_token_missing`, `claim_token_mismatch`, `claim_token_unexpected`, `claimed_targets_blocking` |
| `prefix_mismatch` (`5`) | `workspace_prefix_mismatch`, `id_prefix_mismatch`, `mixed_id_prefixes` |
| `no_ready_ticket` (`6`) | `no_ready_ticket` |

**NP-NIT-007:** Across all `nit` JSON inputs and outputs, ticket `labels` MUST be represented as a JSON object mapping each `LabelKey` string to its `LabelValue` string (for example, `{"area": "auth", "kind": "bug"}`, or `{}` when a ticket has no labels). On input (`ticket create`), distinct JSON member names that collide under ASCII case-insensitive comparison (such as `"Env"` and `"env"`) or any non-string label value MUST be rejected with `validation_error`.

**Note:** Exact duplicate JSON object member names (such as `{"env": "a", "env": "b"}`) are governed by standard JSON library decoding ([Deliberate Omissions](./38_DELIBERATE_OMISSIONS.md)).

**NP-NIT-008:** The full canonical `<Ticket>` JSON object — returned solely by `nit ticket show` — MUST expose at minimum the 20 fields below (additive fields are permitted per `NP-NIT-012`):

- `ticket_id` (string: canonical `<PREFIX>-<6-char>`),
- `title` (string),
- `description` (string; `""` when empty),
- `acceptance_criteria` (string; `""` when empty),
- `priority` (string: `"P0"`–`"P4"`),
- `state` (string: `"open"`, `"deferred"`, or `"closed"`),
- `author` (string: creating author),
- `parent` (string or `null`),
- `labels` (JSON object per `NP-NIT-007`),
- `created_at` (UTC timestamp string per `NP-TYPES-005`–`008`),
- `ready` (boolean),
- `reasons_not_ready` (array of condition token strings in canonical `NP-READINESS-003` order; `[]` when `ready` is `true`, `["deferred"]` for `deferred`, `["closed"]` for `closed`),
- `claimed` (boolean),
- `claim_author` (string or `null`),
- `claimed_at` (UTC timestamp string per `NP-TYPES-005`–`008` or `null`),
- `blocked_by` (array of canonical ticket ID strings, sorted ascending),
- `blocks` (array of canonical ticket ID strings, sorted ascending),
- `related_to` (array of canonical ticket ID strings, sorted ascending),
- `comments` (array of comment objects in chronological order): each `comment_id` is canonical `<PREFIX>-<6-char>-c<6-char>`, and `possibly_diverged_slots` is the sorted array of slot tokens per `NPB1-REDUCE-009` identifying the parts of the ticket that changed concurrently with the comment (or `[]` when none). A non-empty `possibly_diverged_slots` value is advisory — indicating that the comment may describe a ticket state its author did not see and that the caller should reread the ticket before acting on it — and no `nit` command clears it. By default, elements are summaries containing at minimum `{"comment_id": string, "author": string, "created_at": string, "possibly_diverged_slots": [string, ...]}` and omitting `"body"`. When `--include-comments` is `true`, elements are full comment objects containing at minimum `{"comment_id": string, "author": string, "body": string, "created_at": string, "possibly_diverged_slots": [string, ...]}`.
- `child_count` (non-negative integer).

**NP-NIT-009:** Compact list projections in `nit` MUST include at minimum the fields below (additive fields are permitted per `NP-NIT-012`):

1.  `<TicketSummary>` (returned in array elements of `nit ready`, `nit query list`, `nit query search`, `nit query closable`, and `nit rel graph` `nodes`): `{"ticket_id": string, "title": string, "priority": string, "state": string, "ready": boolean, "claimed": boolean, "child_count": integer}`. `child_count` is a non-negative integer with the same value as in `<Ticket>` (`NP-NIT-008`): the number of the ticket's direct non-deleted children in any state, including `closed` children, which `nit rel graph` omits from `nodes` by default.
2.  `<ClaimEntry>` (returned in array elements of `nit claim list`): `{"ticket_id": string, "title": string, "priority": string, "state": string, "claim_author": string, "claimed_at": string}` (`claimed_at` per `NP-TYPES-005`–`008`), omitting `claim_token`.

**NP-NIT-010:** To protect the agent-facing trust boundary, `nit workspace fix` MUST allowlist strictly the three non-destructive, claim-respecting structural checks `dangling_parent`, `parent_cycle`, and `depth_exceeded`. Invoking `nit workspace fix` with any other `<check_id>` (including unknown identifiers, non-fixable checks, or any additional extension check supported by `nitpicking`) MUST fail with `validation_error` without mutating workspace state (`NP-ERRORS-003`). `nit workspace fix` MUST NOT break, release, repair, remove, or expose any local claim (whether active or failing verification per `NP-CLAIMS-008`), delete any ticket, bypass claim authorization on state transitions, or rewrite raw workspace storage. Correspondingly, `nit workspace doctor` MAY surface additional extension checks; per `NP-DIAGNOSTICS-001`, `fixable` is `true` only for the three allowlisted checks and `false` for all other checks.

**NP-NIT-011:** `nit` MUST NOT expose commands or flags that initialize a workspace, reset a workspace, permanently delete a ticket, break or force-release an active local claim without its `claim_token`, repair or remove stored claims that fail verification (`NP-CLAIMS-008`), batch-close completed parent tickets, create, restore, merge, combine, or compare CRDT bundles, perform bulk portable import/export, or install Agent Skill files. To preserve this trust boundary, `nit` MUST NOT mention the `nitpicking` CLI (or `nitpicking`-only commands) anywhere in its own output — including bare orientation, `--help` text, error messages and `hint` fields, and `workspace doctor` diagnostic messages and `remediation` fields (excluding user-authored ticket or comment data echoed from the workspace).

**NP-NIT-012:** Every JSON response object defined for `nit` (both success payloads and error envelopes) establishes a required field floor rather than a closed object schema: an implementation MUST include every documented required field with its documented JSON type and semantics, and MAY include additional non-conflicting fields (such as durable or computed/virtual `np-*` labels, extension diagnostic checks, change indicators on mutation receipts, or extra metadata fields) without breaking conformance. An implementation MUST NOT omit, rename, or alter the type or meaning of any documented required field, and MUST NOT include any `claim_token` value outside the exact claim-creation invocations permitted by `NP-CLAIMS-006`.

**Note:** Insignificant whitespace, single-line versus multi-line formatting, RFC 8259 string-escape style, and JSON object member order are governed by RFC 8259 and left to each implementation's JSON library.
