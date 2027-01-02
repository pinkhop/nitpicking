# 33. Commands: `workspace`


## `workspace init`

- **Availability:** `nitpicking`
- **Synopsis:** `nitpicking workspace init [<prefix>] [shared-flags]`

**NP-CMD-WORKSPACE-001:** `nitpicking workspace init` MUST initialize a new `.np/` workspace store:

1.  **Validation:** Require a `Prefix` (`NPB1-TYPE-002`) resolved in strict precedence order: positional `[<prefix>]` first, then `--prefix`, then `NP_PREFIX`. Resolve `root_dir` from `--workspace` or `NP_WORKSPACE` (defaulting to the current working directory and taking the parent directory as `root_dir` whenever the lexically cleaned path's final segment is `.np`). Skip domain validation on `--author` and `NP_AUTHOR` (`NP-FLAGS-002` item 2). An existing empty `<root_dir>/.np/` directory MUST be initialized as a new workspace.
2.  **Effect:** Atomically create `<root_dir>/.np/` configured with permanent `prefix`, an unpredictable `replica_id` (`NP-RANDOMNESS-001`–`002`), HLC `(0, 0)` (`NP-WRITES-001`), zero operations, and zero claims.
3.  **Output (`nitpicking`):** Display the resolved `.np` workspace path and permanent project prefix, with the generated replica ID available by default or on request (`NP-NITPICKING-008`).


## `workspace info`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> workspace info [shared-flags]`

**NP-CMD-WORKSPACE-002:** `workspace info` MUST resolve and open the target workspace (`NP-FLAGS-003`–`006`) and read local workspace metadata (`NP-MODEL-001`):

- **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"workspace_path": "<canonical_abs_path>", "prefix": "<PREFIX>", "replica_id": "<replica_id>"}`, where `<canonical_abs_path>` is the canonical absolute path to `<project>/.np`.
- **Output (`nitpicking`):** Display the resolved `.np` workspace path and permanent project prefix, with the current replica ID available by default or on request (`NP-NITPICKING-008`).


## `workspace doctor`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> workspace doctor [shared-flags]`

**NP-CMD-WORKSPACE-003:** `workspace doctor` MUST validate all options and resolve its target without failing early on a corrupted `.np/` directory:

1.  **Options:** Validate any explicit `--prefix` or `NP_PREFIX` (`NPB1-TYPE-002`), failing with `validation_error` on any invalid value.
2.  **Explicit `--workspace` / `NP_WORKSPACE`:** If `--prefix` or `NP_PREFIX` is also set and the workspace at that path is readable with a different prefix, fail with `prefix_mismatch`. Otherwise, inspect that explicit path (resolved against the current working directory when relative) directly via `NP-DIAGNOSTICS-001`.
3.  **Upward Traversal (`--workspace` / `NP_WORKSPACE` Unset):** Walk upward from the current working directory (applying `--prefix` / `NP_PREFIX` matching per `NP-FLAGS-004` when set): if an encountered `.np` entry is a non-directory file or a `.np/` directory that is unreadable, uninitialized, corrupted, incompatible, or failing an implementation-defined tamper check, pass that `.np` path directly to `NP-DIAGNOSTICS-001`; if a readable workspace matches (or no prefix was set), pass that `.np` path to `NP-DIAGNOSTICS-001`; if traversal reaches the filesystem root without finding a matching workspace, emit a diagnostic report (`NP-CMD-WORKSPACE-004`) showing the current working directory as `workspace_path` and a single `workspace_integrity` finding (`category: "integrity"`, `severity: "error"`, `ticket_ids: []`, `fixable: false`).

**NP-CMD-WORKSPACE-004:** `workspace doctor` MUST be strictly read-only and MUST exit `0` whenever a diagnostic report is produced (including when findings are present), exiting `2` on option validation failures, `5` on explicit `--workspace` prefix mismatches, and `1` on unexpected I/O or lock-contention failures that prevent producing a diagnosis. On exit `0`, set `workspace_path` to the resolved `.np` workspace path (or the inspected explicit target path when no `.np` entry exists there, or the current working directory when upward traversal finds no matching workspace):

- **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"workspace_path": "<path>", "healthy": <bool>, "findings": [...]}` where `healthy` is `true` if and only if zero `error`-severity findings exist (`warning` advisories and `info` findings do not make `healthy` `false`), `findings` is ordered per `NP-DIAGNOSTICS-002` (each entry carrying the fields defined in `NP-DIAGNOSTICS-002`, covering all 12 checks in `NP-DIAGNOSTICS-001` including `blocks_descendants`), and `fixable` is `false` for any check outside `NP-NIT-010`'s 3-check allowlist.
- **Output (`nitpicking`):** Display the inspected workspace path, whether the workspace is healthy (zero error-severity findings), and readable descriptions of any findings (using canonical ticket IDs for affected tickets), with extended diagnostic details (such as rationale, remediation, and check metadata) available by default or on request (`NP-NITPICKING-008`).


## `workspace fix`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> workspace fix <check_id> [--dry-run | --no-dry-run] [shared-flags]`

**NP-CMD-WORKSPACE-005:** `workspace fix` MUST require positional `<check_id>` and a valid acting caller identity (`NP-FLAGS-002`, validated even when `--dry-run` is `true` or zero findings exist), default `--dry-run` to `false` (`NP-FLAGS-009`), provide no blanket "fix all" mode, and:

1.  **Validation:** In `nit`, enforce the strict 3-check allowlist (`dangling_parent`, `parent_cycle`, `depth_exceeded`) (`NP-NIT-010`, failing with `validation_error` otherwise). In `nitpicking`, support at minimum those 3 mandatory checks plus any compatible fixable extension checks (`fixable: true` in `workspace doctor`), failing with `validation_error` on unknown or non-fixable `<check_id>` values.
2.  **Effect:** When `--dry-run` is `true`, compute planned repairs without mutating workspace state or local claims. When `--dry-run` is `false`:
    - For the three mandatory parent-hierarchy checks (`dangling_parent`, `parent_cycle`, `depth_exceeded`), atomically emit `field_update(parent=null)` and `comment_add` on each repaired ticket (`NP-WRITES-001`–`011`, `NP-DIAGNOSTICS-003`), succeeding idempotently (`NP-EXIT-CODES-003`) when zero matching anomalies exist.
    - Any compatible `nitpicking` extension fix (`fixable: true` in `workspace doctor`) MUST execute atomically, respect active local claims (`NP-CLAIMS-001`–`008`), omit all `claim_token` values (`NP-CLAIMS-006`), and succeed idempotently (`NP-EXIT-CODES-003`) when zero matching anomalies exist. Because a stored claim that fails verification is not an active claim (`NP-CLAIMS-008`), a compatible `nitpicking` extension fix MAY remove stored claims that fail verification without violating claim-protection rules, while leaving active local claims intact.
3.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"dry_run": <bool>, "applied_count": <int>, "modified_tickets": [{"ticket_id": "<id>", "cleared_parent_id": "<parent_id>"}, ...]}` with `modified_tickets` sorted by canonical `ticket_id` ascending. `applied_count` MUST equal the number of repaired tickets (`len(modified_tickets)` when `dry_run` is `false`; `0` when `dry_run` is `true`), and `modified_tickets` MUST list the planned repairs when `dry_run` is `true`.
4.  **Output (`nitpicking`):** Indicate whether the run was a dry-run preview or applied repairs, and summarize the planned or applied repairs (including the repaired ticket count when applied and every planned or modified ticket in canonical `TicketID` form whenever affected tickets are identifiable, plus a workspace-level summary when a compatible extension fix repairs state without identifiable tickets), or indicate that zero repairs were needed (`NP-NITPICKING-008`).


## `workspace reset`

- **Availability:** `nitpicking`
- **Synopsis:** `nitpicking workspace reset [shared-flags]`

**NP-CMD-WORKSPACE-006:** `nitpicking workspace reset` MUST clear all workspace history and claims while preserving the permanent project prefix:

1.  **Validation:** Resolve and open the target workspace (`NP-FLAGS-003`–`006`). Skip domain validation on `--author` and `NP_AUTHOR` (`NP-FLAGS-002` item 2).
2.  **Effect:** Atomically clear all durable operations, tickets, internal deletion markers (tombstones), comments, relationships, audit history, and active local claims. Generate a fresh `replica_id` (`NP-RANDOMNESS-001`–`002`), reset the Hybrid Logical Clock to `(0, 0)` (`NP-WRITES-001`), and preserve the workspace's permanent `prefix`.
3.  **Output (`nitpicking`):** Display the resolved `.np` workspace path and preserved project prefix, with the newly generated replica ID available by default or on request (`NP-NITPICKING-008`).
