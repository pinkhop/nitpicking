# 25. Commands: `ready`


## `ready`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> ready [--label <filter>...] [--order-by <spec>...] [shared-flags]`

**NP-CMD-READY-001:** `ready` MUST return all ready tickets matching the supplied filters:

1.  **Validation:** Accept zero or more repeatable `--label <filter>` filters (`NP-TYPES-012`) and zero or more repeatable `--order-by <spec>` sort criteria (`NP-TYPES-013`). Reject any invalid filter or sort criterion with `validation_error`.
2.  **Effect:** Select all non-deleted tickets from the read model (`NP-READINESS-001`) whose `ready` is `true` and that satisfy every supplied `--label` filter under AND semantics.
3.  **Output (`nit`):** Write a JSON array of `<TicketSummary>` objects (`NP-NIT-009`, `NP-NIT-012`) to `stdout` (`[]` when none are ready), ordered per `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted). Its observable behavior MUST be identical to `nit query list --ready` with the same `--label`, `--order-by`, and shared flags.
4.  **Output (`nitpicking`):** When matching ready tickets exist, display every matching ticket with its canonical ID, priority, and title, using `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted) for initial row order when `--order-by` is supplied while presentation and interactive display order remain governed by `NP-NITPICKING-008`. When zero tickets match, display no ticket as a match and SHOULD indicate that no ready tickets matched.
