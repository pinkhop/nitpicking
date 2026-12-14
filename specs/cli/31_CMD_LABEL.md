# 31. Commands: `label`


## `label set`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> label set <label> --ticket <ticket_id> [shared-flags]`

**NP-CMD-LABEL-001:** `label set` MUST attach or update a user-defined label on `<ticket_id>`:

1.  **Validation:** Require positional `<label>` (split on the first ASCII `:` into `key` and `value` and validated per `NP-TYPES-014`), `--ticket <ticket_id>` (`NP-TYPES-001`), and a valid acting caller identity (`NP-FLAGS-002`). Succeed without requiring a claim (`NP-CLAIMS-004`).
2.  **Effect:** If `<ticket_id>` already carries the identical exact `key` casing and exact `value`, succeed as an idempotent no-op (`NP-WRITES-012`). Otherwise, atomically append one `label_set` whose `causal_parent` is the winning end of that key's slot (`NP-WRITES-007`), including when only key casing changed.
3.  **Output (`nit`):** Write a JSON object (`{}` at minimum, `NP-NIT-012`) to `stdout`.
4.  **Output (`nitpicking`):** Confirm that the label was attached (with canonical ticket ID if displayed, per `NP-NITPICKING-008`).


## `label remove`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> label remove <key> --ticket <ticket_id> [shared-flags]`

**NP-CMD-LABEL-002:** `label remove` MUST remove a user-defined label from `<ticket_id>`:

1.  **Validation:** Require positional `<key>` (`NPB1-TYPE-008`), `--ticket <ticket_id>` (`NP-TYPES-001`), and a valid acting caller identity (`NP-FLAGS-002`). Succeed without requiring a claim (`NP-CLAIMS-004`).
2.  **Effect:** Match `<key>` ASCII case-insensitively (`NP-TYPES-010`). If absent, succeed as an idempotent no-op (`NP-WRITES-012`). Otherwise, atomically append one `label_remove` whose `causal_parent` is the winning end of that key's slot (`NP-WRITES-008`).
3.  **Output (`nit`):** Write a JSON object (`{}` at minimum, `NP-NIT-012`) to `stdout`.
4.  **Output (`nitpicking`):** Confirm that the label was removed (with canonical ticket ID if displayed, per `NP-NITPICKING-008`).


## `label propagate`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> label propagate <key> --ticket <ticket_id> [shared-flags]`

**NP-CMD-LABEL-003:** `label propagate` MUST copy a user-defined label from `<ticket_id>` to all non-deleted descendants:

1.  **Validation:** Require positional `<key>` (`NPB1-TYPE-008`), `--ticket <ticket_id>` (`NP-TYPES-001`), and a valid acting caller identity (`NP-FLAGS-002`). Succeed without requiring claims (`NP-CLAIMS-004`).
2.  **Effect:** Traverse all non-deleted descendants of `<ticket_id>` (`NP-HIERARCHY-001`–`002`), partitioning them into `updated_ids` (descendants not already carrying `<ticket_id>`'s stored `key:value` under `NP-TYPES-010`–`011`) and `skipped_ids` (descendants already matching, including key-case variants), both sorted by canonical `ticket_id` ascending. Atomically emit one `label_set` (with `<ticket_id>`'s stored `key` and `value`, attached per `NP-WRITES-007`) for each ticket in `updated_ids` (`NP-WRITES-001`–`011`; zero operations if `updated_ids` is empty).
3.  **Output (`nit`):** Write a JSON object (`NP-NIT-012`) to `stdout` containing at minimum `{"updated_ids": [...], "skipped_ids": [...]}` with both arrays sorted by canonical `ticket_id` ascending.
4.  **Output (`nitpicking`):** Report which descendants were updated and which were skipped using canonical ticket IDs, or indicate that zero descendants were affected (`NP-NITPICKING-008`).

| Condition | Category | Exit Code |
| --- | --- | --- |
| `<ticket_id>` lacks a label matching `<key>` ASCII case-insensitively | `validation_error` | `2` |


## `label list`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> label list [shared-flags]`

**NP-CMD-LABEL-004:** `label list` MUST aggregate every distinct lowercase ASCII case-folded label key (`NP-TYPES-009` aggregate-surface exception) currently attached to at least one non-deleted ticket (including any durable or virtual `np-*` labels present on tickets), ordered by lowercase ASCII key ascending in unsigned ASCII byte order, with each key's distinct values ordered by `(total descending, value ascending in unsigned UTF-8 byte order)` and partitioned by state (`open`, `deferred`, `closed`, where `total == open + deferred + closed`):

- **Output (`nit`):** Write a JSON array of objects (`NP-NIT-012`) to `stdout` (`[]` when no labels are in use), each containing at minimum `{"key": "<lowercase_ascii_key>", "values": [{"value": "<value>", "total": <int>, "open": <int>, "deferred": <int>, "closed": <int>}, ...]}`.
- **Output (`nitpicking`):** Display every in-use label key and value with its total, open, deferred, and closed ticket counts, or indicate that no labels are in use when empty (`NP-NITPICKING-008`).
