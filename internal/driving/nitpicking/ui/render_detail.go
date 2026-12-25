package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// RenderTicketShow renders the editorial document view for ticket show.
func RenderTicketShow(tv *core.TicketView, includeComments bool, now time.Time, cfg DisplayConfig, theme Theme) string {
	var sb strings.Builder
	ruleW := min(cfg.Width, 100)

	fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.CyanBold, tv.TicketID), theme.S(theme.WhiteBold, tv.Title))
	sb.WriteString(theme.Rule(ruleW) + "\n")

	if cfg.Width >= 68 {
		fmt.Fprintf(&sb, "%s    %s   %s %s\n",
			theme.S(theme.Dim, "State:"),
			theme.StatePadded(tv.State, 18),
			theme.S(theme.Dim, "Priority:"),
			theme.Priority(tv.Priority))
	} else {
		fmt.Fprintf(&sb, "%s    %s\n", theme.S(theme.Dim, "State:"), theme.State(tv.State))
		fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.Dim, "Priority:"), theme.Priority(tv.Priority))
	}

	if tv.Ready {
		fmt.Fprintf(&sb, "%s    %s\n", theme.S(theme.Dim, "Ready:"), theme.S(theme.GreenBold, "✓ yes"))
	} else {
		fmt.Fprintf(&sb, "%s    %s\n", theme.S(theme.Dim, "Ready:"), theme.S(theme.Dim, "no ("+strings.Join(tv.ReasonsNotReady, ", ")+")"))
	}

	cTS := formatUTCSecond(tv.CreatedAtMS)
	cAge := formatRelativeAge(tv.CreatedAtMS, now)
	fmt.Fprintf(&sb, "%s  %s %s %s\n",
		theme.S(theme.Dim, "Created:"),
		theme.S(theme.Dim, "by"),
		theme.S(theme.WhiteBold, tv.Author),
		theme.S(theme.Dim, fmt.Sprintf("· %s (%s)", cTS, cAge)))

	if tv.Claimed && tv.ClaimAuthor != nil && tv.ClaimedAtMS != nil {
		clTS := formatUTCSecond(*tv.ClaimedAtMS)
		clAge := formatRelativeAge(*tv.ClaimedAtMS, now)
		fmt.Fprintf(&sb, "%s  %s %s %s %s\n",
			theme.S(theme.Dim, "Claimed:"),
			theme.S(theme.MagentaBold, "● by"),
			theme.S(theme.WhiteBold, *tv.ClaimAuthor),
			theme.S(theme.Dim, "·"),
			theme.S(theme.Dim, fmt.Sprintf("%s (%s)", clTS, clAge)))
	} else {
		fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.Dim, "Claimed:"), theme.S(theme.Dim, "no"))
	}

	if len(tv.Labels) > 0 {
		keys := make([]string, 0, len(tv.Labels))
		for k := range tv.Labels {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = theme.S(theme.Blue, k+":"+tv.Labels[k])
		}
		fmt.Fprintf(&sb, "%s   %s\n", theme.S(theme.Dim, "Labels:"), strings.Join(parts, "  "))
	}

	if tv.Description != "" {
		sb.WriteByte('\n')
		sb.WriteString(theme.SectionHeader("Description", ruleW) + "\n")
		sb.WriteString(RenderMarkdown(tv.Description, cfg, theme, "  ", ""))
	}
	if tv.AcceptanceCriteria != "" {
		sb.WriteByte('\n')
		sb.WriteString(theme.SectionHeader("Acceptance Criteria", ruleW) + "\n")
		sb.WriteString(RenderMarkdown(tv.AcceptanceCriteria, cfg, theme, "  ", ""))
	}

	sb.WriteByte('\n')
	sb.WriteString(theme.SectionHeader("Relationships", ruleW) + "\n")
	if tv.Parent != nil {
		fmt.Fprintf(&sb, "  %s      %s\n", theme.S(theme.Dim, "parent:"), theme.S(theme.Cyan, *tv.Parent))
	}
	if tv.ChildCount == 0 {
		fmt.Fprintf(&sb, "  %s    %s\n", theme.S(theme.Dim, "children:"), theme.S(theme.Dim, "0"))
	} else {
		fmt.Fprintf(&sb, "  %s    %s %s\n", theme.S(theme.Dim, "children:"), formatCyanIDList(tv.Children, theme), theme.S(theme.Dim, fmt.Sprintf("(%d)", tv.ChildCount)))
	}
	if len(tv.BlockedBy) > 0 {
		fmt.Fprintf(&sb, "  %s  %s\n", theme.S(theme.Red, "blocked_by:"), formatCyanIDList(tv.BlockedBy, theme))
	}
	if len(tv.Blocks) > 0 {
		fmt.Fprintf(&sb, "  %s      %s\n", theme.S(theme.Yellow, "blocks:"), formatCyanIDList(tv.Blocks, theme))
	}
	if len(tv.RelatedTo) > 0 {
		fmt.Fprintf(&sb, "  %s  %s\n", theme.S(theme.Blue, "related_to:"), formatCyanIDList(tv.RelatedTo, theme))
	}

	if len(tv.Comments) > 0 {
		sb.WriteByte('\n')
		sb.WriteString(theme.SectionHeader(fmt.Sprintf("Comments (%d)", len(tv.Comments)), ruleW) + "\n")
		if includeComments {
			rail := theme.S(theme.Dim, "│")
			elbow := theme.S(theme.Dim, "╭─")
			for _, c := range tv.Comments {
				sb.WriteByte('\n')
				fmt.Fprintf(&sb, "%s %s %s\n",
					elbow,
					theme.S(theme.WhiteBold, c.Author),
					theme.S(theme.Dim, fmt.Sprintf("· %s · %s", formatUTCSecond(c.CreatedAtMS), c.CommentID)))
				if len(c.PossiblyDivergedSlots) > 0 {
					fmt.Fprintf(&sb, "%s %s %s\n",
						rail,
						theme.S(theme.Yellow, "possibly diverged:"),
						strings.Join(c.PossiblyDivergedSlots, ", "))
				}
				sb.WriteString(rail + "\n")
				sb.WriteString(RenderMarkdown(c.Body, cfg, theme, rail+" ", rail))
			}
		} else {
			for _, c := range tv.Comments {
				fmt.Fprintf(&sb, "  %s  %s %s\n",
					theme.S(theme.Dim, c.CommentID),
					theme.S(theme.WhiteBold, c.Author),
					theme.S(theme.Dim, "· "+formatUTCSecond(c.CreatedAtMS)))
				if len(c.PossiblyDivergedSlots) > 0 {
					fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Yellow, "possibly diverged:"), strings.Join(c.PossiblyDivergedSlots, ", "))
				}
			}
			sb.WriteString("\n" + theme.S(theme.Dim, "Hint: Pass --include-comments to display full comment bodies.") + "\n")
		}
	}
	return sb.String()
}

// RenderTicketHistory renders the left-rail timeline (or --oneline) for ticket history (NP-CMD-TICKET-008).
func RenderTicketHistory(entries []crdt.HistoryEntry, oneline bool, cfg DisplayConfig, theme Theme) string {
	if oneline {
		var sb strings.Builder
		for _, e := range entries {
			glyph, _ := historyEventStyle(e.OpType, theme)
			summary := strings.Join(strings.Fields(historyOneLineSummary(e)), " ")
			line := fmt.Sprintf("%s %s  %s  %s  %s  %s",
				glyph, padRight(string(e.OpType), 14),
				theme.S(theme.Dim, formatUTCSecond(int64(e.WallTimeMS))), // #nosec G115 -- bounded by MaxSafeUint
				theme.S(theme.Dim, e.OpID),
				theme.S(theme.WhiteBold, e.Author),
				summary)
			if cfg.IsTTY && !theme.Enabled {
				line, _ = truncateDisplay(line, cfg.Width, true)
			}
			sb.WriteString(line + "\n")
		}
		return sb.String()
	}

	var sb strings.Builder
	for i, e := range entries {
		last := i == len(entries)-1
		rail := theme.S(theme.Dim, "│")
		if last {
			rail = " "
		}
		glyph, st := historyEventStyle(e.OpType, theme)
		label := padRight(glyph+" "+string(e.OpType), 16)
		fmt.Fprintf(&sb, "%s  %s  %s  %s\n",
			theme.S(st, label),
			theme.S(theme.Dim, formatUTCSecond(int64(e.WallTimeMS))), // #nosec G115 -- bounded by MaxSafeUint
			theme.S(theme.Dim, e.OpID),
			theme.S(theme.WhiteBold, e.Author))

		prefix := rail + " "
		switch e.OpType {
		case crdt.OpTicketCreate:
			fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Dim, "title:"), e.Payload.Title)
			fmt.Fprintf(&sb, "%s%s %s  %s %s\n", prefix, theme.S(theme.Dim, "priority:"), theme.Priority(e.Payload.Priority), theme.S(theme.Dim, "state:"), theme.State(e.Payload.State))
			if e.Payload.Parent != nil {
				fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Dim, "parent:"), theme.S(theme.Cyan, *e.Payload.Parent))
			}
			if e.Payload.Description != "" {
				fmt.Fprintf(&sb, "%s%s\n", prefix, theme.S(theme.Dim, "description:"))
				sb.WriteString(RenderMarkdown(e.Payload.Description, cfg, theme, rail+"   ", rail))
			}
			if e.Payload.AcceptanceCriteria != "" {
				fmt.Fprintf(&sb, "%s%s\n", prefix, theme.S(theme.Dim, "acceptance_criteria:"))
				sb.WriteString(RenderMarkdown(e.Payload.AcceptanceCriteria, cfg, theme, rail+"   ", rail))
			}
		case crdt.OpFieldUpdate:
			val := "cleared"
			if e.Payload.FieldValue != nil {
				val = *e.Payload.FieldValue
			}
			if (e.Payload.Field == crdt.FieldDescription || e.Payload.Field == crdt.FieldAcceptanceCriteria) && val != "" {
				fmt.Fprintf(&sb, "%s%s\n", prefix, theme.S(theme.Dim, string(e.Payload.Field)+":"))
				sb.WriteString(RenderMarkdown(val, cfg, theme, rail+"   ", rail))
			} else if e.Payload.Field == crdt.FieldParent && e.Payload.FieldValue != nil {
				fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Dim, "parent:"), theme.S(theme.Cyan, val))
			} else if e.Payload.Field == crdt.FieldPriority && e.Payload.FieldValue != nil {
				fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Dim, "priority:"), theme.Priority(crdt.Priority(val)))
			} else {
				fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Dim, string(e.Payload.Field)+":"), val)
			}
		case crdt.OpStateSet:
			fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Dim, "state:"), theme.State(e.Payload.State))
		case crdt.OpLabelSet:
			fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Green, "+"), theme.S(theme.Blue, e.Payload.LabelKey+":"+e.Payload.LabelValue))
		case crdt.OpLabelRemove:
			fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Red, "-"), theme.S(theme.Blue, e.Payload.LabelKey))
		case crdt.OpBlockingSet:
			if e.Payload.Direction == "none" {
				fmt.Fprintf(&sb, "%s%s blocking %s\n", prefix, theme.S(theme.Red, "-"), theme.S(theme.Cyan, e.Payload.TargetID))
			} else {
				fmt.Fprintf(&sb, "%s%s %s %s\n", prefix, theme.S(theme.Green, "+"), theme.S(theme.Red, e.Payload.Direction), theme.S(theme.Cyan, e.Payload.TargetID))
			}
		case crdt.OpRelatedSet:
			if e.Payload.RelState == "absent" {
				fmt.Fprintf(&sb, "%s%s %s %s\n", prefix, theme.S(theme.Red, "-"), theme.S(theme.Blue, "related_to"), theme.S(theme.Cyan, e.Payload.TargetID))
			} else {
				fmt.Fprintf(&sb, "%s%s %s %s\n", prefix, theme.S(theme.Green, "+"), theme.S(theme.Blue, "related_to"), theme.S(theme.Cyan, e.Payload.TargetID))
			}
		case crdt.OpCommentAdd:
			fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Dim, "comment:"), theme.S(theme.Dim, e.Payload.CommentID))
			sb.WriteString(RenderMarkdown(e.Payload.CommentBody, cfg, theme, rail+"   ", rail))
		case crdt.OpBranchDismiss:
			fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Dim, "dismissed:"), theme.S(theme.Dim, e.Payload.DismissedOpID))
		default:
		}
		if !last {
			sb.WriteString(rail + "\n")
		}
	}
	if len(entries) > 0 {
		sb.WriteByte('\n')
	}
	fmt.Fprintf(&sb, "%s\n", theme.S(theme.Dim, fmt.Sprintf("%d durable event(s)  ·  + create, → state, ~ field, # label, ⇄ rel, ≡ comment, × dismiss", len(entries))))
	return sb.String()
}

func historyEventStyle(t crdt.OpType, theme Theme) (string, lipgloss.Style) {
	switch t {
	case crdt.OpTicketCreate:
		return "+", theme.GreenBold
	case crdt.OpStateSet:
		return "→", theme.RoseBold
	case crdt.OpFieldUpdate:
		return "~", theme.WhiteBold
	case crdt.OpLabelSet, crdt.OpLabelRemove:
		return "#", theme.BlueBold
	case crdt.OpBlockingSet, crdt.OpRelatedSet:
		return "⇄", theme.IndigoBold
	case crdt.OpCommentAdd:
		return "≡", theme.OrangeBold
	case crdt.OpBranchDismiss:
		return "×", theme.Dim
	default:
		return "·", theme.Dim
	}
}

func historyOneLineSummary(e crdt.HistoryEntry) string {
	switch e.OpType {
	case crdt.OpTicketCreate:
		return e.Payload.Title
	case crdt.OpFieldUpdate:
		if e.Payload.FieldValue == nil {
			return string(e.Payload.Field) + "=cleared"
		}
		return string(e.Payload.Field) + "=" + *e.Payload.FieldValue
	case crdt.OpStateSet:
		return "state=" + string(e.Payload.State)
	case crdt.OpLabelSet:
		return "+" + e.Payload.LabelKey + ":" + e.Payload.LabelValue
	case crdt.OpLabelRemove:
		return "-" + e.Payload.LabelKey
	case crdt.OpBlockingSet:
		return e.Payload.Direction + " " + e.Payload.TargetID
	case crdt.OpRelatedSet:
		return e.Payload.RelState + " " + e.Payload.TargetID
	case crdt.OpCommentAdd:
		return e.Payload.CommentID + " " + e.Payload.CommentBody
	case crdt.OpBranchDismiss:
		return "dismissed " + e.Payload.DismissedOpID
	default:
		return ""
	}
}

// RenderTicketProgress renders ticket progress with a 10-cell proportion bar.
func RenderTicketProgress(res core.TicketProgressResult, theme Theme) string {
	if res.Total == 0 {
		return fmt.Sprintf("%s  %s 0 total (leaf ticket)  %s no\n",
			theme.S(theme.CyanBold, res.TicketID),
			theme.S(theme.Dim, "descendants:"),
			theme.S(theme.Dim, "·  descendants_closed:"))
	}
	pct := (res.Closed * 100) / res.Total
	bar := renderBar10(res.Closed, res.Total, "█", theme, nil)
	closedAll := "no"
	if res.DescendantsClosed {
		closedAll = "yes"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s  %s %d total  %s  %d%% closed\n",
		theme.S(theme.CyanBold, res.TicketID),
		theme.S(theme.Dim, "descendants:"),
		res.Total, bar, pct)
	fmt.Fprintf(&sb, "  %s %d   %s %d   %s %d   %s %s\n",
		theme.S(theme.Green, "open:"), res.Open,
		theme.S(theme.Yellow, "deferred:"), res.Deferred,
		theme.S(theme.Dim, "closed:"), res.Closed,
		theme.S(theme.Dim, "descendants_closed:"), closedAll)
	return sb.String()
}

// RenderCommentShow renders a single comment detail view.
func RenderCommentShow(m core.CommentMatch, cfg DisplayConfig, theme Theme) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s  %s %s\n",
		theme.S(theme.CyanBold, m.TicketID),
		theme.S(theme.WhiteBold, m.Comment.Author),
		theme.S(theme.Dim, fmt.Sprintf("· %s · %s", formatUTCSecond(m.Comment.CreatedAtMS), m.Comment.CommentID)))
	if len(m.Comment.PossiblyDivergedSlots) > 0 {
		fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Yellow, "possibly diverged:"), strings.Join(m.Comment.PossiblyDivergedSlots, ", "))
	}
	sb.WriteString(theme.Rule(cfg.Width) + "\n")
	sb.WriteString(RenderMarkdown(m.Comment.Body, cfg, theme, "  ", ""))
	return sb.String()
}

// RenderQueryTally renders workspace tally proportion bars and overlapping reasons table.
func RenderQueryTally(res core.TallyResult, cfg DisplayConfig, theme Theme) string {
	var sb strings.Builder
	ruleW := min(cfg.Width, 68)
	fmt.Fprintf(&sb, "%s %s\n\n", theme.S(theme.WhiteBold, "Workspace Tally"), theme.S(theme.Dim, fmt.Sprintf("(%d tickets)", res.Total)))
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%-12s  %5s  %6s  DISTRIBUTION", "STATE", "COUNT", "SHARE")) + "\n")
	sb.WriteString(theme.Rule(ruleW) + "\n")

	pct := func(n int) float64 {
		if res.Total == 0 {
			return 0
		}
		return float64(n*100) / float64(res.Total)
	}
	openNotReady := res.Open - res.Ready
	fmt.Fprintf(&sb, "%s  %5d  %5.1f%%  %s  %s\n",
		padRight(theme.S(theme.Green, "open"), 12+len(theme.S(theme.Green, "open"))-4),
		res.Open, pct(res.Open),
		renderBar10(res.Open, res.Total, "█", theme, nil),
		theme.S(theme.Dim, fmt.Sprintf("(%d ready, %d not ready)", res.Ready, openNotReady)))
	fmt.Fprintf(&sb, "%s  %5d  %5.1f%%  %s\n",
		padRight(theme.S(theme.Yellow, "deferred"), 12+len(theme.S(theme.Yellow, "deferred"))-8),
		res.Deferred, pct(res.Deferred),
		renderBar10(res.Deferred, res.Total, "█", theme, nil))
	fmt.Fprintf(&sb, "%s  %5d  %5.1f%%  %s\n",
		padRight(theme.S(theme.Dim, "closed"), 12+len(theme.S(theme.Dim, "closed"))-6),
		res.Closed, pct(res.Closed),
		renderBar10(res.Closed, res.Total, "█", theme, nil))
	sb.WriteString(theme.Rule(ruleW) + "\n")
	fmt.Fprintf(&sb, "%s         %5d  100.0%%  %s   %s\n\n",
		theme.S(theme.WhiteBold, "Total"), res.Total,
		theme.S(theme.GreenBold, fmt.Sprintf("ready: %d", res.Ready)),
		theme.S(theme.MagentaBold, fmt.Sprintf("claimed (all states): %d", res.Claimed)))

	sb.WriteString(theme.SectionHeader(fmt.Sprintf("Comments (%d total)", res.Comments.Total), ruleW) + "\n")
	fmt.Fprintf(&sb, "  %s %d   %s %d   %s %d\n\n",
		theme.S(theme.Green, "open:"), res.Comments.Open,
		theme.S(theme.Yellow, "deferred:"), res.Comments.Deferred,
		theme.S(theme.Dim, "closed:"), res.Comments.Closed)

	sb.WriteString(theme.SectionHeader("Reasons Not Ready (counts overlap)", ruleW) + "\n")
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("  %-22s  %5s  OF OPEN (%d)", "REASON", "COUNT", res.Open)) + "\n")
	order := []string{
		"claimed", "blocked", "ancestor_blocked", "ancestor_closed",
		"ancestor_deferred", "ancestor_missing", "ancestor_cycle",
		"descendants_open", "descendants_deferred", "descendants_closed",
		"deferred", "closed",
	}
	for _, r := range order {
		cnt := res.ReasonsNotReady[r]
		if cnt == 0 {
			continue
		}
		label := r
		if r == "claimed" {
			label = "claimed (open only)"
		}
		denom := res.Open
		if r == "deferred" || r == "closed" {
			denom = res.Total
		}
		fmt.Fprintf(&sb, "  %-22s  %5d  %s\n", label, cnt, renderBar10(cnt, max(1, denom), "█", theme, nil))
	}
	return sb.String()
}

// RenderRelSummary renders grouped hierarchies, blocking chains, and related clusters.
func RenderRelSummary(res core.RelSummaryResult, cfg DisplayConfig, theme Theme) string {
	var sb strings.Builder
	ruleW := min(cfg.Width, 80)

	sb.WriteString(theme.SectionHeader(fmt.Sprintf("Hierarchies (%d)", len(res.Hierarchies)), ruleW) + "\n")
	for i, h := range res.Hierarchies {
		if i > 0 {
			// strings.Builder.WriteByte never returns a non-nil error.
			_ = sb.WriteByte('\n')
		}
		flags := ""
		if h.HasDanglingParent {
			flags += "  " + theme.S(theme.YellowBold, "[dangling_parent]")
		}
		if h.HasCycle {
			flags += "  " + theme.S(theme.RedBold, "[parent_cycle]")
		}
		fmt.Fprintf(&sb, "  #%d  %s (%d tickets)%s\n", i+1, formatCyanIDList(h.RootIDs, theme), len(h.MemberIDs), flags)
		for _, e := range h.Edges {
			if e.Dangling {
				fmt.Fprintf(&sb, "      %s -> %s %s\n", theme.S(theme.Cyan, e.ChildID), theme.S(theme.Cyan, e.ParentID), theme.S(theme.YellowBold, "[dangling_parent]"))
			} else {
				fmt.Fprintf(&sb, "      %s -> %s\n", theme.S(theme.Cyan, e.ChildID), theme.S(theme.Cyan, e.ParentID))
			}
		}
	}

	sb.WriteByte('\n')
	sb.WriteString(renderBlockingChains(res.BlockingChains, ruleW, cfg, theme))

	sb.WriteByte('\n')
	sb.WriteString(theme.SectionHeader(fmt.Sprintf("Related Clusters (%d)", len(res.RelatedClusters)), ruleW) + "\n")
	for i, c := range res.RelatedClusters {
		parts := make([]string, len(c.MemberIDs))
		for j, id := range c.MemberIDs {
			parts[j] = theme.S(theme.Cyan, id)
		}
		fmt.Fprintf(&sb, "  #%d  %s\n", i+1, strings.Join(parts, " "+theme.S(theme.Blue, "↔")+" "))
	}

	scope := "Active tickets only (open, deferred)"
	if res.IncludeClosed {
		scope = "All non-deleted tickets (including closed)"
	}
	sb.WriteString("\n" + theme.S(theme.Dim, scope) + "\n")
	if !res.IncludeClosed {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --include-closed to include closed tickets.") + "\n")
	}
	return sb.String()
}

// RenderRelGraph renders node-grouped adjacency list.
func RenderRelGraph(res core.RelGraphResult, trunc bool, cfg DisplayConfig, theme Theme) string {
	var sb strings.Builder
	byNode := make(map[string][]core.GraphEdge)
	for _, e := range res.Edges {
		byNode[e.SourceID] = append(byNode[e.SourceID], e)
	}
	for i, tv := range res.Nodes {
		if i > 0 {
			sb.WriteByte('\n')
		}
		cGlyph := theme.S(theme.Dim, "-")
		if tv.Claimed {
			cGlyph = theme.S(theme.MagentaBold, "●")
		}
		title, _ := truncateDisplay(tv.Title, max(16, cfg.Width-len(tv.TicketID)-20), trunc)
		fmt.Fprintf(&sb, "%s  %s  %s  %s  %s\n",
			theme.S(theme.CyanBold, tv.TicketID),
			theme.Priority(tv.Priority),
			theme.StatePadded(tv.State, 8),
			cGlyph,
			title)
		var parents, blockedBy, related []string
		for _, e := range byNode[tv.TicketID] {
			switch e.EdgeType {
			case "parent":
				s := theme.S(theme.Cyan, e.TargetID)
				if e.Dangling {
					s += "  " + theme.S(theme.YellowBold, "[dangling_parent]")
				}
				parents = append(parents, s)
			case "blocked_by":
				blockedBy = append(blockedBy, theme.S(theme.Cyan, e.TargetID))
			case "related_to":
				related = append(related, theme.S(theme.Cyan, e.TargetID))
			}
		}
		if len(parents) > 0 {
			fmt.Fprintf(&sb, "  %s      %s\n", theme.S(theme.Dim, "parent:"), strings.Join(parents, ", "))
		}
		if len(blockedBy) > 0 {
			fmt.Fprintf(&sb, "  %s  %s\n", theme.S(theme.Red, "blocked_by:"), strings.Join(blockedBy, ", "))
		}
		if len(related) > 0 {
			fmt.Fprintf(&sb, "  %s  %s\n", theme.S(theme.Blue, "related_to:"), strings.Join(related, ", "))
		}
	}
	scope := "open, deferred"
	if res.IncludeClosed {
		scope = "all non-deleted"
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d tickets (%s)  ·  ● claimed", len(res.Nodes), scope)))
	if !res.IncludeClosed {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --include-closed to include closed tickets.") + "\n")
	}
	return sb.String()
}

// RenderRelTree renders lsblk-style fixed left columns + hierarchy tree.
func RenderRelTree(res core.RelTreeResult, trunc bool, cfg DisplayConfig, theme Theme) string {
	var sb strings.Builder
	if res.DanglingParentID != nil {
		fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.YellowBold, "[dangling_parent]"), theme.S(theme.Cyan, *res.DanglingParentID))
	}
	if res.CycleDetected {
		fmt.Fprintf(&sb, "%s\n", theme.S(theme.RedBold, "[parent_cycle]"))
	}
	sb.WriteString(theme.S(theme.Dim, "  PRI  STATE     HIERARCHY") + "\n")

	var anyCollapsed, anyTrunc bool
	var walk func(n *core.TreeNode, prefix string, childPrefix string, isRoot bool)
	walk = func(n *core.TreeNode, prefix, childPrefix string, isRoot bool) {
		marker := " "
		if n.Focused {
			marker = theme.S(theme.BlueBold, "▶")
		}
		pri := theme.Priority(n.Priority)
		st := theme.StatePadded(n.State, 8)
		idStr := theme.S(theme.Cyan, n.TicketID)
		titleStr := n.Title
		if n.Focused {
			idStr = theme.S(theme.CyanBold, n.TicketID)
			titleStr = theme.S(theme.WhiteBold, n.Title)
		} else if n.State == crdt.StateClosed {
			pri = theme.S(theme.Dim, string(n.Priority))
			titleStr = theme.S(theme.Dim, n.Title)
		}
		if trunc && cfg.IsTTY {
			budget := max(12, cfg.Width-18-len(prefix)-len(n.TicketID)-2)
			var t bool
			titleStr, t = truncateDisplay(n.Title, budget, true)
			if t {
				anyTrunc = true
			}
			if n.Focused {
				titleStr = theme.S(theme.WhiteBold, titleStr)
			} else if n.State == crdt.StateClosed {
				titleStr = theme.S(theme.Dim, titleStr)
			}
		}
		collapsedSuffix := ""
		if !n.Expanded && n.ChildCount > 0 {
			anyCollapsed = true
			collapsedSuffix = " " + theme.S(theme.Dim, fmt.Sprintf("(+%d children)", n.ChildCount))
		}
		treePart := ""
		if !isRoot {
			treePart = theme.S(theme.Dim, prefix)
		}
		line := fmt.Sprintf("%s %s  %s  %s%s  %s%s", marker, pri, st, treePart, idStr, titleStr, collapsedSuffix)
		sb.WriteString(line + "\n")

		for i, c := range n.Children {
			last := i == len(n.Children)-1
			branch := "├─ "
			nextChildPrefix := childPrefix + "│  "
			if last {
				branch = "└─ "
				nextChildPrefix = childPrefix + "   "
			}
			walk(c, childPrefix+branch, nextChildPrefix, false)
		}
	}
	walk(res.Root, "", "", true)

	sb.WriteString("\n" + theme.S(theme.Dim, "▶ focused ticket  ·  (+N children) collapsed branch") + "\n")
	if anyCollapsed && res.Expand != core.ExpandAll {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --expand siblings or --expand all to expand collapsed branches.") + "\n")
	}
	if anyTrunc {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --no-trunc to display full titles.") + "\n")
	}
	return sb.String()
}
