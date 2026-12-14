# 2. Scope


## In Scope

- The conceptual workspace state model (durable operation set, materialized tickets, computed properties, and strictly local state) and the conformance unit consisting of a distribution of both `nitpicking` and `nit` operating on one shared `.np/` workspace store.
- Lenient CLI input parsing and comparison rules (`TicketID`, `CommentID`, `Priority`, `LabelFilter`, `ClosingReason`, UTC timestamps, UTF-8 and RFC 9839 validation, and label/author case-folding).
- Bounded parent-child hierarchy rules, cycle-safe traversal, leaf-only computed readiness (`ready` and simultaneous `reasons_not_ready`), and the unified read model.
- Strictly local, claim-token-protected work claims and secret `claim_token` redaction.
- Hybrid Logical Clock (HLC) advancement, causal operation emission, idempotent no-ops, merge convergence, `MergeReport` conflict classification, and read-only bundle comparison.
- Read-only workspace health diagnostics (12 checks across integrity, dependency graph health, and lifecycle hygiene) and named, idempotent automated fixes.
- Shared CLI conventions, help and bare-invocation rules, shared flags and environment variables (`NP_WORKSPACE`, `NP_PREFIX`, `NP_AUTHOR`), prefix-aware upward `.np/` workspace discovery, exit codes (`0`–`7`), cross-category error precedence, concurrency, and interruption safety.
- The `nit` JSON-only interface (bare Markdown orientation, strict `stdin` JSON payloads, floor-not-ceiling RFC 8259 JSON `stdout` and `stderr`, trust-boundary allowlist on `workspace fix`, and permanent command exclusions) and the `nitpicking` human-oriented interface (canonical authoring flags with optional richer input mechanisms, normative presentation freedom, optional destructive confirmations, and canonical identifier display).


## Out of Scope

- Durable operation schemas, canonical value forms, Causal Tree structural validity, deterministic reduction, and version `1` CBOR Sequence wire encoding — governed by [`specs/bundle-format/v1/SPEC.md`](../bundle-format/v1/SPEC.md).
- Direct workspace-to-workspace merging, portable plain JSON/JSONL bulk `export` and `import`, external issue-tracker bridges (such as Jira, GitHub Issues, or Linear), and legacy database migration.
- Agent Skill file installation, shell completion scripts, git merge-conflict drivers, bundle surgery, fleet management, analytics, and local web UIs.
- Background daemons, remote network synchronization, user accounts, authentication servers, version-control hooks, and coding-agent hooks.
- Internal implementation languages, CLI parsing frameworks, terminal rendering libraries, on-disk `.np/` storage layouts, and packaging formats.
