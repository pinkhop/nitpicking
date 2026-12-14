package crdt_test

import (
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
