package bundle

import (
	"bytes"
	"fmt"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// Decode parses a bundle-format/v1 CBOR Sequence stream enforcing NPB1-HDR-002
// unsupported_version precedence and Core Deterministic CBOR rules (NPB1-CONF-002).
func Decode(data []byte) (crdt.Bundle, error) {
	if len(data) == 0 {
		return crdt.Bundle{}, fmt.Errorf("%w: empty stream", ErrInvalidBundle)
	}
	r := &reader{data: data}

	// Step 1 (NPB1-HDR-001): tag 55799 = 0xD9 0xD9 0xF7.
	tagBytes, err := r.readBytes(3)
	if err != nil {
		return crdt.Bundle{}, err
	}
	if tagBytes[0] != 0xD9 || tagBytes[1] != 0xD9 || tagBytes[2] != 0xF7 {
		return crdt.Bundle{}, fmt.Errorf("%w: missing CBOR self-described tag 55799", ErrInvalidBundle)
	}

	m, hdrLen, err := r.readTypeAndArg()
	if err != nil {
		return crdt.Bundle{}, err
	}
	if m != majorMap || hdrLen < 2 {
		return crdt.Bundle{}, fmt.Errorf("%w: header must be a map with at least 2 entries", ErrInvalidBundle)
	}

	// Entry 1: key 0 -> exact 4-byte bstr "NPB\0".
	if err := r.expectMapKey(0); err != nil {
		return crdt.Bundle{}, err
	}
	bm, bLen, err := r.readTypeAndArg()
	if err != nil {
		return crdt.Bundle{}, err
	}
	if bm != majorBstr || bLen != 4 {
		return crdt.Bundle{}, fmt.Errorf("%w: invalid format magic bstr", ErrInvalidBundle)
	}
	magic, err := r.readBytes(4)
	if err != nil {
		return crdt.Bundle{}, err
	}
	if !bytes.Equal(magic, magicHeader[:]) {
		return crdt.Bundle{}, fmt.Errorf("%w: invalid format magic bytes", ErrInvalidBundle)
	}

	// Entry 2: key 1 -> deterministic safe uint bundle_version.
	if err := r.expectMapKey(1); err != nil {
		return crdt.Bundle{}, err
	}
	version, err := r.readSafeUint()
	if err != nil {
		return crdt.Bundle{}, err
	}

	// Step 2 (NPB1-HDR-002): unsupported_version takes precedence over all subsequent defects.
	if version != 1 {
		return crdt.Bundle{}, fmt.Errorf("%w: version %d", ErrUnsupportedVersion, version)
	}

	// Step 3 (NPB1-HDR-003): closed 4-entry header map.
	if hdrLen != 4 {
		return crdt.Bundle{}, fmt.Errorf("%w: v1 header map must have exactly 4 entries, got %d", ErrInvalidBundle, hdrLen)
	}
	if err := r.expectMapKey(2); err != nil {
		return crdt.Bundle{}, err
	}
	prefix, err := r.readTstr()
	if err != nil {
		return crdt.Bundle{}, err
	}
	if err := r.expectMapKey(3); err != nil {
		return crdt.Bundle{}, err
	}
	opCount, err := r.readSafeUint()
	if err != nil {
		return crdt.Bundle{}, err
	}

	// Prevent absurd allocations on forged operation_count headers.
	rem := max(0, r.remaining())
	if opCount > uint64(rem) { // #nosec G115 -- rem >= 0
		return crdt.Bundle{}, fmt.Errorf("%w: operation_count %d exceeds remaining stream bytes", ErrInvalidBundle, opCount)
	}

	ops := make([]crdt.Operation, 0, opCount)
	for i := range opCount {
		op, err := decodeOp(r)
		if err != nil {
			return crdt.Bundle{}, fmt.Errorf("%w: op %d: %v", ErrInvalidBundle, i, err)
		}
		if i > 0 && crdt.CompareStamp(ops[i-1], op) >= 0 {
			return crdt.Bundle{}, fmt.Errorf("%w: operations not in strictly ascending 4-tuple stamp order at index %d", ErrInvalidBundle, i)
		}
		ops = append(ops, op)
	}

	if r.remaining() != 0 {
		return crdt.Bundle{}, fmt.Errorf("%w: %d trailing byte(s) after operation_count items", ErrInvalidBundle, r.remaining())
	}

	return crdt.Bundle{
		Version:    1,
		Prefix:     prefix,
		Operations: ops,
	}, nil
}

func decodeOp(r *reader) (crdt.Operation, error) {
	m, mapLen, err := r.readTypeAndArg()
	if err != nil {
		return crdt.Operation{}, err
	}
	if m != majorMap || (mapLen != 8 && mapLen != 9) {
		return crdt.Operation{}, fmt.Errorf("operation map must have 8 or 9 entries, got %d", mapLen)
	}

	var op crdt.Operation

	// 0: op_id
	if err := r.expectMapKey(0); err != nil {
		return crdt.Operation{}, err
	}
	if op.OpID, err = r.readTstr(); err != nil {
		return crdt.Operation{}, err
	}

	// 1: causal_parent (tstr / null)
	if err := r.expectMapKey(1); err != nil {
		return crdt.Operation{}, err
	}
	if op.CausalParent, err = r.readNullableTstr(); err != nil {
		return crdt.Operation{}, err
	}

	// 2: replica_id
	if err := r.expectMapKey(2); err != nil {
		return crdt.Operation{}, err
	}
	if op.ReplicaID, err = r.readTstr(); err != nil {
		return crdt.Operation{}, err
	}

	// 3: hlc [physical_ms, logical_counter]
	if err := r.expectMapKey(3); err != nil {
		return crdt.Operation{}, err
	}
	if err := r.readArrayHeader(2); err != nil {
		return crdt.Operation{}, err
	}
	if op.HLC.PhysicalMS, err = r.readSafeUint(); err != nil {
		return crdt.Operation{}, err
	}
	if op.HLC.LogicalCounter, err = r.readSafeUint(); err != nil {
		return crdt.Operation{}, err
	}

	// 4: wall_time_ms
	if err := r.expectMapKey(4); err != nil {
		return crdt.Operation{}, err
	}
	if op.WallTimeMS, err = r.readSafeUint(); err != nil {
		return crdt.Operation{}, err
	}

	// 5: author
	if err := r.expectMapKey(5); err != nil {
		return crdt.Operation{}, err
	}
	if op.Author, err = r.readTstr(); err != nil {
		return crdt.Operation{}, err
	}

	// Key 6 is present iff mapLen == 9; read key to determine.
	var ticketID string
	var endpoints [2]string
	hasKey6 := mapLen == 9
	if hasKey6 {
		if err := r.expectMapKey(6); err != nil {
			return crdt.Operation{}, err
		}
		pm, _, err := r.readTypeAndArgPeek()
		if err != nil {
			return crdt.Operation{}, err
		}
		if pm == majorArray {
			if err := r.readArrayHeader(2); err != nil {
				return crdt.Operation{}, err
			}
			if endpoints[0], err = r.readTstr(); err != nil {
				return crdt.Operation{}, err
			}
			if endpoints[1], err = r.readTstr(); err != nil {
				return crdt.Operation{}, err
			}
		} else {
			if ticketID, err = r.readTstr(); err != nil {
				return crdt.Operation{}, err
			}
		}
	}

	// 7: op_type
	if err := r.expectMapKey(7); err != nil {
		return crdt.Operation{}, err
	}
	opCode, err := r.readSafeUint()
	if err != nil {
		return crdt.Operation{}, err
	}
	opType, err := codeToOpType(opCode)
	if err != nil {
		return crdt.Operation{}, err
	}
	op.OpType = opType

	// Enforce exact key 6 shape and causal_parent nullability per op_type.
	switch opType {
	case crdt.OpTicketCreate:
		if !hasKey6 || ticketID == "" && endpoints != [2]string{} {
			return crdt.Operation{}, fmt.Errorf("ticket_create requires tstr target")
		}
		if endpoints != [2]string{} {
			return crdt.Operation{}, fmt.Errorf("ticket_create cannot use endpoints")
		}
		if op.CausalParent != nil {
			return crdt.Operation{}, fmt.Errorf("ticket_create must have null causal_parent")
		}
		op.TicketID = ticketID
	case crdt.OpBlockingSet, crdt.OpRelatedSet:
		if !hasKey6 || ticketID != "" {
			return crdt.Operation{}, fmt.Errorf("%s requires 2-element endpoints array", opType)
		}
		op.Endpoints = endpoints
	case crdt.OpBranchDismiss:
		if hasKey6 {
			return crdt.Operation{}, fmt.Errorf("branch_dismiss must omit key 6")
		}
		if op.CausalParent == nil {
			return crdt.Operation{}, fmt.Errorf("branch_dismiss requires non-null causal_parent")
		}
	default:
		if !hasKey6 || endpoints != [2]string{} {
			return crdt.Operation{}, fmt.Errorf("%s requires tstr target", opType)
		}
		if op.CausalParent == nil {
			return crdt.Operation{}, fmt.Errorf("%s requires non-null causal_parent", opType)
		}
		op.TicketID = ticketID
	}

	// 8: payload
	if err := r.expectMapKey(8); err != nil {
		return crdt.Operation{}, err
	}
	if op.Payload, err = decodePayload(r, opType); err != nil {
		return crdt.Operation{}, err
	}
	return op, nil
}

func (r *reader) readTypeAndArgPeek() (byte, uint64, error) {
	b, err := r.peekByte()
	if err != nil {
		return 0, 0, err
	}
	return b >> 5, uint64(b & 0x1F), nil
}

func decodePayload(r *reader, opType crdt.OpType) (crdt.Payload, error) {
	var p crdt.Payload
	switch opType {
	case crdt.OpTicketCreate:
		if err := r.readMapHeader(6); err != nil {
			return p, err
		}
		if err := r.expectMapKey(0); err != nil {
			return p, err
		}
		var err error
		if p.Title, err = r.readTstr(); err != nil {
			return p, err
		}
		if err := r.expectMapKey(1); err != nil {
			return p, err
		}
		if p.Description, err = r.readTstr(); err != nil {
			return p, err
		}
		if err := r.expectMapKey(2); err != nil {
			return p, err
		}
		if p.AcceptanceCriteria, err = r.readTstr(); err != nil {
			return p, err
		}
		if err := r.expectMapKey(3); err != nil {
			return p, err
		}
		priCode, err := r.readSafeUint()
		if err != nil {
			return p, err
		}
		if p.Priority, err = codeToPriority(priCode); err != nil {
			return p, err
		}
		if err := r.expectMapKey(4); err != nil {
			return p, err
		}
		stCode, err := r.readSafeUint()
		if err != nil {
			return p, err
		}
		if stCode > 1 {
			return p, fmt.Errorf("invalid ticket_create state code %d", stCode)
		}
		p.State, _ = codeToState(stCode)
		if err := r.expectMapKey(5); err != nil {
			return p, err
		}
		if p.Parent, err = r.readNullableTstr(); err != nil {
			return p, err
		}
	case crdt.OpFieldUpdate:
		if err := r.readMapHeader(2); err != nil {
			return p, err
		}
		if err := r.expectMapKey(0); err != nil {
			return p, err
		}
		fCode, err := r.readSafeUint()
		if err != nil {
			return p, err
		}
		if p.Field, err = codeToField(fCode); err != nil {
			return p, err
		}
		if err := r.expectMapKey(1); err != nil {
			return p, err
		}
		switch p.Field {
		case crdt.FieldPriority:
			priCode, err := r.readSafeUint()
			if err != nil {
				return p, err
			}
			pri, err := codeToPriority(priCode)
			if err != nil {
				return p, err
			}
			s := string(pri)
			p.FieldValue = &s
		case crdt.FieldParent:
			if p.FieldValue, err = r.readNullableTstr(); err != nil {
				return p, err
			}
		default:
			s, err := r.readTstr()
			if err != nil {
				return p, err
			}
			p.FieldValue = &s
		}
	case crdt.OpStateSet:
		if err := r.readMapHeader(1); err != nil {
			return p, err
		}
		if err := r.expectMapKey(0); err != nil {
			return p, err
		}
		stCode, err := r.readSafeUint()
		if err != nil {
			return p, err
		}
		if p.State, err = codeToState(stCode); err != nil {
			return p, err
		}
	case crdt.OpTicketDelete:
		if err := r.readMapHeader(1); err != nil {
			return p, err
		}
		if err := r.expectMapKey(0); err != nil {
			return p, err
		}
		m, n, err := r.readTypeAndArg()
		if err != nil {
			return p, err
		}
		rem := max(0, r.remaining())
		if m != majorArray || n == 0 || n > uint64(rem) { // #nosec G115 -- rem >= 0
			return p, fmt.Errorf("observed_leaf_ops must be non-empty array")
		}
		p.ObservedLeafOps = make([]string, 0, n)
		for range n {
			s, err := r.readTstr()
			if err != nil {
				return p, err
			}
			p.ObservedLeafOps = append(p.ObservedLeafOps, s)
		}
	case crdt.OpLabelSet:
		if err := r.readMapHeader(2); err != nil {
			return p, err
		}
		if err := r.expectMapKey(0); err != nil {
			return p, err
		}
		var err error
		if p.LabelKey, err = r.readTstr(); err != nil {
			return p, err
		}
		if err := r.expectMapKey(1); err != nil {
			return p, err
		}
		if p.LabelValue, err = r.readTstr(); err != nil {
			return p, err
		}
	case crdt.OpLabelRemove:
		if err := r.readMapHeader(1); err != nil {
			return p, err
		}
		if err := r.expectMapKey(0); err != nil {
			return p, err
		}
		var err error
		if p.LabelKey, err = r.readTstr(); err != nil {
			return p, err
		}
	case crdt.OpBlockingSet:
		if err := r.readMapHeader(1); err != nil {
			return p, err
		}
		if err := r.expectMapKey(0); err != nil {
			return p, err
		}
		dCode, err := r.readSafeUint()
		if err != nil {
			return p, err
		}
		if p.BlockingDirection, err = codeToBlocking(dCode); err != nil {
			return p, err
		}
	case crdt.OpRelatedSet:
		if err := r.readMapHeader(1); err != nil {
			return p, err
		}
		if err := r.expectMapKey(0); err != nil {
			return p, err
		}
		rCode, err := r.readSafeUint()
		if err != nil {
			return p, err
		}
		if p.RelatedState, err = codeToRelated(rCode); err != nil {
			return p, err
		}
	case crdt.OpCommentAdd:
		if err := r.readMapHeader(3); err != nil {
			return p, err
		}
		if err := r.expectMapKey(0); err != nil {
			return p, err
		}
		var err error
		if p.CommentID, err = r.readTstr(); err != nil {
			return p, err
		}
		if err := r.expectMapKey(1); err != nil {
			return p, err
		}
		if p.CommentBody, err = r.readTstr(); err != nil {
			return p, err
		}
		if err := r.expectMapKey(2); err != nil {
			return p, err
		}
		m, n, err := r.readTypeAndArg()
		if err != nil {
			return p, err
		}
		rem := max(0, r.remaining())
		if m != majorArray || n > uint64(rem) { // #nosec G115 -- rem >= 0
			return p, fmt.Errorf("observed_slot_ops must be array")
		}
		p.ObservedSlotOps = make([]string, 0, n)
		for range n {
			s, err := r.readTstr()
			if err != nil {
				return p, err
			}
			p.ObservedSlotOps = append(p.ObservedSlotOps, s)
		}
	case crdt.OpBranchDismiss:
		if err := r.readMapHeader(0); err != nil {
			return p, err
		}
	}
	return p, nil
}

func codeToOpType(c uint64) (crdt.OpType, error) {
	switch c {
	case 0:
		return crdt.OpTicketCreate, nil
	case 1:
		return crdt.OpFieldUpdate, nil
	case 2:
		return crdt.OpStateSet, nil
	case 3:
		return crdt.OpTicketDelete, nil
	case 4:
		return crdt.OpLabelSet, nil
	case 5:
		return crdt.OpLabelRemove, nil
	case 6:
		return crdt.OpBlockingSet, nil
	case 7:
		return crdt.OpRelatedSet, nil
	case 8:
		return crdt.OpCommentAdd, nil
	case 9:
		return crdt.OpBranchDismiss, nil
	default:
		return "", fmt.Errorf("unknown op_type code %d", c)
	}
}

func codeToPriority(c uint64) (crdt.Priority, error) {
	switch c {
	case 0:
		return crdt.PriorityP0, nil
	case 1:
		return crdt.PriorityP1, nil
	case 2:
		return crdt.PriorityP2, nil
	case 3:
		return crdt.PriorityP3, nil
	case 4:
		return crdt.PriorityP4, nil
	default:
		return "", fmt.Errorf("unknown priority code %d", c)
	}
}

func codeToState(c uint64) (crdt.State, error) {
	switch c {
	case 0:
		return crdt.StateOpen, nil
	case 1:
		return crdt.StateDeferred, nil
	case 2:
		return crdt.StateClosed, nil
	default:
		return "", fmt.Errorf("unknown state code %d", c)
	}
}

func codeToField(c uint64) (crdt.FieldName, error) {
	switch c {
	case 0:
		return crdt.FieldTitle, nil
	case 1:
		return crdt.FieldDescription, nil
	case 2:
		return crdt.FieldAcceptanceCriteria, nil
	case 3:
		return crdt.FieldPriority, nil
	case 4:
		return crdt.FieldParent, nil
	default:
		return "", fmt.Errorf("unknown field code %d", c)
	}
}

func codeToBlocking(c uint64) (crdt.BlockingDirection, error) {
	switch c {
	case 0:
		return crdt.BlockingNone, nil
	case 1:
		return crdt.BlockingABlockedByB, nil
	case 2:
		return crdt.BlockingBBlockedByA, nil
	default:
		return "", fmt.Errorf("unknown blocking direction code %d", c)
	}
}

func codeToRelated(c uint64) (crdt.RelatedState, error) {
	switch c {
	case 0:
		return crdt.RelatedAbsent, nil
	case 1:
		return crdt.RelatedPresent, nil
	default:
		return "", fmt.Errorf("unknown related state code %d", c)
	}
}
