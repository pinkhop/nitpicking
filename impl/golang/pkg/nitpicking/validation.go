package nitpicking

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxSafeUnixMS     = (1 << 53) - 1
	crockfordAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"
)

var unixEpoch = time.Unix(0, 0).UTC()

// NewValidationError constructs a structured validation_error.
func NewValidationError(field, msg string) *Error {
	return &Error{
		Category: ErrCategoryValidation,
		Message:  msg,
		Field:    field,
	}
}

// NewPrefixMismatchError constructs a structured prefix_mismatch error.
func NewPrefixMismatchError(field, expected, actual string) *Error {
	return &Error{
		Category:       ErrCategoryPrefixMismatch,
		Message:        fmt.Sprintf("prefix %q does not match expected prefix %q", actual, expected),
		Field:          field,
		ExpectedPrefix: expected,
		ActualPrefix:   actual,
	}
}

// ValidateAssignables verifies valid UTF-8 (RFC 3629) containing exclusively
// RFC 9839 Unicode Assignables (CORE-TYPE-001, CORE-TYPE-002).
func ValidateAssignables(s, field string) error {
	if !utf8.ValidString(s) {
		return NewValidationError(field, "text is not valid UTF-8")
	}
	for _, r := range s {
		if !isUnicodeAssignable(r) {
			return NewValidationError(field, fmt.Sprintf("text contains disallowed code point U+%04X", r))
		}
	}
	return nil
}

func isUnicodeAssignable(r rune) bool {
	switch {
	case r == 0x09 || r == 0x0A || r == 0x0D:
		return true
	case r >= 0x20 && r <= 0x7E:
		return true
	case r >= 0xA0 && r <= 0xD7FF:
		return true
	case r >= 0xE000 && r <= 0xFDCF:
		return true
	case r >= 0xFDF0 && r <= 0xFFFD:
		return true
	case r >= 0x10000 && r <= 0x10FFFF:
		return (r & 0xFFFE) != 0xFFFE
	default:
		return false
	}
}

// ValidatePrefix enforces 1-10 uppercase ASCII letters A-Z (CORE-TYPE-003).
func ValidatePrefix(prefix, field string) error {
	if len(prefix) < 1 || len(prefix) > 10 {
		return NewValidationError(field, "prefix must be 1-10 uppercase ASCII letters")
	}
	for i := range len(prefix) {
		if prefix[i] < 'A' || prefix[i] > 'Z' {
			return NewValidationError(field, "prefix must contain only uppercase ASCII letters A-Z")
		}
	}
	return nil
}

// ParseTicketID parses and normalizes a caller-supplied TicketID (CORE-TYPE-005).
func ParseTicketID(raw, expectedPrefix, field string) (string, error) {
	prefix, rawSuffix, ok := strings.Cut(raw, "-")
	if !ok {
		return "", NewValidationError(field, "ticket ID must have form <PREFIX>-<SUFFIX>")
	}
	if err := ValidatePrefix(prefix, field); err != nil {
		return "", err
	}
	normSuffix, err := normalizeCrockfordSuffix(rawSuffix, 5, field, "ticket ID suffix")
	if err != nil {
		return "", err
	}
	if expectedPrefix != "" && prefix != expectedPrefix {
		return "", NewPrefixMismatchError(field, expectedPrefix, prefix)
	}
	return prefix + "-" + normSuffix, nil
}

// ParseCommentID parses and normalizes a caller-supplied CommentID (CORE-TYPE-019),
// returning the canonical CommentID and its owning canonical TicketID.
func ParseCommentID(raw, expectedPrefix, field string) (string, string, error) {
	prefix, rest, ok := strings.Cut(raw, "-")
	if !ok {
		return "", "", NewValidationError(field, "comment ID must have form <PREFIX>-<TICKET_SUFFIX>-c<COMMENT_SUFFIX>")
	}
	rawTicketSuffix, rawCommentPart, ok := strings.Cut(rest, "-")
	if !ok || strings.Contains(rawCommentPart, "-") {
		return "", "", NewValidationError(field, "comment ID must have form <PREFIX>-<TICKET_SUFFIX>-c<COMMENT_SUFFIX>")
	}
	if err := ValidatePrefix(prefix, field); err != nil {
		return "", "", err
	}
	normTicketSuffix, err := normalizeCrockfordSuffix(rawTicketSuffix, 5, field, "comment ticket suffix")
	if err != nil {
		return "", "", err
	}
	if len(rawCommentPart) != 7 || (rawCommentPart[0] != 'c' && rawCommentPart[0] != 'C') {
		return "", "", NewValidationError(field, "comment ID suffix must start with 'c' followed by 6 characters")
	}
	normCommentSuffix, err := normalizeCrockfordSuffix(rawCommentPart[1:], 6, field, "comment ID suffix")
	if err != nil {
		return "", "", err
	}
	if expectedPrefix != "" && prefix != expectedPrefix {
		return "", "", NewPrefixMismatchError(field, expectedPrefix, prefix)
	}
	ticketID := prefix + "-" + normTicketSuffix
	return ticketID + "-c" + normCommentSuffix, ticketID, nil
}

func normalizeCrockfordSuffix(raw string, wantLen int, field, label string) (string, error) {
	if len(raw) != wantLen {
		return "", NewValidationError(field, fmt.Sprintf("%s must be exactly %d characters", label, wantLen))
	}
	buf := make([]byte, wantLen)
	for i := range wantLen {
		b := raw[i]
		switch {
		case b >= '0' && b <= '9':
			buf[i] = b
		case b >= 'A' && b <= 'Z':
			b = b - 'A' + 'a'
			fallthrough
		case b >= 'a' && b <= 'z':
			if b == 'u' {
				return "", NewValidationError(field, fmt.Sprintf("%s cannot contain 'u'", label))
			}
			switch b {
			case 'i', 'l':
				b = '1'
			case 'o':
				b = '0'
			}
			buf[i] = b
		default:
			return "", NewValidationError(field, fmt.Sprintf("%s contains invalid character", label))
		}
	}
	return string(buf), nil
}

// IsCanonicalTicketID reports whether id satisfies CORE-TYPE-004 and matches expectedPrefix when non-empty.
func IsCanonicalTicketID(id, expectedPrefix string) bool {
	prefix, suffix, ok := strings.Cut(id, "-")
	if !ok {
		return false
	}
	if ValidatePrefix(prefix, "ticket_id") != nil {
		return false
	}
	if expectedPrefix != "" && prefix != expectedPrefix {
		return false
	}
	return isCanonicalCrockford(suffix, 5)
}

// IsCanonicalCommentID reports whether id satisfies CORE-TYPE-018 and matches expectedTicketID when non-empty.
func IsCanonicalCommentID(id, expectedTicketID string) bool {
	prefix, rest, ok := strings.Cut(id, "-")
	if !ok {
		return false
	}
	ticketSuffix, commentPart, ok := strings.Cut(rest, "-")
	if !ok || strings.Contains(commentPart, "-") {
		return false
	}
	if ValidatePrefix(prefix, "comment_id") != nil {
		return false
	}
	if !isCanonicalCrockford(ticketSuffix, 5) {
		return false
	}
	if len(commentPart) != 7 || commentPart[0] != 'c' || !isCanonicalCrockford(commentPart[1:], 6) {
		return false
	}
	if expectedTicketID != "" && prefix+"-"+ticketSuffix != expectedTicketID {
		return false
	}
	return true
}

func isCanonicalCrockford(s string, wantLen int) bool {
	if len(s) != wantLen {
		return false
	}
	for i := range wantLen {
		if !strings.ContainsRune(crockfordAlphabet, rune(s[i])) {
			return false
		}
	}
	return true
}

// ParsePriority parses P0-P4, p0-p4, or 0-4 into canonical Priority (CORE-TYPE-006).
func ParsePriority(raw string) (Priority, error) {
	switch raw {
	case "P0", "p0", "0":
		return PriorityP0, nil
	case "P1", "p1", "1":
		return PriorityP1, nil
	case "P2", "p2", "2":
		return PriorityP2, nil
	case "P3", "p3", "3":
		return PriorityP3, nil
	case "P4", "p4", "4":
		return PriorityP4, nil
	default:
		return "", NewValidationError("priority", fmt.Sprintf("invalid priority %q", raw))
	}
}

// ValidateCanonicalPriority requires one of P0..P4.
func ValidateCanonicalPriority(p Priority, field string) error {
	if !p.IsValid() {
		return NewValidationError(field, fmt.Sprintf("invalid priority %q", p))
	}
	return nil
}

// ValidateState requires one of open, deferred, or closed (CORE-TYPE-007).
func ValidateState(s State, field string) error {
	if !s.IsValid() {
		return NewValidationError(field, fmt.Sprintf("invalid state %q", s))
	}
	return nil
}

// ValidateTitle enforces CORE-TYPE-008: RFC 9839 + non-empty + >=1 L or N code point.
func ValidateTitle(title string) error {
	if err := ValidateAssignables(title, "title"); err != nil {
		return err
	}
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return nil
		}
	}
	return NewValidationError("title", "title must contain at least one letter or number")
}

// ValidateAuthor enforces CORE-TYPE-010: RFC 9839, 1-64 scalars, no White_Space, >=1 L or N.
func ValidateAuthor(author string) error {
	if err := ValidateAssignables(author, "author"); err != nil {
		return err
	}
	count := utf8.RuneCountInString(author)
	if count < 1 || count > 64 {
		return NewValidationError("author", "author must be 1-64 Unicode scalar values")
	}
	hasAlphaNum := false
	for _, r := range author {
		if unicode.Is(unicode.White_Space, r) {
			return NewValidationError("author", "author must not contain whitespace")
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			hasAlphaNum = true
		}
	}
	if !hasAlphaNum {
		return NewValidationError("author", "author must contain at least one letter or number")
	}
	return nil
}

// ValidateLabelKey enforces CORE-TYPE-011: 1-64 ASCII bytes, [A-Za-z_][0x21-0x7E except ':']*,
// and case-insensitively not starting with "np-".
func ValidateLabelKey(key, field string) error {
	if len(key) < 1 || len(key) > 64 {
		return NewValidationError(field, "label key must be 1-64 ASCII bytes")
	}
	first := key[0]
	if !((first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z') || first == '_') {
		return NewValidationError(field, "label key must start with an ASCII letter or underscore")
	}
	for i := 1; i < len(key); i++ {
		b := key[i]
		if b < 0x21 || b > 0x7E || b == ':' {
			return NewValidationError(field, "label key contains invalid byte")
		}
	}
	if len(key) >= 3 && strings.EqualFold(key[:3], "np-") {
		return NewValidationError(field, "label key prefix 'np-' is reserved")
	}
	return nil
}

// ValidateLabelValue enforces CORE-TYPE-012: RFC 9839, 1-256 UTF-8 bytes, no White_Space, >=1 L or N.
func ValidateLabelValue(value, field string) error {
	if err := ValidateAssignables(value, field); err != nil {
		return err
	}
	if len(value) < 1 || len(value) > 256 {
		return NewValidationError(field, "label value must be 1-256 UTF-8 bytes")
	}
	hasAlphaNum := false
	for _, r := range value {
		if unicode.Is(unicode.White_Space, r) {
			return NewValidationError(field, "label value must not contain whitespace")
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			hasAlphaNum = true
		}
	}
	if !hasAlphaNum {
		return NewValidationError(field, "label value must contain at least one letter or number")
	}
	return nil
}

// ValidateLabelFilter enforces CORE-TYPE-017 on a LabelFilter.
func ValidateLabelFilter(f LabelFilter, field string) error {
	if err := ValidateLabelKey(f.Key, field); err != nil {
		return err
	}
	if f.Wildcard {
		if f.Value != "" && f.Value != "*" {
			return NewValidationError(field, "wildcard label filter cannot carry a non-wildcard value")
		}
		return nil
	}
	return ValidateLabelValue(f.Value, field)
}

// ParseLabelPair splits raw on the first ASCII colon into a validated key:value Label.
func ParseLabelPair(raw, field string) (Label, error) {
	key, val, ok := strings.Cut(raw, ":")
	if !ok {
		return Label{}, NewValidationError(field, "label must have form <key>:<value>")
	}
	if err := ValidateLabelKey(key, field); err != nil {
		return Label{}, err
	}
	if err := ValidateLabelValue(val, field); err != nil {
		return Label{}, err
	}
	return Label{Key: key, Value: val}, nil
}

// ParseLabelFilter splits raw on the first ASCII colon into a validated exact or wildcard LabelFilter.
func ParseLabelFilter(raw, field string) (LabelFilter, error) {
	key, val, ok := strings.Cut(raw, ":")
	if !ok {
		return LabelFilter{}, NewValidationError(field, "label filter must have form <key>:<value> or <key>:*")
	}
	var f LabelFilter
	if val == "*" {
		f = WildcardLabelFilter(key)
	} else {
		f = ExactLabelFilter(key, val)
	}
	if err := ValidateLabelFilter(f, field); err != nil {
		return LabelFilter{}, err
	}
	return f, nil
}

// ValidateNonWhitespaceText enforces CORE-TYPE-013 / CORE-QUERY-005 / CORE-QUERY-006:
// RFC 9839 + at least one non-White_Space code point.
func ValidateNonWhitespaceText(s, field string) error {
	if err := ValidateAssignables(s, field); err != nil {
		return err
	}
	for _, r := range s {
		if !unicode.Is(unicode.White_Space, r) {
			return nil
		}
	}
	return NewValidationError(field, fmt.Sprintf("%s must not be empty or whitespace-only", field))
}

// ValidateASCIIPrintableID enforces non-empty printable non-whitespace ASCII 0x21..0x7E
// for op_id and replica_id (CORE-CRDT-002).
func ValidateASCIIPrintableID(s, field string) error {
	if len(s) == 0 {
		return NewValidationError(field, fmt.Sprintf("%s must not be empty", field))
	}
	for i := range len(s) {
		if s[i] < 0x21 || s[i] > 0x7E {
			return NewValidationError(field, fmt.Sprintf("%s must contain only printable non-whitespace ASCII", field))
		}
	}
	return nil
}

// ValidateAndFloorTimestamp rejects instants before 1970-01-01T00:00:00Z and floors
// non-negative instants toward the Unix epoch to whole UTC milliseconds (CORE-TYPE-014).
func ValidateAndFloorTimestamp(t time.Time, field string) (time.Time, error) {
	if t.Before(unixEpoch) {
		return time.Time{}, NewValidationError(field, "timestamp must not precede 1970-01-01T00:00:00Z")
	}
	if t.Unix() > maxSafeUnixMS/1000 {
		return time.Time{}, NewValidationError(field, "timestamp exceeds safe millisecond range")
	}
	ms := t.UnixMilli()
	if ms < 0 || ms > maxSafeUnixMS {
		return time.Time{}, NewValidationError(field, "timestamp out of safe millisecond range")
	}
	return time.UnixMilli(ms).UTC(), nil
}

// ParseRFC3339Timestamp parses an RFC 3339 timestamp with explicit Z or ±HH:MM offset,
// rejecting leap seconds (:60) and pre-1970 instants, and floors to whole UTC milliseconds.
func ParseRFC3339Timestamp(raw, field string) (time.Time, error) {
	if err := ValidateAssignables(raw, field); err != nil {
		return time.Time{}, err
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, NewValidationError(field, fmt.Sprintf("invalid RFC 3339 timestamp %q", raw))
	}
	return ValidateAndFloorTimestamp(parsed, field)
}

// LabelKeyFold returns the ASCII lowercase comparison key for a LabelKey (CORE-TYPE-015).
func LabelKeyFold(key string) string {
	return strings.ToLower(key)
}
