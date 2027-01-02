package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

func formatUTCSecond(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04:05Z")
}

func formatUTCMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04:05.000Z")
}

func formatUTCRFC3339(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05Z")
}

func formatRelativeAge(ms int64, now time.Time) string {
	d := max(now.UTC().Sub(time.UnixMilli(ms).UTC()), 0)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

// displayWidth returns the terminal columns that one line of text takes, ignoring ANSI
// sequences. Some terminals measure grapheme clusters and others add up code points, and the
// two disagree about emoji sequences and some scripts, so displayWidth returns the larger
// count. A row that fits by this count does not wrap on either kind of terminal, although the
// text after such a sequence can be out of line by a few columns.
func displayWidth(line string) int {
	if !strings.ContainsFunc(line, shared.IsVisibleFormatCharacter) {
		return max(ansi.StringWidth(line), ansi.StringWidthWc(line))
	}
	columns := 0
	for _, cluster := range splitGraphemeClusters(ansi.Strip(line)) {
		columns += cluster.columns
	}
	return columns
}

// clusterWidth is displayWidth for one grapheme cluster without ANSI sequences. It counts a
// visible format character as one column, because the width library counts it as none.
func clusterWidth(cluster string) int {
	columns := max(ansi.StringWidth(cluster), ansi.StringWidthWc(cluster))
	for _, r := range cluster {
		if shared.IsVisibleFormatCharacter(r) {
			columns++
		}
	}
	return columns
}

// truncateDisplay shortens s to maxCols columns, ending in "…", unless trunc is false. s must
// not contain ANSI sequences.
func truncateDisplay(s string, maxCols int, trunc bool) (out string, truncated bool) {
	if !trunc || maxCols <= 0 || displayWidth(s) <= maxCols {
		return s, false
	}
	return strings.TrimRight(firstColumns(s, maxCols-1), " ") + "…", true
}

// firstColumns returns the longest prefix of whole grapheme clusters that fits in maxCols
// columns.
func firstColumns(s string, maxCols int) string {
	usedColumns := 0
	usedBytes := 0
	for _, cluster := range splitGraphemeClusters(s) {
		usedColumns += cluster.columns
		if usedColumns > maxCols {
			break
		}
		usedBytes += len(cluster.text)
	}
	return s[:usedBytes]
}

// lineSegment is a part of a line that has one style. text must not contain ANSI sequences.
type lineSegment struct {
	text  string
	style lipgloss.Style
}

// truncateSegments renders segments as one line of at most maxCols columns, ending in "…" if
// they do not fit.
func truncateSegments(segments []lineSegment, maxCols int, theme Theme) string {
	totalColumns := 0
	for _, segment := range segments {
		totalColumns += displayWidth(segment.text)
	}
	fits := totalColumns <= maxCols
	remainingColumns := maxCols - 1

	var sb strings.Builder
	for _, segment := range segments {
		columns := displayWidth(segment.text)
		if !fits && columns > remainingColumns {
			sb.WriteString(theme.S(segment.style, firstColumns(segment.text, remainingColumns)+"…"))
			break
		}
		remainingColumns -= columns
		sb.WriteString(theme.S(segment.style, segment.text))
	}
	return sb.String()
}

// padRight appends spaces to s until it fills width columns.
func padRight(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-displayWidth(s)))
}

func renderBar10(count, total int, filledChar string, theme Theme, filledStyle any) string {
	const cells = 10
	filled := 0
	if total > 0 && count > 0 {
		filled = min(max(1, (count*cells+total/2)/total), cells)
	}
	empty := cells - filled
	fillStr := strings.Repeat("█", filled)
	if s, ok := filledStyle.(string); ok && s != "" {
		_ = s
	}
	_ = filledChar
	track := theme.S(theme.Dim, strings.Repeat("─", empty))
	return theme.S(theme.Dim, "[") + fillStr + track + theme.S(theme.Dim, "]")
}

func findCaseInsensitiveRuneIndex(textRunes, queryRunes []rune) int {
	if len(queryRunes) == 0 {
		return 0
	}
	if len(queryRunes) > len(textRunes) {
		return -1
	}
	lowerQuery := make([]rune, len(queryRunes))
	for i, r := range queryRunes {
		lowerQuery[i] = unicode.ToLower(r)
	}
	limit := len(textRunes) - len(lowerQuery)
	for i := range limit + 1 {
		if unicode.ToLower(textRunes[i]) != lowerQuery[0] {
			continue
		}
		matched := true
		for j := 1; j < len(lowerQuery); j++ {
			if unicode.ToLower(textRunes[i+j]) != lowerQuery[j] {
				matched = false
				break
			}
		}
		if matched {
			return i
		}
	}
	return -1
}

func highlightSearchMatch(text, query string, theme Theme) string {
	var sb strings.Builder
	for _, segment := range highlightedSegments(text, query, theme) {
		sb.WriteString(theme.S(segment.style, segment.text))
	}
	return sb.String()
}

// highlightedSegments splits text so that the first match of query has its own style.
func highlightedSegments(text, query string, theme Theme) []lineSegment {
	plain := lipgloss.NewStyle()
	if !theme.Enabled || query == "" {
		return []lineSegment{{text: text, style: plain}}
	}
	textRunes := []rune(text)
	queryRunes := []rune(query)
	idx := findCaseInsensitiveRuneIndex(textRunes, queryRunes)
	if idx < 0 {
		return []lineSegment{{text: text, style: plain}}
	}
	matchEnd := idx + len(queryRunes)
	return []lineSegment{
		{text: string(textRunes[:idx]), style: plain},
		{text: string(textRunes[idx:matchEnd]), style: theme.SearchMatch},
		{text: string(textRunes[matchEnd:]), style: plain},
	}
}

// excerptEllipsisColumns is the most columns that excerptAroundMatch adds to maxLen.
const excerptEllipsisColumns = 2

// excerptAroundMatch returns one sanitized line of at most maxLen columns around the first
// match, plus an ellipsis at each end that it cuts. It returns the whole text if maxLen is not
// positive. Callers use it only for terminal output.
func excerptAroundMatch(text, query string, maxLen int, theme Theme) string {
	query = sanitizeLine(query)
	norm := sanitizeLine(strings.Join(strings.Fields(text), " "))
	if norm == "" {
		return ""
	}
	if maxLen <= 0 {
		return highlightSearchMatch(norm, query, theme)
	}
	if displayWidth(norm) <= maxLen {
		return highlightSearchMatch(norm, query, theme)
	}
	queryRunes := []rune(query)
	matchStart := -1
	if len(queryRunes) > 0 {
		matchStart = findCaseInsensitiveRuneIndex([]rune(norm), queryRunes)
	}
	if matchStart < 0 {
		clipped, _ := truncateDisplay(norm, maxLen, true)
		return clipped
	}
	clusters := splitGraphemeClusters(norm)
	start, end := excerptWindow(clusters, matchStart, matchStart+len(queryRunes), maxLen)

	prefix := ""
	if start > 0 {
		prefix = "…"
	}
	suffix := ""
	if end < len(clusters) {
		suffix = "…"
	}
	var slice strings.Builder
	for _, cluster := range clusters[start:end] {
		slice.WriteString(cluster.text)
	}
	return prefix + highlightSearchMatch(slice.String(), query, theme) + suffix
}

// graphemeCluster is one character as a reader sees it, which can be several code points.
type graphemeCluster struct {
	text    string
	runes   int
	columns int
}

func newGraphemeCluster(text string) graphemeCluster {
	return graphemeCluster{text: text, runes: utf8.RuneCountInString(text), columns: clusterWidth(text)}
}

// splitGraphemeClusters returns the clusters of line, which must not contain ANSI sequences.
//
// A cluster has no maximum length: joiners, conjoining letters, and visible format characters
// can make one of any width, which no caller could fit into a row. A cluster wider than
// maxClusterColumns is therefore split further.
func splitGraphemeClusters(line string) []graphemeCluster {
	const maxClusterColumns = 8 // An emoji family of four, added up by code point.

	var clusters []graphemeCluster
	for line != "" {
		text, _ := ansi.FirstGraphemeCluster(line, ansi.GraphemeWidth)
		line = line[len(text):]
		cluster := newGraphemeCluster(text)
		if cluster.columns <= maxClusterColumns {
			clusters = append(clusters, cluster)
			continue
		}
		clusters = append(clusters, splitWideCluster(text)...)
	}
	return clusters
}

// splitWideCluster splits a cluster before each code point that takes a column of its own.
func splitWideCluster(text string) []graphemeCluster {
	var parts []graphemeCluster
	start := 0
	for i, r := range text {
		if i > start && clusterWidth(string(r)) > 0 {
			parts = append(parts, newGraphemeCluster(text[start:i]))
			start = i
		}
	}
	return append(parts, newGraphemeCluster(text[start:]))
}

// excerptWindow returns the range of clusters, at most maxCols columns wide, to show around the
// match at runes [matchStart, matchEnd).
func excerptWindow(clusters []graphemeCluster, matchStart, matchEnd, maxCols int) (start, end int) {
	const maxLeadColumns = 20

	matchColumns := 0
	runeIndex := 0
	for i, cluster := range clusters {
		nextRuneIndex := runeIndex + cluster.runes
		if nextRuneIndex <= matchStart {
			start = i + 1
		} else if runeIndex < matchEnd {
			matchColumns += cluster.columns
		}
		runeIndex = nextRuneIndex
	}

	leadColumns := min(maxLeadColumns, max(0, maxCols-matchColumns)/2)
	usedColumns := 0
	for start > 0 && usedColumns+clusters[start-1].columns <= leadColumns {
		start--
		usedColumns += clusters[start].columns
	}

	end = start
	usedColumns = 0
	for end < len(clusters) && usedColumns+clusters[end].columns <= maxCols {
		usedColumns += clusters[end].columns
		end++
	}
	if end == len(clusters) {
		// The text ended early, so use the spare columns for more text before the match.
		for start > 0 && usedColumns+clusters[start-1].columns <= maxCols {
			start--
			usedColumns += clusters[start].columns
		}
	}
	return start, end
}

// orderByFooter renders the line below the summary line that lists the --order-by criteria and
// the final tie-breaker, or nothing without criteria. A list that does not fit on the terminal
// continues below, aligned with the first criterion.
func orderByFooter(orderBy []string, cfg DisplayConfig, theme Theme) string {
	if len(orderBy) == 0 {
		return ""
	}
	criteria := strings.Join(orderBy, ", ") + ", ticket_id"
	line := new(fieldLine).styled(theme.Dim, "ordered by ").startField().styled(theme.Dim, criteria)
	return line.render(cfg, theme)
}
