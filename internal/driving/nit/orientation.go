package nit

// bareOrientationMarkdown is printed to stdout when nit is invoked with zero args and zero flags (NP-NIT-001).
const bareOrientationMarkdown = `# nit — Agent-Safe Local Issue Tracker CLI

` + "`nit`" + ` is a strictly non-interactive, JSON-only CLI for local ` + "`.np/`" + ` ticket workspaces.

## Ticket Model & Safety Rules

- **Uniform ` + "`ticket`" + ` Entity:** Every work item is a ` + "`ticket`" + ` identified by ` + "`<PREFIX>-<6-char>`" + ` (no ` + "`epic`" + `/` + "`task`" + ` roles).
- **Three User-Visible States:** ` + "`open`" + `, ` + "`deferred`" + `, and ` + "`closed`" + ` (closure is irreversible). ` + "`nit`" + ` never deletes tickets — close a ticket with a ` + "`closing_reason`" + ` explanation instead.
- **Leaf-Only Readiness:** An ` + "`open`" + ` ticket is ` + "`ready`" + ` only when it has no children, no active local claim, no unresolved blockers (direct or inherited), and only ` + "`open`" + ` ancestors. Non-ready tickets report all active ` + "`reasons_not_ready`" + ` tokens.
- **Local Claims & Secret Tokens:** ` + "`claim acquire`" + ` and ` + "`claim next`" + ` issue a one-time ` + "`claim_token`" + ` on ` + "`stdout`" + `. Lost ` + "`claim_token`" + ` values cannot be retrieved or broken via ` + "`nit`" + `, so always capture ` + "`stdout`" + ` and persist your token; escalate to a human operator if a claim becomes stuck.
- **Idle Queue Exit Code:** ` + "`nit claim next`" + ` exits with code ` + "`6`" + ` (` + "`no_ready_ticket`" + `) when zero ready tickets match — distinct from exit ` + "`3`" + ` (` + "`not_found`" + `) for a missing workspace — so polling agents should treat exit ` + "`6`" + ` as idle rather than fatal.

## Invocation & JSON Conventions

- All successful commands write a single RFC 8259 JSON value to ` + "`stdout`" + ` and nothing to ` + "`stderr`" + `; failures write a JSON error object to ` + "`stderr`" + ` and nothing to ` + "`stdout`" + `.
- Pass positional arguments and named flags (` + "`--flag value`" + `).
- Four commands read a single UTF-8 JSON object from ` + "`stdin`" + ` (all other commands ignore ` + "`stdin`" + `):
  - ` + "`nit ticket create`" + `: ` + "`{\"title\":\"...\", \"priority\":\"P2\", \"description\":\"...\", \"acceptance_criteria\":\"...\", \"parent\":\"...\", \"labels\":{\"k\":\"v\"}}`" + `
  - ` + "`nit ticket update <ticket_id>`" + `: ` + "`{\"title\":\"...\", \"description\":\"...\", \"acceptance_criteria\":\"...\", \"priority\":\"P1\", \"parent\":\"...\"|null}`" + `
  - ` + "`nit comment add --ticket <ticket_id>`" + `: ` + "`{\"body\":\"...\"}`" + `
  - ` + "`nit state close <ticket_id>`" + `: ` + "`{\"closing_reason\":\"...\"}`" + `

## Shared Flags & Environment Variables

- ` + "`--workspace <path>`" + ` (` + "`NP_WORKSPACE`" + `): explicit ` + "`.np/`" + ` or project parent directory
- ` + "`--prefix <prefix>`" + ` (` + "`NP_PREFIX`" + `): project prefix (1–10 uppercase ASCII letters)
- ` + "`--author <name>`" + ` (` + "`NP_AUTHOR`" + `): acting caller identity for mutating and claim-acquiring commands

## Quick Start

1. Generate a session author name: ` + "`nit author --seed my-agent`" + `
2. List ready work or claim next ready ticket: ` + "`nit ready`" + ` / ` + "`nit claim next --author \"$AUTHOR\"`" + `
3. Inspect a ticket: ` + "`nit ticket show <ticket_id> --include-comments`" + `
4. Create or update tickets: ` + "`nit ticket create --author \"$AUTHOR\" < ticket.json`" + `
5. Record progress: ` + "`nit comment add --ticket <ticket_id> --author \"$AUTHOR\" < comment.json`" + `
6. Transition state: ` + "`nit state close <ticket_id> --author \"$AUTHOR\" --claim-token \"$TOKEN\" < close.json`" + ` (also ` + "`state defer`" + ` / ` + "`state undefer`" + `)
7. Query backlog: ` + "`nit query list`" + `

## Commands

- ` + "`ready`" + ` — List ready leaf tickets
- ` + "`ticket`" + ` — Create, show, update, view history, and track descendant progress
- ` + "`state`" + ` — Close, defer, and undefer tickets
- ` + "`claim`" + ` — List, acquire, claim next ready, and release local claims
- ` + "`query`" + ` — List, blocked, closable, search, and tally workspace tickets
- ` + "`rel`" + ` — Add, remove, summarize, graph, and tree relationships
- ` + "`label`" + ` — Set, remove, propagate, and list labels
- ` + "`comment`" + ` — Add, show, and search comments
- ` + "`workspace`" + ` — Inspect info, run doctor diagnostics, and apply allowlisted fixes
- ` + "`author`" + ` — Generate a valid session author name
- ` + "`version`" + ` — Show CLI, spec, and bundle version metadata

Run ` + "`nit --help`" + ` or ` + "`nit <group> <subcommand> --help`" + ` for exact flags and usage.
`
