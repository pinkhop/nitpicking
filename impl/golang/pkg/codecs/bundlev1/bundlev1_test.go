package bundlev1_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/codecs/bundlev1"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func decodeHex(t *testing.T, s string) []byte {
	t.Helper()
	cleaned := strings.Join(strings.Fields(s), "")
	b, err := hex.DecodeString(cleaned)
	if err != nil {
		t.Fatalf("hex.DecodeString failed: %v", err)
	}
	return b
}

// failingTailReader yields prefix bytes then returns an error if read further.
// Used to prove NPB1-HDR-002 Step 2 stops immediately after reading key 1.
type failingTailReader struct {
	prefix []byte
	pos    int
	err    error
}

func (r *failingTailReader) Read(p []byte) (int, error) {
	if r.pos < len(r.prefix) {
		n := copy(p, r.prefix[r.pos:])
		r.pos += n
		return n, nil
	}
	return 0, r.err
}

func TestEncodeAndDecode_BidirectionalVectors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		bundle    nitpicking.Bundle
		binaryHex string
	}{
		{
			// Example: header-empty-v1-bundle
			name: "header-empty-v1-bundle",
			bundle: nitpicking.Bundle{
				Version:    1,
				Prefix:     "PRJ",
				Operations: []nitpicking.Operation{},
			},
			binaryHex: "D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 00",
		},
		{
			// Example: uint-max-safe-boundary-valid
			name: "uint-max-safe-boundary-valid",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []nitpicking.Operation{
					{
						OpID:         "op-1",
						CausalParent: nil,
						ReplicaID:    "rep-1",
						HLC:          nitpicking.HLC{PhysicalMS: 9007199254740991, LogicalCounter: 9007199254740991},
						WallTime:     time.UnixMilli(9007199254740991).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpTicketCreate,
						Payload: nitpicking.TicketCreatePayload{
							Title:    "Fix bug",
							Priority: nitpicking.PriorityP2,
							State:    nitpicking.StateOpen,
							Parent:   nil,
						},
					},
				},
			},
			binaryHex: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 1F FF FF FF FF FF FF 1B 00 1F FF FF FF FF FF FF 04 1B 00 1F FF FF FF FF FF FF 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 67 46 69 78 20 62 75 67 01 60 02 60 03 02 04 00 05 F6
			`,
		},
		{
			// Example: text-valid-nfd-emoji-and-allowed-controls
			name: "text-valid-nfd-emoji-and-allowed-controls",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []nitpicking.Operation{
					{
						OpID:         "op-1",
						CausalParent: nil,
						ReplicaID:    "rep-1",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000000000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000000000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpTicketCreate,
						Payload: nitpicking.TicketCreatePayload{
							Title:       "Cafe\u0301 \U0001F680",
							Description: "line1\tcol2\r\nline2",
							Priority:    nitpicking.PriorityP2,
							State:       nitpicking.StateOpen,
						},
					},
				},
			},
			binaryHex: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 6B 43 61 66 65 CC 81 20 F0 9F 9A 80 01 71 6C 69 6E 65 31 09 63 6F 6C 32 0D 0A 6C 69 6E 65 32 02 60 03 02 04 00 05 F6
			`,
		},
		{
			// Example: op-ticket-create-root-and-deferred-child
			name: "op-ticket-create-root-and-deferred-child",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []nitpicking.Operation{
					{
						OpID:      "op-1",
						ReplicaID: "rep-a",
						HLC:       nitpicking.HLC{PhysicalMS: 1700000000000, LogicalCounter: 0},
						WallTime:  time.UnixMilli(1700000000000).UTC(),
						Author:    "alice",
						TicketID:  "PRJ-00001",
						OpType:    nitpicking.OpTicketCreate,
						Payload: nitpicking.TicketCreatePayload{
							Title:              "Root",
							Description:        "Top ticket",
							AcceptanceCriteria: "Done",
							Priority:           nitpicking.PriorityP0,
							State:              nitpicking.StateOpen,
						},
					},
					{
						OpID:      "op-2",
						ReplicaID: "rep-a",
						HLC:       nitpicking.HLC{PhysicalMS: 1700000001000, LogicalCounter: 0},
						WallTime:  time.UnixMilli(1700000001000).UTC(),
						Author:    "alice",
						TicketID:  "PRJ-00002",
						OpType:    nitpicking.OpTicketCreate,
						Payload: nitpicking.TicketCreatePayload{
							Title:    "Child",
							Priority: nitpicking.PriorityP4,
							State:    nitpicking.StateDeferred,
							Parent:   new("PRJ-00001"),
						},
					},
				},
			},
			binaryHex: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 02
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 64 52 6F 6F 74 01 6A 54 6F 70 20 74 69 63 6B 65 74 02 64 44 6F 6E 65 03 00 04 00 05 F6
				A9 00 64 6F 70 2D 32 01 F6 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 32 07 00 08 A6 00 65 43 68 69 6C 64 01 60 02 60 03 04 04 01 05 69 50 52 4A 2D 30 30 30 30 31
			`,
		},
		{
			// Example: op-field-update-all-five-fields
			name: "op-field-update-all-five-fields",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []nitpicking.Operation{
					{
						OpID:         "op-2",
						CausalParent: new("op-1"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000001000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000001000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpFieldUpdate,
						Payload:      nitpicking.FieldUpdatePayload{Field: nitpicking.FieldTitle, StringValue: new("Updated")},
					},
					{
						OpID:         "op-3",
						CausalParent: new("op-2"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000002000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000002000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpFieldUpdate,
						Payload:      nitpicking.FieldUpdatePayload{Field: nitpicking.FieldDescription, StringValue: new("")},
					},
					{
						OpID:         "op-4",
						CausalParent: new("op-3"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000003000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000003000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpFieldUpdate,
						Payload:      nitpicking.FieldUpdatePayload{Field: nitpicking.FieldAcceptanceCriteria, StringValue: new("Pass")},
					},
					{
						OpID:         "op-5",
						CausalParent: new("op-4"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000004000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000004000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpFieldUpdate,
						Payload:      nitpicking.FieldUpdatePayload{Field: nitpicking.FieldPriority, PriorityValue: new(nitpicking.PriorityP1)},
					},
					{
						OpID:         "op-6",
						CausalParent: new("op-5"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000005000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000005000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpFieldUpdate,
						Payload:      nitpicking.FieldUpdatePayload{Field: nitpicking.FieldParent, ParentValue: nil},
					},
				},
			},
			binaryHex: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 05
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 01 08 A2 00 00 01 67 55 70 64 61 74 65 64
				A9 00 64 6F 70 2D 33 01 64 6F 70 2D 32 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6F D0 00 04 1B 00 00 01 8B CF E5 6F D0 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 01 08 A2 00 01 01 60
				A9 00 64 6F 70 2D 34 01 64 6F 70 2D 33 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 73 B8 00 04 1B 00 00 01 8B CF E5 73 B8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 01 08 A2 00 02 01 64 50 61 73 73
				A9 00 64 6F 70 2D 35 01 64 6F 70 2D 34 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 77 A0 00 04 1B 00 00 01 8B CF E5 77 A0 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 01 08 A2 00 03 01 01
				A9 00 64 6F 70 2D 36 01 64 6F 70 2D 35 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 7B 88 00 04 1B 00 00 01 8B CF E5 7B 88 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 01 08 A2 00 04 01 F6
			`,
		},
		{
			// Example: op-state-set-and-ticket-delete
			name: "op-state-set-and-ticket-delete",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []nitpicking.Operation{
					{
						OpID:         "op-30",
						CausalParent: new("op-20"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000001000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000001000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpStateSet,
						Payload:      nitpicking.StateSetPayload{State: nitpicking.StateClosed},
					},
					{
						OpID:         "op-31",
						CausalParent: new("op-30"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000002000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000002000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpTicketDelete,
						Payload:      nitpicking.TicketDeletePayload{ObservedLeafOps: []string{"op-10", "op-20"}},
					},
				},
			},
			binaryHex: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 02
				A9 00 65 6F 70 2D 33 30 01 65 6F 70 2D 32 30 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 02 08 A1 00 02
				A9 00 65 6F 70 2D 33 31 01 65 6F 70 2D 33 30 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6F D0 00 04 1B 00 00 01 8B CF E5 6F D0 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 03 08 A1 00 82 65 6F 70 2D 31 30 65 6F 70 2D 32 30
			`,
		},
		{
			// Example: op-labels-relationships-and-comment
			name: "op-labels-relationships-and-comment",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []nitpicking.Operation{
					{
						OpID:         "op-2",
						CausalParent: new("op-1"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000001000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000001000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpLabelSet,
						Payload:      nitpicking.LabelSetPayload{Key: "area", Value: "cli"},
					},
					{
						OpID:         "op-3",
						CausalParent: new("op-2"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000002000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000002000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpLabelRemove,
						Payload:      nitpicking.LabelRemovePayload{Key: "area"},
					},
					{
						OpID:         "op-4",
						CausalParent: new("op-3"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000003000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000003000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpRelAdd,
						Payload:      nitpicking.RelAddPayload{RelType: nitpicking.RelBlockedBy, TargetID: "PRJ-00002"},
					},
					{
						OpID:         "op-5",
						CausalParent: new("op-4"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000004000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000004000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpRelRemove,
						Payload:      nitpicking.RelRemovePayload{RelType: nitpicking.RelRelatedTo, TargetID: "PRJ-00003"},
					},
					{
						OpID:         "op-6",
						CausalParent: new("op-5"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000005000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000005000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpCommentAdd,
						Payload:      nitpicking.CommentAddPayload{CommentID: "cmt-1", Body: "Ready"},
					},
				},
			},
			binaryHex: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 05
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 04 08 A2 00 64 61 72 65 61 01 63 63 6C 69
				A9 00 64 6F 70 2D 33 01 64 6F 70 2D 32 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6F D0 00 04 1B 00 00 01 8B CF E5 6F D0 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 05 08 A1 00 64 61 72 65 61
				A9 00 64 6F 70 2D 34 01 64 6F 70 2D 33 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 73 B8 00 04 1B 00 00 01 8B CF E5 73 B8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 06 08 A2 00 00 01 69 50 52 4A 2D 30 30 30 30 32
				A9 00 64 6F 70 2D 35 01 64 6F 70 2D 34 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 77 A0 00 04 1B 00 00 01 8B CF E5 77 A0 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 07 08 A2 00 01 01 69 50 52 4A 2D 30 30 30 30 33
				A9 00 64 6F 70 2D 36 01 64 6F 70 2D 35 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 7B 88 00 04 1B 00 00 01 8B CF E5 7B 88 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 08 08 A2 00 65 63 6D 74 2D 31 01 65 52 65 61 64 79
			`,
		},
		{
			// Example: boundary-format-valid-non-core-values-roundtrip
			name: "boundary-format-valid-non-core-values-roundtrip",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  "prj",
				Operations: []nitpicking.Operation{
					{
						OpID:         "dup op",
						CausalParent: new("missing parent"),
						ReplicaID:    "rep 1",
						HLC:          nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1000).UTC(),
						Author:       " alice ",
						TicketID:     "OTHER-99",
						OpType:       nitpicking.OpLabelSet,
						Payload:      nitpicking.LabelSetPayload{Key: "np-reserved", Value: "v"},
					},
					{
						OpID:         "dup op",
						CausalParent: new("missing parent"),
						ReplicaID:    "rep 1",
						HLC:          nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 1},
						WallTime:     time.UnixMilli(1000).UTC(),
						Author:       " bob ",
						TicketID:     "OTHER-99",
						OpType:       nitpicking.OpTicketDelete,
						Payload:      nitpicking.TicketDeletePayload{ObservedLeafOps: []string{"z", "a", "z"}},
					},
				},
			},
			binaryHex: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 70 72 6A 03 02
				A9 00 66 64 75 70 20 6F 70 01 6E 6D 69 73 73 69 6E 67 20 70 61 72 65 6E 74 02 65 72 65 70 20 31 03 82 19 03 E8 00 04 19 03 E8 05 67 20 61 6C 69 63 65 20 06 68 4F 54 48 45 52 2D 39 39 07 04 08 A2 00 6B 6E 70 2D 72 65 73 65 72 76 65 64 01 61 76
				A9 00 66 64 75 70 20 6F 70 01 6E 6D 69 73 73 69 6E 67 20 70 61 72 65 6E 74 02 65 72 65 70 20 31 03 82 19 03 E8 01 04 19 03 E8 05 65 20 62 6F 62 20 06 68 4F 54 48 45 52 2D 39 39 07 03 08 A1 00 83 61 7A 61 61 61 7A
			`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/encode", func(t *testing.T) {
			t.Parallel()

			// Given
			wantBytes := decodeHex(t, tc.binaryHex)

			// When
			gotBytes, err := bundlev1.Encode(tc.bundle)
			// Then
			if err != nil {
				t.Fatalf("Encode() unexpected error: %v", err)
			}
			if diff := cmp.Diff(wantBytes, gotBytes); diff != "" {
				t.Fatalf("Encode() bytes mismatch (-want +got):\n%s", diff)
			}
		})

		t.Run(tc.name+"/decode", func(t *testing.T) {
			t.Parallel()

			// Given
			raw := decodeHex(t, tc.binaryHex)

			// When
			gotBundle, err := bundlev1.Decode(raw)
			// Then
			if err != nil {
				t.Fatalf("Decode() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.bundle, gotBundle); diff != "" {
				t.Fatalf("Decode() bundle mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestEncode_CanonicalNormalization_SortsOperationsAndFloorsTimestamps(t *testing.T) {
	t.Parallel()

	t.Run("order-encode-sorts-by-4-tuple-utf8-bytes", func(t *testing.T) {
		t.Parallel()

		// Given
		input := nitpicking.Bundle{
			Version: 1,
			Prefix:  "PRJ",
			Operations: []nitpicking.Operation{
				{
					OpID:         "op-4",
					CausalParent: new("op-1"),
					ReplicaID:    "R-A",
					HLC:          nitpicking.HLC{PhysicalMS: 2000, LogicalCounter: 0},
					WallTime:     time.UnixMilli(2000).UTC(),
					Author:       "alice",
					TicketID:     "PRJ-00001",
					OpType:       nitpicking.OpStateSet,
					Payload:      nitpicking.StateSetPayload{State: nitpicking.StateClosed},
				},
				{
					OpID:         "op-0",
					CausalParent: new("op-1"),
					ReplicaID:    "r-a",
					HLC:          nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 1},
					WallTime:     time.UnixMilli(1000).UTC(),
					Author:       "alice",
					TicketID:     "PRJ-00001",
					OpType:       nitpicking.OpLabelSet,
					Payload:      nitpicking.LabelSetPayload{Key: "k", Value: "v3"},
				},
				{
					OpID:         "op-3",
					CausalParent: new("op-1"),
					ReplicaID:    "R-B",
					HLC:          nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 1},
					WallTime:     time.UnixMilli(1000).UTC(),
					Author:       "alice",
					TicketID:     "PRJ-00001",
					OpType:       nitpicking.OpLabelSet,
					Payload:      nitpicking.LabelSetPayload{Key: "k", Value: "v2"},
				},
				{
					OpID:      "op-1",
					ReplicaID: "r-a",
					HLC:       nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 0},
					WallTime:  time.UnixMilli(1000).UTC(),
					Author:    "alice",
					TicketID:  "PRJ-00001",
					OpType:    nitpicking.OpTicketCreate,
					Payload: nitpicking.TicketCreatePayload{
						Title:    "T",
						Priority: nitpicking.PriorityP2,
						State:    nitpicking.StateOpen,
					},
				},
				{
					OpID:         "op-2",
					CausalParent: new("op-1"),
					ReplicaID:    "R-B",
					HLC:          nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 1},
					WallTime:     time.UnixMilli(1000).UTC(),
					Author:       "alice",
					TicketID:     "PRJ-00001",
					OpType:       nitpicking.OpLabelSet,
					Payload:      nitpicking.LabelSetPayload{Key: "k", Value: "v1"},
				},
			},
		}
		want := decodeHex(t, `
			D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 05
			A9 00 64 6F 70 2D 31 01 F6 02 63 72 2D 61 03 82 19 03 E8 00 04 19 03 E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 61 54 01 60 02 60 03 02 04 00 05 F6
			A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 63 52 2D 42 03 82 19 03 E8 01 04 19 03 E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 04 08 A2 00 61 6B 01 62 76 31
			A9 00 64 6F 70 2D 33 01 64 6F 70 2D 31 02 63 52 2D 42 03 82 19 03 E8 01 04 19 03 E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 04 08 A2 00 61 6B 01 62 76 32
			A9 00 64 6F 70 2D 30 01 64 6F 70 2D 31 02 63 72 2D 61 03 82 19 03 E8 01 04 19 03 E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 04 08 A2 00 61 6B 01 62 76 33
			A9 00 64 6F 70 2D 34 01 64 6F 70 2D 31 02 63 52 2D 41 03 82 19 07 D0 00 04 19 07 D0 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 02 08 A1 00 02
		`)

		// When
		got, err := bundlev1.Encode(input)
		// Then
		if err != nil {
			t.Fatalf("Encode() unexpected error: %v", err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("Encode() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("time-encode-submillisecond-utc-floored", func(t *testing.T) {
		t.Parallel()

		// Given
		wallTime, err := time.Parse(time.RFC3339Nano, "2026-12-01T12:00:00.999999Z")
		if err != nil {
			t.Fatalf("time.Parse failed: %v", err)
		}
		input := nitpicking.Bundle{
			Version: 1,
			Prefix:  "PRJ",
			Operations: []nitpicking.Operation{
				{
					OpID:      "op-1",
					ReplicaID: "r-a",
					HLC:       nitpicking.HLC{PhysicalMS: 1796126400999, LogicalCounter: 0},
					WallTime:  wallTime,
					Author:    "alice",
					TicketID:  "PRJ-00001",
					OpType:    nitpicking.OpTicketCreate,
					Payload: nitpicking.TicketCreatePayload{
						Title:    "T",
						Priority: nitpicking.PriorityP2,
						State:    nitpicking.StateOpen,
					},
				},
			},
		}
		want := decodeHex(t, `
			D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
			A9 00 64 6F 70 2D 31 01 F6 02 63 72 2D 61 03 82 1B 00 00 01 A2 31 79 E1 E7 00 04 1B 00 00 01 A2 31 79 E1 E7 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 61 54 01 60 02 60 03 02 04 00 05 F6
		`)

		// When
		got, err := bundlev1.Encode(input)
		// Then
		if err != nil {
			t.Fatalf("Encode() unexpected error: %v", err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("Encode() mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestDecode_Rejections(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		hexInput string
		wantCat  bundlev1.RejectionCategory
	}{
		{
			name:     "header-future-version-before-opaque-body",
			hexInput: "D9 D9 F7 A3 00 44 4E 50 42 00 01 02 02 F5 28 B5 2F FD",
			wantCat:  bundlev1.RejectionUnsupportedVersion,
		},
		{
			name:     "header-version-zero-unsupported-decode",
			hexInput: "D9 D9 F7 A2 00 44 4E 50 42 00 01 00",
			wantCat:  bundlev1.RejectionUnsupportedVersion,
		},
		{
			name:     "header-version-exceeds-safe-uint-decode",
			hexInput: "D9 D9 F7 A4 00 44 4E 50 42 00 01 1B 00 20 00 00 00 00 00 00 02 63 50 52 4A 03 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "header-missing-self-described-tag",
			hexInput: "A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "header-wrong-magic-bytes",
			hexInput: "D9 D9 F7 A4 00 44 4E 50 58 00 01 01 02 63 50 52 4A 03 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "header-map-fewer-than-two-entries",
			hexInput: "D9 D9 F7 A1 00 44 4E 50 42 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "header-v1-missing-operation-count-key",
			hexInput: "D9 D9 F7 A3 00 44 4E 50 42 00 01 01 02 63 50 52 4A",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "header-v1-unknown-extra-key",
			hexInput: "D9 D9 F7 A5 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 00 04 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "framing-empty-byte-stream",
			hexInput: "",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name: "framing-truncated-between-operations",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 02
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 A2 3B C6 96 00 00 04 1B 00 00 01 A2 3B C6 96 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 64 49 6E 69 74 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "framing-truncated-mid-operation",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 A2 3B C6 96 00 00 04 1B 00 00 01 A2 3B C6 96 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 64 49 6E 69 74 01 60
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "framing-trailing-byte-after-last-item",
			hexInput: "D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 00 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name: "framing-extra-operation-beyond-count",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 00
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 A2 3B C6 96 00 00 04 1B 00 00 01 A2 3B C6 96 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 64 49 6E 69 74 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "cbor-non-minimal-integer-width",
			hexInput: "D9 D9 F7 A4 00 44 4E 50 42 00 01 18 01 02 63 50 52 4A 03 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "cbor-non-minimal-tag-width",
			hexInput: "DA 00 00 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "cbor-indefinite-length-header-map",
			hexInput: "D9 D9 F7 BF 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 00 FF",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "cbor-indefinite-length-text-string",
			hexInput: "D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 7F 63 50 52 4A FF 03 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name: "cbor-indefinite-length-hlc-array",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 9F 1B 00 00 01 8B CF E5 68 00 00 FF 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 67 46 69 78 20 62 75 67 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "cbor-unsorted-header-map-keys",
			hexInput: "D9 D9 F7 A4 00 44 4E 50 42 00 01 01 03 00 02 63 50 52 4A",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "cbor-duplicate-header-map-key",
			hexInput: "D9 D9 F7 A5 00 44 4E 50 42 00 01 01 02 63 50 52 4A 02 63 50 52 4A 03 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name: "cbor-float64-wall-time-rejected",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 FB 42 78 BC FE 56 80 00 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 67 46 69 78 20 62 75 67 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "cbor-extra-tag-on-wall-time-rejected",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 C1 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 67 46 69 78 20 62 75 67 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "cbor-negative-hlc-counter-rejected",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 20 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 67 46 69 78 20 62 75 67 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "cbor-undefined-causal-parent-rejected",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F7 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 67 46 69 78 20 62 75 67 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "cbor-boolean-in-payload-rejected",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 02 08 A1 00 F5
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "cbor-unexpected-bstr-in-prefix-rejected",
			hexInput: "D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 43 50 52 4A 03 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name: "uint-over-safe-boundary-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 20 00 00 00 00 00 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 67 46 69 78 20 62 75 67 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "text-invalid-utf8-bytes-decode",
			hexInput: "D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 62 C3 28 03 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name:     "text-nul-in-prefix-decode",
			hexInput: "D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 64 50 52 00 4A 03 00",
			wantCat:  bundlev1.RejectionInvalidBundle,
		},
		{
			name: "text-vertical-tab-in-title-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 63 61 0B 62 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "text-del-in-title-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 63 61 7F 62 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "text-c1-nel-in-title-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 64 61 C2 85 62 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "text-noncharacter-ufdd0-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 65 61 EF B7 90 62 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "text-noncharacter-ufffe-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 31 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 65 61 EF BF BE 62 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-ticket-create-non-null-causal-parent-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 64 6F 70 2D 30 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 64 52 6F 6F 74 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-state-set-null-causal-parent-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 32 01 F6 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 02 08 A1 00 02
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-omitted-causal-parent-key-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A8 00 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 64 52 6F 6F 74 01 60 02 60 03 02 04 00 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-omitted-parent-key-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A5 00 64 52 6F 6F 74 01 60 02 60 03 02 04 00
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-ticket-create-closed-state-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 31 01 F6 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 68 00 00 04 1B 00 00 01 8B CF E5 68 00 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 64 52 6F 6F 74 01 60 02 60 03 02 04 02 05 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-field-update-title-null-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 01 08 A2 00 00 01 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-field-update-description-null-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 01 08 A2 00 01 01 F6
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-field-update-priority-string-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 01 08 A2 00 03 01 62 50 31
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-field-update-priority-out-of-range-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 01 08 A2 00 03 01 05
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-ticket-delete-empty-observed-leaves-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 03 08 A1 00 80
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-unknown-op-type-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 09 08 A0
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-unknown-rel-type-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 06 08 A2 00 02 01 69 50 52 4A 2D 30 30 30 30 32
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-label-remove-extra-payload-key-decode",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 01
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 65 72 65 70 2D 61 03 82 1B 00 00 01 8B CF E5 6B E8 00 04 1B 00 00 01 8B CF E5 6B E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 05 08 A2 00 64 61 72 65 61 01 63 63 6C 69
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "order-decode-decreasing-physical-ms",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 02
				A9 00 64 6F 70 2D 31 01 F6 02 63 72 2D 61 03 82 19 07 D0 00 04 19 07 D0 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 61 54 01 60 02 60 03 02 04 00 05 F6
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 63 72 2D 61 03 82 19 03 E8 00 04 19 03 E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 05 08 A1 00 61 6B
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "order-decode-equal-consecutive-stamps",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 02
				A9 00 64 6F 70 2D 31 01 F6 02 63 72 2D 61 03 82 19 03 E8 00 04 19 03 E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 61 54 01 60 02 60 03 02 04 00 05 F6
				A9 00 64 6F 70 2D 31 01 64 6F 70 2D 31 02 63 72 2D 61 03 82 19 03 E8 00 04 19 03 E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 05 08 A1 00 61 6B
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "order-decode-lowercase-before-uppercase-replica",
			hexInput: `
				D9 D9 F7 A4 00 44 4E 50 42 00 01 01 02 63 50 52 4A 03 02
				A9 00 64 6F 70 2D 31 01 F6 02 63 72 2D 61 03 82 19 03 E8 00 04 19 03 E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 00 08 A6 00 61 54 01 60 02 60 03 02 04 00 05 F6
				A9 00 64 6F 70 2D 32 01 64 6F 70 2D 31 02 63 52 2D 42 03 82 19 03 E8 00 04 19 03 E8 05 65 61 6C 69 63 65 06 69 50 52 4A 2D 30 30 30 30 31 07 05 08 A1 00 61 6B
			`,
			wantCat: bundlev1.RejectionInvalidBundle,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			raw := decodeHex(t, tc.hexInput)

			// When
			_, err := bundlev1.Decode(raw)

			// Then
			gotCat, ok := bundlev1.CategoryOf(err)
			if !ok || gotCat != tc.wantCat {
				t.Fatalf("Decode() error = %v (cat=%q, ok=%v), want category %q", err, gotCat, ok, tc.wantCat)
			}
		})
	}
}

func TestDecodeFrom_StopsAtKey1OnUnsupportedVersion(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		prefixHex string
	}{
		{
			name:      "version-2-stops-before-opaque-body",
			prefixHex: "D9 D9 F7 A3 00 44 4E 50 42 00 01 02",
		},
		{
			name:      "version-0-stops-at-key-1",
			prefixHex: "D9 D9 F7 A2 00 44 4E 50 42 00 01 00",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			r := &failingTailReader{
				prefix: decodeHex(t, tc.prefixHex),
				err:    errors.New("reader must not read past key 1"),
			}

			// When
			_, err := bundlev1.DecodeFrom(r)

			// Then
			if !bundlev1.IsUnsupportedVersion(err) {
				t.Fatalf("DecodeFrom() error = %v, want unsupported_version", err)
			}
		})
	}
}

func TestDecodeFrom_PropagatesTransportIOError(t *testing.T) {
	t.Parallel()

	// Given
	ioErr := errors.New("disk read failure")
	r := &failingTailReader{
		prefix: decodeHex(t, "D9 D9 F7 A4 00 44 4E 50 42 00 01 01"),
		err:    ioErr,
	}

	// When
	_, err := bundlev1.DecodeFrom(r)

	// Then
	if !errors.Is(err, ioErr) {
		t.Fatalf("DecodeFrom() error = %v, want wrapped %v", err, ioErr)
	}
	if _, ok := bundlev1.CategoryOf(err); ok {
		t.Fatalf("DecodeFrom() returned format rejection for transport IO error: %v", err)
	}
}

func TestEncode_Rejections(t *testing.T) {
	t.Parallel()

	validCreateOp := func() nitpicking.Operation {
		return nitpicking.Operation{
			OpID:      "op-1",
			ReplicaID: "rep-a",
			HLC:       nitpicking.HLC{PhysicalMS: 1700000000000, LogicalCounter: 0},
			WallTime:  time.UnixMilli(1700000000000).UTC(),
			Author:    "alice",
			TicketID:  "PRJ-00001",
			OpType:    nitpicking.OpTicketCreate,
			Payload: nitpicking.TicketCreatePayload{
				Title:    "Root",
				Priority: nitpicking.PriorityP2,
				State:    nitpicking.StateOpen,
			},
		}
	}

	preEpochHalfMS, err := time.Parse(time.RFC3339Nano, "1969-12-31T23:59:59.999500Z")
	if err != nil {
		t.Fatalf("time.Parse failed: %v", err)
	}
	preEpochOneMS, err := time.Parse(time.RFC3339Nano, "1969-12-31T23:59:59.999Z")
	if err != nil {
		t.Fatalf("time.Parse failed: %v", err)
	}

	cases := []struct {
		name    string
		bundle  nitpicking.Bundle
		wantCat bundlev1.RejectionCategory
	}{
		{
			name:    "header-version-two-unsupported-encode",
			bundle:  nitpicking.Bundle{Version: 2, Prefix: "PRJ"},
			wantCat: bundlev1.RejectionUnsupportedVersion,
		},
		{
			name:    "header-negative-version-encode",
			bundle:  nitpicking.Bundle{Version: -1, Prefix: "PRJ"},
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name:    "header-version-over-safe-uint-encode",
			bundle:  nitpicking.Bundle{Version: 9007199254740992, Prefix: "PRJ"},
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "uint-over-safe-boundary-encode",
			bundle: func() nitpicking.Bundle {
				op := validCreateOp()
				op.WallTime = time.UnixMilli(9007199254740992).UTC()
				return nitpicking.Bundle{Version: 1, Prefix: "PRJ", Operations: []nitpicking.Operation{op}}
			}(),
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "time-encode-pre-epoch-submillisecond-rejected",
			bundle: func() nitpicking.Bundle {
				op := validCreateOp()
				op.WallTime = preEpochHalfMS
				return nitpicking.Bundle{Version: 1, Prefix: "PRJ", Operations: []nitpicking.Operation{op}}
			}(),
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "time-encode-pre-epoch-one-ms-rejected",
			bundle: func() nitpicking.Bundle {
				op := validCreateOp()
				op.WallTime = preEpochOneMS
				return nitpicking.Bundle{Version: 1, Prefix: "PRJ", Operations: []nitpicking.Operation{op}}
			}(),
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "time-encode-negative-wall-time-ms-rejected",
			bundle: func() nitpicking.Bundle {
				op := validCreateOp()
				op.WallTime = time.UnixMilli(-1).UTC()
				return nitpicking.Bundle{Version: 1, Prefix: "PRJ", Operations: []nitpicking.Operation{op}}
			}(),
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "text-disallowed-bel-control-encode",
			bundle: func() nitpicking.Bundle {
				op := validCreateOp()
				op.Payload = nitpicking.TicketCreatePayload{
					Title:    "alert\u0007",
					Priority: nitpicking.PriorityP2,
					State:    nitpicking.StateOpen,
				}
				return nitpicking.Bundle{Version: 1, Prefix: "PRJ", Operations: []nitpicking.Operation{op}}
			}(),
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "text-invalid-utf8-encode",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  string([]byte{0xC3, 0x28}),
			},
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-ticket-create-closed-state-encode",
			bundle: func() nitpicking.Bundle {
				op := validCreateOp()
				op.Payload = nitpicking.TicketCreatePayload{
					Title:    "Root",
					Priority: nitpicking.PriorityP2,
					State:    nitpicking.StateClosed,
				}
				return nitpicking.Bundle{Version: 1, Prefix: "PRJ", Operations: []nitpicking.Operation{op}}
			}(),
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-ticket-delete-empty-observed-leaves-encode",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []nitpicking.Operation{
					{
						OpID:         "op-2",
						CausalParent: new("op-1"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1700000001000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1700000001000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpTicketDelete,
						Payload:      nitpicking.TicketDeletePayload{ObservedLeafOps: []string{}},
					},
				},
			},
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "op-non-canonical-priority-name-encode",
			bundle: func() nitpicking.Bundle {
				op := validCreateOp()
				op.Payload = nitpicking.TicketCreatePayload{
					Title:    "Root",
					Priority: nitpicking.Priority("p2"),
					State:    nitpicking.StateOpen,
				}
				return nitpicking.Bundle{Version: 1, Prefix: "PRJ", Operations: []nitpicking.Operation{op}}
			}(),
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "order-encode-duplicate-4-tuple-stamp",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []nitpicking.Operation{
					validCreateOp(),
					func() nitpicking.Operation {
						op := validCreateOp()
						op.CausalParent = new("op-1")
						op.OpType = nitpicking.OpLabelRemove
						op.Payload = nitpicking.LabelRemovePayload{Key: "k"}
						return op
					}(),
				},
			},
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "mismatched-causal-parent-for-ticket-create",
			bundle: func() nitpicking.Bundle {
				op := validCreateOp()
				op.CausalParent = new("op-0")
				return nitpicking.Bundle{Version: 1, Prefix: "PRJ", Operations: []nitpicking.Operation{op}}
			}(),
			wantCat: bundlev1.RejectionInvalidBundle,
		},
		{
			name: "field-update-null-title-rejected",
			bundle: nitpicking.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []nitpicking.Operation{
					{
						OpID:         "op-2",
						CausalParent: new("op-1"),
						ReplicaID:    "rep-a",
						HLC:          nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 0},
						WallTime:     time.UnixMilli(1000).UTC(),
						Author:       "alice",
						TicketID:     "PRJ-00001",
						OpType:       nitpicking.OpFieldUpdate,
						Payload:      nitpicking.FieldUpdatePayload{Field: nitpicking.FieldTitle, StringValue: nil},
					},
				},
			},
			wantCat: bundlev1.RejectionInvalidBundle,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			var buf bytes.Buffer

			// When
			err := bundlev1.EncodeTo(&buf, tc.bundle)

			// Then
			gotCat, ok := bundlev1.CategoryOf(err)
			if !ok || gotCat != tc.wantCat {
				t.Fatalf("EncodeTo() error = %v (cat=%q, ok=%v), want category %q", err, gotCat, ok, tc.wantCat)
			}
			if buf.Len() != 0 {
				t.Fatalf("EncodeTo() wrote %d bytes on failure, want 0", buf.Len())
			}
		})
	}
}

func TestEncodeAndDecode_RoundTripBitForBit(t *testing.T) {
	t.Parallel()

	// Given
	original := nitpicking.Bundle{
		Version: 1,
		Prefix:  "APP",
		Operations: []nitpicking.Operation{
			{
				OpID:      "op-1",
				ReplicaID: "rep-1",
				HLC:       nitpicking.HLC{PhysicalMS: 1700000000000, LogicalCounter: 0},
				WallTime:  time.UnixMilli(1700000000000).UTC(),
				Author:    "alice",
				TicketID:  "APP-00001",
				OpType:    nitpicking.OpTicketCreate,
				Payload: nitpicking.TicketCreatePayload{
					Title:    "Initial",
					Priority: nitpicking.PriorityP2,
					State:    nitpicking.StateOpen,
				},
			},
		},
	}

	// When
	encoded, encErr := bundlev1.Encode(original)
	decoded, decErr := bundlev1.Decode(encoded)
	reEncoded, reEncErr := bundlev1.Encode(decoded)

	// Then
	if encErr != nil || decErr != nil || reEncErr != nil {
		t.Fatalf("unexpected errors: enc=%v dec=%v reEnc=%v", encErr, decErr, reEncErr)
	}
	if diff := cmp.Diff(original, decoded); diff != "" {
		t.Fatalf("round-trip Bundle mismatch (-want +got):\n%s", diff)
	}
	if !bytes.Equal(encoded, reEncoded) {
		t.Fatalf("round-trip bytes differ:\nencoded:   %x\nreEncoded: %x", encoded, reEncoded)
	}
}
