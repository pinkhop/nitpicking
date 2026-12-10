package bbolt

import (
	"bytes"
	"crypto/sha256"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestEncodeOperationStampKey_OrdersBy4TupleAndRejectsNegativeHLC(t *testing.T) {
	t.Parallel()

	t.Run("orders strictly by physical_ms, logical_counter, replica_id, op_id", func(t *testing.T) {
		t.Parallel()

		// Given: operations with edge-case replica prefixes ("r1" vs "r10") and stamp tie-breakers
		ops := []nitpicking.Operation{
			{
				OpID:      "op-4",
				ReplicaID: "r1",
				HLC:       nitpicking.HLC{PhysicalMS: 200, LogicalCounter: 0},
			},
			{
				OpID:      "op-3",
				ReplicaID: "r10",
				HLC:       nitpicking.HLC{PhysicalMS: 100, LogicalCounter: 2},
			},
			{
				OpID:      "op-2",
				ReplicaID: "r1",
				HLC:       nitpicking.HLC{PhysicalMS: 100, LogicalCounter: 2},
			},
			{
				OpID:      "op-1b",
				ReplicaID: "r1",
				HLC:       nitpicking.HLC{PhysicalMS: 100, LogicalCounter: 1},
			},
			{
				OpID:      "op-1a",
				ReplicaID: "r1",
				HLC:       nitpicking.HLC{PhysicalMS: 100, LogicalCounter: 1},
			},
		}

		// When:
		keys := make([][]byte, len(ops))
		for i, op := range ops {
			k, err := encodeOperationStampKey(op.HLC, op.ReplicaID, op.OpID)
			if err != nil {
				t.Fatalf("encodeOperationStampKey(%s) failed: %v", op.OpID, err)
			}
			keys[i] = k
		}

		// Then:
		slices.SortFunc(keys, bytes.Compare)
		wantOrder := []string{"op-1a", "op-1b", "op-2", "op-3", "op-4"}
		for i, wantID := range wantOrder {
			wantKey, err := encodeOperationStampKey(
				ops[len(ops)-1-i].HLC,
				ops[len(ops)-1-i].ReplicaID,
				wantID,
			)
			if err != nil {
				t.Fatalf("encode wantKey(%s) failed: %v", wantID, err)
			}
			if !bytes.Equal(keys[i], wantKey) {
				t.Fatalf("sorted index %d mismatch: got %x, want %x (%s)", i, keys[i], wantKey, wantID)
			}
		}
	})

	t.Run("rejects negative HLC components", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			hlc  nitpicking.HLC
		}{
			{name: "negative physical_ms", hlc: nitpicking.HLC{PhysicalMS: -1, LogicalCounter: 0}},
			{name: "negative logical_counter", hlc: nitpicking.HLC{PhysicalMS: 0, LogicalCounter: -1}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// When:
				_, err := encodeOperationStampKey(tc.hlc, "r1", "op-1")

				// Then:
				if err == nil {
					t.Fatalf("expected error for %s, got nil", tc.name)
				}
			})
		}
	})
}

func TestCBORRoundTrip_MetaOperationsTicketsClaimsAndSearchDocs(t *testing.T) {
	t.Parallel()

	t.Run("storedMeta round-trips cleanly", func(t *testing.T) {
		t.Parallel()

		// Given:
		salt := bytes.Repeat([]byte{0xAB}, 32)
		in := storedMeta{
			FormatVersion: 1,
			BundleVersion: 1,
			Prefix:        "APP",
			ReplicaID:     "rep-123",
			HLCPhysicalMS: 1700000000123,
			HLCLogical:    7,
			MutationSeq:   42,
			IntegritySalt: salt,
		}

		// When:
		raw, err := encodeStoredMeta(in)
		if err != nil {
			t.Fatalf("encodeStoredMeta failed: %v", err)
		}
		got, err := decodeStoredMeta(raw)
		// Then:
		if err != nil {
			t.Fatalf("decodeStoredMeta failed: %v", err)
		}
		if diff := cmp.Diff(in, got); diff != "" {
			t.Fatalf("storedMeta mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("all 9 operation types round-trip with nil vs empty pointer fidelity", func(t *testing.T) {
		t.Parallel()

		// Given:
		now := time.Date(2026, 12, 9, 12, 0, 0, 123_000_000, time.UTC)
		parentID := "APP-00001"
		causal := "op-00"
		emptyStr := ""
		prioP0 := nitpicking.PriorityP0

		ops := []nitpicking.Operation{
			{
				OpID:      "op-01",
				ReplicaID: "rep-1",
				HLC:       nitpicking.HLC{PhysicalMS: 1000, LogicalCounter: 0},
				WallTime:  now,
				Author:    "alice",
				TicketID:  "APP-00002",
				OpType:    nitpicking.OpTicketCreate,
				Payload: nitpicking.TicketCreatePayload{
					Title:              "Title",
					Description:        "Desc",
					AcceptanceCriteria: "AC",
					Priority:           nitpicking.PriorityP1,
					State:              nitpicking.StateOpen,
					Parent:             &parentID,
				},
			},
			{
				OpID:         "op-02",
				CausalParent: &causal,
				ReplicaID:    "rep-1",
				HLC:          nitpicking.HLC{PhysicalMS: 1001, LogicalCounter: 1},
				WallTime:     now,
				Author:       "alice",
				TicketID:     "APP-00002",
				OpType:       nitpicking.OpFieldUpdate,
				Payload: nitpicking.FieldUpdatePayload{
					Field:       nitpicking.FieldDescription,
					StringValue: &emptyStr,
				},
			},
			{
				OpID:         "op-03",
				CausalParent: &causal,
				ReplicaID:    "rep-1",
				HLC:          nitpicking.HLC{PhysicalMS: 1002, LogicalCounter: 0},
				WallTime:     now,
				Author:       "alice",
				TicketID:     "APP-00002",
				OpType:       nitpicking.OpFieldUpdate,
				Payload: nitpicking.FieldUpdatePayload{
					Field:         nitpicking.FieldPriority,
					PriorityValue: &prioP0,
				},
			},
			{
				OpID:         "op-04",
				CausalParent: &causal,
				ReplicaID:    "rep-1",
				HLC:          nitpicking.HLC{PhysicalMS: 1003, LogicalCounter: 0},
				WallTime:     now,
				Author:       "alice",
				TicketID:     "APP-00002",
				OpType:       nitpicking.OpFieldUpdate,
				Payload: nitpicking.FieldUpdatePayload{
					Field:       nitpicking.FieldParent,
					ParentValue: nil,
				},
			},
			{
				OpID:         "op-05",
				CausalParent: &causal,
				ReplicaID:    "rep-1",
				HLC:          nitpicking.HLC{PhysicalMS: 1004, LogicalCounter: 0},
				WallTime:     now,
				Author:       "alice",
				TicketID:     "APP-00002",
				OpType:       nitpicking.OpStateSet,
				Payload:      nitpicking.StateSetPayload{State: nitpicking.StateClosed},
			},
			{
				OpID:         "op-06",
				CausalParent: &causal,
				ReplicaID:    "rep-1",
				HLC:          nitpicking.HLC{PhysicalMS: 1005, LogicalCounter: 0},
				WallTime:     now,
				Author:       "alice",
				TicketID:     "APP-00002",
				OpType:       nitpicking.OpTicketDelete,
				Payload:      nitpicking.TicketDeletePayload{ObservedLeafOps: []string{"op-01", "op-05"}},
			},
			{
				OpID:         "op-07",
				CausalParent: &causal,
				ReplicaID:    "rep-1",
				HLC:          nitpicking.HLC{PhysicalMS: 1006, LogicalCounter: 0},
				WallTime:     now,
				Author:       "alice",
				TicketID:     "APP-00002",
				OpType:       nitpicking.OpLabelSet,
				Payload:      nitpicking.LabelSetPayload{Key: "Area", Value: "Core"},
			},
			{
				OpID:         "op-08",
				CausalParent: &causal,
				ReplicaID:    "rep-1",
				HLC:          nitpicking.HLC{PhysicalMS: 1007, LogicalCounter: 0},
				WallTime:     now,
				Author:       "alice",
				TicketID:     "APP-00002",
				OpType:       nitpicking.OpLabelRemove,
				Payload:      nitpicking.LabelRemovePayload{Key: "Area"},
			},
			{
				OpID:         "op-09",
				CausalParent: &causal,
				ReplicaID:    "rep-1",
				HLC:          nitpicking.HLC{PhysicalMS: 1008, LogicalCounter: 0},
				WallTime:     now,
				Author:       "alice",
				TicketID:     "APP-00002",
				OpType:       nitpicking.OpRelAdd,
				Payload:      nitpicking.RelAddPayload{RelType: nitpicking.RelBlockedBy, TargetID: "APP-00001"},
			},
			{
				OpID:         "op-10",
				CausalParent: &causal,
				ReplicaID:    "rep-1",
				HLC:          nitpicking.HLC{PhysicalMS: 1009, LogicalCounter: 0},
				WallTime:     now,
				Author:       "alice",
				TicketID:     "APP-00002",
				OpType:       nitpicking.OpRelRemove,
				Payload:      nitpicking.RelRemovePayload{RelType: nitpicking.RelBlockedBy, TargetID: "APP-00001"},
			},
			{
				OpID:         "op-11",
				CausalParent: &causal,
				ReplicaID:    "rep-1",
				HLC:          nitpicking.HLC{PhysicalMS: 1010, LogicalCounter: 0},
				WallTime:     now,
				Author:       "alice",
				TicketID:     "APP-00002",
				OpType:       nitpicking.OpCommentAdd,
				Payload:      nitpicking.CommentAddPayload{CommentID: "APP-00002-c123456", Body: "Done"},
			},
		}

		// When:
		got := make([]nitpicking.Operation, 0, len(ops))
		for _, op := range ops {
			raw, err := encodeOperation(op)
			if err != nil {
				t.Fatalf("encodeOperation(%s) failed: %v", op.OpID, err)
			}
			dec, err := decodeOperation(raw)
			if err != nil {
				t.Fatalf("decodeOperation(%s) failed: %v", op.OpID, err)
			}
			got = append(got, dec)
		}

		// Then:
		if diff := cmp.Diff(ops, got); diff != "" {
			t.Fatalf("operations mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("rejects corrupted HasParent or HasParentValue without pointer value", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			so   storedOperation
		}{
			{
				name: "ticket_create HasParent without Parent",
				so: storedOperation{
					OpID:               "op-bad-1",
					ReplicaID:          "rep-1",
					Author:             "alice",
					TicketID:           "APP-00001",
					OpType:             string(nitpicking.OpTicketCreate),
					Title:              new("Title"),
					Description:        new(""),
					AcceptanceCriteria: new(""),
					Priority:           new("P2"),
					State:              new("open"),
					HasParent:          true,
					Parent:             nil,
				},
			},
			{
				name: "field_update HasParentValue without ParentValue",
				so: storedOperation{
					OpID:           "op-bad-2",
					ReplicaID:      "rep-1",
					Author:         "alice",
					TicketID:       "APP-00001",
					OpType:         string(nitpicking.OpFieldUpdate),
					Field:          new(string(nitpicking.FieldParent)),
					HasParentValue: true,
					ParentValue:    nil,
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given:
				raw, err := cborMarshal(tc.so)
				if err != nil {
					t.Fatalf("cborMarshal failed: %v", err)
				}

				// When:
				_, decErr := decodeOperation(raw)

				// Then:
				if decErr == nil {
					t.Fatalf("expected decode error for %s, got nil", tc.name)
				}
			})
		}
	})

	t.Run("MaterializedTicket, ClaimRecord, and SearchDocument round-trip cleanly", func(t *testing.T) {
		t.Parallel()

		// Given:
		now := time.Date(2026, 12, 9, 13, 0, 0, 456_000_000, time.UTC)
		parent := "APP-00001"
		mt := core.MaterializedTicket{
			ID:                 "APP-00002",
			Title:              "Migrate to bbolt",
			Description:        "Full details",
			AcceptanceCriteria: "Tests pass",
			Priority:           nitpicking.PriorityP1,
			State:              nitpicking.StateOpen,
			Author:             "Alice",
			AuthorKey:          "alice",
			Parent:             &parent,
			CreatedAt:          now,
			Labels: []core.MaterializedLabel{
				{Key: "Kind", KeyFold: "kind", Value: "Refactor", ValueNorm: "Refactor"},
			},
			BlockedBy: []string{"APP-00001"},
			RelatedTo: []string{"APP-00003"},
			Comments: []nitpicking.Comment{
				{ID: "APP-00002-c123456", Author: "Bob", Body: "LGTM", CreatedAt: now},
			},
			CanonicalCreateOpID: "op-1",
			WinningFieldOpIDs:   map[nitpicking.FieldName]string{nitpicking.FieldTitle: "op-1"},
			WinningStateOpID:    "op-1",
			SurvivingLabelOpIDs: map[string][]string{"kind": {"op-2"}},
			SurvivingBlockedOps: map[string][]string{"APP-00001": {"op-3"}},
			SurvivingRelatedOps: map[string][]string{},
			LeafOpIDs:           []string{"op-1", "op-2", "op-3"},
			MaxOwnWallTime:      now,
		}
		claim := core.ClaimRecord{
			TicketID:    "APP-00002",
			TokenSHA256: sha256.Sum256([]byte("secret-token")),
			Author:      "alice",
			ClaimedAt:   now,
		}
		doc := core.SearchDocument{
			TicketID:           mt.ID,
			Title:              mt.Title,
			Description:        mt.Description,
			AcceptanceCriteria: mt.AcceptanceCriteria,
			State:              mt.State,
			Labels:             mt.Labels,
			Comments:           mt.Comments,
		}

		// When:
		mtRaw, err := encodeTicket(mt)
		if err != nil {
			t.Fatalf("encodeTicket failed: %v", err)
		}
		gotMT, err := decodeTicket(mtRaw)
		if err != nil {
			t.Fatalf("decodeTicket failed: %v", err)
		}

		claimRaw, err := encodeClaim(claim)
		if err != nil {
			t.Fatalf("encodeClaim failed: %v", err)
		}
		gotClaim, err := decodeClaim(claimRaw)
		if err != nil {
			t.Fatalf("decodeClaim failed: %v", err)
		}

		docRaw, err := encodeSearchDoc(doc)
		if err != nil {
			t.Fatalf("encodeSearchDoc failed: %v", err)
		}
		gotDoc, err := decodeSearchDoc(docRaw)
		if err != nil {
			t.Fatalf("decodeSearchDoc failed: %v", err)
		}

		// Then:
		if diff := cmp.Diff(mt, gotMT); diff != "" {
			t.Fatalf("MaterializedTicket mismatch (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff(claim, gotClaim); diff != "" {
			t.Fatalf("ClaimRecord mismatch (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff(doc, gotDoc); diff != "" {
			t.Fatalf("SearchDocument mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestExtractWordTokensASCIIFold_TokenizationRules(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		input string
		want  []string
	}{
		{
			name:  "ascii lowercasing and underscore preserved as word rune",
			input: "Handle foo_bar and OR operator",
			want:  []string{"and", "foo_bar", "handle", "operator", "or"},
		},
		{
			name:  "punctuation boundaries yield word tokens",
			input: "Use (OAuth2), C++ edge-case!",
			want:  []string{"c", "case", "edge", "oauth2", "use"},
		},
		{
			name:  "pure punctuation yields empty slice",
			input: "--- +++ !!!",
			want:  nil,
		},
		{
			name:  "unicode letters preserved",
			input: "Café naive",
			want:  []string{"café", "naive"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When:
			got := extractWordTokensASCIIFold(tc.input)

			// Then:
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("extractWordTokensASCIIFold(%q) mismatch (-want +got):\n%s", tc.input, diff)
			}
		})
	}
}
