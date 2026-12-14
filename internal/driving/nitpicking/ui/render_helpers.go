package ui

import (
	"fmt"
	"strings"
	"time"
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

func highlightSearchMatch(text, query string, theme Theme) string {
	if !theme.Enabled || query == "" {
		return text
	}
	lowerText := strings.ToLower(text)
	lowerQuery := strings.ToLower(query)
	idx := strings.Index(lowerText, lowerQuery)
	if idx < 0 {
		return text
	}
	return text[:idx] + theme.S(theme.SearchMatch, text[idx:idx+len(query)]) + text[idx+len(query):]
}

func excerptAroundMatch(text, query string, maxLen int, theme Theme) string {
	norm := strings.Join(strings.Fields(text), " ")
	if norm == "" {
		return ""
	}
	lowerNorm := strings.ToLower(norm)
	lowerQuery := strings.ToLower(query)
	idx := strings.Index(lowerNorm, lowerQuery)
	if idx < 0 || utf8.RuneCountInString(norm) <= maxLen {
		clipped, _ := truncateDisplay(norm, maxLen, true)
		return highlightSearchMatch(clipped, query, theme)
	}
	start := max(0, idx-20)
	end := min(len(norm), start+maxLen)
	prefix := ""
	if start > 0 {
		prefix = "…"
	}
	suffix := ""
	if end < len(norm) {
		suffix = "…"
	}
	slice := norm[start:end]
	return prefix + highlightSearchMatch(slice, query, theme) + suffix
}

func orderByFooterSuffix(orderBy []string) string {
	if len(orderBy) == 0 {
		return ""
	}
	return "  ·  ordered by " + strings.Join(orderBy, ", ") + ", ticket_id"
}
