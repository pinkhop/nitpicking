package ui

import (
	"fmt"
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
		{"workspace", "Initialize, inspect, diagnose, fix, and reset workspaces"},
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
func RenderTicketCreate(res core.TicketCreateResult, theme Theme) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s %s  %s\n",
		theme.S(theme.GreenBold, "Created"),
		theme.S(theme.CyanBold, res.TicketID),
		theme.S(theme.Dim, "·  "+formatUTCSecond(res.CreatedAtMS)))
	if res.Claimed {
		fmt.Fprintf(&sb, "  %s %s %s %s\n",
			theme.S(theme.MagentaBold, "● claimed by"),
			theme.S(theme.WhiteBold, res.ClaimAuthor),
			theme.S(theme.Dim, "·"),
			theme.S(theme.Dim, formatUTCSecond(res.ClaimedAtMS)))
		sb.WriteString(theme.S(theme.Yellow, "Claim token (shown once — cannot be retrieved later):") + "\n")
		fmt.Fprintf(&sb, "  %s\n", theme.S(theme.WhiteBold, res.ClaimToken))
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --claim-token <token> to state close, state defer, state undefer,\n      claim release, or ticket delete. If lost, use nitpicking claim break.") + "\n")
	}
	return sb.String()
}

// RenderTicketUpdate renders ticket update confirmation.
func RenderTicketUpdate(res core.TicketUpdateResult, theme Theme) string {
	if len(res.Changes) == 0 {
		return fmt.Sprintf("%s %s  %s\n",
			theme.S(theme.GreenBold, "Updated"),
			theme.S(theme.CyanBold, res.TicketID),
			theme.S(theme.Dim, "(no changes)"))
	}
	parts := make([]string, len(res.Changes))
	for i, ch := range res.Changes {
		val := ch.Value
		if ch.Field == crdt.FieldPriority {
			val = theme.Priority(crdt.Priority(val))
		} else if ch.Field == crdt.FieldParent && !ch.IsNil {
			val = theme.S(theme.Cyan, val)
		} else if ch.IsNil {
			val = theme.S(theme.Dim, "cleared")
		}
		parts[i] = fmt.Sprintf("%s: %s", ch.Field, val)
	}
	return fmt.Sprintf("%s %s  %s\n",
		theme.S(theme.GreenBold, "Updated"),
		theme.S(theme.CyanBold, res.TicketID),
		theme.S(theme.Dim, "("+strings.Join(parts, ", ")+")"))
}

// RenderTicketDelete renders leaf confirmation or parent action-delta table.
func RenderTicketDelete(res core.TicketDeleteResult, cfg DisplayConfig, theme Theme) string {
	if !res.HadChildren {
		return fmt.Sprintf("%s %s\n", theme.S(theme.WhiteBold, "Deleted"), theme.S(theme.CyanBold, res.TicketID))
	}
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, o := range res.TicketOutcomes {
			fmt.Fprintf(&sb, "%s\t%s\n", o.TicketID, o.Outcome)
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
		fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.CyanBold, padRight(o.TicketID, idW)), outStr)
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
	if !cascadeOrBatch && len(res.TransitionedIDs) == 1 && len(res.SkippedClaimedIDs) == 0 {
		id := res.TransitionedIDs[0]
		if targetState == crdt.StateClosed && len(res.Items) == 1 {
			it := res.Items[0]
			return fmt.Sprintf("%s  %s %s %s  %s\n",
				theme.S(theme.CyanBold, id),
				theme.State(it.OldState),
				theme.S(theme.Green, "→"),
				theme.S(theme.Dim, "closed"),
				theme.S(theme.Dim, "·  comment "+it.CommentID))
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
	return fmt.Sprintf("%s %s\n", theme.S(theme.GreenBold, "Released"), theme.S(theme.CyanBold, tid))
}

// RenderClaimBreak renders claim break confirmation.
func RenderClaimBreak(res core.ClaimBreakResult, theme Theme) string {
	if !res.WasClaimed {
		return fmt.Sprintf("%s %s%s\n", theme.S(theme.Dim, "No active claim on"), theme.S(theme.CyanBold, res.TicketID), theme.S(theme.Dim, "."))
	}
	return fmt.Sprintf("%s %s  %s %s %s\n",
		theme.S(theme.MagentaBold, "Claim broken"),
		theme.S(theme.CyanBold, res.TicketID),
		theme.S(theme.Dim, "(was"),
		theme.S(theme.WhiteBold, res.ClaimAuthor),
		theme.S(theme.Dim, fmt.Sprintf("· %s)", formatUTCSecond(res.ClaimedAtMS))))
}

// RenderRelMutate renders rel add / rel remove confirmation.
func RenderRelMutate(verb string, res core.RelMutateResult, theme Theme) string {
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
func RenderLabelSet(tid, key, val string, theme Theme) string {
	return fmt.Sprintf("%s %s  %s\n", theme.S(theme.GreenBold, "Set"), theme.S(theme.CyanBold, tid), theme.S(theme.Blue, key+":"+val))
}

func RenderLabelRemove(tid, key string, theme Theme) string {
	return fmt.Sprintf("%s %s  %s\n", theme.S(theme.GreenBold, "Removed"), theme.S(theme.CyanBold, tid), theme.S(theme.Blue, key))
}

func RenderLabelPropagate(res core.LabelPropagateResult, cfg DisplayConfig, theme Theme) string {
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
		fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.CyanBold, padRight(id, idW)), theme.S(theme.Green, "updated ("+res.Key+":"+res.Value+")"))
	}
	for _, id := range res.SkippedIDs {
		fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.CyanBold, padRight(id, idW)), theme.S(theme.Dim, "skipped (already matched)"))
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d updated  ·  %d skipped", len(res.UpdatedIDs), len(res.SkippedIDs))))
	return sb.String()
}

// RenderCommentAdd renders comment add confirmation.
func RenderCommentAdd(res core.CommentAddResult, theme Theme) string {
	return fmt.Sprintf("%s %s\n",
		theme.S(theme.GreenBold, "Added"),
		theme.S(theme.Dim, fmt.Sprintf("comment %s  ·  %s", res.CommentID, formatUTCSecond(res.CreatedAtMS))))
}

// RenderWorkspaceInit / Info / Reset
func RenderWorkspaceInit(info core.WorkspaceInfo, theme Theme) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.GreenBold, "Initialized"), info.Path)
	fmt.Fprintf(&sb, "%s      %s  %s  %s %s\n",
		theme.S(theme.Dim, "Prefix:"), info.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Replica ID:"), info.ReplicaID)
	return sb.String()
}

func RenderWorkspaceInfo(info core.WorkspaceInfo, theme Theme) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s   %s\n", theme.S(theme.Dim, "Workspace:"), info.Path)
	fmt.Fprintf(&sb, "%s      %s  %s  %s %s\n",
		theme.S(theme.Dim, "Prefix:"), info.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Replica ID:"), info.ReplicaID)
	return sb.String()
}

func RenderWorkspaceReset(info core.WorkspaceInfo, theme Theme) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s        %s\n", theme.S(theme.WhiteBold, "Reset"), info.Path)
	fmt.Fprintf(&sb, "%s      %s  %s  %s %s\n",
		theme.S(theme.Dim, "Prefix:"), info.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Replica ID:"), info.ReplicaID)
	fmt.Fprintf(&sb, "%s cleared (all tickets, operations, and tombstones removed)\n", theme.S(theme.Dim, "Local claims:"))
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
	fmt.Fprintf(&sb, "%s  %s  %s\n", banner, rep.WorkspacePath, theme.S(theme.Dim, "("+counts+")"))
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
		var sev string
		switch f.Severity {
		case "error":
			sev = theme.S(theme.RedBold, f.Severity)
		case "warning":
			sev = theme.S(theme.YellowBold, f.Severity)
		default:
			sev = theme.S(theme.Dim, f.Severity)
		}
		idPart := ""
		if len(f.TicketIDs) > 0 {
			idPart = "  " + theme.S(theme.Dim, "·") + " " + formatCyanIDList(f.TicketIDs, theme)
		}
		fmt.Fprintf(&sb, "%s  %s  %s%s\n", theme.S(theme.Dim, fmt.Sprintf("#%d", i+1)), sev, theme.S(theme.WhiteBold, f.CheckID), idPart)
		fmt.Fprintf(&sb, "    %s %s\n", theme.S(theme.Dim, "Message:"), f.Message)
		fmt.Fprintf(&sb, "    %s     %s\n", theme.S(theme.Dim, "Why:"), f.WhyItMatters)
		fmt.Fprintf(&sb, "    %s     %s\n", theme.S(theme.Dim, "Fix:"), f.Remediation)
	}
	return sb.String()
}

// RenderWorkspaceFix renders action-delta table for workspace fix.
func RenderWorkspaceFix(res core.FixResult, cfg DisplayConfig, theme Theme) string {
	if res.IndexRebuilt {
		if res.DryRun {
			return fmt.Sprintf("%s would rebuild FTS5 search index\n%s %s\n",
				theme.S(theme.Yellow, "→"),
				theme.S(theme.BannerDryRun, "[DRY RUN]"),
				theme.S(theme.Yellow, "No workspace state or local claims were modified."))
		}
		return fmt.Sprintf("%s Rebuilt FTS5 search index from verified materialized tables.\n", theme.S(theme.GreenBold, "✓"))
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
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s      %s\n", theme.S(theme.GreenBold, "Created"), res.OutputPath)
	fmt.Fprintf(&sb, "%s      %s  %s  %s %d  %s  %s %d\n",
		theme.S(theme.Dim, "Prefix:"), res.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Bundle version:"), res.BundleVersion,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Operations:"), res.OperationCount)
	return sb.String()
}

func RenderBundleRestore(res core.BundleRestoreResult, theme Theme) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s     %s\n", theme.S(theme.GreenBold, "Restored"), res.WorkspacePath)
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
	renderMergeReportBody(&sb, res.Report, res.InputPath, "workspace", mergeReportRenderOptions{
		includeTicketsChanged: true,
		includeDoctorHint:     true,
	}, cfg, theme)
	if res.DryRun {
		fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.BannerDryRun, "[DRY RUN]"), theme.S(theme.Yellow, "No workspace state or local claims were modified."))
	} else {
		fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.BannerOK, "[MERGED]"), theme.S(theme.Green, "Workspace updated from "+res.InputPath+"."))
	}
	return sb.String()
}

func RenderBundleCombine(res core.BundleCombineResult, cfg DisplayConfig, theme Theme) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s     %s\n", theme.S(theme.Dim, "Output:"), res.OutputPath)
	fmt.Fprintf(&sb, "%s     %s  %s  %s %d  %s  %s %d\n\n",
		theme.S(theme.Dim, "Prefix:"), res.Prefix,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Bundle version:"), res.BundleVersion,
		theme.S(theme.Dim, "·"),
		theme.S(theme.Dim, "Total operations:"), res.Report.TotalCombinedOps)
	renderMergeReportBody(&sb, res.Report, "other inputs", res.FirstInput, mergeReportRenderOptions{
		includeTicketsChanged: false,
		includeDoctorHint:     false,
	}, cfg, theme)
	fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.BannerOK, "[COMBINED]"), theme.S(theme.Green, "Wrote "+res.OutputPath+"; no workspace was modified."))
	return sb.String()
}

func renderMergeReportBody(sb *strings.Builder, rep core.MergeReport, incomingLabel, baseLabel string, opts mergeReportRenderOptions, cfg DisplayConfig, theme Theme) {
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
				fmt.Fprintf(sb, "    %s\n", theme.S(theme.Dim, fmt.Sprintf("%-9s %s  %s  %s  (%s)",
					l.Side+":", l.OpID, l.Author, formatUTCMillis(int64(l.WallTimeMS)), l.Value))) // #nosec G115 -- bounded by MaxSafeUint
			}
			fmt.Fprintf(sb, "    %s  %s  %s  %s\n",
				theme.S(theme.Dim, fmt.Sprintf("%-9s %s", c.Winner.Side+":", c.Winner.OpID)),
				theme.S(theme.WhiteBold, c.Winner.Author),
				theme.S(theme.Dim, formatUTCMillis(int64(c.Winner.WallTimeMS))+"  ("+c.Winner.Value+")"), // #nosec G115 -- bounded by MaxSafeUint
				theme.S(theme.WhiteBold, "[won]"))
		}
		sb.WriteByte('\n')
	}

	if len(rep.DivergedComments) > 0 {
		sb.WriteString(theme.SectionHeader(fmt.Sprintf("Possibly Diverged Comments (%d)", len(rep.DivergedComments)), ruleW) + "\n")
		for _, dc := range rep.DivergedComments {
			fmt.Fprintf(sb, "  %s  %s  %s %s\n",
				theme.S(theme.CyanBold, dc.TicketID),
				theme.S(theme.Dim, dc.CommentID),
				theme.S(theme.Yellow, "possibly diverged:"),
				strings.Join(dc.NewSlots, ", "))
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
			fmt.Fprintf(sb, "  %s  %s\n", theme.S(st, "["+a.CheckID+"]"), formatCyanIDList(a.TicketIDs, theme))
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

// RenderBundleCompare renders two-sided comparison table for bundle compare.
func RenderBundleCompare(res core.BundleCompareResult, now time.Time, cfg DisplayConfig, theme Theme) string {
	var sb strings.Builder
	firstKind := "bundle"
	if res.FirstIsWS {
		firstKind = "workspace"
	}
	fmt.Fprintf(&sb, "%s      %s  %s\n", theme.S(theme.Dim, "First:"), res.FirstLabel, theme.S(theme.Dim, "("+firstKind+")"))
	fmt.Fprintf(&sb, "%s     %s  %s\n", theme.S(theme.Dim, "Second:"), res.SecondLabel, theme.S(theme.Dim, "(bundle)"))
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
		sb.WriteString(theme.S(theme.Dim, "Hint: Run nitpicking bundle merge "+res.SecondLabel+" --dry-run to preview integrating new operations.") + "\n")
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
