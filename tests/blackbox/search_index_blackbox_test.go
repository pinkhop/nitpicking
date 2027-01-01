//go:build blackbox && !windows

package blackbox_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

func TestBlackbox_DamagedSearchIndex_DoctorReportsAndFixRepairs(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	// Given: a ticket whose text spans several index blocks, in an index that has lost the
	// rows that locate a word's block.
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: workspace init: code=%d err=%q", code, errOut)
	}
	var description strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&description, "w%04d ", i)
	}
	code, out, errOut := runCLI(t, nitBin, dir, `{"title":"Long","description":"`+description.String()+`"}`, "ticket", "create", "--author", "alice")
	if code != 0 {
		t.Fatalf("precondition failed: ticket create: code=%d out=%q err=%q", code, out, errOut)
	}
	search := func() []string {
		t.Helper()
		code, out, errOut := runCLI(t, nitBin, dir, "", "query", "search", "w2999")
		if code != 0 {
			t.Fatalf("query search: code=%d err=%q", code, errOut)
		}
		return parseNitTicketIDs(t, out)
	}
	wantFound := search()
	if len(wantFound) != 1 {
		t.Fatalf("precondition failed: expected one match, got %v", wantFound)
	}
	conn, err := sqlite.OpenConn(filepath.Join(dir, ".np", "replica.npdb"), sqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("precondition failed: open database: %v", err)
	}
	execErr := sqlitex.ExecuteTransient(conn, `DELETE FROM tickets_fts_idx;`, nil)
	if closeErr := conn.Close(); execErr != nil || closeErr != nil {
		t.Fatalf("precondition failed: damage index: exec=%v close=%v", execErr, closeErr)
	}
	if found := search(); len(found) != 0 {
		t.Fatalf("precondition failed: expected the damage to hide the ticket, got %v", found)
	}

	// When
	_, damagedReport, _ := runCLI(t, nitBin, dir, "", "workspace", "doctor")
	fixCode, _, fixErrOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "fix", "search_index", "--author", "alice")
	_, repairedReport, _ := runCLI(t, nitBin, dir, "", "workspace", "doctor")

	// Then
	if !strings.Contains(damagedReport, `"healthy":false`) || !strings.Contains(damagedReport, `"check_id":"search_index"`) {
		t.Errorf("expected doctor to report the damaged index, got %s", damagedReport)
	}
	if fixCode != 0 {
		t.Fatalf("workspace fix: code=%d err=%q", fixCode, fixErrOut)
	}
	if found := search(); !slices.Equal(found, wantFound) {
		t.Errorf("expected search to find %v again, got %v", wantFound, found)
	}
	if !strings.Contains(repairedReport, `"healthy":true`) {
		t.Errorf("expected a healthy workspace after the fix, got %s", repairedReport)
	}
}
