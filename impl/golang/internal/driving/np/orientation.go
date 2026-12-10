package np

const bareOrientationMarkdown = `# np — Nitpicking Agent CLI

` + "`np`" + ` is the local-first, JSON-only CLI for Nitpicking ticket workspaces.

## Model & Safety Rules

- **Uniform Tickets:** Every item is a ` + "`ticket`" + ` with state ` + "`open`" + `, ` + "`deferred`" + `, or ` + "`closed`" + `.
- **Leaf-Only Readiness:** Only ` + "`open`" + ` leaf tickets with no active claim, no unresolved blockers (direct or inherited), and exclusively ` + "`open`" + ` ancestors are ` + "`ready`" + `. Non-ready open tickets report all active ` + "`reasons_not_ready`" + `.
- **No Deletion:** ` + "`np`" + ` does not delete tickets; close unneeded tickets with a ` + "`closing_reason`" + ` instead.
- **Non-Expiring Local Claims:** Acquiring a claim returns a secret ` + "`claim_token`" + ` on ` + "`stdout`" + `. Lost tokens cannot be recovered or broken via ` + "`np`" + ` (only external administrative tooling can break a claim), so persist every issued token.
- **Idle Queue Exit Code:** ` + "`np claim next`" + ` exits with code ` + "`6`" + ` (` + "`no_ready_ticket`" + `) when the ready queue is empty, distinct from exit ` + "`3`" + ` (` + "`not_found`" + `) for a missing workspace.
- **GFM Prose Fields:** ` + "`description`" + `, ` + "`acceptance_criteria`" + `, ` + "`closing_reason`" + `, and comment ` + "`body`" + ` are treated as GitHub Flavored Markdown (GFM) and stored/emitted verbatim UTF-8 in ` + "`np`" + `.

## Invocation & JSON Conventions

- Designated leaf commands take a single positional primary argument (for example, ` + "`ticket show <ticket_id>`" + `, ` + "`state close <ticket_id>`" + `, ` + "`label set <label> --ticket <ticket_id>`" + `) paired with named flags; remaining commands take named flags only.
- Commands that accept structured payloads (` + "`ticket create`" + `, ` + "`ticket update`" + `, ` + "`comment add`" + `, ` + "`state close`" + `) read a single JSON object from ` + "`stdin`" + `, emit JSON on ` + "`stdout`" + `, and emit structured JSON errors on ` + "`stderr`" + `:

` + "```shell" + `
np ticket create --author agent-1 <<'EOF'
{"title":"Example ticket","priority":"P1"}
EOF

np comment add --ticket APP-a1b2c --author agent-1 < payload.json
` + "```" + `

## Quick Start

- **List Tickets:** ` + "`np query list`" + `
- **List Ready Tickets:** ` + "`np ready`" + `
- **Show a Ticket:** ` + "`np ticket show <ticket_id>`" + `
- **Create a Ticket:** ` + "`np ticket create`" + ` (JSON on ` + "`stdin`" + `; requires ` + "`--author`" + `)
- **Add a Comment:** ` + "`np comment add --ticket <ticket_id>`" + ` (JSON on ` + "`stdin`" + `; requires ` + "`--author`" + `)
- **Change Ticket State:** ` + "`np state close <ticket_id>`" + ` (` + "`closing_reason`" + ` JSON on ` + "`stdin`" + `), ` + "`np state defer <ticket_id>`" + `, or ` + "`np state undefer <ticket_id>`" + ` (requires ` + "`--author`" + `)

## Shared Flags & Environment Variables

- ` + "`--workspace <path>`" + ` (` + "`NP_WORKSPACE`" + `): Explicit ` + "`.np/`" + ` directory or project root.
- ` + "`--prefix <prefix>`" + ` (` + "`NP_PREFIX`" + `): Project prefix (` + "`1`" + `–` + "`10`" + ` uppercase ASCII letters).
- ` + "`--author <name>`" + ` (` + "`NP_AUTHOR`" + `): Acting caller identity for mutations and claims.

## Top-Level Commands

` + "`ready`" + `, ` + "`ticket`" + `, ` + "`state`" + `, ` + "`claim`" + `, ` + "`query`" + `, ` + "`rel`" + `, ` + "`label`" + `, ` + "`comment`" + `, ` + "`workspace`" + `, ` + "`author`" + `, ` + "`version`" + `

Run ` + "`np --help`" + ` or ` + "`np <group> <subcommand> --help`" + ` for full syntax and flags.
`
