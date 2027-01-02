# Nitpicking Implementation Design

This document instructs implementers of the Go stack that conforms to the specifications under [`specs/`](../specs/). The specifications define required observable behavior; this document chooses the private mechanisms that deliver it. Where the two disagree, the specifications govern.


## Module, Architecture, and Build

- **Module Layout:** Both executables, `nitpicking` and `nit`, live in a single Go module at the repository root (`.`), with entry points at `./cmd/nitpicking/` and `./cmd/nit/`. The Go toolchain version is pinned in [`mise.toml`](../mise.toml).
- **Pure Go:** Dependencies are pure Go, and both executables build with `CGO_ENABLED=0`. A dependency that requires cgo is acceptable only when no pure-Go library can meet a specification requirement.
- **Architecture:** Follow Ports and Adapters (`./cmd/<name>/`, `./internal/configurator/`, `./internal/core/`, `./internal/adapters/driven/...`, `./internal/driving/...`). Both executables share one core and one SQLite storage adapter so they apply identical locking, hashing, and integrity rules to the shared `.np/` workspace (`NP-MODEL-002`). The `bundle-format/v1` codec and CRDT reduction live as internal packages within the module.
- **Libraries and Codecs:**
    - SQLite: [`zombiezen.com/go/sqlite`](https://pkg.go.dev/zombiezen.com/go/sqlite) (pure Go, without `database/sql`).
    - CLI parsing: [`github.com/urfave/cli/v3`](https://pkg.go.dev/github.com/urfave/cli/v3).
    - Interactive forms and terminal styling (`nitpicking`): [`charm.land/huh/v2`](https://pkg.go.dev/charm.land/huh/v2) and [`charm.land/lipgloss/v2`](https://pkg.go.dev/charm.land/lipgloss/v2).
    - GFM Markdown parsing (`nitpicking`): [`github.com/yuin/goldmark`](https://pkg.go.dev/github.com/yuin/goldmark) with its GFM extension, parsed to an AST and walked by a lightweight custom TTY renderer.
    - `bundle-format/v1` CBOR: a hand-rolled, minimal pure-Go Core Deterministic CBOR Sequence encoder and decoder implementing the exact wire subset in [`specs/bundle-format/v1/SPEC.md`](../specs/bundle-format/v1/SPEC.md) (enforcing `NPB1-HDR-002` `unsupported_version` precedence, Core Deterministic rules, closed integer maps, and RFC 9839 Unicode Assignables).
- **Versioning and Provenance:** Declare the CLI version as a package variable (`CLIVersion`) in `internal/core/version.go`, and inject the release version from Git tags at build time via `-ldflags -X` in `.goreleaser.yaml`. When no version is injected (such as local `make build`, `go build`, or `go test` runs), fall back to the Go module version from `runtime/debug.ReadBuildInfo()` when it is a valid Semantic Versioning 2.0.0 string, and otherwise to `0.0.0-dev`, so `version` always satisfies `NP-CMD-VERSION-001` alongside `spec_version` `1.4.0` and `bundle_versions` `[1]` (`NP-FLAGS-010`). Compile with `-buildvcs=true` and read commit and dirty-tree provenance at run time via `runtime/debug.ReadBuildInfo()`.


## Storage

### Engine and Layout

Workspace state lives in one SQLite database file at `.np/replica.npdb`, accessed through [`zombiezen.com/go/sqlite`](https://pkg.go.dev/zombiezen.com/go/sqlite). The database holds durable ticket operations, materialized read tables (tickets, labels, relationships, comments, per-state ticket and comment tallies, and derived reduction state), local claims, workspace metadata, and SQLite FTS5 search indexes.

- **Schema Version:** Store the schema version in SQLite `PRAGMA user_version` and classify it before MAC verification so version mismatches report a deterministic failure even if table layouts or MAC encodings change (`NP-FLAGS-010`):
    - `PRAGMA user_version <= 0`: fails as `workspace_corrupt` (`storage_error`, exit `1`, `retryable: false`).
    - `0 < PRAGMA user_version < current`: fails as `workspace_upgrade_required` (`storage_error`, exit `1`, `retryable: false`). Ordinary read and write commands never auto-upgrade an older database silently. `nitpicking` directs the user to run `nitpicking workspace upgrade`; `nit` preserves strict `NP-NIT-011` output isolation by directing the caller to the person who initialized or administers the workspace, with zero mention of `nitpicking` or `workspace upgrade`.
    - `PRAGMA user_version == current`: supported current schema.
    - `PRAGMA user_version > current`: fails as `workspace_incompatible` (`storage_error`, exit `1`, `retryable: false`).
- **Explicit Schema Upgrades (`nitpicking workspace upgrade`):** Permitted as an implementation-defined extension subcommand without bumping `specs/cli/` `1.4.0` (`specs/cli/05_CONVENTIONS_AND_CONFORMANCE.md`) and permanently excluded from `nit` (`NP-NIT-010`–`011`). The command runs a read-only pre-flight check first (skipping `--author` validation per `NP-FLAGS-002` item 2): when the workspace is already at the latest schema version supported by that `nitpicking` binary, it exits `0` idempotently without prompting or touching local claims; when the workspace is missing, prefix-mismatched, corrupt, or newer than supported, or has a prior schema with a tampered protected table, it fails immediately before prompting. Otherwise, it requires controlling-terminal challenge confirmation — explicitly warning when `active_claims > 0` that upgrading will break all `N` active claim(s) — and jumps directly from any prior schema version `vK` to the current schema inside one `BEGIN IMMEDIATE` transaction. Retired schema verification and logical-bundle export are isolated in a dedicated legacy-schema subpackage so the primary SQLite adapter stays free of legacy table definitions and multi-hop migration chains: the upgrade verifies all `vK` protected-table MACs, exports `vK`'s logical operation bundle in memory, drops old `vK` tables (including integrity and FTS5 virtual tables), applies the current schema DDL, sets `PRAGMA user_version = current`, rotates the workspace salt and `replica_id`, preserves the monotonic HLC ceiling, clears active local claims, and populates the current schema through the shared `workspace init` and `bundle restore` bulk-population engine.
    - **Damage in an Already-Current Workspace:** The pre-flight check verifies only `workspace_meta` when the schema is current. If that table is tampered, the command fails as `workspace_tampered`. Damage to any other table goes unnoticed: the command reports that no upgrade is needed, and exits `0`. `workspace doctor` verifies every protected table, and reports such damage.
- **MAC-Protected Tally Counters:** Maintain a dedicated MAC-protected table (`workspace_tallies`) storing non-deleted per-state ticket and comment counts (`open`, `deferred`, and `closed`) updated atomically on every mutation and bulk restore, so `query tally` (`NP-CMD-QUERY-005`) avoids scanning closed or deferred historical ticket and comment archives and scales with `open` tickets, their local relatives, and active local claims across all states.
- **Atomic Initialization:** `workspace init` creates and initializes `.np/replica.npdb` atomically — including inside an existing empty `.np/` directory (`NP-CMD-WORKSPACE-001`) — so an interrupted initialization never leaves a half-initialized workspace (`NP-CONCURRENCY-003`). It builds the workspace in a staging directory named `.np-init-*`, and activates it when the database is complete:
    - **No `.np/`:** The staging directory is beside `.np/`, and is renamed to it.
    - **Existing `.np/`:** The staging directory is inside `.np/`, and only the database moves into place. The directory itself and the other files in it do not change, so it can be a mount point, a link, or a directory with special permissions. If `.np` is a file or a link to nothing, initialization fails with `storage_error` and does not replace it. The database is moved with the first of these that the file system supports: a hard link, a rename that never replaces a file, or a check that no database exists followed by an ordinary rename.
    - **Simultaneous Initializations:** One succeeds, and the others fail with `already_exists`. The only exception is the ordinary rename, which is used only if the file system supports neither of the others, such as exFAT on macOS: if two processes both make the check before either renames, both report success, and the workspace is the one renamed last.
    - **Log Without a Database:** If `.np/` holds `replica.npdb-wal` or `replica.npdb-journal` but no database, initialization fails with `storage_error` and keeps the log. SQLite would apply the log to the new database, which would corrupt the database and delete the log. The error tells the user to put the database back, or to move `.np/` aside and initialize again.
    - **Leftover Staging Directories:** A process that ends before it can clean up, for example by `SIGKILL`, leaves its staging directory behind. It does not affect later initializations. No command deletes it, because it may belong to an initialization that is still running, so the user can delete it when none is.

### Journal Mode and Locking

- **Journal Mode:** The database runs in write-ahead log (WAL) mode, so readers never wait for a writer. The `-wal` and `-shm` sidecar files stay in `.np/` beside the database.
- **Lock-Contention Timeout:** A command waits for a lock when it begins its transaction, until `lock_timeout` expires or the command is interrupted. The wait ends through SQLite's interrupt, because an interrupt does not cut a SQLite busy timeout short. The limit covers the first read of the transaction too, because a deferred transaction takes its lock only then. If SQLite has to recover the write-ahead log at that point, the recovery counts toward the limit. A recovery that takes longer is reported as a lock timeout, which is acceptable: the advice to retry is right, and SQLite checkpoints the log often enough to keep recovery short. Once a transaction has begun, a busy timeout equal to `lock_timeout` keeps any unexpected wait finite. When the timeout expires, the command fails with the lock-timeout kind of `storage_error` (exit `1`) and leaves the workspace unchanged (`NP-CONCURRENCY-004`).

| Parameter      | Default   | Meaning                                                   |
|----------------|-----------|-----------------------------------------------------------|
| `lock_timeout` | 5 seconds | Longest wait for a database lock held by another process. |

### Transactions

- **One Transaction per Command:** Each command performs all of its reads and writes of ticket and claim data in a single transaction, so an interrupted command leaves either the complete change or the prior state (`NP-CONCURRENCY-003`). The commands below use more than one transaction, and another process can change the workspace between them. Each still makes all of its changes in one transaction, so the guarantee holds for them too.
    - **`workspace upgrade`:** The pre-flight check reads the workspace in one transaction, which ends before the confirmation prompt, so a waiting prompt holds no lock. The upgrade runs in a second transaction, and repeats the schema version, MAC, and prefix checks there. If another process has upgraded the workspace in the meantime, the command reports that no upgrade is needed and changes nothing. Only an older executable can claim or release tickets in a workspace that has a prior schema. If one does so after the pre-flight check, the upgrade can break more or fewer claims than the prompt stated; the receipt gives the actual number.
    - **`workspace fix local_claims`:** A read-only transaction finds the claims that the repair would remove, and ends before the confirmation prompt. The repair runs in a second transaction and verifies every claim again, so if something else damages or repairs claims while the prompt waits, the command can remove other claims than the prompt stated. The receipt names those that it removed.
    - **Failed Recovery Commands:** When `workspace upgrade`, `workspace fix search_index`, `workspace fix local_claims`, `workspace reset`, or `bundle restore` fails because the workspace is damaged, the command rolls back, and then inspects the workspace in a separate read-only transaction to choose the [recovery advice](#recovery-advice) for its `hint`.
    - **Interactive `ticket create` and `ticket update`:** With `--interactive`, `ticket create` first reads the workspace's labels to suggest them, and `ticket update` first reads the ticket to fill in the form. That read transaction ends before the form opens, so an open form holds no lock. The write then runs in its own transaction, and validates against the workspace as it is at that point. Submitting the update form sets every field to the value it shows, so it also overwrites changes that another process made to those fields while the form was open. The forms of `comment add` and `state close` read nothing from the workspace, so those commands use one transaction.
- **Mutating Commands:** A command that may write opens its transaction with `BEGIN IMMEDIATE`. Taking the write lock before the first read makes check-then-write sequences such as `claim acquire` and `claim next` atomic across processes (`NP-CONCURRENCY-002`).
- **Workspace Discovery for Writes:** When a mutating command expects a prefix, it first reads each candidate workspace's metadata in a separate deferred transaction, and takes the write lock only on the workspace that matches (`NP-FLAGS-003`–`005`). A busy workspace with another prefix therefore cannot delay or fail the command. The command then opens the matching workspace again, and repeats the schema version, metadata MAC, and prefix checks under the write lock, because another process can change the workspace in between.
- **Read-Only Commands:** A read-only command opens a deferred read transaction, which gives it one consistent snapshot for the whole invocation (`NP-READINESS-001`).
- **Interrupted Commands:** Canceling a command's context stops its queries and lock waits, and its transaction rolls back. The context is checked just before `COMMIT`, and a commit that has started is not interrupted. The workspace and bundle files that a command stages are likewise renamed into place only if the context is not canceled. An interrupted `workspace doctor` fails instead of reporting its unfinished checks as damage.

### Loading Targets

A command loads and verifies only the rows that its result or change depends on, and the rows that share a MAC bucket with them. Closed tickets that a command does not show, count, or refer to are otherwise left unread where possible. These commands read or rewrite the whole workspace by design: `workspace reset`, `workspace upgrade`, `workspace doctor`, `workspace fix`, `bundle create`, `bundle restore`, `bundle merge`, `bundle compare` with a workspace, and `rel summary` and `rel graph` with `--include-closed`.

| Command                                                            | Ticket Data Loaded                                                                                                                                                                                      |
|--------------------------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `ready`, `claim next`, and `query list`, `blocked`, and `closable` | Tickets that pass the filters, and the ancestors, descendants, and blockers that decide their readiness. `query list`, `blocked`, `closable`, and `search` also load direct children, for child counts. |
| `query search`, `comment search`                                   | The same, for text matches that pass the filters. Other matches are read only from the search index and to apply the filters.                                                                           |
| `query tally`                                                      | The stored tallies, claimed tickets, open tickets, and the relatives that decide the readiness of open tickets.                                                                                         |
| `claim list`                                                       | Claimed tickets, looked up by ID, and their relatives.                                                                                                                                                  |
| `label list`                                                       | Labels of the tickets that pass the filters, and those tickets. Closed tickets that have labels are included, because the command counts them.                                                          |
| `rel summary`, `rel graph`                                         | Open and deferred tickets, their relationships, and the closed tickets that they name as a parent or in a relationship. `rel graph` also loads descendants, for child counts and readiness.             |

Some costs still grow with closed tickets:

- **Shared Buckets:** Verifying a row reads the other rows in its [bucket](#three-levels-of-macs), and those can belong to closed tickets.
- **Filter Rows:** A filter verifies the rows that decide it, as described in [Verification on Read](#verification-on-read).
- **Search Matches:** A search reads every match from the index, and looks up its ticket to apply the filters.
- **Index Choice:** SQLite has no statistics about a workspace, so it can choose an index that visits many closed tickets, such as the one on priority. Queries limited to claimed tickets or text matches therefore allow only the index on `ticket_id` for finding those tickets. Other queries, such as `ready --priority P1`, can still visit closed tickets, but do not verify them.
- **Log Sequence:** A command that loads the operations of particular tickets, or appends operations, counts the rows of `operations` for the check in [Agreement Between Tables](#agreement-between-tables).

### Full-Text Search (FTS5)

`query search` and `comment search` query SQLite FTS5 virtual tables synchronized with the materialized ticket and comment tables (keeping comment text excluded when `--include-comments` is `false`).

- **MAC Exemption and Match-Set Boundary:** FTS5 virtual tables and their internal SQLite shadow tables are exempt from the three-level MACs below, so candidate match-set membership is unauthenticated. An out-of-band edit to the FTS5 index that omits or injects a candidate ID is not caught by bucket MACs alone and is instead detected by `workspace doctor`'s `search_index` check.
- **Tamper-Evident Reads:** Every search verifies the tickets that pass its filters. `query search --include-comments` and `comment search` also verify the matching comments of those tickets, including the ones that `--comment-author` leaves out. If the ticket of a match has no row, the search verifies it as an absent row (see [Verification on Read](#verification-on-read)). `comment search` does the same for a comment that has no row or belongs to a different ticket than the index says. Other matches that the filters exclude are not verified, except for the rows that decide a filter.
- **Damage Detection:** `workspace doctor` checks both FTS5 tables strictly read-only (`NP-DIAGNOSTICS-001`), once the materialized tables pass MAC verification. It reports a `search_index` finding if a table is missing or unreadable, or if any of these checks fails:
    - **Definition:** the table has the expected columns and tokenizer.
    - **Stored text:** the rows and rowids match the materialized table. Rowids matter because a write finds the index row to replace by rowid.
    - **Inverted index:** `PRAGMA integrity_check` on the FTS5 table finds that the indexed words match the stored text.
    - **Word lookup:** searching for each indexed word returns as many rows as the index records for it. `PRAGMA integrity_check` reads the index blocks in order, so it does not notice when the `_idx` shadow table, which locates a word's block, has lost rows. Searches then miss tickets without an error. Words of 32,768 bytes, the FTS5 maximum, are left out, because FTS5 can cut a longer word inside a character.
- **Incremental Updates:** Commands that append operations, including `bundle merge`, keep FTS5 synchronized inside their transaction by adding, replacing, or removing index rows only for the tickets and comments that they change. They do not check or repair the index, so damage from before a merge remains after it, and some damage makes the merge fail. Only a rebuild reliably removes damage.
- **Rebuild:** `workspace reset`, `workspace upgrade` from an earlier schema, `bundle restore`, and `nitpicking workspace fix search_index` rebuild FTS5 atomically. The fix fills it from the verified materialized tables; the other commands fill it along with those tables. A rebuild drops and recreates the FTS5 tables and their shadow tables, because deleting every row edits the index blocks in place and keeps any damage. It first replaces the `_config` shadow table, because SQLite cannot drop an FTS5 table that it cannot load. A rebuild still fails with `workspace_corrupt` if SQLite cannot read the database pages that hold the index.
- **Leftover Rows:** A new ticket or comment replaces any index row already stored at its rowid, so a stale row cannot make an unrelated write fail.

### Failure Kinds

Every storage failure exits `1` as `storage_error`. The shared storage package classifies each failure into one of six kinds, so both executables report the same kind for the same condition and a caller can tell a retryable lock timeout from a permanent failure (`NP-NIT-006`, `NP-NITPICKING-006`).

| Kind                 | Detected By                                                                                                                                   | `nit` `reason`               | Retryable |
|----------------------|-----------------------------------------------------------------------------------------------------------------------------------------------|------------------------------|-----------|
| Lock timeout         | SQLite reports `SQLITE_BUSY` after the busy timeout expires.                                                                                  | `lock_timeout`               | Yes       |
| Tamper check failed  | A MAC does not verify, or an [agreement check](#agreement-between-tables) fails.                                                              | `workspace_tampered`         | No        |
| Corrupt workspace    | SQLite reports `SQLITE_CORRUPT` or `SQLITE_NOTADB`, `PRAGMA user_version <= 0`, a table is missing, or [stored text is illegal](#legal-text). | `workspace_corrupt`          | No        |
| Upgrade required     | `PRAGMA user_version` is positive and below the current schema version (`0 < ver < current`).                                                 | `workspace_upgrade_required` | No        |
| Incompatible version | The stored schema version is above what the executable supports (`NP-FLAGS-010`).                                                             | `workspace_incompatible`     | No        |
| Other I/O            | Any other filesystem or SQLite error.                                                                                                         | `io_error`                   | No        |

- **`nit`:** The error envelope carries the kind's `reason` token and an additive boolean `retryable` field. For `workspace_upgrade_required`, the message and `hint` direct the caller to the person who initialized or administers the workspace and never mention `nitpicking` or `workspace upgrade` (`NP-NIT-011`).
- **`nitpicking`:** A lock timeout reports that the workspace is busy and that the command can be retried; `workspace_upgrade_required` directs the user to run `nitpicking workspace upgrade`; `workspace_incompatible` directs the user to upgrade the CLI; `io_error` has no hint; and every other kind reports that workspace storage is damaged or unusable and directs the user to `nitpicking workspace doctor`, except for the failed commands listed in [Recovery Advice](#recovery-advice).


## Claim Tokens

A `claim_token` is never stored. Each claim row holds a one-way digest of the token beside `claim_author` and `claimed_at`.

- **Digest:** The stored value is the SHA3-256 digest of the canonical `ticket_id` and the token bytes, each prefixed with its length. Binding the ticket ID into the digest means a digest copied to another ticket's claim never verifies.
- **No Key Stretching:** Tokens carry at least 128 bits of entropy from a cryptographic source (`NP-RANDOMNESS-001`), so a single SHA3-256 pass resists guessing without a slow password hash.
- **Opaque Input:** Hash the presented token bytes exactly as supplied, with no trimming or normalization (`NP-FLAGS-007`).
- **Exposure:** The plaintext token exists only in memory and on `stdout` of the command that creates the claim (`NP-CLAIMS-006`). Never write it to the database, a log, an error message, or a diagnostic finding.

### Claim Authorization

One function in the shared storage package authorizes every command that accepts `--claim-token`. It takes the target ticket and an optional token, and it runs after prefix, existence, and domain validation have passed (`NP-ERRORS-004`).

| Ticket    | Token Presented | Result                                                                    | `nit` `reason`         |
|-----------|-----------------|---------------------------------------------------------------------------|------------------------|
| Unclaimed | No              | Authorized.                                                               | —                      |
| Unclaimed | Yes             | `claim_conflict` (exit `4`).                                              | `ticket_not_claimed`   |
| Claimed   | No              | `claim_conflict` (exit `4`).                                              | `claim_token_required` |
| Claimed   | Yes             | Authorized when the digests match; otherwise `claim_conflict` (exit `4`). | `claim_token_mismatch` |

- **Digest Comparison:** Compute the digest of the presented token for the target ticket and compare it with the stored digest in constant time (`NP-FLAGS-007`).
- **Absent Is Not Empty:** Carry the token as an optional value, never as an empty-string sentinel. `--claim-token ""` presents a real token that mismatches; an omitted flag presents no token (`NP-FLAGS-007`).
- **Required-Token Error:** When a claimed ticket is presented no token, the error reports the claim's non-secret `claim_author` and `claimed_at`, so the caller learns whose claim blocks the command (`NP-ERRORS-002`).
- **`claim release`:** Omitting `--claim-token` on `claim release` fails argument validation with `validation_error` (exit `2`) before authorization runs (`NP-CMD-CLAIM-004`).


## Tamper Detection

The database is not encrypted, so any tool that speaks SQLite can read and modify it. Tamper detection makes such modification visible: a write that bypasses the two executables leaves message authentication codes (MACs) that no longer verify.

### Integrity Key

- **MAC Algorithm:** Every MAC is HMAC-SHA3-256.
- **Key Derivation:** The integrity key is derived with HKDF-SHA3-256 from an application secret compiled into both executables and a per-workspace salt.
- **Workspace Salt:** The salt is 32 random bytes from a cryptographic source, stored as a row of the workspace metadata table. Keeping the salt in the database lets a command replace the salt and every MAC that depends on it in one transaction.
- **Key Bootstrap:** A command reads the salt row before it can verify anything, derives the integrity key, and then verifies the salt row like any other protected row before trusting further data. An altered salt yields a key under which the salt row's own MAC fails.

### Salt Lifecycle

| Command             | Salt       | Effect on MACs                                                                                                                                      |
|---------------------|------------|-----------------------------------------------------------------------------------------------------------------------------------------------------|
| `workspace init`    | Generated. | Computed for the new metadata rows, initial tally counters, and each empty protected table.                                                         |
| `workspace reset`   | Replaced.  | Every MAC is recomputed under the new key, so rows copied from a pre-reset database never verify.                                                   |
| `workspace upgrade` | Replaced.  | Legacy tables are MAC-verified and exported as a logical bundle; old tables and claims are dropped, and every current-schema MAC uses the new key.  |
| `bundle restore`    | Unchanged. | Maintained as for any other write.                                                                                                                  |

`workspace reset` verifies the workspace metadata table under the old key before it writes — including on an unupgraded prior-schema workspace through the isolated legacy-schema subpackage — so a tampered `prefix` is never re-authenticated under the new key. It does not verify the rows it discards. Inside its transaction, if `PRAGMA user_version != current`, it drops all prior-schema tables (including integrity and FTS5 virtual tables), applies the current schema DDL, and sets `PRAGMA user_version = current`; otherwise, it clears every row across all protected and integrity tables, and recreates the FTS5 tables. It then writes the new salt and metadata, initializes zeroed tally counters, and recomputes the metadata row MACs, the metadata and tally bucket MACs, and the table MAC of every protected table.

`workspace upgrade` verifies every protected table of the prior schema under its old key via the isolated legacy-schema subpackage before exporting the logical operation bundle in memory, drops the prior schema's tables (including integrity and FTS5 virtual tables), applies the current schema DDL, sets `PRAGMA user_version = current`, clears all active local claims, rotates the salt and `replica_id`, preserves the monotonic HLC ceiling, and repopulates the current schema and all three MAC levels under the new key inside one `BEGIN IMMEDIATE` transaction.

### Three Levels of MACs

Every table that a command reads — other than the FTS5 virtual and shadow tables exempted in [Full-Text Search (FTS5)](#full-text-search-fts5) and the two integrity tables below — is a protected table. Each protected table carries three levels of MACs.

1.  **Row MAC:** Each row stores a MAC over the table name, the primary key, and every other column in a fixed column order. Each value is encoded with a type tag and a length prefix, so `NULL`, an empty value, and adjacent values never collide.
2.  **Bucket MAC:** Each row belongs to one bucket, chosen by reducing the SHA3-256 digest of its primary key modulo `bucket_count`. A bucket MAC covers the table name, the bucket number, and the row MACs of the bucket's rows in primary-key order. An empty bucket has a MAC computed over zero row MACs and need not be stored. Each row also stores its bucket number in an indexed `bucket_id` column, which the row MAC covers.
3.  **Table MAC:** Each protected table has one MAC over the table name, `bucket_count`, and all bucket MACs in bucket-number order.

Protected tables are declared `STRICT`, so ordinary SQL cannot store a value of the wrong type, such as a text `bucket_id`. This is a second layer and does not replace the row check below, because anyone who can edit the file can also change the schema.

Bucket MACs and table MACs are stored in two dedicated integrity tables. Those tables carry no row MACs of their own, because every value in them is itself verified against the data it covers. They are not declared `STRICT`, so a bucket MAC counts only if its stored `bucket_id` is an integer from 0 to `bucket_count` − 1. Any other is damage, and is never used as the MAC of a bucket. SQLite converts a fraction or text when it is read as an integer: a MAC stored under 5.5 would otherwise pass for that of bucket 5, until a later write to bucket 5 made the whole table fail.

| Parameter      | Default | Meaning                                |
|----------------|---------|----------------------------------------|
| `bucket_count` | 1,024   | Number of buckets per protected table. |

### Verification on Read

- **Row Check:** Check every protected row as it is read, before using any of its values. The primary key must be text, the stored `bucket_id` must be an integer equal to the bucket computed from that key, and the row MAC must verify. The `bucket_id` rule matters because the bucket check selects rows by that column: a row stored under any other value would be used without ever being selected for verification.
- **Row Read by Primary Key:** Apply the row check, then verify the bucket MAC of the row's bucket, then the table MAC.
- **Absent Row:** When a lookup by primary key finds no row, verify the bucket that key maps to and the table MAC. This check is what detects a deleted row, such as a claim removed to imitate `claim break`.
- **Rows Found by Another Predicate:** Verify each returned row and its bucket as above. A row that no longer satisfies the predicate, because it was deleted or edited, goes unnoticed until a command verifies its bucket or makes a comparison in [Agreement Between Tables](#agreement-between-tables) that reveals it, or until `workspace doctor` runs.
- **Rows That Decide a Filter:** Verify the rows that decide whether a ticket passes a filter, not only the rows returned. A claim filter verifies all of `local_claims`. Ancestor, descendant, and label filters depend on parent, child, and label rows. Verify those rows for every ticket that passes the query's remaining filters, including tickets that are then excluded, because a forged child or an altered label value can hide a ticket as well as select one. Parents and labels are looked up by primary key, so the rule for an absent row applies to them. A ticket whose own row was edited so that it fails a filter is covered by the previous rule, not this one. Rows of tickets that the remaining filters exclude are not verified, so `ready` does not verify the children of closed tickets.

### Legal Text

Valid MACs do not show that text was ever valid, because someone who can edit the database can also compute MACs (see [Limits](#limits)). Every command therefore checks the text that it reads, and fails with the corrupt-workspace kind of `storage_error` if it contains a character that `NPB1-TYPE-001` does not allow, such as `ESC` or a C1 control.

- **Where:** The shared core wraps each session (`internal/core/stored_text.go`), so the check is the same for both executables and every storage adapter. It covers titles, authors, label keys and values, descriptions, acceptance criteria, comment bodies, claim authors, and the `possibly_diverged_slots` of comments, which contain label keys. It checks both the stored rows and the operations. A new method on the session port must check the text that it returns.
- **Whole Command:** One illegal value fails the command, even if the other tickets in a list are valid, because the database is forged or damaged.
- **Error:** It names the ticket or comment and the field, but never shows the text. `label list` counts labels over all tickets, so its error names only the label; `workspace doctor` names the ticket.
- **Claims:** A claim with an illegal author counts as a damaged claim, which doctor reports and `workspace fix local_claims` removes (see [Claim Repair](#claim-repair)).
- **Allowed Characters:** Text that `NPB1-TYPE-001` allows is returned unchanged, including line breaks and invisible characters such as `U+202E`. Valid bundles can contain them, and operations cannot be edited, so failing would lock people out of their own data.

### Agreement Between Tables

The MACs verify each table on its own. They cannot show that the materialized tables (`tickets`, `ticket_labels`, `ticket_relationships`, and `ticket_comments`) still match the `operations` table they are derived from. Two comparisons and a sequence check cover that.

- **Scoped Comparison:** Whenever a command loads the operations of particular tickets, and again before it appends operations, reduce the stored operations of the affected tickets and compare the result with their stored rows. Any missing, extra, or changed row fails the command as a tamper-check failure. A write derives new rows from the operations, so without this comparison an operation deleted outside the program would change the ticket permanently, under valid MACs.
- **Full Comparison:** `workspace doctor` reduces the whole `operations` table and compares the result with every materialized table.

Some deletions do not change the reduced state, such as that of a dismissal or a losing branch. The sequence of the log reveals those: operations are numbered from 0 without gaps, so wherever the scoped comparison runs, the number of rows in `operations` must also be one more than the highest `seq`. This check covers the whole log, so a gap anywhere blocks every command that loads particular tickets' operations or appends new ones. Claim commands do neither.

Both comparisons require the stored rows to be exactly what the current reducer produces. A change to the reducer or to the row encoding that alters any materialized row therefore needs a new schema version, so that `workspace upgrade` rebuilds the tables.

### Maintenance on Write

All of the following steps run inside the command's transaction.

1.  Verify the bucket MAC of every bucket the command will change, including the row MAC of each row in those buckets. Recomputing a bucket MAC without this step would give a tampered row a valid MAC.
2.  When appending operations, make the scoped comparison and the sequence check described in [Agreement Between Tables](#agreement-between-tables).
3.  Apply the row changes and store each new row MAC.
4.  Recompute the bucket MAC of each changed bucket.
5.  Recompute the table MAC of each changed table.

### Failure Handling

- **Commands:** A failed verification aborts the command with the tamper-check kind of `storage_error` (exit `1`) before any write.
- **`workspace doctor`:** The doctor runs strictly read-only (`NP-DIAGNOSTICS-001`, `NP-CMD-WORKSPACE-004`). When a workspace has an unupgraded schema (`0 < PRAGMA user_version < current`), it does not auto-upgrade and instead reports a single `error`-severity `workspace_integrity` finding (`ticket_ids: []`, `fixable: false`, exit `0`) with mode-appropriate upgrade remediation (directing `nitpicking` users to `nitpicking workspace upgrade`, and directing `nit` callers to the workspace administrator without naming `nitpicking` or `workspace upgrade` per `NP-NIT-011`). On a current-schema workspace, the doctor verifies every row MAC, bucket MAC, and table MAC across all protected tables — including the per-state tally table (`workspace_tallies`), cross-checking its per-state ticket and comment counters against the verified `tickets` and `ticket_comments` tables — and checks the FTS5 index as described in [Full-Text Search (FTS5)](#full-text-search-fts5). It reports one `error`-severity `workspace_integrity` finding per protected table, other than `local_claims`, that fails MAC verification (with empty `ticket_ids` and a `message` that names the table and counts its failing rows and buckets per `NP-DIAGNOSTICS-002`), and an `error`-severity `workspace_integrity` finding for `workspace_tallies` if its MAC-verified counts disagree with the verified `tickets` and `ticket_comments` tables (naming `workspace_tallies` and giving the stored and actual counts of each state that differs). It compares the counts whenever those three tables verify, even if another table fails. When `operations` verifies, the doctor also makes the full comparison described in [Agreement Between Tables](#agreement-between-tables), and reports one `error`-severity `workspace_integrity` finding for each verified materialized table that disagrees (with empty `ticket_ids` and a `message` that names the table, counts its missing, extra, and changed rows, and names affected tickets). When every protected table that holds ticket data verifies, the doctor also checks the operations and the stored rows for [illegal text](#legal-text), and reports all of it in one `error`-severity `workspace_integrity` finding (with empty `ticket_ids` and a `message` that names up to five tickets or comments with the affected field, and counts the rest). When the database cannot be opened or the workspace metadata table fails verification, ticket data cannot be trusted, and the doctor reports a single `workspace_integrity` finding (`NP-DIAGNOSTICS-001`). When the tables that hold ticket data verify cleanly but the FTS5 index is missing, damaged, or out of date, the doctor reports an `error`-severity `search_index` finding (`category: "integrity"`, empty `ticket_ids`, `fixable: true` in `nitpicking`, `fixable: false` in `nit`). Lock-contention timeouts during `workspace doctor` exit `1` (`storage_error`) rather than emitting a diagnostic report (`NP-CMD-WORKSPACE-004`).
- **Damaged Claims in `workspace doctor`:** Claims are not ticket data, so damage to `local_claims` prevents no other check. The doctor inspects that table last, because after SQLite has read a damaged page, it refuses to create the temporary table that the search index check needs. It reports the result as follows:
    - **Only Claims Are Damaged:** One `error`-severity `local_claims` finding (`category: "integrity"`, `fixable: true` in `nitpicking`, `fixable: false` in `nit`), whose `ticket_ids` are the existing tickets with an untrusted claim. Its advice is to run [the repair](#claim-repair).
    - **The Workspace Has Other Damage:** If there is any `workspace_integrity` finding, one more such finding with empty `ticket_ids` reports the claims, because `NP-DIAGNOSTICS-001` allows a separate check only for damage that is limited to claims. Its advice is to replace the workspace, which removes the claims as well.
    - **The Claims Cannot Be Read:** If SQLite cannot read the table, one `workspace_integrity` finding reports that, because the repair cannot fix it. The other checks still run.

### Claim Repair

`nitpicking workspace fix local_claims` removes the claims that cannot be trusted, and keeps the others with their author, time, and token digest. It changes no ticket, operation, or other table, and writes nothing if every claim can be trusted.

A claim can be trusted only if every level of MACs above it verifies:

| What Fails                                                                                    | What the Repair Removes    |
|-----------------------------------------------------------------------------------------------|----------------------------|
| The row check, the [legal text](#legal-text) of the author, or the length of the token digest | That claim                 |
| A bucket MAC                                                                                  | Every claim in that bucket |
| The table MAC                                                                                 | Every claim                |

- **Why a Valid Row Is Not Enough:** The repair ends by signing the table again, which makes every remaining row look genuine. An older copy of a claim has a valid row MAC, and a valid bucket MAC if that was copied with it, so only the levels above reveal it. When it is unclear which claim is wrong, removing too many is safer than keeping a bad one.
- **Independent Levels:** The three levels are verified separately. The counts of failing rows and buckets in other findings are not enough, because they mention the table MAC only when nothing else fails.
- **Missing Claims:** A deleted claim makes its bucket MAC fail, and can leave the bucket empty. When a bucket MAC or the table MAC fails, the finding, the preview, and the receipt therefore say that a claim may be missing, and so does the confirmation prompt. Nothing records which ticket it was for.
- **Moved Claims:** If the ticket ID of a claim is edited, its old bucket and its new bucket both fail, and the claim is reported like a deleted one. If both IDs fall into the same bucket, which happens by chance once in `bucket_count` edits, only the row check fails. The result then names the ticket that the row was moved to, and nothing shows that another ticket lost its claim.
- **Untrusted Values:** No output shows the author of an untrusted claim. The finding, the prompt, the preview, and the receipt show its ticket ID only if it has the canonical form and belongs to an existing ticket, and only count other claims. An error of any command that reads a damaged claim names its ticket ID only if it has the canonical form. Otherwise, a forged row could put any text in front of an agent.
- **Preconditions:** The repair and its preview fail before anything is written in these cases:
    - **Unreadable Claims:** SQLite cannot read `local_claims` or its MACs.
    - **Triggers:** The database has any trigger. Nitpicking creates none, and no MAC covers the schema. A trigger could keep the rows that the repair deletes, which it would then sign, or change other tables.
    - **Damaged Tickets:** `tickets` does not verify. That table supplies the ticket IDs.
- **Confirmation:** Removing a claim can let two agents work on the same ticket, so the repair asks for confirmation at the controlling terminal. `--dry-run` shows the same list without asking, and opens the workspace read-only. If every claim can be trusted, the command does not ask either.

### Recovery Advice

A damaged search index and damaged claims each have a fix, which `remediation` names. For any other damage, `nitpicking workspace doctor` gives steps in `remediation` that end in a healthy workspace restored from a bundle:

1.  Run `bundle create` to save a new bundle. On the current schema, this needs only `workspace_meta` and `operations`, so it often works when other tables are damaged. If it fails, as it always does on a prior schema, use the latest existing bundle.
2.  Move `.np/` out of the project and rename it. Under its old name, commands run below its new location would find it and use it.
3.  Run `workspace init` in the same place, then `bundle restore`.

- **Losses:** The advice says that local claims and any operations missing from the bundle will be lost.
- **No `workspace reset`:** A reset discards the operations before the bundle is known to be good, and it fails if `workspace_meta` is damaged. Moving `.np/` keeps the old data and works for every kind of damage.
- **Explicit Path:** Each command includes `--workspace`. Without it, a user who ran doctor with `--workspace` or `--prefix` could change a different workspace.
- **Paths That Cannot Be Displayed:** A path can contain control characters or invisible characters, such as an escape sequence or a right-to-left override. Quoting protects the shell from them, but not the terminal that displays the advice, so the user could read and copy a different path. The commands then name the placeholder `<project_dir>`, and the advice identifies the directory by its path with those characters escaped.
- **Disagreeing Tables:** When stored rows disagree with the operations, or tallies disagree with stored rows, the operations may be out of date. Every `workspace_integrity` finding then also suggests `bundle merge` with an earlier bundle.
- **Access Problems:** For `io_error`, such as missing permissions, the advice is to check access and run doctor again first.
- **Failed Commands:** When `workspace upgrade`, `workspace fix search_index`, `workspace fix local_claims`, `workspace reset`, or `bundle restore` fails because the workspace is damaged, its `hint` gives the same steps. Doctor does not verify a prior schema, and it cannot tell whether SQLite can drop a damaged search index, so the failed command may be the first to find the damage.

### Limits

- **Whole-Database Rollback:** Replacing the database file with an older copy is not detected, because the older copy is internally consistent.
- **Deleted Operations Without Effect:** A write can succeed after a deletion that leaves the stored rows unchanged, if the sequence check does not reveal it either. That happens when only the newest operations in the log were deleted, or when another edit hides the gap, such as an added row: the row count is not authenticated. The ticket keeps its state, and `workspace doctor` still reports the edit.
- **Missing Child Rows:** If a child row is deleted, or edited to name a parent outside the query or no parent, nothing under its real parent shows that a child is missing. A descendant filter can then treat that parent as a leaf. Detecting this would require verifying all of `tickets` in every such query, including `ready` and `claim next`. `workspace doctor` reports the edit.
- **Whole-Table Rollback:** Replacing one table together with its bucket MACs and table MAC with an older copy made under the same salt leaves every MAC valid, because no MAC binds one table to another. The comparisons in [Agreement Between Tables](#agreement-between-tables) detect this for `operations` and the materialized tables, unless the older copy of `operations` lacks only operations that do not affect the stored rows, and the tally cross-check detects it for `workspace_tallies`. It is not detected for `local_claims` or `workspace_meta`, or when every table that disagrees is replaced together. Claims that were released since the copy was made are then active again, and [the repair](#claim-repair) keeps them. `workspace reset` and `workspace upgrade` invalidate earlier copies by replacing the salt; `bundle restore` does not.
- **Indexes:** No MAC covers a SQLite index, and commands read through indexes. An index that disagrees with its table can make intact rows fail verification, or hide rows from a query. SQLite updates a table and its indexes in the same transaction, so such an index results only from editing the bytes of the file, or from a deliberate edit of `sqlite_schema`. Nitpicking does not look for such an index, report it, or work around it.
- **Key Extraction:** A party that extracts the application secret from an executable can compute valid MACs. The mechanism detects edits made with general-purpose tools; it does not resist a determined attacker.
- **Confidentiality:** Database content is readable without the key. Nothing stored is secret, since claim tokens are stored only as digests.


## Domain Policies and Scope

- **Timestamp Ceiling:** Support UTC timestamps through `9999-12-31T23:59:59.999Z` (`253402300799999` ms), matching the CLI specification floor, and reject timestamps above that ceiling (`NP-TYPES-005`–`008`, `NP-WRITES-001`, `NP-CMD-BUNDLE-001`).
- **Built-In `np-*` Labels:** Define no built-in durable or virtual `np-*` labels in v1. Preserve, reduce, display, and filter any durable `np-*` labels that arrive through bundles (`NP-TYPES-012`, `NP-CMD-TICKET-003`).
- **Hybrid Logical Clock:** Advance the workspace HLC using the standard HLC update rule described in [`specs/cli/37_IMPLEMENTATION_APPROACHES.md`](../specs/cli/37_IMPLEMENTATION_APPROACHES.md) inside each mutating transaction (`NP-WRITES-001`).
- **Automated Fixes (`workspace fix`):** Implement the three mandatory parent-hierarchy fixes (`dangling_parent`, `parent_cycle`, `depth_exceeded`) in both executables (`NP-DIAGNOSTICS-003`), plus two `nitpicking`-only extension checks that emit no CRDT operations: `search_index` atomically rebuilds the FTS5 index from the MAC-verified materialized tables and leaves local claims untouched, and `local_claims` removes the claims that cannot be trusted ([Claim Repair](#claim-repair)). Both ask for confirmation at the controlling terminal before they change anything; the other three do not. In `nit`, both fail with `validation_error` (`NP-NIT-010`). None of the specification's seven optional checks are implemented as automated fixes in v1.
- **Bundle File Atomicity:** For `bundle create` and `bundle combine`, write the complete encoded bundle to a temporary file in the destination directory, sync it to disk, and atomically rename it into place so interrupted writes never corrupt or truncate a destination file (`NP-CONCURRENCY-003`, `NP-OPERATIONAL-SAFETY-001`).
- **Author Name Generation (`author`):** Generate valid `Author` values (`NPB1-TYPE-007`) in the form `<adjective>-<noun>-<xxx>`, combining 256 distinct lowercase ASCII adjectives, 256 distinct lowercase ASCII nouns, and 3 lowercase Crockford Base32 characters (`0`–`9` and `a`–`z`, excluding `i`, `l`, `o`, and `u`) for `2,147,483,648` total combinations (31 bits) (`NP-CMD-AUTHOR-001`).
    - **Seeded and Unseeded Modes:** When `--seed` is supplied (including `--seed ""` as a valid distinct seed), derive the adjective, noun, and 3-character suffix deterministically from the seed within the same implementation version. When `--seed` is omitted, draw them from an unpredictable randomness source.
    - **Uniqueness Goal:** The design target is making it extremely unlikely that two sessions working on the same workspace during the same couple of days receive the same name — rather than aiming for global uniqueness or strict all-time uniqueness within a workspace. Thirty-one bits still come fairly close to practical workspace-lifetime uniqueness, and 65,536 word pairs keep names visually distinct even when a reader only glances at the words.


## CLI Conventions

- **Flag Parsing:** Using `urfave/cli/v3`, both executables accept flags both before and after positional arguments, support `--no-<flag>` companions for two-state boolean flags (rejecting `--<flag>` and `--no-<flag>` together with `validation_error`), reject unknown flags and extra positional arguments, and print group help with exit `0` when a command group is invoked bare (`NP-HELP-001`, `NP-FLAGS-009`).
- **`nit` JSON Floor and Error Reasons:** Emit the specification's required JSON field floor without success wrapper envelopes (`NP-NIT-004`, `NP-NIT-012`), adding only `retryable` on `storage_error` envelopes and build provenance (`commit`, `dirty`) on `version`. Use stable `snake_case` `reason` tokens (`NP-NIT-006`, including `stdout_write_failed` for post-commit `stdout` failures per `NP-OPERATIONAL-SAFETY-001`).
- **`nit` Output Isolation:** Never mention the `nitpicking` executable, `nitpicking`-only commands, or any insinuation that a more powerful or companion version of the tool exists anywhere in `nit`'s output — including bare `nit` orientation, `--help` and group-help text, error messages and `hint` fields, and `workspace doctor` diagnostic messages and `remediation` fields (excluding user-authored ticket or comment data echoed from the workspace) (`NP-NIT-011`). Direct unrecoverable or restricted situations (such as a lost `claim_token`, a drifted search index, or corrupted metadata) to a human operator rather than to another CLI.
- **Signals:** Both executables handle `SIGINT` and `SIGTERM` in [`internal/driving/interrupt/`](../internal/driving/interrupt/). The first signal cancels the command's context, so that the command rolls back and removes its temporary files. The process then restores the signal's default action and sends itself the signal again, so its status is the signal's (`NP-EXIT-CODES-002`). An interrupted command prints no error message.
    - **Blocked Commands:** A canceled context cannot release a blocked system call, for example on a stalled network volume. A second signal, or the end of a 2-second grace period, therefore ends the process without waiting for the command. If a full-screen form is open, the process first restores the terminal.
    - **Completed Commands:** A command that succeeds after a signal arrived had already finished its work, so it prints its output and exits `0`.
    - **Ignored Signals:** A signal that was ignored when the process started stays ignored, as shells expect of background jobs.
    - **Windows:** Go reports Ctrl-C and Ctrl-Break as `SIGINT`, and closing the console, logging off, and shutting down as `SIGTERM`. The process exits with `0xC000013A`, the status that Windows gives a process ended by any of these events. After a `SIGTERM` event, Windows ends the process itself within about 5 seconds, so the grace period must stay shorter than that. A process ended by `TerminateProcess`, as `taskkill /F` does, cannot clean up.
    - **Interactive Forms:** While a form is open, the form handles Ctrl-C, and an external editor opened from the form receives it. `SIGTERM` closes the form without saving, but cannot close an open editor: the process ends after the grace period, and the editor stays on the terminal beside the shell. What the user saves there is not used, and the editor's temporary file remains.
- **Implementer Discretion:** Exact SQLite table DDL, MAC binary serialization framing, `claim_token`/`replica_id`/`op_id` string formats, and exact `nit` error `reason` spellings outside the tables in this document are left to implementer judgment provided they satisfy the specifications and the invariants above.


## Terminal UI for `nitpicking`

`nitpicking` renders its human-facing output according to [`NITPICKING_UI_DESIGN.html`](NITPICKING_UI_DESIGN.html). That design assigns a layout pattern to each of the 45 specified leaf commands plus the `workspace upgrade` implementation extension, and defines color use and degradation, viewport scaling, error presentation, and non-TTY output.

- **Precedence:** The specifications leave presentation to each implementation, and the UI design fills that space. Where the UI design and a specification disagree on observable behavior, the specification governs — in particular, `ticket create --claim` must display `claim_author` alongside claim time and `claim_token` (`NP-CMD-TICKET-002`), and `ticket history` must display `comment_id` on `comment_add` entries and render `branch_dismiss` entries (`NP-CMD-TICKET-008`).
- **Interactive Authoring (`--interactive`):** Implement inline `charmbracelet/huh` forms on `stderr` for `ticket create`, `ticket update`, `comment add`, and `state close`. Enable `huh`'s built-in `ExternalEditor(true)` (`ctrl+e`) only insofar as `huh` provides it out of the box; do not write custom `$EDITOR` handoff plumbing.
- **Markdown Rendering:** Parse GFM ticket and comment prose with `github.com/yuin/goldmark` (with its GFM extension) and walk the AST with a lightweight custom TTY renderer enforcing the UI design's 96-column wrap cap, 2-space indent, preserved line breaks and link URLs, literal `<placeholder>` rendering, and `NO_COLOR` safety.
- **Untrusted Text:** A bundle from another replica can contain a title that overwrites or forges table rows, and a path or an error can contain terminal commands. The helpers in `internal/driving/nitpicking/ui/sanitize.go` replace such characters, and every renderer that displays a value from outside the program must use them.
    - **Storage Is Not Trusted for Display:** Free text that reaches a renderer is legal (see [Legal Text](#legal-text)), but it can still contain line breaks and invisible characters. Other stored values, such as identifiers, are not checked when they are read. Someone who can put a `.np/` directory above the working directory can also compute valid MACs for it (see [Limits](#limits)), so the renderers do not assume that those values are valid.
    - **Identifiers, Enum Values, and Workspace Metadata:** Sanitize them always. Valid values are printable ASCII, so sanitizing does not change them.
    - **Free Text:** Sanitize titles, authors, label values, and prose on a TTY only. When piped, emit them verbatim (`NP-TYPES-009`).
    - **Paths, Errors, and Diagnostics:** Sanitize them always. They can contain any byte, and output must be valid UTF-8 (`NP-NITPICKING-005`–`006`).
    - **Column Widths:** Truncate and pad by display columns after sanitizing. Terminals disagree about the width of some character sequences, so use the larger width; otherwise, a title could wrap and imitate a row. For the same reason, build a line that shows a field in full with `fieldLine` (`wrapped_line.go`), which wraps it under the column where the field starts.
    - **Form Fields:** Do not escape the value of an editable field in an interactive form, because saving the form would store the escapes. If the value contains hidden characters, a note beside the field shows them.
- **Scope:** The UI design applies only to `nitpicking`. `nit` emits JSON and bare-invocation Markdown as the specifications define, with no styling.


## Formal Verification (Lean 4)

The repository supports optional, machine-checked Lean 4 proofs and differential verification under `formal/` for high-invariant domain algorithms, starting with the `bundle-format/v1` Causal Tree CRDT reduction. Like the rest of this document, everything under `formal/` is non-normative relative to [`specs/`](../specs/); where a formalization and a specification disagree, the specification governs, and any specification defect uncovered during proving is updated in `specs/` first.

### Workspace Layout and Namespace Structure

Formal verification lives in a standalone top-level Lake workspace under `formal/`, structured to accommodate multiple independent proof areas as coverage grows:

- **Workspace Root:** `formal/lean-toolchain` pins the Lean 4 toolchain version for `elan`; `formal/lakefile.toml` configures the Lake package and compiler options; `formal/README.md` documents local setup and verification commands; `formal/THEOREMS.md` explains how to read verification output and catalogs every proven theorem and differential check; `formal/scripts/` holds the `make verify-formal` output formatter and axiom auditor; and `formal/.lake/` holds local build artifacts and is gitignored (never committed).
- **Multi-Area Namespace:** `formal/Nitpicking.lean` is the root aggregator importing every active proof area so a single `lake build` verifies all formalizations. Each subsystem lives under its own area module and directory:
    - `formal/Nitpicking/BundleV1.lean` and `formal/Nitpicking/BundleV1/` (`Stamp.lean`, `Slot.lean`, `Validation.lean`, `Reduce.lean`, `Convergence.lean`, `CommentDivergence.lean`, `Differential.lean`, and the standalone `OracleMain.lean` executable wrapper) formalize the `bundle-format/v1` Causal Tree CRDT.
    - Future high-invariant proof areas (such as `formal/Nitpicking/Core/` for leaf-only readiness, cycle-safe hierarchy walks, automated `workspace fix` post-conditions, or canonical CBOR framing) add sibling modules under `formal/Nitpicking/` and register themselves in `formal/Nitpicking.lean`. No separate Hybrid Logical Clock warm-up proof is required.

### Zero-Dependency Policy and Completeness Guardrails

- **Zero External Dependencies:** Proof modules depend only on Lean 4 core and `Std`. External Lake packages — specifically Mathlib — are prohibited, keeping builds fast, deterministic, and free of third-party cache churn.
- **Warnings as Errors and Zero `sorry`:** `formal/lakefile.toml` enables warnings-as-errors (`warningAsError`), so any unfinished `sorry` declaration fails `lake build`.
- **Standard Axioms Only:** Key theorems are checked with `#print axioms` to confirm they rely exclusively on Lean's standard axioms (`propext`, `Classical.choice`, and `Quot.sound`), with zero `sorryAx` or custom axioms.
- **Total Well-Founded Definitions:** Specification functions — including the generic slot walk (`NPB1-MODEL-004`) and comment ancestor walk (`NPB1-REDUCE-009`) — must be total and well-founded (never `partial`), proving termination from strict HLC monotonicity (`NPB1-VALID-002`).

### Abstraction Boundary

- **Modeled Verbatim:** Structural validity rules (`NPB1-VALID-002`–`004`, including unique `op_id`, parent existence, strict HLC monotonicity, deduplicated merge unions, and merge-union validity sufficiency) and full Causal Tree reduction (`NPB1-MODEL-003`–`004`, `NPB1-REDUCE-001`–`009`) are formalized verbatim against [`specs/bundle-format/v1/SPEC.md`](../specs/bundle-format/v1/SPEC.md). This covers the 4-tuple operation stamp strict total order, the polymorphic generic slot walk (`competingChildren`, `winningPath`, `winningEnd`, `losingEnds`, and `alternatives`), all ten `op_type` variants, tombstones, `"closed"` precedence, `branch_dismiss` semantics, endpoint deletion suppression, convergence across valid merge unions (commutativity, associativity, idempotence, and list-order invariance), and comment `possibly_diverged_slots` invariants.
- **Left Abstract:** Lexical `NPB1-TYPE-*` syntax rules (such as Crockford Base32 identifier grammar, RFC 9839 Unicode Assignables, length ceilings, and timestamp range bounds) remain abstract in Lean, because Go unit and boundary tests already cover them thoroughly. Two reduction-affecting lexical rules are modeled verbatim as exceptions:
    - Unsigned UTF-8 byte order on string components of the 4-tuple operation stamp (`NPB1-MODEL-003`).
    - ASCII-only case-folding on label keys while preserving the winning operation's original key casing (`NPB1-REDUCE-004`).

### Differential Oracle Strategy

- **Native Lean Oracle:** `formal/Nitpicking/BundleV1/Differential.lean` compiles into a standalone native executable using Lean 4 core's built-in `Lean.Data.Json` (preserving the zero-dependency policy). It reads JSON operation sets and bundles from `stdin` and writes reduced slot outcomes and structural validation results to `stdout`.
- **Go Cross-Check Harness:** An opt-in Go fuzz and boundary test harness drives the compiled oracle and compares its results against `internal/crdt`'s `crdt.Reduce`, `crdt.ValidateBundle`, and `crdt.ValidateMergeUnion`, catching translation drift between the specification, the proven Lean model, and the Go implementation.

### Local Opt-In Workflow

- **`make verify-formal`:** Runs `formal/scripts/verify-formal.sh`, which builds every proof area imported by `formal/Nitpicking.lean` via `cd formal && lake build` (`warningAsError = true`, zero `sorry`), formats each verified module and `#print axioms` check with a plain-English summary from `formal/scripts/theorem-descriptions.tsv`, and exits non-zero if any theorem depends on an axiom outside `{propext, Classical.choice, Quot.sound}`.
- **`make verify-formal-diff`:** Builds the native Lean differential oracle and runs the opt-in Go differential harness against `internal/crdt`.
- **Excluded from CI:** Both targets are strictly local and opt-in for contributors with `elan` and Lean 4 installed. They are intentionally excluded from `make ci` and GitHub Actions so routine pull requests do not re-prove unchanged specifications or require Lean toolchain provisioning in CI.

### Out-of-Scope and Isolation Boundaries

- **Specification Purity:** [`specs/`](../specs/) remains strictly prose, CDDL, and YAML; never embed Lean code or proof dependencies inside specification files.
- **Zero Go Runtime or Build Coupling:** `formal/` stays outside `cmd/`, `internal/`, and `tests/`, with zero effect on `go.mod`, `go.sum`, `CGO_ENABLED=0` static builds, or the `nitpicking` and `nit` executables.
- **Excluded Subsystems:** Do not formalize CLI flag parsing and command dispatch (`internal/driving/`), terminal UI rendering or interactive forms, SQLite WAL/FTS5/filesystem persistence and tamper-detection plumbing (`internal/adapters/driven/sqlite/`), or cryptographic primitives (SHA3-256, HMAC-SHA3-256, and HKDF-SHA3-256).
