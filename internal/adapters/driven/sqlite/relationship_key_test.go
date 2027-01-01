package sqlite

import (
	"maps"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// TestRelationshipRowKey_EachOperation_MatchesTheRowItProduces compares the key derived from an
// operation alone with the keys of the rows that a reduction containing it requires.
func TestRelationshipRowKey_EachOperation_MatchesTheRowItProduces(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		opType  crdt.OpType
		payload crdt.Payload
	}{
		{"first ticket blocked by second", crdt.OpBlockingSet, crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB}},
		{"second ticket blocked by first", crdt.OpBlockingSet, crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA}},
		{"blocking cleared", crdt.OpBlockingSet, crdt.Payload{BlockingDirection: crdt.BlockingNone}},
		{"related", crdt.OpRelatedSet, crdt.Payload{RelatedState: crdt.RelatedPresent}},
		{"related cleared", crdt.OpRelatedSet, crdt.Payload{RelatedState: crdt.RelatedAbsent}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given: two tickets and one relationship operation between them.
			create := func(opID, ticketID string, physicalMS uint64) crdt.Operation {
				return crdt.Operation{
					OpID: opID, ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: physicalMS}, TicketID: ticketID, OpType: crdt.OpTicketCreate,
					Payload: crdt.Payload{Title: ticketID, Priority: crdt.PriorityP2, State: crdt.StateOpen},
				}
			}
			relOp := crdt.Operation{
				OpID: "op-rel", ReplicaID: "rep-1", HLC: crdt.HLC{PhysicalMS: 3}, OpType: tc.opType, Payload: tc.payload,
				Endpoints: [2]string{"APP-000001", "APP-000002"},
			}
			reduced := crdt.Reduce([]crdt.Operation{create("op-1", "APP-000001", 1), create("op-2", "APP-000002", 2), relOp})
			rows, err := buildMaterializedRows([]byte("key"), reduced, func(string) bool { return true })
			if err != nil {
				t.Fatalf("given the rows that the operations require: %v", err)
			}
			want := slices.Collect(maps.Keys(rows.relationships))

			// When
			key, storesRow := relationshipRowKey(relOp)

			// Then
			var got []string
			if storesRow {
				got = []string{key}
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("relationship row keys (-want +got):\n%s", diff)
			}
		})
	}
}
