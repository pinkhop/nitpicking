package bundle_test

import (
	"encoding/hex"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/bundle"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestEncode_EmptyBundle_MatchesExactSpecBytes(t *testing.T) {
	t.Parallel()

	// Given
	b := crdt.Bundle{
		Version:    1,
		Prefix:     "PRJ",
		Operations: nil,
	}
	wantHex := "d9d9f7a400444e5042000101026350524a0300"

	// When
	raw, err := bundle.Encode(b)
	// Then
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if gotHex := hex.EncodeToString(raw); gotHex != wantHex {
		t.Fatalf("hex mismatch:\n got: %s\nwant: %s", gotHex, wantHex)
	}
}

func TestDecode_UnsupportedVersionPrecedence_OverCorruptRemainder(t *testing.T) {
	t.Parallel()

	// Given: tag 55799, map(2), key 0 -> "NPB\0", key 1 -> version 2, followed by garbage.
	raw, err := hex.DecodeString("d9d9f7a200444e5042000102deadbeef")
	if err != nil {
		t.Fatalf("hex decode: %v", err)
	}

	// When
	_, decErr := bundle.Decode(raw)

	// Then
	if !errors.Is(decErr, bundle.ErrUnsupportedVersion) {
		t.Fatalf("expected ErrUnsupportedVersion, got %v", decErr)
	}
}

func TestDecode_NonMinimalVersionUint_ReturnsInvalidBundle(t *testing.T) {
	t.Parallel()

	// Given: key 1 encoded with non-minimal 1-byte uint 0x18 0x02 instead of 0x02.
	raw, err := hex.DecodeString("d9d9f7a200444e504200011802")
	if err != nil {
		t.Fatalf("hex decode: %v", err)
	}

	// When
	_, decErr := bundle.Decode(raw)

	// Then
	if !errors.Is(decErr, bundle.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle, got %v", decErr)
	}
}

func TestRoundTrip_AllOperationTypes_PreservesLogicalBundle(t *testing.T) {
	t.Parallel()

	// Given
	parentOp := "op-create-a"
	stateOp := "op-state-a"
	parentTicket := "PRJ-000001"
	newTitle := "Updated title"
	b := crdt.Bundle{
		Version: 1,
		Prefix:  "PRJ",
		Operations: []crdt.Operation{
			{
				OpID:       "op-create-a",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1000, LogicalCounter: 0},
				WallTimeMS: 1000,
				Author:     "alice",
				TicketID:   "PRJ-000001",
				OpType:     crdt.OpTicketCreate,
				Payload: crdt.Payload{
					Title:              "First",
					Description:        "desc",
					AcceptanceCriteria: "ac",
					Priority:           crdt.PriorityP1,
					State:              crdt.StateOpen,
				},
			},
			{
				OpID:       "op-create-b",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1001, LogicalCounter: 0},
				WallTimeMS: 1001,
				Author:     "alice",
				TicketID:   "PRJ-000002",
				OpType:     crdt.OpTicketCreate,
				Payload: crdt.Payload{
					Title:    "Second",
					Priority: crdt.PriorityP2,
					State:    crdt.StateDeferred,
					Parent:   &parentTicket,
				},
			},
			{
				OpID:         "op-field-a",
				CausalParent: &parentOp,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1002, LogicalCounter: 0},
				WallTimeMS:   1002,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload: crdt.Payload{
					Field:      crdt.FieldTitle,
					FieldValue: &newTitle,
				},
			},
			{
				OpID:         "op-state-a",
				CausalParent: &parentOp,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1003, LogicalCounter: 0},
				WallTimeMS:   1003,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpStateSet,
				Payload:      crdt.Payload{State: crdt.StateClosed},
			},
			{
				OpID:         "op-label-a",
				CausalParent: &parentOp,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1004, LogicalCounter: 0},
				WallTimeMS:   1004,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpLabelSet,
				Payload:      crdt.Payload{LabelKey: "env", LabelValue: "prod"},
			},
			{
				OpID:       "op-rel-blk",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1005, LogicalCounter: 0},
				WallTimeMS: 1005,
				Author:     "alice",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000002"},
				OpType:     crdt.OpBlockingSet,
				Payload:    crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
			},
			{
				OpID:       "op-rel-sim",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1006, LogicalCounter: 0},
				WallTimeMS: 1006,
				Author:     "alice",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000002"},
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			{
				OpID:         "op-cmt-a",
				CausalParent: &parentOp,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1007, LogicalCounter: 0},
				WallTimeMS:   1007,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:       "PRJ-000001-c000001",
					CommentBody:     "Closed with reason",
					ObservedSlotOps: []string{"op-state-a"},
				},
			},
			{
				OpID:         "op-dismiss",
				CausalParent: &stateOp,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1008, LogicalCounter: 0},
				WallTimeMS:   1008,
				Author:       "alice",
				OpType:       crdt.OpBranchDismiss,
			},
		},
	}

	// When
	raw1, err := bundle.Encode(b)
	if err != nil {
		t.Fatalf("Encode 1 failed: %v", err)
	}
	decoded, err := bundle.Decode(raw1)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	raw2, err := bundle.Encode(decoded)
	if err != nil {
		t.Fatalf("Encode 2 failed: %v", err)
	}

	// Then
	if diff := cmp.Diff(b, decoded); diff != "" {
		t.Fatalf("round-trip mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(raw1, raw2); diff != "" {
		t.Fatalf("canonical re-encode mismatch:\n%s", diff)
	}
}
