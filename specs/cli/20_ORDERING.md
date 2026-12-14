# 20. Ordering

**NP-ORDERING-001:** For `nit` JSON arrays returned by list commands where a command chapter specifies default ticket order, and for `claim next` ticket selection in both `nit` and `nitpicking`, tickets MUST be ordered deterministically by:

1.  `priority` highest urgency first (`P0`, then `P1`, `P2`, `P3`, `P4`);
2.  canonical `ticket_id` ascending (unsigned UTF-8 byte order).

**NP-ORDERING-002:** For `nit` JSON arrays on list commands supporting repeatable `--order-by` (`ready`, `query list`, `query blocked`, `query closable`, and `claim list`), when zero `--order-by` flags are supplied, tickets MUST be ordered in default ticket order (`NP-ORDERING-001`). When one or more valid `--order-by` criteria (`NP-TYPES-013`) are supplied (in `nit`, or in `nitpicking` per `NP-NITPICKING-008`), tickets MUST be ordered lexicographically by those criteria in CLI argument order, with canonical `ticket_id` ascending (unsigned UTF-8 byte order) always applied implicitly as the final tie-breaker, using the following field comparison rules:

1.  **`priority`:** `asc` orders `P0`, `P1`, `P2`, `P3`, `P4`; `desc` reverses that order.
2.  **`state`:** `asc` orders `open`, `deferred`, `closed`; `desc` reverses that order.
3.  **`created_at` and non-null `claimed_at`:** compare parsed UTC instants (`NP-TYPES-005`–`008`), with `asc` ordering earliest first and `desc` ordering latest first.
4.  **`child_count`:** numeric integer comparison, with `asc` ordering smallest first (`0`, `1`, `2`, ...) and `desc` ordering largest first.
5.  **`claimed` and `ready`:** boolean comparison with `false < true` (`asc` orders `false` before `true`; `desc` orders `true` before `false`).
6.  **`ticket_id`:** canonical `TicketID` unsigned UTF-8 byte order (`asc` orders lexicographically smaller first; `desc` reverses).
7.  **Nullable Fields (`claim_author`, `claimed_at`):** `null` values (unclaimed tickets) MUST sort **last** in both `asc` and `desc`; when two tickets are both `null` for that field, they tie and fall through to subsequent criteria and the implicit `ticket_id` ascending tie-breaker.
8.  **String Fields (`author`, `title`, and non-null `claim_author`):** compare `ascii_lower(s)` (folding ASCII `A`–`Z` to `a`–`z` while leaving all other bytes verbatim) in unsigned UTF-8 byte order across all strings (`asc` orders smaller first; `desc` reverses); strings that differ only in ASCII case (for example, `"Fix"` and `"fix"`) MAY sort in either order, and remaining ties fall through to subsequent `--order-by` criteria and ultimately canonical `ticket_id` ascending.
