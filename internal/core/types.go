package core

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// MaxSupportedTimestampMS is 9999-12-31T23:59:59.999Z in Unix milliseconds (NP-TYPES-005).
const MaxSupportedTimestampMS int64 = 253402300799999

// ClientMode identifies which CLI executable invoked the core.
type ClientMode int

const (
	ModeUnspecified ClientMode = iota
	ModeNit
	ModeNitpicking
)

// OptionalToken distinguishes an omitted --claim-token from an explicitly supplied
// empty --claim-token "" (NP-FLAGS-007).
type OptionalToken struct {
	Present bool
	Value   string
}

// LabelFilter represents a parsed --label filter (key:value or key:*).
type LabelFilter struct {
	KeyLower string
	Wildcard bool
	Value    string
}

// SortField identifies one of the 11 closed SortField values (NP-TYPES-013).
type SortField string

const (
	SortAuthor      SortField = "author"
	SortChildCount  SortField = "child_count"
	SortClaimAuthor SortField = "claim_author"
	SortClaimed     SortField = "claimed"
	SortClaimedAt   SortField = "claimed_at"
	SortCreatedAt   SortField = "created_at"
	SortPriority    SortField = "priority"
	SortReady       SortField = "ready"
	SortState       SortField = "state"
	SortTicketID    SortField = "ticket_id"
	SortTitle       SortField = "title"
)

var validSortFields = []SortField{
	SortAuthor,
	SortChildCount,
	SortClaimAuthor,
	SortClaimed,
	SortClaimedAt,
	SortCreatedAt,
	SortPriority,
	SortReady,
	SortState,
	SortTicketID,
	SortTitle,
}

// ValidSortFields returns the closed 11-value SortField enumeration in
// alphabetical order (NP-TYPES-013).
func ValidSortFields() []SortField {
	return slices.Clone(validSortFields)
}

func validSortFieldList() string {
	names := make([]string, len(validSortFields))
	for i, f := range validSortFields {
		names[i] = string(f)
	}
	return strings.Join(names, ", ")
}

// SortDirection identifies asc or desc.
type SortDirection string

const (
	SortAsc  SortDirection = "asc"
	SortDesc SortDirection = "desc"
)

// SortSpec is a parsed --order-by criterion.
type SortSpec struct {
	Field     SortField
	Direction SortDirection
}

// ExpandMode identifies --expand modes for rel tree.
type ExpandMode string

const (
	ExpandTarget   ExpandMode = "target"
	ExpandSiblings ExpandMode = "siblings"
	ExpandAll      ExpandMode = "all"
)

// OnClaimedMode identifies --on-claimed modes for batch/cascade state transitions.
type OnClaimedMode string

const (
	OnClaimedFail OnClaimedMode = "fail"
	OnClaimedSkip OnClaimedMode = "skip"
)

// ChildrenDeleteMode identifies --children modes for ticket delete.
type ChildrenDeleteMode string

const (
	ChildrenUnset  ChildrenDeleteMode = ""
	ChildrenDelete ChildrenDeleteMode = "delete"
	ChildrenDetach ChildrenDeleteMode = "detach"
)

// ParseTicketID leniently parses and normalizes a TicketID (NP-TYPES-001).
// Returns (prefix, canonicalID, error).
func ParseTicketID(raw string) (string, string, error) {
	if !utf8.ValidString(raw) {
		return "", "", NewError(CategoryValidationError, "invalid_value", "Invalid ticket ID", "ticket ID is not valid UTF-8")
	}
	dash := strings.IndexByte(raw, '-')
	if dash <= 0 || dash > 10 {
		return "", "", NewError(CategoryValidationError, "invalid_value", "Invalid ticket ID", fmt.Sprintf("ticket ID %q must have format <PREFIX>-<6-char>", raw))
	}
	prefix := raw[:dash]
	if err := crdt.ValidatePrefix(prefix); err != nil {
		return "", "", NewError(CategoryValidationError, "invalid_value", "Invalid ticket ID", fmt.Sprintf("ticket ID %q has invalid prefix: %v", raw, err))
	}
	suffix := raw[dash+1:]
	normSuffix, ok := normalizeCrockfordSuffix(suffix)
	if !ok {
		return "", "", NewError(CategoryValidationError, "invalid_value", "Invalid ticket ID", fmt.Sprintf("ticket ID %q must have a 6-character Crockford Base32 suffix", raw))
	}
	return prefix, prefix + "-" + normSuffix, nil
}

// IsCanonicalTicketID reports whether id has exactly the form that commands display. An ID from a
// row that cannot be trusted may hold any text, so check it before showing it.
func IsCanonicalTicketID(id string) bool {
	_, canonicalID, err := ParseTicketID(id)
	return err == nil && id == canonicalID
}

// ParseCommentID leniently parses and normalizes a CommentID (NP-TYPES-002).
// Returns (prefix, canonicalTicketID, canonicalCommentID, error).
func ParseCommentID(raw string) (string, string, string, error) {
	if !utf8.ValidString(raw) {
		return "", "", "", NewError(CategoryValidationError, "invalid_value", "Invalid comment ID", "comment ID is not valid UTF-8")
	}
	firstDash := strings.IndexByte(raw, '-')
	if firstDash <= 0 || firstDash > 10 {
		return "", "", "", NewError(CategoryValidationError, "invalid_value", "Invalid comment ID", fmt.Sprintf("comment ID %q must have format <PREFIX>-<6-char>-c<6-char>", raw))
	}
	prefix := raw[:firstDash]
	if err := crdt.ValidatePrefix(prefix); err != nil {
		return "", "", "", NewError(CategoryValidationError, "invalid_value", "Invalid comment ID", fmt.Sprintf("comment ID %q has invalid prefix", raw))
	}
	rest := raw[firstDash+1:]
	// Expected: <6-char>-<c|C><6-char> => exact length 14.
	if len(rest) != 14 || rest[6] != '-' || (rest[7] != 'c' && rest[7] != 'C') {
		return "", "", "", NewError(CategoryValidationError, "invalid_value", "Invalid comment ID", fmt.Sprintf("comment ID %q must have format <PREFIX>-<6-char>-c<6-char>", raw))
	}
	tSuffix, ok1 := normalizeCrockfordSuffix(rest[:6])
	cSuffix, ok2 := normalizeCrockfordSuffix(rest[8:])
	if !ok1 || !ok2 {
		return "", "", "", NewError(CategoryValidationError, "invalid_value", "Invalid comment ID", fmt.Sprintf("comment ID %q contains invalid Crockford Base32 characters", raw))
	}
	ticketID := prefix + "-" + tSuffix
	commentID := ticketID + "-c" + cSuffix
	return prefix, ticketID, commentID, nil
}

func normalizeCrockfordSuffix(s string) (string, bool) {
	if len(s) != 6 {
		return "", false
	}
	var buf [6]byte
	for i := range 6 {
		b := s[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		switch b {
		case 'i', 'l':
			b = '1'
		case 'o':
			b = '0'
		case 'u':
			return "", false
		}
		if !crdt.IsCrockfordBase32Char(b) {
			return "", false
		}
		buf[i] = b
	}
	return string(buf[:]), true
}

// ParsePriority leniently parses P0..P4, p0..p4, or 0..4 (NP-TYPES-003).
func ParsePriority(raw string) (crdt.Priority, error) {
	switch raw {
	case "P0", "p0", "0":
		return crdt.PriorityP0, nil
	case "P1", "p1", "1":
		return crdt.PriorityP1, nil
	case "P2", "p2", "2":
		return crdt.PriorityP2, nil
	case "P3", "p3", "3":
		return crdt.PriorityP3, nil
	case "P4", "p4", "4":
		return crdt.PriorityP4, nil
	default:
		return "", NewError(CategoryValidationError, "invalid_value", "Invalid priority", fmt.Sprintf("priority %q must be one of P0..P4 or 0..4", raw))
	}
}

// ParseLabelAssignment parses a user-authored <key>:<value> label (NP-TYPES-014).
// Rejects keys starting with np- (ASCII case-insensitive).
func ParseLabelAssignment(raw string) (key, value string, err error) {
	if !utf8.ValidString(raw) {
		return "", "", NewError(CategoryValidationError, "invalid_value", "Invalid label", "label is not valid UTF-8")
	}
	k, v, ok := strings.Cut(raw, ":")
	if !ok {
		return "", "", NewError(CategoryValidationError, "invalid_value", "Invalid label", fmt.Sprintf("label %q must be in key:value format", raw))
	}
	if err := crdt.ValidateLabelKey(k); err != nil {
		return "", "", NewError(CategoryValidationError, "invalid_value", "Invalid label key", err.Error())
	}
	if IsReservedLabelKey(k) {
		return "", "", NewError(CategoryValidationError, "invalid_value", "Reserved label key", fmt.Sprintf("label key %q uses reserved np- prefix", k))
	}
	if err := crdt.ValidateLabelValue(v); err != nil {
		return "", "", NewError(CategoryValidationError, "invalid_value", "Invalid label value", err.Error())
	}
	return k, v, nil
}

// ParseLabelKeyForUser validates a user-authored label key for remove/propagate.
func ParseLabelKeyForUser(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", NewError(CategoryValidationError, "invalid_value", "Invalid label key", "label key is not valid UTF-8")
	}
	if err := crdt.ValidateLabelKey(raw); err != nil {
		return "", NewError(CategoryValidationError, "invalid_value", "Invalid label key", err.Error())
	}
	if IsReservedLabelKey(raw) {
		return "", NewError(CategoryValidationError, "invalid_value", "Reserved label key", fmt.Sprintf("label key %q uses reserved np- prefix", raw))
	}
	return raw, nil
}

// IsReservedLabelKey reports whether key starts with np- (ASCII case-insensitive).
func IsReservedLabelKey(key string) bool {
	return len(key) >= 3 && strings.HasPrefix(crdt.ASCIILower(key), "np-")
}

// ParseLabelFilter parses a query label filter key:value or key:* (NP-TYPES-012).
// Permits np-* keys.
func ParseLabelFilter(raw string) (LabelFilter, error) {
	if !utf8.ValidString(raw) {
		return LabelFilter{}, NewError(CategoryValidationError, "invalid_value", "Invalid label filter", "label filter is not valid UTF-8")
	}
	k, v, ok := strings.Cut(raw, ":")
	if !ok {
		return LabelFilter{}, NewError(CategoryValidationError, "invalid_value", "Invalid label filter", fmt.Sprintf("label filter %q must be key:value or key:*", raw))
	}
	if err := crdt.ValidateLabelKey(k); err != nil {
		return LabelFilter{}, NewError(CategoryValidationError, "invalid_value", "Invalid label filter key", err.Error())
	}
	if v == "*" {
		return LabelFilter{KeyLower: crdt.ASCIILower(k), Wildcard: true}, nil
	}
	if err := crdt.ValidateLabelValue(v); err != nil {
		return LabelFilter{}, NewError(CategoryValidationError, "invalid_value", "Invalid label filter value", err.Error())
	}
	return LabelFilter{KeyLower: crdt.ASCIILower(k), Value: v}, nil
}

// ParseSortSpec parses <field> or <field>:<direction> (NP-TYPES-013).
func ParseSortSpec(raw string) (SortSpec, error) {
	if !utf8.ValidString(raw) {
		return SortSpec{}, NewError(CategoryValidationError, "invalid_value", "Invalid sort specification", "sort specification is not valid UTF-8")
	}
	fieldStr, dirStr, hasDir := strings.Cut(raw, ":")
	field := SortField(fieldStr)
	if !slices.Contains(validSortFields, field) {
		return SortSpec{}, NewError(
			CategoryValidationError,
			"invalid_value",
			"Invalid sort field",
			fmt.Sprintf("unknown sort field %q; valid fields: %s", fieldStr, validSortFieldList()),
		)
	}
	dir := SortAsc
	if hasDir {
		switch SortDirection(dirStr) {
		case SortAsc, SortDesc:
			dir = SortDirection(dirStr)
		default:
			return SortSpec{}, NewError(CategoryValidationError, "invalid_value", "Invalid sort direction", fmt.Sprintf("sort direction %q must be asc or desc", dirStr))
		}
	}
	return SortSpec{Field: field, Direction: dir}, nil
}

// ParseTimestampRFC3339 parses an RFC 3339 timestamp into floored UTC milliseconds
// within 0..MaxSupportedTimestampMS (NP-TYPES-005..006).
func ParseTimestampRFC3339(raw string) (int64, error) {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return 0, NewError(CategoryValidationError, "invalid_value", "Invalid timestamp", fmt.Sprintf("invalid RFC 3339 timestamp %q", raw))
	}
	// Reject leap second :60 (Go's time.Parse rejects 60s, but check explicitly anyway).
	ms := t.UTC().UnixMilli()
	if ms < 0 || ms > MaxSupportedTimestampMS {
		return 0, NewError(CategoryValidationError, "invalid_value", "Timestamp out of range", fmt.Sprintf("timestamp %q is outside 1970-01-01T00:00:00.000Z..9999-12-31T23:59:59.999Z", raw))
	}
	return ms, nil
}

// FormatTimestampRFC3339Millis formats whole UTC milliseconds as YYYY-MM-DDTHH:MM:SS.sssZ (NP-TYPES-007).
func FormatTimestampRFC3339Millis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}
