package bundle

import (
	"fmt"
	"slices"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// Encode serializes b as a canonical bundle-format/v1 Core Deterministic CBOR Sequence (NPB1-CONF-001).
// On error, it returns nil bytes.
func Encode(b crdt.Bundle) ([]byte, error) {
	if b.Version != 1 {
		return nil, fmt.Errorf("unsupported bundle version %d", b.Version)
	}
	if err := crdt.ValidateAssignables(b.Prefix); err != nil {
		return nil, fmt.Errorf("invalid prefix: %w", err)
	}

	// Validate wire-level invariants on every operation before emitting bytes.
	rawOps := slices.Clone(b.Operations)
	for i := range rawOps {
		if err := validateWireOp(rawOps[i]); err != nil {
			return nil, fmt.Errorf("op %d (%s): %w", i, rawOps[i].OpID, err)
		}
	}

	// Deduplicate semantically identical operations and reject distinct operations
	// sharing an identical 4-tuple stamp, keeping cross-stamp op_id conflict checks
	// in the operation-set validation layer (NPB1-OP-003, NPB1-CONF-001).
	slices.SortFunc(rawOps, crdt.CompareStamp)
	ops := make([]crdt.Operation, 0, len(rawOps))
	for _, op := range rawOps {
		if len(ops) > 0 && crdt.CompareStamp(ops[len(ops)-1], op) == 0 {
			if !crdt.EqualOperation(ops[len(ops)-1], op) {
				return nil, fmt.Errorf("distinct operations share identical 4-tuple stamp (%s)", op.OpID)
			}
			continue
		}
		ops = append(ops, op)
	}
	if uint64(len(ops)) > crdt.MaxSafeUint {
		return nil, fmt.Errorf("operation count %d exceeds safe uint limit", len(ops))
	}

	// Item 0: Tag 55799 wrapping 4-entry map.
	out := make([]byte, 0, 256+len(ops)*128)
	out = append(out, 0xD9, 0xD9, 0xF7)
	out = appendTypeAndUint(out, majorMap, 4)
	out = appendTypeAndUint(out, majorUint, 0)
	out = appendBstr(out, magicHeader[:])
	out = appendTypeAndUint(out, majorUint, 1)
	out = appendTypeAndUint(out, majorUint, 1)
	out = appendTypeAndUint(out, majorUint, 2)
	out = appendTstr(out, b.Prefix)
	out = appendTypeAndUint(out, majorUint, 3)
	out = appendTypeAndUint(out, majorUint, uint64(len(ops)))

	for _, op := range ops {
		out = encodeOp(out, op)
	}
	return out, nil
}

func validateWireOp(op crdt.Operation) error {
	for _, s := range []string{op.OpID, op.ReplicaID, op.Author} {
		if err := crdt.ValidateAssignables(s); err != nil {
			return err
		}
	}
	if op.CausalParent != nil {
		if err := crdt.ValidateAssignables(*op.CausalParent); err != nil {
			return err
		}
	}
	if err := crdt.ValidateTimestampMS(op.HLC.PhysicalMS); err != nil {
		return err
	}
	if err := crdt.ValidateTimestampMS(op.HLC.LogicalCounter); err != nil {
		return err
	}
	if err := crdt.ValidateTimestampMS(op.WallTimeMS); err != nil {
		return err
	}

	switch op.OpType {
	case crdt.OpTicketCreate:
		if op.CausalParent != nil {
			return fmt.Errorf("ticket_create must have null causal_parent")
		}
	case crdt.OpBlockingSet, crdt.OpRelatedSet:
		if err := crdt.ValidateAssignables(op.Endpoints[0]); err != nil {
			return err
		}
		if err := crdt.ValidateAssignables(op.Endpoints[1]); err != nil {
			return err
		}
	case crdt.OpFieldUpdate, crdt.OpStateSet, crdt.OpTicketDelete, crdt.OpLabelSet, crdt.OpLabelRemove, crdt.OpCommentAdd, crdt.OpBranchDismiss:
		if op.CausalParent == nil {
			return fmt.Errorf("%s requires non-null causal_parent", op.OpType)
		}
	default:
		return fmt.Errorf("unknown op_type %q", op.OpType)
	}

	if op.OpType != crdt.OpBlockingSet && op.OpType != crdt.OpRelatedSet && op.OpType != crdt.OpBranchDismiss {
		if err := crdt.ValidateAssignables(op.TicketID); err != nil {
			return err
		}
	}

	p := op.Payload
	switch op.OpType {
	case crdt.OpTicketCreate:
		if err := crdt.ValidateAssignables(p.Title); err != nil {
			return err
		}
		if err := crdt.ValidateAssignables(p.Description); err != nil {
			return err
		}
		if err := crdt.ValidateAssignables(p.AcceptanceCriteria); err != nil {
			return err
		}
		if !p.Priority.Valid() {
			return fmt.Errorf("invalid priority %q", p.Priority)
		}
		if p.State != crdt.StateOpen && p.State != crdt.StateDeferred {
			return fmt.Errorf("invalid ticket_create state %q", p.State)
		}
		if p.Parent != nil {
			if err := crdt.ValidateAssignables(*p.Parent); err != nil {
				return err
			}
		}
	case crdt.OpFieldUpdate:
		if !p.Field.Valid() {
			return fmt.Errorf("invalid field %q", p.Field)
		}
		switch p.Field {
		case crdt.FieldTitle, crdt.FieldDescription, crdt.FieldAcceptanceCriteria:
			if p.FieldValue == nil {
				return fmt.Errorf("field %s value cannot be null", p.Field)
			}
			if err := crdt.ValidateAssignables(*p.FieldValue); err != nil {
				return err
			}
		case crdt.FieldPriority:
			if p.FieldValue == nil || !crdt.Priority(*p.FieldValue).Valid() {
				return fmt.Errorf("invalid priority field value")
			}
		case crdt.FieldParent:
			if p.FieldValue != nil {
				if err := crdt.ValidateAssignables(*p.FieldValue); err != nil {
					return err
				}
			}
		}
	case crdt.OpStateSet:
		if !p.State.Valid() {
			return fmt.Errorf("invalid state %q", p.State)
		}
	case crdt.OpTicketDelete:
		if len(p.ObservedLeafOps) == 0 {
			return fmt.Errorf("observed_leaf_ops must be non-empty")
		}
		for _, id := range p.ObservedLeafOps {
			if err := crdt.ValidateAssignables(id); err != nil {
				return err
			}
		}
	case crdt.OpLabelSet:
		if err := crdt.ValidateAssignables(p.LabelKey); err != nil {
			return err
		}
		if err := crdt.ValidateAssignables(p.LabelValue); err != nil {
			return err
		}
	case crdt.OpLabelRemove:
		if err := crdt.ValidateAssignables(p.LabelKey); err != nil {
			return err
		}
	case crdt.OpBlockingSet:
		if !p.BlockingDirection.Valid() {
			return fmt.Errorf("invalid blocking direction %q", p.BlockingDirection)
		}
	case crdt.OpRelatedSet:
		if !p.RelatedState.Valid() {
			return fmt.Errorf("invalid related state %q", p.RelatedState)
		}
	case crdt.OpCommentAdd:
		if err := crdt.ValidateAssignables(p.CommentID); err != nil {
			return err
		}
		if err := crdt.ValidateAssignables(p.CommentBody); err != nil {
			return err
		}
		for _, id := range p.ObservedSlotOps {
			if err := crdt.ValidateAssignables(id); err != nil {
				return err
			}
		}
	case crdt.OpBranchDismiss:
	}
	return nil
}

func encodeOp(dst []byte, op crdt.Operation) []byte {
	mapLen := uint64(9)
	if op.OpType == crdt.OpBranchDismiss {
		mapLen = 8
	}
	dst = appendTypeAndUint(dst, majorMap, mapLen)

	// 0: op_id
	dst = appendTypeAndUint(dst, majorUint, 0)
	dst = appendTstr(dst, op.OpID)

	// 1: causal_parent
	dst = appendTypeAndUint(dst, majorUint, 1)
	if op.CausalParent == nil {
		dst = append(dst, cborNull)
	} else {
		dst = appendTstr(dst, *op.CausalParent)
	}

	// 2: replica_id
	dst = appendTypeAndUint(dst, majorUint, 2)
	dst = appendTstr(dst, op.ReplicaID)

	// 3: hlc [physical_ms, logical_counter]
	dst = appendTypeAndUint(dst, majorUint, 3)
	dst = appendTypeAndUint(dst, majorArray, 2)
	dst = appendTypeAndUint(dst, majorUint, op.HLC.PhysicalMS)
	dst = appendTypeAndUint(dst, majorUint, op.HLC.LogicalCounter)

	// 4: wall_time_ms
	dst = appendTypeAndUint(dst, majorUint, 4)
	dst = appendTypeAndUint(dst, majorUint, op.WallTimeMS)

	// 5: author
	dst = appendTypeAndUint(dst, majorUint, 5)
	dst = appendTstr(dst, op.Author)

	// 6: target scope (omitted for branch_dismiss)
	switch op.OpType {
	case crdt.OpBlockingSet, crdt.OpRelatedSet:
		dst = appendTypeAndUint(dst, majorUint, 6)
		dst = appendTypeAndUint(dst, majorArray, 2)
		dst = appendTstr(dst, op.Endpoints[0])
		dst = appendTstr(dst, op.Endpoints[1])
	case crdt.OpBranchDismiss:
		// Omit key 6.
	default:
		dst = appendTypeAndUint(dst, majorUint, 6)
		dst = appendTstr(dst, op.TicketID)
	}

	// 7: op_type
	dst = appendTypeAndUint(dst, majorUint, 7)
	dst = appendTypeAndUint(dst, majorUint, opTypeToCode(op.OpType))

	// 8: payload
	dst = appendTypeAndUint(dst, majorUint, 8)
	return encodePayload(dst, op.OpType, op.Payload)
}

func encodePayload(dst []byte, opType crdt.OpType, p crdt.Payload) []byte {
	switch opType {
	case crdt.OpTicketCreate:
		dst = appendTypeAndUint(dst, majorMap, 6)
		dst = appendTypeAndUint(dst, majorUint, 0)
		dst = appendTstr(dst, p.Title)
		dst = appendTypeAndUint(dst, majorUint, 1)
		dst = appendTstr(dst, p.Description)
		dst = appendTypeAndUint(dst, majorUint, 2)
		dst = appendTstr(dst, p.AcceptanceCriteria)
		dst = appendTypeAndUint(dst, majorUint, 3)
		dst = appendTypeAndUint(dst, majorUint, priorityToCode(p.Priority))
		dst = appendTypeAndUint(dst, majorUint, 4)
		dst = appendTypeAndUint(dst, majorUint, stateToCode(p.State))
		dst = appendTypeAndUint(dst, majorUint, 5)
		if p.Parent == nil {
			dst = append(dst, cborNull)
		} else {
			dst = appendTstr(dst, *p.Parent)
		}
	case crdt.OpFieldUpdate:
		dst = appendTypeAndUint(dst, majorMap, 2)
		dst = appendTypeAndUint(dst, majorUint, 0)
		dst = appendTypeAndUint(dst, majorUint, fieldToCode(p.Field))
		dst = appendTypeAndUint(dst, majorUint, 1)
		switch p.Field {
		case crdt.FieldPriority:
			dst = appendTypeAndUint(dst, majorUint, priorityToCode(crdt.Priority(*p.FieldValue)))
		case crdt.FieldParent:
			if p.FieldValue == nil {
				dst = append(dst, cborNull)
			} else {
				dst = appendTstr(dst, *p.FieldValue)
			}
		default:
			dst = appendTstr(dst, *p.FieldValue)
		}
	case crdt.OpStateSet:
		dst = appendTypeAndUint(dst, majorMap, 1)
		dst = appendTypeAndUint(dst, majorUint, 0)
		dst = appendTypeAndUint(dst, majorUint, stateToCode(p.State))
	case crdt.OpTicketDelete:
		dst = appendTypeAndUint(dst, majorMap, 1)
		dst = appendTypeAndUint(dst, majorUint, 0)
		dst = appendTypeAndUint(dst, majorArray, uint64(len(p.ObservedLeafOps)))
		for _, id := range p.ObservedLeafOps {
			dst = appendTstr(dst, id)
		}
	case crdt.OpLabelSet:
		dst = appendTypeAndUint(dst, majorMap, 2)
		dst = appendTypeAndUint(dst, majorUint, 0)
		dst = appendTstr(dst, p.LabelKey)
		dst = appendTypeAndUint(dst, majorUint, 1)
		dst = appendTstr(dst, p.LabelValue)
	case crdt.OpLabelRemove:
		dst = appendTypeAndUint(dst, majorMap, 1)
		dst = appendTypeAndUint(dst, majorUint, 0)
		dst = appendTstr(dst, p.LabelKey)
	case crdt.OpBlockingSet:
		dst = appendTypeAndUint(dst, majorMap, 1)
		dst = appendTypeAndUint(dst, majorUint, 0)
		dst = appendTypeAndUint(dst, majorUint, blockingToCode(p.BlockingDirection))
	case crdt.OpRelatedSet:
		dst = appendTypeAndUint(dst, majorMap, 1)
		dst = appendTypeAndUint(dst, majorUint, 0)
		dst = appendTypeAndUint(dst, majorUint, relatedToCode(p.RelatedState))
	case crdt.OpCommentAdd:
		dst = appendTypeAndUint(dst, majorMap, 3)
		dst = appendTypeAndUint(dst, majorUint, 0)
		dst = appendTstr(dst, p.CommentID)
		dst = appendTypeAndUint(dst, majorUint, 1)
		dst = appendTstr(dst, p.CommentBody)
		dst = appendTypeAndUint(dst, majorUint, 2)
		dst = appendTypeAndUint(dst, majorArray, uint64(len(p.ObservedSlotOps)))
		for _, id := range p.ObservedSlotOps {
			dst = appendTstr(dst, id)
		}
	case crdt.OpBranchDismiss:
		dst = appendTypeAndUint(dst, majorMap, 0)
	}
	return dst
}

func opTypeToCode(t crdt.OpType) uint64 {
	switch t {
	case crdt.OpTicketCreate:
		return 0
	case crdt.OpFieldUpdate:
		return 1
	case crdt.OpStateSet:
		return 2
	case crdt.OpTicketDelete:
		return 3
	case crdt.OpLabelSet:
		return 4
	case crdt.OpLabelRemove:
		return 5
	case crdt.OpBlockingSet:
		return 6
	case crdt.OpRelatedSet:
		return 7
	case crdt.OpCommentAdd:
		return 8
	case crdt.OpBranchDismiss:
		return 9
	default:
		return 99
	}
}

func priorityToCode(p crdt.Priority) uint64 {
	switch p {
	case crdt.PriorityP0:
		return 0
	case crdt.PriorityP1:
		return 1
	case crdt.PriorityP2:
		return 2
	case crdt.PriorityP3:
		return 3
	case crdt.PriorityP4:
		return 4
	default:
		return 99
	}
}

func stateToCode(s crdt.State) uint64 {
	switch s {
	case crdt.StateOpen:
		return 0
	case crdt.StateDeferred:
		return 1
	case crdt.StateClosed:
		return 2
	default:
		return 99
	}
}

func fieldToCode(f crdt.FieldName) uint64 {
	switch f {
	case crdt.FieldTitle:
		return 0
	case crdt.FieldDescription:
		return 1
	case crdt.FieldAcceptanceCriteria:
		return 2
	case crdt.FieldPriority:
		return 3
	case crdt.FieldParent:
		return 4
	default:
		return 99
	}
}

func blockingToCode(d crdt.BlockingDirection) uint64 {
	switch d {
	case crdt.BlockingNone:
		return 0
	case crdt.BlockingABlockedByB:
		return 1
	case crdt.BlockingBBlockedByA:
		return 2
	default:
		return 99
	}
}

func relatedToCode(s crdt.RelatedState) uint64 {
	switch s {
	case crdt.RelatedAbsent:
		return 0
	case crdt.RelatedPresent:
		return 1
	default:
		return 99
	}
}
