//go:build boundary

package sqlite

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// TestBuildTicketFilterSQL_KnownTickets_AreLookedUpByID covers queries limited to claimed
// tickets or to text matches. Using any other index would visit every closed ticket that has,
// for example, the wanted priority, which no result or integrity check reveals.
func TestBuildTicketFilterSQL_KnownTickets_AreLookedUpByID(t *testing.T) {
	claimed := new(true)
	matchedIDs := make([]string, ticketQueryChunkLen)
	for i := range matchedIDs {
		matchedIDs[i] = fmt.Sprintf("APP-%06d", i)
	}
	filters := map[string]core.TicketQuery{
		"no other filter":  {},
		"state":            {States: []crdt.State{crdt.StateClosed}},
		"priority":         {Priorities: []crdt.Priority{crdt.PriorityP1}},
		"author":           {CreatedByLower: new("alice")},
		"parent":           {ParentID: new("APP-000001")},
		"no ancestors":     {Ancestors: core.PresenceNone},
		"some ancestors":   {Ancestors: core.PresenceSome},
		"some descendants": {Descendants: core.PresenceSome},
		"label":            {Labels: []core.LabelPredicate{{KeyLower: "area", Value: new("storage")}}},
	}

	for name, filter := range filters {
		for _, source := range []string{"claimed", "text matches"} {
			t.Run(source+"/"+name, func(t *testing.T) {
				// Given: an empty database, for which SQLite has no statistics, as in a workspace
				conn, err := sqlite.OpenConn(filepath.Join(t.TempDir(), "plan.db"), sqlite.OpenReadWrite|sqlite.OpenCreate)
				if err != nil {
					t.Fatalf("given OpenConn: %v", err)
				}
				defer func() { _ = conn.Close() }() // Nothing is left to save.
				for _, statement := range schemaDDL {
					if err := sqlitex.ExecuteTransient(conn, statement, nil); err != nil {
						t.Fatalf("given schema: %v", err)
					}
				}
				var clauses []string
				var args []any
				if source == "claimed" {
					filter := filter // The other source must not see this change.
					filter.Claimed = claimed
					clauses, args = buildTicketFilterSQL(filter, "", nil)
				} else {
					clauses, args = buildTicketFilterSQL(filter, fmt.Sprintf(`t.ticket_id IN (%s)`, placeholders(len(matchedIDs))), stringSliceArgs(matchedIDs))
				}

				// When
				var ticketSteps []string
				err = sqlitex.ExecuteTransient(conn, `EXPLAIN QUERY PLAN SELECT * FROM tickets t WHERE `+strings.Join(clauses, ` AND `)+` ORDER BY t.ticket_id ASC;`, &sqlitex.ExecOptions{
					Args: args,
					ResultFunc: func(stmt *sqlite.Stmt) error {
						step := stmt.ColumnText(3)
						if words := strings.Fields(step); len(words) > 1 && slices.Contains([]string{"SCAN", "SEARCH"}, words[0]) && words[1] == "t" {
							ticketSteps = append(ticketSteps, step)
						}
						return nil
					},
				})
				// Then
				if err != nil {
					t.Fatalf("explain: %v", err)
				}
				want := []string{"SEARCH t USING INDEX sqlite_autoindex_tickets_1 (ticket_id=?)"}
				if diff := cmp.Diff(want, ticketSteps); diff != "" {
					t.Errorf("how SQLite reads tickets (-want +got):\n%s", diff)
				}
			})
		}
	}
}
