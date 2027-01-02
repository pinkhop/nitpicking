package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// BareOrientation returns the human-oriented bare nitpicking output (NP-NITPICKING-001).
func BareOrientation(theme Theme) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s — human-oriented local ticket tracker (.np/ workspaces)\n\n", theme.S(theme.WhiteBold, "nitpicking"))
	sb.WriteString(theme.S(theme.WhiteBold, "Commands:") + "\n")
	cmds := [][2]string{
		{"ready", "List ready leaf tickets"},
		{"ticket", "Create, show, update, delete, history, and progress"},
		{"state", "Close, close-completed, defer, and undefer tickets"},
		{"claim", "List, acquire, next, release, and break local claims"},
		{"query", "List, blocked, closable, search, and tally tickets"},
		{"rel", "Add, remove, summarize, graph, and tree relationships"},
		{"label", "Set, remove, propagate, and list labels"},
		{"comment", "Add, show, and search comments"},
		{"workspace", "Initialize, inspect, diagnose, fix, upgrade, and reset workspaces"},
		{"bundle", "Create, restore, merge, combine, and compare CRDT bundles"},
		{"author", "Generate a valid session author name"},
		{"version", "Show CLI, spec, and bundle version metadata"},
	}
	for _, c := range cmds {
		fmt.Fprintf(&sb, "  %-11s %s\n", theme.S(theme.Cyan, c[0]), c[1])
	}
	sb.WriteString("\n" + theme.S(theme.WhiteBold, "Shared Flags:") + "\n")
	sb.WriteString("  --workspace <path>  Explicit .np/ or parent directory (env: NP_WORKSPACE)\n")
	sb.WriteString("  --prefix <prefix>   Project prefix (env: NP_PREFIX)\n")
	sb.WriteString("  --author <name>     Acting caller identity (env: NP_AUTHOR)\n\n")
	sb.WriteString(theme.S(theme.Dim, "Run nitpicking --help or nitpicking <command> --help for details.") + "\n")
	return sb.String()
}

// RenderTicketCreate renders ticket create confirmation (+ claim_author, claimed_at, claim_token if --claim).
func RenderTicketCreate(res core.TicketCreateResult, cfg DisplayConfig, theme Theme) string {
	res.TicketID = sanitizeIdentifier(res.TicketID)
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s %s  %s\n",
		theme.S(theme.GreenBold, "Created"),
		theme.S(theme.CyanBold, res.TicketID),
		theme.S(theme.Dim, "·  "+formatUTCSecond(res.CreatedAtMS)))
	if res.Claimed {
		claimLine := new(fieldLine).text("  ").styled(theme.MagentaBold, "● claimed by").
			text(" ").startField().styled(theme.WhiteBold, cfg.storedLine(res.ClaimAuthor)).
			text(" ").styled(theme.Dim, "· "+formatUTCSecond(res.ClaimedAtMS))
		sb.WriteString(claimLine.render(cfg, theme))
		sb.WriteString(theme.S(theme.Yellow, "Claim token (shown once — cannot be retrieved later):") + "\n")
		fmt.Fprintf(&sb, "  %s\n", theme.S(theme.WhiteBold, res.ClaimToken))
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --claim-token <token> to state close, state defer, state undefer,\n      claim release, or ticket delete. If lost, use nitpicking claim break.") + "\n")
	}
	return sb.String()
}

// RenderTicketUpdate renders ticket update confirmation.
func RenderTicketUpdate(res core.TicketUpdateResult, cfg DisplayConfig, theme Theme) string {
	res.TicketID = sanitizeIdentifier(res.TicketID)
	res.Changes = sanitizeFieldChanges(res.Changes)
	if len(res.Changes) == 0 {
		return fmt.Sprintf("%s %s  %s\n",
			theme.S(theme.GreenBold, "Updated"),
			theme.S(theme.CyanBold, res.TicketID),
			theme.S(theme.Dim, "(no changes)"))
	}
	line := new(fieldLine).styled(theme.GreenBold, "Updated").text(" ").styled(theme.CyanBold, res.TicketID).
		text("  ").startField().styled(theme.Dim, "(")
	for i, ch := range res.Changes {
		if i > 0 {
			line.styled(theme.Dim, ", ")
		}
		line.styled(theme.Dim, string(ch.Field)+": ")
		switch {
		case ch.IsNil:
			line.styled(theme.Dim, "cleared")
		case ch.Field == crdt.FieldPriority:
			line.priority(crdt.Priority(ch.Value), theme)
		case ch.Field == crdt.FieldParent:
			line.styled(theme.Cyan, ch.Value)
		default:
			line.styled(theme.Dim, cfg.storedLine(ch.Value))
		}
	}
	return line.styled(theme.Dim, ")").render(cfg, theme)
}

// RenderTicketDelete renders leaf confirmation or parent action-delta table.
func RenderTicketDelete(res core.TicketDeleteResult, cfg DisplayConfig, theme Theme) string {
	res.TicketID = sanitizeIdentifier(res.TicketID)
	if !res.HadChildren {
		return fmt.Sprintf("%s %s\n", theme.S(theme.WhiteBold, "Deleted"), theme.S(theme.CyanBold, res.TicketID))
	}
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, o := range res.TicketOutcomes {
			fmt.Fprintf(&sb, "%s\t%s\n", sanitizeIdentifier(o.TicketID), o.Outcome)
		}
		return sb.String()
	}
	var sb strings.Builder
	idW := max(11, len(res.TicketID))
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%s  OUTCOME", padRight("ID", idW))) + "\n")
	for _, o := range res.TicketOutcomes {
		outStr := ""
		switch o.Outcome {
		case "deleted":
			outStr = fmt.Sprintf("deleted (children: %s)", res.ChildrenMode)
		case "detached":
			outStr = theme.S(theme.Dim, "detached (parent cleared)")
		case "deleted_descendant":
			outStr = theme.S(theme.Dim, "deleted (descendant)")
		}
		fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.CyanBold, padRight(sanitizeIdentifier(o.TicketID), idW)), outStr)
	}
	if res.ChildrenMode == core.ChildrenDetach {
		fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d deleted  ·  %d children detached", res.DeletedCount, res.DetachedCount)))
	} else {
		fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d deleted", res.DeletedCount)))
	}
	return sb.String()
}

// RenderStateTransition renders single-line or cascade/batch action-delta table for state close/defer/undefer.
func RenderStateTransition(res core.StateTransitionResult, targetState crdt.State, cascadeOrBatch bool, cfg DisplayConfig, theme Theme) string {
	res.TransitionedIDs = sanitizeIdentifiers(res.TransitionedIDs)
	res.SkippedClaimedIDs = sanitizeIdentifiers(res.SkippedClaimedIDs)
	if !cascadeOrBatch && len(res.TransitionedIDs) == 1 && len(res.SkippedClaimedIDs) == 0 {
		id := res.TransitionedIDs[0]
		if targetState == crdt.StateClosed && len(res.Items) == 1 {
			it := res.Items[0]
			return fmt.Sprintf("%s  %s %s %s  %s\n",
				theme.S(theme.CyanBold, id),
				theme.State(sanitizeIdentifier(it.OldState)),
				theme.S(theme.Green, "→"),
				theme.S(theme.Dim, "closed"),
				theme.S(theme.Dim, "·  comment "+sanitizeIdentifier(it.CommentID)))
		}
		return fmt.Sprintf("%s  %s %s\n",
			theme.S(theme.CyanBold, id),
			theme.S(theme.Green, "→"),
			theme.State(targetState))
	}

	if !cfg.IsTTY {
		var sb strings.Builder
		for _, id := range res.TransitionedIDs {
			fmt.Fprintf(&sb, "%s\t%s\n", id, targetState)
		}
		for _, id := range res.SkippedClaimedIDs {
			fmt.Fprintf(&sb, "%s\tskipped_claimed\n", id)
		}
		return sb.String()
	}

	var sb strings.Builder
	idW := 11
	for _, id := range res.TransitionedIDs {
		if len(id) > idW {
			idW = len(id)
		}
	}
	for _, id := range res.SkippedClaimedIDs {
		if len(id) > idW {
			idW = len(id)
		}
	}
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%s  OUTCOME", padRight("ID", idW))) + "\n")
	for _, id := range res.TransitionedIDs {
		fmt.Fprintf(&sb, "%s  %s %s\n", theme.S(theme.CyanBold, padRight(id, idW)), theme.S(theme.Green, "→"), theme.State(targetState))
	}
	for _, id := range res.SkippedClaimedIDs {
		fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.CyanBold, padRight(id, idW)), theme.S(theme.Yellow, "skipped (claimed)"))
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d transitioned to %s  ·  %d skipped (claimed)", len(res.TransitionedIDs), targetState, len(res.SkippedClaimedIDs))))
	return sb.String()
}

// RenderStateCloseCompleted renders action-delta table for state close-completed.
func RenderStateCloseCompleted(res core.StateCloseCompletedResult, cfg DisplayConfig, theme Theme) string {
	res.Entries = slices.Clone(res.Entries)
	for i := range res.Entries {
		res.Entries[i].TicketID = sanitizeIdentifier(res.Entries[i].TicketID)
	}
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, e := range res.Entries {
			fmt.Fprintf(&sb, "%s\t%s\n", e.TicketID, e.Outcome)
		}
		return sb.String()
	}
	if len(res.Entries) == 0 {
		out := theme.S(theme.Dim, "No open parent tickets with all descendants closed matched.") + "\n"
		if res.DryRun {
			out += fmt.Sprintf("%s %s\n", theme.S(theme.BannerDryRun, "[DRY RUN]"), theme.S(theme.Yellow, "No workspace state or local claims were modified."))
		}
		return out
	}

	var sb strings.Builder
	idW := 11
	for _, e := range res.Entries {
		if len(e.TicketID) > idW {
			idW = len(e.TicketID)
		}
	}
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%s  OUTCOME", padRight("ID", idW))) + "\n")
	for _, e := range res.Entries {
		outStr := ""
		switch e.Outcome {
		case "closed":
			outStr = theme.S(theme.Green, "→") + " " + theme.S(theme.Dim, "closed")
		case "skipped_claimed":
			outStr = theme.S(theme.Yellow, "skipped (claimed)")
		case "would_close":
			outStr = theme.S(theme.Yellow, "→ would close")
		case "would_skip_claimed":
			outStr = theme.S(theme.Yellow, "would skip (claimed)")
		case "would_fail_claimed":
			outStr = theme.S(theme.Red, "would fail") + "  " + theme.S(theme.MagentaBold, "●") + " " + theme.S(theme.Dim, "claimed")
		}
		fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.CyanBold, padRight(e.TicketID, idW)), outStr)
	}
	sb.WriteByte('\n')
	if res.DryRun {
		fmt.Fprintf(&sb, "%s\n", theme.S(theme.Dim, fmt.Sprintf("%d candidate(s)  ·  %d claimed (●)", len(res.Entries), len(res.SkippedClaimedIDs))))
		fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.BannerDryRun, "[DRY RUN]"), theme.S(theme.Yellow, "No workspace state or local claims were modified."))
	} else {
		fmt.Fprintf(&sb, "%s\n", theme.S(theme.Dim, fmt.Sprintf("%d closed  ·  %d skipped (claimed)", len(res.ClosedIDs), len(res.SkippedClaimedIDs))))
	}
	return sb.String()
}

// RenderClaimReceipt renders claim acquire and claim next one-time secret token output.
func RenderClaimReceipt(rec core.ClaimReceipt, theme Theme) string {
	rec.TicketID = sanitizeIdentifier(rec.TicketID)
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s %s  %s\n",
		theme.S(theme.MagentaBold, "Claimed"),
		theme.S(theme.CyanBold, rec.TicketID),
		theme.S(theme.Dim, "·  "+formatUTCSecond(rec.ClaimedAtMS)))
	sb.WriteString(theme.S(theme.Yellow, "Claim token (shown once — cannot be retrieved later):") + "\n")
	fmt.Fprintf(&sb, "  %s\n", theme.S(theme.WhiteBold, rec.ClaimToken))
	sb.WriteString(theme.S(theme.Dim, "Hint: Pass --claim-token <token> to state close, state defer, state undefer,\n      claim release, or ticket delete. If lost, use nitpicking claim break.") + "\n")
	return sb.String()
}

// RenderClaimRelease renders claim release confirmation.
func RenderClaimRelease(tid string, theme Theme) string {
	tid = sanitizeIdentifier(tid)
	return fmt.Sprintf("%s %s\n", theme.S(theme.GreenBold, "Released"), theme.S(theme.CyanBold, tid))
}

// RenderClaimBreak renders claim break confirmation.
func RenderClaimBreak(res core.ClaimBreakResult, cfg DisplayConfig, theme Theme) string {
	res.TicketID = sanitizeIdentifier(res.TicketID)
	if !res.WasClaimed {
		return fmt.Sprintf("%s %s%s\n", theme.S(theme.Dim, "No active claim on"), theme.S(theme.CyanBold, res.TicketID), theme.S(theme.Dim, "."))
	}
	line := new(fieldLine).styled(theme.MagentaBold, "Claim broken").text(" ").styled(theme.CyanBold, res.TicketID).
		text("  ").styled(theme.Dim, "(was").
		text(" ").startField().styled(theme.WhiteBold, cfg.storedLine(res.ClaimAuthor)).
		text(" ").styled(theme.Dim, fmt.Sprintf("· %s)", formatUTCSecond(res.ClaimedAtMS)))
	return line.render(cfg, theme)
}

// RenderRelMutate renders rel add / rel remove confirmation.
func RenderRelMutate(verb string, res core.RelMutateResult, theme Theme) string {
	res.SourceID = sanitizeIdentifier(res.SourceID)
	res.TargetID = sanitizeIdentifier(res.TargetID)
	typeStyled := string(res.Type)
	switch res.Type {
	case core.RelBlockedBy:
		typeStyled = theme.S(theme.Red, string(res.Type))
	case core.RelBlocks:
		typeStyled = theme.S(theme.Yellow, string(res.Type))
	case core.RelRelatedTo:
		typeStyled = theme.S(theme.Blue, string(res.Type))
	}
	return fmt.Sprintf("%s %s  %s  %s\n",
		theme.S(theme.GreenBold, verb),
		theme.S(theme.CyanBold, res.SourceID),
		typeStyled,
		theme.S(theme.Cyan, res.TargetID))
}

// RenderLabelSet / RenderLabelRemove / RenderLabelPropagate
func RenderLabelSet(tid, key, val string, cfg DisplayConfig, theme Theme) string {
	tid, key = sanitizeIdentifier(tid), sanitizeIdentifier(key)
	line := new(fieldLine).styled(theme.GreenBold, "Set").text(" ").styled(theme.CyanBold, tid).
		text("  ").startField().styled(theme.Blue, key+":"+cfg.storedLine(val))
	return line.render(cfg, theme)
}

func RenderLabelRemove(tid, key string, theme Theme) string {
	tid, key = sanitizeIdentifier(tid), sanitizeIdentifier(key)
	return fmt.Sprintf("%s %s  %s\n", theme.S(theme.GreenBold, "Removed"), theme.S(theme.CyanBold, tid), theme.S(theme.Blue, key))
}

func RenderLabelPropagate(res core.LabelPropagateResult, cfg DisplayConfig, theme Theme) string {
	res.Key = sanitizeIdentifier(res.Key)
	res.UpdatedIDs = sanitizeIdentifiers(res.UpdatedIDs)
	res.SkippedIDs = sanitizeIdentifiers(res.SkippedIDs)
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, id := range res.UpdatedIDs {
			fmt.Fprintf(&sb, "%s\tupdated\n", id)
		}
		for _, id := range res.SkippedIDs {
			fmt.Fprintf(&sb, "%s\tskipped\n", id)
		}
		return sb.String()
	}
	if len(res.UpdatedIDs) == 0 && len(res.SkippedIDs) == 0 {
		return theme.S(theme.Dim, "No descendants affected.") + "\n"
	}
	var sb strings.Builder
	idW := 11
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%s  OUTCOME", padRight("ID", idW))) + "\n")
	for _, id := range res.UpdatedIDs {
		line := new(fieldLine).styled(theme.CyanBold, padRight(id, idW)).
			text("  ").startField().styled(theme.Green, "updated ("+res.Key+":"+cfg.storedLine(res.Value)+")")
		sb.WriteString(line.render(cfg, theme))
	}
	for _, id := range res.SkippedIDs {
		fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.CyanBold, padRight(id, idW)), theme.S(theme.Dim, "skipped (already matched)"))
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d updated  ·  %d skipped", len(res.UpdatedIDs), len(res.SkippedIDs))))
	return sb.String()
}

// RenderCommentAdd renders comment add confirmation.
func RenderCommentAdd(res core.CommentAddResult, theme Theme) string {
	res.CommentID = sanitizeIdentifier(res.CommentID)
	return fmt.Sprintf("%s %s\n",
		theme.S(theme.GreenBold, "Added"),
		theme.S(theme.Dim, fmt.Sprintf("comment %s  ·  %s", res.CommentID, formatUTCSecond(res.CreatedAtMS))))
}

// RenderWorkspaceInit / Info / Reset
func RenderWorkspaceInit(info core.WorkspaceInfo, theme Theme) string {
	info = sanitizeWorkspaceInfo(info)
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.GreenBold, "Initialized"), sanitizePath(info.Path))
	fmt.Fprintf(&sb, "%s      %s  %s  %s %s\n",
		theme.S(theme.Dim, "Prefix:"), info.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Replica ID:"), info.ReplicaID)
	return sb.String()
}

func RenderWorkspaceInfo(info core.WorkspaceInfo, theme Theme) string {
	info = sanitizeWorkspaceInfo(info)
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s   %s\n", theme.S(theme.Dim, "Workspace:"), sanitizePath(info.Path))
	fmt.Fprintf(&sb, "%s      %s  %s  %s %s\n",
		theme.S(theme.Dim, "Prefix:"), info.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Replica ID:"), info.ReplicaID)
	return sb.String()
}

func RenderWorkspaceReset(info core.WorkspaceInfo, theme Theme) string {
	info = sanitizeWorkspaceInfo(info)
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s        %s\n", theme.S(theme.WhiteBold, "Reset"), sanitizePath(info.Path))
	fmt.Fprintf(&sb, "%s      %s  %s  %s %s\n",
		theme.S(theme.Dim, "Prefix:"), info.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Replica ID:"), info.ReplicaID)
	fmt.Fprintf(&sb, "%s cleared (all tickets, operations, and tombstones removed)\n", theme.S(theme.Dim, "Local claims:"))
	return sb.String()
}

// RenderWorkspaceUpgradeAlreadyCurrent renders the idempotent no-op message when
// a workspace is already at the latest schema version (docs/NITPICKING_UI_DESIGN.html).
func RenderWorkspaceUpgradeAlreadyCurrent(workspacePath string, version int, theme Theme) string {
	return theme.S(theme.Dim, fmt.Sprintf("Already at schema v%d: %s (no upgrade needed)", version, sanitizePath(workspacePath))) + "\n"
}

// RenderWorkspaceUpgrade renders the 13-character aligned upgrade confirmation receipt
// matching docs/NITPICKING_UI_DESIGN.html.
func RenderWorkspaceUpgrade(res core.WorkspaceUpgradeResult, theme Theme) string {
	if res.AlreadyCurrent {
		return RenderWorkspaceUpgradeAlreadyCurrent(res.Info.Path, res.ToVersion, theme)
	}
	res.Info = sanitizeWorkspaceInfo(res.Info)
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s     %s\n", theme.S(theme.GreenBold, "Upgraded"), sanitizePath(res.Info.Path))
	fmt.Fprintf(&sb, "%s      %s  %s  %s v%d → v%d  %s  %s %d\n",
		theme.S(theme.Dim, "Prefix:"), res.Info.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Schema:"), res.FromVersion, res.ToVersion,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Operations:"), res.OperationCount)
	fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.Dim, "Replica ID:"), res.Info.ReplicaID)
	if res.BrokenClaims > 0 {
		fmt.Fprintf(&sb, "%s cleared (%d broken)\n", theme.S(theme.Dim, "Local claims:"), res.BrokenClaims)
	} else {
		fmt.Fprintf(&sb, "%s cleared\n", theme.S(theme.Dim, "Local claims:"))
	}
	return sb.String()
}

// RenderWorkspaceDoctor renders doctor banner, summary index table, and numbered findings.
func RenderWorkspaceDoctor(rep core.DoctorReport, cfg DisplayConfig, theme Theme) string {
	var sb strings.Builder
	var errCount, warnCount, infoCount int
	for _, f := range rep.Findings {
		switch f.Severity {
		case "error":
			errCount++
		case "warning":
			warnCount++
		case "info":
			infoCount++
		}
	}

	banner := theme.S(theme.BannerOK, "[HEALTHY]")
	if !rep.Healthy {
		banner = theme.S(theme.BannerErr, "[UNHEALTHY]")
	}
	counts := fmt.Sprintf("%d findings", len(rep.Findings))
	if len(rep.Findings) > 0 {
		counts = fmt.Sprintf("%d error, %d warning, %d info", errCount, warnCount, infoCount)
	}
	fmt.Fprintf(&sb, "%s  %s  %s\n", banner, sanitizePath(rep.WorkspacePath), theme.S(theme.Dim, "("+counts+")"))
	if len(rep.Findings) == 0 {
		return sb.String()
	}

	sb.WriteByte('\n')
	sb.WriteString(theme.S(theme.Dim, "#   SEVERITY  CATEGORY           CHECK_ID                        TICKETS  FIXABLE") + "\n")
	for i, f := range rep.Findings {
		sev := theme.S(theme.Dim, padRight(f.Severity, 8))
		switch f.Severity {
		case "error":
			sev = theme.S(theme.RedBold, padRight(f.Severity, 8))
		case "warning":
			sev = theme.S(theme.YellowBold, padRight(f.Severity, 8))
		}
		tCount := theme.S(theme.Dim, "      -")
		if len(f.TicketIDs) > 0 {
			tCount = fmt.Sprintf("%7d", len(f.TicketIDs))
		}
		fixStr := theme.S(theme.Dim, "no")
		if f.Fixable {
			fixStr = theme.S(theme.Green, "yes")
		}
		fmt.Fprintf(&sb, "%-3d %s  %-17s  %-30s  %s  %s\n",
			i+1, sev, f.Category, padRight(f.CheckID, 30), tCount, fixStr)
	}

	sb.WriteByte('\n')
	sb.WriteString(theme.SectionHeader(fmt.Sprintf("Findings (%d)", len(rep.Findings)), min(cfg.Width, 100)) + "\n")
	for i, f := range rep.Findings {
		severityStyle := theme.Dim
		switch f.Severity {
		case "error":
			severityStyle = theme.RedBold
		case "warning":
			severityStyle = theme.YellowBold
		}
		heading := new(fieldLine).styled(theme.Dim, fmt.Sprintf("#%d", i+1)).
			text("  ").styled(severityStyle, f.Severity).
			text("  ").styled(theme.WhiteBold, f.CheckID)
		if len(f.TicketIDs) > 0 {
			heading.text("  ").styled(theme.Dim, "·").text(" ").startField().ids(f.TicketIDs, theme)
		}
		sb.WriteString(heading.render(cfg, theme))
		message := new(fieldLine).text("    ").styled(theme.Dim, "Message:").text(" ").startField().text(sanitizeLine(f.Message))
		sb.WriteString(message.render(cfg, theme))
		why := new(fieldLine).text("    ").styled(theme.Dim, "Why:").text("     ").startField().text(sanitizeLine(f.WhyItMatters))
		sb.WriteString(why.render(cfg, theme))
		// The remediation holds commands to copy. A line break inside one would run part of it, so
		// leave wrapping to the terminal, which joins the parts again when they are copied.
		fmt.Fprintf(&sb, "    %s     %s\n", theme.S(theme.Dim, "Fix:"), sanitizeLine(f.Remediation))
	}
	return sb.String()
}

// RenderWorkspaceFix renders action-delta table for workspace fix.
func RenderWorkspaceFix(res core.FixResult, cfg DisplayConfig, theme Theme) string {
	res.ModifiedTickets = slices.Clone(res.ModifiedTickets)
	for i := range res.ModifiedTickets {
		modified := &res.ModifiedTickets[i]
		modified.TicketID = sanitizeIdentifier(modified.TicketID)
		modified.ClearedParentID = sanitizeIdentifier(modified.ClearedParentID)
	}
	if res.IndexRebuilt {
		if res.DryRun {
			return fmt.Sprintf("%s would rebuild FTS5 search index\n%s %s\n",
				theme.S(theme.Yellow, "→"),
				theme.S(theme.BannerDryRun, "[DRY RUN]"),
				theme.S(theme.Yellow, "No workspace state or local claims were modified."))
		}
		return fmt.Sprintf("%s Rebuilt FTS5 search index from verified materialized tables.\n", theme.S(theme.GreenBold, "✓"))
	}
	if res.ClaimDamage.IsPresent() {
		return renderClaimRepair(res, cfg, theme)
	}
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, m := range res.ModifiedTickets {
			fmt.Fprintf(&sb, "%s\tcleared_parent:%s\n", m.TicketID, m.ClearedParentID)
		}
		return sb.String()
	}
	if len(res.ModifiedTickets) == 0 {
		out := theme.S(theme.Dim, fmt.Sprintf("No %s anomalies found; zero repairs needed.", res.CheckID)) + "\n"
		if res.DryRun {
			out += fmt.Sprintf("%s %s\n", theme.S(theme.BannerDryRun, "[DRY RUN]"), theme.S(theme.Yellow, "No workspace state or local claims were modified."))
		}
		return out
	}

	var sb strings.Builder
	idW := 11
	for _, m := range res.ModifiedTickets {
		if len(m.TicketID) > idW {
			idW = len(m.TicketID)
		}
	}
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%s  OUTCOME", padRight("ID", idW))) + "\n")
	for _, m := range res.ModifiedTickets {
		if res.DryRun {
			fmt.Fprintf(&sb, "%s  %s %s\n", theme.S(theme.CyanBold, padRight(m.TicketID, idW)), theme.S(theme.Yellow, "→ would clear parent"), theme.S(theme.Cyan, m.ClearedParentID))
		} else {
			fmt.Fprintf(&sb, "%s  %s %s\n", theme.S(theme.CyanBold, padRight(m.TicketID, idW)), theme.S(theme.Green, "→ cleared parent"), theme.S(theme.Cyan, m.ClearedParentID))
		}
	}
	sb.WriteByte('\n')
	if res.DryRun {
		fmt.Fprintf(&sb, "%s\n", theme.S(theme.Dim, fmt.Sprintf("%d planned repair(s)", len(res.ModifiedTickets))))
		fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.BannerDryRun, "[DRY RUN]"), theme.S(theme.Yellow, "No workspace state or local claims were modified."))
	} else {
		fmt.Fprintf(&sb, "%s\n", theme.S(theme.Dim, fmt.Sprintf("%d repaired", res.AppliedCount)))
	}
	return sb.String()
}

// RenderBundleCreate / RenderBundleRestore
func RenderBundleCreate(res core.BundleCreateResult, theme Theme) string {
	res.Prefix = sanitizeIdentifier(res.Prefix)
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s      %s\n", theme.S(theme.GreenBold, "Created"), sanitizePath(res.OutputPath))
	fmt.Fprintf(&sb, "%s      %s  %s  %s %d  %s  %s %d\n",
		theme.S(theme.Dim, "Prefix:"), res.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Bundle version:"), res.BundleVersion,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Operations:"), res.OperationCount)
	return sb.String()
}

func RenderBundleRestore(res core.BundleRestoreResult, theme Theme) string {
	res.Prefix = sanitizeIdentifier(res.Prefix)
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s     %s\n", theme.S(theme.GreenBold, "Restored"), sanitizePath(res.WorkspacePath))
	fmt.Fprintf(&sb, "%s      %s  %s  %s %d  %s  %s cleared\n",
		theme.S(theme.Dim, "Prefix:"), res.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Operations:"), res.OperationCount,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Local claims:"))
	return sb.String()
}

type mergeReportRenderOptions struct {
	includeTicketsChanged bool
	includeDoctorHint     bool
}

// RenderBundleMerge / RenderBundleCombine
func RenderBundleMerge(res core.BundleMergeResult, cfg DisplayConfig, theme Theme) string {
	var sb strings.Builder
	renderMergeReportBody(&sb, res.Report, sanitizePath(res.InputPath), "workspace", mergeReportRenderOptions{
		includeTicketsChanged: true,
		includeDoctorHint:     true,
	}, cfg, theme)
	if res.DryRun {
		fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.BannerDryRun, "[DRY RUN]"), theme.S(theme.Yellow, "No workspace state or local claims were modified."))
	} else {
		fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.BannerOK, "[MERGED]"), theme.S(theme.Green, "Workspace updated from "+sanitizePath(res.InputPath)+"."))
	}
	return sb.String()
}

func RenderBundleCombine(res core.BundleCombineResult, cfg DisplayConfig, theme Theme) string {
	res.Prefix = sanitizeIdentifier(res.Prefix)
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s     %s\n", theme.S(theme.Dim, "Output:"), sanitizePath(res.OutputPath))
	fmt.Fprintf(&sb, "%s     %s  %s  %s %d  %s  %s %d\n\n",
		theme.S(theme.Dim, "Prefix:"), res.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Bundle version:"), res.BundleVersion,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Total operations:"), res.Report.TotalCombinedOps)
	renderMergeReportBody(&sb, res.Report, "other inputs", sanitizePath(res.FirstInput), mergeReportRenderOptions{
		includeTicketsChanged: false,
		includeDoctorHint:     false,
	}, cfg, theme)
	fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.BannerOK, "[COMBINED]"), theme.S(theme.Green, "Wrote "+sanitizePath(res.OutputPath)+"; no workspace was modified."))
	return sb.String()
}

func renderMergeReportBody(sb *strings.Builder, rep core.MergeReport, incomingLabel, baseLabel string, opts mergeReportRenderOptions, cfg DisplayConfig, theme Theme) {
	rep = sanitizeMergeReport(rep)
	ruleW := min(cfg.Width, 80)
	if len(rep.Conflicts) > 0 {
		sb.WriteString(theme.SectionHeader(fmt.Sprintf("Conflicts (%d)", len(rep.Conflicts)), ruleW) + "\n")
		for _, c := range rep.Conflicts {
			idText := c.TicketID
			if c.Pair != ([2]string{}) {
				idText = c.Pair[0] + " ↔ " + c.Pair[1]
			}
			catStyle := theme.YellowBold
			if c.Category == "superseded_by_delete" || c.Category == "superseded_by_close" {
				catStyle = theme.RedBold
			}
			fieldPart := ""
			if c.FieldOrKey != "" {
				fieldPart = "  " + theme.S(theme.Dim, "field:") + " " + c.FieldOrKey
			}
			fmt.Fprintf(sb, "  %s  %s%s\n", theme.S(theme.CyanBold, idText), theme.S(catStyle, c.Category), fieldPart)
			for _, l := range c.Losers {
				loser := new(fieldLine).text("    ").styled(theme.Dim, fmt.Sprintf("%-9s ", l.Side+":")).
					startField().styled(theme.Dim, fmt.Sprintf("%s  %s  %s  (%s)",
					l.OpID, cfg.storedLine(l.Author), formatUTCMillis(int64(l.WallTimeMS)), cfg.storedLine(l.Value))) // #nosec G115 -- bounded by MaxSafeUint
				sb.WriteString(loser.render(cfg, theme))
			}
			winner := new(fieldLine).text("    ").styled(theme.Dim, fmt.Sprintf("%-9s ", c.Winner.Side+":")).
				startField().styled(theme.Dim, c.Winner.OpID).
				text("  ").styled(theme.WhiteBold, cfg.storedLine(c.Winner.Author)).
				text("  ").styled(theme.Dim, formatUTCMillis(int64(c.Winner.WallTimeMS))+"  ("+cfg.storedLine(c.Winner.Value)+")"). // #nosec G115 -- bounded by MaxSafeUint
				text("  ").styled(theme.WhiteBold, "[won]")
			sb.WriteString(winner.render(cfg, theme))
		}
		sb.WriteByte('\n')
	}

	if len(rep.DivergedComments) > 0 {
		sb.WriteString(theme.SectionHeader(fmt.Sprintf("Possibly Diverged Comments (%d)", len(rep.DivergedComments)), ruleW) + "\n")
		for _, dc := range rep.DivergedComments {
			diverged := new(fieldLine).text("  ").styled(theme.CyanBold, dc.TicketID).
				text("  ").styled(theme.Dim, dc.CommentID).
				text("  ").styled(theme.Yellow, "possibly diverged:").
				text(" ").startField().text(strings.Join(dc.NewSlots, ", "))
			sb.WriteString(diverged.render(cfg, theme))
		}
		sb.WriteByte('\n')
	}

	if len(rep.Anomalies) > 0 {
		sb.WriteString(theme.SectionHeader(fmt.Sprintf("Structural Anomalies (%d)", len(rep.Anomalies)), ruleW) + "\n")
		for _, a := range rep.Anomalies {
			st := theme.YellowBold
			if a.CheckID == "parent_cycle" {
				st = theme.RedBold
			}
			anomaly := new(fieldLine).text("  ").styled(st, "["+a.CheckID+"]").text("  ").startField().ids(a.TicketIDs, theme)
			sb.WriteString(anomaly.render(cfg, theme))
		}
		sb.WriteByte('\n')
	}

	sb.WriteString(theme.SectionHeader("Summary", ruleW) + "\n")
	addedStr := theme.S(theme.Dim, fmt.Sprintf("%+5d", rep.AddedCount))
	if rep.AddedCount > 0 {
		addedStr = theme.S(theme.GreenBold, fmt.Sprintf("%+5d", rep.AddedCount))
	}
	fmt.Fprintf(sb, "  %s  added from %s\n", addedStr, incomingLabel)
	fmt.Fprintf(sb, "  %5d  already in %s\n", rep.AlreadyPresent, baseLabel)
	fmt.Fprintf(sb, "  %s\n", theme.S(theme.Dim, fmt.Sprintf("%5d  in %s only", rep.LocalOnlyCount, baseLabel)))
	countsSummary := fmt.Sprintf("Conflicts: %d  ·  Structural Anomalies: %d", len(rep.Conflicts), len(rep.Anomalies))
	if opts.includeTicketsChanged {
		countsSummary = fmt.Sprintf("Tickets changed: %d  ·  %s", rep.TicketsChanged, countsSummary)
	}
	// strings.Builder writes never fail; discard the returned byte count and error.
	_, _ = fmt.Fprintf(sb, "  %s\n", theme.S(theme.Dim, countsSummary))
	if opts.includeDoctorHint && len(rep.Anomalies) > 0 {
		// strings.Builder writes never fail; discard the returned byte count and error.
		_, _ = sb.WriteString(theme.S(theme.Dim, "Hint: Run nitpicking workspace doctor to inspect post-merge anomalies.") + "\n")
	}
}

// pathSafeToPaste matches a path that a shell reads as one literal argument, without quoting.
var pathSafeToPaste = regexp.MustCompile(`^[A-Za-z0-9_./][A-Za-z0-9_./-]*$`)

// RenderBundleCompare renders two-sided comparison table for bundle compare.
func RenderBundleCompare(res core.BundleCompareResult, now time.Time, cfg DisplayConfig, theme Theme) string {
	res.Result.Prefix = sanitizeIdentifier(res.Result.Prefix)
	var sb strings.Builder
	firstKind := "bundle"
	if res.FirstIsWS {
		firstKind = "workspace"
	}
	fmt.Fprintf(&sb, "%s      %s  %s\n", theme.S(theme.Dim, "First:"), sanitizePath(res.FirstLabel), theme.S(theme.Dim, "("+firstKind+")"))
	fmt.Fprintf(&sb, "%s     %s  %s\n", theme.S(theme.Dim, "Second:"), sanitizePath(res.SecondLabel), theme.S(theme.Dim, "(bundle)"))
	fmt.Fprintf(&sb, "%s     %s\n\n", theme.S(theme.Dim, "Prefix:"), res.Result.Prefix)

	ruleW := min(cfg.Width, 68)
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%-16s  %5s  LATEST OPERATION", "OPERATIONS", "COUNT")) + "\n")
	sb.WriteString(theme.Rule(ruleW) + "\n")

	renderRow := func(label string, count int, latestMS *int64) {
		if count == 0 {
			sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%-16s  %5d  -", label, 0)) + "\n")
			return
		}
		ts := "-"
		if latestMS != nil {
			ts = fmt.Sprintf("%s (%s)", formatUTCSecond(*latestMS), formatRelativeAge(*latestMS, now))
		}
		fmt.Fprintf(&sb, "%-16s  %5d  %s\n", label, count, theme.S(theme.Dim, ts))
	}
	renderRow("common", res.Result.CommonCount, res.Result.CommonLatestMS)
	renderRow("only in first", res.Result.FirstOnlyCount, res.Result.FirstLatestMS)
	renderRow("only in second", res.Result.SecondOnlyCount, res.Result.SecondLatestMS)
	sb.WriteString(theme.Rule(ruleW) + "\n")

	relation := "diverged"
	expl := "both sides have operations absent from the other"
	switch {
	case res.Result.FirstOnlyCount == 0 && res.Result.SecondOnlyCount == 0:
		relation = "equal"
		expl = "both sides contain the exact same operations"
	case res.Result.FirstOnlyCount == 0 && res.Result.SecondOnlyCount > 0:
		relation = "first is a subset of second"
		expl = "second contains all operations from first plus additional ones"
	case res.Result.FirstOnlyCount > 0 && res.Result.SecondOnlyCount == 0:
		relation = "first is a superset of second"
		expl = "first contains all operations from second plus additional ones"
	}
	fmt.Fprintf(&sb, "%s   %s — %s\n", theme.S(theme.Dim, "Relation:"), theme.S(theme.WhiteBold, relation), expl)
	if res.FirstIsWS && res.Result.SecondOnlyCount > 0 {
		pathInCommand := res.SecondLabel
		if !pathSafeToPaste.MatchString(res.SecondLabel) {
			// A shell could run part of this path, and an escaped path names a different file.
			pathInCommand = "<input_path>"
		}
		sb.WriteString(theme.S(theme.Dim, "Hint: Run nitpicking bundle merge "+pathInCommand+" --dry-run to preview integrating new operations.") + "\n")
	}
	return sb.String()
}

// RenderVersion renders version confirmation.
func RenderVersion(v core.VersionInfo, theme Theme) string {
	var sb strings.Builder
	prov := ""
	if v.Commit != "" {
		prov = " (" + v.Commit
		if v.Dirty != nil && *v.Dirty {
			prov += ", dirty"
		}
		prov += ")"
	}
	fmt.Fprintf(&sb, "%s   %s%s\n", theme.S(theme.WhiteBold, "nitpicking"), v.Version, theme.S(theme.Dim, prov))
	fmt.Fprintf(&sb, "%s        %s  %s  %s 1  %s  %s %s/%s\n",
		theme.S(theme.Dim, "spec:"), v.SpecVersion,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "bundle formats:"),
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "platform:"), v.OS, v.Arch)
	return sb.String()
}

// renderClaimRepair renders the claims that workspace fix local_claims removed, or would remove.
func renderClaimRepair(res core.FixResult, cfg DisplayConfig, theme Theme) string {
	damage := res.ClaimDamage
	var sb strings.Builder
	if !cfg.IsTTY {
		verb, signed := "removed", "signed_claims_again"
		if res.DryRun {
			verb, signed = "would_remove", "would_sign_claims_again"
		}
		for _, id := range damage.TicketIDs {
			fmt.Fprintf(&sb, "%s\t%s_claim\n", sanitizeIdentifier(id), verb)
		}
		if damage.UnidentifiedClaims > 0 {
			fmt.Fprintf(&sb, "-\t%s_claims_without_ticket:%d\n", verb, damage.UnidentifiedClaims)
		}
		if damage.UntrustedClaims() == 0 {
			fmt.Fprintf(&sb, "-\t%s\n", signed)
		}
		if damage.ClaimsMayBeMissing {
			sb.WriteString("-\tclaim_may_be_missing\n")
		}
		return sb.String()
	}

	outcome := theme.S(theme.Green, "→ removed claim")
	summary := fmt.Sprintf("%d claim(s) removed", damage.UntrustedClaims())
	noneRemoved := "No claim was removed; the stored claims were signed again."
	if res.DryRun {
		outcome = theme.S(theme.Yellow, "→ would remove claim")
		summary = fmt.Sprintf("%d planned removal(s)", damage.UntrustedClaims())
		noneRemoved = "No claim would be removed; the stored claims would be signed again."
	}
	if damage.UnidentifiedClaims > 0 {
		summary += fmt.Sprintf(", including %d for no existing ticket", damage.UnidentifiedClaims)
	}
	if damage.UntrustedClaims() == 0 {
		summary = noneRemoved
	}

	if len(damage.TicketIDs) > 0 {
		idWidth := 11
		for _, id := range damage.TicketIDs {
			idWidth = max(idWidth, len(id))
		}
		sb.WriteString(theme.S(theme.Dim, padRight("ID", idWidth)+"  OUTCOME") + "\n")
		for _, id := range damage.TicketIDs {
			fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.CyanBold, padRight(sanitizeIdentifier(id), idWidth)), outcome)
		}
		sb.WriteByte('\n')
	}
	sb.WriteString(theme.S(theme.Dim, summary) + "\n")
	if damage.ClaimsMayBeMissing {
		sb.WriteString(theme.S(theme.Yellow, "A claim may be missing: one may have been deleted outside nitpicking.") + "\n")
	}
	if res.DryRun {
		fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.BannerDryRun, "[DRY RUN]"), theme.S(theme.Yellow, "No workspace state or local claims were modified."))
	}
	return sb.String()
}
