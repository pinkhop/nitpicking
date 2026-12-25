# 32. Commands: `comment`


## `comment add`

- **Availability:** `nitpicking`, `nit`
- **Synopsis (nit):** `nit comment add <ticket_id> [shared-flags]`
- **Synopsis (nitpicking):** `nitpicking comment add <ticket_id> [--body <text>] [content-input] [shared-flags]`

**NP-CMD-COMMENT-001:** `comment add` MUST append a new comment to an existing ticket:

1.  **Validation:** Require a single target `<ticket_id>` (`NP-TYPES-001`) supplied either as positional `<ticket_id>` (the primary syntax) or via the deprecated `--ticket <ticket_id>` flag, a valid acting caller identity (`NP-FLAGS-002`), and a valid `CommentBody` (`NPB1-TYPE-009` — supplied in `nit` via `stdin` JSON `{"body": "<text>"}` per `NP-NIT-002`–`003`, or in `nitpicking` via `--body <text>` or an alternative authoring mechanism per `NP-NITPICKING-002`–`004`). Both `<ticket_id>` forms MUST participate in prefix validation and prefix-aware upward workspace discovery (`NP-FLAGS-004`–`005`) and behave identically. Supplying both positional `<ticket_id>` and `--ticket <ticket_id>` MUST fail with `validation_error` (exit code `2`), even when both reference the same ticket (with identical or differing case). Supplying neither positional `<ticket_id>` nor `--ticket <ticket_id>`, or supplying extra positional arguments, MUST fail with `validation_error` (exit code `2`). Implementations MAY omit deprecated `--ticket` from `--help` output and bare `nit` orientation (`NP-HELP-003`). When `--ticket` is used on a successful invocation, `nitpicking` SHOULD write a deprecation warning to `stderr` while keeping `stdout` clean (`NP-NITPICKING-005`), whereas `nit` MUST write nothing to `stderr` (`NP-NIT-004`). Succeed on `open`, `deferred`, and `closed` tickets without requiring a claim (`NP-CLAIMS-004`).
2.  **Effect:** Generate an unpredictable unique canonical `CommentID` (`NPB1-TYPE-004`, `NP-RANDOMNESS-004`) not colliding with any existing comment on `<ticket_id>`, and atomically append `comment_add` (`causal_parent` equal to the ticket's `ticket_create` `op_id`, `observed_slot_ops` populated per `NP-WRITES-010`) (`NP-WRITES-001`–`011`).
3.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"comment_id": "<canonical_comment_id>", "created_at": "<timestamp>"}` (`NP-TYPES-005`–`008`).
4.  **Output (`nitpicking`):** Display the created comment's canonical ID and creation time (`NP-TYPES-005`–`008`, `NP-NITPICKING-008`).


## `comment show`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> comment show <comment_id> [shared-flags]`

**NP-CMD-COMMENT-002:** `comment show` MUST display a single comment by its identifier while omitting any `claim_token` (`NP-CLAIMS-006`):

1.  **Validation:** Require positional `<comment_id>` (`NP-TYPES-002`, participating in prefix-aware upward workspace discovery per `NP-FLAGS-003`–`006`). Fail with `not_found` if the owning ticket or comment does not exist or is deleted.
2.  **Effect:** Read the comment verbatim (`NP-TYPES-009`) from the read model (`NP-READINESS-001`).
3.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"ticket_id": "<canonical_ticket_id>", "comment": {"comment_id": "<canonical_comment_id>", "author": "<author>", "body": "<body>", "created_at": "<timestamp>", "possibly_diverged_slots": [<slot>, ...]}}` (`NP-TYPES-005`–`008`, `NPB1-REDUCE-009`).
4.  **Output (`nitpicking`):** Display the owning ticket's canonical ID, the comment's canonical ID, its author, its creation time (`NP-TYPES-005`–`008`), its complete body, and any possibly diverged slots (`NPB1-REDUCE-009`) when non-empty (`NP-NITPICKING-008`).


## `comment search`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> comment search <query> [--ticket <ticket_id>] [--comment-author <author>] [--label <filter>...] [--parent <ticket_id>] [--ancestors <none|some>] [--descendants <none|some>] [--state <open|deferred|closed>...] [--priority <P0..P4>...] [--claimed | --unclaimed] [--ready | --not-ready] [--created-by <author>] [--tree <ticket_id>] [--related-to <ticket_id>] [shared-flags]`

**NP-CMD-COMMENT-003:** `comment search` MUST search comments within the selected ticket scope for `<query>`:

1.  **Validation:** Require positional `<query>` (`NPB1-TYPE-001`), failing with `validation_error` if empty, whitespace-only, or invalid. Keep comment-specific scope flags (`--ticket`, `--comment-author`, `--tree`, and `--related-to`) scoped strictly to `comment search`: validate any supplied `--comment-author <author>` (`NPB1-TYPE-007`, matched ASCII case-insensitively per `NP-TYPES-010`, independent of `--author` and `NP_AUTHOR` per `NP-FLAGS-002`), and fail with `not_found` (exit code `3`) if any explicitly supplied `--ticket`, `--tree` (ticket and all non-deleted descendants per `NP-HIERARCHY-001`–`002`), or `--related-to` (1-hop `related_to` neighbors, excluding the target itself) ticket ID does not exist or is deleted. Accept ticket-level filters `--label <filter>...`, `--parent <ticket_id>`, `--ancestors <none|some>`, `--descendants <none|some>`, `--state <open|deferred|closed>...`, `--priority <P0..P4>...`, `--claimed | --unclaimed`, `--ready | --not-ready`, and `--created-by <author>`, each following the validation, prefix, existence, conflict, dangling-parent, and `parent_cycle` rules defined in `NP-CMD-QUERY-001`.
2.  **Effect:** Combine all supplied comment-specific scope filters (`--ticket`, `--comment-author`, `--tree`, `--related-to`), ticket-level filters on comments' owning tickets (`--label`, `--parent`, `--ancestors`, `--descendants`, `--state`, `--priority`, `--claimed | --unclaimed`, `--ready | --not-ready`, `--created-by`, following `NP-CMD-QUERY-001` with OR within repeated `--state` and `--priority` and AND within repeated `--label`), and non-deleted ticket and comment visibility under AND semantics, and select matching comments within that scope for `<query>` (across comment `body` and `author` by default, though implementations MAY support field-scoped query syntax or flags) with no silent truncation or pagination. Text matching and relevance ranking are entirely implementation-defined.
3.  **Output (`nit`):** Write a JSON array of objects (`NP-NIT-012`) to `stdout` (`[]` when none match) with no silent truncation or pagination, each containing at minimum `{"ticket_id": "<canonical_ticket_id>", "comment": {"comment_id": "<canonical_comment_id>", "author": "<author>", "body": "<body>", "created_at": "<timestamp>", "possibly_diverged_slots": [<slot>, ...]}}` (`NP-TYPES-005`–`008`, `NPB1-REDUCE-009`). Implementations MAY include additive match metadata under `NP-NIT-012` suited to their engine (such as per-field snippets or excerpts for lexical engines or relevance scores for vector/RAG engines).
4.  **Output (`nitpicking`):** When matching comments exist, display each match with its owning ticket's canonical ID, the comment's canonical ID, author, creation time (`NP-TYPES-005`–`008`), body or excerpt, and any possibly diverged slots (`NPB1-REDUCE-009`) when non-empty (`NP-NITPICKING-008`). When zero comments match, display no comment as a match and SHOULD indicate that no comments matched.

**Note:** Ordering ties by `(created_at, ticket_id, comment_id)` ascending is recommended.
