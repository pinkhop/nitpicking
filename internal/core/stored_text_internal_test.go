package core

import (
	"errors"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// storedRowsSession returns the same rows from every method that loads them, whatever the caller
// asks for. Commands load rows through several methods, so only a session like this shows that each
// method checks its own result.
type storedRowsSession struct {
	ReadSession
	ticket  StoredTicket
	labels  map[string]string
	comment StoredComment
	claim   ClaimRecord
	op      crdt.Operation
}

func (s storedRowsSession) ticketsByID() map[string]StoredTicket {
	return map[string]StoredTicket{s.ticket.TicketID: s.ticket}
}

func (s storedRowsSession) GetTickets([]string) (map[string]StoredTicket, error) {
	return s.ticketsByID(), nil
}

func (s storedRowsSession) QueryTickets(TicketQuery) ([]StoredTicket, error) {
	return []StoredTicket{s.ticket}, nil
}

func (s storedRowsSession) LoadAncestors([]string) (map[string]StoredTicket, error) {
	return s.ticketsByID(), nil
}

func (s storedRowsSession) LoadSubtrees([]string, int) (map[string]StoredTicket, error) {
	return s.ticketsByID(), nil
}

func (s storedRowsSession) LoadActiveGraph() (ActiveGraph, error) {
	return ActiveGraph{Tickets: s.ticketsByID()}, nil
}

func (s storedRowsSession) LoadLabels([]string) (map[string]map[string]string, error) {
	return map[string]map[string]string{s.ticket.TicketID: s.labels}, nil
}

func (s storedRowsSession) ListLabels(PresenceFilter, PresenceFilter) ([]StoredLabelCount, error) {
	var counts []StoredLabelCount
	for key, value := range s.labels {
		counts = append(counts, StoredLabelCount{KeyLower: key, Value: value, Total: 1})
	}
	return counts, nil
}

func (s storedRowsSession) GetComment(string) (StoredComment, bool, error) {
	return s.comment, true, nil
}

func (s storedRowsSession) LoadComments([]string) (map[string][]StoredComment, error) {
	return map[string][]StoredComment{s.ticket.TicketID: {s.comment}}, nil
}

func (s storedRowsSession) SearchComments(CommentQuery) ([]StoredComment, error) {
	return []StoredComment{s.comment}, nil
}

func (s storedRowsSession) GetClaim(string) (ClaimRecord, bool, error) {
	return s.claim, true, nil
}

func (s storedRowsSession) LoadClaims([]string) (map[string]ClaimRecord, error) {
	return map[string]ClaimRecord{s.claim.TicketID: s.claim}, nil
}

func (s storedRowsSession) ListClaims() ([]ClaimRecord, error) {
	return []ClaimRecord{s.claim}, nil
}

func (s storedRowsSession) OperationsForTickets([]string) ([]crdt.Operation, error) {
	return []crdt.Operation{s.op}, nil
}

func (s storedRowsSession) AllOperations() ([]crdt.Operation, error) {
	return []crdt.Operation{s.op}, nil
}

func TestLegalTextReadSession_IllegalText_EveryLoaderFails(t *testing.T) {
	t.Parallel()

	const illegal = "a\x1b[2Jb"
	rows := storedRowsSession{
		ticket:  StoredTicket{TicketID: "APP-aaaaaa", Title: illegal},
		labels:  map[string]string{"area": illegal},
		comment: StoredComment{CommentID: "APP-aaaaaa-c111111", TicketID: "APP-aaaaaa", Body: illegal},
		claim:   ClaimRecord{TicketID: "APP-aaaaaa", ClaimAuthor: illegal},
		op:      crdt.Operation{TicketID: "APP-aaaaaa", OpType: crdt.OpTicketCreate, Payload: crdt.Payload{Title: illegal}},
	}
	loaders := map[string]func(ReadSession) error{
		"GetTickets":      func(r ReadSession) error { _, err := r.GetTickets(nil); return err },
		"QueryTickets":    func(r ReadSession) error { _, err := r.QueryTickets(TicketQuery{}); return err },
		"LoadAncestors":   func(r ReadSession) error { _, err := r.LoadAncestors(nil); return err },
		"LoadSubtrees":    func(r ReadSession) error { _, err := r.LoadSubtrees(nil, 0); return err },
		"LoadActiveGraph": func(r ReadSession) error { _, err := r.LoadActiveGraph(); return err },
		"LoadLabels":      func(r ReadSession) error { _, err := r.LoadLabels(nil); return err },
		"ListLabels":      func(r ReadSession) error { _, err := r.ListLabels(PresenceAny, PresenceAny); return err },
		"GetComment":      func(r ReadSession) error { _, _, err := r.GetComment(""); return err },
		"LoadComments":    func(r ReadSession) error { _, err := r.LoadComments(nil); return err },
		"SearchComments":  func(r ReadSession) error { _, err := r.SearchComments(CommentQuery{}); return err },
		"GetClaim":        func(r ReadSession) error { _, _, err := r.GetClaim(""); return err },
		"LoadClaims":      func(r ReadSession) error { _, err := r.LoadClaims(nil); return err },
		"ListClaims":      func(r ReadSession) error { _, err := r.ListClaims(); return err },
		"OperationsForTickets": func(r ReadSession) error {
			_, err := r.OperationsForTickets(nil)
			return err
		},
		"AllOperations": func(r ReadSession) error { _, err := r.AllOperations(); return err },
	}
	for name, load := range loaders {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// When
			err := load(legalTextReadSession{unchecked: rows})

			// Then
			storageErr, ok := errors.AsType[*StorageError](err)
			if !ok || storageErr.Kind != StorageWorkspaceCorrupt {
				t.Fatalf("expected a corrupt-workspace error, got %v", err)
			}
		})
	}
}

func TestLegalTextReadSession_IllegalOperationText_ErrorNamesItsPlace(t *testing.T) {
	t.Parallel()

	const illegal = "a\x1b[2Jb"
	cases := []struct {
		name  string
		op    crdt.Operation
		place string
	}{
		{"title", crdt.Operation{TicketID: "APP-aaaaaa", Payload: crdt.Payload{Title: illegal}}, "APP-aaaaaa title"},
		{"description", crdt.Operation{TicketID: "APP-aaaaaa", Payload: crdt.Payload{Description: illegal}}, "APP-aaaaaa description"},
		{"acceptance criteria", crdt.Operation{TicketID: "APP-aaaaaa", Payload: crdt.Payload{AcceptanceCriteria: illegal}}, "APP-aaaaaa acceptance_criteria"},
		{"label key", crdt.Operation{TicketID: "APP-aaaaaa", Payload: crdt.Payload{LabelKey: illegal}}, "APP-aaaaaa label key"},
		{"operation without a ticket", crdt.Operation{OpType: crdt.OpBranchDismiss, Author: illegal}, "branch_dismiss author"},
		{"forged ticket ID", crdt.Operation{TicketID: illegal, Payload: crdt.Payload{Title: illegal}}, `"a\x1b[2Jb title"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			_, err := legalTextReadSession{unchecked: storedRowsSession{op: tc.op}}.AllOperations()

			// Then
			storageErr, ok := errors.AsType[*StorageError](err)
			if !ok {
				t.Fatalf("expected a storage error, got %v", err)
			}
			want := "stored text is not valid: " + tc.place + " (disallowed C0 control character U+001B)"
			if storageErr.Message != want {
				t.Errorf("message = %q, want %q", storageErr.Message, want)
			}
		})
	}
}

// A forged row can differ from the operations that it should come from, so the rows must be
// checked even when every operation is legal.
func TestDescribeIllegalText_OnlyStoredRowsAreIllegal_NamesEachRow(t *testing.T) {
	t.Parallel()

	// Given
	rows := storedRowsSession{
		ticket:  StoredTicket{TicketID: "APP-aaaaaa", Title: "a\x1bb"},
		labels:  map[string]string{"area": "a\x1bb"},
		comment: StoredComment{CommentID: "APP-aaaaaa-c111111", TicketID: "APP-aaaaaa", Body: "a\x1bb"},
	}

	// When
	got, err := describeIllegalText(rows, nil, nil)
	// Then
	if err != nil {
		t.Fatalf("describeIllegalText: %v", err)
	}
	for _, place := range []string{"APP-aaaaaa title", `APP-aaaaaa label "area" value`, "APP-aaaaaa-c111111 body"} {
		if !strings.Contains(got, place) {
			t.Errorf("expected %q to be named in %q", place, got)
		}
	}
}
