# Nitpicking Core Library (`core`) — Behavioral Specification

- **Version:** 0.8.0
- **Version Date:** 2026-12-08
- **Status:** Draft


## 1. Purpose

This specification defines the implementation-neutral, black-box behavioral contract for the Nitpicking (`core`) reusable issue-tracking library. The library provides local-first, daemon-free ticket management backed by conflict-free replicated data types (CRDTs) so independent workspaces initialized with the same project prefix can be captured into portable bundles, restored losslessly, and merged deterministically without silent data loss. Strictly local, non-expiring work claims coordinate multiple concurrent coding agents and human tools inside a single workspace without introducing cross-workspace lock conflicts.

Applications calling this library — such as an agent-facing command-line interface, an administrative utility, or a local web interface — consume `core` to present consistent issue-tracking, search, readiness, diagnostic, and merge workflows without duplicating domain logic.


## 2. Scope

### In Scope

- Workspace initialization with a permanent project prefix, prefix-aware upward `.np/` directory discovery with explicit path override, workspace metadata inspection, and workspace reset.
- Single uniform `ticket` entity lifecycle: creation (in `open` or `deferred` state, with optional atomic claim-on-create), partial-update field editing, irreversible closure with atomic closing-reason comments, permanent non-user-visible deletion, opt-in uniform same-state cascading transitions, child-mode parent deletion, batch close-completed with dry-run, and batch undefer.
- Bounded parent-child hierarchy (up to five levels on local mutation with cycle prevention), directional cycle-tolerant blocking relationships (`blocked_by` / `blocks`), and symmetric informational relationships (`related_to`).
- Optional `key:value` labels with ASCII case-insensitive key comparison, case-insensitive reservation of the `np-` key prefix, repeatable AND-semantics exact and `key:*` wildcard filtering, vocabulary discovery, and hierarchical parent-to-descendant propagation.
- Append-only comments on any non-deleted ticket (including `closed` tickets) and immutable per-ticket audit history excluding local claims.
- Automatic leaf-only computed readiness (`ready`) and simultaneous, non-masked `reasons_not_ready` reporting across all ticket states.
- Strictly local, non-expiring, claim-token-protected work claims: claim by ID with optional label-filter guardrails, atomic priority-ordered pickup from the ready queue, claim-gated state transitions and deletion, uniform release-on-transition with opt-in retention, explicit release, strict claim-token redaction, library-level claim breaking, and non-plaintext / tamper-resistant persistence guidelines.
- Composable read, query, text search, scoped comment search, relationship summary, focused ticket tree, descendant progress, full relationship graph, and workspace tally operations (including plain, history-less current-state reads suitable for application-level `export` and `import` workflows).
- Canonical logical single-parent Causal Tree **bundles**: `CreateBundle`, `RestoreBundle`, `MergeBundle` (with optional `dry_run` preview), `MergeWorkspace` (with optional `dry_run` preview), and workspace-free multi-bundle `CombineBundles`, including deterministic CRDT convergence rules over one workspace-wide Causal Tree rooted at an implicit virtual root and structured merge anomaly and conflict reporting.
- Read-only workspace health diagnostics (accepting a workspace path directly so damaged workspaces can be diagnosed) and explicit, named, idempotent per-check automated fixes with dry-run preview.
- Structured error classification, deterministic clock and seedable session-author boundaries, unpredictable token and ID generation, multi-process concurrency guarantees, and contract versioning.

### Out of Scope

- Command-line grammar, flag names, exit codes, JSON CLI envelopes, and Agent Skill installation.
- Serialized wire formats, file naming conventions, filesystem paths, and archive compression for **bundles** and plain current-state `export` / `import` interchange files.
- Importers or exporters for external issue trackers (such as Jira, GitHub Issues, or Linear) and migration from pre-specification Nitpicking databases or backups.
- Hosted services, user accounts, authentication servers, remote network synchronization, background daemons, version-control hooks, AI agent orchestration, and human visual interfaces.
- Internal storage engines, on-disk database schemas, programming languages, runtime libraries, and language-specific package metadata.


## 3. Assumptions

- The host environment provides a local filesystem supporting atomic file replacement and cross-process advisory or file locking for workspace directories.
- Administrative applications that invoke privileged library operations — specifically claim breaking (`BreakClaim`) and workspace reset (`Reset`) — execute within a local human-operator trust boundary. Applications calling `core` own any user-facing confirmation guards or safety flows around destructive operations, and agent-facing applications are responsible for omitting administrative operations they intend to withhold from autonomous agents.
- Applications calling this library own CLI formatting, wire serialization for CLI payloads and plain `export` / `import` files, file path selection, optional compression, and any external version-control or remote-transfer workflows. Bundle wire serialization is governed by a separate bundle-format specification rather than invented independently by callers.
- System wall-clock timestamps are available in Coordinated Universal Time (UTC) when callers do not supply an explicit clock.


## 4. Constraints

- **Technology Neutrality:** No requirement in this specification mandates a programming language, runtime, storage engine, database library, or third-party package. Each implementation owns its live `.np/` workspace storage layout privately.
- **Zero-Ceremony Local Execution:** Every library operation completes synchronously within the caller's process without requiring a background daemon, network connection, user account, remote server, or version-control hook.
- **Unified Entity Model:** Every tracked work item is a uniform `ticket`. Built-in role distinctions (such as `epic` versus `task`) and `issue` terminology are absent from the domain model.
- **Permanent Project Identity:** A workspace's project prefix is fixed at initialization and never changes; cross-prefix merging is prohibited.
- **Irreversible Closure and Non-Visible Deletion:** Closed tickets never reopen. Deleted tickets are permanently absent from all user-visible operations while internal CRDT deletion markers (tombstones) and audit records remain strictly behind the scenes so deleted identifiers cannot reappear during merges or be reassigned.
- **Local-Only Claims:** Active claims remain strictly local to a workspace, never expire automatically, and never enter bundles, merges, or audit history.
- **Reserved Label Namespace:** User-supplied label keys beginning with `np-` (case-insensitively) are rejected to reserve that namespace for future built-in capabilities.


## 5. Conventions and Conformance

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in BCP 14 (RFC 2119 and RFC 8174) when, and only when, they appear in all capitals, as shown here.

Within this document, the Purpose section, sections whose headings are marked "(Non-normative)", and passages labeled "Note", "Rationale", or "Example" are non-normative: they explain the requirements and impose no obligations. All other content of this document is normative.

### Conformance Boundary

This specification establishes the behavioral floor for conformance, not the ceiling. A conformant implementation satisfies every applicable normative requirement in this document. An implementation is permitted to provide additional compatible operations, helper conveniences, configuration options, or stronger guarantees so long as no addition conflicts with a normative requirement, weakens a required guarantee, alters a required interface contract, or violates a stated constraint.

### Pseudocode API Notation

All operation signatures, parameter names, and record field names in this specification — such as `CreateTicket(input)`, `DeleteTicket(ticket_id, author, optional_claim_token, optional_child_mode)`, and `MergeBundle(bundle)` — are **language-neutral pseudocode** used solely to identify capabilities and data contracts unambiguously. Implementations are free to choose idiomatic naming conventions (such as `snake_case`, `camelCase`, or `PascalCase`), organize operations as free functions, methods on a workspace handle or service object, or separate modules, group parameters into option structs or builders, and represent optional fields, nullable partial updates, and error categories using native constructs of the target language, provided every required behavioral capability and observable semantic is preserved (`CORE-COMPAT-002`). Operations whose normative contract specifies no return payload (such as `Init`, `AddRelationship`, `RemoveRelationship`, `SetLabel`, `RemoveLabel`, and `ReleaseClaim`) need only signal success or failure, and prose-described return records (such as `BreakClaim`, `GetRelationshipSummary`, `GetTicketTree`, and `Diagnose`) specify required semantic information rather than fixed host-language field names.

### Requirement Identifiers

Every normative requirement carries a unique, stable, category-prefixed identifier of the form `CORE-<CATEGORY>-<NNN>` (for example, `CORE-ENV-001` or `CORE-CRDT-004`). Identifiers remain stable across reorganizations and are never reused.


## 6. API Overview (Non-normative)

This overview summarizes the pseudocode library surface detailed in Section 8. Every operation executes locally within a single process against a `.np/` project workspace (except workspace discovery, initialization, path-based diagnostics, workspace-free multi-bundle merging, and session-author generation).

| Capability Area | Pseudocode Operation | Summary |
| --- | --- | --- |
| Workspace | `Init(root_dir, prefix)` | Create a new `.np/` workspace with a permanent project prefix. |
| Workspace | `DiscoverWorkspace(start_dir, optional_prefix, optional_override_path)` | Resolve a `.np/` workspace via explicit override or prefix-aware upward traversal. |
| Workspace | `Open(workspace_path, optional_options)` / `Close()` | Open a workspace handle (with optional clock and lock timeout) and release it idempotently. |
| Workspace | `WorkspaceInfo()` | Inspect resolved path, permanent prefix, replica ID, and contract/bundle versions. |
| Workspace | `Reset()` | Atomically clear all tickets, durable operations, tombstones, and claims while rotating `replica_id`, resetting HLC to `(0, 0)`, and preserving the prefix. |
| Tickets | `CreateTicket(input)` | Create an `open` or `deferred` ticket with optional parent, labels, and atomic claim-on-create. |
| Tickets | `UpdateTicket(ticket_id, patch, author)` | Partially update ticket fields or parent without requiring a claim. |
| Tickets | `TransitionState(...)` | Transition a ticket across `open`, `deferred`, and `closed` (with optional same-state cascade and claim release/retain). |
| Tickets | `CloseCompleted(...)` | Preview or single-pass batch-close `open` parent tickets whose descendants are all `closed`. |
| Tickets | `BatchUndefer(...)` | Transition multiple `deferred` tickets to `open` (with optional cascade and claim mode). |
| Tickets | `DeleteTicket(...)` | Permanently delete a ticket in any state with explicit child handling (`delete`, `detach`, or `dangling`), returning `{ticket_id, deleted_ids, detached_ids, dangling_ids, applied_child_mode}`. |
| Relationships | `AddRelationship(...)` / `RemoveRelationship(...)` | Add or remove directional `blocked_by` / `blocks` and symmetric `related_to` links. |
| Labels | `SetLabel(...)` / `RemoveLabel(...)` | Attach, replace, or remove workspace-owned `key:value` labels (rejecting reserved `np-*` keys). |
| Labels | `PropagateLabel(parent_id, key, author)` | Copy one label `key:value` from a parent ticket down to all non-matching descendants. |
| Comments & History | `AddComment(ticket_id, body, author)` | Append an immutable comment to any non-deleted ticket (including `closed` tickets). |
| Comments & History | `GetHistory(ticket_id)` | Read the immutable chronological audit history of durable mutations affecting a ticket. |
| Local Claims | `ClaimByID(ticket_id, author, optional_label_filters)` | Acquire an exclusive local claim on a specific ticket and return its secret `claim_token`. |
| Local Claims | `ClaimNextReady(author, optional_label_filters)` | Atomically claim the first ready ticket in default ticket order matching optional label filters. |
| Local Claims | `ReleaseClaim(ticket_id, claim_token)` | Explicitly release an active local claim using its secret `claim_token`. |
| Local Claims | `BreakClaim(ticket_id)` | Force-release a stuck local claim without a `claim_token` (for human/administrative tools). |
| Queries & Views | `GetTicket(ticket_id)` | Fetch complete current state, creator, readiness, redacted claim info, relationships, and comments. |
| Queries & Views | `GetComment(comment_id)` | Fetch a single immutable comment and its owning canonical `ticket_id` by `CommentID`. |
| Queries & Views | `ListTickets(filter)` | List non-deleted tickets matching composable AND-semantics filters in deterministic order. |
| Queries & Views | `ListReady(optional_label_filters)` / `ListBlocked(optional_label_filters)` | Query the active ready queue or open tickets blocked directly or through an open ancestor. |
| Queries & Views | `SearchTickets(query, options)` / `SearchComments(query, scope)` | Text search across tickets (optionally comments) or scoped comments with strict filter enforcement. |
| Queries & Views | `ListLabels()` | Discover all in-use label keys and their value usage counts by state. |
| Queries & Views | `GetRelationshipSummary()` / `GetGraph()` | Retrieve grouped hierarchies/blocking chains/`related_to` clusters or the full graph. |
| Queries & Views | `GetTicketTree(ticket_id, expand_siblings)` | Retrieve a cycle-safe focused ancestry-and-descendant tree with optional sibling expansion. |
| Queries & Views | `GetDescendantProgress(ticket_id)` / `GetTally()` | Count descendant states or compute workspace-wide counts. |
| Bundles & Merging | `CreateBundle()` / `RestoreBundle(bundle)` | Capture or atomically restore a canonical logical Causal Tree bundle (excluding local claims). |
| Bundles & Merging | `MergeBundle(bundle, optional_options)` / `MergeWorkspace(source_workspace, optional_options)` | Deterministically merge (or `dry_run` preview) a same-prefix bundle or workspace and return a `MergeReport`. |
| Bundles & Merging | `CombineBundles(bundles)` | Workspace-free pure merge of one or more same-prefix bundles returning `{bundle, report}` relative to `bundles[0]`. |
| Diagnostics | `Diagnose(workspace_path, options)` / `ApplyFix(check_id, author, dry_run)` | Run read-only workspace health checks on a path or apply one named, idempotent automated fix. |
| Session Identity | `GenerateSessionAuthor(optional_seed)` | Generate a valid author name deterministically from a seed or unpredictably when unseeded. |


## 7. Shared Semantics and Global Guarantees

These requirements govern data types, validation, hierarchy traversal, readiness computation, error classification, determinism, concurrency, and portability across all library operations.

### Abstract Types, Encoding, Validation, and Comparison

**CORE-TYPE-001:** All text values exchanged across the library boundary MUST be encoded as valid UTF-8 sequences of Unicode scalar values as defined in the Unicode Standard. Stored user-supplied text values MUST be preserved verbatim without silently normalizing or case-folding persisted bytes, and all length checks MUST be evaluated on the caller-supplied UTF-8 string.

**CORE-TYPE-002:** Every user-controlled text input — specifically `title`, `description`, `acceptance_criteria`, `author`, `label` value, `comment` body, `closing_reason`, search `query`, and `GenerateSessionAuthor` `optional_seed` — MUST contain exclusively code points belonging to the **Unicode Assignables** subset defined in RFC 9839. Any input containing a code point outside RFC 9839 Unicode Assignables (such as surrogates, noncharacters, DEL, C1 controls, or C0 controls other than horizontal tab, line feed, and carriage return) MUST be rejected with `validation_error`.

**CORE-TYPE-003:** A `Prefix` MUST consist of 1–10 uppercase ASCII letters (`A`–`Z`). Any value outside this syntax MUST be rejected with `validation_error`.

**CORE-TYPE-004:** A canonical `TicketID` MUST have the form `<PREFIX>-<SUFFIX>`, where `<PREFIX>` matches the workspace's permanent `Prefix` exactly in uppercase ASCII and `<SUFFIX>` consists of exactly 5 lowercase characters drawn from the 32-character Crockford's Base32 alphabet `0123456789abcdefghjkmnpqrstvwxyz`.

**CORE-TYPE-005:** When parsing a caller-supplied `TicketID`, `core` MUST first validate the structural syntax `<PREFIX>-<RAW_SUFFIX>` where `<PREFIX>` is 1–10 uppercase ASCII letters and `<RAW_SUFFIX>` is exactly 5 characters from `[0-9A-Za-z]` excluding `u`/`U` (deliberate departure from Crockford's Base32: optional hyphens inside the suffix are NOT stripped, and surrounding whitespace is NOT trimmed). Any string failing this syntax MUST fail with `validation_error`. Next, if `<PREFIX>` does not match the open workspace's `Prefix`, `core` MUST fail with `prefix_mismatch`. Finally, `core` MUST normalize `<RAW_SUFFIX>` by folding ASCII uppercase letters to lowercase, mapping `i` and `l` to `1`, and mapping `o` to `0`.

**CORE-TYPE-006:** `Priority` MUST be an enumerated value with five ordered levels from highest urgency to lowest urgency: `P0`, `P1`, `P2`, `P3`, and `P4`. When omitted on ticket creation, `Priority` MUST default to `P2`. When parsed from a string, `core` MUST accept `P0`–`P4`, `p0`–`p4`, and `0`–`4`, canonicalizing to `P0`–`P4`, and MUST reject any other value with `validation_error`.

**CORE-TYPE-007:** `State` MUST be an enumerated value with exactly three user-visible members: `open`, `deferred`, and `closed`. Any other state value MUST be rejected with `validation_error`.

**CORE-TYPE-008:** A ticket `title` MUST be a non-empty string satisfying `CORE-TYPE-002` that contains at least one code point in Unicode General Category `L` (Letter) or `N` (Number). Titles that are empty or contain only whitespace and punctuation MUST be rejected with `validation_error`.

**CORE-TYPE-009:** `description` and `acceptance_criteria` MUST be distinct optional string fields satisfying `CORE-TYPE-002`. Either field MAY be empty.

**CORE-TYPE-010:** An `Author` MUST satisfy `CORE-TYPE-002`, contain 1–64 Unicode scalar values, contain no code point carrying the Unicode `White_Space` property, and contain at least one code point in Unicode General Category `L` or `N`. Any invalid author MUST be rejected with `validation_error`.

**CORE-TYPE-011:** A `LabelKey` MUST consist of 1–64 ASCII bytes whose first byte is an ASCII letter (`A`–`Z`, `a`–`z`) or underscore (`_`), and whose remaining bytes are printable non-whitespace ASCII bytes (`0x21`–`0x7E`) excluding colon (`:`). A `LabelKey` whose first three bytes equal `np-` under ASCII case-insensitive comparison MUST be rejected with `validation_error`.

**CORE-TYPE-012:** A `LabelValue` MUST satisfy `CORE-TYPE-002`, occupy 1–256 UTF-8 bytes, contain no code point carrying the Unicode `White_Space` property, and contain at least one code point in Unicode General Category `L` or `N`. Any invalid label value MUST be rejected with `validation_error`.

**CORE-TYPE-013:** A `CommentBody` and a `ClosingReason` MUST satisfy `CORE-TYPE-002` and MUST contain at least one code point that does not carry the Unicode `White_Space` property. Empty or whitespace-only values MUST be rejected with `validation_error`.

**CORE-TYPE-014:** Every timestamp stored or exposed by `core` MUST represent a UTC instant at whole-millisecond precision (at or after `1970-01-01T00:00:00Z`), representable in conformance with RFC 3339 (and serialized with `Z` UTC offset when formatted textually). Whenever a caller-supplied clock or incoming bundle supplies a sub-millisecond instant, `core` MUST floor (truncate toward `1970-01-01T00:00:00Z`) that instant to whole milliseconds consistently across `wall_time`, `created_at`, `claimed_at`, and Hybrid Logical Clock `physical_ms` (`CORE-CRDT-003`). Textual timestamp inputs carrying any valid RFC 3339 explicit offset (`Z`, `+00:00`, or `±HH:MM`) MUST be interpreted as their parsed UTC instants (floored to whole milliseconds), and timestamp ordering comparisons MUST compare parsed UTC instants rather than raw string representations.

**CORE-TYPE-015:** Comparisons of `LabelKey` values (including lookup, replacement, removal, deduplication, and query filtering) MUST be ASCII case-insensitive. Comparisons of `Author` values MUST match identical UTF-8 sequences and MUST be at least ASCII case-insensitive (`A`–`Z` matched with `a`–`z`), and implementations SHOULD apply Unicode case folding (preferring full case folding where available, or simple case folding otherwise) for non-ASCII characters.

**CORE-TYPE-016:** Comparisons of `LabelValue` values MUST be case-sensitive and MUST match identical UTF-8 sequences (distinct casings, such as `"Prod"` versus `"prod"`, MUST NOT match). For non-ASCII `Author` and `LabelValue` comparisons (such as filtering, label propagation, and `ListLabels` bucketing), implementations SHOULD perform Unicode canonical-equivalence comparison at comparison time without mutating stored strings; when canonical-equivalence bucketing merges multiple equivalent forms in `ListLabels`, implementations SHOULD emit a deterministic representative (such as the NFC form or the lexicographically smallest stored UTF-8 byte sequence).

**CORE-TYPE-017:** A `LabelFilter` MUST be either an exact `key:value` match (`CORE-TYPE-011`, `CORE-TYPE-012`) or a `key:*` key-presence wildcard (`CORE-TYPE-011`). Repeatable label filters MUST be evaluated under AND semantics using `CORE-TYPE-015` (ASCII case-insensitive key matching) and `CORE-TYPE-016` (exact case-sensitive value matching), and any filter carrying an invalid key, a reserved `np-*` key (ASCII case-insensitively), or an invalid non-wildcard value MUST fail with `validation_error`.

**CORE-TYPE-018:** A canonical `CommentID` MUST have the form `<TICKET_ID>-c<COMMENT_SUFFIX>` (equivalently `<PREFIX>-<TICKET_SUFFIX>-c<COMMENT_SUFFIX>`), where `<TICKET_ID>` is a canonical `TicketID` (`CORE-TYPE-004`) matching the workspace's permanent `Prefix`, `c` is the literal lowercase ASCII namespace marker for comments, and `<COMMENT_SUFFIX>` consists of exactly 6 lowercase characters drawn from the 32-character Crockford's Base32 alphabet `0123456789abcdefghjkmnpqrstvwxyz`.

**CORE-TYPE-019:** When parsing a caller-supplied `CommentID`, `core` MUST first validate the structural syntax `<PREFIX>-<RAW_TICKET_SUFFIX>-<MARKER><RAW_COMMENT_SUFFIX>` where `<PREFIX>` is 1–10 uppercase ASCII letters (`A`–`Z`), `<RAW_TICKET_SUFFIX>` is exactly 5 characters from `[0-9A-Za-z]` excluding `u`/`U`, `<MARKER>` is `c` or `C`, and `<RAW_COMMENT_SUFFIX>` is exactly 6 characters from `[0-9A-Za-z]` excluding `u`/`U` (optional hyphens inside suffixes are NOT stripped, and surrounding whitespace is NOT trimmed). Any string failing this syntax MUST fail with `validation_error`. Next, if `<PREFIX>` does not match the open workspace's `Prefix`, `core` MUST fail with `prefix_mismatch`. Finally, `core` MUST normalize `<RAW_TICKET_SUFFIX>` and `<RAW_COMMENT_SUFFIX>` by folding ASCII uppercase letters to lowercase, mapping `i` and `l` to `1`, and mapping `o` to `0`, and MUST fold `<MARKER>` to lowercase `c`.

**Example:** An implementation may satisfy `CORE-TYPE-015` and `CORE-TYPE-016` by comparing NFC-normalized, case-folded keys in memory or in a local query index while preserving the exact caller-supplied UTF-8 string inside durable operations and bundles.

### Hierarchy Traversal and Depth Rules

**CORE-HIER-001:** Every parent-child traversal (including upward ancestor walks, downward descendant walks, readiness checks, cascading transitions, label propagation, tree queries, descendant progress, and diagnostics) MUST traverse strictly over **non-deleted** tickets and MUST NEVER traverse through a deleted (tombstoned) ticket.

**CORE-HIER-002:** Every upward ancestor walk and downward descendant walk starting from a ticket `T` MUST initialize its visited set with `{T}` and terminate any branch upon encountering a previously visited ticket ID, guaranteeing that `T` is never treated as its own ancestor or descendant and that every traversal terminates safely in the presence of post-merge parent cycles.

**CORE-HIER-003:** Hierarchy depth is defined strictly for non-deleted tickets anchored to a root (a non-deleted ticket whose `parent` is absent):

1.  A non-deleted root ticket has depth `1`.
2.  A non-deleted child of a ticket with defined depth _d_ has depth _d_ + 1.
3.  A non-deleted ticket whose upward `parent` walk encounters a deleted or unknown `parent` (`dangling_parent`) or enters a cycle (`parent_cycle`) has **undefined depth** — it MUST NOT be reported under `depth_exceeded` and MUST NOT be detached by `ApplyFix("depth_exceeded")`.

### Computed Readiness

**CORE-READY-001:** Every ticket returned by detail, list, queue, search, create, update, and claim operations MUST expose a boolean `ready` field and an ordered list `reasons_not_ready` of condition tokens.

**CORE-READY-002:** For non-open tickets, `core` MUST populate readiness as follows:

1.  A `deferred` ticket MUST report `ready: false` and `reasons_not_ready: ["deferred"]`.
2.  A `closed` ticket MUST report `ready: false` and `reasons_not_ready: ["closed"]`.

**CORE-READY-003:** For an `open` ticket, `core` MUST evaluate every condition in the table below simultaneously — without precedence masking, following `CORE-HIER-001` and `CORE-HIER-002` — and include every applicable token in `reasons_not_ready` in deterministic canonical order:

| Canonical Order | Condition Token | Active When |
| --- | --- | --- |
| 1 | `claimed` | The ticket currently holds an active local claim. |
| 2 | `blocked` | The ticket has at least one direct `blocked_by` relationship targeting a non-deleted ticket whose state is `open` or `deferred`. |
| 3 | `ancestor_blocked` | At least one `open` ancestor reached by walking `parent` links upward (initializing `visited = {self}` and stopping before any non-open, missing, or already-visited cyclic ancestor) has at least one direct `blocked_by` relationship targeting a non-deleted ticket whose state is `open` or `deferred`. |
| 4 | `ancestor_closed` | Walking `parent` links upward encounters a non-open, missing, or cyclic ancestor, and the nearest such ancestor is a non-deleted `closed` ticket. |
| 5 | `ancestor_deferred` | Walking `parent` links upward encounters a non-open, missing, or cyclic ancestor, and the nearest such ancestor is a non-deleted `deferred` ticket. |
| 6 | `ancestor_missing` | Walking `parent` links upward encounters a `parent` identifier that does not match any non-deleted ticket (deleted or unknown) before any non-open or cyclic ancestor. |
| 7 | `ancestor_cycle` | Walking `parent` links upward encounters a ticket identifier already in `visited` (possible after a CRDT merge) before reaching a root, non-open, or missing ancestor. |
| 8 | `descendants_open` | At least one non-deleted descendant (initializing `visited = {self}`, terminating on cycles) is in state `open`. |
| 9 | `descendants_deferred` | At least one non-deleted descendant is in state `deferred`. |
| 10 | `descendants_closed` | The ticket has at least one non-deleted descendant, and every non-deleted descendant is in state `closed`. |

**CORE-READY-004:** Across all ticket states, `ready` MUST equal `true` if and only if `reasons_not_ready` is empty (`[]`). An `open` ticket with at least one non-deleted child MUST NEVER report `ready: true`; if all children of an `open` parent are deleted, the ticket becomes a leaf (zero non-deleted children) again and MUST report `ready: true` when no other condition in `CORE-READY-003` is active.

**CORE-READY-005:** A `blocked_by` edge targeting a `closed` or deleted ticket MUST NOT trigger `blocked` or `ancestor_blocked`. An `open` ticket with both `open` and `deferred` descendants MUST report both `descendants_open` and `descendants_deferred` simultaneously. An `open` ticket with both a direct unresolved blocker and an open ancestor's unresolved blocker MUST report both `blocked` and `ancestor_blocked` simultaneously.

### Error Classification and Pre-Mutation Validation

**CORE-ERR-001:** Every library failure MUST be classified into one of the following programmatically distinguishable error categories:

| Error Category | Triggering Conditions |
| --- | --- |
| `not_found` | Workspace not found on discovery or open; ticket (or scoped ticket ID in `SearchComments`, `BatchUndefer`, `PropagateLabel`, `AddRelationship`, `RemoveRelationship`) does not exist or is deleted; comment (or its owning ticket) does not exist or is deleted on `GetComment`; no matching ready ticket on `ClaimNextReady`. |
| `claim_conflict` | Ticket is already claimed on `ClaimByID`; missing or mismatched `claim_token` on state transition, deletion, or `ReleaseClaim`; unclaimed ticket on `ReleaseClaim` or when supplying a `claim_token` on a state transition or deletion; claimed ticket or descendant blocking `fail_on_claimed` cascade, `CloseCompleted`, `BatchUndefer`, or `delete` child-mode deletion. |
| `validation_error` | Invalid prefix, malformed ticket ID, malformed comment ID, RFC 9839 disallowed code point, invalid priority/state/title/author/label/comment/reason, reserved `np-` label key, duplicate case-folded keys in `CreateTicket.labels`, `initial_state: "closed"`, empty `UpdateTicket` patch or clearing non-nullable fields, disallowed state transition (including reopening `closed`, same-state transition, `closing_reason` on non-close, `retain_claim: true` on unclaimed ticket), hierarchy cycle / depth > 5 / undefined-depth parent target on local mutation, self-relationship, missing `child_mode` on parent deletion, label-filter mismatch on `ClaimByID`, invalid/missing `BatchUndefer` selector or non-`deferred` explicit target, absent parent label on `PropagateLabel`, unknown/non-fixable `check_id`, non-positive `stale_deferred_days` or lock-contention timeout, empty search query, pre-1970 supplied clock or bundle `wall_time`, empty `CombineBundles` list, or malformed bundle structure / invalid Causal Tree operation. |
| `prefix_mismatch` | Supplied ticket ID (with valid `<PREFIX>-<RAW_SUFFIX>` syntax), comment ID (with valid `<PREFIX>-<RAW_TICKET_SUFFIX>-<c|C><RAW_COMMENT_SUFFIX>` syntax), or `bundle.prefix` differs from the target workspace's permanent prefix. |
| `already_exists` | `Init` invoked on a directory that already contains an initialized workspace. |
| `storage_error` | Filesystem I/O failure, missing or non-directory `root_dir`/`start_dir`, non-directory `.np` file or uninitialized/corrupted `.np/` directory on `DiscoverWorkspace` or `Open`, non-directory `.np` file or non-empty uninitialized/corrupted `.np/` directory on `Init`, corrupted or tampered persisted workspace data, unsupported workspace or bundle version, operation on a closed handle, `op_id` collision with differing semantic content during restore or merge, or lock-contention timeout. |

**CORE-ERR-002:** Every structured error MUST include its error category, a non-empty descriptive message, and applicable structured context (such as offending field name, conflicting `ticket_id` list, or expected and actual prefixes). Error values MUST NEVER include any `claim_token`.

**CORE-ERR-003:** Input validation MUST complete before mutating any durable or local workspace state: a rejected call MUST leave the workspace observably unchanged.

**CORE-ERR-004:** Unless an operation contract specifies a specialized validation order (specifically `CORE-ENV-001`, `CORE-ENV-003`, `CORE-CRDT-007`, `CORE-CRDT-008`, `CORE-CRDT-012`, and `CORE-DIAG-001`), when multiple failure conditions apply to a single call, `core` MUST evaluate and report them in the following deterministic default precedence order:

1.  Closed handle, unsupported format/bundle version, or storage/I/O unavailability (`storage_error`);
2.  Input syntax, RFC 9839, and parameter validation (`validation_error`);
3.  Prefix matching on ticket IDs or bundles (`prefix_mismatch`);
4.  Target ticket existence (`not_found`);
5.  Domain preconditions (such as state-transition validity, hierarchy checks, self-relationship checks where `source_id == target_id`, label-filter guardrails, or required `child_mode`) (`validation_error`);
6.  Local claim authorization and conflict checks (`claim_conflict`).

**Note:** Secret bearer tokens (`claim_token`) are intentionally excluded from `CORE-TYPE-002` syntax validation and are compared solely as opaque secrets at their authorization step (`claim_conflict`), avoiding token format-oracle leakage.

### Determinism, Time, and Randomness

**CORE-DET-001:** When a caller supplies an explicit clock or reference timestamp on `Open` (or on `Diagnose`), `core` MUST validate that every observed timestamp is at or after `1970-01-01T00:00:00Z` — validating fixed/static timestamps immediately on `Open` or `Diagnose` and validating dynamic clocks on each operational read without requiring `Open` to sample a dynamic clock, failing with `validation_error` before mutating state — and MUST use that supplied UTC time (floored to whole milliseconds per `CORE-TYPE-014`) for all `created_at`, `wall_time`, `claimed_at`, Hybrid Logical Clock physical time (`CORE-CRDT-003`), and diagnostic inactivity calculations, producing reproducible timestamps and inactivity findings across repeated runs with identical inputs and clock progression. When no clock is supplied, `core` MUST default to the host system's current UTC wall-clock time.

**CORE-DET-003:** Generated `claim_token` values and workspace `replica_id` values MUST NOT be reproducible or seedable. Each MUST be drawn from an unpredictable cryptographic randomness source carrying at least 128 bits of entropy such that prior or future values cannot be predicted or recovered from observed values, and each MUST be formatted as a non-empty printable non-whitespace ASCII string (`0x21`–`0x7E`; at least 22 characters when base64url-encoded, 26 characters when base32-encoded, or 32 characters when hex-encoded). Over any sample of 10,000 generated values of a given kind, zero collisions MUST occur and every value MUST satisfy its documented ASCII syntax and minimum encoded length.

**CORE-DET-004:** Generated 5-character Crockford's Base32 `TicketID` suffixes MUST NOT be sequential or seedable and MUST be drawn from an unpredictable randomness source across all 32^5 (33,554,432) valid suffixes, retrying automatically on collision with any non-deleted or previously deleted (tombstoned) ticket in the workspace (`CORE-TICKET-002`). Over any sample of 1,000 tickets created in an empty workspace, every generated suffix MUST satisfy `CORE-TYPE-004` with zero collisions, and the empirical distribution across the 32 alphabet symbols MUST show no fixed-character bias (chi-square goodness-of-fit test over the 5,000 generated characters at significance level α = 0.001).

**CORE-DET-005:** Generated 6-character Crockford's Base32 `CommentID` suffixes MUST NOT be sequential or seedable and MUST be drawn from an unpredictable randomness source across all 32^6 (1,073,741,824) valid suffixes, retrying automatically on collision with any existing `comment_id` on the target ticket (`CORE-TICKET-023`). Over any sample of 1,000 comments created on a ticket, every generated `comment_id` MUST satisfy `CORE-TYPE-018` with zero collisions, and the empirical distribution across the 32 alphabet symbols MUST show no fixed-character bias (chi-square goodness-of-fit test over the 6,000 generated characters at significance level α = 0.001).

### Concurrency, Atomicity, and Resource Ownership

**CORE-CONC-001:** Multiple threads within a process and multiple independent OS processes MUST be able to open and operate on the same `.np/` workspace concurrently without corrupting durable state or local claims. Every open handle MUST observe updated workspace metadata (`replica_id`, Hybrid Logical Clock, durable operations, and local claims) persisted by other handles or processes, including after `Reset` or `RestoreBundle`.

**CORE-CONC-002:** Concurrent invocations of `ClaimByID` targeting the same ticket, or concurrent invocations of `ClaimNextReady` targeting the same workspace, MUST execute atomically such that at most one caller succeeds in claiming any given ticket; all losing callers MUST either receive a distinct ready ticket (for `ClaimNextReady` when another ready ticket exists) or fail cleanly (`claim_conflict` for `ClaimByID`, `not_found` for `ClaimNextReady`).

**CORE-CONC-003:** Every single-ticket and multi-ticket mutating operation — explicitly including `CreateTicket` (with labels and optional `claim: true`), `UpdateTicket`, `TransitionState` (single-ticket, `fail_on_claimed` cascade, and `skip_claimed` cascade), `CloseCompleted`, `BatchUndefer`, `DeleteTicket` (`delete`, `detach`, and `dangling`), `AddRelationship`, `RemoveRelationship`, `SetLabel`, `RemoveLabel`, `PropagateLabel`, `AddComment`, `ApplyFix`, `RestoreBundle`, `MergeBundle`, `MergeWorkspace`, and `Reset` — MUST execute atomically: upon failure or unexpected termination, the workspace MUST observe either the complete committed change or the exact prior state, never a partially applied mutation.

**CORE-CONC-004:** When a workspace operation encounters lock contention from another concurrent writer, `core` MUST wait up to the configured lock-contention timeout (defaulting to a finite positive duration; supplying a non-positive timeout `<= 0` on `Open` MUST fail with `validation_error`) and, if the lock cannot be acquired within that bound, MUST fail with `storage_error` without modifying workspace state rather than deadlocking indefinitely.

**CORE-CONC-005:** All data structures returned by `core` MUST be owned independently by the caller (mutations made by the caller to returned objects MUST NOT corrupt internal workspace state). Closing a workspace handle MUST release all filesystem locks and handles owned by that handle.

### Compatibility and Portability

**CORE-COMPAT-001:** `core` MUST track a Semantic Versioning 2.0.0 version for its library contract and an integer `bundle_version` (`1` for this specification). Opening a workspace or restoring/merging a bundle whose format or `bundle_version` exceeds the version supported by the implementation MUST fail cleanly with `storage_error` rather than silently dropping fields or misinterpreting operations.

**CORE-COMPAT-002:** Every language binding of `core` MUST preserve the exact behavioral semantics, validation rules, error categories, readiness tokens, and CRDT reduction outcomes specified in this document, while mapping pseudocode operation names, parameter lists, optional/nullable partial-update inputs, and structured error values to idiomatic constructs of the host language.


## 8. Public API Behavioral Contracts

### 8.1 Workspace Operations

#### `Init`

**CORE-ENV-001:** `Init(root_dir, prefix)` MUST first validate `prefix` (1–10 uppercase ASCII letters, `CORE-TYPE-003`, failing with `validation_error` before filesystem I/O). It MUST then verify that `root_dir` is an existing directory (failing with `storage_error` otherwise), that `<root_dir>/.np` is not an existing non-directory file (`storage_error`), and that `<root_dir>/.np/` is not a non-empty uninitialized or corrupted directory (`storage_error`; an existing empty `<root_dir>/.np/` directory MAY be initialized cleanly). On success, `Init` MUST create a new local project tracking workspace rooted at `<root_dir>/.np/` configured with the permanent `prefix`, generate an unpredictable workspace `replica_id` (`CORE-DET-003`), and initialize an empty ticket set with zero active claims.

**CORE-ENV-002:** If `<root_dir>/.np/` already contains an initialized workspace, `Init` MUST fail with `already_exists` without modifying existing workspace data.

#### `DiscoverWorkspace`

**CORE-ENV-003:** `DiscoverWorkspace(start_dir, optional_prefix, optional_override_path)` MUST first validate `optional_prefix` when provided (`CORE-TYPE-003`, failing with `validation_error` before filesystem I/O), and then resolve and return the canonical absolute path to the target `.np` directory (`<project>/.np`) according to the following rules:

1.  If `optional_override_path` is provided, the operation MUST inspect only that explicit workspace path (accepting either the `.np/` directory itself or its immediate parent project directory). If no `.np` entry exists at that path, it MUST fail with `not_found`; if an existing `.np` entry is a non-directory file or an uninitialized (empty or non-empty), unreadable, corrupted, or incompatible `.np/` directory, it MUST fail with `storage_error`. If `optional_prefix` is also provided and does not match the workspace's prefix, it MUST fail with `prefix_mismatch`.
2.  If `optional_override_path` is absent, `core` MUST verify that `start_dir` is an existing directory (failing with `storage_error` otherwise). When `optional_prefix` is absent, the operation MUST walk upward from `start_dir` through successive parent directories to the filesystem root, failing with `storage_error` if it encounters a non-directory file named `.np` or an uninitialized (empty or non-empty), corrupted, or incompatible `.np/` directory, returning the first initialized `.np` directory path encountered, or failing with `not_found` if none exists.
3.  If `optional_override_path` is absent and `optional_prefix` (`CORE-TYPE-003`) is provided (whether supplied directly or extracted by the caller from a ticket identifier), the operation MUST walk upward from `start_dir` to the filesystem root, failing with `storage_error` if any encountered `.np` entry is a non-directory file or an uninitialized (empty or non-empty), corrupted, or incompatible `.np/` workspace, skipping every readable initialized `.np/` workspace whose prefix does not match `optional_prefix`, and returning the canonical absolute path to the first `.np` directory whose prefix matches. It MUST fail with `not_found` only after inspecting the filesystem root without finding a matching workspace.

**Rationale:** Developers and coding agents routinely operate inside nested repositories or sub-projects that each maintain their own `.np/` workspace; skipping non-matching prefixes during upward traversal prevents cross-level lookups from stalling on an inner project's database, while surfacing corrupted workspaces immediately instead of silently hiding them.

#### `Open` and `Close`

**CORE-ENV-004:** `Open(workspace_path, optional_options)` MUST accept either a `.np/` workspace directory or its immediate parent project directory, open an initialized workspace handle, verify workspace readability, format version compatibility, and storage integrity, and accept optional configuration including a caller-supplied clock (`CORE-DET-001`) and a lock-contention timeout (`CORE-CONC-004`). If no `.np` entry exists at `workspace_path`, `Open` MUST fail with `not_found`; if an existing `.np` entry is a non-directory file or an uninitialized (empty or non-empty), unreadable, corrupted, tampered, or incompatible `.np/` directory, `Open` MUST fail with `storage_error`.

**CORE-ENV-005:** `Close()` on an open workspace handle MUST release all associated resources and locks and MUST be idempotent when invoked more than once. Invoking any workspace operation on a closed handle MUST fail with `storage_error`.

#### `WorkspaceInfo`

**CORE-ENV-006:** `WorkspaceInfo()` MUST return the canonical absolute path to the workspace `.np` directory (`<project>/.np`), the permanent `prefix`, the workspace `replica_id`, and the supported contract and bundle versions without mutating workspace state.

#### `Reset`

**CORE-ENV-007:** Retired.

**CORE-ENV-008:** Retired.

**CORE-ENV-009:** `Reset()` MUST atomically clear all durable operations, tickets, internal deletion markers (tombstones), comments, relationships, audit history, and active local claims, generate a fresh `replica_id` (`CORE-DET-003`), reset the Hybrid Logical Clock (`CORE-CRDT-003`) to `(0, 0)`, and preserve the workspace's permanent `prefix`.

**Note:** `Reset` is a destructive administrative primitive; any confirmation prompts, token guards, or safety workflows are the responsibility of applications calling `core`.

### 8.2 Ticket Lifecycle and Field Operations

#### Shared Ticket Mutation Rules

**CORE-TICKET-005:** Editing ticket fields (`title`, `description`, `acceptance_criteria`, `priority`), updating `parent`, managing `labels`, adding `comments`, and adding or removing relationships MUST succeed whether the ticket is unclaimed or actively claimed, without requiring any `claim_token`.

**CORE-TICKET-006:** On any local mutation that sets a non-empty `parent` (`CreateTicket` or `UpdateTicket`), `core` MUST verify all of the following preconditions (following `CORE-HIER-001`–`003`) and reject violations with `validation_error` (or `not_found` when `parent` does not exist):

1.  `parent` MUST identify a non-deleted ticket in the same workspace.
2.  `parent` MUST have a defined hierarchy depth under `CORE-HIER-003` (rejecting any `parent` whose upward chain is dangling or cyclic with `validation_error`).
3.  `parent` MUST NOT equal the ticket's own `ticket_id` and MUST NOT be a descendant of the ticket (preventing parent cycles).
4.  The resulting depth of the ticket and every non-deleted descendant in its subtree MUST NOT exceed 5 (`depth(parent) + subtree_height(ticket) <= 5`, where a leaf ticket has `subtree_height = 1`).

**Note:** Local mutations enforce `CORE-TICKET-006`, whereas a CRDT merge can introduce a parent cycle, depth greater than 5, or a dangling parent; `CORE-HIER-003`, `CORE-READY-003`, Section 8.7, and Section 8.8 define how those post-merge states are represented and repaired. Detaching a dangling or cyclic ticket (`parent = null`) or reparenting it onto a valid depth-anchored ticket is permitted by `CORE-TICKET-006`.

**CORE-TICKET-007:** Ticket states MUST be independent by default: `core` MUST NOT reject a state transition on a ticket merely because its parent or descendants are in another state.

**CORE-TICKET-025:** Idempotent no-op mutations — specifically `AddRelationship` on an already-active edge, `RemoveRelationship` on an absent edge, `RemoveLabel` on an absent key, `SetLabel` with the identical exact `key` and exact `value` already stored on the ticket, and `UpdateTicket` where every supplied field in `patch` already equals the ticket's current exact value (including clearing an already-empty nullable field such as `description: null` when `""`, `acceptance_criteria: null` when `""`, or `parent: null` when absent) — MUST be evaluated only after all `CORE-ERR-004` Steps 1–5 validation and domain preconditions (including `CORE-TICKET-006` hierarchy preconditions) pass, and MUST then succeed without emitting any durable `Operation`, without advancing the Hybrid Logical Clock (`CORE-CRDT-003`), and without adding entries to `GetHistory` or resetting `stale_deferred` age (`CORE-DIAG-001`). A `SetLabel` call that changes only the casing of an existing `LabelKey` (for example, `env:prod` to `Env:prod`) MUST emit a `label_set` operation updating the stored key casing.

#### `CreateTicket`

**CORE-TICKET-001:** `CreateTicket(input)` MUST require a valid `title` and `author`, accept optional `description` (default empty), `acceptance_criteria` (default empty), `priority` (default `P2`), `initial_state` (`open` or `deferred`; default `open`), optional `parent`, optional `labels` (rejecting duplicate ASCII case-folded keys within `input.labels` with `validation_error`), and optional `claim` boolean (default `false`), persist the new ticket atomically, and return `{ticket, optional_claim_token}` where `ticket` carries complete current ticket fields and computed readiness (`CORE-READY-001`) and `optional_claim_token` is absent when `claim` is `false`. Supplying `initial_state` equal to `closed` MUST be rejected with `validation_error`.

**CORE-TICKET-002:** `CreateTicket` MUST generate a unique `TicketID` for the workspace's `Prefix` whose 5-character suffix does not collide with any non-deleted ticket or any previously deleted (tombstoned) ticket in the workspace, retrying generation on collision.

**CORE-TICKET-003:** When `CreateTicket` is invoked with `claim: true`, `core` MUST atomically create the ticket and acquire an active local claim on it for the supplied `author`, returning the newly issued secret `claim_token` and the newly created `ticket` (reflecting `claimed: true` and `reasons_not_ready` per `CORE-READY-001`–`003`) in the creation response with no observable window in which the ticket is visible as unclaimed.

#### `UpdateTicket`

**CORE-TICKET-004:** `UpdateTicket(ticket_id, patch, author)` MUST apply partial-update semantics to a non-deleted ticket without requiring an active claim and return the updated `Ticket` (including computed readiness per `CORE-READY-001`):

1.  An empty `patch` (containing zero fields to update) MUST fail with `validation_error`.
2.  Fields omitted (absent) from `patch` MUST remain unchanged.
3.  Explicitly clearing nullable fields (`description`, `acceptance_criteria`, or `parent`) MUST clear those fields to empty or absent respectively.
4.  Non-nullable fields (`title`, `priority`) MUST reject explicit clear/null attempts with `validation_error`.
5.  If `ticket_id` does not exist (including deleted tickets), `UpdateTicket` MUST fail with `not_found`.

#### `TransitionState`

**CORE-TICKET-008:** Single-ticket state transitions (`TransitionState(ticket_id, target_state, author, options)`, returning `{transitioned_ids, skipped_claimed_ids}` per `CORE-TICKET-011`) MUST enforce the following transition rules:

| Current State | Allowed Target States | Additional Requirements |
| --- | --- | --- |
| `open` | `deferred`, `closed` | `closed` requires non-whitespace `closing_reason` |
| `deferred` | `open`, `closed` | `closed` requires non-whitespace `closing_reason` |
| `closed` | _(none)_ | Any transition away from `closed` MUST fail with `validation_error` |

Transitioning a ticket to its own current state MUST fail with `validation_error`. Supplying a non-empty `closing_reason` when `target_state` is not `closed` MUST fail with `validation_error` (an explicit empty string `""` is treated as absent on non-close transitions).

**CORE-TICKET-009:** Closing a ticket (`open` → `closed` or `deferred` → `closed`) MUST require a valid `closing_reason` (`CORE-TYPE-013`) and MUST atomically transition the ticket to `closed` and append a comment on that ticket whose body is `closing_reason` and whose author and timestamp match the closure operation.

**CORE-TICKET-010:** Every state transition on a claimed ticket MUST require presenting the ticket's active secret `claim_token`; if missing or mismatched, the transition MUST fail with `claim_conflict` without mutating state. On a successful transition of a claimed ticket, `core` MUST release the local claim by default unless the caller explicitly sets `retain_claim: true`, in which case the claim MUST remain active with the same `claim_token`. On an unclaimed ticket, passing `retain_claim: true` MUST fail with `validation_error` and passing a `claim_token` MUST fail with `claim_conflict`; otherwise, an unclaimed ticket MUST transition without any `claim_token`.

**CORE-TICKET-011:** `TransitionState` MUST support an opt-in `cascade: true` mode implementing the uniform same-state cascade rule (following `CORE-HIER-001` and `CORE-HIER-002`): starting from the root ticket transitioning from pre-transition state _S_ to target state _T_, `core` MUST traverse downward through direct non-deleted children, transitioning each child currently in state _S_ to _T_ and continuing into its children, while **stopping descent** at any child whose current state is not _S_ (leaving that child and its entire subtree untouched). When cascading to `closed`, the supplied `closing_reason` MUST be recorded atomically as a comment on every ticket closed by the cascade. The operation MUST return `{transitioned_ids, skipped_claimed_ids}` with both lists sorted by canonical `ticket_id` ascending.

**CORE-TICKET-012:** Cascading state transitions MUST support two explicit `claim_mode` values for targeted descendants:

1.  `fail_on_claimed` (default): if any targeted descendant encountered during cascade traversal holds an active local claim, the entire cascade MUST fail atomically with `claim_conflict`, reporting all claimed descendants across the full state-_S_ cascade subtree (without stopping descent beneath claimed descendants) sorted by canonical `ticket_id` and modifying zero tickets.
2.  `skip_claimed`: when traversal encounters a targeted descendant holding an active local claim, `core` MUST skip that descendant, **stop descending** beneath it (leaving the claimed descendant and its subtree untouched), and record the skipped descendant's `ticket_id` in `skipped_claimed_ids`, while transitioning the root ticket (subject to `CORE-TICKET-010`) and all remaining unblocked unclaimed branches.

#### `CloseCompleted`

**CORE-TICKET-013:** `CloseCompleted(author, closing_reason, optional_label_filters, claim_mode, dry_run)` MUST validate `author`, `closing_reason`, and any supplied `optional_label_filters` (`CORE-TYPE-017`, even when `dry_run: true`), default `claim_mode` to `fail_on_claimed`, and perform a single-pass selection of all non-deleted `open` tickets whose computed `reasons_not_ready` already contains `descendants_closed` (`CORE-READY-003`) prior to the call (and matching `optional_label_filters` per `CORE-TYPE-017` if supplied). When `dry_run: true`, `claim_mode` has no effect and the operation MUST return `{candidate_ids, claimed_ids}` (both sorted by canonical `ticket_id`, where `candidate_ids` contains all matched completed parent tickets and `claimed_ids` is the claimed subset of `candidate_ids`) without failing on claims or mutating workspace state. When `dry_run: false`, it MUST atomically close matching tickets with `closing_reason`, applying `claim_mode` (`fail_on_claimed` fails atomically with `claim_conflict` if any matched ticket is claimed; `skip_claimed` closes unclaimed matches and skips claimed matches), and return `{closed_ids, skipped_claimed_ids}` sorted by canonical `ticket_id`.

#### `BatchUndefer`

**CORE-TICKET-014:** `BatchUndefer(author, target_selector, optional_cascade, claim_mode)` MUST require an exclusive non-empty `target_selector` — either a non-empty list of explicit `ticket_id` values or a non-empty list of repeatable label filters (`CORE-TYPE-017`, failing with `validation_error` if both, neither, or an empty list is supplied) — and default `claim_mode` to `fail_on_claimed`. When explicit `ticket_id` values are supplied, `core` MUST deduplicate them against pre-operation state, failing with `not_found` if any ID is missing or deleted and with `validation_error` if any selected ticket is not currently in state `deferred`. When label filters match zero `deferred` tickets, `BatchUndefer` MUST succeed with `{undeferred_ids: [], skipped_claimed_ids: []}`. Otherwise, it MUST atomically transition matching `deferred` tickets to `open` (applying `CORE-TICKET-011` and `CORE-TICKET-012` when `optional_cascade: true`), enforce `claim_mode` (`fail_on_claimed` or `skip_claimed`, per `CORE-TICKET-012`) for any claimed targeted tickets, and return `{undeferred_ids, skipped_claimed_ids}` sorted by canonical `ticket_id`. Under `optional_cascade: true` and `claim_mode: "skip_claimed"`, every directly selected (explicit ID or label-matched) unclaimed `deferred` ticket MUST still undefer and cascade independently even if one of its ancestors was skipped due to a claim.

#### `DeleteTicket`

**CORE-TICKET-015:** `DeleteTicket(ticket_id, author, optional_claim_token, optional_child_mode)` MUST permit deleting a non-deleted ticket in any state (`open`, `deferred`, or `closed`). If `ticket_id` does not exist, it MUST fail with `not_found`. If the target ticket holds an active claim and `optional_claim_token` is absent or does not match, or if the target ticket is unclaimed and a non-absent `optional_claim_token` is supplied, `DeleteTicket` MUST fail with `claim_conflict` without mutating state. If the target ticket is a leaf (zero non-deleted children), any valid `optional_child_mode` MAY be supplied and MUST be ignored cleanly (an invalid `optional_child_mode` token MUST still fail with `validation_error`). On success, `DeleteTicket` MUST return `{ticket_id, deleted_ids, detached_ids, dangling_ids, applied_child_mode}`:

1.  `ticket_id`: the canonical `ticket_id` of the deleted target ticket.
2.  `deleted_ids`: all permanently deleted canonical `ticket_id` values sorted by canonical `ticket_id` ascending (always containing `ticket_id`, plus all deleted descendants when `applied_child_mode` is `delete`).
3.  `detached_ids`: direct non-deleted child canonical `ticket_id` values whose `parent` was cleared, sorted by canonical `ticket_id` ascending (populated when `applied_child_mode` is `detach`; empty `[]` otherwise).
4.  `dangling_ids`: direct non-deleted child canonical `ticket_id` values left pointing to the deleted parent, sorted by canonical `ticket_id` ascending (populated when `applied_child_mode` is `dangling`; empty `[]` otherwise).
5.  `applied_child_mode`: `"delete"`, `"detach"`, or `"dangling"` when the target ticket had one or more non-deleted children; `null` when the target ticket was a leaf (even if a valid `optional_child_mode` was supplied and ignored).

**CORE-TICKET-016:** When deleting a ticket that has one or more non-deleted children, `DeleteTicket` MUST require an explicit `child_mode` (failing with `validation_error` if omitted) and MUST behave according to the selected mode (following `CORE-HIER-001` and `CORE-HIER-002`):

1.  `delete`: atomically mark the target ticket and every non-deleted descendant (terminating safely on cycles) as permanently deleted (tombstoned), recording one independent deletion operation per ticket. If any non-deleted descendant holds an active local claim, the operation MUST fail atomically with `claim_conflict` (reporting the claimed descendant `ticket_id` values sorted by canonical `ticket_id`) without modifying any ticket or claim.
2.  `detach`: clear `parent` on every direct non-deleted child (converting each into a root ticket — succeeding even when a child is claimed, per `CORE-TICKET-005`) and mark the target ticket as permanently deleted (tombstoned).
3.  `dangling`: mark only the target ticket as permanently deleted (tombstoned), leaving every direct child untouched with its existing `parent` reference (causing those children to report `ancestor_missing`).

**CORE-TICKET-017:** Once a ticket is deleted, it MUST NOT appear as a ticket record, graph node, or active `blocked_by` or `related_to` endpoint in any ticket listing, detail view, search result, ready or blocked queue, tree, graph, tally, or relationship query (a deleted ID MAY remain visible solely as a dangling `parent` reference or immutable payload in another ticket's `GetHistory`), and any subsequent read, update, transition, comment, relationship, claim, or delete targeting its `ticket_id` MUST fail with `not_found`. Any local claim held on a deleted ticket MUST be removed atomically upon deletion. Internal CRDT deletion markers (tombstones) and audit records MUST remain preserved behind the scenes so deleted tickets cannot reappear during merges or have their identifiers reused.

### 8.3 Relationship and Label Operations

#### `AddRelationship` and `RemoveRelationship`

**CORE-TICKET-018:** `AddRelationship(source_id, rel_type, target_id, author)` and `RemoveRelationship(source_id, rel_type, target_id, author)` MUST support directional blocking relationships (`blocked_by`, with `blocks` accepted as its exact inverse where `AddRelationship(A, "blocks", B)` is equivalent to `AddRelationship(B, "blocked_by", A)`) and symmetric informational relationships (`related_to`, where `A related_to B` implies `B related_to A`). Both operations MUST fail with `validation_error` if `source_id` equals `target_id` and with `not_found` if either ticket does not exist (`CORE-ERR-004`).

**CORE-TICKET-019:** Adding a `blocked_by` or `blocks` relationship MUST succeed even when it introduces a cycle in the blocking dependency graph (cycle detection is surfaced by `Diagnose` in Section 8.8). Adding an already-active relationship or removing an absent relationship MUST succeed idempotently without duplicating edges or emitting new CRDT operations (`CORE-TICKET-025`).

**CORE-TICKET-020:** When a ticket is deleted (locally or through a CRDT merge), `core` MUST emit only the deletion operation for that ticket and MUST NOT mutate unrelated tickets to remove edges. Any `blocked_by` or `related_to` relationship targeting a deleted ticket MUST be treated as inactive and MUST be omitted from all user-visible relationship views and readiness blocking calculations.

#### `SetLabel` and `RemoveLabel`

**CORE-TICKET-021:** `SetLabel(ticket_id, key, value, author)` MUST validate `key` (`CORE-TYPE-011`) and `value` (`CORE-TYPE-012`) and attach `key:value` to the non-deleted ticket. If the ticket already carries a label matching `key` ASCII case-insensitively, `SetLabel` MUST replace its value (subject to `CORE-TICKET-025`) so at most one value exists per case-folded key on any ticket. `RemoveLabel(ticket_id, key, author)` MUST remove the label matching `key` ASCII case-insensitively (succeeding idempotently as a no-op per `CORE-TICKET-025` if absent).

#### `PropagateLabel`

**CORE-TICKET-022:** `PropagateLabel(parent_id, key, author)` MUST verify that `parent_id` exists (`not_found` otherwise) and carries a label matching `key` ASCII case-insensitively (`validation_error` if absent on `parent_id`), then set that exact stored `key:value` pair (using `parent_id`'s stored key casing and value) on every non-deleted descendant of `parent_id` (following `CORE-HIER-001` and `CORE-HIER-002`) that does not already carry the same key-value pair under `CORE-TYPE-015` and `CORE-TYPE-016` (thus skipping descendants whose label differs only in key casing), returning `{updated_ids, skipped_ids}` with both lists sorted by canonical `ticket_id`.

### 8.4 Comment and Audit History Operations

#### `AddComment`

**CORE-TICKET-023:** `AddComment(ticket_id, body, author)` MUST append an immutable comment carrying a unique canonical `CommentID` (`CORE-TYPE-018`, `CORE-DET-005`) prefixed with the target ticket's canonical `ticket_id` (`<ticket_id>-c<6-char>`, retrying automatically on collision with any existing `comment_id` on that ticket), `author`, UTC `created_at` timestamp, and validated `body` (`CORE-TYPE-013`) to any non-deleted ticket — including `open`, `deferred`, and `closed` tickets — without requiring a claim, and MUST return the created comment record `{comment_id, author, body, created_at}`. Comments MUST NOT be editable or individually deletable.

#### `GetHistory`

**CORE-TICKET-024:** Every durable mutation affecting a ticket — creation, per-field update, state transition, relationship addition or removal (`blocked_by`, `blocks`, and `related_to`), label set or removal, comment addition, and deletion — MUST be recorded in the ticket's immutable audit history with `op_id`, `author`, UTC `wall_time`, event type (`op_type`), and structured authored payload details. For two-ticket relationships, both endpoints MUST reflect the addition or removal in their respective histories (`GetHistory(A)` records `blocked_by B` while `GetHistory(B)` records the inverse `blocks A`; both `GetHistory(A)` and `GetHistory(B)` record symmetric `related_to`). `GetHistory(ticket_id)` MUST return all audit entries for a non-deleted ticket in deterministic operation-stamp order (`CORE-CRDT-004`) and MUST exclude strictly local claim acquisitions, releases, and breaks.

**Note:** Because a multi-field `UpdateTicket` emits one `field_update` operation per changed field (`CORE-CRDT-002`) and concurrent `A related_to B` + `B related_to A` operations are distinct durable events, each emitted operation appears as its own deterministic history entry.

### 8.5 Local Claim Operations

#### Shared Claim Rules and Integrity Protection

**CORE-CLAIM-001:** Any non-deleted ticket (`open`, `deferred`, or `closed`) MUST be claimable. An active local claim reserves a ticket for work (removing an `open` ticket from the ready queue and requiring its secret `claim_token` for state transitions, deletion, or explicit release); at most one active local claim MAY exist on a given ticket at any moment. Claim authorization on state transitions, deletion, and release MUST validate only `claim_token` and MUST NOT require the calling operation's `author` to match the claim's `claim_author` (enabling orchestrator-to-worker claim handoff while attributing durable mutations to the caller's supplied `author`).

**CORE-CLAIM-002:** Claims MUST remain strictly local to the workspace in which they are acquired, MUST NOT expire automatically based on elapsed time, and MUST be excluded from bundles, merges, and audit history.

**CORE-CLAIM-007:** A `claim_token` MUST be revealed solely in the direct return value of the operation that created the claim (`ClaimByID`, `ClaimNextReady`, or `CreateTicket` with `claim: true`). Every read-only operation, error message, diagnostic finding, audit history entry, and bundle MUST omit or redact all `claim_token` values, while read-only ticket views MUST continue to expose non-secret claim metadata (`claimed`, `claim_author`, and `claimed_at` when claimed).

**CORE-CLAIM-008:** Implementations SHOULD persist active `claim_token` values only in a non-reversible form so that inspecting persisted workspace files directly cannot recover an active token.

**Example:** An implementation can store a cryptographic one-way digest (such as SHA-256 or SHA-512) of each `claim_token` alongside the claim's `author` and `claimed_at`, verifying presented tokens by hashing the input and comparing digests in constant time.

**CORE-CLAIM-009:** Implementations SHOULD inhibit or detect out-of-band modification of persisted workspace data (both durable ticket operations and local claim state), reporting detected tampering as `storage_error` on `Open` and handle-based operations, and as an `error`-severity `workspace_integrity` finding in `Diagnose` (`CORE-DIAG-001`).

**Example:** An implementation can maintain keyed message authentication codes (HMACs derived from an application secret and per-workspace salt) over durable operation records and local claim state — updated atomically with every write and verified on read — or wrap persisted workspace files in authenticated encryption.

#### `ClaimByID`

**CORE-CLAIM-003:** `ClaimByID(ticket_id, author, optional_label_filters)` MUST verify that `ticket_id` exists (failing with `not_found` otherwise), that the ticket satisfies any supplied `optional_label_filters` (`CORE-TYPE-017`, failing with `validation_error` if any filter fails to match), and that the ticket does not already hold an active claim (failing with `claim_conflict` if claimed). On success, it MUST atomically create a local claim with a fresh unpredictable secret `claim_token` (`CORE-DET-003`), `author`, and UTC `claimed_at` timestamp, returning `{claim_token, ticket, author, claimed_at}` with `ticket` reflecting `claimed: true` and updated `reasons_not_ready`.

#### `ClaimNextReady`

**CORE-CLAIM-004:** `ClaimNextReady(author, optional_label_filters)` MUST atomically select and claim the next non-deleted ticket whose `ready` is `true` and that satisfies `optional_label_filters` (`CORE-TYPE-017`), ordered by:

1.  `priority` highest urgency first (`P0` before `P1`, `P2`, `P3`, `P4`);
2.  canonical `ticket_id` ascending (unsigned UTF-8 byte order).

If no matching ready ticket exists, `ClaimNextReady` MUST fail with `not_found`. On success, it MUST return `{claim_token, ticket, author, claimed_at}` with the newly claimed ticket reflecting `claimed: true` and `claimed` in `reasons_not_ready`.

#### `ReleaseClaim`

**CORE-CLAIM-005:** `ReleaseClaim(ticket_id, claim_token)` MUST verify that `ticket_id` exists (`not_found` otherwise), that the ticket holds an active claim (`claim_conflict` if unclaimed), and that `claim_token` matches the active claim token (`claim_conflict` if mismatched), then atomically remove the local claim.

#### `BreakClaim`

**CORE-CLAIM-006:** `BreakClaim(ticket_id)` MUST verify that `ticket_id` exists (`not_found` otherwise) and, without requiring any `claim_token`, remove any active local claim on that ticket, returning whether an active claim was broken (and, if so, the prior claim's `author` and `claimed_at`, without revealing the `claim_token`).

**Note:** `BreakClaim` is a library-level operator recovery primitive intended for human or administrative tools when a session crashes or loses its claim token; agent-facing tools omit it.

### 8.6 Query, Search, Structural View, and Tally Operations

#### `GetTicket`

**CORE-QUERY-001:** `GetTicket(ticket_id)` MUST return the full current state of a non-deleted ticket (failing with `not_found` if absent or deleted), including `id`, `title`, `description`, `acceptance_criteria`, `priority`, `state`, `author` (the creating author from the earliest `ticket_create` operation), `parent`, `labels` (sorted by lowercase ASCII case-folded key ascending in unsigned ASCII byte order), `created_at`, computed `ready` and `reasons_not_ready`, redacted claim metadata (`claimed`, `claim_author`, `claimed_at`), active relationships (`blocked_by`, `blocks`, `related_to`, omitting deleted targets and each sorted by canonical `ticket_id` ascending), chronological `comments` (`CORE-CRDT-005`), and `child_count` (count of direct non-deleted children).

#### `ListTickets`

**CORE-QUERY-002:** `ListTickets(filter)` MUST return all non-deleted tickets matching every supplied filter criterion under AND semantics, supporting optional filters on `states` (empty or omitted means unfiltered), repeatable `labels` (`CORE-TYPE-017`), `priorities` (empty or omitted means unfiltered), `parent` (including root-only selection; a valid same-prefix unknown or deleted `parent` ID returns `[]` even if non-deleted tickets retain that deleted ID as a dangling parent per `CORE-HIER-001`, while malformed or cross-prefix IDs fail per `CORE-TYPE-005` and `CORE-ERR-004`), `claimed` boolean, `ready` boolean, and `author` (matching the creating author per `CORE-TYPE-015` and `CORE-TYPE-016`). Unless a caller requests another sort, results MUST be ordered in deterministic default ticket order: `priority` (`P0`–`P4`, highest urgency first), then canonical `ticket_id` ascending (unsigned UTF-8 byte order).

**Note:** `ListTickets` and `GetTicket` expose plain, history-less current ticket state free of CRDT metadata and tombstones, providing the direct foundation for application-level `export` workflows.

#### `ListReady`

**CORE-QUERY-003:** `ListReady(optional_label_filters)` MUST return all non-deleted tickets whose computed `ready` is `true` and that match `optional_label_filters` (`CORE-TYPE-017`), ordered identically to `ClaimNextReady` (`CORE-CLAIM-004`).

#### `ListBlocked`

**CORE-QUERY-004:** `ListBlocked(optional_label_filters)` MUST return all non-deleted `open` tickets whose `reasons_not_ready` contains `blocked` or `ancestor_blocked` (`CORE-READY-003`) and that match `optional_label_filters` (`CORE-TYPE-017`), in deterministic default ticket order (`CORE-QUERY-002`), returning for each ticket its sorted deduplicated `direct_blocker_ids` (unresolved `open` or `deferred` direct blockers, excluding `closed` and deleted tickets) and `inherited_blocker_ids` (unresolved `open` or `deferred` blockers inherited from `open` ancestors, excluding `closed` and deleted tickets and excluding any ID already in `direct_blocker_ids`).

#### `SearchTickets`

**CORE-QUERY-005:** `SearchTickets(query, options)` MUST validate `query` (`CORE-TYPE-002`, failing with `validation_error` if empty or whitespace-only), default `include_comments` to `false`, and strictly enforce all supplied `states` and repeatable `labels` (`CORE-TYPE-017`) filters under AND semantics, non-deleted ticket visibility, and `include_comments` scope (when `include_comments: false`, tickets matching only in comments MUST NOT be returned). Every non-deleted ticket satisfying the filters that contains trimmed `query` as an exact ASCII-case-insensitive whole-word match (bounded at both ends by the start or end of text or by any code point outside Unicode General Category `L`, `N`, and `_`) in `title`, `description`, or `acceptance_criteria` (or in a comment body when `include_comments: true`) MUST be included in the results. Additional text-matching behavior (such as substring matching, stemming, full-text tokenization, or semantic/vector retrieval) and relevance ranking are implementation-defined.

#### `SearchComments`

**CORE-QUERY-006:** `SearchComments(query, scope)` MUST validate `query` (`CORE-TYPE-002`, failing with `validation_error` if empty or whitespace-only) and search comment bodies across non-deleted tickets matching all supplied scope filters under AND semantics: optional `ticket_id`, `author` (matching the **comment author** per `CORE-TYPE-015` and `CORE-TYPE-016`), repeatable `labels` (`CORE-TYPE-017`), `parent_id` (direct non-deleted children of `parent_id`), `tree_root_id` (the ticket and all non-deleted descendants per `CORE-HIER-001` and `CORE-HIER-002`), and `related_to_id` (non-deleted tickets directly connected to `related_to_id` via 1-hop `related_to`, excluding `related_to_id` itself). If any explicitly supplied `ticket_id`, `parent_id`, `tree_root_id`, or `related_to_id` does not exist or is deleted, `SearchComments` MUST fail with `not_found`. Every comment satisfying the scope whose body contains trimmed `query` as an exact ASCII-case-insensitive whole-word match (using the word-boundary rule of `CORE-QUERY-005`) MUST be returned; broader matching and ranking are implementation-defined (when not ranked by relevance, tie-breaking uses `(created_at, ticket_id, comment_id)` ascending). Each result MUST identify the parent `ticket_id` and full comment record.

#### `ListLabels`

**CORE-QUERY-007:** `ListLabels()` MUST return every distinct lowercase ASCII case-folded label key currently attached to at least one non-deleted ticket (ordered by lowercase ASCII key in unsigned ASCII byte order), paired with its distinct values and usage counts partitioned by state (`open`, `deferred`, `closed`) — ordered by total usage count (`open + deferred + closed`) descending and then unsigned UTF-8 byte order on value ascending.

#### `GetRelationshipSummary`

**CORE-QUERY-008:** `GetRelationshipSummary()` MUST return all active relationships across non-deleted tickets grouped into three deterministic categories:

1.  `hierarchies`: connected parent-child trees (and any post-merge cyclic/dangling parent components containing at least one parent edge), omitting standalone parentless leaf tickets, ordered by each component's smallest canonical non-deleted member `ticket_id`.
2.  `blocking_chains`: weakly connected components of active `blocked_by` edges (preserving DAG structure and flagging `blocker_cycle` whenever any directed cycle exists over active `blocked_by` edges in the component — including cycles passing through `closed` tickets, distinct from `CORE-DIAG-001`'s non-closed health check), ordered by each component's smallest canonical `ticket_id`.
3.  `related_clusters`: connected components of active symmetric `related_to` edges, each listing its member `ticket_id`s in canonical order and ordered by each cluster's smallest canonical `ticket_id`.

#### `GetTicketTree`

**CORE-QUERY-009:** `GetTicketTree(ticket_id, expand_siblings)` MUST return the focused ancestry chain and full non-deleted descendant subtree of `ticket_id` (failing with `not_found` if absent or deleted), terminating safely on any post-merge parent cycle (`CORE-HIER-001`, `CORE-HIER-002`) and explicitly flagging any cycle termination or dangling parent at the top of the ancestry chain. Downward descendant traversal of `ticket_id` (and of any expanded sibling subtree) MUST initialize its `visited` set with all tickets already present in the ancestry chain (including `ticket_id`) so cycle members shown as ancestors are never duplicated as descendants. Siblings are computed only for nodes below the top node of the ancestry chain — the top node itself (whether a root, a dangling-parent node, or a cycle-terminated top ancestor) MUST NOT list siblings. When `expand_siblings` is `false` (default), siblings along the ancestry path MUST appear as compact summaries; when `expand_siblings` is `true`, sibling subtrees MUST be fully expanded. Children and siblings at every level MUST be ordered in deterministic default ticket order (`CORE-QUERY-002`).

**CORE-QUERY-010:** Retired.

#### `GetDescendantProgress`

**CORE-QUERY-011:** `GetDescendantProgress(ticket_id)` MUST return counts of non-deleted descendants of `ticket_id` (following `CORE-HIER-001` and `CORE-HIER-002`) partitioned by state (`open`, `deferred`, `closed`), total non-deleted descendant count, and a `descendants_closed` boolean equal to `true` if and only if `total > 0` and `open == 0` and `deferred == 0` (regardless of `ticket_id`'s own state; failing with `not_found` if `ticket_id` does not exist).

#### `GetGraph`

**CORE-QUERY-012:** `GetGraph()` MUST return the complete active relationship graph of non-deleted tickets, consisting of:

1.  `nodes`: all non-deleted tickets ordered by canonical `ticket_id` ascending (carrying `id`, `title`, `priority`, `state`, `ready`, and `claimed`; dangling `parent` target IDs MUST NOT appear in `nodes`).
2.  `edges`: all active `parent` edges (`source_id = child_id`, `target_id = parent_id`, including dangling `parent` edges explicitly flagged with `dangling: true`), all active directional `blocked_by` edges (`source_id = blocked_ticket_id`, `target_id = blocker_ticket_id`, omitting deleted targets), and exactly **one** canonical edge `(min(A, B), max(A, B))` per active symmetric `related_to` pair (omitting deleted endpoints), ordered by `(edge_type, source_id, target_id)` ascending.

#### `GetTally`

**CORE-QUERY-013:** `GetTally()` MUST return aggregate workspace counts over all non-deleted tickets: total count, counts by state (`open`, `deferred`, `closed`), `ready` count, total `claimed` count across all states, and counts for every condition token in `reasons_not_ready` (all 10 `open` tokens from `CORE-READY-003` plus `deferred` and `closed`, with `0` for absent tokens; `reasons_not_ready["claimed"]` counts claimed `open` tickets only).

#### `GetComment`

**CORE-QUERY-014:** `GetComment(comment_id)` MUST parse and normalize `comment_id` per `CORE-TYPE-019` (failing with `validation_error` on invalid syntax and `prefix_mismatch` when the prefix differs from the workspace's permanent prefix, obeying `CORE-ERR-004` precedence). Using the normalized owning `ticket_id` (`<PREFIX>-<TICKET_SUFFIX>`), `core` MUST verify that the owning ticket exists and is not deleted (failing with `not_found` if absent or permanently deleted) and locate the matching comment on that ticket (failing with `not_found` if no comment with the normalized `comment_id` exists). On success, `GetComment` MUST return `{ticket_id, comment}` where `ticket_id` is the owning canonical `TicketID` and `comment` is the full comment record `{comment_id, author, body, created_at}` preserving stored strings verbatim (`CORE-TYPE-001`) and omitting any `claim_token` (`CORE-CLAIM-007`).

### 8.7 Bundle and Merge Operations

#### Canonical Logical Causal Tree Bundle and CRDT Reduction Model

**CORE-CRDT-001:** A canonical logical `Bundle` — the portable, implementation-neutral, CRDT-fidelity representation of a workspace's durable state — MUST consist of:

1.  `bundle_version`: integer contract version `1`.
2.  `prefix`: the workspace's permanent `Prefix`.
3.  `operations`: a set of immutable `Operation` records forming one single rooted, acyclic, single-parent **Causal Tree** for the entire workspace, rooted at the workspace's implicit virtual root `∅` (scoped to `prefix`). Every `ticket_create` operation attaches directly to `∅` via `causal_parent: null`, and every other operation attaches via `causal_parent` to exactly one earlier operation targeting the same `ticket_id`. The set represents every durable mutation in the workspace, including internal deletion markers (tombstones), and contains zero local claim records.

**Note:** Using an implicit virtual workspace root `∅` rather than a stored root operation lets independently initialized same-prefix workspaces unify seamlessly into one single Causal Tree when merged — even in the rare event of a `TicketID` suffix collision, where both `ticket_create` operations simply appear as sibling children of `∅`. Within each ticket's subtree, `causal_parent` identifies the specific earlier operation that the new mutation semantically acts upon (for example, the winning value of that field or the exact `label_set` being removed), not merely the most recent chronological write on the ticket.

**CORE-CRDT-002:** Every `Operation` record in a `Bundle` MUST carry:

1.  `op_id`: a globally unique non-empty printable non-whitespace ASCII (`0x21`–`0x7E`) identifier for this operation.
2.  `causal_parent`: `null` (absent, attaching to the implicit workspace root `∅`) if and only if `op_type` is `ticket_create`; otherwise, the `op_id` of exactly one earlier `Operation` targeting the same `ticket_id`. Where the table below references a ticket's canonical `ticket_create` `op_id`, it means the `ticket_create` operation for that `ticket_id` having the smallest operation stamp (`CORE-CRDT-004`).
3.  `replica_id`: the originating workspace's non-empty printable non-whitespace ASCII (`0x21`–`0x7E`) replica identifier.
4.  `hlc`: a Hybrid Logical Clock pair `(physical_ms, logical_counter)` pairing millisecond wall-clock time (`physical_ms`, a non-negative integer count of milliseconds since `1970-01-01T00:00:00Z`) with a non-negative causal tie-breaking `logical_counter`.
5.  `wall_time`: UTC instant at or after `1970-01-01T00:00:00Z` at whole-millisecond precision (`CORE-TYPE-014`) when the operation was authored.
6.  `author`: validated `Author` (`CORE-TYPE-010`).
7.  `ticket_id`: canonical `TicketID` (`CORE-TYPE-004`) matching the bundle's `prefix`.
8.  `op_type` and typed `payload` drawn strictly from the table below:

| `op_type` | `causal_parent` Rule | Required Payload Fields | Semantics |
| --- | --- | --- | --- |
| `ticket_create` | `null` (attaches to implicit workspace root `∅`) | `title`, `description`, `acceptance_criteria`, `priority` (canonical `P0`–`P4`), `state` (`open` or `deferred`), `parent` (optional canonical `TicketID` != `ticket_id`, or `null`) | Creates the ticket, establishes `created_at = wall_time`, and records initial writes for all 5 scalar fields (`parent = null` if omitted) and initial state. Initial labels supplied to `CreateTicket` are emitted as atomic `label_set` operations (ordered by lowercase ASCII case-folded key ascending in unsigned ASCII byte order) immediately following `ticket_create`. |
| `field_update` | Current winning `op_id` for `field` (or canonical `ticket_create`) | `field` (`"title"`, `"description"`, `"acceptance_criteria"`, `"priority"`, or `"parent"`), `value` (valid canonical typed value; clearing `description` or `acceptance_criteria` emits `""`; clearing `parent` emits `null`) | Updates one scalar field at this operation's stamp. A multi-field `UpdateTicket` emits one `field_update` per changed field in canonical order (`title`, `description`, `acceptance_criteria`, `priority`, `parent`). |
| `state_set` | Current winning state `op_id` (canonical `ticket_create` or winning `state_set` per `CORE-CRDT-005`) | `state` (`open`, `deferred`, or `closed`) | Transitions ticket state at this operation's stamp. Closing a ticket emits `state_set("closed")` followed atomically by `comment_add` (for `closing_reason`). |
| `ticket_delete` | Current winning state `op_id` (canonical `ticket_create` or winning `state_set` per `CORE-CRDT-005`) | `observed_leaf_ops` (non-empty deduplicated list, sorted ascending in unsigned ASCII byte order, of all current leaf `op_id`s in this ticket's local Causal Tree subtree at deletion time) | Permanently marks the ticket as deleted (tombstone). `observed_leaf_ops` records every branch tip known locally when the delete was authored so merges can distinguish prior synced edits from concurrent edits without altering single-parent tree edges. |
| `label_set` | Winning surviving `label_set` `op_id` for ASCII case-folded `key` (or canonical `ticket_create` if absent) | `key`, `value` | Attaches or replaces label `key:value`. If multiple concurrent surviving `label_set` leaves existed for that key, `SetLabel` emits `label_set` on the winning leaf followed atomically by one `label_remove` child on each non-winning surviving leaf (recording each retired leaf's stored `key`) in `causal_parent` `op_id` ascending order. |
| `label_remove` | A surviving `label_set` `op_id` for ASCII case-folded `key` | `key` (recording the retired `label_set` node's stored `key`) | Deletes the referenced `label_set` node. `RemoveLabel` emits one `label_remove` child on each currently surviving `label_set` leaf for that key (recording each retired leaf's stored `key`) in `causal_parent` `op_id` ascending order. |
| `rel_add` | Canonical `ticket_create` `op_id` | `rel_type` (`blocked_by` or `related_to`), `target_id` (canonical `TicketID` != `ticket_id`) | Adds a relationship edge from `ticket_id` to `target_id`. `AddRelationship(source_id, "related_to", target_id)` MUST emit `rel_add` with `ticket_id = source_id` and `target_id = target_id`. |
| `rel_remove` | A surviving `rel_add` `op_id` for that edge | `rel_type` (`blocked_by` or `related_to`), `target_id` (canonical `TicketID` != `ticket_id`) | Deletes the referenced `rel_add` node. `RemoveRelationship` emits one `rel_remove` child on each currently surviving `rel_add` leaf for that edge (for symmetric `related_to`, on whichever endpoint's subtree owns each surviving `rel_add`) in `(ticket_id, causal_parent)` ascending order. |
| `comment_add` | Canonical `ticket_create` `op_id` | `comment_id` (canonical `CommentID` per `CORE-TYPE-018` whose embedded `ticket_id` equals `op.ticket_id`), `body` | Appends an immutable comment and establishes `created_at = wall_time`. |

Multi-ticket atomic operations (`TransitionState(cascade)`, `CloseCompleted`, `BatchUndefer`, `DeleteTicket("delete")`, `PropagateLabel`, and `ApplyFix`) MUST emit their per-ticket operations in canonical `ticket_id` ascending order (`ApplyFix` MUST emit `field_update(parent=null)` before `comment_add` on each ticket; `DeleteTicket("detach")` MUST emit direct-child `field_update(parent=null)` operations in ascending child `ticket_id` order followed by `ticket_delete` on the parent).

**CORE-CRDT-003:** Every workspace MUST initialize its Hybrid Logical Clock (a monotonically advancing `(physical_ms, logical_counter)` clock; simplified variant without a bounded wall-clock drift rejection) to `(0, 0)` and advance it according to the following rules (rejecting any bundle operation whose `physical_ms` or `logical_counter` is negative with `validation_error`):

1.  **Local write:** Every emitted `Operation` — including each individual operation emitted within a multi-operation atomic call, in the canonical emission order specified in `CORE-CRDT-002` — MUST advance the local HLC sequentially: given previous HLC `(prev_ms, prev_c)` and current clock milliseconds `now_ms`, compute `next_ms = max(prev_ms, now_ms)`; if `next_ms == prev_ms`, set `next_c = prev_c + 1`, else set `next_c = 0`.
2.  **Remote operation integration (`MergeBundle` or `RestoreBundle`):** On `RestoreBundle`, start from `local = (0, 0)`. If zero new operations are integrated, leave `local` unchanged (leaving HLC at `(0, 0)` on an empty `RestoreBundle`, or leaving the prior workspace HLC unchanged on an idempotent `MergeBundle`). Otherwise, given previous local HLC `(local_ms, local_c)`, maximum remote HLC `(rem_ms, rem_c)` across newly integrated operations, and current clock milliseconds `now_ms`, compute `next_ms = max(local_ms, rem_ms, now_ms)`. If `next_ms == local_ms` and `next_ms == rem_ms`, set `next_c = max(local_c, rem_c) + 1`; else if `next_ms == local_ms`, set `next_c = local_c + 1`; else if `next_ms == rem_ms`, set `next_c = rem_c + 1`; else set `next_c = 0`.

**CORE-CRDT-004:** For total deterministic ordering across all implementations, every operation MUST be ordered by its 4-tuple **operation stamp** `(hlc.physical_ms, hlc.logical_counter, replica_id, op_id)`, compared lexicographically using integer order on `physical_ms` and `logical_counter` and unsigned UTF-8 byte order on `replica_id` and `op_id`.

**CORE-CRDT-005:** Given any valid set of operations for a `prefix`, every implementation MUST reduce that set to the exact same materialized ticket state according to the following deterministic Causal Tree rules:

1.  **Existence and Deletion (Monotonic Tombstone):** A ticket is known if at least one `ticket_create` operation targets its `ticket_id`. If any `ticket_delete` operation targets its `ticket_id`, the ticket is permanently deleted (tombstoned). `created_at` and creating `author` come from the `ticket_create` operation with the smallest operation stamp for that `ticket_id`.
2.  **Scalar Fields (Per-Field Last-Write-Wins):** For each scalar field (`title`, `description`, `acceptance_criteria`, `priority`, `parent`) independently, the active value MUST be the value written by the operation with the greatest operation stamp among all `ticket_create` and `field_update` operations that assign or clear that field (where `ticket_create` with absent `parent` writes `parent = null`, and a `null` value for `description` or `acceptance_criteria` reduces to `""`).
3.  **Lifecycle State (Monotonic Lattice with Last-Write-Wins):** If any `ticket_delete` operation exists for the ticket, it is deleted. Otherwise, if any `state_set` operation with `state = "closed"` exists for the ticket, the active state MUST be `closed` and the winning state `op_id` is the `state_set("closed")` operation with the **smallest** operation stamp (`CORE-CRDT-004`). Otherwise, the active state MUST be the state (`open` or `deferred`) from the winning state operation having the greatest operation stamp among all `ticket_create` and `state_set` operations for that ticket.
4.  **Labels (Causal Tree Add-Wins with Per-Key Last-Write-Wins):** A `label_set` node for ticket `T` and ASCII case-folded key _K_ _survives_ if and only if it has **no child** (`label_set` or `label_remove`) targeting the same ASCII case-folded key _K_ in `T`'s subtree. If one or more `label_set` nodes survive for `(T, K)`, the label MUST be present with the `(key, value)` of the surviving `label_set` node having the greatest operation stamp; otherwise, the label MUST be absent.
5.  **Blocking Relationships (`blocked_by`, Causal Tree Add-Wins):** A `rel_add` node with `rel_type = "blocked_by"` survives if and only if it has **no `rel_remove` child** in its ticket's subtree. An ordered pair `(ticket_id, target_id)` is present in CRDT state if and only if at least one `rel_add` node for `(ticket_id, target_id)` survives, and is exposed in user-visible views if and only if both `ticket_id` and `target_id` are non-deleted tickets.
6.  **Informational Relationships (`related_to`, Causal Tree Add-Wins):** A `rel_add` node with `rel_type = "related_to"` survives if and only if it has **no `rel_remove` child** in its ticket's subtree. An unordered pair `{A, B}` is present in CRDT state if and only if at least one `rel_add` node for `{A, B}` (in either `A`'s or `B`'s subtree) survives, and is exposed in user-visible views if and only if both `A` and `B` are non-deleted tickets.
7.  **Comments (Grow-Only Set):** Active comments for a non-deleted ticket MUST be the union of all `comment_add` operations for that ticket, deduplicated by `comment_id` (if two distinct `op_id`s share the same `comment_id`, the operation with the smallest operation stamp wins), ordered by `(parsed UTC wall_time, hlc.physical_ms, hlc.logical_counter, replica_id, op_id)` ascending.
8.  **Audit History (Grow-Only Set):** Audit history for a ticket `T` MUST be derived deterministically from the union of all durable operations whose `ticket_id` is `T` (including `comment_add`) together with every `rel_add` and `rel_remove` operation whose `target_id` is `T` (projecting `blocked_by` targeting `T` as `blocks <op.ticket_id>` and `related_to` targeting `T` as `related_to <op.ticket_id>`), ordered by operation stamp ascending, with zero claim events.

**Note:** Because each `label_remove` and `rel_remove` attaches directly to the exact `label_set` or `rel_add` node it observed, a concurrent add on another replica has no remove child and naturally survives ("add-wins") without needing version vectors or multi-parent DAG edges.

#### `CreateBundle`

**CORE-CRDT-006:** `CreateBundle()` MUST return a complete, consistent `Bundle` containing `bundle_version: 1`, the workspace's `prefix`, and every durable `Operation` in the workspace (including internal deletion markers and `causal_parent` links), while excluding all strictly local claims.

#### `RestoreBundle`

**CORE-CRDT-007:** `RestoreBundle(bundle)` MUST validate `bundle` before mutating workspace state in the following deterministic order:

1.  Unsupported `bundle_version` MUST fail with `storage_error`.
2.  Invalid `bundle.prefix` MUST fail with `validation_error`; valid `bundle.prefix` differing from the workspace's permanent `prefix` MUST fail with `prefix_mismatch`.
3.  Every `Operation` MUST satisfy `CORE-TYPE-002`–`014` and `CORE-CRDT-002` — failing with `validation_error` on any violation, including: invalid `op_id`/`replica_id` (must be non-empty printable non-whitespace ASCII `0x21`–`0x7E`), invalid `comment_add.payload.comment_id` (must be a canonical `CommentID` per `CORE-TYPE-018` whose embedded `ticket_id` equals `op.ticket_id`), negative HLC components, `wall_time` prior to `1970-01-01T00:00:00Z`, non-canonical `TicketID` or `Priority`, `ticket_id` or payload `target_id` or non-null `parent` not matching `bundle.prefix`, `parent == ticket_id` in `ticket_create` or `field_update`, non-null `title`/`priority` violations in `field_update`, `state == "closed"` in `ticket_create`, `ticket_id == target_id` in `rel_add`/`rel_remove`, invalid `ticket_delete.payload.observed_leaf_ops` (must be a non-empty deduplicated list, sorted ascending in unsigned ASCII byte order, of existing non-`ticket_delete` `op_id`s targeting the same `ticket_id`, with `ticket_delete.causal_parent` equal to or a Causal Tree ancestor of at least one listed `op_id`), or any Causal Tree structural violation. Specifically, `bundle.operations` MUST form an acyclic single-parent Causal Tree rooted at the implicit workspace root `∅`, with every non-null `causal_parent` present in `bundle.operations`, targeting the same `ticket_id`, and obeying per-`op_type` parent constraints:
    - `ticket_create`: `causal_parent` MUST be `null`;
    - `field_update(field)`: `causal_parent` MUST reference a `ticket_create` or a `field_update` for the same `field`;
    - `state_set`: `causal_parent` MUST reference a `ticket_create` or a `state_set` whose `state != "closed"`;
    - `ticket_delete`: `causal_parent` MUST reference a `ticket_create` or a `state_set`;
    - `label_set(key)`: `causal_parent` MUST reference a `ticket_create` or a `label_set` with matching ASCII case-folded `key`;
    - `label_remove(key)`: `causal_parent` MUST reference a `label_set` with matching ASCII case-folded `key`;
    - `rel_add`, `comment_add`: `causal_parent` MUST reference a `ticket_create`;
    - `rel_remove(rel_type, target_id)`: `causal_parent` MUST reference a `rel_add` with matching `(rel_type, target_id)`.
4.  Duplicate `op_id` values within `bundle.operations` carrying non-identical semantic content (comparing all fields, parsed UTC `wall_time`, and `observed_leaf_ops`) MUST fail with `storage_error`; identical duplicates are deduplicated.

On validation success, `RestoreBundle` MUST atomically replace the workspace's durable state with the exact operation set and reduced state of `bundle`, clear all active local claims, generate a fresh unpredictable `replica_id` (`CORE-DET-003`), and update the workspace Hybrid Logical Clock from `(0, 0)` per `CORE-CRDT-003`.

#### `MergeBundle`

**CORE-CRDT-008:** `MergeBundle(bundle, optional_options)` MUST accept an optional `dry_run` boolean (default `false`) and MUST validate `bundle` identically to `CORE-CRDT-007` (with the sole relaxation that an incoming operation's `causal_parent` and any entry in `ticket_delete.payload.observed_leaf_ops` MAY resolve against either `bundle.operations` or the target workspace's existing operations). If `bundle.prefix` does not equal the target workspace's `prefix`, `MergeBundle` MUST fail with `prefix_mismatch` without modifying the target workspace. When `dry_run` is `true`, `MergeBundle` MUST execute all validation and duplicate `op_id` conflict checks, compute the merged state in memory, and return the exact same `MergeReport` (`CORE-CRDT-010`) that `dry_run: false` would return while leaving durable operations, the workspace HLC, materialized ticket state, and local claims completely unmodified. Otherwise (`dry_run: false`), `MergeBundle` MUST atomically:

1.  Compute the set union of the target workspace's existing operations and `bundle.operations`, deduplicated by `op_id` (if two operations share the same `op_id` with non-identical semantic content, fail with `storage_error` without modifying the workspace).
2.  Advance the target workspace's Hybrid Logical Clock per `CORE-CRDT-003`.
3.  Recompute the materialized state strictly according to `CORE-CRDT-005` while leaving all existing local claims on surviving target tickets intact (removing a local claim only if the merged state permanently deletes that ticket).

**CORE-CRDT-009:** `MergeBundle` MUST be mathematically commutative, associative, and idempotent with respect to durable ticket state: for any self-contained same-prefix bundles _A_, _B_, and _C_ (or any bundles valid in both orders), merging _A_ then _B_ MUST yield the exact same materialized ticket state, audit history, and operation set as merging _B_ then _A_; merging an already-integrated bundle a second time MUST add zero operations and leave durable state and HLC unchanged.

**CORE-CRDT-010:** `MergeBundle` MUST NEVER abort merely because concurrent edits produce a parent cycle, hierarchy depth exceeding 5, a dangling parent, a rare `TicketID` suffix collision, or competing edits to the same ticket. Instead, `MergeBundle` MUST always converge (committing when `dry_run: false`, or previewing without mutating when `dry_run: true`) and return a `MergeReport` containing:

1.  `operations_added`: count of newly integrated distinct operations (`newly_integrated = deduplicated(bundle.operations) \ pre_merge_ops`).
2.  `operations_already_present`: count of distinct deduplicated incoming `op_id`s from `bundle.operations` that were already present in `pre_merge_ops`.
3.  `operations_local_only`: count of distinct operations in `pre_merge_ops` not present in the incoming operation set (`pre_merge_ops \ deduplicated(bundle.operations)`).
4.  `structural_anomalies`: list of all persistent structural anomalies present after the merge (`parent_cycle`, `depth_exceeded`, `dangling_parent`, computed per `CORE-HIER-001`–`003`), each entry carrying `{anomaly_type, ticket_ids}` with sorted affected `ticket_id` lists, emitting at most one aggregated entry each for `dangling_parent` and `depth_exceeded` (matching `CORE-DIAG-002`) and one entry per disjoint `parent_cycle`, ordered by `(anomaly_type, first_ticket_id)`.
5.  `conflicts`: deterministic list of concurrent conflicts detected between `pre_merge_ops` and `newly_integrated`, emitting at most one entry per `(ticket_id, category, field_or_key)` ordered by `(ticket_id, category, field_or_key)` (with `null` sorting before strings):
    - `ticket_id_collision`: pre-merge target holds a `ticket_create` for `ticket_id` (`local_op` = smallest-stamp pre-merge `ticket_create`) and `newly_integrated` contains a distinct `ticket_create` for the same `ticket_id` (`incoming_op` = smallest-stamp newly integrated `ticket_create`), with `field_or_key: null`.
    - `superseded_by_delete`: define a non-delete operation `op` on `ticket_id` as _observed by deletion_ if `op.op_id` equals or is a Causal Tree ancestor of at least one `op_id` in any post-merge `ticket_delete.payload.observed_leaf_ops` on `ticket_id`. Emit `superseded_by_delete` (`field_or_key: null`) if either: (a) pre-merge `ticket_id` had no `ticket_delete`, `newly_integrated` contains a `ticket_delete` (let `incoming_op` be the earliest newly integrated `ticket_delete`), and `pre_merge_ops` contains at least one non-delete operation on `ticket_id` not observed by deletion (`local_op` = greatest-stamp such pre-merge op); or (b) pre-merge `ticket_id` already had a `ticket_delete` (let `local_op` be the earliest pre-merge `ticket_delete`), and `newly_integrated` contains at least one non-delete operation on `ticket_id` not observed by deletion (`incoming_op` = greatest-stamp such newly integrated op).
    - `superseded_by_close`: on a post-merge non-deleted ticket, emit `superseded_by_close` (`field_or_key: null`) if either: (a) pre-merge `ticket_id` was non-closed with winning state operation `W_local`, `newly_integrated` contains a `state_set("closed")` (let `incoming_op` be the earliest newly integrated `state_set("closed")`), and `W_local` is a `state_set` (`open` or `deferred`) that is not a Causal Tree ancestor of `incoming_op` (`local_op = W_local`); or (b) pre-merge `ticket_id` was already closed (let `local_op` be the earliest pre-merge `state_set("closed")`), and `newly_integrated` contains a `state_set` (`open` or `deferred`) that is not a Causal Tree ancestor of `local_op` (`incoming_op` = greatest-stamp such newly integrated `state_set`). Legal non-state edits on closed tickets (such as comments, fields, or labels) MUST NOT trigger `superseded_by_close`.
    - `concurrent_field_write`: on a post-merge non-deleted ticket and scalar field (`field_or_key` = field name), the pre-merge winning op `local_op` and the greatest-stamp newly integrated op `incoming_op` for that field are distinct, not both `ticket_create` operations (colliding creates are reported solely via `ticket_id_collision`), and neither is a Causal Tree ancestor of the other (regardless of whether both operations wrote the same value).
    - `concurrent_state_write`: on a post-merge non-deleted, non-closed ticket (`field_or_key: null`), the pre-merge winning state op `local_op` and the greatest-stamp newly integrated state op `incoming_op` are distinct, not both `ticket_create` operations (colliding creates are reported solely via `ticket_id_collision`), and neither is a Causal Tree ancestor of the other (regardless of whether both operations wrote the same state).
    - `concurrent_label_write`: on a post-merge non-deleted ticket and lowercase ASCII case-folded label key (`field_or_key` = lowercase ASCII key), a pre-merge `label_set` and a newly integrated `label_set` **both survive in the post-merge Causal Tree** (`local_op` = greatest-stamp post-merge-surviving pre-merge `label_set`; `incoming_op` = greatest-stamp post-merge-surviving newly integrated `label_set`).

    Each conflict entry MUST identify `ticket_id`, `category`, `field_or_key` (`null` when not applicable), `local_op`, `incoming_op` (each carrying `op_id`, `author`, and `wall_time`), and `winner` (`"local"` or `"incoming"`):
    - for `ticket_id_collision`, `"local"` if `local_op` has the smaller 4-tuple operation stamp (`CORE-CRDT-004`, establishing the canonical `ticket_create`), else `"incoming"`;
    - for `superseded_by_delete`, the side carrying the `ticket_delete` (`"incoming"` in case (a), `"local"` in case (b));
    - for `superseded_by_close`, the side carrying the `state_set("closed")` (`"incoming"` in case (a), `"local"` in case (b));
    - for `concurrent_field_write`, `concurrent_state_write`, and `concurrent_label_write`, `"local"` if `local_op` has the greater 4-tuple operation stamp (`CORE-CRDT-004`, winning under `CORE-CRDT-005`), else `"incoming"`.

#### `MergeWorkspace`

**CORE-CRDT-011:** `MergeWorkspace(source_workspace, optional_options)` MUST perform a one-way deterministic merge (or `dry_run` preview when `optional_options.dry_run` is `true`) from `source_workspace` into the target workspace, producing the exact same observable durable state, local-claim preservation, error outcomes, and `MergeReport` as `MergeBundle(source_workspace.CreateBundle(), optional_options)`, while leaving `source_workspace` and its local claims completely unmodified. Merging a workspace into itself (the same canonical `.np` directory) MUST succeed as an idempotent no-op (`operations_added: 0`, `operations_local_only: 0`, `conflicts: []`). To prevent opposite-direction deadlocks during concurrent `A.MergeWorkspace(B)` and `B.MergeWorkspace(A)`, implementations MUST either snapshot `source_workspace` and release its read lock before acquiring a write lock on the target workspace, or acquire locks in canonical path order.

#### `CombineBundles`

**CORE-CRDT-012:** `CombineBundles(bundles)` MUST execute purely in memory without requiring or modifying any workspace, accepting an ordered list of one or more `Bundle` values (`[B_1, B_2, ..., B_n]`):

1.  An empty `bundles` list (`[]`) MUST fail with `validation_error`.
2.  Every bundle MUST satisfy `CORE-CRDT-007` validation in order (`storage_error` on unsupported `bundle_version`; `validation_error` on invalid `prefix`; `prefix_mismatch` if any bundle's valid `prefix` differs from `B_1.prefix`; `validation_error` on invalid operations or Causal Tree violations; `storage_error` on duplicate `op_id` values with non-identical semantic content within or across bundles). `B_1` MUST be validated as a self-contained Causal Tree (`CORE-CRDT-007`), while operations in `B_2` through `B_n` MAY resolve `causal_parent` and `observed_leaf_ops` against the union of all supplied bundles.
3.  On validation success, `CombineBundles` MUST return `{bundle, report}`, where `bundle` is the canonical merged `Bundle` (`bundle_version: 1`, `prefix: B_1.prefix`, `operations: deduplicated union across B_1..B_n`), and `report` is a `MergeReport` (`CORE-CRDT-010`) evaluated with `pre_merge_ops = deduplicated(B_1.operations)` and incoming operations equal to the deduplicated union of `B_2..B_n` (when `n == 1`, `operations_added: 0`, `operations_already_present: 0`, `operations_local_only: len(deduplicated(B_1.operations))`, `conflicts: []`, and `structural_anomalies` reflects `B_1`).

**Note:** Evaluating `report` relative to `B_1` against the combined union of `B_2..B_n` means `CombineBundles([A, B, C])` reports exactly what happens to `A` when everything after it is applied (equivalent to `CombineBundles([A, CombineBundles([B, C]).bundle])` whenever `B ∪ C` is self-contained), making both the merged `bundle` and `report` invariant to the ordering of `B_2..B_n`.

### 8.8 Diagnostics and Automated Fix Operations

#### `Diagnose`

**CORE-DIAG-001:** `Diagnose(workspace_path, options)` MUST be strictly read-only (mutating zero tickets, operations, or claims), accept a workspace path directly (either the `.np/` directory or its immediate parent project directory, without requiring a prior successful `Open`), accept an optional positive integer `stale_deferred_days` inactivity threshold (defaulting to `30` days, measured as `stale_deferred_days * 86,400` seconds; failing with `validation_error` if `<= 0`) and optional reference timestamp (defaulting to the current UTC wall-clock time; failing with `validation_error` if pre-1970) — validating both options before inspecting `workspace_path` — and return a structured report containing zero findings when the workspace is healthy or findings across three categories with fixed severities:

1.  **Integrity:**
    - `workspace_integrity` (`error`, `fixable: false`): missing, unreadable, corrupted, incompatible-version, data-format-invalid, or tampered workspace storage. When `workspace_integrity` fails such that ticket data cannot be read, `Diagnose` MUST return a single `workspace_integrity` finding (`fixable: false`) cleanly without aborting with an unhandled storage exception.
    - `non_open_parent_with_open_descendant` (`warning`): a non-deleted `closed` or `deferred` ticket that has at least one non-deleted `open` descendant (`CORE-HIER-001`, `CORE-HIER-002`).
    - `dangling_parent` (`error`): a non-deleted ticket whose `parent` references a deleted or unknown `ticket_id`.
    - `parent_cycle` (`error`): non-deleted tickets belonging strictly to a `parent` cycle (excluding non-cyclic descendants hanging off the cycle; 1 finding per disjoint cycle).
    - `depth_exceeded` (`error`): non-deleted tickets with defined hierarchy depth (`CORE-HIER-003`) greater than 5.
2.  **Dependency Graph Health:**
    - `blocker_cycle` (`error`): non-deleted, non-closed tickets participating in a `blocked_by` cycle (1 finding per non-trivial strongly connected component containing 2 or more tickets).
    - `ancestor_block` (`warning`): a non-deleted `open` ticket whose `reasons_not_ready` contains `ancestor_blocked` (`CORE-READY-003`).
    - `deferred_blocker` (`warning`): a non-deleted `open` ticket with a direct `blocked_by` edge targeting a non-deleted `deferred` ticket.
    - `closable_blocker` (`warning`): a non-deleted `open` ticket with a direct `blocked_by` edge targeting a non-deleted `open` ticket whose `reasons_not_ready` contains `descendants_closed` (`CORE-READY-003`).
    - `priority_inversion` (`warning`): a non-deleted non-closed child ticket (reporting the child `ticket_id`) whose `priority` has higher urgency (smaller numeric level, e.g., `P0` under `P2`) than its non-deleted non-closed parent ticket.
3.  **Lifecycle Hygiene:**
    - `closable_parent` (`info`): a non-deleted `open` ticket whose `reasons_not_ready` includes `descendants_closed` (`CORE-READY-003`).
    - `stale_deferred` (`info`): a non-deleted `deferred` ticket whose maximum `wall_time` (parsed UTC instant) across operations with `op.ticket_id == ticket.id` (intentionally counting only operations owned by `ticket.id`, excluding incoming relationship operations where `ticket.id` appears solely as `target_id`) is strictly older than `reference_time - stale_deferred_days * 86,400` seconds.

**CORE-DIAG-002:** Every diagnostic finding returned by `Diagnose` MUST include:

- `check_id`: stable machine-readable check identifier from `CORE-DIAG-001`.
- `category`: `integrity`, `graph_health`, or `lifecycle_hygiene`.
- `severity`: `error`, `warning`, or `info` matching `CORE-DIAG-001`.
- `ticket_ids`: affected `ticket_id` values sorted by canonical `ticket_id` ascending (empty for workspace-level checks).
- `message`: concise factual summary of the condition.
- `why_it_matters`: explanation of the operational or workflow impact.
- `remediation`: actionable next step for resolving the finding.
- `fixable`: boolean indicating whether a named automated remediation exists in `ApplyFix`.

For non-cycle checks, `Diagnose` MUST emit at most one finding per `check_id` aggregating all affected `ticket_ids`. Returned findings MUST be ordered deterministically by `(severity rank: error > warning > info, check_id ascending, first ticket_id ascending)`.

#### `ApplyFix`

**CORE-DIAG-003:** `ApplyFix(check_id, author, dry_run)` MUST validate `author` (`CORE-TYPE-010`, even when `dry_run: true` or zero findings exist), execute exactly one named, idempotent automated remediation identified by `check_id` on an open workspace handle, and MUST NOT provide a blanket "fix all" mode. Supported fixable checks MUST include at minimum (implementations MAY expose additional compatible fixable checks with `fixable: true` in `Diagnose`):

1.  `dangling_parent`: clears `parent` on every non-deleted ticket with a dangling `parent` reference and appends an audit comment recording the cleared `parent` ID.
2.  `parent_cycle`: breaks each disjoint `parent` cycle deterministically by clearing `parent` on the cycle member (strictly on the cycle, excluding non-cyclic hanging descendants) with the greatest canonical `ticket_id` and appending an audit comment recording the cleared `parent` ID.
3.  `depth_exceeded`: detaches each non-deleted ticket with defined depth 6 (`CORE-HIER-003`, clearing its `parent` so its subtree starts at depth 1, repeating until no ticket exceeds depth 5) and appends an audit comment recording the cleared `parent` ID.

When `dry_run: true`, `ApplyFix` MUST return `{applied_count: 0, modified_tickets}` listing the exact planned modifications (for the three mandatory parent-detaching checks, each entry carrying `{ticket_id, cleared_parent_id}`, and for optional extension checks carrying check-specific modification details including `ticket_id`, sorted by canonical `ticket_id`) without mutating workspace state. When `dry_run: false`, `ApplyFix` MUST apply the fix atomically, return `{applied_count, modified_tickets}` (with the same per-entry structure sorted by canonical `ticket_id`), and perform zero further mutations if invoked a second time consecutively (idempotency). Invoking `ApplyFix` with an unknown or non-fixable `check_id` MUST fail with `validation_error`.

### 8.9 Session Identity Operations

#### `GenerateSessionAuthor`

**CORE-DET-002:** `GenerateSessionAuthor(optional_seed)` MUST validate any supplied `optional_seed` (`CORE-TYPE-002`) and produce a valid `Author` string (`CORE-TYPE-010`). When `optional_seed` is provided (including the empty string `""` as a valid distinct seed), repeated invocations with the identical seed MUST return the identical `Author` string within an implementation, and over any sample of 100 distinct seeds, at least 50 distinct valid `Author` values MUST be produced. When `optional_seed` is absent, output MUST NOT be reproducible and each invocation MUST draw from an unpredictable randomness source such that over any sample of 100 unseeded invocations, at least 50 distinct valid `Author` values are produced.


## 9. Deliberate Omissions

- **Performance and Latency Targets:** Normative wall-clock latency, throughput, and memory bounds are intentionally omitted from this specification so conformance verification focuses on behavioral correctness, determinism, and concurrency safety across diverse hardware and language stacks.
- **Text Search Matching Strategy and Relevance Ranking:** Beyond enforcing structural filters/scopes, non-deleted visibility, and the exact ASCII-case-insensitive whole-word recall floor (`CORE-QUERY-005`, `CORE-QUERY-006`), the text-matching and ranking algorithm (such as substring search, full-text tokenization, BM25, or semantic/vector search) is intentionally left implementation-defined.
- **Non-ASCII Unicode Normalization and Case-Folding Equivalence:** Beyond preserving stored strings verbatim and enforcing the guaranteed exact-UTF-8 and ASCII case-insensitive comparison floor (`CORE-TYPE-015`, `CORE-TYPE-016`), whether an implementation applies NFC/NFD canonical equivalence or full versus simple Unicode case folding for non-ASCII characters is intentionally left optional.
- **Serialized Bundle Wire Format:** This specification defines the canonical logical `Bundle` and `Operation` data model; byte-level wire encoding for persisted bundles is governed by a separate bundle-format specification, while file naming and optional archive compression remain with calling applications.
- **Plain `export` / `import` Wire Format and External-Tracker Bridges:** Portable JSON interchange schemas, deduplication policies, and external-tracker importers (such as Jira, GitHub Issues, and Linear) belong to calling applications built over `core`'s standard read and write primitives.
- **Legacy Nitpicking Database Migration:** Migrating pre-specification Nitpicking databases and backups is excluded from `core`.
- **On-Disk Workspace Storage Layout:** Live `.np/` storage structure, indexing strategy, and file layout remain private to each implementation stack.
- **Boolean Label Query Expressions:** Label filtering supports repeatable AND-semantics exact (`key:value`) and key-presence (`key:*`) matches only; OR, NOT, and nested boolean label expressions are intentionally excluded.
- **Cross-Prefix Merging:** Merging bundles or workspaces initialized with different project prefixes is intentionally prohibited.


## 10. Referenced Resources

- **Crockford's Base32** — Douglas Crockford, _Base32 Encoding_ (no retrievable versioned specification exists; the complete 32-character alphabet and normalization rules are stated inline in `CORE-TYPE-004` and `CORE-TYPE-005`, with the deliberate departure that hyphens inside suffixes are not stripped).
- **RFC 3339** — _Date and Time on the Internet: Timestamps_, IETF RFC 3339 (July 2002), https://www.rfc-editor.org/rfc/rfc3339
- **RFC 9839** — _Unicode Character Repertoire Subsets_, IETF RFC 9839 (August 2025), https://www.rfc-editor.org/rfc/rfc9839
- **Semantic Versioning 2.0.0** — Tom Preston-Werner, _Semantic Versioning 2.0.0_, https://semver.org/spec/v2.0.0.html
- **The Unicode Standard** — Unicode Consortium, _The Unicode Standard, Version 16.0.0_ (September 2024), https://www.unicode.org/versions/Unicode16.0.0/
