# Nitpicking Workspace and Conventions

This directory holds this repository's own Nitpicking backlog bundle alongside the ticket-authoring and agent-workflow conventions currently used to develop Nitpicking. These files are published here as a working, real-world example to give other developers and teams inspiration for how they might organize backlogs, labels, and coding-agent workflows with `nitpicking` and `nit`.

Nothing in this directory is a normative requirement of Nitpicking itself. Nitpicking intentionally leaves label taxonomies, ticket templates, branching models, and agent prompts up to each project; the conventions here simply reflect what currently works well for maintaining this repository and will evolve over time.


## Directory Contents

- [`NP.npb`](./NP.npb) — A portable `bundle-format/v1` Causal Tree CRDT bundle (`NP` prefix) capturing the state of the maintainer's local `.np/` workspace at the end of each branch (updated on a best-effort basis as branches finish). Because `.np/` is local and gitignored, `NP.npb` preserves an inspectable snapshot of the project's tickets, hierarchy, relationships, labels, comments, and history without storing SQLite files or local claims in Git.
- [`TICKET_CONVENTIONS.md`](./TICKET_CONVENTIONS.md) — The current conventions used in this repository for author identity, outcome-focused ticket descriptions and acceptance criteria, the `key:value` label taxonomy (`type:*`, `artifact:*`, `cli:*`, `worker:*`, `tshirt-size:*`, `complexity:*`, `delivery:decomposition`, and the `work:*` and `agent-*` progress labels), dependency links, and backlog hygiene.
- [`WORKFLOW.md`](./WORKFLOW.md) — The current end-to-end execution workflow for AI coding agents picking up a ticket from the local `.np/` workspace, working in an isolated Git worktree, recording progress in labels, checking for new comments, running a fresh-eyes review, integrating cleanly onto the base branch, and closing the ticket.


## Exploring the Bundle Locally

Local `.np/` workspaces are gitignored so each developer's SQLite database and active local claims remain private. To browse this repository's backlog locally using `nitpicking` or `nit`, initialize a local `.np/` workspace with the `NP` prefix and restore from `NP.npb`:

```shell
# Initialize a local workspace with the NP prefix and load the published bundle
nitpicking workspace init NP
nitpicking bundle restore .nitpicking/NP.npb

# Inspect ready leaf tickets, full backlog, or a specific ticket
nitpicking ready
nitpicking query list
nitpicking ticket show <ticket_id> --include-comments
```

If you already have a local `.np/` workspace for this repository, you can compare it against the committed bundle or merge new operations without discarding your own local work:

```shell
# Compare your local .np/ workspace against the committed snapshot
nitpicking bundle compare .nitpicking/NP.npb

# Preview or merge operations from an updated NP.npb into your local workspace
nitpicking bundle merge --dry-run .nitpicking/NP.npb
nitpicking bundle merge .nitpicking/NP.npb
```

When updating the committed snapshot from a local `.np/` workspace at the end of a branch:

```shell
# Export the current local .np/ workspace to .nitpicking/NP.npb
nitpicking bundle create --overwrite .nitpicking/NP.npb
```


## Adapting These Conventions

Treat [`TICKET_CONVENTIONS.md`](./TICKET_CONVENTIONS.md) and [`WORKFLOW.md`](./WORKFLOW.md) as starting points rather than rigid prescriptions. For example, you might keep the `worker:agent` / `worker:pair` / `worker:human` split for autonomous agent queues while replacing the `artifact:*` labels or skipping Git worktrees altogether in a simpler repository.
