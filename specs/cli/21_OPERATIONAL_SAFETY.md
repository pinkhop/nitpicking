# 21. Operational Safety

**NP-OPERATIONAL-SAFETY-001:** Input and domain validation (`NP-ERRORS-003`) MUST complete before modifying any destination bundle file, and bundle file writes (`bundle create` and `bundle combine`) MUST preserve output-file atomicity (`NP-CONCURRENCY-003`). If writing `stdout` fails after a workspace mutation or bundle file write has already committed, the committed effect MUST stand and the CLI MUST exit with code `1`, writing an error to `stderr` if `stderr` is writable. In `nit`, that `stderr` error envelope MUST carry `category: "storage_error"`, MUST populate `context.ticket_id` whenever the committed command created or claimed a ticket, and MUST NOT include any `claim_token` (`NP-CLAIMS-006`, `NP-NIT-005`–`006`).

**NP-OPERATIONAL-SAFETY-002:** Every `nitpicking` and `nit` invocation MUST run synchronously to completion within a single process. It MUST NOT spawn a persistent background daemon, open a network connection, require a user account, or install or invoke a version-control or coding-agent hook.

This single-process, offline, hook-free requirement applies only to what this specification defines. Implementation extensions are not covered: these are the commands, flags, environment variables, and settings that an implementation adds, including a specified flag accepted on a command where this specification does not define it.
