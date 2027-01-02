package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// RenderTicketShow renders the editorial document view for ticket show.
func RenderTicketShow(tv *core.TicketView, includeComments bool, now time.Time, cfg DisplayConfig, theme Theme) string {
	tv = sanitizeTicket(tv)
	var sb strings.Builder
	ruleW := min(cfg.Width, 100)

	header := new(fieldLine).styled(theme.CyanBold, tv.TicketID).
		text("  ").startField().styled(theme.WhiteBold, cfg.storedLine(tv.Title))
	sb.WriteString(header.render(cfg, theme))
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
		notReady := new(fieldLine).styled(theme.Dim, "Ready:").text("    ").startField().
			styled(theme.Dim, "no ("+strings.Join(tv.ReasonsNotReady, ", ")+")")
		sb.WriteString(notReady.render(cfg, theme))
	}

	cTS := formatUTCSecond(tv.CreatedAtMS)
	cAge := formatRelativeAge(tv.CreatedAtMS, now)
	created := new(fieldLine).styled(theme.Dim, "Created:").text("  ").styled(theme.Dim, "by").
		text(" ").startField().styled(theme.WhiteBold, cfg.storedLine(tv.Author)).
		text(" ").styled(theme.Dim, fmt.Sprintf("· %s (%s)", cTS, cAge))
	sb.WriteString(created.render(cfg, theme))

	if tv.Claimed && tv.ClaimAuthor != nil && tv.ClaimedAtMS != nil {
		clTS := formatUTCSecond(*tv.ClaimedAtMS)
		clAge := formatRelativeAge(*tv.ClaimedAtMS, now)
		claimed := new(fieldLine).styled(theme.Dim, "Claimed:").text("  ").styled(theme.MagentaBold, "● by").
			text(" ").startField().styled(theme.WhiteBold, cfg.storedLine(*tv.ClaimAuthor)).
			text(" ").styled(theme.Dim, fmt.Sprintf("· %s (%s)", clTS, clAge))
		sb.WriteString(claimed.render(cfg, theme))
	} else {
		fmt.Fprintf(&sb, "%s  %s\n", theme.S(theme.Dim, "Claimed:"), theme.S(theme.Dim, "no"))
	}

	if len(tv.Labels) > 0 {
		keys := make([]string, 0, len(tv.Labels))
		for k := range tv.Labels {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		labels := new(fieldLine).styled(theme.Dim, "Labels:").text("   ").startField()
		for i, k := range keys {
			if i > 0 {
				labels.text("  ")
			}
			labels.styled(theme.Blue, k+":"+cfg.storedLine(tv.Labels[k]))
		}
		sb.WriteString(labels.render(cfg, theme))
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
		children := new(fieldLine).text("  ").styled(theme.Dim, "children:").
			text("    ").startField().ids(tv.Children, theme).
			text(" ").styled(theme.Dim, fmt.Sprintf("(%d)", tv.ChildCount))
		sb.WriteString(children.render(cfg, theme))
	}
	if len(tv.BlockedBy) > 0 {
		blockedBy := new(fieldLine).text("  ").styled(theme.Red, "blocked_by:").text("  ").startField().ids(tv.BlockedBy, theme)
		sb.WriteString(blockedBy.render(cfg, theme))
	}
	if len(tv.Blocks) > 0 {
		blocks := new(fieldLine).text("  ").styled(theme.Yellow, "blocks:").text("      ").startField().ids(tv.Blocks, theme)
		sb.WriteString(blocks.render(cfg, theme))
	}
	if len(tv.RelatedTo) > 0 {
		relatedTo := new(fieldLine).text("  ").styled(theme.Blue, "related_to:").text("  ").startField().ids(tv.RelatedTo, theme)
		sb.WriteString(relatedTo.render(cfg, theme))
	}

	if len(tv.Comments) > 0 {
		sb.WriteByte('\n')
		sb.WriteString(theme.SectionHeader(fmt.Sprintf("Comments (%d)", len(tv.Comments)), ruleW) + "\n")
		if includeComments {
			rail := theme.S(theme.Dim, "│")
			for _, c := range tv.Comments {
				sb.WriteByte('\n')
				commentHeader := new(fieldLine).styled(theme.Dim, "╭─").
					text(" ").startField().styled(theme.WhiteBold, cfg.storedLine(c.Author)).
					text(" ").styled(theme.Dim, fmt.Sprintf("· %s · %s", formatUTCSecond(c.CreatedAtMS), c.CommentID)).
					withRail("│")
				sb.WriteString(commentHeader.render(cfg, theme))
				if len(c.PossiblyDivergedSlots) > 0 {
					slots := new(fieldLine).styled(theme.Dim, "│").add(divergedSlotsLine(" ", c.PossiblyDivergedSlots, theme).segments...)
					slots.fieldColumn = displayWidth("│ possibly diverged: ")
					sb.WriteString(slots.withRail("│").render(cfg, theme))
				}
				sb.WriteString(rail + "\n")
				sb.WriteString(RenderMarkdown(c.Body, cfg, theme, rail+" ", rail))
			}
		} else {
			for _, c := range tv.Comments {
				commentLine := new(fieldLine).text("  ").styled(theme.Dim, c.CommentID).
					text("  ").startField().styled(theme.WhiteBold, cfg.storedLine(c.Author)).
					text(" ").styled(theme.Dim, "· "+formatUTCSecond(c.CreatedAtMS))
				sb.WriteString(commentLine.render(cfg, theme))
				if len(c.PossiblyDivergedSlots) > 0 {
					sb.WriteString(divergedSlotsLine("  ", c.PossiblyDivergedSlots, theme).render(cfg, theme))
				}
			}
			sb.WriteString("\n" + theme.S(theme.Dim, "Hint: Pass --include-comments to display full comment bodies.") + "\n")
		}
	}
	return sb.String()
}

// RenderTicketHistory renders the left-rail timeline (or --oneline) for ticket history (NP-CMD-TICKET-008).
func RenderTicketHistory(entries []crdt.HistoryEntry, oneline bool, cfg DisplayConfig, theme Theme) string {
	entries = sanitizeHistory(entries)
	if oneline {
		var sb strings.Builder
		for _, e := range entries {
			glyph, _ := historyEventStyle(e.OpType, theme)
			summary := cfg.storedLine(strings.Join(strings.Fields(historyOneLineSummary(e)), " "))
			plain := lipgloss.NewStyle()
			segments := []lineSegment{
				{glyph + " " + padRight(string(e.OpType), 14) + "  ", plain},
				{formatUTCSecond(int64(e.WallTimeMS)), theme.Dim}, // #nosec G115 -- bounded by MaxSafeUint
				{"  ", plain},
				{e.OpID, theme.Dim},
				{"  ", plain},
				{cfg.storedLine(e.Author), theme.WhiteBold},
				{"  " + summary, plain},
			}
			maxColumns := math.MaxInt
			if cfg.IsTTY {
				maxColumns = cfg.Width
			}
			line := truncateSegments(segments, maxColumns, theme)
			sb.WriteString(line + "\n")
		}
		return sb.String()
	}

	var sb strings.Builder
	for i, e := range entries {
		last := i == len(entries)-1
		railText := "│"
		if last {
			railText = " "
		}
		rail := theme.S(theme.Dim, railText)
		glyph, st := historyEventStyle(e.OpType, theme)
		label := padRight(glyph+" "+string(e.OpType), 16)
		eventLine := new(fieldLine).styled(st, label).
			text("  ").styled(theme.Dim, formatUTCSecond(int64(e.WallTimeMS))). // #nosec G115 -- bounded by MaxSafeUint
			text("  ").styled(theme.Dim, e.OpID).
			text("  ").startField().styled(theme.WhiteBold, cfg.storedLine(e.Author)).
			withRail(railText)
		sb.WriteString(eventLine.render(cfg, theme))

		prefix := rail + " "
		// valueLine returns a line of this event that shows a value in full after its label.
		valueLine := func(labelStyle lipgloss.Style, label string, valueStyle lipgloss.Style, value string) string {
			line := new(fieldLine).styled(theme.Dim, railText).text(" ").styled(labelStyle, label).
				text(" ").startField().styled(valueStyle, value).
				withRail(railText)
			return line.render(cfg, theme)
		}
		switch e.OpType {
		case crdt.OpTicketCreate:
			sb.WriteString(valueLine(theme.Dim, "title:", lipgloss.NewStyle(), cfg.storedLine(e.Payload.Title)))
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
				sb.WriteString(valueLine(theme.Dim, string(e.Payload.Field)+":", lipgloss.NewStyle(), cfg.storedLine(val)))
			}
		case crdt.OpStateSet:
			fmt.Fprintf(&sb, "%s%s %s\n", prefix, theme.S(theme.Dim, "state:"), theme.State(e.Payload.State))
		case crdt.OpLabelSet:
			sb.WriteString(valueLine(theme.Green, "+", theme.Blue, e.Payload.LabelKey+":"+cfg.storedLine(e.Payload.LabelValue)))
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
	res.TicketID = sanitizeIdentifier(res.TicketID)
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
	m = sanitizeCommentMatch(m)
	var sb strings.Builder
	header := new(fieldLine).styled(theme.CyanBold, m.TicketID).
		text("  ").startField().styled(theme.WhiteBold, cfg.storedLine(m.Comment.Author)).
		text(" ").styled(theme.Dim, fmt.Sprintf("· %s · %s", formatUTCSecond(m.Comment.CreatedAtMS), m.Comment.CommentID))
	sb.WriteString(header.render(cfg, theme))
	if len(m.Comment.PossiblyDivergedSlots) > 0 {
		sb.WriteString(divergedSlotsLine("  ", m.Comment.PossiblyDivergedSlots, theme).render(cfg, theme))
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
	res = sanitizeRelSummary(res)
	renderTheme := theme
	if cfg.Accessible {
		renderTheme = NewTheme(false)
	}

	var sb strings.Builder
	ruleW := min(cfg.Width, 80)

	sb.WriteString(renderHierarchies(res.Hierarchies, ruleW, cfg, renderTheme))

	sb.WriteByte('\n')
	sb.WriteString(renderBlockingChains(res.BlockingChains, ruleW, cfg, renderTheme))

	sb.WriteByte('\n')
	sb.WriteString(renderTheme.SectionHeader(fmt.Sprintf("Related Clusters (%d)", len(res.RelatedClusters)), ruleW) + "\n")
	for i, c := range res.RelatedClusters {
		cluster := new(fieldLine).text(fmt.Sprintf("  #%d  ", i+1)).startField()
		for j, id := range c.MemberIDs {
			if j > 0 {
				cluster.text(" ").styled(renderTheme.Blue, "↔").text(" ")
			}
			cluster.styled(renderTheme.Cyan, id)
		}
		sb.WriteString(cluster.render(cfg, renderTheme))
	}

	scope := "Active tickets only (open, deferred)"
	if res.IncludeClosed {
		scope = "All non-deleted tickets (including closed)"
	}
	sb.WriteString("\n" + renderTheme.S(renderTheme.Dim, scope) + "\n")
	if !res.IncludeClosed {
		sb.WriteString(renderTheme.S(renderTheme.Dim, "Hint: Pass --include-closed to include closed tickets.") + "\n")
	}
	return sb.String()
}

// RenderRelGraph renders node-grouped adjacency list.
func RenderRelGraph(res core.RelGraphResult, trunc bool, cfg DisplayConfig, theme Theme) string {
	res = sanitizeRelGraph(res)
	var sb strings.Builder
	byNode := make(map[string][]core.GraphEdge)
	for _, e := range res.Edges {
		byNode[e.SourceID] = append(byNode[e.SourceID], e)
	}
	for i, tv := range res.Nodes {
		if i > 0 {
			sb.WriteByte('\n')
		}
		title, _ := truncateDisplay(cfg.storedLine(tv.Title), max(16, cfg.Width-len(tv.TicketID)-20), trunc)
		titleLine := new(fieldLine).styled(theme.CyanBold, tv.TicketID).
			text("  ").paddedPriority(tv.Priority, theme.priorityStyle(tv.Priority)).
			text("  ").paddedState(tv.State, 8, theme).
			text("  ").flag(tv.Claimed, theme.MagentaBold, "●", theme).
			text("  ").startField().text(title)
		sb.WriteString(titleLine.render(cfg, theme))
		parents := new(fieldLine).text("  ").styled(theme.Dim, "parent:").text("      ").startField()
		hasParent := false
		var blockedBy, related []string
		for _, e := range byNode[tv.TicketID] {
			switch e.EdgeType {
			case "parent":
				if hasParent {
					parents.text(", ")
				}
				hasParent = true
				parents.styled(theme.Cyan, e.TargetID)
				if e.Dangling {
					parents.text("  ").styled(theme.YellowBold, "[dangling_parent]")
				}
			case "blocked_by":
				blockedBy = append(blockedBy, e.TargetID)
			case "related_to":
				related = append(related, e.TargetID)
			}
		}
		if hasParent {
			sb.WriteString(parents.render(cfg, theme))
		}
		if len(blockedBy) > 0 {
			blockedByLine := new(fieldLine).text("  ").styled(theme.Red, "blocked_by:").text("  ").startField().ids(blockedBy, theme)
			sb.WriteString(blockedByLine.render(cfg, theme))
		}
		if len(related) > 0 {
			relatedLine := new(fieldLine).text("  ").styled(theme.Blue, "related_to:").text("  ").startField().ids(related, theme)
			sb.WriteString(relatedLine.render(cfg, theme))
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
	res = sanitizeRelTree(res)
	ascii := useASCIITree(cfg, theme)
	glyphs := selectTreeGlyphs(ascii)
	if ascii {
		theme = NewTheme(false)
	}

	var sb strings.Builder
	if res.DanglingParentID != nil {
		fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.YellowBold, "[dangling_parent]"), theme.S(theme.Cyan, *res.DanglingParentID))
	}
	sb.WriteString(theme.S(theme.Dim, "  PRI  STATE     HIERARCHY") + "\n")

	const treeColumn = 17 // Where the tree starts, after the marker, priority, and state.

	cycleParentID := ""
	if res.CycleDetected {
		cycleParentID = res.CycleParentID
	}

	var anyCollapsed, anyTrunc bool
	var walk func(n *core.TreeNode, prefix string, childPrefix string, isRoot bool)
	walk = func(n *core.TreeNode, prefix, childPrefix string, isRoot bool) {
		priorityStyle := theme.priorityStyle(n.Priority)
		idStyle, titleStyle := theme.Cyan, lipgloss.NewStyle()
		if n.Focused {
			idStyle, titleStyle = theme.CyanBold, theme.WhiteBold
		} else if n.State == crdt.StateClosed {
			priorityStyle, titleStyle = theme.Dim, theme.Dim
		}
		collapsedSuffix := ""
		suffixWidth := 0
		if !n.Expanded && n.ChildCount > 0 {
			anyCollapsed = true
			collapsedSuffix = fmt.Sprintf("(+%d children)", n.ChildCount)
			suffixWidth = 1 + displayWidth(collapsedSuffix)
		}

		hasCycleGhost := res.CycleDetected && n.TicketID == cycleParentID
		totalChildren := len(n.Children)
		if hasCycleGhost {
			totalChildren++
		}

		line := new(fieldLine)
		if n.Focused {
			line.styled(theme.BlueBold, glyphs.focus)
		} else {
			line.text(" ")
		}
		line.text(" ").paddedPriority(n.Priority, priorityStyle).text("  ").paddedState(n.State, 8, theme).text("  ")
		// Continuation lines keep the rails that lead to later siblings and to children.
		rail := strings.Repeat(" ", treeColumn) + childPrefix
		if totalChildren > 0 {
			rail += glyphs.pipe
		}
		if !isRoot {
			line.styled(theme.Dim, prefix)
		}
		line.styled(idStyle, n.TicketID).text("  ").startField()

		title := cfg.storedLine(n.Title)
		if trunc && cfg.IsTTY {
			budget := max(12, cfg.Width-line.fieldColumn-suffixWidth)
			var t bool
			title, t = truncateDisplay(title, budget, true)
			if t {
				anyTrunc = true
			}
		}

		line.styled(titleStyle, title).withRail(rail)
		if collapsedSuffix != "" {
			line.text(" ").styled(theme.Dim, collapsedSuffix)
		}
		sb.WriteString(line.render(cfg, theme))

		for i, c := range n.Children {
			last := i == totalChildren-1
			branch := glyphs.branch
			nextChildPrefix := childPrefix + glyphs.pipe
			if last {
				branch = glyphs.last
				nextChildPrefix = childPrefix + glyphs.space
			}
			walk(c, childPrefix+branch, nextChildPrefix, false)
		}
		if hasCycleGhost {
			fmt.Fprintf(&sb, "%s%s%s %s\n",
				strings.Repeat(" ", treeColumn),
				theme.S(theme.Dim, childPrefix+glyphs.last),
				theme.S(theme.Cyan, res.Root.TicketID),
				theme.S(theme.RedBold, "[cycle]"))
		}
	}
	walk(res.Root, "", "", true)

	sb.WriteString("\n" + theme.S(theme.Dim, fmt.Sprintf("%s focused ticket  %s  (+N children) collapsed branch", glyphs.focus, glyphs.legendSep)) + "\n")
	if anyCollapsed && res.Expand != core.ExpandAll {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --expand siblings or --expand all to expand collapsed branches.") + "\n")
	}
	if anyTrunc {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --no-trunc to display full titles.") + "\n")
	}
	return sb.String()
}
