package ui

import (
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
)

type mdBaseRole int

const (
	mdBaseNone mdBaseRole = iota
	mdBaseH1
	mdBaseH2
	mdBaseH3
	mdBaseH4
	mdBaseTableHeader
)

type mdInlineStyle struct {
	base      mdBaseRole
	bold      bool
	italic    bool
	strike    bool
	underline bool
	link      bool
	code      bool
}

func (s mdInlineStyle) isPlain() bool {
	return s.base == mdBaseNone && !s.bold && !s.italic && !s.strike && !s.underline && !s.link && !s.code
}

func (s mdInlineStyle) baseStyle(theme Theme) (lipgloss.Style, bool) {
	switch s.base {
	case mdBaseH1:
		return theme.MDH1, true
	case mdBaseH2:
		return theme.MDH2, true
	case mdBaseH3:
		return theme.MDH3, true
	case mdBaseH4:
		return theme.MDH4, true
	case mdBaseTableHeader:
		return theme.MDTableHeader, true
	case mdBaseNone:
		return lipgloss.Style{}, false
	default:
		return lipgloss.Style{}, false
	}
}

func (s mdInlineStyle) render(theme Theme, text string) string {
	if !theme.Enabled || text == "" || s.isPlain() {
		return text
	}
	var st lipgloss.Style
	switch {
	case s.code:
		st = theme.MDCode
		if s.bold {
			st = st.Bold(true)
		}
		if s.italic {
			st = st.Italic(true)
		}
		if s.strike {
			st = st.Strikethrough(true)
		}
		if s.underline {
			st = st.Underline(true)
		}
	case s.link:
		st = theme.MDLink
		if s.bold {
			st = st.Bold(true)
		}
		if s.italic {
			st = st.Italic(true)
		}
		if s.strike {
			st = st.Strikethrough(true)
		}
	default:
		if base, ok := s.baseStyle(theme); ok {
			st = base
		} else if s.bold {
			st = theme.MDBold
		} else if s.strike {
			st = theme.MDStrike
		} else if s.italic {
			st = theme.MDItalic
		} else {
			st = lipgloss.NewStyle()
		}
		if s.bold {
			st = st.Bold(true)
		}
		if s.italic {
			st = st.Italic(true)
		}
		if s.strike {
			st = st.Faint(true).Strikethrough(true)
		}
		if s.underline {
			st = st.Underline(true)
		}
	}
	return theme.S(st, text)
}

type mdSpan struct {
	text  string
	style mdInlineStyle
}

type mdLine []mdSpan

func (l mdLine) plainText() string {
	var sb strings.Builder
	for _, sp := range l {
		sb.WriteString(sp.text)
	}
	return sb.String()
}

type mdWord struct {
	leadingSep  []mdSpan
	leadingSepW int
	pieces      []mdSpan
	width       int
}

// wrapStyledSpans wraps styled inline spans to firstWidth (line 0) and contWidth (lines 1+)
// using visible display-cell width, preserving inline styles across wrapped lines.
func wrapStyledSpans(spans []mdSpan, firstWidth, contWidth int, spaceStyle mdInlineStyle, theme Theme) []string {
	firstWidth = max(1, firstWidth)
	contWidth = max(1, contWidth)

	words := tokenizeStyledSpans(spans, spaceStyle)
	if len(words) == 0 {
		return []string{""}
	}

	var lines []string
	var cur []mdSpan
	curWidth := 0
	limit := firstWidth

	flush := func() {
		lines = append(lines, renderStyledLine(cur, theme))
		cur = nil
		curWidth = 0
		limit = contWidth
	}

	for _, w := range words {
		if curWidth == 0 {
			if w.width <= limit {
				cur = append(cur, w.pieces...)
				curWidth = w.width
				continue
			}
			chunks := splitWordByWidth(w, limit, contWidth)
			for i, ch := range chunks {
				if i < len(chunks)-1 {
					lines = append(lines, renderStyledLine(ch.pieces, theme))
					limit = contWidth
				} else {
					cur = append(cur, ch.pieces...)
					curWidth = ch.width
				}
			}
			continue
		}

		sep := w.leadingSep
		sepW := w.leadingSepW
		if len(sep) == 0 {
			sep = []mdSpan{{text: " ", style: spaceStyle}}
			sepW = 1
		}
		if curWidth+sepW+w.width <= limit {
			cur = append(cur, sep...)
			cur = append(cur, w.pieces...)
			curWidth += sepW + w.width
			continue
		}

		flush()
		if w.width <= limit {
			cur = append(cur, w.pieces...)
			curWidth = w.width
			continue
		}
		chunks := splitWordByWidth(w, limit, contWidth)
		for i, ch := range chunks {
			if i < len(chunks)-1 {
				lines = append(lines, renderStyledLine(ch.pieces, theme))
				limit = contWidth
			} else {
				cur = append(cur, ch.pieces...)
				curWidth = ch.width
			}
		}
	}

	if len(cur) > 0 || len(lines) == 0 {
		lines = append(lines, renderStyledLine(cur, theme))
	}
	return lines
}

// tokenizeStyledSpans groups consecutive non-whitespace characters across span boundaries
// into indivisible words while preserving the style of inter-word whitespace runs and
// keeping consecutive spaces intact inside inline code spans.
func tokenizeStyledSpans(spans []mdSpan, fallbackSpaceStyle mdInlineStyle) []mdWord {
	var words []mdWord
	var cur []mdSpan
	curW := 0
	var pendingSep []mdSpan
	pendingSepW := 0
	hasSeenWord := false

	flushWord := func() {
		if len(cur) == 0 {
			return
		}
		var sep []mdSpan
		sepW := 0
		if hasSeenWord {
			sep = pendingSep
			sepW = pendingSepW
		}
		words = append(words, mdWord{
			leadingSep:  sep,
			leadingSepW: sepW,
			pieces:      cur,
			width:       curW,
		})
		cur = nil
		curW = 0
		pendingSep = nil
		pendingSepW = 0
		hasSeenWord = true
	}

	addSpace := func(st mdInlineStyle) {
		if !hasSeenWord && len(cur) == 0 {
			return
		}
		if st.code {
			// Preserve consecutive spaces inside inline code spans literally.
			pendingSep = append(pendingSep, mdSpan{text: " ", style: st})
			pendingSepW++
			return
		}
		if len(pendingSep) == 0 {
			if st.isPlain() {
				st = fallbackSpaceStyle
			}
			pendingSep = []mdSpan{{text: " ", style: st}}
			pendingSepW = 1
		}
	}

	for _, sp := range spans {
		if sp.text == "" {
			continue
		}
		start := -1
		for i, r := range sp.text {
			if unicode.IsSpace(r) {
				if start >= 0 {
					seg := sp.text[start:i]
					cur = append(cur, mdSpan{text: seg, style: sp.style})
					curW += displayWidth(seg)
					start = -1
				}
				flushWord()
				addSpace(sp.style)
			} else if start < 0 {
				start = i
			}
		}
		if start >= 0 {
			seg := sp.text[start:]
			cur = append(cur, mdSpan{text: seg, style: sp.style})
			curW += displayWidth(seg)
		}
	}
	flushWord()
	return words
}

// splitWordByWidth breaks a single overlong word on grapheme cluster boundaries.
func splitWordByWidth(w mdWord, firstLimit, contLimit int) []mdWord {
	var out []mdWord
	var cur []mdSpan
	curW := 0
	limit := max(1, firstLimit)

	flush := func() {
		if len(cur) == 0 {
			return
		}
		out = append(out, mdWord{pieces: cur, width: curW})
		cur = nil
		curW = 0
		limit = max(1, contLimit)
	}

	for _, piece := range w.pieces {
		var seg strings.Builder
		for _, cluster := range splitGraphemeClusters(piece.text) {
			if curW > 0 && curW+cluster.columns > limit {
				if seg.Len() > 0 {
					cur = append(cur, mdSpan{text: seg.String(), style: piece.style})
					seg.Reset()
				}
				flush()
			}
			seg.WriteString(cluster.text)
			curW += cluster.columns
		}
		if seg.Len() > 0 {
			cur = append(cur, mdSpan{text: seg.String(), style: piece.style})
		}
	}
	flush()
	return out
}

func renderStyledLine(spans []mdSpan, theme Theme) string {
	if len(spans) == 0 {
		return ""
	}
	// Merge adjacent spans with identical styles to emit minimal, contiguous ANSI runs.
	var sb strings.Builder
	curStyle := spans[0].style
	var run strings.Builder
	run.WriteString(spans[0].text)
	for _, sp := range spans[1:] {
		if sp.style == curStyle {
			run.WriteString(sp.text)
			continue
		}
		sb.WriteString(curStyle.render(theme, run.String()))
		run.Reset()
		curStyle = sp.style
		run.WriteString(sp.text)
	}
	sb.WriteString(curStyle.render(theme, run.String()))
	return sb.String()
}
