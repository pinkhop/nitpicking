//go:build blackbox && !windows

package blackbox_test

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestBlackbox_QueryTally_CommentCounts(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")
	dir := t.TempDir()

	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("workspace init failed: code=%d err=%q", code, errOut)
	}

	type tallyPayload struct {
		Total   int `json:"total"`
		ByState struct {
			Open     int `json:"open"`
			Deferred int `json:"deferred"`
			Closed   int `json:"closed"`
		} `json:"by_state"`
		Ready    int `json:"ready"`
		Claimed  int `json:"claimed"`
		Comments struct {
			Total   int `json:"total"`
			ByState struct {
				Open     int `json:"open"`
				Deferred int `json:"deferred"`
				Closed   int `json:"closed"`
			} `json:"by_state"`
		} `json:"comments"`
		ReasonsNotReady map[string]int `json:"reasons_not_ready"`
	}

	readTally := func() tallyPayload {
		t.Helper()
		code, out, errOut := runCLI(t, nitBin, dir, "", "query", "tally")
		if code != 0 || errOut != "" {
			t.Fatalf("nit query tally failed: code=%d out=%q err=%q", code, out, errOut)
		}
		var p tallyPayload
		if err := json.Unmarshal([]byte(out), &p); err != nil {
			t.Fatalf("unmarshal nit query tally: %v (raw: %q)", err, out)
		}
		if gotSum := p.Comments.ByState.Open + p.Comments.ByState.Deferred + p.Comments.ByState.Closed; p.Comments.Total != gotSum {
			t.Fatalf("invariant failed: comments.total=%d != sum(%d)", p.Comments.Total, gotSum)
		}
		return p
	}

	// Empty workspace: all comment counts report 0.
	empty := readTally()
	if empty.Total != 0 || empty.Comments.Total != 0 || empty.Comments.ByState.Open != 0 || empty.Comments.ByState.Deferred != 0 || empty.Comments.ByState.Closed != 0 {
		t.Fatalf("expected all zeros on empty workspace, got %+v", empty)
	}
	if code, out, errOut := runCLI(t, nitpickingBin, dir, "", "query", "tally"); code != 0 || errOut != "" {
		t.Fatalf("nitpicking query tally (empty) failed: code=%d out=%q err=%q", code, out, errOut)
	} else {
		for _, want := range []string{"Comments (0 total)", "open: 0", "deferred: 0", "closed: 0"} {
			if !strings.Contains(out, want) {
				t.Fatalf("expected %q in empty nitpicking query tally output:\n%s", want, out)
			}
		}
	}

	createTicket := func(title string) string {
		t.Helper()
		code, out, errOut := runCLI(t, nitBin, dir, `{"title":"`+title+`"}`, "ticket", "create", "--author", "agent-1")
		if code != 0 {
			t.Fatalf("ticket create %q failed: code=%d err=%q", title, code, errOut)
		}
		var res map[string]any
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("unmarshal create: %v", err)
		}
		id, ok := res["ticket_id"].(string)
		if !ok || id == "" {
			t.Fatalf("missing ticket_id in %v", res)
		}
		return id
	}
	addComment := func(tid, body string) {
		t.Helper()
		if code, _, errOut := runCLI(t, nitBin, dir, `{"body":"`+body+`"}`, "comment", "add", tid, "--author", "agent-1"); code != 0 {
			t.Fatalf("comment add on %s failed: code=%d err=%q", tid, code, errOut)
		}
	}

	openID := createTicket("Open ticket")
	deferredID := createTicket("Deferred ticket")
	closedID := createTicket("Closed ticket")
	deletedID := createTicket("Deleted ticket")

	addComment(openID, "Open note 1")
	addComment(openID, "Open note 2")
	addComment(deferredID, "Deferred note 1")
	addComment(closedID, "Closed note 1")
	addComment(deletedID, "Deleted note 1")

	// Before transitions or deletion, all 5 comments belong to open tickets.
	before := readTally()
	if before.Comments.Total != 5 || before.Comments.ByState.Open != 5 || before.Comments.ByState.Deferred != 0 || before.Comments.ByState.Closed != 0 {
		t.Fatalf("unexpected comments before transitions: %+v", before.Comments)
	}

	// State transitions move comment counts to the owning ticket's new state.
	if code, _, errOut := runCLI(t, nitBin, dir, "", "state", "defer", deferredID, "--author", "agent-1"); code != 0 {
		t.Fatalf("state defer failed: code=%d err=%q", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitBin, dir, `{"closing_reason":"Done"}`, "state", "close", closedID, "--author", "agent-1"); code != 0 {
		t.Fatalf("state close failed: code=%d err=%q", code, errOut)
	}

	afterTransition := readTally()
	if afterTransition.Comments.Total != 6 || afterTransition.Comments.ByState.Open != 3 || afterTransition.Comments.ByState.Deferred != 1 || afterTransition.Comments.ByState.Closed != 2 {
		t.Fatalf("unexpected comments after transitions (state close appends closing reason comment): %+v", afterTransition.Comments)
	}

	// Deleting a ticket excludes its comments from both total and by_state counts.
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "ticket", "delete", deletedID, "--children", "detach", "--author", "human-1"); code != 0 {
		t.Fatalf("ticket delete failed: code=%d err=%q", code, errOut)
	}

	afterDelete := readTally()
	if afterDelete.Total != 3 || afterDelete.ByState.Open != 1 || afterDelete.ByState.Deferred != 1 || afterDelete.ByState.Closed != 1 {
		t.Fatalf("unexpected ticket counts after delete: %+v", afterDelete)
	}
	if afterDelete.Comments.Total != 5 || afterDelete.Comments.ByState.Open != 2 || afterDelete.Comments.ByState.Deferred != 1 || afterDelete.Comments.ByState.Closed != 2 {
		t.Fatalf("unexpected comments after delete: %+v", afterDelete.Comments)
	}
	if len(afterDelete.ReasonsNotReady) != 12 {
		t.Fatalf("expected 12 reasons_not_ready keys, got %d", len(afterDelete.ReasonsNotReady))
	}

	// nitpicking query tally renders total and by-state comment counts.
	if code, out, errOut := runCLI(t, nitpickingBin, dir, "", "query", "tally"); code != 0 || errOut != "" {
		t.Fatalf("nitpicking query tally failed: code=%d out=%q err=%q", code, out, errOut)
	} else {
		for _, want := range []string{"Comments (5 total)", "open: 2", "deferred: 1", "closed: 2"} {
			if !strings.Contains(out, want) {
				t.Fatalf("expected %q in nitpicking query tally output:\n%s", want, out)
			}
		}
	}
}
