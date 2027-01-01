package crdt_test

import (
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestValidateAssignables_RejectsNonAssignables(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "valid_ascii_and_whitespace", input: "hello\t\n\r world", wantErr: false},
		{name: "valid_emoji", input: "ship 🚀", wantErr: false},
		{name: "nul_c0", input: "a\x00b", wantErr: true},
		{name: "del", input: "a\x7fb", wantErr: true},
		{name: "c1_control", input: "a\u0085b", wantErr: true},
		{name: "nonchar_fdd0", input: "a\ufdd0b", wantErr: true},
		{name: "nonchar_uffff", input: "a\uffffb", wantErr: true},
		{name: "invalid_utf8", input: "\xff\xfe", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// When
			err := crdt.ValidateAssignables(tc.input)
			// Then
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateAssignables(%q) err = %v, wantErr = %v", tc.input, err, tc.wantErr)
			}
		})
	}
}

func TestReduce_WinningPathAndClosedWins(t *testing.T) {
	t.Parallel()

	// Given: losing branch has a descendant with a larger stamp than winning branch,
	// and a losing branch has state_set("closed") which must still win lifecycle state.
	root := "op-create"
	titleLose := "op-title-lose"
	stateLose := "op-state-open"
	vLose := "Lose"
	vLoseChild := "LoseChild"
	vWin := "Win"

	b := crdt.Bundle{
		Version: 1,
		Prefix:  "PRJ",
		Operations: []crdt.Operation{
			{
				OpID:       "op-create",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 100, LogicalCounter: 0},
				WallTimeMS: 100,
				Author:     "alice",
				TicketID:   "PRJ-000001",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "Init", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:         "op-title-lose",
				CausalParent: &root,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 200, LogicalCounter: 0},
				WallTimeMS:   200,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &vLose},
			},
			{
				OpID:         "op-title-win",
				CausalParent: &root,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 201, LogicalCounter: 0},
				WallTimeMS:   201,
				Author:       "bob",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &vWin},
			},
			{
				OpID:         "op-title-lose-child",
				CausalParent: &titleLose,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 999, LogicalCounter: 0},
				WallTimeMS:   999,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &vLoseChild},
			},
			{
				OpID:         "op-state-open",
				CausalParent: &root,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 300, LogicalCounter: 0},
				WallTimeMS:   300,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpStateSet,
				Payload:      crdt.Payload{State: crdt.StateDeferred},
			},
			{
				OpID:         "op-state-closed",
				CausalParent: &stateLose,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 301, LogicalCounter: 0},
				WallTimeMS:   301,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpStateSet,
				Payload:      crdt.Payload{State: crdt.StateClosed},
			},
			{
				OpID:         "op-state-defer-higher",
				CausalParent: &root,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 400, LogicalCounter: 0},
				WallTimeMS:   400,
				Author:       "bob",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpStateSet,
				Payload:      crdt.Payload{State: crdt.StateDeferred},
			},
		},
	}

	// When
	ops, err := crdt.ValidateBundle(b)
	if err != nil {
		t.Fatalf("ValidateBundle failed: %v", err)
	}
	reduced := crdt.Reduce(ops)

	// Then
	got := reduced.Tickets["PRJ-000001"]
	if got == nil {
		t.Fatalf("expected ticket PRJ-000001")
	}
	if got.Title != "Win" {
		t.Fatalf("expected title %q, got %q", "Win", got.Title)
	}
	if got.State != crdt.StateClosed {
		t.Fatalf("expected state closed, got %q", got.State)
	}
	if diff := cmp.Diff(0, len(got.StateSlot.Alternatives)); diff != "" {
		t.Fatalf("closed ticket must have zero state alternatives")
	}
}

func TestReduce_MalformedSlot_TerminatesCleanly(t *testing.T) {
	t.Parallel()

	t.Run("duplicate_op_id_self_parent", func(t *testing.T) {
		t.Parallel()

		// Given: malformed operation slice with duplicate OpID forming a self-parent loop in a field slot.
		root := "op-create"
		dupID := "op-dup"
		v1 := "First"
		v2 := "Second"
		ops := []crdt.Operation{
			{
				OpID:       root,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 100, LogicalCounter: 0},
				WallTimeMS: 100,
				Author:     "alice",
				TicketID:   "PRJ-000001",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "Init", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:         dupID,
				CausalParent: &root,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 200, LogicalCounter: 0},
				WallTimeMS:   200,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &v1},
			},
			{
				OpID:         dupID,
				CausalParent: &dupID,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 300, LogicalCounter: 0},
				WallTimeMS:   300,
				Author:       "bob",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &v2},
			},
		}

		// When
		reduced := crdt.Reduce(ops)

		// Then
		got := reduced.Tickets["PRJ-000001"]
		if got == nil {
			t.Fatalf("expected ticket PRJ-000001")
		}
		if got.Title != "First" {
			t.Fatalf("expected winning title %q before duplicate-OpID loop break, got %q", "First", got.Title)
		}
	})

	t.Run("causal_parent_cycle", func(t *testing.T) {
		t.Parallel()

		// Given: malformed operation slice with a 2-op causal cycle reachable from ticket_create.
		root := "op-create"
		opA := "op-a"
		opB := "op-b"
		vA := "TitleA"
		vB := "TitleB"
		ops := []crdt.Operation{
			{
				OpID:       root,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 100, LogicalCounter: 0},
				WallTimeMS: 100,
				Author:     "alice",
				TicketID:   "PRJ-000001",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "Init", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:         opA,
				CausalParent: &root,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 200, LogicalCounter: 0},
				WallTimeMS:   200,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &vA},
			},
			{
				OpID:         opB,
				CausalParent: &opA,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 300, LogicalCounter: 0},
				WallTimeMS:   300,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &vB},
			},
			{
				OpID:         opA,
				CausalParent: &opB,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 400, LogicalCounter: 0},
				WallTimeMS:   400,
				Author:       "bob",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &vA},
			},
		}

		// When
		reduced := crdt.Reduce(ops)

		// Then
		got := reduced.Tickets["PRJ-000001"]
		if got == nil {
			t.Fatalf("expected ticket PRJ-000001")
		}
		if got.Title != "TitleB" {
			t.Fatalf("expected winning title %q before cycle break, got %q", "TitleB", got.Title)
		}
	})

	t.Run("op_id_equals_ticket_root", func(t *testing.T) {
		t.Parallel()

		// Given: malformed field_update whose OpID equals the ticket_create rootOpID.
		root := "op-create"
		v := "Overwritten"
		ops := []crdt.Operation{
			{
				OpID:       root,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 100, LogicalCounter: 0},
				WallTimeMS: 100,
				Author:     "alice",
				TicketID:   "PRJ-000001",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "Init", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:         root,
				CausalParent: &root,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 200, LogicalCounter: 0},
				WallTimeMS:   200,
				Author:       "bob",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpFieldUpdate,
				Payload:      crdt.Payload{Field: crdt.FieldTitle, FieldValue: &v},
			},
		}

		// When
		reduced := crdt.Reduce(ops)

		// Then
		got := reduced.Tickets["PRJ-000001"]
		if got == nil {
			t.Fatalf("expected ticket PRJ-000001")
		}
		if got.FieldSlots[crdt.FieldTitle].WinningEnd != nil || len(got.FieldSlots[crdt.FieldTitle].WinningPathIDs) != 0 {
			t.Fatalf("expected empty winning path when OpID == rootOpID, got %+v", got.FieldSlots[crdt.FieldTitle])
		}
		if got.Title != "Init" {
			t.Fatalf("expected title %q, got %q", "Init", got.Title)
		}
	})

	t.Run("pair_scoped_empty_op_id_root", func(t *testing.T) {
		t.Parallel()

		// Given: malformed pair-scoped blocking_set with OpID == "" matching rootOpID == "".
		pair := [2]string{"PRJ-000001", "PRJ-000002"}
		ops := []crdt.Operation{
			{
				OpID:       "",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 200, LogicalCounter: 0},
				WallTimeMS: 200,
				Author:     "alice",
				Endpoints:  pair,
				OpType:     crdt.OpBlockingSet,
				Payload:    crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			},
		}

		// When
		reduced := crdt.Reduce(ops)

		// Then
		slot := reduced.BlockingSlots[pair]
		if slot.WinningEnd != nil || len(slot.WinningPathIDs) != 0 {
			t.Fatalf("expected empty winning path for pair-scoped OpID == rootOpID, got %+v", slot)
		}
	})

	t.Run("pair_scoped_duplicate_op_id", func(t *testing.T) {
		t.Parallel()

		// Given: malformed pair-scoped related_set with duplicate OpID self-parent loop.
		pair := [2]string{"PRJ-000001", "PRJ-000002"}
		dupID := "op-rel-dup"
		ops := []crdt.Operation{
			{
				OpID:       dupID,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 200, LogicalCounter: 0},
				WallTimeMS: 200,
				Author:     "alice",
				Endpoints:  pair,
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			{
				OpID:         dupID,
				CausalParent: &dupID,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 300, LogicalCounter: 0},
				WallTimeMS:   300,
				Author:       "bob",
				Endpoints:    pair,
				OpType:       crdt.OpRelatedSet,
				Payload:      crdt.Payload{RelatedState: crdt.RelatedAbsent},
			},
		}

		// When
		reduced := crdt.Reduce(ops)

		// Then
		slot := reduced.RelatedSlots[pair]
		if slot.WinningEnd == nil || slot.WinningEnd.Payload.RelatedState != crdt.RelatedPresent {
			t.Fatalf("expected first related_set to win before duplicate loop break, got %+v", slot.WinningEnd)
		}
	})
}

func TestReduce_PossiblyDivergedSlots_IncidentAndNonIncidentRelationships(t *testing.T) {
	t.Parallel()

	// Given: PRJ-000001 has incident active, removed, and deleted-peer relationship slots
	// alongside unrelated non-incident relationship slots on other tickets.
	create1 := "op-create-1"
	create2 := "op-create-2"
	create4 := "op-create-4"
	create5 := "op-create-5"
	blkRemoved1 := "op-blk-1-3-add"
	relDelAdd := "op-rel-1-4-add"
	relRemoved1 := "op-rel-1-6-add"

	b := crdt.Bundle{
		Version: 1,
		Prefix:  "PRJ",
		Operations: []crdt.Operation{
			{
				OpID:       create1,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 100, LogicalCounter: 0},
				WallTimeMS: 100,
				Author:     "alice",
				TicketID:   "PRJ-000001",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "T1", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:       create2,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 101, LogicalCounter: 0},
				WallTimeMS: 101,
				Author:     "alice",
				TicketID:   "PRJ-000002",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "T2", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:       "op-create-3",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 102, LogicalCounter: 0},
				WallTimeMS: 102,
				Author:     "alice",
				TicketID:   "PRJ-000003",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "T3", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:       create4,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 103, LogicalCounter: 0},
				WallTimeMS: 103,
				Author:     "alice",
				TicketID:   "PRJ-000004",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "T4", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:       create5,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 104, LogicalCounter: 0},
				WallTimeMS: 104,
				Author:     "alice",
				TicketID:   "PRJ-000005",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "T5", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID:       "op-create-6",
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 105, LogicalCounter: 0},
				WallTimeMS: 105,
				Author:     "alice",
				TicketID:   "PRJ-000006",
				OpType:     crdt.OpTicketCreate,
				Payload:    crdt.Payload{Title: "T6", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			// Incident active blocking slot [PRJ-000001, PRJ-000002] (unobserved earlier write).
			{
				OpID:       "op-blk-1-2",
				ReplicaID:  "rep-2",
				HLC:        crdt.HLC{PhysicalMS: 200, LogicalCounter: 0},
				WallTimeMS: 200,
				Author:     "bob",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000002"},
				OpType:     crdt.OpBlockingSet,
				Payload:    crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			},
			// Incident removed blocking slot [PRJ-000001, PRJ-000003] (added then removed before comment).
			{
				OpID:       blkRemoved1,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 210, LogicalCounter: 0},
				WallTimeMS: 210,
				Author:     "alice",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000003"},
				OpType:     crdt.OpBlockingSet,
				Payload:    crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			},
			{
				OpID:         "op-blk-1-3-rem",
				CausalParent: &blkRemoved1,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 220, LogicalCounter: 0},
				WallTimeMS:   220,
				Author:       "bob",
				Endpoints:    [2]string{"PRJ-000001", "PRJ-000003"},
				OpType:       crdt.OpBlockingSet,
				Payload:      crdt.Payload{BlockingDirection: crdt.BlockingNone},
			},
			// Incident deleted-peer related slot [PRJ-000001, PRJ-000004].
			{
				OpID:       relDelAdd,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 230, LogicalCounter: 0},
				WallTimeMS: 230,
				Author:     "alice",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000004"},
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			{
				OpID:         "op-del-4",
				CausalParent: &create4,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 240, LogicalCounter: 0},
				WallTimeMS:   240,
				Author:       "bob",
				TicketID:     "PRJ-000004",
				OpType:       crdt.OpTicketDelete,
				Payload:      crdt.Payload{ObservedLeafOps: []string{create4}},
			},
			// Incident active related slot [PRJ-000001, PRJ-000005] (unobserved earlier write).
			{
				OpID:       "op-rel-1-5",
				ReplicaID:  "rep-2",
				HLC:        crdt.HLC{PhysicalMS: 250, LogicalCounter: 0},
				WallTimeMS: 250,
				Author:     "bob",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000005"},
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			// Incident removed related slot [PRJ-000001, PRJ-000006] (present then absent before comment).
			{
				OpID:       relRemoved1,
				ReplicaID:  "rep-1",
				HLC:        crdt.HLC{PhysicalMS: 252, LogicalCounter: 0},
				WallTimeMS: 252,
				Author:     "alice",
				Endpoints:  [2]string{"PRJ-000001", "PRJ-000006"},
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			{
				OpID:         "op-rel-1-6-rem",
				CausalParent: &relRemoved1,
				ReplicaID:    "rep-2",
				HLC:          crdt.HLC{PhysicalMS: 254, LogicalCounter: 0},
				WallTimeMS:   254,
				Author:       "bob",
				Endpoints:    [2]string{"PRJ-000001", "PRJ-000006"},
				OpType:       crdt.OpRelatedSet,
				Payload:      crdt.Payload{RelatedState: crdt.RelatedAbsent},
			},
			// Non-incident relationship slots on other tickets (must never leak into PRJ-000001).
			{
				OpID:       "op-blk-2-3",
				ReplicaID:  "rep-2",
				HLC:        crdt.HLC{PhysicalMS: 260, LogicalCounter: 0},
				WallTimeMS: 260,
				Author:     "bob",
				Endpoints:  [2]string{"PRJ-000002", "PRJ-000003"},
				OpType:     crdt.OpBlockingSet,
				Payload:    crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			},
			{
				OpID:       "op-rel-5-6",
				ReplicaID:  "rep-2",
				HLC:        crdt.HLC{PhysicalMS: 270, LogicalCounter: 0},
				WallTimeMS: 270,
				Author:     "bob",
				Endpoints:  [2]string{"PRJ-000005", "PRJ-000006"},
				OpType:     crdt.OpRelatedSet,
				Payload:    crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			// Comment observing relDelAdd and blkRemoved1, missing later/concurrent incident writes.
			{
				OpID:         "op-cmt-1",
				CausalParent: &create1,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 300, LogicalCounter: 0},
				WallTimeMS:   300,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:       "PRJ-000001-c000001",
					CommentBody:     "Checking relationships",
					ObservedSlotOps: []string{blkRemoved1, relDelAdd},
				},
			},
			// Second comment observing no relationship ops: deleted peer PRJ-000004 must not appear.
			{
				OpID:         "op-cmt-2",
				CausalParent: &create1,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 301, LogicalCounter: 0},
				WallTimeMS:   301,
				Author:       "alice",
				TicketID:     "PRJ-000001",
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:   "PRJ-000001-c000002",
					CommentBody: "Unobserved relationship context",
				},
			},
			// Comment on PRJ-000002 (Endpoints[1] of [PRJ-000001, PRJ-000002] and Endpoints[0] of [PRJ-000002, PRJ-000003]).
			{
				OpID:         "op-cmt-t2",
				CausalParent: &create2,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 302, LogicalCounter: 0},
				WallTimeMS:   302,
				Author:       "alice",
				TicketID:     "PRJ-000002",
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:   "PRJ-000002-c000001",
					CommentBody: "Endpoint 1 blocking check",
				},
			},
			// Comment on PRJ-000005 (Endpoints[1] of [PRJ-000001, PRJ-000005] and Endpoints[0] of [PRJ-000005, PRJ-000006]).
			{
				OpID:         "op-cmt-t5",
				CausalParent: &create5,
				ReplicaID:    "rep-1",
				HLC:          crdt.HLC{PhysicalMS: 303, LogicalCounter: 0},
				WallTimeMS:   303,
				Author:       "alice",
				TicketID:     "PRJ-000005",
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:   "PRJ-000005-c000001",
					CommentBody: "Endpoint 1 related check",
				},
			},
		},
	}

	// When
	ops, err := crdt.ValidateBundle(b)
	if err != nil {
		t.Fatalf("ValidateBundle failed: %v", err)
	}
	reduced := crdt.Reduce(ops)

	// Then
	t1 := reduced.Tickets["PRJ-000001"]
	if t1 == nil || len(t1.Comments) != 2 {
		t.Fatalf("expected 2 comments on PRJ-000001, got %v", t1)
	}
	wantFirst := []string{
		"blocking:PRJ-000002",
		"blocking:PRJ-000003",
		"related_to:PRJ-000004",
		"related_to:PRJ-000005",
		"related_to:PRJ-000006",
	}
	if diff := cmp.Diff(wantFirst, t1.Comments[0].PossiblyDivergedSlots); diff != "" {
		t.Fatalf("comment 1 possibly_diverged_slots mismatch (-want +got):\n%s", diff)
	}
	wantSecond := []string{
		"blocking:PRJ-000002",
		"blocking:PRJ-000003",
		"related_to:PRJ-000005",
		"related_to:PRJ-000006",
	}
	if diff := cmp.Diff(wantSecond, t1.Comments[1].PossiblyDivergedSlots); diff != "" {
		t.Fatalf("comment 2 possibly_diverged_slots mismatch (-want +got):\n%s", diff)
	}

	t2 := reduced.Tickets["PRJ-000002"]
	if t2 == nil || len(t2.Comments) != 1 {
		t.Fatalf("expected 1 comment on PRJ-000002, got %v", t2)
	}
	wantT2 := []string{"blocking:PRJ-000001", "blocking:PRJ-000003"}
	if diff := cmp.Diff(wantT2, t2.Comments[0].PossiblyDivergedSlots); diff != "" {
		t.Fatalf("PRJ-000002 possibly_diverged_slots mismatch (-want +got):\n%s", diff)
	}

	t5 := reduced.Tickets["PRJ-000005"]
	if t5 == nil || len(t5.Comments) != 1 {
		t.Fatalf("expected 1 comment on PRJ-000005, got %v", t5)
	}
	wantT5 := []string{"related_to:PRJ-000001", "related_to:PRJ-000006"}
	if diff := cmp.Diff(wantT5, t5.Comments[0].PossiblyDivergedSlots); diff != "" {
		t.Fatalf("PRJ-000005 possibly_diverged_slots mismatch (-want +got):\n%s", diff)
	}
}

func BenchmarkReduce(b *testing.B) {
	const (
		numTickets = 200
		numRels    = 500
		numCmts    = 300
	)
	var ops []crdt.Operation
	var ms uint64 = 1000
	ticketIDs := make([]string, numTickets)
	createOpIDs := make([]string, numTickets)
	for i := range numTickets {
		tid := fmt.Sprintf("PRJ-%06x", i+1)
		opID := fmt.Sprintf("op-create-%04d", i)
		ticketIDs[i] = tid
		createOpIDs[i] = opID
		ms++
		ops = append(ops, crdt.Operation{
			OpID:       opID,
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: ms, LogicalCounter: 0},
			WallTimeMS: ms,
			Author:     "alice",
			TicketID:   tid,
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "Ticket " + tid, Priority: crdt.PriorityP2, State: crdt.StateOpen},
		})
	}
	for i := range numRels {
		aIdx := i % (numTickets - 1)
		bIdx := (aIdx + 1 + (i / numTickets)) % numTickets
		if aIdx == bIdx {
			bIdx = (bIdx + 1) % numTickets
		}
		a, c := ticketIDs[aIdx], ticketIDs[bIdx]
		if a > c {
			a, c = c, a
		}
		ms++
		opType := crdt.OpBlockingSet
		payload := crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB}
		if i%2 == 1 {
			opType = crdt.OpRelatedSet
			payload = crdt.Payload{RelatedState: crdt.RelatedPresent}
		}
		ops = append(ops, crdt.Operation{
			OpID:       fmt.Sprintf("op-rel-%04d", i),
			ReplicaID:  "rep-1",
			HLC:        crdt.HLC{PhysicalMS: ms, LogicalCounter: 0},
			WallTimeMS: ms,
			Author:     "alice",
			Endpoints:  [2]string{a, c},
			OpType:     opType,
			Payload:    payload,
		})
	}
	for i := range numCmts {
		tIdx := i % numTickets
		ms++
		cp := createOpIDs[tIdx]
		ops = append(ops, crdt.Operation{
			OpID:         fmt.Sprintf("op-cmt-%04d", i),
			CausalParent: &cp,
			ReplicaID:    "rep-2",
			HLC:          crdt.HLC{PhysicalMS: ms, LogicalCounter: 0},
			WallTimeMS:   ms,
			Author:       "bob",
			TicketID:     ticketIDs[tIdx],
			OpType:       crdt.OpCommentAdd,
			Payload: crdt.Payload{
				CommentID:   fmt.Sprintf("%s-c%06x", ticketIDs[tIdx], i+1),
				CommentBody: "Comment body",
			},
		})
	}

	for b.Loop() {
		_ = crdt.Reduce(ops)
	}
}
