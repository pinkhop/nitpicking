package ui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// RenderMarkdown renders GFM prose for TTY display with 96-col wrap cap,
// preserved single line breaks, visible link URLs, and literal <placeholder> text.
// When !cfg.IsTTY, it returns src verbatim without wrapping.
func RenderMarkdown(src string, cfg DisplayConfig, theme Theme, basePrefix, blankLine string) string {
	if src == "" {
		return ""
	}
	if !cfg.IsTTY {
		// Piped: verbatim unwrapped UTF-8 with basePrefix on each line if non-empty.
		if basePrefix == "" {
			return src
		}
		lines := strings.Split(strings.TrimRight(src, "\n"), "\n")
		for i, l := range lines {
			if l == "" {
				lines[i] = blankLine
			} else {
				lines[i] = basePrefix + l
			}
		}
		return strings.Join(lines, "\n") + "\n"
	}

	md := goldmark.New(goldmark.WithExtensions(extension.GFM))
	srcBytes := []byte(src)
	doc := md.Parser().Parse(text.NewReader(srcBytes))

	wrapWidth := max(40, min(cfg.Width, 96))
	contentWidth := max(20, wrapWidth-lipgloss.Width(basePrefix))

	r := &mdTTYRenderer{
		src:          srcBytes,
		theme:        theme,
		basePrefix:   basePrefix,
		blankLine:    blankLine,
		contentWidth: contentWidth,
	}
	r.renderBlocks(doc, "")
	return r.buf.String()
}

type mdTTYRenderer struct {
	src          []byte
	theme        Theme
	basePrefix   string
	blankLine    string
	contentWidth int
	buf          strings.Builder
}

func (r *mdTTYRenderer) writeLine(indent, line string) {
	if line == "" && indent == "" {
		r.buf.WriteString(r.blankLine)
		r.buf.WriteByte('\n')
		return
	}
	r.buf.WriteString(r.basePrefix)
	r.buf.WriteString(indent)
	r.buf.WriteString(line)
	r.buf.WriteByte('\n')
}

func (r *mdTTYRenderer) writeBlank() {
	r.buf.WriteString(r.blankLine)
	r.buf.WriteByte('\n')
}

func (r *mdTTYRenderer) renderBlocks(parent ast.Node, indent string) {
	first := true
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		if !first {
			if _, ok := n.(*ast.List); ok {
				if _, prevList := n.PreviousSibling().(*ast.List); !prevList {
					r.writeBlank()
				}
			} else {
				r.writeBlank()
			}
		}
		first = false

		switch node := n.(type) {
		case *ast.Heading:
			inline := r.collectInline(node)
			r.writeWrapped(indent, indent, r.theme.S(r.theme.HeadingMD, inline))
		case *ast.Paragraph, *ast.TextBlock:
			r.renderInlineParagraph(node, indent, indent)
		case *ast.FencedCodeBlock:
			r.renderCodeLines(node.Lines(), indent)
		case *ast.CodeBlock:
			r.renderCodeLines(node.Lines(), indent)
		case *ast.Blockquote:
			r.renderBlocks(node, indent+"│ ")
		case *ast.List:
			r.renderList(node, indent)
		case *ast.ThematicBreak:
			r.writeLine(indent, r.theme.S(r.theme.Dim, strings.Repeat("─", min(40, r.contentWidth))))
		case *ast.HTMLBlock:
			// Render raw HTML-like lines literally (e.g. <ticket_id>) instead of stripping.
			for i := range node.Lines().Len() {
				seg := node.Lines().At(i)
				line := strings.TrimRight(string(seg.Value(r.src)), "\r\n")
				r.writeWrapped(indent, indent, line)
			}
		case *extast.Table:
			r.renderTable(node, indent)
		default:
			if node.HasChildren() {
				r.renderBlocks(node, indent)
			}
		}
	}
}

func (r *mdTTYRenderer) renderCodeLines(lines *text.Segments, indent string) {
	for i := range lines.Len() {
		seg := lines.At(i)
		line := strings.TrimRight(string(seg.Value(r.src)), "\r\n")
		if line == "" {
			if indent == "" {
				r.writeBlank()
			} else {
				r.writeLine(strings.TrimRight(indent, " "), "")
			}
			continue
		}
		r.writeLine(indent+"  ", r.theme.S(r.theme.CodeMD, line))
	}
}

func (r *mdTTYRenderer) renderList(list *ast.List, indent string) {
	idx := list.Start
	if idx == 0 {
		idx = 1
	}
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		li, ok := item.(*ast.ListItem)
		if !ok {
			continue
		}
		marker := "- "
		if list.IsOrdered() {
			marker = fmt.Sprintf("%d. ", idx)
			idx++
		}
		hangIndent := indent + strings.Repeat(" ", utf8.RuneCountInString(marker))
		firstChild := li.FirstChild()
		if firstChild == nil {
			r.writeLine(indent, marker)
			continue
		}
		if p, ok := firstChild.(*ast.Paragraph); ok {
			r.renderInlineParagraph(p, indent+marker, hangIndent)
		} else if tb, ok := firstChild.(*ast.TextBlock); ok {
			r.renderInlineParagraph(tb, indent+marker, hangIndent)
		} else {
			r.writeLine(indent, marker)
			r.renderBlocks(li, hangIndent)
			continue
		}
		for sib := firstChild.NextSibling(); sib != nil; sib = sib.NextSibling() {
			switch s := sib.(type) {
			case *ast.List:
				r.renderList(s, hangIndent)
			case *ast.Paragraph, *ast.TextBlock:
				r.renderInlineParagraph(s, hangIndent, hangIndent)
			default:
				r.renderBlocks(li, hangIndent)
			}
		}
	}
}

func (r *mdTTYRenderer) renderInlineParagraph(node ast.Node, firstIndent, contIndent string) {
	raw := r.collectInlineWithBreaks(node)
	logicalLines := strings.Split(raw, "\n")
	for i, l := range logicalLines {
		ind := contIndent
		if i == 0 {
			ind = firstIndent
		}
		r.writeWrapped(ind, contIndent, l)
	}
}

func (r *mdTTYRenderer) writeWrapped(firstIndent, contIndent, textLine string) {
	availFirst := max(15, r.contentWidth-utf8.RuneCountInString(firstIndent))
	availCont := max(15, r.contentWidth-utf8.RuneCountInString(contIndent))

	wrapped := wrapPreservingWords(textLine, availFirst, availCont)
	for i, wl := range wrapped {
		if i == 0 {
			r.writeLine(firstIndent, wl)
		} else {
			r.writeLine(contIndent, wl)
		}
	}
}

func (r *mdTTYRenderer) collectInline(node ast.Node) string {
	return strings.ReplaceAll(r.collectInlineWithBreaks(node), "\n", " ")
}

func (r *mdTTYRenderer) collectInlineWithBreaks(node ast.Node) string {
	var sb strings.Builder
	for c := node.FirstChild(); c != nil; c = c.NextSibling() {
		switch n := c.(type) {
		case *ast.Text:
			sb.Write(n.Segment.Value(r.src))
			if n.SoftLineBreak() || n.HardLineBreak() {
				sb.WriteByte('\n')
			}
		case *ast.String:
			sb.Write(n.Value)
		case *ast.CodeSpan:
			sb.WriteByte('`')
			sb.WriteString(r.collectInline(n))
			sb.WriteByte('`')
		case *ast.RawHTML:
			for i := range n.Segments.Len() {
				seg := n.Segments.At(i)
				sb.Write(seg.Value(r.src))
			}
		case *ast.Link:
			label := r.collectInline(n)
			dest := string(n.Destination)
			if label == "" || label == dest {
				sb.WriteString(dest)
			} else {
				fmt.Fprintf(&sb, "%s (%s)", label, dest)
			}
		case *ast.AutoLink:
			sb.Write(n.URL(r.src))
		case *extast.TaskCheckBox:
			if n.IsChecked {
				sb.WriteString("[x] ")
			} else {
				sb.WriteString("[ ] ")
			}
		default:
			if n.HasChildren() {
				sb.WriteString(r.collectInlineWithBreaks(n))
			}
		}
	}
	return sb.String()
}

func (r *mdTTYRenderer) renderTable(tbl *extast.Table, indent string) {
	var rows [][]string
	for rowNode := tbl.FirstChild(); rowNode != nil; rowNode = rowNode.NextSibling() {
		var row []string
		for cell := rowNode.FirstChild(); cell != nil; cell = cell.NextSibling() {
			row = append(row, strings.TrimSpace(r.collectInline(cell)))
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return
	}
	cols := len(rows[0])
	widths := make([]int, cols)
	for _, row := range rows {
		for i := 0; i < cols && i < len(row); i++ {
			if w := utf8.RuneCountInString(row[i]); w > widths[i] {
				widths[i] = w
			}
		}
	}
	for ri, row := range rows {
		var parts []string
		for i := range cols {
			val := ""
			if i < len(row) {
				val = row[i]
			}
			pad := max(0, widths[i]-utf8.RuneCountInString(val))
			parts = append(parts, val+strings.Repeat(" ", pad))
		}
		r.writeLine(indent, strings.Join(parts, "  "))
		if ri == 0 {
			var sep []string
			for i := range cols {
				sep = append(sep, strings.Repeat("─", widths[i]))
			}
			r.writeLine(indent, r.theme.S(r.theme.Dim, strings.Join(sep, "  ")))
		}
	}
}

func wrapPreservingWords(s string, firstWidth, contWidth int) []string {
	if s == "" {
		return []string{""}
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := ""
	limit := firstWidth
	for _, w := range words {
		if cur == "" {
			cur = w
			continue
		}
		if utf8.RuneCountInString(cur)+1+utf8.RuneCountInString(w) <= limit {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
			limit = contWidth
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}
