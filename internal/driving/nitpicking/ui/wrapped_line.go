package ui

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

const (
	// minFieldColumns is the least width that a wrapped field gets. On a terminal too narrow
	// for that, the indent of its continuation lines shrinks instead.
	minFieldColumns = 16
	// minHangingIndent keeps continuation lines out of the first column, where rows start.
	minHangingIndent = 2
	// priorityColumns is the width of the priority column, which is that of its PRI header.
	priorityColumns = 3
)

// fieldLine is one line of output that ends in a field shown in full, such as an untruncated
// title. On a terminal, a line that does not fit continues below at the column where the field
// starts. Left to the terminal, the rest would start in the first column, so a long title
// could imitate a row of its own.
type fieldLine struct {
	segments    []lineSegment
	fieldColumn int
	rail        string
}

// text adds unstyled text.
func (l *fieldLine) text(text string) *fieldLine {
	return l.styled(lipgloss.NewStyle(), text)
}

// styled adds text in one style. The text must not contain ANSI sequences or line breaks.
func (l *fieldLine) styled(style lipgloss.Style, text string) *fieldLine {
	l.segments = append(l.segments, lineSegment{text: text, style: style})
	return l
}

// add adds segments that are already built.
func (l *fieldLine) add(segments ...lineSegment) *fieldLine {
	l.segments = append(l.segments, segments...)
	return l
}

// ids adds a comma-separated list of ticket IDs.
func (l *fieldLine) ids(ids []string, theme Theme) *fieldLine {
	for i, id := range ids {
		if i > 0 {
			l.text(", ")
		}
		l.styled(theme.Cyan, sanitizeIdentifier(id))
	}
	return l
}

// priority adds a priority in its color.
func (l *fieldLine) priority(p crdt.Priority, theme Theme) *fieldLine {
	return l.styled(theme.priorityStyle(p), string(p))
}

// paddedPriority adds a priority in style, padded to the width of its column.
func (l *fieldLine) paddedPriority(p crdt.Priority, style lipgloss.Style) *fieldLine {
	padding := strings.Repeat(" ", max(0, priorityColumns-displayWidth(string(p))))
	return l.styled(style, string(p)).text(padding)
}

// paddedState adds a state in its color, padded to width columns.
func (l *fieldLine) paddedState(state crdt.State, width int, theme Theme) *fieldLine {
	padding := strings.Repeat(" ", max(0, width-len(state)))
	return l.styled(theme.stateStyle(state), string(state)).text(padding)
}

// flag adds glyph if isSet, and otherwise the dim "-" that stands for an absent flag.
func (l *fieldLine) flag(isSet bool, style lipgloss.Style, glyph string, theme Theme) *fieldLine {
	if isSet {
		return l.styled(style, glyph)
	}
	return l.styled(theme.Dim, "-")
}

// startField marks the end of the text added so far as the column where the field starts.
func (l *fieldLine) startField() *fieldLine {
	l.fieldColumn = 0
	for _, segment := range l.segments {
		l.fieldColumn += displayWidth(segment.text)
	}
	return l
}

// withRail sets what continuation lines show before the field, such as a timeline rail, instead
// of only spaces.
func (l *fieldLine) withRail(rail string) *fieldLine {
	l.rail = rail
	return l
}

// render returns the line, and any continuation lines, each with a final line feed. It does not
// wrap the line when the output is not a terminal.
func (l *fieldLine) render(cfg DisplayConfig, theme Theme) string {
	width := math.MaxInt
	if cfg.IsTTY {
		width = cfg.Width
	}
	indentColumns := max(minHangingIndent, min(l.fieldColumn, width-minFieldColumns))
	rail := firstColumns(l.rail, indentColumns)
	indent := theme.S(theme.Dim, rail) + strings.Repeat(" ", indentColumns-displayWidth(rail))

	var sb strings.Builder
	for i, line := range wrapSegments(l.segments, indentColumns, width) {
		if i > 0 {
			sb.WriteString(indent)
		}
		for _, segment := range line {
			sb.WriteString(theme.S(segment.style, segment.text))
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// wrapText splits text like wrapSegments does, and returns the lines without their indent.
func wrapText(text string, indentColumns, width int) []string {
	var lines []string
	for _, line := range wrapSegments([]lineSegment{{text: text}}, indentColumns, width) {
		var sb strings.Builder
		for _, segment := range line {
			sb.WriteString(segment.text)
		}
		lines = append(lines, sb.String())
	}
	return lines
}

// wrapSegments splits segments into lines of at most width columns, where every line but the
// first follows an indent of indentColumns. It breaks at the last space that is not part of
// the first line's indent, drops the spaces at the break, and breaks inside a word only if the
// word does not fit on a line.
func wrapSegments(segments []lineSegment, indentColumns, width int) [][]lineSegment {
	totalColumns := 0
	for _, segment := range segments {
		totalColumns += displayWidth(segment.text)
	}
	if totalColumns <= width {
		return [][]lineSegment{segments}
	}

	type segmentCluster struct {
		graphemeCluster
		segment int
	}
	var clusters []segmentCluster
	for i, segment := range segments {
		for _, cluster := range splitGraphemeClusters(segment.text) {
			clusters = append(clusters, segmentCluster{graphemeCluster: cluster, segment: i})
		}
	}
	// toLine joins the clusters of each segment again, so that each gets one ANSI sequence.
	toLine := func(clusters []segmentCluster) []lineSegment {
		var line []lineSegment
		for i, cluster := range clusters {
			if i == 0 || cluster.segment != clusters[i-1].segment {
				line = append(line, lineSegment{style: segments[cluster.segment].style})
			}
			line[len(line)-1].text += cluster.text
		}
		return line
	}
	const noSpace = -1

	var lines [][]lineSegment
	lineStart := 0
	column := 0
	lastSpace := noSpace
	for i := 0; i < len(clusters); {
		cluster := clusters[i]
		fits := column+cluster.columns <= width
		if fits || i == lineStart {
			if cluster.text == " " && column >= indentColumns {
				lastSpace = i
			}
			column += cluster.columns
			i++
			continue
		}

		lineEnd := i
		if cluster.text != " " && lastSpace != noSpace {
			lineEnd = lastSpace
		}
		nextStart := lineEnd
		for nextStart < len(clusters) && clusters[nextStart].text == " " {
			nextStart++
		}
		for lineEnd > lineStart && clusters[lineEnd-1].text == " " {
			lineEnd--
		}
		if lineEnd > lineStart {
			lines = append(lines, toLine(clusters[lineStart:lineEnd]))
		}
		lineStart = nextStart
		i = nextStart
		column = indentColumns
		lastSpace = noSpace
	}
	if lineStart < len(clusters) {
		lines = append(lines, toLine(clusters[lineStart:]))
	}
	return lines
}
