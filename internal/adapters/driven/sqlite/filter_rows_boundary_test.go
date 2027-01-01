//go:build boundary

package sqlite_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// The family workspace holds a parent with one closed child, a leaf, and an archived closed
// parent with one closed child. The parent and the leaf carry area:storage. Those two and the
// parent's child have a comment.
const (
	familyParentID        = "APP-000001"
	familyChildID         = "APP-000002"
	familyLeafID          = "APP-000003"
	familyArchiveID       = "APP-000004"
	familyArchivedChildID = "APP-000005"
)

// seedFamilyWorkspace creates the family workspace with its parent and leaf in rootState.
func seedFamilyWorkspace(t *testing.T, rootState crdt.State) (store *sqlite.Store, dir, dbPath string) {
	t.Helper()
	ticketIDs := []string{familyParentID, familyChildID, familyLeafID, familyArchiveID, familyArchivedChildID}
	owners := make(map[int]string, len(ticketIDs))
	for _, id := range ticketIDs {
		if other, taken := owners[testBucketOf(id)]; taken {
			t.Fatalf("given tickets in separate buckets, but %s and %s share one", id, other)
		}
		owners[testBucketOf(id)] = id
	}

	create := func(id string, state crdt.State, parent *string) crdt.Operation {
		return crdt.Operation{
			OpID: "op-create-" + id, TicketID: id, OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Ticket " + id, Priority: crdt.PriorityP2, State: state, Parent: parent},
		}
	}
	ops := []crdt.Operation{
		create(familyParentID, rootState, nil),
		create(familyChildID, crdt.StateClosed, new(familyParentID)),
		create(familyLeafID, rootState, nil),
		create(familyArchiveID, crdt.StateClosed, nil),
		create(familyArchivedChildID, crdt.StateClosed, new(familyArchiveID)),
	}
	commentBodies := map[string]string{familyParentID: "needle", familyLeafID: "needle leafword"}
	for _, id := range []string{familyParentID, familyLeafID} {
		ops = append(ops,
			crdt.Operation{
				OpID: "op-label-" + id, CausalParent: new("op-create-" + id), TicketID: id, OpType: crdt.OpLabelSet,
				Payload: crdt.Payload{LabelKey: "area", LabelValue: "storage"},
			},
			crdt.Operation{
				OpID: "op-comment-" + id, CausalParent: new("op-create-" + id), TicketID: id, OpType: crdt.OpCommentAdd,
				Payload: crdt.Payload{CommentID: id + "-c000001", CommentBody: commentBodies[id]},
			},
		)
	}
	ops = append(ops, crdt.Operation{
		OpID: "op-comment-" + familyChildID, CausalParent: new("op-create-" + familyChildID), TicketID: familyChildID, OpType: crdt.OpCommentAdd,
		Payload: crdt.Payload{CommentID: familyChildID + "-c000001", CommentBody: "childword"},
	})
	store = sqlite.NewStore()
	dir = seedOperations(t, store, ops)
	return store, dir, filepath.Join(dir, ".np", "replica.npdb")
}

// alterRow changes a row without updating its MAC. Its primary key and bucket_id stay valid.
type alterRow struct {
	name  string
	query string
}

func childRowAlterations() []alterRow {
	return []alterRow{
		{"child moved to the leaf", `UPDATE tickets SET parent = 'APP-000003' WHERE ticket_id = 'APP-000002';`},
		{"child inserted under the leaf", `INSERT INTO tickets SELECT 'APP-000009', bucket_id, title, description, acceptance_criteria, priority, state, author, author_lower, 'APP-000003', created_at_ms, row_mac FROM tickets WHERE ticket_id = 'APP-000002';`},
		{"child retitled", `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000002';`},
	}
}

// TestService_SQLite_AlteredChildRow_WritesChosenByDescendantsFailAsTampered covers every
// write command that chooses its tickets by a descendants filter, given or implied.
func TestService_SQLite_AlteredChildRow_WritesChosenByDescendantsFailAsTampered(t *testing.T) {
	undefer := func(req core.StateUndeferRequest) func(*core.Service, core.SharedOptions) error {
		return func(svc *core.Service, shared core.SharedOptions) error {
			req.Shared = shared
			_, err := svc.StateUndefer(t.Context(), req)
			return err
		}
	}
	commands := []struct {
		name      string
		rootState crdt.State
		run       func(*core.Service, core.SharedOptions) error
	}{
		{"state undefer by some", crdt.StateDeferred, undefer(core.StateUndeferRequest{Descendants: []string{"some"}})},
		{"state undefer by none", crdt.StateDeferred, undefer(core.StateUndeferRequest{Descendants: []string{"none"}})},
		{"state undefer by some and label", crdt.StateDeferred, undefer(core.StateUndeferRequest{Descendants: []string{"some"}, Labels: []string{"area:storage"}})},
		{"state undefer by none and label", crdt.StateDeferred, undefer(core.StateUndeferRequest{Descendants: []string{"none"}, Labels: []string{"area:storage"}})},
		{"claim next", crdt.StateOpen, func(svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.ClaimNext(t.Context(), core.ClaimNextRequest{Shared: shared})
			return err
		}},
		{"state close-completed", crdt.StateOpen, func(svc *core.Service, shared core.SharedOptions) error {
			_, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: shared})
			return err
		}},
	}

	for _, command := range commands {
		t.Run(command.name+"/unaltered", func(t *testing.T) {
			// Given
			store, dir, dbPath := seedFamilyWorkspace(t, command.rootState)
			before := dumpProtectedAndSearchTables(t, dbPath)

			// When
			err := command.run(newSQLiteService(store, 1), core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: dir})
			// Then
			if err != nil {
				t.Fatalf("expected success, got %v", err)
			}
			if cmp.Equal(before, dumpProtectedAndSearchTables(t, dbPath)) {
				t.Error("expected the matching ticket to change")
			}
		})

		for _, alteration := range childRowAlterations() {
			t.Run(command.name+"/"+alteration.name, func(t *testing.T) {
				// Given
				store, dir, dbPath := seedFamilyWorkspace(t, command.rootState)
				execRawSQL(t, dbPath, alteration.query)
				before := dumpProtectedAndSearchTables(t, dbPath)

				// When
				err := command.run(newSQLiteService(store, 1), core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: dir})

				// Then
				ce, ok := errors.AsType[*core.Error](err)
				if !ok || ce.Category != core.CategoryStorageError || ce.Reason != "workspace_tampered" {
					t.Errorf("expected storage_error/workspace_tampered, got %v", err)
				}
				if diff := cmp.Diff(before, dumpProtectedAndSearchTables(t, dbPath)); diff != "" {
					t.Errorf("expected an unchanged database (-before +after):\n%s", diff)
				}
			})
		}
	}
}

func TestStore_AlteredLabelValue_FilterThatWouldSkipItsTicketFailsAsTampered(t *testing.T) {
	filters := []struct {
		name  string
		query core.TicketQuery
	}{
		{"original value", labelFilter("area", "storage")},
		{"altered value", labelFilter("area", "forged")},
		{"key", core.TicketQuery{Labels: []core.LabelPredicate{{KeyLower: "area"}}}},
		{"two keys", core.TicketQuery{Labels: []core.LabelPredicate{{KeyLower: "absent"}, {KeyLower: "area", Value: new("storage")}}}},
		{"with descendants none", core.TicketQuery{Descendants: core.PresenceNone, Labels: []core.LabelPredicate{{KeyLower: "area", Value: new("storage")}}}},
		{"with text search", core.TicketQuery{SearchQuery: new("Ticket"), Labels: []core.LabelPredicate{{KeyLower: "area", Value: new("storage")}}}},
	}

	for _, filter := range filters {
		t.Run(filter.name, func(t *testing.T) {
			// Given
			store, dir, dbPath := seedFamilyWorkspace(t, crdt.StateOpen)
			execRawSQL(t, dbPath, `UPDATE ticket_labels SET value = 'forged' WHERE pk = 'APP-000003' || char(0) || 'area';`)
			before := dumpProtectedAndSearchTables(t, dbPath)

			// When
			err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir}, queryTickets(filter.query))

			// Then
			requireTamperedAndUnchanged(t, err, before, dumpProtectedAndSearchTables(t, dbPath))
		})
	}
}

// TestStore_MissingFilterRow_FilterThatWouldSkipItsTicketFailsAsTampered removes a row that
// a filter looks up by a known primary key, which hides a ticket that should match.
func TestStore_MissingFilterRow_FilterThatWouldSkipItsTicketFailsAsTampered(t *testing.T) {
	const (
		deleteLabel  = `DELETE FROM ticket_labels WHERE pk = 'APP-000003' || char(0) || 'area';`
		rekeyLabel   = `UPDATE ticket_labels SET pk = 'APP-000003' || char(0) || 'other' WHERE pk = 'APP-000003' || char(0) || 'area';`
		deleteParent = `DELETE FROM tickets WHERE ticket_id = 'APP-000001';`
	)
	hasParent := core.TicketQuery{Ancestors: core.PresenceSome}
	cases := []struct {
		name  string
		query string
		use   func(core.WriteSession) error
	}{
		{"deleted label/QueryTickets", deleteLabel, queryTickets(labelFilter("area", "storage"))},
		{"deleted label/SearchComments", deleteLabel, searchComments(labelFilter("area", "storage"))},
		{"rekeyed label/QueryTickets", rekeyLabel, queryTickets(labelFilter("area", "storage"))},
		{"deleted parent/QueryTickets", deleteParent, queryTickets(hasParent)},
		{"deleted parent/SearchComments", deleteParent, func(w core.WriteSession) error {
			_, err := w.SearchComments(core.CommentQuery{SearchQuery: "childword", TicketFilter: hasParent})
			return err
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given
			store, dir, dbPath := seedFamilyWorkspace(t, crdt.StateOpen)
			execRawSQL(t, dbPath, tc.query)
			before := dumpProtectedAndSearchTables(t, dbPath)

			// When
			err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir}, tc.use)

			// Then
			requireTamperedAndUnchanged(t, err, before, dumpProtectedAndSearchTables(t, dbPath))
		})
	}
}

// TestStore_AlteredChildOfTheLastCandidate_DescendantsFilterFailsAsTampered uses more
// candidates than one query can bind. Only one ticket is returned, so checking its bucket
// cannot reveal the altered child by accident.
func TestStore_AlteredChildOfTheLastCandidate_DescendantsFilterFailsAsTampered(t *testing.T) {
	// Given
	const candidateCount = 501
	const childID = "APP-00000c"
	var parentID string
	var ops []crdt.Operation
	for i := range candidateCount {
		parentID = fmt.Sprintf("APP-%06d", i+1)
		ops = append(ops, crdt.Operation{
			OpID: "op-create-" + parentID, TicketID: parentID, OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Candidate", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		})
	}
	ops = append(ops, crdt.Operation{
		OpID: "op-create-child", TicketID: childID, OpType: crdt.OpTicketCreate,
		Payload: crdt.Payload{Title: "Child", Priority: crdt.PriorityP2, State: crdt.StateClosed, Parent: &parentID},
	})
	if testBucketOf(parentID) == testBucketOf(childID) {
		t.Fatalf("given tickets in separate buckets, but %s and %s share one", parentID, childID)
	}
	store := sqlite.NewStore()
	dir := seedOperations(t, store, ops)
	dbPath := filepath.Join(dir, ".np", "replica.npdb")
	execRawSQL(t, dbPath, `UPDATE tickets SET title = 'Forged' WHERE ticket_id = ?;`, childID)
	before := dumpProtectedAndSearchTables(t, dbPath)

	// When
	err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir},
		queryTickets(core.TicketQuery{States: []crdt.State{crdt.StateOpen}, Descendants: core.PresenceSome}))

	// Then
	requireTamperedAndUnchanged(t, err, before, dumpProtectedAndSearchTables(t, dbPath))
}

// TestStore_SearchIndexNamesAnotherTicket_AlteredOwnerFailsAsTampered redirects a comment's
// search index entry, so only the comment row itself leads to its altered owner.
func TestStore_SearchIndexNamesAnotherTicket_AlteredOwnerFailsAsTampered(t *testing.T) {
	// Given
	store, dir, dbPath := seedFamilyWorkspace(t, crdt.StateOpen)
	execRawSQL(t, dbPath, `UPDATE comments_fts SET ticket_id = ? WHERE ticket_id = ?;`, familyArchiveID, familyLeafID)
	execRawSQL(t, dbPath, `UPDATE tickets SET title = 'Forged' WHERE ticket_id = ?;`, familyLeafID)
	before := dumpProtectedAndSearchTables(t, dbPath)

	// When
	err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir}, func(w core.WriteSession) error {
		_, err := w.SearchComments(core.CommentQuery{SearchQuery: "leafword"})
		return err
	})

	// Then
	requireTamperedAndUnchanged(t, err, before, dumpProtectedAndSearchTables(t, dbPath))
}

// TestStore_AlteredRowsOutsideTheFilter_AreNotVerified guards the loading targets: a
// filter verifies only the rows that belong to its candidates, not whole tables.
func TestStore_AlteredRowsOutsideTheFilter_AreNotVerified(t *testing.T) {
	openTickets := []crdt.State{crdt.StateOpen}
	leafSearch := new(familyLeafID)
	hasArea := []core.LabelPredicate{{KeyLower: "area"}}
	tickets := func(q core.TicketQuery) func(core.ReadSession) ([]string, error) {
		return func(r core.ReadSession) ([]string, error) {
			found, err := r.QueryTickets(q)
			var ids []string
			for _, ticket := range found {
				ids = append(ids, ticket.TicketID)
			}
			return ids, err
		}
	}
	comments := func(q core.CommentQuery) func(core.ReadSession) ([]string, error) {
		return func(r core.ReadSession) ([]string, error) {
			found, err := r.SearchComments(q)
			var ids []string
			for _, comment := range found {
				ids = append(ids, comment.TicketID)
			}
			return ids, err
		}
	}

	const (
		alterArchive = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000005';`
		labelArchive = `INSERT INTO ticket_labels SELECT 'APP-000004' || char(0) || 'area', 1023, 'APP-000004', key_lower, key, value, row_mac FROM ticket_labels WHERE ticket_id = 'APP-000003';`
		alterChild   = `UPDATE tickets SET title = 'Forged' WHERE ticket_id = 'APP-000002';`
		alterLabel   = `UPDATE ticket_labels SET value = 'forged' WHERE ticket_id = 'APP-000001';`
	)
	cases := []struct {
		name        string
		alterations []string
		run         func(core.ReadSession) ([]string, error)
		want        []string
	}{
		{
			"state and descendants some",
			[]string{alterArchive, labelArchive},
			tickets(core.TicketQuery{States: openTickets, Descendants: core.PresenceSome}),
			[]string{familyParentID},
		},
		{
			"state and descendants none",
			[]string{alterArchive, labelArchive},
			tickets(core.TicketQuery{States: openTickets, Descendants: core.PresenceNone}),
			[]string{familyLeafID},
		},
		{
			"state and label",
			[]string{alterArchive, labelArchive},
			tickets(core.TicketQuery{States: openTickets, Labels: hasArea}),
			[]string{familyParentID, familyLeafID},
		},
		{
			"ticket search",
			[]string{alterArchive, alterChild, alterLabel},
			tickets(core.TicketQuery{SearchQuery: leafSearch, Descendants: core.PresenceNone, Labels: hasArea}),
			[]string{familyLeafID},
		},
		{
			"comment search by text",
			[]string{alterArchive, alterChild, alterLabel},
			comments(core.CommentQuery{SearchQuery: "leafword", TicketFilter: core.TicketQuery{Descendants: core.PresenceNone, Labels: hasArea}}),
			[]string{familyLeafID},
		},
		{
			"comment search by author",
			[]string{alterArchive, alterChild, alterLabel},
			comments(core.CommentQuery{SearchQuery: "needle", CommentAuthorLower: new("nobody"), TicketFilter: core.TicketQuery{Descendants: core.PresenceNone, Labels: hasArea}}),
			nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Given: altered rows that belong only to tickets the other filters exclude
			store, dir, dbPath := seedFamilyWorkspace(t, crdt.StateOpen)
			for _, alteration := range tc.alterations {
				execRawSQL(t, dbPath, alteration)
			}

			// When
			var got []string
			err := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: dir}, func(r core.ReadSession) error {
				var err error
				got, err = tc.run(r)
				return err
			})
			// Then
			if err != nil {
				t.Fatalf("expected success, got %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("unexpected tickets (-want +got):\n%s", diff)
			}
		})
	}
}
