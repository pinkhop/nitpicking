package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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

func truncateDisplay(s string, maxCols int, trunc bool) (out string, truncated bool) {
	if !trunc || maxCols <= 0 {
		return s, false
	}
	runes := []rune(s)
	if len(runes) <= maxCols {
		return s, false
	}
	if maxCols == 1 {
		return "…", true
	}
	cut := strings.TrimRight(string(runes[:maxCols-1]), " ")
	return cut + "…", true
}

func padRight(s string, width int) string {
	n := utf8.RuneCountInString(s)
	if n >= width {
		return s
	}
	return s + strings.Repeat(" ", width-n)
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
	if !theme.Enabled || query == "" {
		return text
	}
	textRunes := []rune(text)
	queryRunes := []rune(query)
	idx := findCaseInsensitiveRuneIndex(textRunes, queryRunes)
	if idx < 0 {
		return text
	}
	matchEnd := idx + len(queryRunes)
	return string(textRunes[:idx]) +
		theme.S(theme.SearchMatch, string(textRunes[idx:matchEnd])) +
		string(textRunes[matchEnd:])
}

func excerptAroundMatch(text, query string, maxLen int, theme Theme) string {
	norm := strings.Join(strings.Fields(text), " ")
	if norm == "" {
		return ""
	}
	if maxLen <= 0 {
		return highlightSearchMatch(norm, query, theme)
	}
	normRunes := []rune(norm)
	queryRunes := []rune(query)
	idx := -1
	if len(queryRunes) > 0 {
		idx = findCaseInsensitiveRuneIndex(normRunes, queryRunes)
	}
	if idx < 0 || len(normRunes) <= maxLen {
		clipped, _ := truncateDisplay(norm, maxLen, true)
		return highlightSearchMatch(clipped, query, theme)
	}
	matchLen := len(queryRunes)
	lead := min(20, max(0, maxLen-matchLen)/2)
	start := max(0, idx-lead)
	end := min(len(normRunes), start+maxLen)
	if end == len(normRunes) && matchLen <= maxLen {
		start = max(0, end-maxLen)
	}
	prefix := ""
	if start > 0 {
		prefix = "…"
	}
	suffix := ""
	if end < len(normRunes) {
		suffix = "…"
	}
	slice := string(normRunes[start:end])
	return prefix + highlightSearchMatch(slice, query, theme) + suffix
}

func orderByFooterSuffix(orderBy []string) string {
	if len(orderBy) == 0 {
		return ""
	}
	return "  ·  ordered by " + strings.Join(orderBy, ", ") + ", ticket_id"
}
