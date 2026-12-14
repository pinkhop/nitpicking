# 16. Concurrency

**NP-CONCURRENCY-001:** Multiple independent OS processes (across both `nitpicking` and `nit`) MUST be able to operate on the same `.np/` workspace concurrently without corrupting durable state or local claims. Every invocation MUST observe updated workspace metadata (`replica_id`, Hybrid Logical Clock, durable operations, and local claims) persisted by other processes, including after `workspace reset` or `bundle restore`.

**NP-CONCURRENCY-002:** Concurrent invocations of `claim acquire` targeting the same ticket, or concurrent invocations of `claim next` targeting the same workspace, MUST execute atomically such that at most one caller succeeds in claiming any given ticket; all losing callers MUST either receive a distinct ready ticket (for `claim next` when another ready ticket exists) or fail (`claim_conflict` for `claim acquire`, `no_ready_ticket` for `claim next`).

**NP-CONCURRENCY-003:** Every single-ticket mutating command, multi-ticket mutating command, and bundle-file write (`bundle create` and `bundle combine`) MUST execute atomically: upon failure, unexpected termination, or interruption (such as `SIGINT`, `SIGTERM`, or `SIGKILL`), the workspace and any pre-existing output file MUST observe either the complete committed change or the exact prior state, never a partially applied mutation or truncated file.

**NP-CONCURRENCY-004:** When a workspace operation encounters lock contention, the implementation MUST wait up to an implementation-defined finite positive lock-contention timeout and, if the lock cannot be acquired within that bound, MUST fail with `storage_error` without modifying workspace state rather than deadlocking indefinitely.
