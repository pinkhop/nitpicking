package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// RenderReady renders ready tickets (TTY borderless table or piped headerless TSV).
func RenderReady(tickets []*core.TicketView, orderBy []string, trunc bool, cfg DisplayConfig, theme Theme) string {
	tickets = sanitizeTickets(tickets)
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, tv := range tickets {
			fmt.Fprintf(&sb, "%s\t%s\t%s\n", tv.TicketID, tv.Priority, tv.Title)
		}
		return sb.String()
	}
	if len(tickets) == 0 {
		return theme.S(theme.Dim, "No ready tickets matched.") + "\n"
	}

	idWidth := maxIDWidth(tickets)
	titleBudget := max(16, cfg.Width-idWidth-2-3-2)

	var sb strings.Builder
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%s  PRI  TITLE", padRight("ID", idWidth))) + "\n")
	anyTrunc := false
	for _, tv := range tickets {
		title, t := truncateDisplay(cfg.storedLine(tv.Title), titleBudget, trunc)
		if t {
			anyTrunc = true
		}
		line := new(fieldLine).styled(theme.CyanBold, padRight(tv.TicketID, idWidth)).
			text("  ").paddedPriority(tv.Priority, theme.priorityStyle(tv.Priority)).
			text("  ").startField().text(title)
		sb.WriteString(line.render(cfg, theme))
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d ready ticket(s)", len(tickets))))
	sb.WriteString(orderByFooter(orderBy, cfg, theme))
	if anyTrunc {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --no-trunc to display full titles.") + "\n")
	}
	return sb.String()
}

// RenderQueryList renders query list and query closable (TTY 7-col table or piped TSV).
func RenderQueryList(tickets []*core.TicketView, orderBy []string, trunc bool, emptyMsg string, cfg DisplayConfig, theme Theme) string {
	tickets = sanitizeTickets(tickets)
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, tv := range tickets {
			fmt.Fprintf(&sb, "%s\t%s\t%s\t%t\t%t\t%t\t%s\n", tv.TicketID, tv.Priority, tv.State, tv.Ready, tv.Claimed, tv.ChildCount > 0, tv.Title)
		}
		return sb.String()
	}
	if len(tickets) == 0 {
		return theme.S(theme.Dim, emptyMsg) + "\n"
	}

	idWidth := maxIDWidth(tickets)
	titleBudget := max(14, cfg.Width-idWidth-2-3-2-8-2-5-2)

	var sb strings.Builder
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%s  PRI  %s  R C D  TITLE", padRight("ID", idWidth), padRight("STATE", 8))) + "\n")
	anyTrunc := false
	for _, tv := range tickets {
		title, t := truncateDisplay(cfg.storedLine(tv.Title), titleBudget, trunc)
		if t {
			anyTrunc = true
		}
		idStyle, titleStyle := theme.CyanBold, lipgloss.NewStyle()
		if tv.State == crdt.StateClosed {
			idStyle, titleStyle = theme.Cyan, theme.Dim
		}
		line := new(fieldLine).styled(idStyle, padRight(tv.TicketID, idWidth)).
			text("  ").paddedPriority(tv.Priority, theme.priorityStyle(tv.Priority)).
			text("  ").paddedState(tv.State, 8, theme).
			text("  ").flag(tv.Ready, theme.GreenBold, "✓", theme).
			text(" ").flag(tv.Claimed, theme.MagentaBold, "●", theme).
			text(" ").flag(tv.ChildCount > 0, theme.CyanBold, "+", theme).
			text("  ").startField().styled(titleStyle, title)
		sb.WriteString(line.render(cfg, theme))
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d ticket(s)  ·  R: ✓ ready, C: ● claimed, D: + has descendants", len(tickets))))
	sb.WriteString(orderByFooter(orderBy, cfg, theme))
	if anyTrunc {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --no-trunc to display full titles.") + "\n")
	}
	return sb.String()
}

// RenderClaimList renders active local claims (two-line ledger on TTY, TSV when piped).
func RenderClaimList(tickets []*core.TicketView, orderBy []string, now time.Time, cfg DisplayConfig, theme Theme) string {
	tickets = sanitizeTickets(tickets)
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, tv := range tickets {
			fmt.Fprintf(&sb, "%s\t%s\t%s\t%s\t%s\t%s\n",
				tv.TicketID, tv.Priority, tv.State, *tv.ClaimAuthor, formatUTCRFC3339(*tv.ClaimedAtMS), tv.Title)
		}
		return sb.String()
	}
	if len(tickets) == 0 {
		return theme.S(theme.Dim, "No active local claims in this workspace.") + "\n"
	}

	idWidth := maxIDWidth(tickets)
	var sb strings.Builder
	for i, tv := range tickets {
		if i > 0 {
			sb.WriteByte('\n')
		}
		titleLine := new(fieldLine).styled(theme.CyanBold, padRight(tv.TicketID, idWidth)).
			text("  ").paddedPriority(tv.Priority, theme.priorityStyle(tv.Priority)).
			text("  ").paddedState(tv.State, 8, theme).
			text("  ").startField().text(cfg.storedLine(tv.Title))
		sb.WriteString(titleLine.render(cfg, theme))
		ts := formatUTCSecond(*tv.ClaimedAtMS)
		age := formatRelativeAge(*tv.ClaimedAtMS, now)
		claimLine := new(fieldLine).text("  ").styled(theme.MagentaBold, "●").
			text(" ").styled(theme.Dim, "claimed by").
			text(" ").startField().styled(theme.WhiteBold, cfg.storedLine(*tv.ClaimAuthor)).
			text(" ").styled(theme.Dim, fmt.Sprintf("· %s (%s)", ts, age))
		sb.WriteString(claimLine.render(cfg, theme))
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d active local claim(s)  ·  claim tokens redacted", len(tickets))))
	sb.WriteString(orderByFooter(orderBy, cfg, theme))
	sb.WriteString(theme.S(theme.Dim, "Hint: To release a stuck claim without its token, run:\n      nitpicking claim break <ticket_id>") + "\n")
	return sb.String()
}

// RenderQueryBlocked renders query blocked (two-line sub-rows on TTY, TSV when piped).
func RenderQueryBlocked(tickets []*core.TicketView, orderBy []string, trunc bool, cfg DisplayConfig, theme Theme) string {
	tickets = sanitizeTickets(tickets)
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, tv := range tickets {
			fmt.Fprintf(&sb, "%s\t%s\t%t\t%s\t%s\t%s\n",
				tv.TicketID, tv.Priority, tv.Claimed,
				strings.Join(tv.DirectBlockerIDs, ","),
				strings.Join(tv.InheritedBlockerIDs, ","),
				tv.Title)
		}
		return sb.String()
	}
	if len(tickets) == 0 {
		return theme.S(theme.Dim, "No blocked tickets matched.") + "\n"
	}

	idWidth := maxIDWidth(tickets)
	titleBudget := max(16, cfg.Width-idWidth-2-3-2-1-2)
	var sb strings.Builder
	anyTrunc := false
	for i, tv := range tickets {
		if i > 0 {
			sb.WriteByte('\n')
		}
		title, t := truncateDisplay(cfg.storedLine(tv.Title), titleBudget, trunc)
		if t {
			anyTrunc = true
		}
		titleLine := new(fieldLine).styled(theme.CyanBold, padRight(tv.TicketID, idWidth)).
			text("  ").paddedPriority(tv.Priority, theme.priorityStyle(tv.Priority)).
			text("  ").flag(tv.Claimed, theme.MagentaBold, "●", theme).
			text("  ").startField().text(title)
		sb.WriteString(titleLine.render(cfg, theme))
		if len(tv.DirectBlockerIDs) > 0 {
			direct := new(fieldLine).text("  ").styled(theme.Red, "direct:").text("    ").startField().ids(tv.DirectBlockerIDs, theme)
			sb.WriteString(direct.render(cfg, theme))
		}
		if len(tv.InheritedBlockerIDs) > 0 {
			inherited := new(fieldLine).text("  ").styled(theme.Yellow, "inherited:").text(" ").startField().ids(tv.InheritedBlockerIDs, theme)
			sb.WriteString(inherited.render(cfg, theme))
		}
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d blocked ticket(s)  ·  ● claimed", len(tickets))))
	sb.WriteString(orderByFooter(orderBy, cfg, theme))
	if anyTrunc {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --no-trunc to display full titles.") + "\n")
	}
	sb.WriteString(theme.S(theme.Dim, "Hint: Inherited blockers come from open ancestor tickets in the hierarchy.") + "\n")
	return sb.String()
}

// RenderQuerySearch renders query search hits.
func RenderQuerySearch(hits []core.QuerySearchHit, query string, includeComments bool, cfg DisplayConfig, theme Theme) string {
	hits = sanitizeSearchHits(hits)
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, h := range hits {
			tv := h.Ticket
			fmt.Fprintf(&sb, "%s\t%s\t%s\t%t\t%t\t%t\t%s\t%t\t%s\n",
				tv.TicketID, tv.Priority, tv.State, tv.Ready, tv.Claimed, tv.ChildCount > 0, tv.Author, h.MatchedAuthor, tv.Title)
		}
		return sb.String()
	}
	if len(hits) == 0 {
		return theme.S(theme.Dim, "No matching tickets found.") + "\n"
	}

	idWidth := 2
	for _, h := range hits {
		if len(h.Ticket.TicketID) > idWidth {
			idWidth = len(h.Ticket.TicketID)
		}
	}
	qFold := strings.ToLower(query)
	var sb strings.Builder
	for i, h := range hits {
		if i > 0 {
			sb.WriteByte('\n')
		}
		tv := h.Ticket
		titleLine := new(fieldLine).styled(theme.CyanBold, padRight(tv.TicketID, idWidth)).
			text("  ").paddedPriority(tv.Priority, theme.priorityStyle(tv.Priority)).
			text("  ").paddedState(tv.State, 8, theme).
			text("  ").flag(tv.Ready, theme.GreenBold, "✓", theme).
			text(" ").flag(tv.Claimed, theme.MagentaBold, "●", theme).
			text(" ").flag(tv.ChildCount > 0, theme.CyanBold, "+", theme).
			text("  ").startField().add(highlightedSegments(cfg.storedLine(tv.Title), cfg.storedLine(query), theme)...)
		sb.WriteString(titleLine.render(cfg, theme))
		if strings.Contains(strings.ToLower(tv.Description), qFold) {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "description:"), excerptAroundMatch(tv.Description, query, max(30, cfg.Width-15-excerptEllipsisColumns), theme))
		}
		if strings.Contains(strings.ToLower(tv.AcceptanceCriteria), qFold) {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "acceptance_criteria:"), excerptAroundMatch(tv.AcceptanceCriteria, query, max(30, cfg.Width-23-excerptEllipsisColumns), theme))
		}
		if includeComments {
			for _, c := range tv.Comments {
				if strings.Contains(strings.ToLower(c.Body), qFold) {
					fmt.Fprintf(&sb, "  %s     %s\n", theme.S(theme.Dim, "comment:"), excerptAroundMatch(c.Body, query, max(30, cfg.Width-15-excerptEllipsisColumns), theme))
					break
				}
			}
		}
		if h.MatchedAuthor {
			authorLine := new(fieldLine).text("  ").styled(theme.Dim, "author:").
				text("      ").startField().add(highlightedSegments(cfg.storedLine(tv.Author), cfg.storedLine(query), theme)...)
			sb.WriteString(authorLine.render(cfg, theme))
		}
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d matching ticket(s)  ·  R: ✓ ready, C: ● claimed, D: + has descendants", len(hits))))
	return sb.String()
}

// RenderCommentSearch renders comment search hits.
func RenderCommentSearch(matches []core.CommentMatch, query string, cfg DisplayConfig, theme Theme) string {
	matches = sanitizeCommentMatches(matches)
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, m := range matches {
			fmt.Fprintf(&sb, "%s\t%s\t%s\t%t\t%s\t%s\n",
				m.TicketID, m.Comment.CommentID, m.Comment.Author, m.MatchedAuthor,
				formatUTCRFC3339(m.Comment.CreatedAtMS),
				strings.Join(strings.Fields(m.Comment.Body), " "))
		}
		return sb.String()
	}
	if len(matches) == 0 {
		return theme.S(theme.Dim, "No matching comments found.") + "\n"
	}

	var sb strings.Builder
	for i, m := range matches {
		if i > 0 {
			sb.WriteByte('\n')
		}
		author := cfg.storedLine(m.Comment.Author)
		header := new(fieldLine).styled(theme.CyanBold, m.TicketID).text("  ").startField()
		if m.MatchedAuthor {
			header.add(highlightedSegments(author, cfg.storedLine(query), theme)...)
		} else {
			header.styled(theme.WhiteBold, author)
		}
		ts := formatUTCSecond(m.Comment.CreatedAtMS)
		tail := fmt.Sprintf("· %s · %s", ts, m.Comment.CommentID)
		headerLen := displayWidth(m.TicketID) + 2 + displayWidth(author) + 1 + displayWidth(tail)
		if headerLen > cfg.Width {
			header.text(" ").styled(theme.Dim, fmt.Sprintf("· %s", ts))
			sb.WriteString(header.render(cfg, theme))
			fmt.Fprintf(&sb, "  %s\n", theme.S(theme.Dim, fmt.Sprintf("· %s", m.Comment.CommentID)))
		} else {
			header.text(" ").styled(theme.Dim, tail)
			sb.WriteString(header.render(cfg, theme))
		}
		if len(m.Comment.PossiblyDivergedSlots) > 0 {
			sb.WriteString(divergedSlotsLine("  ", m.Comment.PossiblyDivergedSlots, theme).render(cfg, theme))
		}
		fmt.Fprintf(&sb, "  %s\n", excerptAroundMatch(m.Comment.Body, query, max(30, cfg.Width-2-excerptEllipsisColumns), theme))
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d matching comment(s)", len(matches))))
	sb.WriteString(theme.S(theme.Dim, "Hint: Run nitpicking comment show <id> to read a full comment.") + "\n")
	return sb.String()
}

// RenderLabelList renders label list (tokei-style grouped table with 20-cell stacked bars).
func RenderLabelList(groups []core.LabelListGroup, trunc bool, cfg DisplayConfig, theme Theme) string {
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, g := range groups {
			key := sanitizeIdentifier(g.Key)
			for _, v := range g.Values {
				fmt.Fprintf(&sb, "%s:%s\t%d\t%d\t%d\t%d\n", key, v.Value, v.Total, v.Open, v.Deferred, v.Closed)
			}
		}
		return sb.String()
	}
	if len(groups) == 0 {
		return theme.S(theme.Dim, "No labels are in use.") + "\n"
	}

	showDist := cfg.Width >= 72
	labelColW := 25
	if cfg.Width > 80 {
		labelColW = min(40, 25+(cfg.Width-80))
	} else if !showDist {
		labelColW = max(14, cfg.Width-32)
	}

	var sb strings.Builder
	ruleW := min(cfg.Width, 80)
	if showDist {
		fmt.Fprintf(&sb, "%s\n", theme.S(theme.Dim, fmt.Sprintf("%s  %5s  %6s  %5s  %6s  DISTRIBUTION",
			padRight("LABEL", labelColW), "TOTAL", "OPEN", "DEF", "CLOSED")))
	} else {
		fmt.Fprintf(&sb, "%s\n", theme.S(theme.Dim, fmt.Sprintf("%s  %5s  %6s  %5s  %6s",
			padRight("LABEL", labelColW), "TOTAL", "OPEN", "DEF", "CLOSED")))
	}
	sb.WriteString(theme.Rule(ruleW) + "\n")

	totalLabels := 0
	anyTrunc := false
	for gi, g := range groups {
		if gi > 0 {
			sb.WriteString(theme.Rule(ruleW) + "\n")
		}
		for _, v := range g.Values {
			totalLabels++
			kv := sanitizeIdentifier(g.Key) + ":" + cfg.storedLine(v.Value)
			disp, t := truncateDisplay(kv, labelColW, trunc)
			if t {
				anyTrunc = true
			}
			// A label shown in full continues below, inside its own column.
			labelLines := wrapText(disp, minHangingIndent, labelColW)
			defStr := fmt.Sprintf("%5d", v.Deferred)
			if v.Deferred == 0 {
				defStr = theme.S(theme.Dim, defStr)
			} else {
				defStr = theme.S(theme.Yellow, defStr)
			}
			if showDist {
				bar := renderStackedBar20(v.Open, v.Deferred, v.Closed, v.Total, theme)
				fmt.Fprintf(&sb, "%s  %5d  %s  %s  %s  %s\n",
					theme.S(theme.Blue, padRight(labelLines[0], labelColW)),
					v.Total,
					theme.S(theme.Green, fmt.Sprintf("%6d", v.Open)),
					defStr,
					theme.S(theme.Dim, fmt.Sprintf("%6d", v.Closed)),
					bar)
			} else {
				fmt.Fprintf(&sb, "%s  %5d  %s  %s  %s\n",
					theme.S(theme.Blue, padRight(labelLines[0], labelColW)),
					v.Total,
					theme.S(theme.Green, fmt.Sprintf("%6d", v.Open)),
					defStr,
					theme.S(theme.Dim, fmt.Sprintf("%6d", v.Closed)))
			}
			for _, labelLine := range labelLines[1:] {
				fmt.Fprintf(&sb, "%s%s\n", strings.Repeat(" ", minHangingIndent), theme.S(theme.Blue, labelLine))
			}
		}
	}
	sb.WriteString(theme.Rule(ruleW) + "\n")
	fmt.Fprintf(&sb, "%s\n", theme.S(theme.Dim, fmt.Sprintf("%d labels (%d keys)  ·  %s open  %s deferred  ░ closed",
		totalLabels, len(groups), theme.S(theme.Green, "█"), theme.S(theme.Yellow, "▒"))))
	if anyTrunc {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --no-trunc to display full labels.") + "\n")
	}
	return sb.String()
}

func renderStackedBar20(open, def, closed, total int, theme Theme) string {
	const cells = 20

	// Counts from a damaged database can be negative, exceed the total, or be too large to
	// multiply, and any of these would ask for a negative number of cells.
	const maxCount = math.MaxInt / (3 * cells)
	open = min(max(0, open), maxCount)
	def = min(max(0, def), maxCount)
	closed = min(max(0, closed), maxCount)
	total = min(max(total, open+def+closed), 3*maxCount)
	if total <= 0 {
		return theme.S(theme.Dim, "["+strings.Repeat("░", cells)+"]")
	}
	oCells := (open * cells) / total
	dCells := (def * cells) / total
	cCells := cells - oCells - dCells
	if open > 0 && oCells == 0 {
		oCells = 1
		if cCells > 0 {
			cCells--
		} else if dCells > 1 {
			dCells--
		}
	}
	if def > 0 && dCells == 0 {
		dCells = 1
		if cCells > 0 {
			cCells--
		} else if oCells > 1 {
			oCells--
		}
	}
	if closed > 0 && cCells == 0 {
		cCells = 1
		if oCells > 1 {
			oCells--
		} else if dCells > 1 {
			dCells--
		}
	}
	return theme.S(theme.Dim, "[") +
		theme.S(theme.Green, strings.Repeat("█", oCells)) +
		theme.S(theme.Yellow, strings.Repeat("▒", dCells)) +
		theme.S(theme.Dim, strings.Repeat("░", cCells)) +
		theme.S(theme.Dim, "]")
}

func maxIDWidth(tickets []*core.TicketView) int {
	w := 2
	for _, tv := range tickets {
		if len(tv.TicketID) > w {
			w = len(tv.TicketID)
		}
	}
	return w
}

// divergedSlotsLine returns the line that lists the slots a comment may not have taken into
// account.
func divergedSlotsLine(prefix string, slots []string, theme Theme) *fieldLine {
	return new(fieldLine).text(prefix).styled(theme.Yellow, "possibly diverged:").
		text(" ").startField().text(strings.Join(slots, ", "))
}
