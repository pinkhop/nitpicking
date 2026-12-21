# Nitpicking CLI (`nitpicking` and `nit`) — Specification

- **Version:** 1.0.2
- **Version Date:** 2026-12-20
- **Status:** Approved

This specification is organized as one chapter per file in this directory. Chapters 1–5 set out the purpose, scope, assumptions, constraints, and conformance conventions; chapters 6–23 define the requirements shared by every command; chapter 24 summarizes the commands; chapters 25–36 each define the commands under one top-level command word; and chapters 37–39 hold implementation notes, deliberate omissions, and the single list of referenced resources for all chapters. A requirement identifier names its defining chapter: its family is that chapter's filename stem with underscores written as hyphens ([Conventions and Conformance](./05_CONVENTIONS_AND_CONFORMANCE.md)).

| Chapter | Title | ID Family |
| --- | --- | --- |
| 1 | [Purpose](./01_PURPOSE.md) | — |
| 2 | [Scope](./02_SCOPE.md) | — |
| 3 | [Assumptions](./03_ASSUMPTIONS.md) | — |
| 4 | [Constraints](./04_CONSTRAINTS.md) | — |
| 5 | [Conventions and Conformance](./05_CONVENTIONS_AND_CONFORMANCE.md) | — |
| 6 | [Workspace State Layers and Conformance Unit](./06_MODEL.md) | `NP-MODEL` |
| 7 | [Input Parsing and Comparison Rules](./07_TYPES.md) | `NP-TYPES` |
| 8 | [Hierarchy, Depth, and Structural Anomalies](./08_HIERARCHY.md) | `NP-HIERARCHY` |
| 9 | [Read Model, Computed Readiness, and `reasons_not_ready`](./09_READINESS.md) | `NP-READINESS` |
| 10 | [Local Claims and Token Handling](./10_CLAIMS.md) | `NP-CLAIMS` |
| 11 | [Writing Operations: Stamping, HLC Advancement, Causality, and No-Ops](./11_WRITES.md) | `NP-WRITES` |
| 12 | [Merging and `MergeReport` Conflict Classification](./12_MERGE.md) | `NP-MERGE` |
| 13 | [Diagnostic Checks and Automated Fixes](./13_DIAGNOSTICS.md) | `NP-DIAGNOSTICS` |
| 14 | [Errors](./14_ERRORS.md) | `NP-ERRORS` |
| 15 | [Randomness](./15_RANDOMNESS.md) | `NP-RANDOMNESS` |
| 16 | [Concurrency](./16_CONCURRENCY.md) | `NP-CONCURRENCY` |
| 17 | [Help, Grammar Errors, and Discoverability](./17_HELP.md) | `NP-HELP` |
| 18 | [Shared Flags, Environment Variables, and Workspace Discovery](./18_FLAGS.md) | `NP-FLAGS` |
| 19 | [Exit Codes and Error Precedence](./19_EXIT_CODES.md) | `NP-EXIT-CODES` |
| 20 | [Ordering](./20_ORDERING.md) | `NP-ORDERING` |
| 21 | [Operational Safety](./21_OPERATIONAL_SAFETY.md) | `NP-OPERATIONAL-SAFETY` |
| 22 | [`nit` Interface](./22_NIT.md) | `NP-NIT` |
| 23 | [`nitpicking` Interface](./23_NITPICKING.md) | `NP-NITPICKING` |
| 24 | [Command Overview (Non-normative)](./24_COMMAND_OVERVIEW.md) | — |
| 25 | [Commands: `ready`](./25_CMD_READY.md) | `NP-CMD-READY` |
| 26 | [Commands: `ticket`](./26_CMD_TICKET.md) | `NP-CMD-TICKET` |
| 27 | [Commands: `state`](./27_CMD_STATE.md) | `NP-CMD-STATE` |
| 28 | [Commands: `claim`](./28_CMD_CLAIM.md) | `NP-CMD-CLAIM` |
| 29 | [Commands: `query`](./29_CMD_QUERY.md) | `NP-CMD-QUERY` |
| 30 | [Commands: `rel`](./30_CMD_REL.md) | `NP-CMD-REL` |
| 31 | [Commands: `label`](./31_CMD_LABEL.md) | `NP-CMD-LABEL` |
| 32 | [Commands: `comment`](./32_CMD_COMMENT.md) | `NP-CMD-COMMENT` |
| 33 | [Commands: `workspace`](./33_CMD_WORKSPACE.md) | `NP-CMD-WORKSPACE` |
| 34 | [Commands: `bundle`](./34_CMD_BUNDLE.md) | `NP-CMD-BUNDLE` |
| 35 | [Commands: `author`](./35_CMD_AUTHOR.md) | `NP-CMD-AUTHOR` |
| 36 | [Commands: `version`](./36_CMD_VERSION.md) | `NP-CMD-VERSION` |
| 37 | [Recommended Implementation Approaches (Non-normative)](./37_IMPLEMENTATION_APPROACHES.md) | — |
| 38 | [Deliberate Omissions](./38_DELIBERATE_OMISSIONS.md) | — |
| 39 | [Referenced Resources](./39_REFERENCED_RESOURCES.md) | — |
