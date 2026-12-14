# 19. Exit Codes and Error Precedence

**NP-EXIT-CODES-001:** Every `nitpicking` and `nit` invocation that terminates normally MUST exit with the exact process exit code from `NP-ERRORS-001`:

- `0`: success, including bare orientation, `--help` / `-h`, group help (when printed), `--dry-run` previews, idempotent no-op mutations, empty query or claim lists, `nitpicking claim break` on an unclaimed ticket, and `workspace doctor` runs that produce a diagnosis with findings;
- `1`: `storage_error`;
- `2`: `validation_error`;
- `3`: `not_found`;
- `4`: `claim_conflict`;
- `5`: `prefix_mismatch`;
- `6`: `no_ready_ticket`;
- `7`: `already_exists` (reachable solely in `nitpicking` on `workspace init`).

**NP-EXIT-CODES-002:** When a `nitpicking` or `nit` invocation is terminated by an uncaught operating-system signal such as `SIGINT`, `SIGTERM`, or `SIGKILL`, the process terminates with its platform signal status without guaranteeing `stderr` output, and MUST still preserve workspace and output-file atomicity per `NP-CONCURRENCY-003`.

**NP-EXIT-CODES-003:** Any mutation that resolves to an idempotent no-op (`NP-WRITES-012`, or `nitpicking claim break` on an unclaimed ticket) MUST succeed with exit code `0`, emit its normal success output on `stdout` (empty `stderr`), and cause zero durable CRDT mutations.
