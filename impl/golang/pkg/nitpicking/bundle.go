package nitpicking

import (
	"cmp"
	"strings"
	"time"
)

// OpType identifies one of the nine durable Causal Tree operation kinds.
type OpType string

const (
	OpTicketCreate OpType = "ticket_create"
	OpFieldUpdate  OpType = "field_update"
	OpStateSet     OpType = "state_set"
	OpTicketDelete OpType = "ticket_delete"
	OpLabelSet     OpType = "label_set"
	OpLabelRemove  OpType = "label_remove"
	OpRelAdd       OpType = "rel_add"
	OpRelRemove    OpType = "rel_remove"
	OpCommentAdd   OpType = "comment_add"
)

// HLC is a Hybrid Logical Clock pair (physical_ms, logical_counter).
type HLC struct {
	PhysicalMS     int64
	LogicalCounter int64
}

// Bundle is the canonical, implementation-neutral CRDT representation of a workspace.
type Bundle struct {
	Version    int64
	Prefix     string
	Operations []Operation
}

// Operation is an immutable Causal Tree operation record inside a Bundle.
type Operation struct {
	OpID         string
	CausalParent *string
	ReplicaID    string
	HLC          HLC
	WallTime     time.Time
	Author       string
	TicketID     string
	OpType       OpType
	Payload      OperationPayload
}

// OperationPayload is a sealed interface implemented by typed operation payloads.
type OperationPayload interface {
	operationPayload()
}

// TicketCreatePayload carries the initial fields for a ticket_create operation.
type TicketCreatePayload struct {
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           Priority
	State              State
	Parent             *string
}

func (TicketCreatePayload) operationPayload() {}

// FieldUpdatePayload carries the field and new value for a field_update operation.
type FieldUpdatePayload struct {
	Field         FieldName
	StringValue   *string
	PriorityValue *Priority
	ParentValue   *string
}

func (FieldUpdatePayload) operationPayload() {}

// StateSetPayload carries the target state for a state_set operation.
type StateSetPayload struct {
	State State
}

func (StateSetPayload) operationPayload() {}

// TicketDeletePayload carries observed leaf operation IDs for a ticket_delete operation.
type TicketDeletePayload struct {
	ObservedLeafOps []string
}

func (TicketDeletePayload) operationPayload() {}

// LabelSetPayload carries key and value for a label_set operation.
type LabelSetPayload struct {
	Key   string
	Value string
}

func (LabelSetPayload) operationPayload() {}

// LabelRemovePayload carries the key for a label_remove operation.
type LabelRemovePayload struct {
	Key string
}

func (LabelRemovePayload) operationPayload() {}

// RelAddPayload carries relationship type and target for a rel_add operation.
type RelAddPayload struct {
	RelType  RelationshipType
	TargetID string
}

func (RelAddPayload) operationPayload() {}

// RelRemovePayload carries relationship type and target for a rel_remove operation.
type RelRemovePayload struct {
	RelType  RelationshipType
	TargetID string
}

func (RelRemovePayload) operationPayload() {}

// CommentAddPayload carries comment ID and body for a comment_add operation.
type CommentAddPayload struct {
	CommentID string
	Body      string
}

func (CommentAddPayload) operationPayload() {}

// CompareOperationStamp compares two operations by their 4-tuple stamp
// (hlc.physical_ms, hlc.logical_counter, replica_id, op_id) using integer
// order for HLC fields and unsigned UTF-8 byte order for string fields.
func CompareOperationStamp(left, right Operation) int {
	return cmp.Or(
		cmp.Compare(left.HLC.PhysicalMS, right.HLC.PhysicalMS),
		cmp.Compare(left.HLC.LogicalCounter, right.HLC.LogicalCounter),
		strings.Compare(left.ReplicaID, right.ReplicaID),
		strings.Compare(left.OpID, right.OpID),
	)
}
