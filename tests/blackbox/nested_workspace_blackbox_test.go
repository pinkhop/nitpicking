//go:build blackbox && !windows

package blackbox_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

func TestBlackbox_WriteFromInsideLockedNestedWorkspace_ReachesTheOuterWorkspace(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	// Given: a ticket in workspace OUTER, and a nested workspace INNER that is locked until the
	// test ends
	outer := t.TempDir()
	inner := filepath.Join(outer, "inner")
	if err := os.Mkdir(inner, 0o750); err != nil {
		t.Fatalf("precondition failed: mkdir: %v", err)
	}
	for dir, prefix := range map[string]string{outer: "OUTER", inner: "INNER"} {
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", prefix); code != 0 {
			t.Fatalf("precondition failed: workspace init %s: code=%d err=%q", prefix, code, errOut)
		}
	}
	code, out, errOut := runCLI(t, nitBin, outer, `{"title":"Outer ticket"}`, "ticket", "create", "--author", "alice")
	if code != 0 {
		t.Fatalf("precondition failed: ticket create: code=%d err=%q", code, errOut)
	}
	var created struct {
		TicketID string `json:"ticket_id"`
	}
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("precondition failed: parse created ticket %q: %v", out, err)
	}
	holder, err := sqlite.OpenConn(filepath.Join(inner, ".np", "replica.npdb"), sqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("precondition failed: open inner database: %v", err)
	}
	defer func() {
		// Closing also rolls back the holder's empty transaction.
		_ = holder.Close()
	}()
	if err := sqlitex.ExecuteTransient(holder, `BEGIN IMMEDIATE;`, nil); err != nil {
		t.Fatalf("precondition failed: lock inner workspace: %v", err)
	}

	// When
	gotCode, _, gotErrOut := runCLI(t, nitBin, inner, `{"body":"From the nested directory"}`, "comment", "add", created.TicketID, "--author", "alice")

	// Then
	if gotCode != 0 {
		t.Errorf("expected the write to skip the locked workspace, got code=%d err=%q", gotCode, gotErrOut)
	}
}
