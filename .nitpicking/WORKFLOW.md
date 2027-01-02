# Ticket Execution Workflow

End-to-end workflow for claiming a ticket in this repository's local issue tracker — either a ticket specified by the user or the next ready ticket — and taking it to completion (closed, or for `delivery:decomposition` tickets, decomposed into child tickets and handed back). Work on exactly one ticket per session, then stop.


## 1. Claim and Create a Worktree

1.  Run `nit` with no arguments and read its instructions.
2.  Establish one acting author identity for the session and assign it to `AUTHOR` following the **Author Identity** section of [`TICKET_CONVENTIONS.md`](./TICKET_CONVENTIONS.md#author-identity) (typically by running `nit author` once at session start). Reuse that exact `--author "$AUTHOR"` value on every mutating and claim-acquiring command for the whole session so all updates can be traced back to the session; do not change or regenerate `AUTHOR` mid-session.
3.  Run `git status`. If there are uncommitted changes, stop and ask the user before claiming anything. Record the absolute repository path as `MAIN` and the current branch as `BASE`. If `HEAD` is detached, stop and ask the user.
4.  Claim the ticket:
    - If the user instructed you to work on a specific ticket, run `nit claim acquire <id> --author "$AUTHOR" --workspace "$MAIN"`. If claiming fails (for example, exit code 3 if the ticket is not found or exit code 4 if it is already claimed), report the failure to the user and stop.
    - Otherwise, run `nit claim next --label worker:agent --author "$AUTHOR" --workspace "$MAIN"`. Exit code 6 means nothing is ready: report this to the user and stop.
5.  Save the `claim_token` to a file outside the repository immediately. It is shown only once. Never put it in a comment, commit, or repository file.
6.  Mark the start of work by setting the four [work labels](./TICKET_CONVENTIONS.md#work-labels), one per command, with `nit label set <label> --ticket <id> --author "$AUTHOR" --workspace "$MAIN"`: `work:started`, `agent-model:<model>`, `agent-effort:<effort>`, and `agent-harness:<harness>`. Set all four even if the ticket already carries them from an earlier session. If `nit ticket show <id> --workspace "$MAIN"` shows that the ticket already carries `work:started`, an earlier session stopped without pausing: set `work:paused` first and then `work:started`, because setting a label to the value it already has records nothing.
7.  If the ticket will change repository files, ensure `.worktrees/` is ignored by Git (for example, in `.git/info/exclude`) and create the worktree: `git -C "$MAIN" worktree add -b "ticket/<id>" "$MAIN/.worktrees/<id>" "$BASE"`. If the branch or directory already exists, stop and ask the user; it may hold unfinished work. (Skip steps 7–9 for tracker-only tickets such as `delivery:decomposition`.)
8.  If you use `mise`, run `mise trust` in the worktree directory so `mise.toml` is trusted.
9.  Do all edits, tests, and commits in that worktree. Do not touch files in `MAIN`, and instruct any subagent to work in the worktree as well.

The local tracker database (`.np/`) is gitignored and exists only in `MAIN`. Pass `--workspace "$MAIN"` on every `nit` command. Never export `NP_WORKSPACE`: the blackbox tests inherit it and could write to the real tracker.


## 2. Understand the Ticket and Its Boundaries

Read these before planning or editing:

- **The Ticket:** `nit ticket show <id> --include-comments --workspace "$MAIN"`. Comments may refine or override the description.
- **Parent and Siblings:** Find them with `nit rel tree <id> --expand siblings --workspace "$MAIN"`, then run `nit ticket show <id> --include-comments --workspace "$MAIN"` on the parent and each sibling. Note what each sibling owns.
- **Relationships:** Run `nit rel summary --include-closed --workspace "$MAIN"`. Show every ticket that directly blocks, is blocked by, or is related to yours, and skim the rest of its cluster. Closed blockers often explain decisions you should build on.
- **The Code and Specs:** Inspect the code and specifications the ticket refers to, and check that the ticket's claims are still true.

Work only on what is in scope for your claimed ticket. Work owned by another ticket — or any unrelated issue you uncover — is out of scope, even if it is easy to fix. Whenever you find something outside this ticket's scope that needs investigation or resolution, follow [Handling Out-of-Scope Issues](#handling-out-of-scope-issues) below rather than fixing it here.

If the ticket lacks a `tshirt-size` or `complexity` label, set the missing one now, before you start the work, following [Required Estimate Labels](./TICKET_CONVENTIONS.md#required-estimate-labels). Leave an existing estimate as it is; if it looks wrong, say so in your plan.


## 3. Post Your Plan

Comment on the ticket with your understanding of the problem, your approach, how you will verify each acceptance criterion, and what you are leaving to other tickets. Then continue without waiting for approval.

Post comments by piping JSON to `nit comment add <id> --author "$AUTHOR" --workspace "$MAIN"`, in the form `{"body":"..."}`. Comments cannot be edited, so check them before posting — and keep them public-safe (use repository-relative paths such as `.worktrees/<id>`, and never paste absolute local paths, OS usernames, signing-tool details, or internal conversation UUIDs).

Citing commit IDs in ticket comments and closing reasons is discouraged on in-flight branches whose history may be rewritten (rebased, squashed, split, or reordered) before merging to `main` — reference affected behaviors, files, symbols, or ticket IDs instead. Mentioning a commit ID is not prohibited when it adds durable value, such as citing an already-merged commit on `main`, a tagged release, or a specific regression or bisect point.


## 4. Do the Work

**If the ticket involves code, use red/green TDD**, one behavior at a time:

1.  Write a test and watch it fail for the expected reason.
2.  Make the smallest change that passes, then refactor with the tests green.

If you are adding tests for existing code and a new test passes immediately, prove it can fail: temporarily break the code it covers, see it fail, then restore the code. If a test reveals a defect, fix it only if it is within this ticket's scope; otherwise, handle it under [Handling Out-of-Scope Issues](#handling-out-of-scope-issues) below.

**Otherwise,** do the work normally and verify it in a way that suits the task. For a `delivery:decomposition` ticket (or whenever decomposing a ticket into child tickets), the deliverable is the child tickets and their relationships: follow [`TICKET_CONVENTIONS.md`](./TICKET_CONVENTIONS.md) to create unclaimed child tickets under `<id>`, propagate any `initiative` and/or `root` label present on `<id>` to its descendants (`nit label propagate initiative --ticket <id> --author "$AUTHOR" --workspace "$MAIN"` and/or `nit label propagate root --ticket <id> --author "$AUTHOR" --workspace "$MAIN"`), link `blocks` and `related_to` edges (for example, keeping `artifact:spec` blocking `artifact:code` and leaving downstream implementation details high-level or `deferred` while upstream decisions remain open), and verify the resulting hierarchy with `nit rel tree <id> --workspace "$MAIN"` and `nit ready --workspace "$MAIN"`.

The specifications in `specs/` are authoritative. If the code and spec disagree, follow the spec. If the spec itself seems wrong, stop and ask the user.

Before moving on, run `make lint` and the relevant test suites (`make test-all` for code changes) for repository changes, and check every acceptance criterion.


## 5. Post the Resolution

Comment with what changed and why, the evidence for each acceptance criterion, the checks you ran and their results, and any deviation from the plan.

Then mark the implementation finished: `nit label set work:finished --ticket <id> --author "$AUTHOR" --workspace "$MAIN"`. Leave the label in place through review, fixes, and integration.


## 6. Get a Fresh-Eyes Review

First, [check for new comments](#checking-for-new-comments) and handle any you find.

Then start a fresh subagent (or independent review session) that does not inherit this conversation. Give it the ticket ID, the ticket's acceptance criteria, and how to inspect the work (the full diff including untracked files for repository changes, or the created child ticket IDs and `nit rel tree` output for `delivery:decomposition` tickets). Do not give it your reasoning or conclusions. Give the reviewer these instructions:

- Review critically for correctness, spec conformance, missed edge cases, scope creep, and tests that would still pass if the code were wrong (for `delivery:decomposition` tickets: missing slices, overlapping ownership, wrong `blocks` or `related_to` links, premature implementation detail, unpropagated `initiative` or `root` labels from `<id>`, and missing or inaccurate `worker`, `artifact`, `type`, `tshirt-size`, or `complexity` labels).
- Report each finding with its severity, `file:line`, and a concrete failure scenario.
- Say so plainly if it finds nothing, without padding the list.
- Change nothing — make no edits to files or tickets.

Post the reviewer's complete findings as a comment, including any you disagree with.


## 7. Address the Findings

Verify each finding. For in-scope findings, fix them (using TDD for code fixes) or explain with evidence why no change is needed. For out-of-scope findings, do not fix them in this ticket; follow [Handling Out-of-Scope Issues](#handling-out-of-scope-issues) below. Rerun the checks. If the fixes were substantial, get a second fresh review of them.

Comment with how each finding was handled.


## 8. Commit, Integrate, and Finish

1.  [Check for new comments](#checking-for-new-comments) one last time, before anything reaches `BASE`, and handle any you find.
2.  If a worktree was created, commit the work on `ticket/<id>`, following the commit conventions in `AGENTS.md`. Never push.
3.  If a worktree was created, confirm that `MAIN` is still on `BASE` with no uncommitted changes. If not, stop and ask the user.
4.  If a worktree was created, rebase the worktree branch onto its source branch: `git -C "$MAIN/.worktrees/<id>" rebase "$BASE"`. (Rebasing is permitted here specifically to update a worktree branch from its source branch; never rebase `BASE`, create a merge commit, reset, or cherry-pick.)
    - If `BASE` had moved and commits were replayed, rerun `make lint` and the relevant test suites (`make test-all` for code changes) in the worktree before proceeding.
    - If the rebase hits conflicts that you cannot resolve cleanly and confidently without risking changes from `BASE`, run `git -C "$MAIN/.worktrees/<id>" rebase --abort`, keep the claim and worktree, comment on the ticket that the work is awaiting integration, and stop and ask the user.
5.  If a worktree was created, reconfirm that `MAIN` is still on `BASE` with no uncommitted changes, then move the worktree's commits to `BASE` using a fast-forward merge: `git -C "$MAIN" merge --ff-only "ticket/<id>"`. If that fails because `BASE` moved again in the meantime, repeat from step 4.
6.  Complete the ticket in the tracker:
    - For normal tickets, close it by piping `{"closing_reason":"..."}` to `nit state close <id> --author "$AUTHOR" --claim-token "$TOKEN" --workspace "$MAIN"`. Summarize the resolution in durable terms — what changed, that the changes were reviewed, and that the findings were addressed — rather than pasting ephemeral branch commit hashes.
    - For `delivery:decomposition` tickets, do **not** close the parent (never pass `--cascade`). Release the claim with `nit claim release <id> --claim-token "$TOKEN" --workspace "$MAIN"` so the parent stays `open` and automatically non-ready until all children close.
7.  If a worktree was created, clean up with `git -C "$MAIN" worktree remove "$MAIN/.worktrees/<id>"` and `git -C "$MAIN" branch -d "ticket/<id>"`. Do not force either one; if either refuses, tell the user why.
8.  Report back briefly: the ticket, what changed (or the child tickets created), what the review found, the commits (when applicable), and any out-of-scope issues you commented on or filed as new tickets (including their IDs).


## Checking for New Comments

Other authors — the user, a reviewer, or another agent — may comment on your ticket while you work. Such a comment may carry an instruction, a correction, or information that changes the right approach. Check for new comments at the two points this workflow names: before the fresh-eyes review, and before integrating into `BASE`.

1.  Run `nit ticket show <id> --include-comments --workspace "$MAIN"` and find every comment from an author other than `$AUTHOR` that you have not yet handled. If there are none, continue.
2.  Treat each new comment as you treated the ticket's comments in section 2: it may refine or override the description. Incorporate whatever is in scope (using TDD for code changes), then rerun `make lint` and the relevant test suites. Handle whatever is out of scope under [Handling Out-of-Scope Issues](#handling-out-of-scope-issues).
3.  If a comment conflicts with the acceptance criteria or the specifications, or you cannot tell what it asks for, stop and ask the user.
4.  Comment with how you handled each new comment, including any that needed no change and why.
5.  If new comments led to substantial changes after the fresh-eyes review, get a fresh review of those changes before integrating.


## Handling Out-of-Scope Issues

Whenever you encounter a bug, gap, or other issue outside the scope of your claimed ticket that needs investigation or resolution, do not fix it in the current ticket. Instead:

1.  Search the tracker first with `nit query search "<terms>" --include-comments --workspace "$MAIN"` (and check `nit query list --state open --workspace "$MAIN"` if needed) to see whether a ticket already covers the issue.
2.  If an existing ticket covers it and your observation adds useful context, add a comment to that ticket with `nit comment add <other_id> --author "$AUTHOR" --workspace "$MAIN"`.
3.  If no existing ticket covers it, create a new ticket without claiming it by piping JSON to `nit ticket create --author "$AUTHOR" --workspace "$MAIN"` (do not pass `--claim`, and do not start working on it). Read and follow the authoring, labeling, dependency, and backlog hygiene conventions in [`TICKET_CONVENTIONS.md`](./TICKET_CONVENTIONS.md), passing `--workspace "$MAIN"` on every `nit` command and `--author "$AUTHOR"` on mutating commands.


## If You Can't Finish

Closing is irreversible, so never close a ticket with unmet acceptance criteria or failing checks. Instead, comment with what is done, what remains, and what is blocking you. Leave the worktree and branch in place, and include their names in your comment and report. Then set `work:paused` with `nit label set work:paused --ticket <id> --author "$AUTHOR" --workspace "$MAIN"`, release the claim with `nit claim release <id> --claim-token "$TOKEN" --workspace "$MAIN"`, and report the block to the user, including any uncommitted changes you left behind.
