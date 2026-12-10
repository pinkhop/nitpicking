package bundlev1

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

const (
	maxSafeUint     uint64 = (1 << 53) - 1
	selfDescribedCB uint64 = 55799
)

var (
	unixEpoch   = time.Unix(0, 0).UTC()
	bundleMagic = []byte{'N', 'P', 'B', 0}
	detEncMode  = mustCoreDetEncMode()
)

func mustCoreDetEncMode() cbor.EncMode {
	mode, err := cbor.CoreDetEncOptions().EncMode()
	if err != nil {
		panic(fmt.Sprintf("bundlev1: initialize CoreDetEncMode: %v", err))
	}
	return mode
}

type wireHeader struct {
	Magic          []byte `cbor:"0,keyasint"`
	BundleVersion  uint64 `cbor:"1,keyasint"`
	Prefix         string `cbor:"2,keyasint"`
	OperationCount uint64 `cbor:"3,keyasint"`
}

type wireOperation struct {
	OpID         string    `cbor:"0,keyasint"`
	CausalParent *string   `cbor:"1,keyasint"`
	ReplicaID    string    `cbor:"2,keyasint"`
	HLC          [2]uint64 `cbor:"3,keyasint"`
	WallTimeMS   uint64    `cbor:"4,keyasint"`
	Author       string    `cbor:"5,keyasint"`
	TicketID     string    `cbor:"6,keyasint"`
	OpType       uint64    `cbor:"7,keyasint"`
	Payload      any       `cbor:"8,keyasint"`
}

type wireTicketCreatePayload struct {
	Title              string  `cbor:"0,keyasint"`
	Description        string  `cbor:"1,keyasint"`
	AcceptanceCriteria string  `cbor:"2,keyasint"`
	Priority           uint64  `cbor:"3,keyasint"`
	State              uint64  `cbor:"4,keyasint"`
	Parent             *string `cbor:"5,keyasint"`
}

type wireFieldUpdatePayload struct {
	Field uint64 `cbor:"0,keyasint"`
	Value any    `cbor:"1,keyasint"`
}

type wireStateSetPayload struct {
	State uint64 `cbor:"0,keyasint"`
}

type wireTicketDeletePayload struct {
	ObservedLeafOps []string `cbor:"0,keyasint"`
}

type wireLabelSetPayload struct {
	Key   string `cbor:"0,keyasint"`
	Value string `cbor:"1,keyasint"`
}

type wireLabelRemovePayload struct {
	Key string `cbor:"0,keyasint"`
}

type wireRelPayload struct {
	RelType  uint64 `cbor:"0,keyasint"`
	TargetID string `cbor:"1,keyasint"`
}

type wireCommentAddPayload struct {
	CommentID string `cbor:"0,keyasint"`
	Body      string `cbor:"1,keyasint"`
}

// Encode serializes bundle into a canonical version 1 CBOR Sequence byte slice.
func Encode(bundle nitpicking.Bundle) ([]byte, error) {
	// Step 1: Check bundle_version before any other validation (NPB1-CONF-001).
	if bundle.Version < 0 || uint64(bundle.Version) > maxSafeUint {
		return nil, invalidBundle("bundle_version out of safe uint range")
	}
	if bundle.Version != nitpicking.BundleVersion {
		return nil, unsupportedVersion(uint64(bundle.Version))
	}

	// Step 2: Validate all fields and sort operations before emitting any bytes.
	if uint64(len(bundle.Operations)) > maxSafeUint {
		return nil, invalidBundle("operation_count exceeds safe uint range")
	}
	if !isValidAssignablesText(bundle.Prefix) {
		return nil, invalidBundle("prefix violates RFC 3629 UTF-8 or RFC 9839 Unicode Assignables")
	}

	sortedOps := slices.Clone(bundle.Operations)
	slices.SortFunc(sortedOps, nitpicking.CompareOperationStamp)

	wireOps := make([]wireOperation, len(sortedOps))
	for i, op := range sortedOps {
		if i > 0 && nitpicking.CompareOperationStamp(sortedOps[i-1], op) == 0 {
			return nil, invalidBundle("duplicate 4-tuple operation stamp")
		}
		wop, err := buildWireOperation(op)
		if err != nil {
			return nil, err
		}
		wireOps[i] = wop
	}

	// Step 3: Emit deterministic CBOR Sequence (NPB1-FRAME-001, NPB1-FRAME-002).
	var buf bytes.Buffer
	header := cbor.Tag{
		Number: selfDescribedCB,
		Content: wireHeader{
			Magic:          bundleMagic,
			BundleVersion:  uint64(bundle.Version),
			Prefix:         bundle.Prefix,
			OperationCount: uint64(len(wireOps)),
		},
	}
	hdrBytes, err := detEncMode.Marshal(header)
	if err != nil {
		return nil, invalidBundleWrap("marshal header", err)
	}
	buf.Write(hdrBytes)

	for _, wop := range wireOps {
		opBytes, err := detEncMode.Marshal(wop)
		if err != nil {
			return nil, invalidBundleWrap("marshal operation", err)
		}
		buf.Write(opBytes)
	}

	return buf.Bytes(), nil
}

// EncodeTo validates bundle and writes the canonical version 1 CBOR Sequence to w.
// If validation fails, zero bytes are written to w (NPB1-CONF-001).
func EncodeTo(w io.Writer, bundle nitpicking.Bundle) error {
	data, err := Encode(bundle)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func buildWireOperation(op nitpicking.Operation) (wireOperation, error) {
	if !isValidAssignablesText(op.OpID) ||
		!isValidAssignablesText(op.ReplicaID) ||
		!isValidAssignablesText(op.Author) ||
		!isValidAssignablesText(op.TicketID) {
		return wireOperation{}, invalidBundle("operation envelope text violates RFC 3629 UTF-8 or RFC 9839 Unicode Assignables")
	}
	if op.CausalParent != nil && !isValidAssignablesText(*op.CausalParent) {
		return wireOperation{}, invalidBundle("causal_parent violates RFC 3629 UTF-8 or RFC 9839 Unicode Assignables")
	}
	if op.HLC.PhysicalMS < 0 || uint64(op.HLC.PhysicalMS) > maxSafeUint {
		return wireOperation{}, invalidBundle("hlc.physical_ms out of safe uint range")
	}
	if op.HLC.LogicalCounter < 0 || uint64(op.HLC.LogicalCounter) > maxSafeUint {
		return wireOperation{}, invalidBundle("hlc.logical_counter out of safe uint range")
	}

	wallTimeMS, err := encodeWallTimeMS(op.WallTime)
	if err != nil {
		return wireOperation{}, err
	}

	opCode, err := encodeOpType(op.OpType)
	if err != nil {
		return wireOperation{}, err
	}
	if (op.CausalParent == nil) != (op.OpType == nitpicking.OpTicketCreate) {
		return wireOperation{}, invalidBundle("causal_parent nullability does not match op_type")
	}

	payload, err := buildWirePayload(op.OpType, op.Payload)
	if err != nil {
		return wireOperation{}, err
	}

	return wireOperation{
		OpID:         op.OpID,
		CausalParent: op.CausalParent,
		ReplicaID:    op.ReplicaID,
		HLC:          [2]uint64{uint64(op.HLC.PhysicalMS), uint64(op.HLC.LogicalCounter)},
		WallTimeMS:   wallTimeMS,
		Author:       op.Author,
		TicketID:     op.TicketID,
		OpType:       opCode,
		Payload:      payload,
	}, nil
}

func encodeWallTimeMS(t time.Time) (uint64, error) {
	// Reject any instant strictly prior to 1970-01-01T00:00:00Z BEFORE flooring (NPB1-OP-002).
	if t.Before(unixEpoch) {
		return 0, invalidBundle("wall_time precedes 1970-01-01T00:00:00Z")
	}
	if t.Unix() > int64(maxSafeUint/1000) {
		return 0, invalidBundle("wall_time_ms exceeds safe uint range")
	}
	ms := t.UnixMilli()
	if ms < 0 || uint64(ms) > maxSafeUint {
		return 0, invalidBundle("wall_time_ms out of safe uint range")
	}
	return uint64(ms), nil
}

func buildWirePayload(opType nitpicking.OpType, payload nitpicking.OperationPayload) (any, error) {
	switch opType {
	case nitpicking.OpTicketCreate:
		p, ok := payload.(nitpicking.TicketCreatePayload)
		if !ok {
			return nil, invalidBundle("payload type does not match ticket_create")
		}
		if !isValidAssignablesText(p.Title) ||
			!isValidAssignablesText(p.Description) ||
			!isValidAssignablesText(p.AcceptanceCriteria) {
			return nil, invalidBundle("ticket_create text violates RFC 9839")
		}
		if p.Parent != nil && !isValidAssignablesText(*p.Parent) {
			return nil, invalidBundle("ticket_create parent violates RFC 9839")
		}
		prioCode, err := encodePriority(p.Priority)
		if err != nil {
			return nil, err
		}
		stateCode, err := encodeCreateState(p.State)
		if err != nil {
			return nil, err
		}
		return wireTicketCreatePayload{
			Title:              p.Title,
			Description:        p.Description,
			AcceptanceCriteria: p.AcceptanceCriteria,
			Priority:           prioCode,
			State:              stateCode,
			Parent:             p.Parent,
		}, nil

	case nitpicking.OpFieldUpdate:
		p, ok := payload.(nitpicking.FieldUpdatePayload)
		if !ok {
			return nil, invalidBundle("payload type does not match field_update")
		}
		return buildWireFieldUpdatePayload(p)

	case nitpicking.OpStateSet:
		p, ok := payload.(nitpicking.StateSetPayload)
		if !ok {
			return nil, invalidBundle("payload type does not match state_set")
		}
		stateCode, err := encodeState(p.State)
		if err != nil {
			return nil, err
		}
		return wireStateSetPayload{State: stateCode}, nil

	case nitpicking.OpTicketDelete:
		p, ok := payload.(nitpicking.TicketDeletePayload)
		if !ok {
			return nil, invalidBundle("payload type does not match ticket_delete")
		}
		if len(p.ObservedLeafOps) == 0 {
			return nil, invalidBundle("ticket_delete observed_leaf_ops must be non-empty")
		}
		for _, leafID := range p.ObservedLeafOps {
			if !isValidAssignablesText(leafID) {
				return nil, invalidBundle("observed_leaf_ops element violates RFC 9839")
			}
		}
		return wireTicketDeletePayload{ObservedLeafOps: p.ObservedLeafOps}, nil

	case nitpicking.OpLabelSet:
		p, ok := payload.(nitpicking.LabelSetPayload)
		if !ok {
			return nil, invalidBundle("payload type does not match label_set")
		}
		if !isValidAssignablesText(p.Key) || !isValidAssignablesText(p.Value) {
			return nil, invalidBundle("label_set text violates RFC 9839")
		}
		return wireLabelSetPayload{Key: p.Key, Value: p.Value}, nil

	case nitpicking.OpLabelRemove:
		p, ok := payload.(nitpicking.LabelRemovePayload)
		if !ok {
			return nil, invalidBundle("payload type does not match label_remove")
		}
		if !isValidAssignablesText(p.Key) {
			return nil, invalidBundle("label_remove key violates RFC 9839")
		}
		return wireLabelRemovePayload{Key: p.Key}, nil

	case nitpicking.OpRelAdd:
		p, ok := payload.(nitpicking.RelAddPayload)
		if !ok {
			return nil, invalidBundle("payload type does not match rel_add")
		}
		return buildWireRelPayload(p.RelType, p.TargetID)

	case nitpicking.OpRelRemove:
		p, ok := payload.(nitpicking.RelRemovePayload)
		if !ok {
			return nil, invalidBundle("payload type does not match rel_remove")
		}
		return buildWireRelPayload(p.RelType, p.TargetID)

	case nitpicking.OpCommentAdd:
		p, ok := payload.(nitpicking.CommentAddPayload)
		if !ok {
			return nil, invalidBundle("payload type does not match comment_add")
		}
		if !isValidAssignablesText(p.CommentID) || !isValidAssignablesText(p.Body) {
			return nil, invalidBundle("comment_add text violates RFC 9839")
		}
		return wireCommentAddPayload{CommentID: p.CommentID, Body: p.Body}, nil

	default:
		return nil, invalidBundle("unknown op_type")
	}
}

func buildWireFieldUpdatePayload(p nitpicking.FieldUpdatePayload) (wireFieldUpdatePayload, error) {
	switch p.Field {
	case nitpicking.FieldTitle, nitpicking.FieldDescription, nitpicking.FieldAcceptanceCriteria:
		if p.PriorityValue != nil || p.ParentValue != nil {
			return wireFieldUpdatePayload{}, invalidBundle("string field_update must not set non-string value pointers")
		}
		if p.StringValue == nil {
			return wireFieldUpdatePayload{}, invalidBundle("string field_update requires non-null value")
		}
		if !isValidAssignablesText(*p.StringValue) {
			return wireFieldUpdatePayload{}, invalidBundle("field_update string violates RFC 9839")
		}
		fieldCode, err := encodeFieldName(p.Field)
		if err != nil {
			return wireFieldUpdatePayload{}, err
		}
		return wireFieldUpdatePayload{Field: fieldCode, Value: *p.StringValue}, nil

	case nitpicking.FieldPriority:
		if p.StringValue != nil || p.ParentValue != nil {
			return wireFieldUpdatePayload{}, invalidBundle("priority field_update must not set non-priority value pointers")
		}
		if p.PriorityValue == nil {
			return wireFieldUpdatePayload{}, invalidBundle("priority field_update requires non-null value")
		}
		prioCode, err := encodePriority(*p.PriorityValue)
		if err != nil {
			return wireFieldUpdatePayload{}, err
		}
		return wireFieldUpdatePayload{Field: 3, Value: prioCode}, nil

	case nitpicking.FieldParent:
		if p.StringValue != nil || p.PriorityValue != nil {
			return wireFieldUpdatePayload{}, invalidBundle("parent field_update must not set non-parent value pointers")
		}
		if p.ParentValue != nil && !isValidAssignablesText(*p.ParentValue) {
			return wireFieldUpdatePayload{}, invalidBundle("field_update parent violates RFC 9839")
		}
		return wireFieldUpdatePayload{Field: 4, Value: p.ParentValue}, nil

	default:
		return wireFieldUpdatePayload{}, invalidBundle("unknown field_update field")
	}
}

func buildWireRelPayload(relType nitpicking.RelationshipType, targetID string) (wireRelPayload, error) {
	relCode, err := encodeRelType(relType)
	if err != nil {
		return wireRelPayload{}, err
	}
	if !isValidAssignablesText(targetID) {
		return wireRelPayload{}, invalidBundle("relationship target_id violates RFC 9839")
	}
	return wireRelPayload{RelType: relCode, TargetID: targetID}, nil
}

func encodeOpType(opType nitpicking.OpType) (uint64, error) {
	switch opType {
	case nitpicking.OpTicketCreate:
		return 0, nil
	case nitpicking.OpFieldUpdate:
		return 1, nil
	case nitpicking.OpStateSet:
		return 2, nil
	case nitpicking.OpTicketDelete:
		return 3, nil
	case nitpicking.OpLabelSet:
		return 4, nil
	case nitpicking.OpLabelRemove:
		return 5, nil
	case nitpicking.OpRelAdd:
		return 6, nil
	case nitpicking.OpRelRemove:
		return 7, nil
	case nitpicking.OpCommentAdd:
		return 8, nil
	default:
		return 0, invalidBundle("unknown op_type")
	}
}

func encodePriority(p nitpicking.Priority) (uint64, error) {
	switch p {
	case nitpicking.PriorityP0:
		return 0, nil
	case nitpicking.PriorityP1:
		return 1, nil
	case nitpicking.PriorityP2:
		return 2, nil
	case nitpicking.PriorityP3:
		return 3, nil
	case nitpicking.PriorityP4:
		return 4, nil
	default:
		return 0, invalidBundle("non-canonical priority")
	}
}

func encodeCreateState(s nitpicking.State) (uint64, error) {
	switch s {
	case nitpicking.StateOpen:
		return 0, nil
	case nitpicking.StateDeferred:
		return 1, nil
	case nitpicking.StateClosed:
		return 0, invalidBundle("ticket_create cannot have state closed")
	default:
		return 0, invalidBundle("non-canonical state")
	}
}

func encodeState(s nitpicking.State) (uint64, error) {
	switch s {
	case nitpicking.StateOpen:
		return 0, nil
	case nitpicking.StateDeferred:
		return 1, nil
	case nitpicking.StateClosed:
		return 2, nil
	default:
		return 0, invalidBundle("non-canonical state")
	}
}

func encodeFieldName(f nitpicking.FieldName) (uint64, error) {
	switch f {
	case nitpicking.FieldTitle:
		return 0, nil
	case nitpicking.FieldDescription:
		return 1, nil
	case nitpicking.FieldAcceptanceCriteria:
		return 2, nil
	case nitpicking.FieldPriority:
		return 3, nil
	case nitpicking.FieldParent:
		return 4, nil
	default:
		return 0, invalidBundle("unknown field_update field")
	}
}

func encodeRelType(r nitpicking.RelationshipType) (uint64, error) {
	switch r {
	case nitpicking.RelBlockedBy:
		return 0, nil
	case nitpicking.RelRelatedTo:
		return 1, nil
	case nitpicking.RelBlocks:
		return 0, invalidBundle("rel_type blocks is not a wire operation type")
	default:
		return 0, invalidBundle("unknown rel_type")
	}
}
