package ui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

// A terminal obeys some characters instead of displaying them. A carriage return or a line
// feed can overwrite or forge a row, ESC and the C1 controls can start a command such as a
// clipboard write, and an invisible format character can hide or reorder text. The functions
// in this file replace those characters in untrusted text. Apply them before truncating,
// padding, or styling: afterward they would miscount columns and escape the theme's own ANSI
// sequences.
//
// Storage is not trusted either. The core fails instead of returning free text that NPB1-TYPE-001
// does not allow, but that rule allows line breaks and invisible characters. The core does not
// check other stored values, such as identifiers, and anyone who can put a .np/ directory above the
// working directory can compute valid MACs for a forged one.
//
// Which function to use depends on what the text is:
//
//   - Identifiers, enums, and workspace metadata consist of printable ASCII when valid. Use
//     sanitizeIdentifier whether or not the output is a terminal. It returns a valid value
//     unchanged. The functions in sanitize_views.go apply it to the values that renderers share.
//   - Stored free text, such as a title, author, label value, or comment, must stay verbatim
//     when piped (NP-TYPES-009). Use DisplayConfig.storedLine for a single-line field, and
//     RenderMarkdown for prose.
//   - Paths, errors, and diagnostics can contain any byte, but stdout and stderr must be valid
//     UTF-8 (NP-NITPICKING-005, NP-NITPICKING-006). Use sanitizePath or sanitizeLine on them
//     whether or not the output is a terminal.

// storedLine returns stored text for a single-line field: sanitized on a terminal, and
// verbatim when piped.
func (cfg DisplayConfig) storedLine(text string) string {
	if !cfg.IsTTY {
		return text
	}
	return sanitizeLine(text)
}

// sanitizeIdentifier returns id with every character escaped that is not visible ASCII
// (U+0021 to U+007E). That range covers all valid identifiers, enum values, label keys, and
// workspace metadata, so escaping a space as well stops a forged one from imitating columns.
func sanitizeIdentifier[T ~string](id T) T {
	isValid := !strings.ContainsFunc(string(id), isNotVisibleASCII)
	if isValid {
		return id
	}
	var sb strings.Builder
	for i, r := range string(id) {
		if writeEscapedWhitespace(&sb, r) {
			continue
		}
		_, size := utf8.DecodeRuneInString(string(id[i:]))
		isInvalidByte := r == utf8.RuneError && size == 1
		switch {
		case isInvalidByte:
			writeEscapedByte(&sb, id[i])
		case isNotVisibleASCII(r):
			writeEscapedRune(&sb, r)
		default:
			sb.WriteRune(r)
		}
	}
	return T(sb.String())
}

func isNotVisibleASCII(r rune) bool {
	return r < 0x21 || r > 0x7E
}

// sanitizeLine returns text as one line that is safe to display. Each run of line breaks and
// tabs becomes one space, and other unsafe characters are escaped.
func sanitizeLine(text string) string {
	if !needsSanitizing(text) {
		return text
	}
	var sb strings.Builder
	inWhitespaceRun := false
	for i, r := range text {
		if isLineBreakOrTab(r) {
			if !inWhitespaceRun {
				sb.WriteByte(' ')
			}
			inWhitespaceRun = true
			continue
		}
		inWhitespaceRun = false
		writeDisplayRune(&sb, text, i, r)
	}
	return sb.String()
}

// sanitizePath returns path in a form that is safe to display and that identifies one path. A
// path with nothing to escape is returned as it is, so a Windows path keeps single
// backslashes. Any other path is returned in the quoted form of strconv.Quote, which the
// confirmation prompts use as well. The quotes tell the reader to read escapes: a\nb contains
// a backslash, and "a\nb" contains a line feed. A path that itself begins with a quote is
// therefore quoted too.
//
// strconv.Quote escapes everything that shared.IsUnsafeToDisplay reports, because it escapes every
// character that strconv.IsPrint rejects, and it escapes invalid UTF-8.
func sanitizePath(path string) string {
	if !needsSanitizing(path) && !strings.HasPrefix(path, `"`) {
		return path
	}
	return strconv.Quote(path)
}

// escapeHiddenCharacters returns line with every unsafe character escaped, including line breaks
// and tabs. It also returns the first escape, or "" if there is none.
func escapeHiddenCharacters(line string) (escaped, firstEscape string) {
	var sb strings.Builder
	for i, r := range line {
		start := sb.Len()
		_, size := utf8.DecodeRuneInString(line[i:])
		isInvalidByte := r == utf8.RuneError && size == 1
		if !writeEscapedWhitespace(&sb, r) {
			writeDisplayRune(&sb, line, i, r)
		}
		if firstEscape == "" && (isInvalidByte || shared.IsUnsafeToDisplay(r)) {
			firstEscape = sb.String()[start:]
		}
	}
	return sb.String(), firstEscape
}

// sanitizeProse returns multi-line text that is safe to display. It keeps line breaks and
// tabs, writes every line break as a line feed, and escapes other unsafe characters.
func sanitizeProse(text string) string {
	if !needsSanitizing(text) {
		return text
	}
	text = lineBreaksToLineFeeds.Replace(text)
	var sb strings.Builder
	for i, r := range text {
		if isLineBreakOrTab(r) {
			sb.WriteRune(r)
			continue
		}
		writeDisplayRune(&sb, text, i, r)
	}
	return sb.String()
}

var lineBreaksToLineFeeds = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n")

// needsSanitizing reports whether text contains a line break, a tab, an unsafe character, or
// invalid UTF-8.
func needsSanitizing(text string) bool {
	return !utf8.ValidString(text) || strings.ContainsFunc(text, shared.IsUnsafeToDisplay)
}

// writeDisplayRune writes r, which starts at text[index], and escapes it if a terminal would
// not display it as itself.
func writeDisplayRune(sb *strings.Builder, text string, index int, r rune) {
	if r == utf8.RuneError {
		// Ranging over a string yields RuneError both for U+FFFD itself and for an invalid byte.
		if _, size := utf8.DecodeRuneInString(text[index:]); size == 1 {
			writeEscapedByte(sb, text[index])
			return
		}
	}
	if !shared.IsUnsafeToDisplay(r) {
		sb.WriteRune(r)
		return
	}
	writeEscapedRune(sb, r)
}

// writeEscapedWhitespace writes a carriage return, a line feed, or a tab as its short escape,
// and reports whether r is one of them.
func writeEscapedWhitespace(sb *strings.Builder, r rune) bool {
	switch r {
	case '\r':
		sb.WriteString(`\r`)
	case '\n':
		sb.WriteString(`\n`)
	case '\t':
		sb.WriteString(`\t`)
	default:
		return false
	}
	return true
}

func writeEscapedByte(sb *strings.Builder, b byte) {
	// strings.Builder writes never fail; discard the returned byte count and error.
	_, _ = fmt.Fprintf(sb, `\x%02x`, b)
}

func writeEscapedRune(sb *strings.Builder, r rune) {
	format := `\x%02x`
	switch {
	case r > 0xFFFF:
		format = `\U%08x`
	case r >= utf8.RuneSelf:
		format = `\u%04x`
	}
	// strings.Builder writes never fail; discard the returned byte count and error.
	_, _ = fmt.Fprintf(sb, format, r)
}

func isLineBreakOrTab(r rune) bool {
	switch r {
	case '\r', '\n', '\t', '\u2028', '\u2029':
		return true
	default:
		return false
	}
}
