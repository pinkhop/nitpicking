package bundlev1

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

const (
	majorUint   byte = 0
	majorNegInt byte = 1
	majorBstr   byte = 2
	majorTstr   byte = 3
	majorArray  byte = 4
	majorMap    byte = 5
	majorTag    byte = 6
	majorSimple byte = 7

	cborNull byte = 0xF6
)

// Decode parses a canonical version 1 CBOR Sequence byte slice into a logical Bundle.
func Decode(data []byte) (nitpicking.Bundle, error) {
	return DecodeFrom(bytes.NewReader(data))
}

// DecodeFrom parses a canonical version 1 CBOR Sequence from r into a logical Bundle.
// Transport I/O errors from r (other than io.EOF / io.ErrUnexpectedEOF) are returned directly;
// format rejections return *Error with RejectionUnsupportedVersion or RejectionInvalidBundle.
func DecodeFrom(r io.Reader) (nitpicking.Bundle, error) {
	dec := &cborDecoder{r: bufio.NewReader(r)}

	prefix, opCount, err := dec.readHeader()
	if err != nil {
		return nitpicking.Bundle{}, err
	}

	initCap := int(min(opCount, 1024))
	ops := make([]nitpicking.Operation, 0, initCap)

	for i := range opCount {
		op, err := dec.readOperation()
		if err != nil {
			return nitpicking.Bundle{}, err
		}
		if i > 0 && nitpicking.CompareOperationStamp(ops[i-1], op) >= 0 {
			return nitpicking.Bundle{}, invalidBundle("operations are not in strictly ascending 4-tuple stamp order")
		}
		ops = append(ops, op)
	}

	// NPB1-FRAME-001: zero trailing bytes after Item operation_count.
	if _, err := dec.readOneByte(); err != nil {
		if errors.Is(err, io.EOF) {
			return nitpicking.Bundle{
				Version:    nitpicking.BundleVersion,
				Prefix:     prefix,
				Operations: ops,
			}, nil
		}
		return nitpicking.Bundle{}, err
	}
	return nitpicking.Bundle{}, invalidBundle("trailing bytes after final operation")
}

type cborDecoder struct {
	r *bufio.Reader
}

func (d *cborDecoder) readOneByte() (byte, error) {
	b, err := d.r.ReadByte()
	if err != nil {
		return 0, err
	}
	return b, nil
}

func (d *cborDecoder) readExact(n uint64) ([]byte, error) {
	if n == 0 {
		return nil, nil
	}
	if n > uint64(int(^uint(0)>>1)) {
		return nil, invalidBundle("byte length overflows host int")
	}
	buf := make([]byte, int(n))
	_, err := io.ReadFull(d.r, buf)
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, invalidBundle("unexpected end of stream")
		}
		return nil, err
	}
	return buf, nil
}

// readHead reads a CBOR item header and enforces RFC 8949 Section 4.2 preferred
// shortest encoding and definite-length rules (NPB1-FRAME-002).
func (d *cborDecoder) readHead() (major byte, val uint64, rawByte byte, err error) {
	b, err := d.readOneByte()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return 0, 0, 0, invalidBundle("unexpected end of stream")
		}
		return 0, 0, 0, err
	}
	major = b >> 5
	ai := b & 0x1F

	switch {
	case ai < 24:
		return major, uint64(ai), b, nil
	case ai == 24:
		arg, err := d.readOneByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0, 0, 0, invalidBundle("unexpected end of stream")
			}
			return 0, 0, 0, err
		}
		if arg < 24 {
			return 0, 0, 0, invalidBundle("non-minimal 1-byte CBOR argument")
		}
		return major, uint64(arg), b, nil
	case ai == 25:
		buf, err := d.readExact(2)
		if err != nil {
			return 0, 0, 0, err
		}
		v := uint64(binary.BigEndian.Uint16(buf))
		if v < 256 {
			return 0, 0, 0, invalidBundle("non-minimal 2-byte CBOR argument")
		}
		return major, v, b, nil
	case ai == 26:
		buf, err := d.readExact(4)
		if err != nil {
			return 0, 0, 0, err
		}
		v := uint64(binary.BigEndian.Uint32(buf))
		if v < 65536 {
			return 0, 0, 0, invalidBundle("non-minimal 4-byte CBOR argument")
		}
		return major, v, b, nil
	case ai == 27:
		buf, err := d.readExact(8)
		if err != nil {
			return 0, 0, 0, err
		}
		v := binary.BigEndian.Uint64(buf)
		if v < 4294967296 {
			return 0, 0, 0, invalidBundle("non-minimal 8-byte CBOR argument")
		}
		return major, v, b, nil
	default:
		// Includes ai == 28..30 (unassigned) and ai == 31 (indefinite length / break).
		return 0, 0, 0, invalidBundle("indefinite-length or reserved CBOR additional info")
	}
}

func (d *cborDecoder) readSafeUint() (uint64, error) {
	major, val, _, err := d.readHead()
	if err != nil {
		return 0, err
	}
	if major != majorUint || val > maxSafeUint {
		return 0, invalidBundle("expected safe unsigned integer in 0..2^53-1")
	}
	return val, nil
}

func (d *cborDecoder) expectMapKey(expected uint64) error {
	key, err := d.readSafeUint()
	if err != nil {
		return err
	}
	if key != expected {
		return invalidBundle("unexpected, unsorted, or duplicate map key")
	}
	return nil
}

func (d *cborDecoder) readTextString() (string, error) {
	major, length, _, err := d.readHead()
	if err != nil {
		return "", err
	}
	if major != majorTstr || length > maxSafeUint {
		return "", invalidBundle("expected CBOR text string")
	}
	raw, err := d.readExact(length)
	if err != nil {
		return "", err
	}
	s := string(raw)
	if !isValidAssignablesText(s) {
		return "", invalidBundle("text string violates RFC 3629 UTF-8 or RFC 9839 Unicode Assignables")
	}
	return s, nil
}

func (d *cborDecoder) readNullableTextString() (*string, error) {
	major, length, rawByte, err := d.readHead()
	if err != nil {
		return nil, err
	}
	if rawByte == cborNull {
		return nil, nil
	}
	if major != majorTstr || length > maxSafeUint {
		return nil, invalidBundle("expected CBOR text string or null")
	}
	raw, err := d.readExact(length)
	if err != nil {
		return nil, err
	}
	s := string(raw)
	if !isValidAssignablesText(s) {
		return nil, invalidBundle("nullable text string violates RFC 3629 UTF-8 or RFC 9839 Unicode Assignables")
	}
	return &s, nil
}

func (d *cborDecoder) readHeader() (prefix string, opCount uint64, err error) {
	// NPB1-HDR-002 Step 1: tag 55799, map >= 2, key 0 = "NPB\0", key 1 = safe uint.
	major, tagNum, _, err := d.readHead()
	if err != nil {
		return "", 0, err
	}
	if major != majorTag || tagNum != selfDescribedCB {
		return "", 0, invalidBundle("missing self-described CBOR tag 55799")
	}

	major, mapLen, _, err := d.readHead()
	if err != nil {
		return "", 0, err
	}
	if major != majorMap || mapLen < 2 {
		return "", 0, invalidBundle("header must be a definite map with at least 2 entries")
	}

	if err := d.expectMapKey(0); err != nil {
		return "", 0, err
	}
	major, magicLen, _, err := d.readHead()
	if err != nil {
		return "", 0, err
	}
	if major != majorBstr || magicLen != uint64(len(bundleMagic)) {
		return "", 0, invalidBundle("invalid header magic type or length")
	}
	magicBytes, err := d.readExact(magicLen)
	if err != nil {
		return "", 0, err
	}
	if !bytes.Equal(magicBytes, bundleMagic) {
		return "", 0, invalidBundle("invalid header magic bytes")
	}

	if err := d.expectMapKey(1); err != nil {
		return "", 0, err
	}
	version, err := d.readSafeUint()
	if err != nil {
		return "", 0, err
	}

	// NPB1-HDR-002 Step 2: fail immediately on bundle_version != 1 without reading further.
	if version != nitpicking.BundleVersion {
		return "", 0, unsupportedVersion(version)
	}

	// NPB1-HDR-002 Step 3: enforce closed 4-entry version 1 header map {0, 1, 2, 3}.
	if mapLen != 4 {
		return "", 0, invalidBundle("version 1 header map must have exactly 4 entries")
	}
	if err := d.expectMapKey(2); err != nil {
		return "", 0, err
	}
	prefix, err = d.readTextString()
	if err != nil {
		return "", 0, err
	}
	if err := d.expectMapKey(3); err != nil {
		return "", 0, err
	}
	opCount, err = d.readSafeUint()
	if err != nil {
		return "", 0, err
	}
	return prefix, opCount, nil
}

func (d *cborDecoder) readOperation() (nitpicking.Operation, error) {
	major, mapLen, _, err := d.readHead()
	if err != nil {
		return nitpicking.Operation{}, err
	}
	if major != majorMap || mapLen != 9 {
		return nitpicking.Operation{}, invalidBundle("operation must be a closed 9-entry definite map")
	}

	if err := d.expectMapKey(0); err != nil {
		return nitpicking.Operation{}, err
	}
	opID, err := d.readTextString()
	if err != nil {
		return nitpicking.Operation{}, err
	}

	if err := d.expectMapKey(1); err != nil {
		return nitpicking.Operation{}, err
	}
	causalParent, err := d.readNullableTextString()
	if err != nil {
		return nitpicking.Operation{}, err
	}

	if err := d.expectMapKey(2); err != nil {
		return nitpicking.Operation{}, err
	}
	replicaID, err := d.readTextString()
	if err != nil {
		return nitpicking.Operation{}, err
	}

	if err := d.expectMapKey(3); err != nil {
		return nitpicking.Operation{}, err
	}
	hlc, err := d.readHLC()
	if err != nil {
		return nitpicking.Operation{}, err
	}

	if err := d.expectMapKey(4); err != nil {
		return nitpicking.Operation{}, err
	}
	wallTimeMS, err := d.readSafeUint()
	if err != nil {
		return nitpicking.Operation{}, err
	}

	if err := d.expectMapKey(5); err != nil {
		return nitpicking.Operation{}, err
	}
	author, err := d.readTextString()
	if err != nil {
		return nitpicking.Operation{}, err
	}

	if err := d.expectMapKey(6); err != nil {
		return nitpicking.Operation{}, err
	}
	ticketID, err := d.readTextString()
	if err != nil {
		return nitpicking.Operation{}, err
	}

	if err := d.expectMapKey(7); err != nil {
		return nitpicking.Operation{}, err
	}
	opTypeCode, err := d.readSafeUint()
	if err != nil {
		return nitpicking.Operation{}, err
	}
	opType, err := decodeOpType(opTypeCode)
	if err != nil {
		return nitpicking.Operation{}, err
	}
	if (causalParent == nil) != (opType == nitpicking.OpTicketCreate) {
		return nitpicking.Operation{}, invalidBundle("causal_parent nullability does not match op_type")
	}

	if err := d.expectMapKey(8); err != nil {
		return nitpicking.Operation{}, err
	}
	payload, err := d.readPayload(opType)
	if err != nil {
		return nitpicking.Operation{}, err
	}

	return nitpicking.Operation{
		OpID:         opID,
		CausalParent: causalParent,
		ReplicaID:    replicaID,
		HLC:          hlc,
		WallTime:     time.UnixMilli(int64(wallTimeMS)).UTC(), // #nosec G115 -- wallTimeMS <= maxSafeUint (2^53-1), well below math.MaxInt64.
		Author:       author,
		TicketID:     ticketID,
		OpType:       opType,
		Payload:      payload,
	}, nil
}

func (d *cborDecoder) readHLC() (nitpicking.HLC, error) {
	major, arrLen, _, err := d.readHead()
	if err != nil {
		return nitpicking.HLC{}, err
	}
	if major != majorArray || arrLen != 2 {
		return nitpicking.HLC{}, invalidBundle("hlc must be a 2-element definite array")
	}
	physMS, err := d.readSafeUint()
	if err != nil {
		return nitpicking.HLC{}, err
	}
	logical, err := d.readSafeUint()
	if err != nil {
		return nitpicking.HLC{}, err
	}
	return nitpicking.HLC{
		PhysicalMS:     int64(physMS),  // #nosec G115 -- physMS <= maxSafeUint (2^53-1), well below math.MaxInt64.
		LogicalCounter: int64(logical), // #nosec G115 -- logical <= maxSafeUint (2^53-1), well below math.MaxInt64.
	}, nil
}

func (d *cborDecoder) readPayload(opType nitpicking.OpType) (nitpicking.OperationPayload, error) {
	major, mapLen, _, err := d.readHead()
	if err != nil {
		return nil, err
	}
	if major != majorMap {
		return nil, invalidBundle("operation payload must be a definite map")
	}

	switch opType {
	case nitpicking.OpTicketCreate:
		return d.readTicketCreatePayload(mapLen)
	case nitpicking.OpFieldUpdate:
		return d.readFieldUpdatePayload(mapLen)
	case nitpicking.OpStateSet:
		return d.readStateSetPayload(mapLen)
	case nitpicking.OpTicketDelete:
		return d.readTicketDeletePayload(mapLen)
	case nitpicking.OpLabelSet:
		return d.readLabelSetPayload(mapLen)
	case nitpicking.OpLabelRemove:
		return d.readLabelRemovePayload(mapLen)
	case nitpicking.OpRelAdd:
		relType, targetID, err := d.readRelPayload(mapLen)
		if err != nil {
			return nil, err
		}
		return nitpicking.RelAddPayload{RelType: relType, TargetID: targetID}, nil
	case nitpicking.OpRelRemove:
		relType, targetID, err := d.readRelPayload(mapLen)
		if err != nil {
			return nil, err
		}
		return nitpicking.RelRemovePayload{RelType: relType, TargetID: targetID}, nil
	case nitpicking.OpCommentAdd:
		return d.readCommentAddPayload(mapLen)
	default:
		return nil, invalidBundle("unknown op_type")
	}
}

func (d *cborDecoder) readTicketCreatePayload(mapLen uint64) (nitpicking.TicketCreatePayload, error) {
	if mapLen != 6 {
		return nitpicking.TicketCreatePayload{}, invalidBundle("ticket_create payload must have 6 entries")
	}
	if err := d.expectMapKey(0); err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	title, err := d.readTextString()
	if err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	if err := d.expectMapKey(1); err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	desc, err := d.readTextString()
	if err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	if err := d.expectMapKey(2); err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	ac, err := d.readTextString()
	if err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	if err := d.expectMapKey(3); err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	prioCode, err := d.readSafeUint()
	if err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	prio, err := decodePriority(prioCode)
	if err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	if err := d.expectMapKey(4); err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	stateCode, err := d.readSafeUint()
	if err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	state, err := decodeCreateState(stateCode)
	if err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	if err := d.expectMapKey(5); err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	parent, err := d.readNullableTextString()
	if err != nil {
		return nitpicking.TicketCreatePayload{}, err
	}
	return nitpicking.TicketCreatePayload{
		Title:              title,
		Description:        desc,
		AcceptanceCriteria: ac,
		Priority:           prio,
		State:              state,
		Parent:             parent,
	}, nil
}

func (d *cborDecoder) readFieldUpdatePayload(mapLen uint64) (nitpicking.FieldUpdatePayload, error) {
	if mapLen != 2 {
		return nitpicking.FieldUpdatePayload{}, invalidBundle("field_update payload must have 2 entries")
	}
	if err := d.expectMapKey(0); err != nil {
		return nitpicking.FieldUpdatePayload{}, err
	}
	fieldCode, err := d.readSafeUint()
	if err != nil {
		return nitpicking.FieldUpdatePayload{}, err
	}
	field, err := decodeFieldName(fieldCode)
	if err != nil {
		return nitpicking.FieldUpdatePayload{}, err
	}
	if err := d.expectMapKey(1); err != nil {
		return nitpicking.FieldUpdatePayload{}, err
	}

	switch field {
	case nitpicking.FieldTitle, nitpicking.FieldDescription, nitpicking.FieldAcceptanceCriteria:
		val, err := d.readTextString()
		if err != nil {
			return nitpicking.FieldUpdatePayload{}, err
		}
		return nitpicking.FieldUpdatePayload{Field: field, StringValue: &val}, nil
	case nitpicking.FieldPriority:
		prioCode, err := d.readSafeUint()
		if err != nil {
			return nitpicking.FieldUpdatePayload{}, err
		}
		prio, err := decodePriority(prioCode)
		if err != nil {
			return nitpicking.FieldUpdatePayload{}, err
		}
		return nitpicking.FieldUpdatePayload{Field: field, PriorityValue: &prio}, nil
	case nitpicking.FieldParent:
		parent, err := d.readNullableTextString()
		if err != nil {
			return nitpicking.FieldUpdatePayload{}, err
		}
		return nitpicking.FieldUpdatePayload{Field: field, ParentValue: parent}, nil
	default:
		return nitpicking.FieldUpdatePayload{}, invalidBundle("unknown field_update field")
	}
}

func (d *cborDecoder) readStateSetPayload(mapLen uint64) (nitpicking.StateSetPayload, error) {
	if mapLen != 1 {
		return nitpicking.StateSetPayload{}, invalidBundle("state_set payload must have 1 entry")
	}
	if err := d.expectMapKey(0); err != nil {
		return nitpicking.StateSetPayload{}, err
	}
	stateCode, err := d.readSafeUint()
	if err != nil {
		return nitpicking.StateSetPayload{}, err
	}
	state, err := decodeState(stateCode)
	if err != nil {
		return nitpicking.StateSetPayload{}, err
	}
	return nitpicking.StateSetPayload{State: state}, nil
}

func (d *cborDecoder) readTicketDeletePayload(mapLen uint64) (nitpicking.TicketDeletePayload, error) {
	if mapLen != 1 {
		return nitpicking.TicketDeletePayload{}, invalidBundle("ticket_delete payload must have 1 entry")
	}
	if err := d.expectMapKey(0); err != nil {
		return nitpicking.TicketDeletePayload{}, err
	}
	major, arrLen, _, err := d.readHead()
	if err != nil {
		return nitpicking.TicketDeletePayload{}, err
	}
	if major != majorArray || arrLen == 0 || arrLen > maxSafeUint {
		return nitpicking.TicketDeletePayload{}, invalidBundle("observed_leaf_ops must be a non-empty definite array")
	}
	initCap := int(min(arrLen, 1024))
	leaves := make([]string, 0, initCap)
	for range arrLen {
		leaf, err := d.readTextString()
		if err != nil {
			return nitpicking.TicketDeletePayload{}, err
		}
		leaves = append(leaves, leaf)
	}
	return nitpicking.TicketDeletePayload{ObservedLeafOps: leaves}, nil
}

func (d *cborDecoder) readLabelSetPayload(mapLen uint64) (nitpicking.LabelSetPayload, error) {
	if mapLen != 2 {
		return nitpicking.LabelSetPayload{}, invalidBundle("label_set payload must have 2 entries")
	}
	if err := d.expectMapKey(0); err != nil {
		return nitpicking.LabelSetPayload{}, err
	}
	key, err := d.readTextString()
	if err != nil {
		return nitpicking.LabelSetPayload{}, err
	}
	if err := d.expectMapKey(1); err != nil {
		return nitpicking.LabelSetPayload{}, err
	}
	val, err := d.readTextString()
	if err != nil {
		return nitpicking.LabelSetPayload{}, err
	}
	return nitpicking.LabelSetPayload{Key: key, Value: val}, nil
}

func (d *cborDecoder) readLabelRemovePayload(mapLen uint64) (nitpicking.LabelRemovePayload, error) {
	if mapLen != 1 {
		return nitpicking.LabelRemovePayload{}, invalidBundle("label_remove payload must have 1 entry")
	}
	if err := d.expectMapKey(0); err != nil {
		return nitpicking.LabelRemovePayload{}, err
	}
	key, err := d.readTextString()
	if err != nil {
		return nitpicking.LabelRemovePayload{}, err
	}
	return nitpicking.LabelRemovePayload{Key: key}, nil
}

func (d *cborDecoder) readRelPayload(mapLen uint64) (nitpicking.RelationshipType, string, error) {
	if mapLen != 2 {
		return "", "", invalidBundle("relationship payload must have 2 entries")
	}
	if err := d.expectMapKey(0); err != nil {
		return "", "", err
	}
	relCode, err := d.readSafeUint()
	if err != nil {
		return "", "", err
	}
	relType, err := decodeRelType(relCode)
	if err != nil {
		return "", "", err
	}
	if err := d.expectMapKey(1); err != nil {
		return "", "", err
	}
	targetID, err := d.readTextString()
	if err != nil {
		return "", "", err
	}
	return relType, targetID, nil
}

func (d *cborDecoder) readCommentAddPayload(mapLen uint64) (nitpicking.CommentAddPayload, error) {
	if mapLen != 2 {
		return nitpicking.CommentAddPayload{}, invalidBundle("comment_add payload must have 2 entries")
	}
	if err := d.expectMapKey(0); err != nil {
		return nitpicking.CommentAddPayload{}, err
	}
	commentID, err := d.readTextString()
	if err != nil {
		return nitpicking.CommentAddPayload{}, err
	}
	if err := d.expectMapKey(1); err != nil {
		return nitpicking.CommentAddPayload{}, err
	}
	body, err := d.readTextString()
	if err != nil {
		return nitpicking.CommentAddPayload{}, err
	}
	return nitpicking.CommentAddPayload{CommentID: commentID, Body: body}, nil
}

func decodeOpType(code uint64) (nitpicking.OpType, error) {
	switch code {
	case 0:
		return nitpicking.OpTicketCreate, nil
	case 1:
		return nitpicking.OpFieldUpdate, nil
	case 2:
		return nitpicking.OpStateSet, nil
	case 3:
		return nitpicking.OpTicketDelete, nil
	case 4:
		return nitpicking.OpLabelSet, nil
	case 5:
		return nitpicking.OpLabelRemove, nil
	case 6:
		return nitpicking.OpRelAdd, nil
	case 7:
		return nitpicking.OpRelRemove, nil
	case 8:
		return nitpicking.OpCommentAdd, nil
	default:
		return "", invalidBundle("unknown op_type code")
	}
}

func decodePriority(code uint64) (nitpicking.Priority, error) {
	switch code {
	case 0:
		return nitpicking.PriorityP0, nil
	case 1:
		return nitpicking.PriorityP1, nil
	case 2:
		return nitpicking.PriorityP2, nil
	case 3:
		return nitpicking.PriorityP3, nil
	case 4:
		return nitpicking.PriorityP4, nil
	default:
		return "", invalidBundle("unknown priority code")
	}
}

func decodeCreateState(code uint64) (nitpicking.State, error) {
	switch code {
	case 0:
		return nitpicking.StateOpen, nil
	case 1:
		return nitpicking.StateDeferred, nil
	default:
		return "", invalidBundle("invalid ticket_create state code")
	}
}

func decodeState(code uint64) (nitpicking.State, error) {
	switch code {
	case 0:
		return nitpicking.StateOpen, nil
	case 1:
		return nitpicking.StateDeferred, nil
	case 2:
		return nitpicking.StateClosed, nil
	default:
		return "", invalidBundle("unknown state code")
	}
}

func decodeFieldName(code uint64) (nitpicking.FieldName, error) {
	switch code {
	case 0:
		return nitpicking.FieldTitle, nil
	case 1:
		return nitpicking.FieldDescription, nil
	case 2:
		return nitpicking.FieldAcceptanceCriteria, nil
	case 3:
		return nitpicking.FieldPriority, nil
	case 4:
		return nitpicking.FieldParent, nil
	default:
		return "", invalidBundle("unknown field_update field code")
	}
}

func decodeRelType(code uint64) (nitpicking.RelationshipType, error) {
	switch code {
	case 0:
		return nitpicking.RelBlockedBy, nil
	case 1:
		return nitpicking.RelRelatedTo, nil
	default:
		return "", invalidBundle("unknown rel_type code")
	}
}
