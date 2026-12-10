// Package validation implements domain input validation, Crockford Base32
// TicketID parsing, RFC 9839 Unicode Assignables enforcement, Unicode
// canonical comparison keys, and the CORE-QUERY-005 whole-word recall matcher.
package validation

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var caseFold = cases.Fold()

// NewError constructs a structured validation_error.
func NewError(field, msg string) *nitpicking.Error {
	return nitpicking.NewValidationError(field, msg)
}

// PrefixMismatchError constructs a structured prefix_mismatch error.
func PrefixMismatchError(field, expected, actual string) *nitpicking.Error {
	return nitpicking.NewPrefixMismatchError(field, expected, actual)
}

// ValidateAssignables verifies valid UTF-8 (RFC 3629) containing exclusively
// RFC 9839 Unicode Assignables (CORE-TYPE-001, CORE-TYPE-002).
func ValidateAssignables(s, field string) error {
	return nitpicking.ValidateAssignables(s, field)
}

// ValidatePrefix enforces 1-10 uppercase ASCII letters A-Z (CORE-TYPE-003).
func ValidatePrefix(prefix, field string) error {
	return nitpicking.ValidatePrefix(prefix, field)
}

// ParseTicketID parses and normalizes a caller-supplied TicketID (CORE-TYPE-005).
func ParseTicketID(raw, expectedPrefix, field string) (string, error) {
	return nitpicking.ParseTicketID(raw, expectedPrefix, field)
}

// IsCanonicalTicketID reports whether id satisfies CORE-TYPE-004 and matches expectedPrefix when non-empty.
func IsCanonicalTicketID(id, expectedPrefix string) bool {
	return nitpicking.IsCanonicalTicketID(id, expectedPrefix)
}

// ParseCommentID parses and normalizes a caller-supplied CommentID (CORE-TYPE-019).
func ParseCommentID(raw, expectedPrefix, field string) (string, string, error) {
	return nitpicking.ParseCommentID(raw, expectedPrefix, field)
}

// IsCanonicalCommentID reports whether id satisfies CORE-TYPE-018 and matches expectedTicketID when non-empty.
func IsCanonicalCommentID(id, expectedTicketID string) bool {
	return nitpicking.IsCanonicalCommentID(id, expectedTicketID)
}

// ParsePriority parses P0-P4, p0-p4, or 0-4 into canonical Priority (CORE-TYPE-006).
func ParsePriority(raw string) (nitpicking.Priority, error) {
	return nitpicking.ParsePriority(raw)
}

// ValidateCanonicalPriority requires one of P0..P4.
func ValidateCanonicalPriority(p nitpicking.Priority, field string) error {
	return nitpicking.ValidateCanonicalPriority(p, field)
}

// ValidateState requires one of open, deferred, or closed (CORE-TYPE-007).
func ValidateState(s nitpicking.State, field string) error {
	return nitpicking.ValidateState(s, field)
}

// ValidateTitle enforces CORE-TYPE-008: RFC 9839 + non-empty + >=1 L or N code point.
func ValidateTitle(title string) error {
	return nitpicking.ValidateTitle(title)
}

// ValidateAuthor enforces CORE-TYPE-010: RFC 9839, 1-64 scalars, no White_Space, >=1 L or N.
func ValidateAuthor(author string) error {
	return nitpicking.ValidateAuthor(author)
}

// ValidateLabelKey enforces CORE-TYPE-011: 1-64 ASCII bytes, [A-Za-z_][0x21-0x7E except ':']*,
// and case-insensitively not starting with "np-".
func ValidateLabelKey(key, field string) error {
	return nitpicking.ValidateLabelKey(key, field)
}

// ValidateLabelValue enforces CORE-TYPE-012: RFC 9839, 1-256 UTF-8 bytes, no White_Space, >=1 L or N.
func ValidateLabelValue(value, field string) error {
	return nitpicking.ValidateLabelValue(value, field)
}

// ValidateLabelFilter enforces CORE-TYPE-017 on a LabelFilter.
func ValidateLabelFilter(f nitpicking.LabelFilter, field string) error {
	return nitpicking.ValidateLabelFilter(f, field)
}

// ValidateNonWhitespaceText enforces CORE-TYPE-013 / CORE-QUERY-005 / CORE-QUERY-006:
// RFC 9839 + at least one non-White_Space code point.
func ValidateNonWhitespaceText(s, field string) error {
	return nitpicking.ValidateNonWhitespaceText(s, field)
}

// ValidateASCIIPrintableID enforces non-empty printable non-whitespace ASCII 0x21..0x7E
// for op_id and replica_id (CORE-CRDT-002).
func ValidateASCIIPrintableID(s, field string) error {
	return nitpicking.ValidateASCIIPrintableID(s, field)
}

// ValidateAndFloorTimestamp rejects instants before 1970-01-01T00:00:00Z and floors
// non-negative instants toward the Unix epoch to whole UTC milliseconds (CORE-TYPE-014).
func ValidateAndFloorTimestamp(t time.Time, field string) (time.Time, error) {
	return nitpicking.ValidateAndFloorTimestamp(t, field)
}

// LabelKeyFold returns the ASCII lowercase comparison key for a LabelKey (CORE-TYPE-015).
func LabelKeyFold(key string) string {
	return nitpicking.LabelKeyFold(key)
}

// AuthorComparisonKey returns the NFC-normalized, full-Unicode-case-folded key for Author (CORE-TYPE-015, CORE-TYPE-016).
func AuthorComparisonKey(author string) string {
	return norm.NFC.String(caseFold.String(norm.NFC.String(author)))
}

// LabelValueComparisonKey returns the NFC-normalized case-sensitive key for LabelValue (CORE-TYPE-016).
func LabelValueComparisonKey(value string) string {
	return norm.NFC.String(value)
}

// ContainsWholeWordASCIIFold implements the CORE-QUERY-005 / CORE-QUERY-006 recall floor:
// trimmed query matched as an exact ASCII-case-insensitive whole word bounded at both ends
// by start/end of text or any code point outside Unicode L, N, and '_'.
func ContainsWholeWordASCIIFold(haystack, query string) bool {
	trimmed := strings.TrimFunc(query, func(r rune) bool {
		return unicode.Is(unicode.White_Space, r)
	})
	if trimmed == "" {
		return false
	}
	foldedHay := asciiLowerBytes(haystack)
	foldedNeedle := asciiLowerBytes(trimmed)

	offset := 0
	for offset <= len(foldedHay)-len(foldedNeedle) {
		idx := strings.Index(foldedHay[offset:], foldedNeedle)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(foldedNeedle)

		leftOK := start == 0
		if !leftOK {
			r, _ := utf8.DecodeLastRuneInString(haystack[:start])
			leftOK = !isWordRune(r)
		}
		rightOK := end == len(haystack)
		if !rightOK {
			r, _ := utf8.DecodeRuneInString(haystack[end:])
			rightOK = !isWordRune(r)
		}
		if leftOK && rightOK {
			return true
		}
		// Advance by one rune to avoid splitting multi-byte UTF-8 sequences.
		_, size := utf8.DecodeRuneInString(foldedHay[start:])
		if size <= 0 {
			size = 1
		}
		offset = start + size
	}
	return false
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_'
}

func asciiLowerBytes(s string) string {
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			if b.Len() == 0 {
				b.Grow(len(s))
				b.WriteString(s[:i])
			}
			b.WriteByte(c - 'A' + 'a')
		} else if b.Len() > 0 {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return s
	}
	return b.String()
}
