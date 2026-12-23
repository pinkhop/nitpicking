# 25. Commands: `ready`


## `ready`

- **Availability:** `nitpicking`, `nit`
- **Synopsis:** `<cli> ready [--label <filter>...] [--parent <ticket_id>] [--ancestors <none|some>] [--priority <P0..P4>...] [--created-by <author>] [--order-by <spec>...] [shared-flags]`

**NP-CMD-READY-001:** `ready` MUST return all ready tickets matching the supplied filters:

1.  **Validation:** Accept optional `--label <filter>...`, `--parent <ticket_id>`, `--ancestors <none|some>`, `--priority <P0..P4>...`, `--created-by <author>`, and repeatable `--order-by <spec>` (`NP-TYPES-013`). Each filter flag MUST follow the validation, prefix, existence, conflict, dangling-parent, and `parent_cycle` rules defined in `NP-CMD-QUERY-001` (`--descendants`, `--state`, `--claimed` / `--unclaimed`, and `--ready` / `--not-ready` are excluded because ready tickets are always `open`, unclaimed, leaf-only, and ready).
2.  **Effect:** Select all non-deleted tickets from the read model (`NP-READINESS-001`) whose `ready` is `true` and that satisfy every supplied filter under AND semantics (`NP-CMD-QUERY-001`: OR within repeated `--priority`, AND within repeated `--label`).
3.  **Output (`nit`):** Write a JSON array of `<TicketSummary>` objects (`NP-NIT-009`, `NP-NIT-012`) to `stdout` (`[]` when none are ready), ordered per `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted). Its observable behavior MUST be identical to `nit query list --ready` with the same `--label`, `--parent`, `--ancestors`, `--priority`, `--created-by`, `--order-by`, and shared flags.
4.  **Output (`nitpicking`):** When matching ready tickets exist, display every matching ticket with its canonical ID, priority, and title, using `NP-ORDERING-002` (defaulting to `NP-ORDERING-001` when `--order-by` is omitted) for initial row order when `--order-by` is supplied while presentation and interactive display order remain governed by `NP-NITPICKING-008`. When zero tickets match, display no ticket as a match and SHOULD indicate that no ready tickets matched.
