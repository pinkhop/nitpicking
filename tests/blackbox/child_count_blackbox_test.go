//go:build blackbox

package blackbox_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestBlackbox_ChildCount_SummariesAndPipedRowsMatchTicketShow(t *testing.T) {
	t.Parallel()

	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given: "Needle" in every title, so that query search can match every ticket, and
	// "container" only in parents, so that it can also match parents without their children.
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init: %d %s", code, errOut)
	}
	closeTicket := func(id string) {
		t.Helper()
		if code, _, errOut := runCLI(t, nitBin, dir, `{"closing_reason":"done"}`, "state", "close", id, "--author", "agent-1"); code != 0 {
			t.Fatalf("precondition failed: close %s: %d %s", id, code, errOut)
		}
	}
	leaf := createBlackboxTicket(t, nitBin, dir, "Needle leaf", "", nil)
	openParent := createBlackboxTicket(t, nitBin, dir, "Needle open parent", "", nil)
	openChild := createBlackboxTicket(t, nitBin, dir, "Needle open child", openParent, nil)
	closedSibling := createBlackboxTicket(t, nitBin, dir, "Needle closed sibling", openParent, nil)
	closeTicket(closedSibling)
	closableParent := createBlackboxTicket(t, nitBin, dir, "Needle closable container", "", nil)
	closableChild := createBlackboxTicket(t, nitBin, dir, "Needle closable child", closableParent, nil)
	closeTicket(closableChild)
	closedParent := createBlackboxTicket(t, nitBin, dir, "Needle closed container", "", nil)
	closedChild := createBlackboxTicket(t, nitBin, dir, "Needle closed child", closedParent, nil)
	closeTicket(closedChild)
	closeTicket(closedParent)
	deferredParent := createBlackboxTicket(t, nitBin, dir, "Needle deferred container", "", nil)
	deferredsChild := createBlackboxTicket(t, nitBin, dir, "Needle child of deferred", deferredParent, nil)
	closeTicket(deferredsChild)
	if code, _, errOut := runCLI(t, nitBin, dir, "", "state", "defer", deferredParent, "--author", "agent-1"); code != 0 {
		t.Fatalf("precondition failed: defer: %d %s", code, errOut)
	}
	formerParent := createBlackboxTicket(t, nitBin, dir, "Needle former parent", "", nil)
	deletedChild := createBlackboxTicket(t, nitBin, dir, "Needle deleted child", formerParent, nil)
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "ticket", "delete", deletedChild, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: delete: %d %s", code, errOut)
	}

	everyTicket := map[string]int{
		leaf: 0, openParent: 2, openChild: 0, closedSibling: 0, closableParent: 1, closableChild: 0,
		closedParent: 1, closedChild: 0, deferredParent: 1, deferredsChild: 0, formerParent: 0,
	}
	shown := make(map[string]int, len(everyTicket))
	for id := range everyTicket {
		code, out, errOut := runCLI(t, nitBin, dir, "", "ticket", "show", id)
		if code != 0 {
			t.Fatalf("precondition failed: show %s: %d %s", id, code, errOut)
		}
		var ticket struct {
			ChildCount int `json:"child_count"`
		}
		if err := json.Unmarshal([]byte(out), &ticket); err != nil {
			t.Fatalf("precondition failed: unmarshal %s: %v", out, err)
		}
		shown[id] = ticket.ChildCount
	}
	if diff := cmp.Diff(everyTicket, shown); diff != "" {
		t.Fatalf("precondition failed: ticket show child_count mismatch (-want +got):\n%s", diff)
	}
	shownFor := func(ids ...string) map[string]int {
		counts := make(map[string]int, len(ids))
		for _, id := range ids {
			counts[id] = shown[id]
		}
		return counts
	}

	nitCases := []struct {
		args []string
		want map[string]int
	}{
		{[]string{"query", "list"}, shown},
		{[]string{"query", "search", "Needle"}, shown},
		{[]string{"query", "search", "container"}, shownFor(closableParent, closedParent, deferredParent)},
		{[]string{"query", "closable"}, shownFor(closableParent)},
		{[]string{"ready"}, shownFor(leaf, openChild, formerParent)},
		{[]string{"rel", "graph", "--include-closed"}, shown},
		{[]string{"rel", "graph"}, shownFor(leaf, openParent, openChild, closableParent, deferredParent, formerParent)},
	}
	for _, tc := range nitCases {
		t.Run("nit "+strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()

			// When
			code, out, errOut := runCLI(t, nitBin, dir, "", tc.args...)

			// Then
			if code != 0 {
				t.Fatalf("code=%d err=%q", code, errOut)
			}
			type summary struct {
				TicketID   string `json:"ticket_id"`
				ChildCount *int   `json:"child_count"`
			}
			var summaries []summary
			if tc.args[0] == "rel" {
				var graph struct {
					Nodes []summary `json:"nodes"`
				}
				if err := json.Unmarshal([]byte(out), &graph); err != nil {
					t.Fatalf("unmarshal graph: %v\n%s", err, out)
				}
				summaries = graph.Nodes
			} else if err := json.Unmarshal([]byte(out), &summaries); err != nil {
				t.Fatalf("unmarshal summaries: %v\n%s", err, out)
			}
			got := make(map[string]int, len(summaries))
			for _, s := range summaries {
				if s.ChildCount == nil {
					t.Fatalf("summary of %s has no child_count: %s", s.TicketID, out)
				}
				got[s.TicketID] = *s.ChildCount
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("child_count mismatch (-want +got):\n%s", diff)
			}
		})
	}

	pipedCases := []struct {
		args       []string
		fieldCount int
		want       map[string]int
	}{
		{[]string{"query", "list"}, 7, shown},
		{[]string{"query", "search", "Needle"}, 9, shown},
		{[]string{"query", "closable"}, 7, shownFor(closableParent)},
	}
	for _, tc := range pipedCases {
		t.Run("nitpicking "+strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()

			// When
			code, out, errOut := runCLI(t, nitpickingBin, dir, "", tc.args...)

			// Then
			if code != 0 {
				t.Fatalf("code=%d err=%q", code, errOut)
			}
			want := make(map[string]string, len(tc.want))
			for id, count := range tc.want {
				want[id] = strconv.FormatBool(count > 0)
			}
			got := make(map[string]string)
			for line := range strings.Lines(out) {
				fields := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
				if len(fields) != tc.fieldCount {
					t.Fatalf("expected %d fields, got %q", tc.fieldCount, fields)
				}
				if title := fields[tc.fieldCount-1]; !strings.HasPrefix(title, "Needle ") {
					t.Errorf("expected the title last, got %q", fields)
				}
				got[fields[0]] = fields[5]
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("children field mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
