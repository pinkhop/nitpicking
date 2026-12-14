# 10. Local Claims and Token Handling

**NP-CLAIMS-001:** Any unclaimed non-deleted ticket MUST be claimable regardless of state (`open`, `deferred`, or `closed`). A ticket MUST NOT hold more than one active local claim at any moment.

**NP-CLAIMS-002:** An `open` ticket with an active claim MUST NOT be ready (`NP-READINESS-003`), and the commands listed here MUST require its `claim_token`: `state close`, `state defer`, single-ticket `state undefer`, `nitpicking ticket delete`, and `claim release`.

**NP-CLAIMS-003:** Claim authorization on state transitions, permanent deletion, and explicit release MUST validate only `claim_token` and MUST NOT require `--author` or `NP_AUTHOR` to match the claim's `claim_author` (enabling orchestrator-to-worker claim handoff while attributing durable mutations to the caller's supplied `author`).

**NP-CLAIMS-004:** Editing ticket fields (`title`, `description`, `acceptance_criteria`, `priority`), updating `parent`, managing `labels`, adding `comments`, and adding or removing relationships MUST succeed whether the ticket is unclaimed or actively claimed, without requiring any `claim_token`.

**NP-CLAIMS-005:** Claims MUST remain strictly local to the workspace in which they are acquired and MUST be excluded from bundles, merges, and audit history.

**NP-CLAIMS-006:** A `claim_token` MUST be revealed solely on `stdout` of the exact command invocation that created the claim (`ticket create --claim`, `claim acquire`, or `claim next`). Every other command (including `claim list`, `claim break`, `claim release`, `ticket show`, `ticket history`, `query list`, `ticket delete`, and `state *`), every error message, every diagnostic finding, and every bundle MUST omit or redact all `claim_token` values, while read-only ticket views continue to expose non-secret claim metadata (`claimed`, `claim_author`, and `claimed_at`).

**NP-CLAIMS-007:** An active claim MUST remain active until it is released with its token, broken by `nitpicking claim break`, ended by a state transition that does not retain it, or removed with its ticket or workspace. A claim MUST NOT end because time has passed.
