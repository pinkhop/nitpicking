package render

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// DisplayWidth returns the approximate terminal cell width of an unstyled string.
func DisplayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

// VisibleDisplayWidth returns the approximate terminal cell width of s while
// ignoring ANSI CSI escape sequences (such as SGR color and style codes).
func VisibleDisplayWidth(s string) int {
	w := 0
	for i := 0; i < len(s); {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
				j++
			}
			for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
				j++
			}
			if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
				i = j + 1
				continue
			}
			// Unterminated CSI sequence: skip to end without hanging.
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		w += runeWidth(r)
		i += size
	}
	return w
}

func runeWidth(r rune) int {
	if r < 32 || (r >= 0x7f && r < 0xa0) {
		return 0
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	if isWideRune(r) {
		return 2
	}
	return 1
}

func isWideRune(r rune) bool {
	return (r >= 0x1100 && r <= 0x115f) ||
		r == 0x2329 || r == 0x232a ||
		(r >= 0x2e80 && r <= 0x303e) ||
		(r >= 0x3040 && r <= 0xa4cf) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe19) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x3fffd)
}

// Truncate truncates s to fit within maxCells display cells, appending "…" if truncated.
func Truncate(s string, maxCells int) (string, bool) {
	if maxCells <= 0 {
		return "", s != ""
	}
	if DisplayWidth(s) <= maxCells {
		return s, false
	}
	if maxCells == 1 {
		return "…", true
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runeWidth(r)
		if w+rw+1 > maxCells {
			b.WriteRune('…')
			return b.String(), true
		}
		b.WriteRune(r)
		w += rw
	}
	return s, false
}

// PadRight pads s with ASCII spaces on the right to at least width display cells.
func PadRight(s string, width int) string {
	dw := DisplayWidth(s)
	if dw >= width {
		return s
	}
	return s + strings.Repeat(" ", width-dw)
}

// PadLabel styles label as dim and pads it to width display cells without
// counting ANSI escape sequences in the width calculation.
func PadLabel(pal Palette, label string, width int) string {
	dw := DisplayWidth(label)
	styled := pal.Dim(label)
	if dw >= width {
		return styled
	}
	return styled + strings.Repeat(" ", width-dw)
}

// HorizontalRule renders a section divider of up to width columns.
func HorizontalRule(label string, width int) string {
	if width <= 0 {
		width = 80
	}
	if label == "" {
		return strings.Repeat("─", width)
	}
	lw := DisplayWidth(label)
	rem := max(width-lw-1, 3)
	return label + " " + strings.Repeat("─", rem)
}

// FormatUTC formats t in concise human-readable UTC.
func FormatUTC(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05Z")
}

// FormatUTCMillis formats t in RFC 3339 whole-millisecond UTC.
func FormatUTCMillis(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// FormatRelativeAge formats the elapsed time between t and now concisely.
func FormatRelativeAge(t, now time.Time) string {
	d := now.Sub(t)
	if d < 0 {
		d = -d
		switch {
		case d < time.Minute:
			return "soon"
		case d < time.Hour:
			return fmt.Sprintf("in %dm", int(d.Minutes()))
		case d < 24*time.Hour:
			return fmt.Sprintf("in %dh", int(d.Hours()))
		default:
			return fmt.Sprintf("in %dd", int(d.Hours()/24))
		}
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

// WriteTSVRow writes a single headerless, untruncated tab-separated record.
func WriteTSVRow(w io.Writer, fields ...string) error {
	clean := make([]string, len(fields))
	for i, f := range fields {
		f = strings.ReplaceAll(f, "\r\n", " ")
		f = strings.ReplaceAll(f, "\n", " ")
		f = strings.ReplaceAll(f, "\r", " ")
		f = strings.ReplaceAll(f, "\t", " ")
		clean[i] = f
	}
	_, err := io.WriteString(w, strings.Join(clean, "\t")+"\n")
	return err
}
