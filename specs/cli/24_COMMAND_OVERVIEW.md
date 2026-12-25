# 24. Command Overview (Non-normative)

The table below summarizes both bare root invocations and all 45 commands defined in the command chapters ([`25_CMD_READY.md`](./25_CMD_READY.md) through [`36_CMD_VERSION.md`](./36_CMD_VERSION.md)). Thirty-five commands are available in both `nitpicking` and `nit`; ten administrative or destructive commands are available in `nitpicking` only.

| Command Group | Command | Availability | Summary |
| --- | --- | --- | --- |
| Root | `nitpicking` / `nit` | `nitpicking`, `nit` | Print operator (`nitpicking`) or plain-Markdown agent (`nit`) orientation and exit `0`. |
| Ready Queue | `ready` | `nitpicking`, `nit` | List ready leaf tickets in default or caller-specified order (optional `--label`, `--parent`, `--ancestors`, `--priority`, `--created-by`, `--order-by`). |
| Ticket | `ticket create` | `nitpicking`, `nit` | Create an `open` or `deferred` ticket with optional atomic `--claim`. |
| Ticket | `ticket show` | `nitpicking`, `nit` | Show complete current ticket detail, readiness, non-secret claim metadata, relationships, and comment summaries (`<ticket_id>`). |
| Ticket | `ticket update` | `nitpicking`, `nit` | Partially update ticket fields or `parent` (`<ticket_id>`) without requiring a claim. |
| Ticket | `ticket delete` | `nitpicking` | Permanently delete a ticket in any state with explicit child handling (`<ticket_id>`, `--children`, optional `--claim-token`). |
| Ticket | `ticket history` | `nitpicking`, `nit` | Show immutable operation-stamp audit history of durable mutations affecting a ticket (`<ticket_id>`). |
| Ticket | `ticket progress` | `nitpicking`, `nit` | Show non-deleted descendant counts by state and `descendants_closed` status (`<ticket_id>`). |
| State | `state close` | `nitpicking`, `nit` | Close an `open` or `deferred` ticket with a closing reason (`<ticket_id>`, optional `--claim-token`, `--retain-claim`, `--cascade`). |
| State | `state close-completed` | `nitpicking` | Preview (`--dry-run`) or single-pass batch-close open parent tickets whose descendants are all closed (optional `--reason`, `--label`, `--parent`, `--ancestors`, `--priority`, `--unclaimed`, `--created-by`, `--on-claimed`). |
| State | `state defer` | `nitpicking`, `nit` | Transition an `open` ticket to `deferred` (`<ticket_id>`, optional `--claim-token`, `--retain-claim`, `--cascade`, `--on-claimed`). |
| State | `state undefer` | `nitpicking`, `nit` | Transition a `deferred` ticket (`<ticket_id>`) or batch filter matches (`--label`, `--parent`, `--ancestors`, `--descendants`, `--priority`, `--unclaimed`, `--created-by`) to `open` (optional `--claim-token`, `--retain-claim`, `--cascade`, `--on-claimed`). |
| Claim | `claim list` | `nitpicking`, `nit` | List tickets holding active local claims with non-secret claim metadata (`claim_author`, `claimed_at`), omitting tokens (optional `--state`, `--label`, `--priority`, `--parent`, `--ancestors`, `--descendants`, `--ready` / `--not-ready`, `--created-by`, `--order-by`). |
| Claim | `claim acquire` | `nitpicking`, `nit` | Acquire an exclusive local claim on a specific ticket (`<ticket_id>`, optional guardrails `--label`, `--parent`, `--ancestors`, `--descendants`, `--state`, `--priority`, `--ready` / `--not-ready`, `--created-by`) and return its one-time secret `claim_token`. |
| Claim | `claim next` | `nitpicking`, `nit` | Atomically claim the first ready leaf ticket in default ticket order matching optional filters (`--label`, `--parent`, `--ancestors`, `--priority`, `--created-by`). |
| Claim | `claim release` | `nitpicking`, `nit` | Explicitly release an active local claim using `<ticket_id>` and `--claim-token`. |
| Claim | `claim break` | `nitpicking` | Force-release a stuck local claim on a ticket without its `claim_token` (`<ticket_id>`). |
| Query | `query list` | `nitpicking`, `nit` | List non-deleted tickets matching composable AND-semantics filters (including `--ancestors` and `--descendants`) in default or caller-specified order (`--order-by`). |
| Query | `query blocked` | `nitpicking`, `nit` | List open blocked tickets with direct and inherited unresolved blocker IDs in default or caller-specified order (optional `--label`, `--parent`, `--ancestors`, `--descendants`, `--priority`, `--claimed` / `--unclaimed`, `--created-by`, `--order-by`). |
| Query | `query closable` | `nitpicking`, `nit` | List open non-leaf tickets whose `reasons_not_ready` contains `descendants_closed` in default or caller-specified order (optional `--label`, `--parent`, `--ancestors`, `--priority`, `--claimed` / `--unclaimed`, `--created-by`, `--order-by`). |
| Query | `query search` | `nitpicking`, `nit` | Search tickets across text fields and creating author (`<query>`, optional `--include-comments`, `--state`, `--label`, `--priority`, `--parent`, `--ancestors`, `--descendants`, `--claimed` / `--unclaimed`, `--ready` / `--not-ready`, `--created-by`). |
| Query | `query tally` | `nitpicking`, `nit` | Show workspace-wide ticket counts by state, readiness, claims, comment counts by ticket state, and `reasons_not_ready`. |
| Relationships | `rel add` | `nitpicking`, `nit` | Add a `blocked_by`, `blocks`, or `related_to` relationship (`--source`, `--type`, `--target`). |
| Relationships | `rel remove` | `nitpicking`, `nit` | Remove a `blocked_by`, `blocks`, or `related_to` relationship (`--source`, `--type`, `--target`). |
| Relationships | `rel summary` | `nitpicking`, `nit` | Show grouped hierarchies, blocking chains, and `related_to` clusters across active tickets (optionally `--include-closed`). |
| Relationships | `rel graph` | `nitpicking`, `nit` | Show the active relationship graph (`nodes` and `edges`; optionally `--include-closed`). |
| Relationships | `rel tree` | `nitpicking`, `nit` | Show cycle-safe focused ancestry and descendant hierarchy tree (`<ticket_id>`, optional `--expand`). |
| Labels | `label set` | `nitpicking`, `nit` | Attach or replace a workspace-owned `key:value` label on a ticket (`<label>`, `--ticket`). |
| Labels | `label remove` | `nitpicking`, `nit` | Remove a label key from a ticket ASCII case-insensitively (`<key>`, `--ticket`). |
| Labels | `label propagate` | `nitpicking`, `nit` | Propagate a parent ticket's label down to descendants, overwriting differing values for that key (`<key>`, `--ticket`). |
| Labels | `label list` | `nitpicking`, `nit` | Discover all in-use lowercase label keys and value usage counts (total and by state), optionally scoped by `--ancestors` and `--descendants`. |
| Comments | `comment add` | `nitpicking`, `nit` | Append an immutable comment to any non-deleted ticket (`<ticket_id>`). |
| Comments | `comment show` | `nitpicking`, `nit` | Show a single comment and its owning ticket ID by comment ID (`<comment_id>`). |
| Comments | `comment search` | `nitpicking`, `nit` | Search comment bodies and authors (`<query>`) scoped by comment-specific flags (`--ticket`, `--comment-author`, `--tree`, `--related-to`) and ticket-level filters (`--label`, `--parent`, `--ancestors`, `--descendants`, `--state`, `--priority`, `--claimed` / `--unclaimed`, `--ready` / `--not-ready`, `--created-by`). |
| Workspace | `workspace init` | `nitpicking` | Initialize a new `.np/` workspace with a permanent project prefix (`[<prefix>]`, `--prefix` / `NP_PREFIX`). |
| Workspace | `workspace info` | `nitpicking`, `nit` | Show resolved `.np` path, permanent prefix, and replica ID. |
| Workspace | `workspace doctor` | `nitpicking`, `nit` | Run read-only workspace health diagnostics and return findings. |
| Workspace | `workspace fix` | `nitpicking`, `nit` | Preview (`--dry-run`) or apply one named, idempotent structural fix (`<check_id>`). |
| Workspace | `workspace reset` | `nitpicking` | Atomically clear all tickets, operations, tombstones, and claims while preserving the prefix and rotating `replica_id`. |
| Bundle | `bundle create` | `nitpicking` | Serialize the workspace's durable CRDT operations (excluding local claims) into a canonical version `1` bundle file. |
| Bundle | `bundle restore` | `nitpicking` | Atomically replace workspace durable state from a version `1` bundle file and clear local claims (`<input_path>`, optional `--tolerance-seconds`). |
| Bundle | `bundle merge` | `nitpicking` | Preview (`--dry-run`) or merge a same-prefix version `1` bundle into the workspace and report conflicts and anomalies (`<input_path>`, optional `--tolerance-seconds`). |
| Bundle | `bundle combine` | `nitpicking` | Combine one or more same-prefix version `1` bundles without opening a workspace (`--input...`, `--output`). |
| Bundle | `bundle compare` | `nitpicking` | Compare operation sets and latest timestamps between a workspace and a bundle (`<input_path>`), or between two bundles without opening a workspace (`--to-bundle`). |
| Utilities | `author` | `nitpicking`, `nit` | Generate a valid session author name deterministically (`--seed`) or unpredictably (requires no workspace). |
| Utilities | `version` | `nitpicking`, `nit` | Show CLI version, `spec_version`, `bundle_versions`, and platform metadata (requires no workspace). |
