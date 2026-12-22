package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	extast "github.com/yuin/goldmark/extension/ast"
)

const (
	tableColumnGap      = 2
	tableCellPadding    = 1
	tableMinColumnWidth = 3
	tableHeaderSepChar  = "━"
	tableBodySepChar    = "─"
)

type tableColumnKind int

const (
	tableColUnknown tableColumnKind = iota
	tableColCompact
	tableColNarrative
	tableColTokenHeavy
)

type tableColumnMetrics struct {
	maxWidth         int
	headerTokenWidth int
	bodyTokenWidth   int
	kind             tableColumnKind
}

type tableCell struct {
	lines []mdLine
}

func (c tableCell) plainText() string {
	parts := make([]string, 0, len(c.lines))
	for _, l := range c.lines {
		parts = append(parts, strings.TrimSpace(l.plainText()))
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func (c tableCell) displayWidth() int {
	maxW := 0
	for _, l := range c.lines {
		if w := lipgloss.Width(strings.TrimSpace(l.plainText())); w > maxW {
			maxW = w
		}
	}
	return maxW
}

func (r *mdTTYRenderer) renderTable(tbl *extast.Table, indent string) {
	var header []tableCell
	var bodyRows [][]tableCell
	var alignments []extast.Alignment

	for rowNode := tbl.FirstChild(); rowNode != nil; rowNode = rowNode.NextSibling() {
		var row []tableCell
		var rowAlign []extast.Alignment
		for cellNode := rowNode.FirstChild(); cellNode != nil; cellNode = cellNode.NextSibling() {
			if tc, ok := cellNode.(*extast.TableCell); ok {
				rowAlign = append(rowAlign, tc.Alignment)
			} else {
				rowAlign = append(rowAlign, extast.AlignNone)
			}
			lines := r.collectInlineLines(cellNode, mdInlineStyle{})
			row = append(row, tableCell{lines: trimTableCellLines(lines)})
		}
		if _, isHeader := rowNode.(*extast.TableHeader); isHeader && len(header) == 0 {
			header = row
			alignments = rowAlign
		} else {
			bodyRows = append(bodyRows, row)
		}
	}

	colCount := len(header)
	for _, row := range bodyRows {
		if len(row) > colCount {
			colCount = len(row)
		}
	}
	if colCount == 0 {
		return
	}

	header = normalizeTableRow(header, colCount)
	for i := range bodyRows {
		bodyRows[i] = normalizeTableRow(bodyRows[i], colCount)
	}
	for len(alignments) < colCount {
		alignments = append(alignments, extast.AlignNone)
	}

	metrics := collectTableColumnMetrics(header, bodyRows, colCount)
	indentW := lipgloss.Width(indent)
	reserved := indentW + max(0, colCount-1)*tableColumnGap + colCount*tableCellPadding*2
	availTableW := r.contentWidth - reserved

	colWidths, ok := computeTableColumnWidths(metrics, availTableW)
	if !ok {
		if len(bodyRows) > 0 {
			r.renderTableKeyValueFallback(header, bodyRows, indent)
			return
		}
		r.renderTablePipeFallback(header, indent)
		return
	}

	headerBase := mdInlineStyle{base: mdBaseTableHeader, bold: true}
	r.renderTableRow(header, colWidths, alignments, headerBase, indent)
	r.writeLine(indent, r.renderTableSeparator(colWidths, tableHeaderSepChar))

	for i, row := range bodyRows {
		r.renderTableRow(row, colWidths, alignments, mdInlineStyle{}, indent)
		if i+1 < len(bodyRows) {
			r.writeLine(indent, r.renderTableSeparator(colWidths, tableBodySepChar))
		}
	}
}

func trimTableCellLines(lines []mdLine) []mdLine {
	if len(lines) == 0 {
		return []mdLine{{}}
	}
	out := make([]mdLine, 0, len(lines))
	for _, l := range lines {
		trimmed := trimLineSpaces(l)
		out = append(out, trimmed)
	}
	return out
}

func trimLineSpaces(l mdLine) mdLine {
	if len(l) == 0 {
		return nil
	}
	res := make(mdLine, len(l))
	copy(res, l)
	for len(res) > 0 {
		res[0].text = strings.TrimLeft(res[0].text, " \t")
		if res[0].text == "" {
			res = res[1:]
		} else {
			break
		}
	}
	for len(res) > 0 {
		last := len(res) - 1
		res[last].text = strings.TrimRight(res[last].text, " \t")
		if res[last].text == "" {
			res = res[:last]
		} else {
			break
		}
	}
	return res
}

func normalizeTableRow(row []tableCell, colCount int) []tableCell {
	if len(row) > colCount {
		return row[:colCount]
	}
	for len(row) < colCount {
		row = append(row, tableCell{lines: []mdLine{{}}})
	}
	return row
}

func longestTokenWidth(s string) int {
	best := 0
	for _, tok := range strings.Fields(s) {
		if w := lipgloss.Width(tok); w > best {
			best = w
		}
	}
	return best
}

func collectTableColumnMetrics(header []tableCell, rows [][]tableCell, colCount int) []tableColumnMetrics {
	metrics := make([]tableColumnMetrics, 0, colCount)
	for col := range colCount {
		hdrCell := header[col]
		hdrPlain := hdrCell.plainText()
		hdrTokW := longestTokenWidth(hdrPlain)
		maxW := hdrCell.displayWidth()

		bodyTokW := 0
		bodyTokCount := 0
		longBodyTokCount := 0
		totalWords := 0
		totalCells := 0
		totalCellW := 0

		for _, row := range rows {
			cell := row[col]
			if cw := cell.displayWidth(); cw > maxW {
				maxW = cw
			}
			plain := cell.plainText()
			words := strings.Fields(plain)
			for _, tok := range words {
				tw := lipgloss.Width(tok)
				if tw > bodyTokW {
					bodyTokW = tw
				}
				if tw >= 20 {
					longBodyTokCount++
				}
			}
			if len(words) > 0 {
				bodyTokCount += len(words)
				totalWords += len(words)
				totalCells++
				totalCellW += lipgloss.Width(plain)
			}
		}

		var avgWords, avgCellW float64
		if totalCells == 0 {
			avgWords = float64(len(strings.Fields(hdrPlain)))
			avgCellW = float64(lipgloss.Width(hdrPlain))
		} else {
			avgWords = float64(totalWords) / float64(totalCells)
			avgCellW = float64(totalCellW) / float64(totalCells)
		}

		var kind tableColumnKind
		switch {
		case longBodyTokCount > 0 && longBodyTokCount >= max(0, bodyTokCount-longBodyTokCount):
			kind = tableColTokenHeavy
		case avgWords >= 4.0 || avgCellW >= 28.0:
			kind = tableColNarrative
		default:
			kind = tableColCompact
		}

		metrics = append(metrics, tableColumnMetrics{
			maxWidth:         maxW,
			headerTokenWidth: hdrTokW,
			bodyTokenWidth:   bodyTokW,
			kind:             kind,
		})
	}
	return metrics
}

func preferredTableColumnFloor(m tableColumnMetrics) int {
	var target int
	switch m.kind {
	case tableColNarrative, tableColTokenHeavy:
		target = 16
	case tableColCompact, tableColUnknown:
		target = max(m.headerTokenWidth, min(m.bodyTokenWidth, 16))
	}
	return min(max(target, tableMinColumnWidth), max(m.maxWidth, tableMinColumnWidth))
}

func computeTableColumnWidths(metrics []tableColumnMetrics, availWidth int) ([]int, bool) {
	colCount := len(metrics)
	if availWidth < colCount*tableMinColumnWidth {
		return nil, false
	}

	widths := make([]int, colCount)
	floors := make([]int, colCount)
	totalW := 0
	floorTotal := 0
	for i, m := range metrics {
		widths[i] = max(m.maxWidth, tableMinColumnWidth)
		floors[i] = preferredTableColumnFloor(m)
		totalW += widths[i]
		floorTotal += floors[i]
	}

	if floorTotal > availWidth {
		minimums := make([]int, colCount)
		for i := range minimums {
			minimums[i] = tableMinColumnWidth
		}
		shrinkTableColumns(floors, minimums, metrics, floorTotal-availWidth)
	}

	if totalW > availWidth {
		rem := shrinkTableColumns(widths, floors, metrics, totalW-availWidth)
		if rem > 0 {
			return nil, false
		}
	}
	return widths, true
}

func shrinkTableColumns(widths, floors []int, metrics []tableColumnMetrics, amount int) int {
	for _, kind := range []tableColumnKind{tableColTokenHeavy, tableColNarrative, tableColCompact} {
		slackTotal := 0
		maxSlack := 0
		for i, w := range widths {
			if metrics[i].kind != kind {
				continue
			}
			slack := max(0, w-floors[i])
			slackTotal += slack
			if slack > maxSlack {
				maxSlack = slack
			}
		}
		toRemove := min(amount, slackTotal)
		if toRemove == 0 {
			continue
		}

		low, high := 0, maxSlack
		for low < high {
			capVal := low + (high-low)/2
			removed := 0
			for i, w := range widths {
				if metrics[i].kind != kind {
					continue
				}
				removed += max(0, max(0, w-floors[i])-capVal)
			}
			if removed > toRemove {
				low = capVal + 1
			} else {
				high = capVal
			}
		}

		capVal := low
		removed := 0
		for i := range widths {
			if metrics[i].kind != kind {
				continue
			}
			red := max(0, max(0, widths[i]-floors[i])-capVal)
			widths[i] -= red
			removed += red
		}

		rem := toRemove - removed
		for i := range widths {
			if rem == 0 {
				break
			}
			if metrics[i].kind == kind && max(0, widths[i]-floors[i]) == capVal {
				widths[i]--
				rem--
			}
		}

		amount -= toRemove
		if amount == 0 {
			break
		}
	}
	return amount
}

func (r *mdTTYRenderer) renderTableSeparator(colWidths []int, sepChar string) string {
	gap := strings.Repeat(" ", tableColumnGap)
	segs := make([]string, len(colWidths))
	for i, w := range colWidths {
		segs[i] = strings.Repeat(sepChar, w+tableCellPadding*2)
	}
	return r.theme.S(r.theme.MDTableRule, strings.Join(segs, gap))
}

func (r *mdTTYRenderer) renderTableRow(
	row []tableCell,
	colWidths []int,
	alignments []extast.Alignment,
	rowBaseStyle mdInlineStyle,
	indent string,
) {
	wrapped := make([][]string, len(colWidths))
	rowHeight := 1
	for col, w := range colWidths {
		cell := row[col]
		var cellLines []string
		for _, l := range cell.lines {
			styledSpans := applyBaseStyleToSpans(l, rowBaseStyle)
			cellLines = append(cellLines, wrapStyledSpans(styledSpans, w, w, rowBaseStyle, r.theme)...)
		}
		if len(cellLines) == 0 {
			cellLines = []string{""}
		}
		wrapped[col] = cellLines
		if len(cellLines) > rowHeight {
			rowHeight = len(cellLines)
		}
	}

	cellPad := strings.Repeat(" ", tableCellPadding)
	colGap := strings.Repeat(" ", tableColumnGap)

	for lineIdx := range rowHeight {
		lastVisible := -1
		for col := len(colWidths) - 1; col >= 0; col-- {
			if lineIdx < len(wrapped[col]) && lipgloss.Width(wrapped[col][lineIdx]) > 0 {
				lastVisible = col
				break
			}
		}
		if lastVisible < 0 {
			r.writeLine(indent, "")
			continue
		}

		var sb strings.Builder
		for col := 0; col <= lastVisible; col++ {
			if col > 0 {
				sb.WriteString(colGap)
			}
			var val string
			if lineIdx < len(wrapped[col]) {
				val = wrapped[col][lineIdx]
			}
			visW := lipgloss.Width(val)
			rem := max(0, colWidths[col]-visW)
			var leftPad, rightPad int
			switch alignments[col] {
			case extast.AlignCenter:
				leftPad = rem / 2
				rightPad = rem - leftPad
			case extast.AlignRight:
				leftPad = rem
			case extast.AlignLeft, extast.AlignNone:
				rightPad = rem
			}
			sb.WriteString(cellPad)
			if leftPad > 0 {
				sb.WriteString(strings.Repeat(" ", leftPad))
			}
			sb.WriteString(val)
			if col < lastVisible {
				if rightPad > 0 {
					sb.WriteString(strings.Repeat(" ", rightPad))
				}
				sb.WriteString(cellPad)
			}
		}
		r.writeLine(indent, sb.String())
	}
}

func applyBaseStyleToSpans(spans []mdSpan, base mdInlineStyle) []mdSpan {
	if base.isPlain() {
		return spans
	}
	out := make([]mdSpan, len(spans))
	for i, sp := range spans {
		st := sp.style
		if st.base == mdBaseNone {
			st.base = base.base
		}
		if base.bold {
			st.bold = true
		}
		if base.italic {
			st.italic = true
		}
		if base.underline {
			st.underline = true
		}
		out[i] = mdSpan{text: sp.text, style: st}
	}
	return out
}

func (r *mdTTYRenderer) renderTableKeyValueFallback(header []tableCell, rows [][]tableCell, indent string) {
	sepWidth := max(10, min(40, r.contentWidth-lipgloss.Width(indent)))
	for ri, row := range rows {
		if ri > 0 {
			r.writeLine(indent, r.theme.S(r.theme.MDTableRule, strings.Repeat(tableBodySepChar, sepWidth)))
		}
		for col := range header {
			key := header[col].plainText()
			if key == "" {
				key = "-"
			}
			var spans []mdSpan
			spans = append(spans, mdSpan{
				text:  key + ":",
				style: mdInlineStyle{base: mdBaseTableHeader, bold: true},
			})
			valLines := row[col].lines
			if len(valLines) > 0 && len(valLines[0]) > 0 {
				spans = append(spans, mdSpan{text: " "})
				spans = append(spans, valLines[0]...)
			}
			r.writeWrappedSpans(indent, indent+"  ", spans, mdInlineStyle{})
			for li := 1; li < len(valLines); li++ {
				r.writeWrappedSpans(indent+"  ", indent+"  ", valLines[li], mdInlineStyle{})
			}
		}
	}
}

func (r *mdTTYRenderer) renderTablePipeFallback(header []tableCell, indent string) {
	parts := make([]string, len(header))
	for i, c := range header {
		parts[i] = c.plainText()
	}
	line := "| " + strings.Join(parts, " | ") + " |"
	r.writeWrappedSpans(indent, indent, []mdSpan{{text: line}}, mdInlineStyle{})
}
