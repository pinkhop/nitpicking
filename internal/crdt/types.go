package crdt

import (
	"cmp"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxSafeUint is the maximum integer representable in bundle-format/v1 (2^53 - 1).
const MaxSafeUint uint64 = (1 << 53) - 1

// CrockfordAlphabet is the canonical 32-character lowercase Crockford Base32 alphabet.
const CrockfordAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// Priority represents the five ticket priority levels.
type Priority string

const (
	PriorityP0 Priority = "P0"
	PriorityP1 Priority = "P1"
	PriorityP2 Priority = "P2"
	PriorityP3 Priority = "P3"
	PriorityP4 Priority = "P4"
)

// Valid reports whether p is a canonical priority value.
func (p Priority) Valid() bool {
	switch p {
	case PriorityP0, PriorityP1, PriorityP2, PriorityP3, PriorityP4:
		return true
	default:
		return false
	}
}

// Rank returns the numeric urgency rank (0 for P0 .. 4 for P4).
func (p Priority) Rank() int {
	switch p {
	case PriorityP0:
		return 0
	case PriorityP1:
		return 1
	case PriorityP2:
		return 2
	case PriorityP3:
		return 3
	case PriorityP4:
		return 4
	default:
		return 99
	}
}

// State represents the three user-visible ticket lifecycle states.
type State string

const (
	StateOpen     State = "open"
	StateDeferred State = "deferred"
	StateClosed   State = "closed"
)

// Valid reports whether s is a canonical lifecycle state.
func (s State) Valid() bool {
	switch s {
	case StateOpen, StateDeferred, StateClosed:
		return true
	default:
		return false
	}
}

// Rank returns the sort rank for state (open < deferred < closed).
func (s State) Rank() int {
	switch s {
	case StateOpen:
		return 0
	case StateDeferred:
		return 1
	case StateClosed:
		return 2
	default:
		return 99
	}
}

// OpType identifies one of the 10 Causal Tree operation variants.
type OpType string

const (
	OpTicketCreate  OpType = "ticket_create"
	OpFieldUpdate   OpType = "field_update"
	OpStateSet      OpType = "state_set"
	OpTicketDelete  OpType = "ticket_delete"
	OpLabelSet      OpType = "label_set"
	OpLabelRemove   OpType = "label_remove"
	OpBlockingSet   OpType = "blocking_set"
	OpRelatedSet    OpType = "related_set"
	OpCommentAdd    OpType = "comment_add"
	OpBranchDismiss OpType = "branch_dismiss"
)

// FieldName identifies a mutable scalar ticket field.
type FieldName string

const (
	FieldTitle              FieldName = "title"
	FieldDescription        FieldName = "description"
	FieldAcceptanceCriteria FieldName = "acceptance_criteria"
	FieldPriority           FieldName = "priority"
	FieldParent             FieldName = "parent"
)

// Valid reports whether f is a canonical scalar field name.
func (f FieldName) Valid() bool {
	switch f {
	case FieldTitle, FieldDescription, FieldAcceptanceCriteria, FieldPriority, FieldParent:
		return true
	default:
		return false
	}
}

// BlockingDirection identifies the direction of a pair-scoped blocking_set operation.
type BlockingDirection string

const (
	BlockingNone        BlockingDirection = "none"
	BlockingABlockedByB BlockingDirection = "a_blocked_by_b"
	BlockingBBlockedByA BlockingDirection = "b_blocked_by_a"
)

// Valid reports whether d is a canonical blocking direction.
func (d BlockingDirection) Valid() bool {
	switch d {
	case BlockingNone, BlockingABlockedByB, BlockingBBlockedByA:
		return true
	default:
		return false
	}
}

// RelatedState identifies the presence state of a pair-scoped related_set operation.
type RelatedState string

const (
	RelatedAbsent  RelatedState = "absent"
	RelatedPresent RelatedState = "present"
)

// Valid reports whether s is a canonical related_set state.
func (s RelatedState) Valid() bool {
	switch s {
	case RelatedAbsent, RelatedPresent:
		return true
	default:
		return false
	}
}

// HLC is a Hybrid Logical Clock timestamp pair.
type HLC struct {
	PhysicalMS     uint64
	LogicalCounter uint64
}

// CompareHLC compares two HLC values lexicographically.
func CompareHLC(a, b HLC) int {
	if c := cmp.Compare(a.PhysicalMS, b.PhysicalMS); c != 0 {
		return c
	}
	return cmp.Compare(a.LogicalCounter, b.LogicalCounter)
}

// Operation is a single immutable Causal Tree operation.
type Operation struct {
	OpID         string
	CausalParent *string
	ReplicaID    string
	HLC          HLC
	WallTimeMS   uint64
	Author       string
	TicketID     string    // Ticket-scoped operations only.
	Endpoints    [2]string // Pair-scoped operations only (blocking_set, related_set).
	OpType       OpType
	Payload      Payload
}

// CompareStamp compares two operations by the canonical 4-tuple stamp order:
// (hlc.physical_ms, hlc.logical_counter, replica_id, op_id).
func CompareStamp(a, b Operation) int {
	if c := CompareHLC(a.HLC, b.HLC); c != 0 {
		return c
	}
	if c := strings.Compare(a.ReplicaID, b.ReplicaID); c != 0 {
		return c
	}
	return strings.Compare(a.OpID, b.OpID)
}

// Payload holds the typed operation-specific payload.
type Payload struct {
	// ticket_create
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           Priority
	State              State
	Parent             *string

	// field_update
	Field      FieldName
	FieldValue *string // nil represents JSON null (only valid for FieldParent)

	// label_set / label_remove
	LabelKey   string
	LabelValue string

	// ticket_delete
	ObservedLeafOps []string

	// blocking_set
	BlockingDirection BlockingDirection

	// related_set
	RelatedState RelatedState

	// comment_add
	CommentID       string
	CommentBody     string
	ObservedSlotOps []string
}

// Bundle is the logical representation of a bundle-format/v1 archive.
type Bundle struct {
	Version    uint64
	Prefix     string
	Operations []Operation
}

// ASCIILower folds ASCII uppercase letters A-Z to a-z without modifying other bytes.
func ASCIILower(s string) string {
	hasUpper := false
	for i := range len(s) {
		if s[i] >= 'A' && s[i] <= 'Z' {
			hasUpper = true
			break
		}
	}
	if !hasUpper {
		return s
	}
	b := make([]byte, len(s))
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b[i] = c
	}
	return string(b)
}

// IsCrockfordBase32Char reports whether b is a canonical lowercase Crockford Base32 character.
func IsCrockfordBase32Char(b byte) bool {
	return strings.IndexByte(CrockfordAlphabet, b) >= 0
}

// ValidateAssignables verifies that s is valid UTF-8 containing only RFC 9839 Unicode Assignables.
func ValidateAssignables(s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("invalid UTF-8 encoding")
	}
	for _, r := range s {
		switch {
		case r <= 0x1F && r != '\t' && r != '\n' && r != '\r':
			return fmt.Errorf("disallowed C0 control character U+%04X", r)
		case r == 0x7F:
			return fmt.Errorf("disallowed DEL character U+007F")
		case r >= 0x80 && r <= 0x9F:
			return fmt.Errorf("disallowed C1 control character U+%04X", r)
		case r >= 0xFDD0 && r <= 0xFDEF:
			return fmt.Errorf("disallowed Unicode noncharacter U+%04X", r)
		case (r & 0xFFFE) == 0xFFFE:
			return fmt.Errorf("disallowed Unicode noncharacter U+%04X", r)
		}
	}
	return nil
}

// ValidatePrefix validates a canonical project prefix (1..10 uppercase ASCII letters).
func ValidatePrefix(prefix string) error {
	if len(prefix) < 1 || len(prefix) > 10 {
		return fmt.Errorf("prefix length must be 1..10, got %d", len(prefix))
	}
	for i := range len(prefix) {
		if prefix[i] < 'A' || prefix[i] > 'Z' {
			return fmt.Errorf("prefix must contain only uppercase ASCII letters")
		}
	}
	return nil
}

// ValidateTicketID validates a canonical TicketID matching prefix.
func ValidateTicketID(id, prefix string) error {
	if !strings.HasPrefix(id, prefix) || len(id) != len(prefix)+7 || id[len(prefix)] != '-' {
		return fmt.Errorf("ticket_id %q does not match canonical format %s-<6-char>", id, prefix)
	}
	suffix := id[len(prefix)+1:]
	for i := range len(suffix) {
		if !IsCrockfordBase32Char(suffix[i]) {
			return fmt.Errorf("ticket_id %q has invalid Crockford Base32 suffix", id)
		}
	}
	return nil
}

// ValidateCommentID validates a canonical CommentID matching ticketID.
func ValidateCommentID(id, ticketID string) error {
	if !strings.HasPrefix(id, ticketID) || len(id) != len(ticketID)+8 || id[len(ticketID)] != '-' || id[len(ticketID)+1] != 'c' {
		return fmt.Errorf("comment_id %q does not match canonical format %s-c<6-char>", id, ticketID)
	}
	suffix := id[len(ticketID)+2:]
	for i := range len(suffix) {
		if !IsCrockfordBase32Char(suffix[i]) {
			return fmt.Errorf("comment_id %q has invalid Crockford Base32 suffix", id)
		}
	}
	return nil
}

// ValidateTitle validates a ticket title (NPB1-TYPE-006).
func ValidateTitle(s string) error {
	if err := ValidateAssignables(s); err != nil {
		return err
	}
	if s == "" {
		return fmt.Errorf("title must not be empty")
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return nil
		}
	}
	return fmt.Errorf("title must contain at least one letter or number")
}

// ValidateAuthor validates an author name (NPB1-TYPE-007).
func ValidateAuthor(s string) error {
	if err := ValidateAssignables(s); err != nil {
		return err
	}
	runes := utf8.RuneCountInString(s)
	if runes < 1 || runes > 64 {
		return fmt.Errorf("author length must be 1..64 characters, got %d", runes)
	}
	hasLN := false
	for _, r := range s {
		if unicode.Is(unicode.White_Space, r) {
			return fmt.Errorf("author must not contain whitespace")
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			hasLN = true
		}
	}
	if !hasLN {
		return fmt.Errorf("author must contain at least one letter or number")
	}
	return nil
}

// ValidateLabelKey validates a label key (NPB1-TYPE-008).
func ValidateLabelKey(s string) error {
	if len(s) < 1 || len(s) > 64 {
		return fmt.Errorf("label key length must be 1..64 ASCII bytes, got %d", len(s))
	}
	first := s[0]
	if !((first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z') || first == '_') {
		return fmt.Errorf("label key must start with [A-Za-z_]")
	}
	for i := 1; i < len(s); i++ {
		b := s[i]
		if b < 0x21 || b > 0x7E || b == ':' {
			return fmt.Errorf("label key contains disallowed byte 0x%02X", b)
		}
	}
	return nil
}

// ValidateLabelValue validates a label value (NPB1-TYPE-008).
func ValidateLabelValue(s string) error {
	if err := ValidateAssignables(s); err != nil {
		return err
	}
	if len(s) < 1 || len(s) > 256 {
		return fmt.Errorf("label value length must be 1..256 UTF-8 bytes, got %d", len(s))
	}
	hasLN := false
	for _, r := range s {
		if unicode.Is(unicode.White_Space, r) {
			return fmt.Errorf("label value must not contain whitespace")
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			hasLN = true
		}
	}
	if !hasLN {
		return fmt.Errorf("label value must contain at least one letter or number")
	}
	return nil
}

// ValidateCommentBody validates a comment body or closing reason (NPB1-TYPE-009).
func ValidateCommentBody(s string) error {
	if err := ValidateAssignables(s); err != nil {
		return err
	}
	for _, r := range s {
		if !unicode.Is(unicode.White_Space, r) {
			return nil
		}
	}
	return fmt.Errorf("comment body must contain at least one non-whitespace character")
}

// ValidateTokenASCII validates an op_id or replica_id (non-empty printable non-whitespace ASCII).
func ValidateTokenASCII(s string) error {
	if s == "" {
		return fmt.Errorf("identifier must not be empty")
	}
	for i := range len(s) {
		if s[i] < 0x21 || s[i] > 0x7E {
			return fmt.Errorf("identifier contains non-printable or whitespace byte 0x%02X", s[i])
		}
	}
	return nil
}

// ValidateTimestampMS validates a bundle-format millisecond timestamp.
func ValidateTimestampMS(ms uint64) error {
	if ms > MaxSafeUint {
		return fmt.Errorf("timestamp %d exceeds max safe integer %d", ms, MaxSafeUint)
	}
	return nil
}
