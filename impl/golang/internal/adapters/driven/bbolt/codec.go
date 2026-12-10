// Package bbolt implements core.ForStoringWorkspaces and core.ForSearchingTickets
// backed by a single bbolt database with Core Deterministic CBOR encoding and
// keyed HMAC-SHA256 integrity verification inside .np/.
package bbolt

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"time"
	"unicode"

	"github.com/fxamacker/cbor/v2"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	bolt "go.etcd.io/bbolt"
	bolterrors "go.etcd.io/bbolt/errors"
)

const (
	dbFileName             = "local-v1.npdb"
	formatVersion          = 1
	supportedBundleVersion = 1

	metaKeyWorkspace        = "workspace"
	metaKeyIntegrityMAC     = "integrity_mac"
	searchMetaKeyGeneration = "generation"
)

var (
	bucketMeta        = []byte("meta")
	bucketOperations  = []byte("operations")
	bucketOpByTicket  = []byte("op_by_ticket")
	bucketOpIDs       = []byte("op_ids")
	bucketTickets     = []byte("tickets")
	bucketTombstones  = []byte("tombstones")
	bucketClaims      = []byte("claims")
	bucketSearchMeta  = []byte("search_meta")
	bucketSearchDocs  = []byte("search_docs")
	bucketSearchTerms = []byte("search_terms")

	authoritativeBuckets = [][]byte{
		bucketOperations,
		bucketOpByTicket,
		bucketOpIDs,
		bucketTickets,
		bucketTombstones,
		bucketClaims,
	}

	allBuckets = [][]byte{
		bucketMeta,
		bucketOperations,
		bucketOpByTicket,
		bucketOpIDs,
		bucketTickets,
		bucketTombstones,
		bucketClaims,
		bucketSearchMeta,
		bucketSearchDocs,
		bucketSearchTerms,
	}

	// Fixed application-level key material combined with per-workspace random salt
	// to derive each workspace's HMAC-SHA256 integrity key (CORE-CLAIM-009).
	workspaceMACMaterial = [32]byte{
		0x4e, 0x50, 0x42, 0x42, 0x89, 0x1a, 0x7c, 0x33,
		0xd1, 0x65, 0x0f, 0x92, 0x44, 0xbe, 0x27, 0x88,
		0x13, 0x5d, 0xf0, 0xa6, 0x3b, 0x71, 0xc8, 0x49,
		0x9e, 0x02, 0x6a, 0xd4, 0x55, 0x81, 0x2f, 0xec,
	}
)

var (
	cborEncMode = sync.OnceValues(func() (cbor.EncMode, error) {
		return cbor.CoreDetEncOptions().EncMode()
	})
	cborDecMode = sync.OnceValues(func() (cbor.DecMode, error) {
		return cbor.DecOptions{
			DupMapKey: cbor.DupMapKeyEnforcedAPF,
			UTF8:      cbor.UTF8RejectInvalid,
		}.DecMode()
	})
)

func cborMarshal(v any) ([]byte, error) {
	enc, err := cborEncMode()
	if err != nil {
		return nil, err
	}
	return enc.Marshal(v)
}

func cborUnmarshal(data []byte, dst any) error {
	dec, err := cborDecMode()
	if err != nil {
		return err
	}
	return dec.Unmarshal(data, dst)
}

func translateError(msg string, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*core.StoreError](err); ok {
		return err
	}
	if _, ok := errors.AsType[*nitpicking.Error](err); ok {
		return err
	}
	switch {
	case errors.Is(err, bolterrors.ErrTimeout):
		return &core.StoreError{Kind: core.StoreErrLockTimeout, Message: msg, Cause: err}
	case errors.Is(err, bolterrors.ErrVersionMismatch):
		return &core.StoreError{Kind: core.StoreErrIncompatibleVersion, Message: msg, Cause: err}
	case errors.Is(err, bolterrors.ErrInvalid),
		errors.Is(err, bolterrors.ErrChecksum),
		errors.Is(err, io.EOF),
		errors.Is(err, io.ErrUnexpectedEOF):
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: msg, Cause: err}
	case errors.Is(err, os.ErrNotExist):
		return &core.StoreError{Kind: core.StoreErrNotFound, Message: msg, Cause: err}
	default:
		return &core.StoreError{Kind: core.StoreErrIO, Message: msg, Cause: err}
	}
}

func encodeOperationStampKey(hlc nitpicking.HLC, replicaID, opID string) ([]byte, error) {
	if hlc.PhysicalMS < 0 || hlc.LogicalCounter < 0 {
		return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "negative HLC component in operation stamp"}
	}
	buf := make([]byte, 0, 16+len(replicaID)+1+len(opID))
	buf = binary.BigEndian.AppendUint64(buf, uint64(hlc.PhysicalMS))
	buf = binary.BigEndian.AppendUint64(buf, uint64(hlc.LogicalCounter))
	buf = append(buf, replicaID...)
	buf = append(buf, 0x00)
	buf = append(buf, opID...)
	return buf, nil
}

type storedMeta struct {
	FormatVersion int    `cbor:"1,keyasint"`
	BundleVersion int    `cbor:"2,keyasint"`
	Prefix        string `cbor:"3,keyasint"`
	ReplicaID     string `cbor:"4,keyasint"`
	HLCPhysicalMS int64  `cbor:"5,keyasint"`
	HLCLogical    int64  `cbor:"6,keyasint"`
	MutationSeq   int64  `cbor:"7,keyasint"`
	IntegritySalt []byte `cbor:"8,keyasint"`
}

func encodeStoredMeta(m storedMeta) ([]byte, error) {
	return cborMarshal(m)
}

func decodeStoredMeta(data []byte) (storedMeta, error) {
	var m storedMeta
	if err := cborUnmarshal(data, &m); err != nil {
		return storedMeta{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "decode workspace metadata", Cause: err}
	}
	return m, nil
}

type storedOperation struct {
	OpID         string  `cbor:"1,keyasint"`
	CausalParent *string `cbor:"2,keyasint,omitempty"`
	ReplicaID    string  `cbor:"3,keyasint"`
	PhysicalMS   int64   `cbor:"4,keyasint"`
	Logical      int64   `cbor:"5,keyasint"`
	WallTimeMS   int64   `cbor:"6,keyasint"`
	Author       string  `cbor:"7,keyasint"`
	TicketID     string  `cbor:"8,keyasint"`
	OpType       string  `cbor:"9,keyasint"`

	Title              *string  `cbor:"10,keyasint,omitempty"`
	Description        *string  `cbor:"11,keyasint,omitempty"`
	AcceptanceCriteria *string  `cbor:"12,keyasint,omitempty"`
	Priority           *string  `cbor:"13,keyasint,omitempty"`
	State              *string  `cbor:"14,keyasint,omitempty"`
	Parent             *string  `cbor:"15,keyasint,omitempty"`
	HasParent          bool     `cbor:"16,keyasint,omitempty"`
	Field              *string  `cbor:"17,keyasint,omitempty"`
	StringValue        *string  `cbor:"18,keyasint,omitempty"`
	PriorityValue      *string  `cbor:"19,keyasint,omitempty"`
	ParentValue        *string  `cbor:"20,keyasint,omitempty"`
	HasParentValue     bool     `cbor:"21,keyasint,omitempty"`
	ObservedLeafOps    []string `cbor:"22,keyasint,omitempty"`
	Key                *string  `cbor:"23,keyasint,omitempty"`
	Value              *string  `cbor:"24,keyasint,omitempty"`
	RelType            *string  `cbor:"25,keyasint,omitempty"`
	TargetID           *string  `cbor:"26,keyasint,omitempty"`
	CommentID          *string  `cbor:"27,keyasint,omitempty"`
	Body               *string  `cbor:"28,keyasint,omitempty"`
}

func encodeOperation(op nitpicking.Operation) ([]byte, error) {
	so := storedOperation{
		OpID:         op.OpID,
		CausalParent: op.CausalParent,
		ReplicaID:    op.ReplicaID,
		PhysicalMS:   op.HLC.PhysicalMS,
		Logical:      op.HLC.LogicalCounter,
		WallTimeMS:   op.WallTime.UnixMilli(),
		Author:       op.Author,
		TicketID:     op.TicketID,
		OpType:       string(op.OpType),
	}

	switch op.OpType {
	case nitpicking.OpTicketCreate:
		p, ok := op.Payload.(nitpicking.TicketCreatePayload)
		if !ok {
			return nil, fmt.Errorf("unexpected payload type for %s", op.OpType)
		}
		prio := string(p.Priority)
		st := string(p.State)
		so.Title = &p.Title
		so.Description = &p.Description
		so.AcceptanceCriteria = &p.AcceptanceCriteria
		so.Priority = &prio
		so.State = &st
		so.Parent = p.Parent
		so.HasParent = p.Parent != nil
	case nitpicking.OpFieldUpdate:
		p, ok := op.Payload.(nitpicking.FieldUpdatePayload)
		if !ok {
			return nil, fmt.Errorf("unexpected payload type for %s", op.OpType)
		}
		f := string(p.Field)
		so.Field = &f
		so.StringValue = p.StringValue
		if p.PriorityValue != nil {
			s := string(*p.PriorityValue)
			so.PriorityValue = &s
		}
		so.ParentValue = p.ParentValue
		so.HasParentValue = p.ParentValue != nil
	case nitpicking.OpStateSet:
		p, ok := op.Payload.(nitpicking.StateSetPayload)
		if !ok {
			return nil, fmt.Errorf("unexpected payload type for %s", op.OpType)
		}
		s := string(p.State)
		so.State = &s
	case nitpicking.OpTicketDelete:
		p, ok := op.Payload.(nitpicking.TicketDeletePayload)
		if !ok {
			return nil, fmt.Errorf("unexpected payload type for %s", op.OpType)
		}
		so.ObservedLeafOps = p.ObservedLeafOps
	case nitpicking.OpLabelSet:
		p, ok := op.Payload.(nitpicking.LabelSetPayload)
		if !ok {
			return nil, fmt.Errorf("unexpected payload type for %s", op.OpType)
		}
		so.Key = &p.Key
		so.Value = &p.Value
	case nitpicking.OpLabelRemove:
		p, ok := op.Payload.(nitpicking.LabelRemovePayload)
		if !ok {
			return nil, fmt.Errorf("unexpected payload type for %s", op.OpType)
		}
		so.Key = &p.Key
	case nitpicking.OpRelAdd:
		p, ok := op.Payload.(nitpicking.RelAddPayload)
		if !ok {
			return nil, fmt.Errorf("unexpected payload type for %s", op.OpType)
		}
		rt := string(p.RelType)
		so.RelType = &rt
		so.TargetID = &p.TargetID
	case nitpicking.OpRelRemove:
		p, ok := op.Payload.(nitpicking.RelRemovePayload)
		if !ok {
			return nil, fmt.Errorf("unexpected payload type for %s", op.OpType)
		}
		rt := string(p.RelType)
		so.RelType = &rt
		so.TargetID = &p.TargetID
	case nitpicking.OpCommentAdd:
		p, ok := op.Payload.(nitpicking.CommentAddPayload)
		if !ok {
			return nil, fmt.Errorf("unexpected payload type for %s", op.OpType)
		}
		so.CommentID = &p.CommentID
		so.Body = &p.Body
	default:
		return nil, fmt.Errorf("unknown op_type %q", op.OpType)
	}

	return cborMarshal(so)
}

func decodeOperation(data []byte) (nitpicking.Operation, error) {
	var so storedOperation
	if err := cborUnmarshal(data, &so); err != nil {
		return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "decode operation", Cause: err}
	}

	opType := nitpicking.OpType(so.OpType)
	var payload nitpicking.OperationPayload

	switch opType {
	case nitpicking.OpTicketCreate:
		if so.Title == nil || so.Description == nil || so.AcceptanceCriteria == nil || so.Priority == nil || so.State == nil {
			return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "incomplete ticket_create payload"}
		}
		var parent *string
		if so.HasParent {
			if so.Parent == nil {
				return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "corrupted ticket_create parent flag"}
			}
			parent = new(*so.Parent)
		}
		payload = nitpicking.TicketCreatePayload{
			Title:              *so.Title,
			Description:        *so.Description,
			AcceptanceCriteria: *so.AcceptanceCriteria,
			Priority:           nitpicking.Priority(*so.Priority),
			State:              nitpicking.State(*so.State),
			Parent:             parent,
		}
	case nitpicking.OpFieldUpdate:
		if so.Field == nil {
			return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "incomplete field_update payload"}
		}
		var prio *nitpicking.Priority
		if so.PriorityValue != nil {
			p := nitpicking.Priority(*so.PriorityValue)
			prio = &p
		}
		var parentVal *string
		if so.HasParentValue {
			if so.ParentValue == nil {
				return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "corrupted field_update parent_value flag"}
			}
			parentVal = new(*so.ParentValue)
		}
		payload = nitpicking.FieldUpdatePayload{
			Field:         nitpicking.FieldName(*so.Field),
			StringValue:   so.StringValue,
			PriorityValue: prio,
			ParentValue:   parentVal,
		}
	case nitpicking.OpStateSet:
		if so.State == nil {
			return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "incomplete state_set payload"}
		}
		payload = nitpicking.StateSetPayload{State: nitpicking.State(*so.State)}
	case nitpicking.OpTicketDelete:
		payload = nitpicking.TicketDeletePayload{ObservedLeafOps: so.ObservedLeafOps}
	case nitpicking.OpLabelSet:
		if so.Key == nil || so.Value == nil {
			return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "incomplete label_set payload"}
		}
		payload = nitpicking.LabelSetPayload{Key: *so.Key, Value: *so.Value}
	case nitpicking.OpLabelRemove:
		if so.Key == nil {
			return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "incomplete label_remove payload"}
		}
		payload = nitpicking.LabelRemovePayload{Key: *so.Key}
	case nitpicking.OpRelAdd:
		if so.RelType == nil || so.TargetID == nil {
			return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "incomplete rel_add payload"}
		}
		payload = nitpicking.RelAddPayload{RelType: nitpicking.RelationshipType(*so.RelType), TargetID: *so.TargetID}
	case nitpicking.OpRelRemove:
		if so.RelType == nil || so.TargetID == nil {
			return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "incomplete rel_remove payload"}
		}
		payload = nitpicking.RelRemovePayload{RelType: nitpicking.RelationshipType(*so.RelType), TargetID: *so.TargetID}
	case nitpicking.OpCommentAdd:
		if so.CommentID == nil || so.Body == nil {
			return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "incomplete comment_add payload"}
		}
		payload = nitpicking.CommentAddPayload{CommentID: *so.CommentID, Body: *so.Body}
	default:
		return nitpicking.Operation{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: fmt.Sprintf("unknown op_type %q", opType)}
	}

	return nitpicking.Operation{
		OpID:         so.OpID,
		CausalParent: so.CausalParent,
		ReplicaID:    so.ReplicaID,
		HLC: nitpicking.HLC{
			PhysicalMS:     so.PhysicalMS,
			LogicalCounter: so.Logical,
		},
		WallTime: time.UnixMilli(so.WallTimeMS).UTC(),
		Author:   so.Author,
		TicketID: so.TicketID,
		OpType:   opType,
		Payload:  payload,
	}, nil
}

type storedLabel struct {
	Key       string `cbor:"1,keyasint"`
	KeyFold   string `cbor:"2,keyasint"`
	Value     string `cbor:"3,keyasint"`
	ValueNorm string `cbor:"4,keyasint"`
}

type storedComment struct {
	ID          string `cbor:"1,keyasint"`
	Author      string `cbor:"2,keyasint"`
	Body        string `cbor:"3,keyasint"`
	CreatedAtMS int64  `cbor:"4,keyasint"`
}

type storedTicket struct {
	ID                  string              `cbor:"1,keyasint"`
	Title               string              `cbor:"2,keyasint"`
	Description         string              `cbor:"3,keyasint"`
	AcceptanceCriteria  string              `cbor:"4,keyasint"`
	Priority            string              `cbor:"5,keyasint"`
	State               string              `cbor:"6,keyasint"`
	Author              string              `cbor:"7,keyasint"`
	AuthorKey           string              `cbor:"8,keyasint"`
	Parent              *string             `cbor:"9,keyasint,omitempty"`
	CreatedAtMS         int64               `cbor:"10,keyasint"`
	Labels              []storedLabel       `cbor:"11,keyasint,omitempty"`
	BlockedBy           []string            `cbor:"12,keyasint,omitempty"`
	RelatedTo           []string            `cbor:"13,keyasint,omitempty"`
	Comments            []storedComment     `cbor:"14,keyasint,omitempty"`
	CanonicalCreateOpID string              `cbor:"15,keyasint"`
	WinningFieldOpIDs   map[string]string   `cbor:"16,keyasint"`
	WinningStateOpID    string              `cbor:"17,keyasint"`
	SurvivingLabelOpIDs map[string][]string `cbor:"18,keyasint"`
	SurvivingBlockedOps map[string][]string `cbor:"19,keyasint"`
	SurvivingRelatedOps map[string][]string `cbor:"20,keyasint"`
	LeafOpIDs           []string            `cbor:"21,keyasint,omitempty"`
	MaxOwnWallTimeMS    int64               `cbor:"22,keyasint"`
}

func toStoredLabels(labels []core.MaterializedLabel) []storedLabel {
	if len(labels) == 0 {
		return nil
	}
	out := make([]storedLabel, len(labels))
	for i, l := range labels {
		out[i] = storedLabel{
			Key:       l.Key,
			KeyFold:   l.KeyFold,
			Value:     l.Value,
			ValueNorm: l.ValueNorm,
		}
	}
	return out
}

func fromStoredLabels(labels []storedLabel) []core.MaterializedLabel {
	if len(labels) == 0 {
		return nil
	}
	out := make([]core.MaterializedLabel, len(labels))
	for i, l := range labels {
		out[i] = core.MaterializedLabel{
			Key:       l.Key,
			KeyFold:   l.KeyFold,
			Value:     l.Value,
			ValueNorm: l.ValueNorm,
		}
	}
	return out
}

func toStoredComments(comments []nitpicking.Comment) []storedComment {
	if len(comments) == 0 {
		return nil
	}
	out := make([]storedComment, len(comments))
	for i, c := range comments {
		out[i] = storedComment{
			ID:          c.ID,
			Author:      c.Author,
			Body:        c.Body,
			CreatedAtMS: c.CreatedAt.UnixMilli(),
		}
	}
	return out
}

func fromStoredComments(comments []storedComment) []nitpicking.Comment {
	if len(comments) == 0 {
		return nil
	}
	out := make([]nitpicking.Comment, len(comments))
	for i, c := range comments {
		out[i] = nitpicking.Comment{
			ID:        c.ID,
			Author:    c.Author,
			Body:      c.Body,
			CreatedAt: time.UnixMilli(c.CreatedAtMS).UTC(),
		}
	}
	return out
}

func encodeTicket(mt core.MaterializedTicket) ([]byte, error) {
	winFields := make(map[string]string, len(mt.WinningFieldOpIDs))
	for k, v := range mt.WinningFieldOpIDs {
		winFields[string(k)] = v
	}
	st := storedTicket{
		ID:                  mt.ID,
		Title:               mt.Title,
		Description:         mt.Description,
		AcceptanceCriteria:  mt.AcceptanceCriteria,
		Priority:            string(mt.Priority),
		State:               string(mt.State),
		Author:              mt.Author,
		AuthorKey:           mt.AuthorKey,
		Parent:              mt.Parent,
		CreatedAtMS:         mt.CreatedAt.UnixMilli(),
		Labels:              toStoredLabels(mt.Labels),
		BlockedBy:           mt.BlockedBy,
		RelatedTo:           mt.RelatedTo,
		Comments:            toStoredComments(mt.Comments),
		CanonicalCreateOpID: mt.CanonicalCreateOpID,
		WinningFieldOpIDs:   winFields,
		WinningStateOpID:    mt.WinningStateOpID,
		SurvivingLabelOpIDs: nonNilSliceMap(mt.SurvivingLabelOpIDs),
		SurvivingBlockedOps: nonNilSliceMap(mt.SurvivingBlockedOps),
		SurvivingRelatedOps: nonNilSliceMap(mt.SurvivingRelatedOps),
		LeafOpIDs:           mt.LeafOpIDs,
		MaxOwnWallTimeMS:    mt.MaxOwnWallTime.UnixMilli(),
	}
	return cborMarshal(st)
}

func decodeTicket(data []byte) (core.MaterializedTicket, error) {
	var st storedTicket
	if err := cborUnmarshal(data, &st); err != nil {
		return core.MaterializedTicket{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "decode ticket", Cause: err}
	}
	winFields := make(map[nitpicking.FieldName]string, len(st.WinningFieldOpIDs))
	for k, v := range st.WinningFieldOpIDs {
		winFields[nitpicking.FieldName(k)] = v
	}
	return core.MaterializedTicket{
		ID:                  st.ID,
		Title:               st.Title,
		Description:         st.Description,
		AcceptanceCriteria:  st.AcceptanceCriteria,
		Priority:            nitpicking.Priority(st.Priority),
		State:               nitpicking.State(st.State),
		Author:              st.Author,
		AuthorKey:           st.AuthorKey,
		Parent:              st.Parent,
		CreatedAt:           time.UnixMilli(st.CreatedAtMS).UTC(),
		Labels:              fromStoredLabels(st.Labels),
		BlockedBy:           st.BlockedBy,
		RelatedTo:           st.RelatedTo,
		Comments:            fromStoredComments(st.Comments),
		CanonicalCreateOpID: st.CanonicalCreateOpID,
		WinningFieldOpIDs:   winFields,
		WinningStateOpID:    st.WinningStateOpID,
		SurvivingLabelOpIDs: nonNilSliceMap(st.SurvivingLabelOpIDs),
		SurvivingBlockedOps: nonNilSliceMap(st.SurvivingBlockedOps),
		SurvivingRelatedOps: nonNilSliceMap(st.SurvivingRelatedOps),
		LeafOpIDs:           st.LeafOpIDs,
		MaxOwnWallTime:      time.UnixMilli(st.MaxOwnWallTimeMS).UTC(),
	}, nil
}

type storedClaim struct {
	TicketID    string `cbor:"1,keyasint"`
	TokenSHA256 []byte `cbor:"2,keyasint"`
	Author      string `cbor:"3,keyasint"`
	ClaimedAtMS int64  `cbor:"4,keyasint"`
}

func encodeClaim(c core.ClaimRecord) ([]byte, error) {
	return cborMarshal(storedClaim{
		TicketID:    c.TicketID,
		TokenSHA256: c.TokenSHA256[:],
		Author:      c.Author,
		ClaimedAtMS: c.ClaimedAt.UnixMilli(),
	})
}

func decodeClaim(data []byte) (core.ClaimRecord, error) {
	var sc storedClaim
	if err := cborUnmarshal(data, &sc); err != nil {
		return core.ClaimRecord{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "decode claim", Cause: err}
	}
	if len(sc.TokenSHA256) != sha256.Size {
		return core.ClaimRecord{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "corrupted SHA-256 token digest"}
	}
	var digest [32]byte
	copy(digest[:], sc.TokenSHA256)
	return core.ClaimRecord{
		TicketID:    sc.TicketID,
		TokenSHA256: digest,
		Author:      sc.Author,
		ClaimedAt:   time.UnixMilli(sc.ClaimedAtMS).UTC(),
	}, nil
}

type storedSearchDoc struct {
	TicketID           string          `cbor:"1,keyasint"`
	Title              string          `cbor:"2,keyasint"`
	Description        string          `cbor:"3,keyasint"`
	AcceptanceCriteria string          `cbor:"4,keyasint"`
	State              string          `cbor:"5,keyasint"`
	Labels             []storedLabel   `cbor:"6,keyasint,omitempty"`
	Comments           []storedComment `cbor:"7,keyasint,omitempty"`
}

func encodeSearchDoc(doc core.SearchDocument) ([]byte, error) {
	return cborMarshal(storedSearchDoc{
		TicketID:           doc.TicketID,
		Title:              doc.Title,
		Description:        doc.Description,
		AcceptanceCriteria: doc.AcceptanceCriteria,
		State:              string(doc.State),
		Labels:             toStoredLabels(doc.Labels),
		Comments:           toStoredComments(doc.Comments),
	})
}

func decodeSearchDoc(data []byte) (core.SearchDocument, error) {
	var sd storedSearchDoc
	if err := cborUnmarshal(data, &sd); err != nil {
		return core.SearchDocument{}, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "decode search document", Cause: err}
	}
	return core.SearchDocument{
		TicketID:           sd.TicketID,
		Title:              sd.Title,
		Description:        sd.Description,
		AcceptanceCriteria: sd.AcceptanceCriteria,
		State:              nitpicking.State(sd.State),
		Labels:             fromStoredLabels(sd.Labels),
		Comments:           fromStoredComments(sd.Comments),
	}, nil
}

func nonNilSliceMap(m map[string][]string) map[string][]string {
	if m == nil {
		return map[string][]string{}
	}
	return m
}

func deriveWorkspaceMACKey(salt []byte) [32]byte {
	mac := hmac.New(sha256.New, workspaceMACMaterial[:])
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write([]byte("nitpicking-bbolt-v1-integrity"))
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write(salt)
	var out [32]byte
	copy(out[:], mac.Sum(nil))
	return out
}

func writeLengthPrefixed(w io.Writer, b []byte) {
	var lenBuf [8]byte
	binary.BigEndian.PutUint64(lenBuf[:], uint64(len(b)))
	// hash.Hash.Write never returns an error.
	_, _ = w.Write(lenBuf[:])
	// hash.Hash.Write never returns an error.
	_, _ = w.Write(b)
}

func computeIntegrityMAC(tx *bolt.Tx, salt []byte) ([]byte, error) {
	metaB := tx.Bucket(bucketMeta)
	if metaB == nil {
		return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "meta bucket missing"}
	}
	wsVal := metaB.Get([]byte(metaKeyWorkspace))
	if wsVal == nil {
		return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "workspace metadata missing"}
	}

	// Reject unexpected top-level buckets so out-of-band injections cannot hide there.
	if err := tx.ForEach(func(name []byte, _ *bolt.Bucket) error {
		if !slices.ContainsFunc(allBuckets, func(known []byte) bool { return bytes.Equal(known, name) }) {
			return &core.StoreError{Kind: core.StoreErrCorrupted, Message: fmt.Sprintf("unexpected bucket %q", name)}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	// Reject unexpected keys in meta bucket so out-of-band injections cannot hide there.
	c := metaB.Cursor()
	for k, _ := c.First(); k != nil; k, _ = c.Next() {
		ks := string(k)
		if ks != metaKeyWorkspace && ks != metaKeyIntegrityMAC {
			return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "unexpected key in meta bucket"}
		}
	}

	key := deriveWorkspaceMACKey(salt)
	mac := hmac.New(sha256.New, key[:])
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write([]byte{0x01})
	writeLengthPrefixed(mac, bucketMeta)
	writeLengthPrefixed(mac, []byte(metaKeyWorkspace))
	writeLengthPrefixed(mac, wsVal)
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write([]byte{0x02})

	for _, name := range authoritativeBuckets {
		b := tx.Bucket(name)
		if b == nil {
			return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: fmt.Sprintf("bucket %s missing", name)}
		}
		// hash.Hash.Write never returns an error.
		_, _ = mac.Write([]byte{0x01})
		writeLengthPrefixed(mac, name)
		cur := b.Cursor()
		for k, v := cur.First(); k != nil; k, v = cur.Next() {
			if v == nil {
				return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: fmt.Sprintf("unexpected nested bucket in %s", name)}
			}
			writeLengthPrefixed(mac, k)
			writeLengthPrefixed(mac, v)
		}
		// hash.Hash.Write never returns an error.
		_, _ = mac.Write([]byte{0x02})
	}

	return mac.Sum(nil), nil
}

func verifyIntegrityMAC(tx *bolt.Tx, salt []byte) error {
	metaB := tx.Bucket(bucketMeta)
	if metaB == nil {
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "meta bucket missing"}
	}
	gotMAC := metaB.Get([]byte(metaKeyIntegrityMAC))
	if len(gotMAC) != sha256.Size {
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "workspace integrity MAC missing or invalid"}
	}
	wantMAC, err := computeIntegrityMAC(tx, salt)
	if err != nil {
		return err
	}
	if !hmac.Equal(gotMAC, wantMAC) {
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "workspace integrity verification failed"}
	}
	return nil
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_'
}

func asciiFoldWord(s string) string {
	b := []byte(s)
	changed := false
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
			changed = true
		}
	}
	if !changed {
		return s
	}
	return string(b)
}

func extractWordTokensASCIIFold(text string) []string {
	seen := make(map[string]struct{})
	var tokens []string
	var buf bytes.Buffer

	flush := func() {
		if buf.Len() == 0 {
			return
		}
		tok := asciiFoldWord(buf.String())
		buf.Reset()
		if _, dup := seen[tok]; !dup {
			seen[tok] = struct{}{}
			tokens = append(tokens, tok)
		}
	}

	for _, r := range text {
		if isWordRune(r) {
			buf.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	slices.Sort(tokens)
	return tokens
}
