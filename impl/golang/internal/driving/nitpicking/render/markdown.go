package render

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

const maxProseWidth = 96

// writeProseBlock writes a prose field (description, acceptance_criteria, or
// comment body) verbatim in piped mode or as wrapped GFM on a TTY.
func writeProseBlock(b *strings.Builder, mode Mode, raw, indent string, width int, pal Palette) {
	if mode == ModePiped {
		writeIndentedBlock(b, raw, indent)
		return
	}
	b.WriteString(RenderMarkdown(raw, indent, width, pal))
}

// RenderMarkdown parses GFM prose and renders it word-wrapped to maxWidth
// (capped at maxProseWidth), preserving indent on every line.
func RenderMarkdown(raw, indent string, maxWidth int, pal Palette) string {
	if raw == "" {
		return ""
	}
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	if norm == "" {
		return ""
	}

	limit := maxWidth
	if limit <= 0 || limit > maxProseWidth {
		limit = maxProseWidth
	}

	src := []byte(norm)
	md := goldmark.New(goldmark.WithExtensions(extension.GFM))
	doc := md.Parser().Parse(text.NewReader(src))

	r := &mdRenderer{
		src:   src,
		pal:   pal,
		limit: limit,
	}
	r.renderChildren(doc, indent, VisibleDisplayWidth(indent), false)
	return r.out.String()
}

type mdRenderer struct {
	src   []byte
	pal   Palette
	limit int
	out   strings.Builder
}

func (r *mdRenderer) childRenderer() *mdRenderer {
	return &mdRenderer{
		src:   r.src,
		pal:   r.pal,
		limit: r.limit,
	}
}

func (r *mdRenderer) renderChildren(parent ast.Node, indent string, indentCols int, tight bool) {
	wroteAny := false
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		sub := r.childRenderer()
		sub.renderBlock(child, indent, indentCols)
		if sub.out.Len() == 0 {
			continue
		}
		if wroteAny && !tight {
			r.writeBlankLine(indent)
		}
		r.out.WriteString(sub.out.String())
		wroteAny = true
	}
}

func (r *mdRenderer) writeBlankLine(indent string) {
	trimmed := strings.TrimRight(indent, " ")
	if trimmed != "" {
		r.out.WriteString(trimmed)
	}
	r.out.WriteByte('\n')
}

func (r *mdRenderer) renderBlock(node ast.Node, indent string, indentCols int) {
	switch n := node.(type) {
	case *ast.Document:
		r.renderChildren(n, indent, indentCols, false)

	case *ast.Heading:
		items := r.collectInline(n, styleSpec{bold: true})
		if len(items) == 0 {
			return
		}
		r.writeWrappedItems(items, indent, indent, indentCols)

	case *ast.Paragraph:
		items := r.collectInline(n, styleSpec{})
		r.writeWrappedItems(items, indent, indent, indentCols)

	case *ast.TextBlock:
		items := r.collectInline(n, styleSpec{})
		r.writeWrappedItems(items, indent, indent, indentCols)

	case *ast.Blockquote:
		quotePrefix := indent + r.pal.Dim("│") + " "
		r.renderChildren(n, quotePrefix, indentCols+2, false)

	case *ast.List:
		r.renderList(n, indent, indentCols)

	case *ast.FencedCodeBlock:
		r.renderCodeLines(n.Lines(), indent)

	case *ast.CodeBlock:
		r.renderCodeLines(n.Lines(), indent)

	case *ast.HTMLBlock:
		r.renderLinesWithPrefix(n.Lines(), indent)

	case *ast.ThematicBreak:
		ruleWidth := max(r.limit-indentCols, 3)
		r.out.WriteString(indent)
		r.out.WriteString(r.pal.Dim(strings.Repeat("─", ruleWidth)))
		r.out.WriteByte('\n')

	case *east.Table:
		r.renderTable(n, indent, indentCols)

	default:
		if node.HasChildren() {
			r.renderChildren(node, indent, indentCols, true)
		}
	}
}

func (r *mdRenderer) renderCodeLines(lines *text.Segments, indent string) {
	r.renderLinesWithPrefix(lines, indent+r.pal.Dim("│")+" ")
}

func (r *mdRenderer) renderLinesWithPrefix(lines *text.Segments, prefix string) {
	emptyPrefix := strings.TrimRight(prefix, " ")
	for i := range lines.Len() {
		seg := lines.At(i)
		line := strings.TrimRight(string(seg.Value(r.src)), "\n")
		if line == "" {
			r.out.WriteString(emptyPrefix)
		} else {
			r.out.WriteString(prefix)
			r.out.WriteString(line)
		}
		r.out.WriteByte('\n')
	}
}

func (r *mdRenderer) renderList(list *ast.List, indent string, indentCols int) {
	num := list.Start
	if num <= 0 {
		num = 1
	}
	wroteItem := false
	for child := list.FirstChild(); child != nil; child = child.NextSibling() {
		item, ok := child.(*ast.ListItem)
		if !ok {
			continue
		}

		marker := "• "
		if list.IsOrdered() {
			marker = fmt.Sprintf("%d. ", num)
			num++
		}
		if checked, isTask := listItemTaskState(item); isTask {
			if checked {
				marker = "[x] "
			} else {
				marker = "[ ] "
			}
		}

		markerCols := DisplayWidth(marker)
		firstIndent := indent + marker
		contIndent := indent + strings.Repeat(" ", markerCols)
		contCols := indentCols + markerCols

		itemSub := r.childRenderer()
		firstBlock := true
		wroteBlock := false
		for blk := item.FirstChild(); blk != nil; blk = blk.NextSibling() {
			if firstBlock {
				firstBlock = false
				switch b := blk.(type) {
				case *ast.Paragraph:
					items := itemSub.collectInline(b, styleSpec{})
					itemSub.writeWrappedItems(items, firstIndent, contIndent, contCols)
					wroteBlock = true
				case *ast.TextBlock:
					items := itemSub.collectInline(b, styleSpec{})
					itemSub.writeWrappedItems(items, firstIndent, contIndent, contCols)
					wroteBlock = true
				default:
					blkSub := itemSub.childRenderer()
					blkSub.renderBlock(blk, contIndent, contCols)
					itemSub.out.WriteString(strings.TrimRight(firstIndent, " "))
					itemSub.out.WriteByte('\n')
					if blkSub.out.Len() > 0 {
						itemSub.out.WriteString(blkSub.out.String())
					}
					wroteBlock = true
				}
				continue
			}

			blkSub := itemSub.childRenderer()
			blkSub.renderBlock(blk, contIndent, contCols)
			if blkSub.out.Len() == 0 {
				continue
			}
			if wroteBlock && !list.IsTight {
				itemSub.writeBlankLine(contIndent)
			}
			itemSub.out.WriteString(blkSub.out.String())
			wroteBlock = true
		}

		if itemSub.out.Len() == 0 {
			continue
		}
		if wroteItem && !list.IsTight {
			r.writeBlankLine(indent)
		}
		r.out.WriteString(itemSub.out.String())
		wroteItem = true
	}
}

func listItemTaskState(item *ast.ListItem) (checked, ok bool) {
	first := item.FirstChild()
	if first == nil {
		return false, false
	}
	cb, isCB := first.FirstChild().(*east.TaskCheckBox)
	if !isCB {
		return false, false
	}
	return cb.IsChecked, true
}

func (r *mdRenderer) renderTable(tbl *east.Table, indent string, indentCols int) {
	type cellData struct {
		items []inlineItem
		nat   int
	}
	var rows [][]cellData
	numCols := 0
	hasHeader := false

	for child := tbl.FirstChild(); child != nil; child = child.NextSibling() {
		switch rowNode := child.(type) {
		case *east.TableHeader:
			hasHeader = true
			var row []cellData
			for c := rowNode.FirstChild(); c != nil; c = c.NextSibling() {
				items := r.collectInline(c, styleSpec{bold: true})
				row = append(row, cellData{items: items, nat: singleLineWidth(items)})
			}
			numCols = max(numCols, len(row))
			rows = append(rows, row)
		case *east.TableRow:
			var row []cellData
			for c := rowNode.FirstChild(); c != nil; c = c.NextSibling() {
				items := r.collectInline(c, styleSpec{})
				row = append(row, cellData{items: items, nat: singleLineWidth(items)})
			}
			numCols = max(numCols, len(row))
			rows = append(rows, row)
		}
	}
	if numCols == 0 || len(rows) == 0 {
		return
	}

	colWidths := make([]int, numCols)
	for _, row := range rows {
		for ci, cell := range row {
			if cell.nat > colWidths[ci] {
				colWidths[ci] = cell.nat
			}
		}
	}

	sepWidth := 2 * (numCols - 1)
	avail := max(r.limit-indentCols-sepWidth, numCols*4)
	total := 0
	for _, w := range colWidths {
		total += w
	}
	if total > avail {
		minCol := max(min(6, avail/numCols), 1)
		excess := total - avail
		for excess > 0 {
			widestIdx := -1
			widestVal := minCol
			for i, w := range colWidths {
				if w > widestVal {
					widestVal = w
					widestIdx = i
				}
			}
			if widestIdx < 0 {
				break
			}
			colWidths[widestIdx]--
			excess--
		}
	}

	for ri, row := range rows {
		wrappedCells := make([][]wrappedLine, numCols)
		maxLines := 1
		for ci := range numCols {
			if ci < len(row) {
				wrappedCells[ci] = r.wrapItems(row[ci].items, colWidths[ci])
			}
			if len(wrappedCells[ci]) > maxLines {
				maxLines = len(wrappedCells[ci])
			}
		}
		for li := range maxLines {
			lastNonEmpty := -1
			for ci := range numCols {
				if li < len(wrappedCells[ci]) && wrappedCells[ci][li].styled != "" {
					lastNonEmpty = ci
				}
			}
			if lastNonEmpty < 0 {
				r.writeBlankLine(indent)
				continue
			}
			r.out.WriteString(indent)
			for ci := 0; ci <= lastNonEmpty; ci++ {
				if ci > 0 {
					r.out.WriteString("  ")
				}
				var cellText string
				var cellWidth int
				if li < len(wrappedCells[ci]) {
					cellText = wrappedCells[ci][li].styled
					cellWidth = wrappedCells[ci][li].width
				}
				r.out.WriteString(cellText)
				if ci < lastNonEmpty && cellWidth < colWidths[ci] {
					r.out.WriteString(strings.Repeat(" ", colWidths[ci]-cellWidth))
				}
			}
			r.out.WriteByte('\n')
		}
		if ri == 0 && hasHeader {
			r.out.WriteString(indent)
			for ci := range numCols {
				if ci > 0 {
					r.out.WriteString("  ")
				}
				r.out.WriteString(r.pal.Dim(strings.Repeat("─", max(colWidths[ci], 1))))
			}
			r.out.WriteByte('\n')
		}
	}
}

type styleSpec struct {
	bold   bool
	italic bool
	strike bool
	under  bool
	cyan   bool
	dim    bool
}

func (s styleSpec) apply(pal Palette, text string) string {
	if text == "" {
		return ""
	}
	out := text
	if s.cyan {
		out = pal.Cyan(out)
	} else if s.dim {
		out = pal.Dim(out)
	}
	if s.under {
		out = pal.Underline(out)
	}
	if s.strike {
		out = pal.Strikethrough(out)
	}
	if s.italic {
		out = pal.Italic(out)
	}
	if s.bold {
		out = pal.Bold(out)
	}
	return out
}

type inlineKind int

const (
	inlineWord inlineKind = iota
	inlineSpace
	inlineBreak
)

type inlineItem struct {
	kind  inlineKind
	raw   string
	style styleSpec
	width int
}

func (r *mdRenderer) collectInline(parent ast.Node, base styleSpec) []inlineItem {
	var items []inlineItem
	r.walkInline(parent, base, &items)
	return items
}

func (r *mdRenderer) walkInline(parent ast.Node, cur styleSpec, items *[]inlineItem) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		switch n := child.(type) {
		case *ast.Text:
			segText := string(n.Segment.Value(r.src))
			r.appendTextTokens(segText, cur, items)
			if n.HardLineBreak() || n.SoftLineBreak() {
				*items = append(*items, inlineItem{kind: inlineBreak})
			}

		case *ast.String:
			r.appendTextTokens(string(n.Value), cur, items)

		case *ast.CodeSpan:
			var code strings.Builder
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				t, ok := c.(*ast.Text)
				if !ok {
					continue
				}
				val := t.Segment.Value(r.src)
				if trimmed, hadNewline := bytes.CutSuffix(val, []byte("\n")); hadNewline {
					code.Write(trimmed)
					code.WriteByte(' ')
				} else {
					code.Write(val)
					if t.SoftLineBreak() || t.HardLineBreak() {
						code.WriteByte(' ')
					}
				}
			}
			codeStr := strings.ReplaceAll(code.String(), "\n", " ")
			if r.pal.color == ColorNone {
				r.appendTextTokens("`"+codeStr+"`", cur, items)
			} else {
				next := cur
				next.cyan = true
				r.appendTextTokens(codeStr, next, items)
			}

		case *ast.Emphasis:
			next := cur
			if n.Level == 2 {
				next.bold = true
			} else {
				next.italic = true
			}
			r.walkInline(n, next, items)

		case *east.Strikethrough:
			next := cur
			next.strike = true
			r.walkInline(n, next, items)

		case *ast.Link:
			linkStyle := cur
			linkStyle.under = true
			before := len(*items)
			r.walkInline(n, linkStyle, items)
			linkText := plainItemsText((*items)[before:])
			dest := string(n.Destination)
			if dest != "" && strings.TrimSpace(linkText) != dest {
				if len(*items) > 0 && (*items)[len(*items)-1].kind != inlineSpace && (*items)[len(*items)-1].kind != inlineBreak {
					*items = append(*items, inlineItem{kind: inlineSpace, raw: " ", style: cur, width: 1})
				}
				dimStyle := cur
				dimStyle.dim = true
				r.appendTextTokens("("+dest+")", dimStyle, items)
			}

		case *ast.AutoLink:
			url := string(n.URL(r.src))
			linkStyle := cur
			linkStyle.under = true
			r.appendTextTokens(url, linkStyle, items)

		case *ast.Image:
			before := len(*items)
			r.walkInline(n, cur, items)
			altText := plainItemsText((*items)[before:])
			dest := string(n.Destination)
			if dest != "" {
				if strings.TrimSpace(altText) != "" && len(*items) > 0 && (*items)[len(*items)-1].kind != inlineSpace && (*items)[len(*items)-1].kind != inlineBreak {
					*items = append(*items, inlineItem{kind: inlineSpace, raw: " ", style: cur, width: 1})
				}
				dimStyle := cur
				dimStyle.dim = true
				r.appendTextTokens("("+dest+")", dimStyle, items)
			}

		case *ast.RawHTML:
			for i := range n.Segments.Len() {
				seg := n.Segments.At(i)
				r.appendTextTokens(string(seg.Value(r.src)), cur, items)
			}

		case *east.TaskCheckBox:
			// Rendered as part of the list item marker.

		default:
			if child.HasChildren() {
				r.walkInline(child, cur, items)
			}
		}
	}
}

func (r *mdRenderer) appendTextTokens(s string, style styleSpec, items *[]inlineItem) {
	if s == "" {
		return
	}
	var word strings.Builder
	flushWord := func() {
		if word.Len() == 0 {
			return
		}
		w := word.String()
		*items = append(*items, inlineItem{
			kind:  inlineWord,
			raw:   w,
			style: style,
			width: DisplayWidth(w),
		})
		word.Reset()
	}
	for _, ch := range s {
		if ch == '\n' {
			flushWord()
			*items = append(*items, inlineItem{kind: inlineBreak})
			continue
		}
		if unicode.IsSpace(ch) {
			flushWord()
			// Collapse consecutive inline spaces to a single space token.
			if len(*items) > 0 && (*items)[len(*items)-1].kind != inlineSpace && (*items)[len(*items)-1].kind != inlineBreak {
				*items = append(*items, inlineItem{kind: inlineSpace, raw: " ", style: style, width: 1})
			}
			continue
		}
		word.WriteRune(ch)
	}
	flushWord()
}

func plainItemsText(items []inlineItem) string {
	var b strings.Builder
	for _, it := range items {
		switch it.kind {
		case inlineWord, inlineSpace:
			b.WriteString(it.raw)
		case inlineBreak:
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func singleLineWidth(items []inlineItem) int {
	w := 0
	for _, it := range items {
		switch it.kind {
		case inlineWord, inlineSpace:
			w += it.width
		case inlineBreak:
			w++
		}
	}
	return w
}

type wrappedLine struct {
	styled string
	width  int
}

func (r *mdRenderer) writeWrappedItems(items []inlineItem, firstIndent, contIndent string, contCols int) {
	avail := max(r.limit-contCols, 1)
	lines := r.wrapItems(items, avail)
	if len(lines) == 0 {
		r.out.WriteString(strings.TrimRight(firstIndent, " "))
		r.out.WriteByte('\n')
		return
	}
	for i, line := range lines {
		prefix := contIndent
		if i == 0 {
			prefix = firstIndent
		}
		if line.styled == "" {
			r.out.WriteString(strings.TrimRight(prefix, " "))
		} else {
			r.out.WriteString(prefix)
			r.out.WriteString(line.styled)
		}
		r.out.WriteByte('\n')
	}
}

func (r *mdRenderer) wrapItems(items []inlineItem, avail int) []wrappedLine {
	return wrapItemsWithPalette(items, avail, r.pal)
}

func wrapItemsWithPalette(items []inlineItem, avail int, pal Palette) []wrappedLine {
	if avail <= 0 {
		avail = 1
	}
	var lines []wrappedLine
	var cur strings.Builder
	curWidth := 0
	var pendingSpaces []inlineItem

	var run strings.Builder
	var runStyle styleSpec
	hasRun := false

	flushRun := func() {
		if !hasRun || run.Len() == 0 {
			run.Reset()
			hasRun = false
			return
		}
		cur.WriteString(runStyle.apply(pal, run.String()))
		run.Reset()
		hasRun = false
	}

	appendStyled := func(raw string, style styleSpec) {
		if hasRun && runStyle != style {
			flushRun()
		}
		if !hasRun {
			runStyle = style
			hasRun = true
		}
		run.WriteString(raw)
	}

	flushLine := func() {
		flushRun()
		lines = append(lines, wrappedLine{styled: cur.String(), width: curWidth})
		cur.Reset()
		curWidth = 0
		pendingSpaces = nil
	}

	for _, it := range items {
		switch it.kind {
		case inlineBreak:
			flushLine()

		case inlineSpace:
			if curWidth > 0 {
				pendingSpaces = append(pendingSpaces, it)
			}

		case inlineWord:
			spaceW := len(pendingSpaces)
			if curWidth > 0 && curWidth+spaceW+it.width > avail {
				flushLine()
				appendStyled(it.raw, it.style)
				curWidth = it.width
				continue
			}
			for _, sp := range pendingSpaces {
				appendStyled(sp.raw, sp.style)
				curWidth += sp.width
			}
			pendingSpaces = nil
			appendStyled(it.raw, it.style)
			curWidth += it.width
		}
	}

	if curWidth > 0 || len(lines) == 0 {
		flushRun()
		lines = append(lines, wrappedLine{styled: cur.String(), width: curWidth})
	}
	return lines
}
