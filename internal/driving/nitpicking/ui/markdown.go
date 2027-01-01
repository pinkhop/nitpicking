package ui

import (
	"fmt"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// RenderMarkdown renders GFM prose for TTY display using Codex-style layout,
// full available TTY width, depth-prefixed headings, ANSI-styled inline spans,
// hanging-indent lists, and width-aware row-ruled tables.
// On a TTY, it escapes control and bidirectional characters in src but keeps its line breaks.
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
	srcBytes := []byte(sanitizeProse(src))
	doc := md.Parser().Parse(text.NewReader(srcBytes))

	wrapWidth := max(40, cfg.Width)
	contentWidth := max(20, wrapWidth-displayWidth(basePrefix))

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
			r.writeBlank()
		}
		first = false
		r.renderBlock(n, indent)
	}
}

func (r *mdTTYRenderer) renderBlock(n ast.Node, indent string) {
	switch node := n.(type) {
	case *ast.Heading:
		r.renderHeading(node, indent)
	case *ast.Paragraph, *ast.TextBlock:
		r.renderInlineParagraph(node, indent, indent, mdInlineStyle{})
	case *ast.FencedCodeBlock:
		r.renderCodeLines(node.Lines(), indent)
	case *ast.CodeBlock:
		r.renderCodeLines(node.Lines(), indent)
	case *ast.Blockquote:
		quotePrefix := r.theme.S(r.theme.MDQuote, "> ")
		r.renderBlocks(node, indent+quotePrefix)
	case *ast.List:
		r.renderList(node, indent)
	case *ast.ThematicBreak:
		avail := max(10, r.contentWidth-displayWidth(indent))
		r.writeLine(indent, r.theme.S(r.theme.Dim, strings.Repeat("─", min(40, avail))))
	case *ast.HTMLBlock:
		// Render raw HTML-like lines literally (e.g. <ticket_id>) instead of stripping.
		for i := range node.Lines().Len() {
			seg := node.Lines().At(i)
			line := strings.TrimRight(string(seg.Value(r.src)), "\r\n")
			r.writeWrappedSpans(indent, indent, []mdSpan{{text: line}}, mdInlineStyle{})
		}
	case *extast.Table:
		r.renderTable(node, indent)
	default:
		if node.HasChildren() {
			r.renderBlocks(node, indent)
		}
	}
}

func (r *mdTTYRenderer) headingStyle(level int) mdInlineStyle {
	switch level {
	case 1:
		return mdInlineStyle{base: mdBaseH1, bold: true, underline: true}
	case 2:
		return mdInlineStyle{base: mdBaseH2, bold: true}
	case 3:
		return mdInlineStyle{base: mdBaseH3, bold: true, italic: true}
	default:
		return mdInlineStyle{base: mdBaseH4, italic: true}
	}
}

func (r *mdTTYRenderer) renderHeading(node *ast.Heading, indent string) {
	base := r.headingStyle(node.Level)
	prefix := strings.Repeat("#", max(1, node.Level)) + " "
	lines := r.collectInlineLines(node, base)
	var spans []mdSpan
	spans = append(spans, mdSpan{text: prefix, style: base})
	for i, l := range lines {
		if i > 0 {
			spans = append(spans, mdSpan{text: " ", style: base})
		}
		spans = append(spans, l...)
	}
	r.writeWrappedSpans(indent, indent, spans, base)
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
		r.writeLine(indent+"  ", r.theme.S(r.theme.MDCodeBlock, line))
	}
}

func (r *mdTTYRenderer) renderList(list *ast.List, indent string) {
	idx := list.Start
	firstItem := true
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		li, ok := item.(*ast.ListItem)
		if !ok {
			continue
		}
		if !firstItem && !list.IsTight {
			r.writeBlank()
		}
		firstItem = false

		var markerRaw string
		var markerStyled string
		if list.IsOrdered() {
			markerRaw = fmt.Sprintf("%d. ", idx)
			markerStyled = r.theme.S(r.theme.MDOrdered, markerRaw)
			idx++
		} else {
			markerRaw = "• "
			markerStyled = r.theme.S(r.theme.MDBullet, markerRaw)
		}

		hangIndent := indent + strings.Repeat(" ", displayWidth(markerRaw))
		firstChild := li.FirstChild()
		if firstChild == nil {
			r.writeLine(indent, markerStyled)
			continue
		}

		switch fc := firstChild.(type) {
		case *ast.Paragraph, *ast.TextBlock:
			r.renderInlineParagraph(fc, indent+markerStyled, hangIndent, mdInlineStyle{})
		default:
			r.writeLine(indent, markerStyled)
			r.renderBlock(fc, hangIndent)
		}

		for sib := firstChild.NextSibling(); sib != nil; sib = sib.NextSibling() {
			switch sib.(type) {
			case *ast.List:
				r.renderBlock(sib, hangIndent)
			default:
				if !list.IsTight {
					r.writeBlank()
				}
				r.renderBlock(sib, hangIndent)
			}
		}
	}
}

func (r *mdTTYRenderer) renderInlineParagraph(node ast.Node, firstIndent, contIndent string, base mdInlineStyle) {
	logicalLines := r.collectInlineLines(node, base)
	for i, spans := range logicalLines {
		ind := contIndent
		if i == 0 {
			ind = firstIndent
		}
		r.writeWrappedSpans(ind, contIndent, spans, base)
	}
}

func (r *mdTTYRenderer) writeWrappedSpans(firstIndent, contIndent string, spans []mdSpan, spaceStyle mdInlineStyle) {
	availFirst := max(15, r.contentWidth-displayWidth(firstIndent))
	availCont := max(15, r.contentWidth-displayWidth(contIndent))

	wrapped := wrapStyledSpans(spans, availFirst, availCont, spaceStyle, r.theme)
	for i, wl := range wrapped {
		if i == 0 {
			r.writeLine(firstIndent, wl)
		} else {
			r.writeLine(contIndent, wl)
		}
	}
}

func (r *mdTTYRenderer) collectInlineLines(node ast.Node, base mdInlineStyle) []mdLine {
	lines := []mdLine{{}}
	r.walkInline(node, base, &lines)
	return lines
}

func (r *mdTTYRenderer) walkInline(node ast.Node, cur mdInlineStyle, lines *[]mdLine) {
	appendSpan := func(text string, st mdInlineStyle) {
		if text == "" {
			return
		}
		idx := len(*lines) - 1
		(*lines)[idx] = append((*lines)[idx], mdSpan{text: text, style: st})
	}
	newLine := func() {
		*lines = append(*lines, nil)
	}

	for c := node.FirstChild(); c != nil; c = c.NextSibling() {
		switch n := c.(type) {
		case *ast.Text:
			appendSpan(string(n.Segment.Value(r.src)), cur)
			if n.SoftLineBreak() || n.HardLineBreak() {
				newLine()
			}
		case *ast.String:
			appendSpan(string(n.Value), cur)
		case *ast.Emphasis:
			next := cur
			if n.Level >= 2 {
				next.bold = true
			} else {
				next.italic = true
			}
			r.walkInline(n, next, lines)
		case *extast.Strikethrough:
			next := cur
			next.strike = true
			r.walkInline(n, next, lines)
		case *ast.CodeSpan:
			codeText := r.collectPlainInline(n)
			codeStyle := cur
			codeStyle.code = true
			if r.theme.Enabled && r.theme.Color256 {
				appendSpan(codeText, codeStyle)
			} else {
				appendSpan("`"+codeText+"`", codeStyle)
			}
		case *ast.RawHTML:
			for i := range n.Segments.Len() {
				seg := n.Segments.At(i)
				appendSpan(string(seg.Value(r.src)), cur)
			}
		case *ast.Link:
			dest := string(n.Destination)
			labelPlain := r.collectPlainInline(n)
			linkStyle := cur
			linkStyle.link = true
			if labelPlain == "" || labelPlain == dest {
				appendSpan(dest, linkStyle)
			} else {
				r.walkInline(n, linkStyle, lines)
				appendSpan(" (", cur)
				appendSpan(dest, linkStyle)
				appendSpan(")", cur)
			}
		case *ast.AutoLink:
			linkStyle := cur
			linkStyle.link = true
			appendSpan(string(n.URL(r.src)), linkStyle)
		case *extast.TaskCheckBox:
			if n.IsChecked {
				appendSpan("[x] ", cur)
			} else {
				appendSpan("[ ] ", cur)
			}
		default:
			if n.HasChildren() {
				r.walkInline(n, cur, lines)
			}
		}
	}
}

func (r *mdTTYRenderer) collectPlainInline(node ast.Node) string {
	var sb strings.Builder
	for c := node.FirstChild(); c != nil; c = c.NextSibling() {
		switch n := c.(type) {
		case *ast.Text:
			sb.Write(n.Segment.Value(r.src))
			if n.SoftLineBreak() || n.HardLineBreak() {
				sb.WriteByte(' ')
			}
		case *ast.String:
			sb.Write(n.Value)
		case *ast.RawHTML:
			for i := range n.Segments.Len() {
				seg := n.Segments.At(i)
				sb.Write(seg.Value(r.src))
			}
		default:
			if n.HasChildren() {
				sb.WriteString(r.collectPlainInline(n))
			}
		}
	}
	return sb.String()
}
