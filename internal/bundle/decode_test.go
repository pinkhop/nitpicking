package bundle_test

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/bundle"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// encodeRawCBORUint encodes a CBOR major type + unsigned integer using preferred shortest encoding.
func encodeRawCBORUint(major byte, v uint64) []byte {
	prefix := major << 5
	switch {
	case v <= 23:
		return []byte{prefix | byte(v)}
	case v <= 0xFF:
		return []byte{prefix | 24, byte(v)}
	case v <= 0xFFFF:
		return binary.BigEndian.AppendUint16([]byte{prefix | 25}, uint16(v))
	case v <= 0xFFFFFFFF:
		return binary.BigEndian.AppendUint32([]byte{prefix | 26}, uint32(v))
	default:
		return binary.BigEndian.AppendUint64([]byte{prefix | 27}, v)
	}
}

func encodeRawCBORTstr(s string) []byte {
	return append(encodeRawCBORUint(3, uint64(len(s))), s...)
}

func decodeHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("hex.DecodeString(%q): %v", s, err)
	}
	return b
}

// v1HeaderBytes constructs a valid v1 header with the given prefix and opCount.
func v1HeaderBytes(prefix string, opCount uint64) []byte {
	var out []byte
	out = append(out, 0xD9, 0xD9, 0xF7, 0xA4)
	out = append(out, 0x00, 0x44, 'N', 'P', 'B', 0x00)
	out = append(out, 0x01, 0x01)
	out = append(out, 0x02)
	out = append(out, encodeRawCBORTstr(prefix)...)
	out = append(out, 0x03)
	out = append(out, encodeRawCBORUint(0, opCount)...)
	return out
}

// rawOpSpec describes raw CBOR items for each key of an operation map so tests can
// construct arbitrary malformed, non-minimal, or out-of-range wire streams cleanly.
type rawOpSpec struct {
	mapLen       byte // 0xA8 or 0xA9 (default 0xA9 unless omitKey6)
	omitKey6     bool
	opID         []byte
	causalParent []byte
	replicaID    []byte
	hlc          []byte
	wallTime     []byte
	author       []byte
	key6         []byte
	opType       []byte
	payload      []byte
}

func defaultTicketCreateRawOp() rawOpSpec {
	return rawOpSpec{
		opID:         encodeRawCBORTstr("op-1"),
		causalParent: []byte{0xF6},
		replicaID:    encodeRawCBORTstr("rep-1"),
		hlc:          []byte{0x82, 0x19, 0x03, 0xE8, 0x00}, // [1000, 0]
		wallTime:     []byte{0x19, 0x03, 0xE8},             // 1000
		author:       encodeRawCBORTstr("alice"),
		key6:         encodeRawCBORTstr("PRJ-000001"),
		opType:       []byte{0x00},
		payload: append(
			append([]byte{0xA6, 0x00}, encodeRawCBORTstr("Title")...),
			0x01, 0x60, 0x02, 0x60, 0x03, 0x02, 0x04, 0x00, 0x05, 0xF6,
		),
	}
}

func (s rawOpSpec) bytes() []byte {
	mapLen := s.mapLen
	if mapLen == 0 {
		if s.omitKey6 {
			mapLen = 0xA8
		} else {
			mapLen = 0xA9
		}
	}
	var out []byte
	out = append(out, mapLen)
	out = append(out, 0x00)
	out = append(out, s.opID...)
	out = append(out, 0x01)
	out = append(out, s.causalParent...)
	out = append(out, 0x02)
	out = append(out, s.replicaID...)
	out = append(out, 0x03)
	out = append(out, s.hlc...)
	out = append(out, 0x04)
	out = append(out, s.wallTime...)
	out = append(out, 0x05)
	out = append(out, s.author...)
	if !s.omitKey6 {
		out = append(out, 0x06)
		out = append(out, s.key6...)
	}
	out = append(out, 0x07)
	out = append(out, s.opType...)
	out = append(out, 0x08)
	out = append(out, s.payload...)
	return out
}

func singleOpStream(op rawOpSpec) []byte {
	return append(v1HeaderBytes("PRJ", 1), op.bytes()...)
}

// allOpTypesBundle returns a valid bundle covering all 10 op_types and all 5 field_update fields.
func allOpTypesBundle() crdt.Bundle {
	return crdt.Bundle{
		Version: 1,
		Prefix:  "PRJ",
		Operations: []crdt.Operation{
			{
				OpID:       "op-01-create-a",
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
					Priority:           crdt.PriorityP0,
					State:              crdt.StateOpen,
				},
			},
			{
				OpID:       "op-02-create-b",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1001, LogicalCounter: 0},
				WallTimeMS: 1001,
				Author:     "alice",
				TicketID:   "PRJ-000002",
				OpType:     crdt.OpTicketCreate,
				Payload: crdt.Payload{
					Title:    "Second",
					Priority: crdt.PriorityP4,
					State:    crdt.StateDeferred,
					Parent:   new("PRJ-000001"),
				},
			},
			{
				OpID:         "op-03-field-title",
				CausalParent: new("op-01-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1002, LogicalCounter: 0},
				WallTimeMS:   1002,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Updated")},
			},
			{
				OpID:         "op-04-field-desc",
				CausalParent: new("op-01-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1003, LogicalCounter: 0},
				WallTimeMS:   1003,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldDescription, FieldValue: new("")},
			},
			{
				OpID:         "op-05-field-ac",
				CausalParent: new("op-01-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1004, LogicalCounter: 0},
				WallTimeMS:   1004,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldAcceptanceCriteria, FieldValue: new("Done")},
			},
			{
				OpID:         "op-06-field-pri",
				CausalParent: new("op-01-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1005, LogicalCounter: 0},
				WallTimeMS:   1005,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldPriority, FieldValue: new("P3")},
			},
			{
				OpID:         "op-07-field-parent-set",
				CausalParent: new("op-02-create-b"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1006, LogicalCounter: 0},
				WallTimeMS:   1006,
				Author:       "alice",
				TicketID:     "PRJ-000002",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldParent, FieldValue: nil},
			},
			{
				OpID:         "op-08-state",
				CausalParent: new("op-01-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1007, LogicalCounter: 0},
				WallTimeMS:   1007,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpStateSet,
				Payload:      crdt.Payload{State: crdt.StateClosed},
			},
			{
				OpID:         "op-09-label-set",
				CausalParent: new("op-01-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1008, LogicalCounter: 0},
				WallTimeMS:   1008,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpLabelSet,
				Payload:      crdt.Payload{LabelKey: "env", LabelValue: "prod"},
			},
			{
				OpID:         "op-10-label-remove",
				CausalParent: new("op-09-label-set"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1009, LogicalCounter: 0},
				WallTimeMS:   1009,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpLabelRemove,
				Payload:      crdt.Payload{LabelKey: "env"},
			},
			{
				OpID:       "op-11-blocking",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1010, LogicalCounter: 0},
				WallTimeMS: 1010,
				Author:     "alice",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000002"},
				OpType:     crdt.OpBlockingSet,
				Payload:    crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			},
			{
				OpID:       "op-12-related",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 1011, LogicalCounter: 0},
				WallTimeMS: 1011,
				Author:     "alice",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000002"},
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			{
				OpID:         "op-13-comment",
				CausalParent: new("op-01-create-a"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1012, LogicalCounter: 0},
				WallTimeMS:   1012,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:       "PRJ-000001-c000001",
					CommentBody:     "Noted",
					ObservedSlotOps: []string{"op-03-field-title", "op-08-state"},
				},
			},
			{
				OpID:         "op-14-dismiss",
				CausalParent: new("op-13-comment"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1013, LogicalCounter: 0},
				WallTimeMS:   1013,
				Author:       "alice",
				OpType:       crdt.OpBranchDismiss,
			},
			{
				OpID:         "op-15-delete",
				CausalParent: new("op-02-create-b"),
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 1014, LogicalCounter: 0},
				WallTimeMS:   1014,
				Author:       "alice",
				TicketID:     "PRJ-000002",
				OpType:       crdt.OpTicketDelete,
				Payload:      crdt.Payload{ObservedLeafOps: []string{"op-07-field-parent-set", "op-11-blocking", "op-12-related"}},
			},
		},
	}
}

func TestDecode_HeaderAndVersionRejection(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		hexData string
		wantErr error
	}{
		{
			name:    "empty_stream",
			hexData: "",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "truncated_tag_two_bytes",
			hexData: "d9d9",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "missing_self_described_tag",
			hexData: "a400444e5042000101026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "wrong_tag_number",
			hexData: "d9d9f6a400444e5042000101026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "non_minimal_4byte_tag_55799",
			hexData: "da0000d9f7a400444e5042000101026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_not_a_map",
			hexData: "d9d9f78400444e5042000101",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_map_zero_entries",
			hexData: "d9d9f7a0",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_map_one_entry",
			hexData: "d9d9f7a100444e504200",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "indefinite_length_header_map",
			hexData: "d9d9f7bf00444e5042000101026350524a0300ff",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_first_key_not_zero",
			hexData: "d9d9f7a401444e5042000101026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_magic_is_tstr_not_bstr",
			hexData: "d9d9f7a400644e5042000101026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_magic_wrong_length",
			hexData: "d9d9f7a400434e50420101026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_magic_wrong_bytes",
			hexData: "d9d9f7a400444e5058000101026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_magic_non_minimal_bstr_len",
			hexData: "d9d9f7a40058044e5042000101026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_second_key_not_one",
			hexData: "d9d9f7a400444e5042000201026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_version_negative_int",
			hexData: "d9d9f7a400444e5042000120026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_version_non_minimal_v1",
			hexData: "d9d9f7a400444e504200011801026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_version_exceeds_max_safe_uint",
			hexData: "d9d9f7a400444e504200011b0020000000000000026350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "header_version_zero_unsupported",
			hexData: "d9d9f7a200444e5042000100",
			wantErr: bundle.ErrUnsupportedVersion,
		},
		{
			name:    "header_version_two_precedence_over_opaque_body",
			hexData: "d9d9f7a300444e504200010202f528b52ffd",
			wantErr: bundle.ErrUnsupportedVersion,
		},
		{
			name:    "header_version_max_safe_uint_unsupported",
			hexData: "d9d9f7a200444e504200011b001fffffffffffff",
			wantErr: bundle.ErrUnsupportedVersion,
		},
		{
			name:    "v1_header_only_three_entries_missing_op_count",
			hexData: "d9d9f7a300444e5042000101026350524a",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "v1_header_five_entries_extra_key",
			hexData: "d9d9f7a500444e5042000101026350524a03000400",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "v1_header_unsorted_keys_3_before_2",
			hexData: "d9d9f7a400444e50420001010300026350524a",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "v1_header_duplicate_key_2",
			hexData: "d9d9f7a400444e5042000101026350524a026350524a",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "v1_header_prefix_is_bstr",
			hexData: "d9d9f7a400444e5042000101024350524a0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "v1_header_prefix_indefinite_tstr",
			hexData: "d9d9f7a400444e5042000101027f6350524aff0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "v1_header_prefix_invalid_utf8",
			hexData: "d9d9f7a400444e50420001010262fffe0300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "v1_header_prefix_disallowed_nul",
			hexData: "d9d9f7a400444e5042000101026250000300",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "v1_header_op_count_wrong_type",
			hexData: "d9d9f7a400444e5042000101026350524a036130",
			wantErr: bundle.ErrInvalidBundle,
		},
		{
			name:    "v1_header_op_count_exceeds_remaining_bytes",
			hexData: "d9d9f7a400444e5042000101026350524a03190100",
			wantErr: bundle.ErrInvalidBundle,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			raw := decodeHex(t, tc.hexData)

			// When
			_, err := bundle.Decode(raw)

			// Then
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Decode error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestDecode_CoreDeterministicCBORAndForbiddenTypes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		mutate func(op *rawOpSpec)
	}{
		{
			name: "non_minimal_1byte_uint_23",
			mutate: func(op *rawOpSpec) {
				op.wallTime = []byte{0x18, 23}
			},
		},
		{
			name: "non_minimal_2byte_uint_255",
			mutate: func(op *rawOpSpec) {
				op.wallTime = []byte{0x19, 0x00, 0xFF}
			},
		},
		{
			name: "non_minimal_4byte_uint_65535",
			mutate: func(op *rawOpSpec) {
				op.wallTime = []byte{0x1A, 0x00, 0x00, 0xFF, 0xFF}
			},
		},
		{
			name: "non_minimal_8byte_uint_max_uint32",
			mutate: func(op *rawOpSpec) {
				op.wallTime = []byte{0x1B, 0x00, 0x00, 0x00, 0x00, 0xFF, 0xFF, 0xFF, 0xFF}
			},
		},
		{
			name: "uint_exceeds_max_safe_uint_in_wall_time",
			mutate: func(op *rawOpSpec) {
				// 2^53 = 0x0020_0000_0000_0000
				op.wallTime = []byte{0x1B, 0x00, 0x20, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
			},
		},
		{
			name: "uint_exceeds_max_safe_uint_in_hlc_physical",
			mutate: func(op *rawOpSpec) {
				op.hlc = []byte{0x82, 0x1B, 0x00, 0x20, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
			},
		},
		{
			name: "uint_exceeds_max_safe_uint_in_hlc_counter",
			mutate: func(op *rawOpSpec) {
				op.hlc = []byte{0x82, 0x01, 0x1B, 0x00, 0x20, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
			},
		},
		{
			name: "disallowed_additional_info_28",
			mutate: func(op *rawOpSpec) {
				op.wallTime = []byte{0x1C}
			},
		},
		{
			name: "indefinite_length_hlc_array",
			mutate: func(op *rawOpSpec) {
				op.hlc = []byte{0x9F, 0x01, 0x00, 0xFF}
			},
		},
		{
			name: "negative_int_in_hlc_counter",
			mutate: func(op *rawOpSpec) {
				op.hlc = []byte{0x82, 0x01, 0x20}
			},
		},
		{
			name: "float64_in_wall_time",
			mutate: func(op *rawOpSpec) {
				op.wallTime = []byte{0xFB, 0x42, 0x78, 0xBC, 0xFE, 0x56, 0x80, 0x00, 0x00}
			},
		},
		{
			name: "extra_cbor_tag_on_wall_time",
			mutate: func(op *rawOpSpec) {
				op.wallTime = []byte{0xC1, 0x19, 0x03, 0xE8}
			},
		},
		{
			name: "undefined_for_causal_parent",
			mutate: func(op *rawOpSpec) {
				op.causalParent = []byte{0xF7}
			},
		},
		{
			name: "boolean_true_in_wall_time",
			mutate: func(op *rawOpSpec) {
				op.wallTime = []byte{0xF5}
			},
		},
		{
			name: "null_in_non_nullable_author",
			mutate: func(op *rawOpSpec) {
				op.author = []byte{0xF6}
			},
		},
		{
			name: "tstr_length_exceeds_remaining_bytes",
			mutate: func(op *rawOpSpec) {
				op.author = []byte{0x79, 0xFF, 0xFF, 'a'}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			op := defaultTicketCreateRawOp()
			tc.mutate(&op)
			raw := singleOpStream(op)

			// When
			_, err := bundle.Decode(raw)

			// Then
			if !errors.Is(err, bundle.ErrInvalidBundle) {
				t.Fatalf("Decode error = %v, want ErrInvalidBundle", err)
			}
		})
	}
}

func TestCodec_SafeUintWidthBoundaries_RoundTrip(t *testing.T) {
	t.Parallel()

	// Given: exercise every CBOR preferred-shortest-width boundary (0, 23, 24, 255, 256, 65535, 65536, 2^32-1, 2^32, 2^53-1).
	boundaries := []uint64{
		0, 23, 24, 255, 256, 65535, 65536,
		0xFFFFFFFF, 0x100000000, crdt.MaxSafeUint,
	}
	ops := make([]crdt.Operation, 0, len(boundaries))
	for i, val := range boundaries {
		ops = append(ops, crdt.Operation{
			OpID:       "op-w-" + string(rune('a'+i)),
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: val, LogicalCounter: val},
			WallTimeMS: val,
			Author:     "alice",
			TicketID:   "PRJ-000001",
			OpType:     crdt.OpTicketCreate,
			Payload: crdt.Payload{
				Title:    "Boundary",
				Priority: crdt.PriorityP2,
				State:    crdt.StateOpen,
			},
		})
	}
	want := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: ops}

	// When
	raw, err := bundle.Encode(want)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	got, err := bundle.Decode(raw)
	// Then
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("round-trip mismatch (-want +got):\n%s", diff)
	}
}

func TestDecode_TruncationTrailingAndOrdering(t *testing.T) {
	t.Parallel()

	t.Run("every_strict_prefix_of_full_bundle_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		raw, err := bundle.Encode(allOpTypesBundle())
		if err != nil {
			t.Fatalf("Encode setup: %v", err)
		}

		// When / Then
		for cut := range len(raw) {
			if _, decErr := bundle.Decode(raw[:cut]); !errors.Is(decErr, bundle.ErrInvalidBundle) {
				t.Fatalf("Decode(raw[:%d/%d]) error = %v, want ErrInvalidBundle", cut, len(raw), decErr)
			}
		}
	})

	t.Run("trailing_byte_after_empty_bundle_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		raw := append(v1HeaderBytes("PRJ", 0), 0x00)

		// When
		_, err := bundle.Decode(raw)

		// Then
		if !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode error = %v, want ErrInvalidBundle", err)
		}
	})

	t.Run("trailing_byte_after_operations_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		raw := append(singleOpStream(defaultTicketCreateRawOp()), 0x00)

		// When
		_, err := bundle.Decode(raw)

		// Then
		if !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode error = %v, want ErrInvalidBundle", err)
		}
	})

	t.Run("truncated_cleanly_between_operations_rejected", func(t *testing.T) {
		t.Parallel()
		// Given: header claims 2 operations, stream contains only 1.
		raw := append(v1HeaderBytes("PRJ", 2), defaultTicketCreateRawOp().bytes()...)

		// When
		_, err := bundle.Decode(raw)

		// Then
		if !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode error = %v, want ErrInvalidBundle", err)
		}
	})

	t.Run("out_of_order_stamps_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		opHigh := defaultTicketCreateRawOp()
		opHigh.opID = encodeRawCBORTstr("op-high")
		opHigh.hlc = []byte{0x82, 0x19, 0x07, 0xD0, 0x00} // [2000, 0]

		opLow := defaultTicketCreateRawOp()
		opLow.opID = encodeRawCBORTstr("op-low")
		opLow.hlc = []byte{0x82, 0x19, 0x03, 0xE8, 0x00} // [1000, 0]

		raw := append(v1HeaderBytes("PRJ", 2), opHigh.bytes()...)
		raw = append(raw, opLow.bytes()...)

		// When
		_, err := bundle.Decode(raw)

		// Then
		if !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode error = %v, want ErrInvalidBundle", err)
		}
	})

	t.Run("equal_stamps_rejected", func(t *testing.T) {
		t.Parallel()
		// Given
		op := defaultTicketCreateRawOp()
		raw := append(v1HeaderBytes("PRJ", 2), op.bytes()...)
		raw = append(raw, op.bytes()...)

		// When
		_, err := bundle.Decode(raw)

		// Then
		if !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode error = %v, want ErrInvalidBundle", err)
		}
	})
}

func TestDecode_OperationEnvelopeKey6AndPayloads(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		build func() rawOpSpec
	}{
		{
			name: "op_map_length_7_rejected",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.mapLen = 0xA7
				return op
			},
		},
		{
			name: "op_map_length_10_rejected",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.mapLen = 0xAA
				return op
			},
		},
		{
			name: "hlc_array_wrong_length_1",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.hlc = []byte{0x81, 0x01}
				return op
			},
		},
		{
			name: "ticket_create_missing_key_6",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.omitKey6 = true
				return op
			},
		},
		{
			name: "ticket_create_key_6_nonempty_endpoints_array",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.key6 = append(append([]byte{0x82}, encodeRawCBORTstr("PRJ-000001")...), encodeRawCBORTstr("PRJ-000002")...)
				return op
			},
		},
		{
			name: "ticket_create_key_6_empty_endpoints_array",
			build: func() rawOpSpec {
				// Regression for key6IsArray: ["", ""] must not be accepted as a tstr target.
				op := defaultTicketCreateRawOp()
				op.key6 = []byte{0x82, 0x60, 0x60}
				return op
			},
		},
		{
			name: "ticket_create_non_null_causal_parent",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				return op
			},
		},
		{
			name: "field_update_null_causal_parent",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.opType = []byte{0x01}
				op.payload = append([]byte{0xA2, 0x00, 0x00, 0x01}, encodeRawCBORTstr("New")...)
				return op
			},
		},
		{
			name: "field_update_missing_key_6",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.omitKey6 = true
				op.opType = []byte{0x01}
				op.payload = append([]byte{0xA2, 0x00, 0x00, 0x01}, encodeRawCBORTstr("New")...)
				return op
			},
		},
		{
			name: "field_update_key_6_empty_endpoints_array",
			build: func() rawOpSpec {
				// Regression for key6IsArray: ["", ""] must not be accepted for ticket-scoped op.
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.key6 = []byte{0x82, 0x60, 0x60}
				op.opType = []byte{0x01}
				op.payload = append([]byte{0xA2, 0x00, 0x00, 0x01}, encodeRawCBORTstr("New")...)
				return op
			},
		},
		{
			name: "blocking_set_missing_key_6",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.omitKey6 = true
				op.opType = []byte{0x06}
				op.payload = []byte{0xA1, 0x00, 0x01}
				return op
			},
		},
		{
			name: "blocking_set_key_6_tstr",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.opType = []byte{0x06}
				op.payload = []byte{0xA1, 0x00, 0x01}
				return op
			},
		},
		{
			name: "blocking_set_key_6_empty_tstr",
			build: func() rawOpSpec {
				// Regression for key6IsArray: "" must not be accepted as a 2-element endpoints array.
				op := defaultTicketCreateRawOp()
				op.key6 = []byte{0x60}
				op.opType = []byte{0x06}
				op.payload = []byte{0xA1, 0x00, 0x01}
				return op
			},
		},
		{
			name: "related_set_key_6_empty_tstr",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.key6 = []byte{0x60}
				op.opType = []byte{0x07}
				op.payload = []byte{0xA1, 0x00, 0x01}
				return op
			},
		},
		{
			name: "blocking_set_key_6_one_element_array",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.key6 = append([]byte{0x81}, encodeRawCBORTstr("PRJ-000001")...)
				op.opType = []byte{0x06}
				op.payload = []byte{0xA1, 0x00, 0x01}
				return op
			},
		},
		{
			name: "branch_dismiss_with_key_6_present",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x09}
				op.payload = []byte{0xA0}
				return op
			},
		},
		{
			name: "branch_dismiss_with_null_causal_parent",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.omitKey6 = true
				op.opType = []byte{0x09}
				op.payload = []byte{0xA0}
				return op
			},
		},
		{
			name: "ticket_create_payload_state_closed_code_2",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.payload = append(
					append([]byte{0xA6, 0x00}, encodeRawCBORTstr("Title")...),
					0x01, 0x60, 0x02, 0x60, 0x03, 0x02, 0x04, 0x02, 0x05, 0xF6,
				)
				return op
			},
		},
		{
			name: "ticket_create_payload_wrong_map_len",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.payload = append(
					append([]byte{0xA5, 0x00}, encodeRawCBORTstr("Title")...),
					0x01, 0x60, 0x02, 0x60, 0x03, 0x02, 0x04, 0x00,
				)
				return op
			},
		},
		{
			name: "field_update_title_null_value",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x01}
				op.payload = []byte{0xA2, 0x00, 0x00, 0x01, 0xF6}
				return op
			},
		},
		{
			name: "field_update_priority_tstr_value",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x01}
				op.payload = append([]byte{0xA2, 0x00, 0x03, 0x01}, encodeRawCBORTstr("P1")...)
				return op
			},
		},
		{
			name: "field_update_parent_uint_value",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x01}
				op.payload = []byte{0xA2, 0x00, 0x04, 0x01, 0x00}
				return op
			},
		},
		{
			name: "state_set_payload_boolean_true",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x02}
				op.payload = []byte{0xA1, 0x00, 0xF5}
				return op
			},
		},
		{
			name: "ticket_delete_empty_observed_leaf_ops",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x03}
				op.payload = []byte{0xA1, 0x00, 0x80}
				return op
			},
		},
		{
			name: "ticket_delete_observed_leaf_ops_not_array",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x03}
				op.payload = append([]byte{0xA1, 0x00}, encodeRawCBORTstr("op-0")...)
				return op
			},
		},
		{
			name: "label_set_missing_value_key",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x04}
				op.payload = append([]byte{0xA1, 0x00}, encodeRawCBORTstr("env")...)
				return op
			},
		},
		{
			name: "label_remove_extra_key",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x05}
				op.payload = append(append([]byte{0xA2, 0x00}, encodeRawCBORTstr("env")...), 0x01, 0x60)
				return op
			},
		},
		{
			name: "comment_add_observed_slot_ops_not_array",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x08}
				var p []byte
				p = append(p, 0xA3, 0x00)
				p = append(p, encodeRawCBORTstr("PRJ-000001-c000001")...)
				p = append(p, 0x01)
				p = append(p, encodeRawCBORTstr("hi")...)
				p = append(p, 0x02, 0xF6)
				op.payload = p
				return op
			},
		},
		{
			name: "branch_dismiss_non_empty_payload",
			build: func() rawOpSpec {
				op := defaultTicketCreateRawOp()
				op.omitKey6 = true
				op.causalParent = encodeRawCBORTstr("op-0")
				op.opType = []byte{0x09}
				op.payload = []byte{0xA1, 0x00, 0x00}
				return op
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given
			raw := singleOpStream(tc.build())

			// When
			_, err := bundle.Decode(raw)

			// Then
			if !errors.Is(err, bundle.ErrInvalidBundle) {
				t.Fatalf("Decode error = %v, want ErrInvalidBundle", err)
			}
		})
	}
}

func TestCodec_EnumCodes_BothDirections(t *testing.T) {
	t.Parallel()

	t.Run("op_type_0_to_9_round_trip_and_code_10_rejected", func(t *testing.T) {
		t.Parallel()
		// Given: one operation per op_type code 0..9 in wire order.
		wantTypes := []struct {
			code byte
			op   crdt.Operation
		}{
			{0, crdt.Operation{OpID: "o0", ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 1}, WallTimeMS: 1, Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "T", Priority: crdt.PriorityP2, State: crdt.StateOpen}}},
			{1, crdt.Operation{OpID: "o1", CausalParent: new("o0"), ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 2}, WallTimeMS: 2, Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate, Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("T2")}}},
			{2, crdt.Operation{OpID: "o2", CausalParent: new("o0"), ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 3}, WallTimeMS: 3, Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateOpen}}},
			{3, crdt.Operation{OpID: "o3", CausalParent: new("o0"), ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 4}, WallTimeMS: 4, Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpTicketDelete, Payload: crdt.Payload{ObservedLeafOps: []string{"o0"}}}},
			{4, crdt.Operation{OpID: "o4", CausalParent: new("o0"), ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 5}, WallTimeMS: 5, Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpLabelSet, Payload: crdt.Payload{LabelKey: "k", LabelValue: "v"}}},
			{5, crdt.Operation{OpID: "o5", CausalParent: new("o4"), ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 6}, WallTimeMS: 6, Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpLabelRemove, Payload: crdt.Payload{LabelKey: "k"}}},
			{6, crdt.Operation{OpID: "o6", ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 7}, WallTimeMS: 7, Author: "a", Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpBlockingSet, Payload: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB}}},
			{7, crdt.Operation{OpID: "o7", ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 8}, WallTimeMS: 8, Author: "a", Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpRelatedSet, Payload: crdt.Payload{RelatedState: crdt.RelatedPresent}}},
			{8, crdt.Operation{OpID: "o8", CausalParent: new("o0"), ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 9}, WallTimeMS: 9, Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpCommentAdd, Payload: crdt.Payload{CommentID: "PRJ-000001-c000001", CommentBody: "hi", ObservedSlotOps: []string{}}}},
			{9, crdt.Operation{OpID: "o9", CausalParent: new("o1"), ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 10}, WallTimeMS: 10, Author: "a", OpType: crdt.OpBranchDismiss}},
		}

		// When / Then: each op_type encodes its exact code marker (07 <code> 08) and decodes back.
		for _, item := range wantTypes {
			b := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{item.op}}
			raw, err := bundle.Encode(b)
			if err != nil {
				t.Fatalf("Encode(%s): %v", item.op.OpType, err)
			}
			marker := []byte{0x07, item.code, 0x08}
			if !bytes.Contains(raw, marker) {
				t.Fatalf("encoded %s missing op_type wire marker %x", item.op.OpType, marker)
			}
			got, err := bundle.Decode(raw)
			if err != nil {
				t.Fatalf("Decode(%s): %v", item.op.OpType, err)
			}
			if diff := cmp.Diff(b, got); diff != "" {
				t.Fatalf("round-trip %s mismatch (-want +got):\n%s", item.op.OpType, diff)
			}
		}

		// Out-of-range decode code 10 rejected.
		badOp := defaultTicketCreateRawOp()
		badOp.opType = []byte{0x0A}
		if _, err := bundle.Decode(singleOpStream(badOp)); !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode(op_type=10) error = %v, want ErrInvalidBundle", err)
		}
		// Unknown logical op_type rejected on encode.
		if raw, err := bundle.Encode(crdt.Bundle{
			Version:    1,
			Prefix:     "PRJ",
			Operations: []crdt.Operation{{OpID: "o", ReplicaID: "r", Author: "a", OpType: "bogus"}},
		}); err == nil || raw != nil {
			t.Fatalf("Encode(unknown op_type) = (%v, %v), want (nil, error)", raw, err)
		}
	})

	t.Run("priority_0_to_4_in_create_and_field_update_and_code_5_rejected", func(t *testing.T) {
		t.Parallel()
		priorities := []struct {
			code byte
			val  crdt.Priority
		}{
			{0, crdt.PriorityP0},
			{1, crdt.PriorityP1},
			{2, crdt.PriorityP2},
			{3, crdt.PriorityP3},
			{4, crdt.PriorityP4},
		}
		for _, p := range priorities {
			// ticket_create
			bCreate := crdt.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []crdt.Operation{{
					OpID: "oc", ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 1}, WallTimeMS: 1, Author: "a",
					TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate,
					Payload: crdt.Payload{Title: "T", Priority: p.val, State: crdt.StateOpen},
				}},
			}
			rawC, err := bundle.Encode(bCreate)
			if err != nil {
				t.Fatalf("Encode create(%s): %v", p.val, err)
			}
			if !bytes.Contains(rawC, []byte{0x03, p.code, 0x04, 0x00}) {
				t.Fatalf("create(%s) wire bytes missing priority code %d", p.val, p.code)
			}
			gotC, err := bundle.Decode(rawC)
			if err != nil || gotC.Operations[0].Payload.Priority != p.val {
				t.Fatalf("Decode create(%s) = (%v, %v)", p.val, gotC, err)
			}

			// field_update(priority)
			bUpd := crdt.Bundle{
				Version: 1,
				Prefix:  "PRJ",
				Operations: []crdt.Operation{{
					OpID: "ou", CausalParent: new("oc"), ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 2}, WallTimeMS: 2, Author: "a",
					TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate,
					Payload: crdt.Payload{Field: crdt.FieldPriority, FieldValue: new(string(p.val))},
				}},
			}
			rawU, err := bundle.Encode(bUpd)
			if err != nil {
				t.Fatalf("Encode update(%s): %v", p.val, err)
			}
			if !bytes.HasSuffix(rawU, []byte{0xA2, 0x00, 0x03, 0x01, p.code}) {
				t.Fatalf("update(%s) payload suffix mismatch: %x", p.val, rawU[len(rawU)-5:])
			}
			gotU, err := bundle.Decode(rawU)
			if err != nil || gotU.Operations[0].Payload.FieldValue == nil || *gotU.Operations[0].Payload.FieldValue != string(p.val) {
				t.Fatalf("Decode update(%s) = (%v, %v)", p.val, gotU, err)
			}
		}

		// Out-of-range priority code 5 rejected in both ticket_create and field_update.
		badCreate := defaultTicketCreateRawOp()
		badCreate.payload = append(append([]byte{0xA6, 0x00}, encodeRawCBORTstr("T")...), 0x01, 0x60, 0x02, 0x60, 0x03, 0x05, 0x04, 0x00, 0x05, 0xF6)
		if _, err := bundle.Decode(singleOpStream(badCreate)); !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode create(priority=5) error = %v, want ErrInvalidBundle", err)
		}
		badUpd := defaultTicketCreateRawOp()
		badUpd.causalParent = encodeRawCBORTstr("o0")
		badUpd.opType = []byte{0x01}
		badUpd.payload = []byte{0xA2, 0x00, 0x03, 0x01, 0x05}
		if _, err := bundle.Decode(singleOpStream(badUpd)); !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode field_update(priority=5) error = %v, want ErrInvalidBundle", err)
		}
		// Invalid logical priority rejected on encode.
		if raw, err := bundle.Encode(crdt.Bundle{
			Version: 1, Prefix: "PRJ",
			Operations: []crdt.Operation{{
				OpID: "oc", ReplicaID: "r", Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "T", Priority: "P5", State: crdt.StateOpen},
			}},
		}); err == nil || raw != nil {
			t.Fatalf("Encode create(P5) = (%v, %v), want (nil, error)", raw, err)
		}
	})

	t.Run("state_0_to_2_and_out_of_range_rejected", func(t *testing.T) {
		t.Parallel()
		states := []struct {
			code byte
			val  crdt.State
		}{
			{0, crdt.StateOpen},
			{1, crdt.StateDeferred},
			{2, crdt.StateClosed},
		}
		for _, st := range states {
			b := crdt.Bundle{
				Version: 1, Prefix: "PRJ",
				Operations: []crdt.Operation{{
					OpID: "os", CausalParent: new("oc"), ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 2}, WallTimeMS: 2, Author: "a",
					TicketID: "PRJ-000001", OpType: crdt.OpStateSet,
					Payload: crdt.Payload{State: st.val},
				}},
			}
			raw, err := bundle.Encode(b)
			if err != nil {
				t.Fatalf("Encode state_set(%s): %v", st.val, err)
			}
			if !bytes.HasSuffix(raw, []byte{0xA1, 0x00, st.code}) {
				t.Fatalf("state_set(%s) payload suffix mismatch", st.val)
			}
			got, err := bundle.Decode(raw)
			if err != nil || got.Operations[0].Payload.State != st.val {
				t.Fatalf("Decode state_set(%s) = (%v, %v)", st.val, got, err)
			}
		}

		// Out-of-range state code 3 rejected on decode.
		bad := defaultTicketCreateRawOp()
		bad.causalParent = encodeRawCBORTstr("o0")
		bad.opType = []byte{0x02}
		bad.payload = []byte{0xA1, 0x00, 0x03}
		if _, err := bundle.Decode(singleOpStream(bad)); !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode state_set(3) error = %v, want ErrInvalidBundle", err)
		}
		// Invalid state rejected on encode (both closed on create and bogus on state_set).
		if raw, err := bundle.Encode(crdt.Bundle{
			Version: 1, Prefix: "PRJ",
			Operations: []crdt.Operation{{
				OpID: "oc", ReplicaID: "r", Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "T", Priority: crdt.PriorityP2, State: crdt.StateClosed},
			}},
		}); err == nil || raw != nil {
			t.Fatalf("Encode create(closed) = (%v, %v), want (nil, error)", raw, err)
		}
		if raw, err := bundle.Encode(crdt.Bundle{
			Version: 1, Prefix: "PRJ",
			Operations: []crdt.Operation{{
				OpID: "os", CausalParent: new("oc"), ReplicaID: "r", Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpStateSet,
				Payload: crdt.Payload{State: "archived"},
			}},
		}); err == nil || raw != nil {
			t.Fatalf("Encode state_set(archived) = (%v, %v), want (nil, error)", raw, err)
		}
	})

	t.Run("field_0_to_4_and_code_5_rejected", func(t *testing.T) {
		t.Parallel()
		fields := []struct {
			code  byte
			field crdt.FieldName
			value *string
		}{
			{0, crdt.FieldTitle, new("Title")},
			{1, crdt.FieldDescription, new("Desc")},
			{2, crdt.FieldAcceptanceCriteria, new("AC")},
			{3, crdt.FieldPriority, new("P1")},
			{4, crdt.FieldParent, new("PRJ-000002")},
			{4, crdt.FieldParent, nil},
		}
		for _, f := range fields {
			b := crdt.Bundle{
				Version: 1, Prefix: "PRJ",
				Operations: []crdt.Operation{{
					OpID: "of", CausalParent: new("oc"), ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 2}, WallTimeMS: 2, Author: "a",
					TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate,
					Payload: crdt.Payload{Field: f.field, FieldValue: f.value},
				}},
			}
			raw, err := bundle.Encode(b)
			if err != nil {
				t.Fatalf("Encode field_update(%s): %v", f.field, err)
			}
			if !bytes.Contains(raw, []byte{0x08, 0xA2, 0x00, f.code, 0x01}) {
				t.Fatalf("field_update(%s) missing field code %d", f.field, f.code)
			}
			got, err := bundle.Decode(raw)
			if err != nil {
				t.Fatalf("Decode field_update(%s): %v", f.field, err)
			}
			if diff := cmp.Diff(b, got); diff != "" {
				t.Fatalf("field_update(%s) round-trip mismatch (-want +got):\n%s", f.field, diff)
			}
		}

		bad := defaultTicketCreateRawOp()
		bad.causalParent = encodeRawCBORTstr("o0")
		bad.opType = []byte{0x01}
		bad.payload = append([]byte{0xA2, 0x00, 0x05, 0x01}, encodeRawCBORTstr("x")...)
		if _, err := bundle.Decode(singleOpStream(bad)); !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode field_update(field=5) error = %v, want ErrInvalidBundle", err)
		}
		if raw, err := bundle.Encode(crdt.Bundle{
			Version: 1, Prefix: "PRJ",
			Operations: []crdt.Operation{{
				OpID: "of", CausalParent: new("oc"), ReplicaID: "r", Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate,
				Payload: crdt.Payload{Field: "unknown", FieldValue: new("x")},
			}},
		}); err == nil || raw != nil {
			t.Fatalf("Encode field_update(unknown) = (%v, %v), want (nil, error)", raw, err)
		}
	})

	t.Run("blocking_direction_0_to_2_and_code_3_rejected", func(t *testing.T) {
		t.Parallel()
		dirs := []struct {
			code byte
			dir  crdt.BlockingDirection
		}{
			{0, crdt.BlockingNone},
			{1, crdt.BlockingABlockedByB},
			{2, crdt.BlockingBBlockedByA},
		}
		for _, d := range dirs {
			b := crdt.Bundle{
				Version: 1, Prefix: "PRJ",
				Operations: []crdt.Operation{{
					OpID: "ob", ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 2}, WallTimeMS: 2, Author: "a",
					Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpBlockingSet,
					Payload: crdt.Payload{BlockingDirection: d.dir},
				}},
			}
			raw, err := bundle.Encode(b)
			if err != nil {
				t.Fatalf("Encode blocking_set(%s): %v", d.dir, err)
			}
			if !bytes.HasSuffix(raw, []byte{0xA1, 0x00, d.code}) {
				t.Fatalf("blocking_set(%s) payload suffix mismatch", d.dir)
			}
			got, err := bundle.Decode(raw)
			if err != nil || got.Operations[0].Payload.BlockingDirection != d.dir {
				t.Fatalf("Decode blocking_set(%s) = (%v, %v)", d.dir, got, err)
			}
		}

		bad := defaultTicketCreateRawOp()
		bad.key6 = append(append([]byte{0x82}, encodeRawCBORTstr("PRJ-000001")...), encodeRawCBORTstr("PRJ-000002")...)
		bad.opType = []byte{0x06}
		bad.payload = []byte{0xA1, 0x00, 0x03}
		if _, err := bundle.Decode(singleOpStream(bad)); !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode blocking_set(3) error = %v, want ErrInvalidBundle", err)
		}
		if raw, err := bundle.Encode(crdt.Bundle{
			Version: 1, Prefix: "PRJ",
			Operations: []crdt.Operation{{
				OpID: "ob", ReplicaID: "r", Author: "a", Endpoints: [2]string{"PRJ-000001", "PRJ-000002"},
				OpType: crdt.OpBlockingSet, Payload: crdt.Payload{BlockingDirection: "bogus"},
			}},
		}); err == nil || raw != nil {
			t.Fatalf("Encode blocking_set(bogus) = (%v, %v), want (nil, error)", raw, err)
		}
	})

	t.Run("related_state_0_to_1_and_code_2_rejected", func(t *testing.T) {
		t.Parallel()
		states := []struct {
			code byte
			st   crdt.RelatedState
		}{
			{0, crdt.RelatedAbsent},
			{1, crdt.RelatedPresent},
		}
		for _, rs := range states {
			b := crdt.Bundle{
				Version: 1, Prefix: "PRJ",
				Operations: []crdt.Operation{{
					OpID: "or", ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 2}, WallTimeMS: 2, Author: "a",
					Endpoints: [2]string{"PRJ-000001", "PRJ-000002"}, OpType: crdt.OpRelatedSet,
					Payload: crdt.Payload{RelatedState: rs.st},
				}},
			}
			raw, err := bundle.Encode(b)
			if err != nil {
				t.Fatalf("Encode related_set(%s): %v", rs.st, err)
			}
			if !bytes.HasSuffix(raw, []byte{0xA1, 0x00, rs.code}) {
				t.Fatalf("related_set(%s) payload suffix mismatch", rs.st)
			}
			got, err := bundle.Decode(raw)
			if err != nil || got.Operations[0].Payload.RelatedState != rs.st {
				t.Fatalf("Decode related_set(%s) = (%v, %v)", rs.st, got, err)
			}
		}

		bad := defaultTicketCreateRawOp()
		bad.key6 = append(append([]byte{0x82}, encodeRawCBORTstr("PRJ-000001")...), encodeRawCBORTstr("PRJ-000002")...)
		bad.opType = []byte{0x07}
		bad.payload = []byte{0xA1, 0x00, 0x02}
		if _, err := bundle.Decode(singleOpStream(bad)); !errors.Is(err, bundle.ErrInvalidBundle) {
			t.Fatalf("Decode related_set(2) error = %v, want ErrInvalidBundle", err)
		}
		if raw, err := bundle.Encode(crdt.Bundle{
			Version: 1, Prefix: "PRJ",
			Operations: []crdt.Operation{{
				OpID: "or", ReplicaID: "r", Author: "a", Endpoints: [2]string{"PRJ-000001", "PRJ-000002"},
				OpType: crdt.OpRelatedSet, Payload: crdt.Payload{RelatedState: "bogus"},
			}},
		}); err == nil || raw != nil {
			t.Fatalf("Encode related_set(bogus) = (%v, %v), want (nil, error)", raw, err)
		}
	})
}

func TestEncode_WireValidationAndStampDeduplication(t *testing.T) {
	t.Parallel()

	t.Run("same_op_id_with_different_stamps_round_trips_at_wire_layer", func(t *testing.T) {
		t.Parallel()
		// Given: NPB1-OP-003 / NPB1-CONF-001 / NPB1-CONF-003 require wire encode/decode
		// to accept distinct operations with the same op_id when their 4-tuple stamps differ.
		b := crdt.Bundle{
			Version: 1,
			Prefix:  "PRJ",
			Operations: []crdt.Operation{
				{
					OpID: "shared-id", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 100}, WallTimeMS: 100,
					Author: "alice", TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate,
					Payload: crdt.Payload{Title: "One", Priority: crdt.PriorityP2, State: crdt.StateOpen},
				},
				{
					OpID: "shared-id", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 200}, WallTimeMS: 200,
					Author: "bob", TicketID: "PRJ-000002", OpType: crdt.OpTicketCreate,
					Payload: crdt.Payload{Title: "Two", Priority: crdt.PriorityP1, State: crdt.StateOpen},
				},
			},
		}

		// When
		raw1, err := bundle.Encode(b)
		if err != nil {
			t.Fatalf("Encode failed: %v", err)
		}
		decoded, err := bundle.Decode(raw1)
		if err != nil {
			t.Fatalf("Decode failed: %v", err)
		}
		raw2, err := bundle.Encode(decoded)
		if err != nil {
			t.Fatalf("re-Encode failed: %v", err)
		}

		// Then
		if diff := cmp.Diff(b, decoded); diff != "" {
			t.Fatalf("decoded mismatch (-want +got):\n%s", diff)
		}
		if !bytes.Equal(raw1, raw2) {
			t.Fatalf("re-encoded bytes differ")
		}
	})

	t.Run("deduplicates_identical_ops_and_sorts_ascending", func(t *testing.T) {
		t.Parallel()
		// Given
		opEarly := crdt.Operation{
			OpID: "op-1", ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 100}, WallTimeMS: 100, Author: "a",
			TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "One", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}
		opLate := crdt.Operation{
			OpID: "op-2", ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 200}, WallTimeMS: 200, Author: "a",
			TicketID: "PRJ-000002", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Two", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}
		b := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{opLate, opEarly, opLate}}

		// When
		raw, err := bundle.Encode(b)
		if err != nil {
			t.Fatalf("Encode failed: %v", err)
		}
		got, err := bundle.Decode(raw)
		if err != nil {
			t.Fatalf("Decode failed: %v", err)
		}

		// Then
		want := crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{opEarly, opLate}}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("decoded mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("rejects_invalid_inputs_with_nil_bytes", func(t *testing.T) {
		t.Parallel()
		baseOp := crdt.Operation{
			OpID: "op-1", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 100}, WallTimeMS: 100, Author: "alice",
			TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "One", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		}
		cases := []struct {
			name string
			b    crdt.Bundle
		}{
			{name: "version_2", b: crdt.Bundle{Version: 2, Prefix: "PRJ"}},
			{name: "prefix_non_assignable", b: crdt.Bundle{Version: 1, Prefix: "PR\x00"}},
			{name: "op_id_non_assignable", b: crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{func() crdt.Operation { o := baseOp; o.OpID = "bad\x00"; return o }()}}},
			{name: "hlc_physical_over_max_safe", b: crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{func() crdt.Operation { o := baseOp; o.HLC.PhysicalMS = crdt.MaxSafeUint + 1; return o }()}}},
			{name: "hlc_counter_over_max_safe", b: crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{func() crdt.Operation { o := baseOp; o.HLC.LogicalCounter = crdt.MaxSafeUint + 1; return o }()}}},
			{name: "wall_time_over_max_safe", b: crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{func() crdt.Operation { o := baseOp; o.WallTimeMS = crdt.MaxSafeUint + 1; return o }()}}},
			{name: "ticket_create_non_null_parent", b: crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{func() crdt.Operation { o := baseOp; o.CausalParent = new("x"); return o }()}}},
			{name: "state_set_null_parent", b: crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{{OpID: "s", ReplicaID: "r", Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpStateSet, Payload: crdt.Payload{State: crdt.StateOpen}}}}},
			{name: "ticket_delete_empty_observed_leaf_ops", b: crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{{OpID: "d", CausalParent: new("p"), ReplicaID: "r", Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpTicketDelete}}}},
			{name: "field_update_nil_title", b: crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{{OpID: "f", CausalParent: new("p"), ReplicaID: "r", Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate, Payload: crdt.Payload{Field: crdt.FieldTitle}}}}},
			{name: "field_update_nil_priority", b: crdt.Bundle{Version: 1, Prefix: "PRJ", Operations: []crdt.Operation{{OpID: "f", CausalParent: new("p"), ReplicaID: "r", Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpFieldUpdate, Payload: crdt.Payload{Field: crdt.FieldPriority}}}}},
			{name: "distinct_ops_identical_4tuple_stamp", b: crdt.Bundle{
				Version: 1, Prefix: "PRJ",
				Operations: []crdt.Operation{
					baseOp,
					func() crdt.Operation { o := baseOp; o.Author = "bob"; return o }(),
				},
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				// When
				raw, err := bundle.Encode(tc.b)
				// Then
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if raw != nil {
					t.Fatalf("expected nil bytes on error, got %d bytes", len(raw))
				}
			})
		}
	})
}

func mustEncodeSeed(f *testing.F, b crdt.Bundle) []byte {
	f.Helper()
	raw, err := bundle.Encode(b)
	if err != nil {
		f.Fatalf("FuzzDecode seed Encode failed: %v", err)
	}
	return raw
}

func FuzzDecode(f *testing.F) {
	// Valid empty bundle.
	f.Add(mustEncodeSeed(f, crdt.Bundle{Version: 1, Prefix: "PRJ"}))
	// Valid multi-op bundle exercising all 10 op_types and all 5 field_update fields.
	f.Add(mustEncodeSeed(f, allOpTypesBundle()))
	// Boundary uint widths (0, 23, 24, 255, 256, 65535, 65536, 2^32-1, 2^32, MaxSafeUint).
	boundaryVals := []uint64{
		0, 23, 24, 255, 256, 65535, 65536,
		0xFFFFFFFF, 0x100000000, crdt.MaxSafeUint,
	}
	boundaryOps := make([]crdt.Operation, 0, len(boundaryVals))
	for i, val := range boundaryVals {
		boundaryOps = append(boundaryOps, crdt.Operation{
			OpID: "b-" + string(rune('a'+i)), ReplicaID: "r",
			HLC:        crdt.HLC{PhysicalMS: val, LogicalCounter: val},
			WallTimeMS: val, Author: "a", TicketID: "A-000000",
			OpType:  crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Boundary", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		})
	}
	f.Add(mustEncodeSeed(f, crdt.Bundle{Version: 1, Prefix: "A", Operations: boundaryOps}))
	// Wire-valid bundle with same op_id and distinct 4-tuple stamps.
	f.Add(mustEncodeSeed(f, crdt.Bundle{
		Version: 1, Prefix: "PRJ",
		Operations: []crdt.Operation{
			{OpID: "same", ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 1}, WallTimeMS: 1, Author: "a", TicketID: "PRJ-000001", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "A", Priority: crdt.PriorityP0, State: crdt.StateOpen}},
			{OpID: "same", ReplicaID: "r", HLC: crdt.HLC{PhysicalMS: 2}, WallTimeMS: 2, Author: "b", TicketID: "PRJ-000002", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: "B", Priority: crdt.PriorityP1, State: crdt.StateDeferred}},
		},
	}))
	// Invalid and unsupported-version seeds.
	f.Add([]byte{})
	f.Add([]byte{0xD9, 0xD9, 0xF7, 0xA2, 0x00, 0x44, 'N', 'P', 'B', 0x00, 0x01, 0x02, 0xDE, 0xAD})
	f.Add([]byte{0xD9, 0xD9, 0xF7, 0xA4, 0x00, 0x44, 'N', 'P', 'B', 0x00, 0x01, 0x18, 0x01})
	badEmptyKey6 := defaultTicketCreateRawOp()
	badEmptyKey6.key6 = []byte{0x82, 0x60, 0x60}
	f.Add(singleOpStream(badEmptyKey6))
	badRelKey6 := defaultTicketCreateRawOp()
	badRelKey6.key6 = []byte{0x60}
	badRelKey6.opType = []byte{0x06}
	badRelKey6.payload = []byte{0xA1, 0x00, 0x01}
	f.Add(singleOpStream(badRelKey6))

	f.Fuzz(func(t *testing.T, data []byte) {
		decoded, err := bundle.Decode(data)
		if err != nil {
			if !errors.Is(err, bundle.ErrInvalidBundle) && !errors.Is(err, bundle.ErrUnsupportedVersion) {
				t.Fatalf("Decode returned unclassified error %v", err)
			}
			return
		}
		reencoded, encErr := bundle.Encode(decoded)
		if encErr != nil {
			t.Fatalf("Encode(Decode(data)) failed: %v", encErr)
		}
		if !bytes.Equal(data, reencoded) {
			t.Fatalf("re-encoded bytes differ from accepted input:\n got: %x\nwant: %x", reencoded, data)
		}
	})
}
