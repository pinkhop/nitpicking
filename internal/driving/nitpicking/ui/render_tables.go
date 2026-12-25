package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// RenderReady renders ready tickets (TTY borderless table or piped headerless TSV).
func RenderReady(tickets []*core.TicketView, orderBy []string, trunc bool, cfg DisplayConfig, theme Theme) string {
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
		title, t := truncateDisplay(tv.Title, titleBudget, trunc)
		if t {
			anyTrunc = true
		}
		fmt.Fprintf(&sb, "%s  %s  %s\n",
			theme.S(theme.CyanBold, padRight(tv.TicketID, idWidth)),
			theme.Priority(tv.Priority),
			title)
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d ready ticket(s)%s", len(tickets), orderByFooterSuffix(orderBy))))
	if anyTrunc {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --no-trunc to display full titles.") + "\n")
	}
	return sb.String()
}

// RenderQueryList renders query list and query closable (TTY 6-col table or piped TSV).
func RenderQueryList(tickets []*core.TicketView, orderBy []string, trunc bool, emptyMsg string, cfg DisplayConfig, theme Theme) string {
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, tv := range tickets {
			fmt.Fprintf(&sb, "%s\t%s\t%s\t%t\t%t\t%s\n", tv.TicketID, tv.Priority, tv.State, tv.Ready, tv.Claimed, tv.Title)
		}
		return sb.String()
	}
	if len(tickets) == 0 {
		return theme.S(theme.Dim, emptyMsg) + "\n"
	}

	idWidth := maxIDWidth(tickets)
	titleBudget := max(14, cfg.Width-idWidth-2-3-2-8-2-3-2)

	var sb strings.Builder
	sb.WriteString(theme.S(theme.Dim, fmt.Sprintf("%s  PRI  %s  R C  TITLE", padRight("ID", idWidth), padRight("STATE", 8))) + "\n")
	anyTrunc := false
	for _, tv := range tickets {
		title, t := truncateDisplay(tv.Title, titleBudget, trunc)
		if t {
			anyTrunc = true
		}
		idStyled := theme.S(theme.CyanBold, padRight(tv.TicketID, idWidth))
		titleStyled := title
		if tv.State == crdt.StateClosed {
			idStyled = theme.S(theme.Cyan, padRight(tv.TicketID, idWidth))
			titleStyled = theme.S(theme.Dim, title)
		}
		rGlyph := theme.S(theme.Dim, "-")
		if tv.Ready {
			rGlyph = theme.S(theme.GreenBold, "✓")
		}
		cGlyph := theme.S(theme.Dim, "-")
		if tv.Claimed {
			cGlyph = theme.S(theme.MagentaBold, "●")
		}
		fmt.Fprintf(&sb, "%s  %s  %s  %s %s  %s\n",
			idStyled,
			theme.Priority(tv.Priority),
			theme.StatePadded(tv.State, 8),
			rGlyph,
			cGlyph,
			titleStyled)
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d ticket(s)  ·  R: ✓ ready, C: ● claimed%s", len(tickets), orderByFooterSuffix(orderBy))))
	if anyTrunc {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --no-trunc to display full titles.") + "\n")
	}
	return sb.String()
}

// RenderClaimList renders active local claims (two-line ledger on TTY, TSV when piped).
func RenderClaimList(tickets []*core.TicketView, orderBy []string, now time.Time, cfg DisplayConfig, theme Theme) string {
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
		fmt.Fprintf(&sb, "%s  %s  %s  %s\n",
			theme.S(theme.CyanBold, padRight(tv.TicketID, idWidth)),
			theme.Priority(tv.Priority),
			theme.StatePadded(tv.State, 8),
			tv.Title)
		ts := formatUTCSecond(*tv.ClaimedAtMS)
		age := formatRelativeAge(*tv.ClaimedAtMS, now)
		fmt.Fprintf(&sb, "  %s %s %s %s\n",
			theme.S(theme.MagentaBold, "●"),
			theme.S(theme.Dim, "claimed by"),
			theme.S(theme.WhiteBold, *tv.ClaimAuthor),
			theme.S(theme.Dim, fmt.Sprintf("· %s (%s)", ts, age)))
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d active local claim(s)  ·  claim tokens redacted%s", len(tickets), orderByFooterSuffix(orderBy))))
	sb.WriteString(theme.S(theme.Dim, "Hint: To release a stuck claim without its token, run:\n      nitpicking claim break <ticket_id>") + "\n")
	return sb.String()
}

// RenderQueryBlocked renders query blocked (two-line sub-rows on TTY, TSV when piped).
func RenderQueryBlocked(tickets []*core.TicketView, orderBy []string, trunc bool, cfg DisplayConfig, theme Theme) string {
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
		title, t := truncateDisplay(tv.Title, titleBudget, trunc)
		if t {
			anyTrunc = true
		}
		cGlyph := theme.S(theme.Dim, "-")
		if tv.Claimed {
			cGlyph = theme.S(theme.MagentaBold, "●")
		}
		fmt.Fprintf(&sb, "%s  %s  %s  %s\n",
			theme.S(theme.CyanBold, padRight(tv.TicketID, idWidth)),
			theme.Priority(tv.Priority),
			cGlyph,
			title)
		if len(tv.DirectBlockerIDs) > 0 {
			fmt.Fprintf(&sb, "  %s    %s\n", theme.S(theme.Red, "direct:"), formatCyanIDList(tv.DirectBlockerIDs, theme))
		}
		if len(tv.InheritedBlockerIDs) > 0 {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Yellow, "inherited:"), formatCyanIDList(tv.InheritedBlockerIDs, theme))
		}
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d blocked ticket(s)  ·  ● claimed%s", len(tickets), orderByFooterSuffix(orderBy))))
	if anyTrunc {
		sb.WriteString(theme.S(theme.Dim, "Hint: Pass --no-trunc to display full titles.") + "\n")
	}
	sb.WriteString(theme.S(theme.Dim, "Hint: Inherited blockers come from open ancestor tickets in the hierarchy.") + "\n")
	return sb.String()
}

// RenderQuerySearch renders query search hits.
func RenderQuerySearch(hits []core.QuerySearchHit, query string, includeComments bool, cfg DisplayConfig, theme Theme) string {
	if !cfg.IsTTY {
		var sb strings.Builder
		for _, h := range hits {
			tv := h.Ticket
			fmt.Fprintf(&sb, "%s\t%s\t%s\t%t\t%t\t%s\t%t\t%s\n",
				tv.TicketID, tv.Priority, tv.State, tv.Ready, tv.Claimed, tv.Author, h.MatchedAuthor, tv.Title)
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
		rGlyph := theme.S(theme.Dim, "-")
		if tv.Ready {
			rGlyph = theme.S(theme.GreenBold, "✓")
		}
		cGlyph := theme.S(theme.Dim, "-")
		if tv.Claimed {
			cGlyph = theme.S(theme.MagentaBold, "●")
		}
		fmt.Fprintf(&sb, "%s  %s  %s  %s %s  %s\n",
			theme.S(theme.CyanBold, padRight(tv.TicketID, idWidth)),
			theme.Priority(tv.Priority),
			theme.StatePadded(tv.State, 8),
			rGlyph, cGlyph,
			highlightSearchMatch(tv.Title, query, theme))
		if strings.Contains(strings.ToLower(tv.Description), qFold) {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "description:"), excerptAroundMatch(tv.Description, query, max(30, cfg.Width-16), theme))
		}
		if strings.Contains(strings.ToLower(tv.AcceptanceCriteria), qFold) {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "acceptance_criteria:"), excerptAroundMatch(tv.AcceptanceCriteria, query, max(30, cfg.Width-24), theme))
		}
		if includeComments {
			for _, c := range tv.Comments {
				if strings.Contains(strings.ToLower(c.Body), qFold) {
					fmt.Fprintf(&sb, "  %s     %s\n", theme.S(theme.Dim, "comment:"), excerptAroundMatch(c.Body, query, max(30, cfg.Width-16), theme))
					break
				}
			}
		}
		if h.MatchedAuthor {
			fmt.Fprintf(&sb, "  %s      %s\n", theme.S(theme.Dim, "author:"), highlightSearchMatch(tv.Author, query, theme))
		}
	}
	fmt.Fprintf(&sb, "\n%s\n", theme.S(theme.Dim, fmt.Sprintf("%d matching ticket(s)  ·  R: ✓ ready, C: ● claimed", len(hits))))
	return sb.String()
}

// RenderCommentSearch renders comment search hits.
func RenderCommentSearch(matches []core.CommentMatch, query string, cfg DisplayConfig, theme Theme) string {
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
		authorOut := theme.S(theme.WhiteBold, m.Comment.Author)
		if m.MatchedAuthor {
			authorOut = highlightSearchMatch(m.Comment.Author, query, theme)
		}
		ts := formatUTCSecond(m.Comment.CreatedAtMS)
		tail := fmt.Sprintf("· %s · %s", ts, m.Comment.CommentID)
		headerLen := len(m.TicketID) + 2 + utf8.RuneCountInString(m.Comment.Author) + 1 + utf8.RuneCountInString(tail)
		if headerLen > cfg.Width {
			fmt.Fprintf(&sb, "%s  %s %s\n  %s\n",
				theme.S(theme.CyanBold, m.TicketID), authorOut,
				theme.S(theme.Dim, fmt.Sprintf("· %s", ts)),
				theme.S(theme.Dim, fmt.Sprintf("· %s", m.Comment.CommentID)))
		} else {
			fmt.Fprintf(&sb, "%s  %s %s\n",
				theme.S(theme.CyanBold, m.TicketID), authorOut, theme.S(theme.Dim, tail))
		}
		if len(m.Comment.PossiblyDivergedSlots) > 0 {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Yellow, "possibly diverged:"), strings.Join(m.Comment.PossiblyDivergedSlots, ", "))
		}
		fmt.Fprintf(&sb, "  %s\n", excerptAroundMatch(m.Comment.Body, query, max(30, cfg.Width-4), theme))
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
			for _, v := range g.Values {
				fmt.Fprintf(&sb, "%s:%s\t%d\t%d\t%d\t%d\n", g.Key, v.Value, v.Total, v.Open, v.Deferred, v.Closed)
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
			kv := g.Key + ":" + v.Value
			disp, t := truncateDisplay(kv, labelColW, trunc)
			if t {
				anyTrunc = true
			}
			defStr := fmt.Sprintf("%5d", v.Deferred)
			if v.Deferred == 0 {
				defStr = theme.S(theme.Dim, defStr)
			} else {
				defStr = theme.S(theme.Yellow, defStr)
			}
			if showDist {
				bar := renderStackedBar20(v.Open, v.Deferred, v.Closed, v.Total, theme)
				fmt.Fprintf(&sb, "%s  %5d  %s  %s  %s  %s\n",
					theme.S(theme.Blue, padRight(disp, labelColW)),
					v.Total,
					theme.S(theme.Green, fmt.Sprintf("%6d", v.Open)),
					defStr,
					theme.S(theme.Dim, fmt.Sprintf("%6d", v.Closed)),
					bar)
			} else {
				fmt.Fprintf(&sb, "%s  %5d  %s  %s  %s\n",
					theme.S(theme.Blue, padRight(disp, labelColW)),
					v.Total,
					theme.S(theme.Green, fmt.Sprintf("%6d", v.Open)),
					defStr,
					theme.S(theme.Dim, fmt.Sprintf("%6d", v.Closed)))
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

func formatCyanIDList(ids []string, theme Theme) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = theme.S(theme.Cyan, id)
	}
	return strings.Join(parts, ", ")
}
