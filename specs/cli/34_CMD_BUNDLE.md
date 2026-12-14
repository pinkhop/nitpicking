# 34. Commands: `bundle`


## Shared Bundle Format Rules

**NP-CMD-BUNDLE-001:** Every `nitpicking bundle` command (`create`, `restore`, `merge`, `combine`, and `compare`) MUST read and write canonical version `1` binary bundles conforming to [`specs/bundle-format/v1/SPEC.md`](../bundle-format/v1/SPEC.md):

1.  Every bundle written by `bundle create` or `bundle combine` MUST satisfy `NPB1-CONF-001` (Core Deterministic CBOR Sequence, tag `55799`, magic `"NPB\0"`, `bundle_version: 1`, strictly ascending 4-tuple operation-stamp order, zero trailing bytes, excluding all local claims).
2.  Every bundle read by `bundle restore`, `bundle merge`, `bundle combine`, or `bundle compare` MUST be validated by a conformant version `1` wire reader per `NPB1-CONF-002` (`unsupported_version` -> `storage_error`; `invalid_bundle` -> `validation_error`) before operation-set semantic and Causal Tree validation (`NPB1-VALID-001`–`004`).
3.  Because `bundle-format/v1` permits raw millisecond timestamps up to `9007199254740991` (`NPB1-TYPE-010`) while CLI conformance only requires UTC instants in `0` through `253402300799999` ms (`NP-TYPES-005`–`008`), an implementation that cannot represent timestamps beyond its supported timestamp ceiling (at least `253402300799999` ms) MUST fail (`NP-WRITES-001` item 2) with `validation_error` before mutating workspace state or writing any output file when an incoming bundle contains an operation whose `wall_time_ms` or `hlc.physical_ms` exceeds that ceiling.


## `bundle create`

- **Availability:** `nitpicking`
- **Synopsis:** `nitpicking bundle create [<output_path>] [shared-flags]`

**NP-CMD-BUNDLE-002:** `nitpicking bundle create` MUST validate inputs, resolve the workspace, and enforce destination path checks before writing:

1.  **Validation:** Accept optional positional `[<output_path>]`, rejecting explicit `""` with `validation_error`. Resolve and open the target workspace (`NP-FLAGS-003`–`006`).
2.  **Destination Path:** Resolve the destination path to `<output_path>` (relative to the current working directory) or `<prefix>.npb` in the current working directory when omitted. Fail with `storage_error` if the parent directory does not exist or the destination path is a directory. Overwriting an existing destination file — including whether to prompt for interactive confirmation or offer confirmation flags — is governed by `NP-NITPICKING-002`–`004`.

**NP-CMD-BUNDLE-003:** Once `NP-CMD-BUNDLE-002` succeeds, `nitpicking bundle create` MUST capture, encode, and write the bundle without modifying workspace state:

1.  **Effect:** Capture all durable operations (including tombstones, excluding all local claims), encode per `NP-CMD-BUNDLE-001`, and atomically write the bundle file (`NP-OPERATIONAL-SAFETY-001`, `NP-CONCURRENCY-003`). Leave workspace state and claims unmodified.
2.  **Output (`nitpicking`):** Display the destination path, project prefix, bundle format version written, and number of operations written (`NP-NITPICKING-008`).


## `bundle restore`

- **Availability:** `nitpicking`
- **Synopsis:** `nitpicking bundle restore <input_path> [--tolerance-seconds <non_neg_int>] [shared-flags]`

**NP-CMD-BUNDLE-004:** `nitpicking bundle restore` MUST replace a workspace's durable operation set from a validated bundle:

1.  **Validation:** Require positional `<input_path>` (rejecting `""`) and accept optional `--tolerance-seconds <non_neg_int>` (non-negative integer, default `60`). Resolve and open the target workspace (`NP-FLAGS-003`–`006`), and MUST NOT infer the workspace prefix from the bundle header. Read, decode (`NP-CMD-BUNDLE-001`), and validate `<input_path>` per `NPB1-VALID-001`–`003`. Reject any incoming bundle containing an operation whose `hlc.physical_ms` exceeds `now_ms + tolerance_seconds * 1000` (where `now_ms` is the current UTC time in milliseconds) or whose integration would overflow `logical_counter` (`NP-WRITES-001`) before mutating workspace state.
2.  **Effect:** Atomically replace the workspace's durable operation set, clear all active local claims, generate a fresh `replica_id` (`NP-RANDOMNESS-001`–`002`), and update the HLC from `(0, 0)` (`NP-WRITES-001` item 2).
3.  **Output (`nitpicking`):** Display the resolved `.np` workspace path, project prefix, number of restored operations, and that active local claims were cleared (`NP-NITPICKING-008`).


## `bundle merge`

- **Availability:** `nitpicking`
- **Synopsis:** `nitpicking bundle merge <input_path> [--dry-run | --no-dry-run] [--tolerance-seconds <non_neg_int>] [shared-flags]`

**NP-CMD-BUNDLE-005:** `nitpicking bundle merge` MUST merge a validated bundle into the target workspace or preview the merge in dry-run mode:

1.  **Validation:** Require positional `<input_path>` (rejecting `""`), accept optional `--tolerance-seconds <non_neg_int>` (non-negative integer, default `60`), and default `--dry-run` to `false` (`NP-FLAGS-009`). Resolve and open the target workspace (`NP-FLAGS-003`–`006`), and MUST NOT infer the workspace prefix from the bundle header. Read, decode (`NP-CMD-BUNDLE-001`), and validate `<input_path>` against the workspace per `NPB1-VALID-001`–`004` (including in `--dry-run` mode). Reject any incoming bundle containing an operation whose `hlc.physical_ms` exceeds `now_ms + tolerance_seconds * 1000` (where `now_ms` is the current UTC time in milliseconds) or whose integration would overflow `logical_counter` (`NP-WRITES-001`) — including in `--dry-run` mode — before mutating workspace state.
2.  **Effect:** When `--dry-run` is `true`, compute `MergeReport` (`NP-MERGE-002`–`007`) without modifying durable operations, HLC, materialized tickets, or local claims. When `--dry-run` is `false`, atomically union `bundle.operations` into the workspace, advance HLC (`NP-WRITES-001` item 2), recompute materialized state (`NPB1-REDUCE-001`–`006` and `NPB1-REDUCE-008`–`009`), and preserve local claims on surviving tickets (removing a claim only if the merged state deletes that ticket) (`NP-MERGE-001`).
3.  **Output (`nitpicking`):** Display whether the run was a dry-run preview or a committed merge, the counts of added, already-present, and local-only operations, any concurrent conflicts (identifying the affected canonical ticket ID, conflict kind, affected field or label key or relationship slot when applicable, and which side won), any possibly diverged comments newly affected by the merge (identifying canonical ticket ID, canonical comment ID, and possibly diverged slots per `NP-MERGE-007`), and any structural anomalies present after the merge (type and affected canonical ticket IDs, per `NP-MERGE-002`), with secondary details (such as individual operation IDs, authors, and timestamps) available by default or on request (`NP-NITPICKING-008`).


## `bundle combine`

- **Availability:** `nitpicking`
- **Synopsis:** `nitpicking bundle combine --input <path>... --output <path> [shared-flags]`

**NP-CMD-BUNDLE-006:** `nitpicking bundle combine` MUST combine one or more bundle files without opening a workspace and write a single canonical bundle:

1.  **Validation:** Execute without inspecting, opening, or modifying any `.np/` workspace, skipping domain validation on shared flags and `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` (`NP-FLAGS-001` item 3, `NP-FLAGS-002` item 2). Require at least one `--input <path>` (repeatable, preserving argument order as `[B_1, B_2, ..., B_n]`) and `--output <path>`. Overwriting an existing `--output` file — including whether to prompt for interactive confirmation or offer confirmation flags — is governed by `NP-NITPICKING-002`–`004`. Read and decode each `--input` file in order (`NP-CMD-BUNDLE-001`), and validate the combined operation sets per `NPB1-VALID-001`–`004`.
2.  **Effect:** Atomically write the canonical merged `Bundle` (`NP-CMD-BUNDLE-001`, `NP-OPERATIONAL-SAFETY-001`, `NP-CONCURRENCY-003`) to `--output` only after all inputs are validated and combined. Compute `MergeReport` (`NP-MERGE-002`–`007`) comparing the distinct operations in `B_1` against the distinct operations across `B_2` through `B_n`. When `n == 1`, the incoming set is empty, so the added and already-present operation counts are `0`, the local-only operation count equals the count of distinct operations in `B_1`, there are zero conflicts and zero newly affected possibly diverged comments, and the reported structural anomalies are all persistent anomalies in `B_1`.
3.  **Output (`nitpicking`):** Display the output file path, project prefix, bundle format version written, total combined operation count, and the merge summary (counts of added, already-present, and local-only operations, any concurrent conflicts with affected canonical ticket IDs, conflict kind, and winner, any possibly diverged comments newly affected by the combine with canonical ticket ID, canonical comment ID, and possibly diverged slots per `NP-MERGE-007`, and any structural anomalies with affected canonical ticket IDs), with secondary details (such as individual operation IDs, authors, and timestamps) available by default or on request (`NP-NITPICKING-008`).


## `bundle compare`

- **Availability:** `nitpicking`
- **Synopsis:** `nitpicking bundle compare <input_path> [--to-bundle <other_path>] [shared-flags]`

**NP-CMD-BUNDLE-007:** `nitpicking bundle compare` MUST compare two operation sets read-only without modifying any workspace or bundle:

1.  **Validation:** Require positional `<input_path>`, rejecting `""` with `validation_error`, and reject explicit `--to-bundle ""` with `validation_error`.
2.  **Workspace vs. Bundle Mode (`--to-bundle` Omitted):** Resolve and open the target workspace (`NP-FLAGS-003`–`006`), MUST NOT infer the discovery prefix from the bundle header, and skip domain validation on `--author` and `NP_AUTHOR` (`NP-FLAGS-002` item 2). Read and decode `<input_path>` (`NP-CMD-BUNDLE-001`) and compute the read-only operation-set comparison (`NP-MERGE-008`) with the workspace's durable operations as the first set and `<input_path>`'s operations as the second set, without modifying durable operations, HLC, materialized state, or local claims.
3.  **Bundle vs. Bundle Mode (`--to-bundle <other_path>` Supplied):** Execute without inspecting, opening, or modifying any `.np/` workspace, skipping domain validation on `--workspace`, `--prefix`, `--author`, and `NP_WORKSPACE`, `NP_PREFIX`, and `NP_AUTHOR` (`NP-FLAGS-001` item 3, `NP-FLAGS-002` item 2). Read and decode `<input_path>` then `<other_path>` (`NP-CMD-BUNDLE-001`), and compute the read-only operation-set comparison (`NP-MERGE-008`) with `<input_path>`'s operations as the first set and `<other_path>`'s operations as the second set.
4.  **Output (`nitpicking`):** For every valid comparison (whether equal, superset, subset, or diverged), display both compared sides identified as first and second (resolved `.np` workspace path and `<input_path>` in workspace-vs-bundle mode; `<input_path>` and `<other_path>` in bundle-vs-bundle mode), their shared project prefix, the three deduplicated operation counts (common, only in first, and only in second), and the latest operation timestamp (`NP-TYPES-005`–`008`) for every group whose count is greater than `0` (omitting a latest timestamp for any group whose count is `0`) (`NP-NITPICKING-008`).
