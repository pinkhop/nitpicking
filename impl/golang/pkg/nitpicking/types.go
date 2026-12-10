package nitpicking

import "time"

// Priority represents the five ordered urgency levels from P0 (highest) to P4 (lowest).
type Priority string

const (
	PriorityP0 Priority = "P0"
	PriorityP1 Priority = "P1"
	PriorityP2 Priority = "P2"
	PriorityP3 Priority = "P3"
	PriorityP4 Priority = "P4"
)

// Rank returns 0..4 for P0..P4, or -1 for an invalid Priority.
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
		return -1
	}
}

// IsValid reports whether p is one of the canonical priorities P0..P4.
func (p Priority) IsValid() bool {
	return p.Rank() >= 0
}

// State represents the three user-visible ticket lifecycle states.
type State string

const (
	StateOpen     State = "open"
	StateDeferred State = "deferred"
	StateClosed   State = "closed"
)

// IsValid reports whether s is one of open, deferred, or closed.
func (s State) IsValid() bool {
	switch s {
	case StateOpen, StateDeferred, StateClosed:
		return true
	default:
		return false
	}
}

// ReasonNotReady represents a single computed readiness blocking condition token.
type ReasonNotReady string

const (
	ReasonClaimed             ReasonNotReady = "claimed"
	ReasonBlocked             ReasonNotReady = "blocked"
	ReasonAncestorBlocked     ReasonNotReady = "ancestor_blocked"
	ReasonAncestorClosed      ReasonNotReady = "ancestor_closed"
	ReasonAncestorDeferred    ReasonNotReady = "ancestor_deferred"
	ReasonAncestorMissing     ReasonNotReady = "ancestor_missing"
	ReasonAncestorCycle       ReasonNotReady = "ancestor_cycle"
	ReasonDescendantsOpen     ReasonNotReady = "descendants_open"
	ReasonDescendantsDeferred ReasonNotReady = "descendants_deferred"
	ReasonDescendantsClosed   ReasonNotReady = "descendants_closed"
	ReasonDeferred            ReasonNotReady = "deferred"
	ReasonClosed              ReasonNotReady = "closed"
)

// AllReasonsNotReady returns a fresh slice of all 12 canonical ReasonNotReady tokens.
func AllReasonsNotReady() []ReasonNotReady {
	return []ReasonNotReady{
		ReasonClaimed,
		ReasonBlocked,
		ReasonAncestorBlocked,
		ReasonAncestorClosed,
		ReasonAncestorDeferred,
		ReasonAncestorMissing,
		ReasonAncestorCycle,
		ReasonDescendantsOpen,
		ReasonDescendantsDeferred,
		ReasonDescendantsClosed,
		ReasonDeferred,
		ReasonClosed,
	}
}

// RelationshipType represents a supported ticket relationship type.
type RelationshipType string

const (
	RelBlockedBy RelationshipType = "blocked_by"
	RelBlocks    RelationshipType = "blocks"
	RelRelatedTo RelationshipType = "related_to"
)

// FieldName identifies a mutable scalar field on a ticket.
type FieldName string

const (
	FieldTitle              FieldName = "title"
	FieldDescription        FieldName = "description"
	FieldAcceptanceCriteria FieldName = "acceptance_criteria"
	FieldPriority           FieldName = "priority"
	FieldParent             FieldName = "parent"
)

// ChildMode specifies how DeleteTicket handles non-deleted children of the target ticket.
type ChildMode string

const (
	ChildModeDelete   ChildMode = "delete"
	ChildModeDetach   ChildMode = "detach"
	ChildModeDangling ChildMode = "dangling"
)

// ClaimMode specifies how multi-ticket transitions handle claimed targeted tickets.
type ClaimMode string

const (
	ClaimModeFailOnClaimed ClaimMode = "fail_on_claimed"
	ClaimModeSkipClaimed   ClaimMode = "skip_claimed"
)

// Label is a key:value pair attached to a ticket.
type Label struct {
	Key   string
	Value string
}

// LabelFilter matches tickets carrying a label with Key (exact Value or wildcard key:*).
type LabelFilter struct {
	Key      string
	Value    string
	Wildcard bool
}

// ExactLabelFilter constructs an exact key:value LabelFilter.
func ExactLabelFilter(key, value string) LabelFilter {
	return LabelFilter{Key: key, Value: value}
}

// WildcardLabelFilter constructs a key:* presence LabelFilter.
func WildcardLabelFilter(key string) LabelFilter {
	return LabelFilter{Key: key, Wildcard: true}
}

// Comment is an immutable comment appended to a ticket.
type Comment struct {
	ID        string
	Author    string
	Body      string
	CreatedAt time.Time
}

// Ticket represents the full materialized state of a non-deleted ticket.
type Ticket struct {
	ID                 string
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           Priority
	State              State
	Author             string
	Parent             *string
	Labels             []Label
	CreatedAt          time.Time
	Ready              bool
	ReasonsNotReady    []ReasonNotReady
	Claimed            bool
	ClaimAuthor        string
	ClaimedAt          *time.Time
	BlockedBy          []string
	Blocks             []string
	RelatedTo          []string
	Comments           []Comment
	ChildCount         int
}

// HistoryEntry represents one durable mutation in a ticket's audit history.
type HistoryEntry struct {
	OpID     string
	Author   string
	WallTime time.Time
	OpType   OpType
	Payload  OperationPayload
}

// NullableField represents an optional partial-update field distinguishing
// omitted (Set=false), explicit clear/null (Set=true, Null=true), and set value.
type NullableField[T any] struct {
	Set   bool
	Null  bool
	Value T
}

// SetField constructs a NullableField set to value.
func SetField[T any](value T) NullableField[T] {
	return NullableField[T]{Set: true, Value: value}
}

// ClearField constructs a NullableField explicitly cleared to null/empty.
func ClearField[T any]() NullableField[T] {
	return NullableField[T]{Set: true, Null: true}
}
