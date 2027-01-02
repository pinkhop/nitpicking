//go:build blackbox

package blackbox_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// seedBlackboxForgedWorkspace creates an APP workspace that holds the given operations as they
// are. The storage adapter signs text without validating it, so the result is what someone who
// forges a database could produce.
func seedBlackboxForgedWorkspace(t *testing.T, ops ...crdt.Operation) string {
	t.Helper()
	dir := t.TempDir()
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-1", make([]byte, 32))
	if err != nil {
		t.Fatalf("precondition failed: init workspace: %v", err)
	}
	err = store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	})
	if err != nil {
		t.Fatalf("precondition failed: forge operations: %v", err)
	}
	return dir
}

func blackboxOperation(ordinal uint64, author string, opType crdt.OpType, payload crdt.Payload) crdt.Operation {
	op := crdt.Operation{
		OpID:       "op-" + string(rune('0'+ordinal)),
		ReplicaID:  "rep-1",
		HLC:        crdt.HLC{PhysicalMS: 1_700_000_000_000 + ordinal},
		WallTimeMS: 1_700_000_000_000 + ordinal,
		Author:     author,
		TicketID:   "APP-aaaaaa",
		OpType:     opType,
		Payload:    payload,
	}
	if opType != crdt.OpTicketCreate {
		op.CausalParent = new("op-1")
	}
	return op
}

func TestBlackbox_ForgedText_BothExecutablesFailWithoutShowingIt(t *testing.T) {
	create := func(author string, payload crdt.Payload) crdt.Operation {
		payload.Priority = crdt.PriorityP2
		payload.State = crdt.StateOpen
		return blackboxOperation(1, author, crdt.OpTicketCreate, payload)
	}
	valid := create("alice", crdt.Payload{Title: "Valid"})
	show := []string{"ticket", "show", "APP-aaaaaa"}

	cases := []struct {
		name      string
		ops       []crdt.Operation
		args      []string
		character string
		place     string
	}{
		{"title", []crdt.Operation{create("alice", crdt.Payload{Title: "a\x1b]52;c;AAAA\x07b"})}, show, "\x1b", "APP-aaaaaa title"},
		{"title in a list", []crdt.Operation{create("alice", crdt.Payload{Title: "a\u009b2Jb"})}, []string{"query", "list"}, "\u009b", "APP-aaaaaa title"},
		{"author", []crdt.Operation{create("al\x7fice", crdt.Payload{Title: "Forged"})}, show, "\x7f", "APP-aaaaaa author"},
		{"description", []crdt.Operation{create("alice", crdt.Payload{Title: "Forged", Description: "a\x1b[2Jb"})}, show, "\x1b", "APP-aaaaaa description"},
		{"acceptance criteria", []crdt.Operation{create("alice", crdt.Payload{Title: "Forged", AcceptanceCriteria: "a\u009b2Jb"})}, show, "\u009b", "APP-aaaaaa acceptance_criteria"},
		{
			"label value",
			[]crdt.Operation{valid, blackboxOperation(2, "alice", crdt.OpLabelSet, crdt.Payload{LabelKey: "area", LabelValue: "a\x1b[2Jb"})},
			[]string{"label", "list"},
			"\x1b", "value",
		},
		{
			"comment body",
			[]crdt.Operation{valid, blackboxOperation(2, "alice", crdt.OpCommentAdd, crdt.Payload{CommentID: "APP-aaaaaa-c111111", CommentBody: "a\x1b[2Jb"})},
			[]string{"comment", "show", "APP-aaaaaa-c111111"},
			"\x1b", "APP-aaaaaa-c111111 body",
		},
		{
			"history",
			[]crdt.Operation{valid, blackboxOperation(2, "al\x1bice", crdt.OpStateSet, crdt.Payload{State: crdt.StateDeferred})},
			[]string{"ticket", "history", "APP-aaaaaa"},
			"\x1b", "APP-aaaaaa state_set author",
		},
	}
	for _, tc := range cases {
		for _, executable := range []string{"nit", "nitpicking"} {
			t.Run(tc.name+" in "+executable, func(t *testing.T) {
				// Given
				dir := seedBlackboxForgedWorkspace(t, tc.ops...)

				// When: the output is piped, so that the human-facing CLI prints stored text verbatim.
				code, stdout, stderr := runCLI(t, binPath(t, executable), dir, "", tc.args...)

				// Then
				if code != 1 || stdout != "" {
					t.Errorf("expected exit 1 and empty stdout, got code=%d stdout=%q", code, stdout)
				}
				if strings.Contains(stderr, tc.character) {
					t.Errorf("stderr shows a forged character: %q", stderr)
				}
				if !strings.Contains(stderr, tc.place) || !strings.Contains(stderr, "workspace doctor") {
					t.Errorf("expected stderr to name %q and workspace doctor, got %q", tc.place, stderr)
				}
				if executable == "nit" {
					assertBlackboxNitError(t, code, stdout, stderr, 1, "storage_error")
				}
			})
		}
	}
}

func TestBlackbox_ForgedText_NitDoctorReportsTicketAndField(t *testing.T) {
	// Given
	dir := seedBlackboxForgedWorkspace(t, blackboxOperation(1, "alice", crdt.OpTicketCreate,
		crdt.Payload{Title: "a\u009b2Jb", Priority: crdt.PriorityP2, State: crdt.StateOpen}))

	// When
	code, stdout, stderr := runCLI(t, binPath(t, "nit"), dir, "", "workspace", "doctor")

	// Then
	if code != 0 || stderr != "" {
		t.Fatalf("expected exit 0 and empty stderr, got code=%d stderr=%q", code, stderr)
	}
	var report struct {
		Healthy  bool `json:"healthy"`
		Findings []struct {
			CheckID   string   `json:"check_id"`
			Severity  string   `json:"severity"`
			TicketIDs []string `json:"ticket_ids"`
			Message   string   `json:"message"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("stdout is not valid JSON (%v): %q", err, stdout)
	}
	if report.Healthy || len(report.Findings) != 1 {
		t.Fatalf("expected an unhealthy report with one finding, got %q", stdout)
	}
	finding := report.Findings[0]
	if finding.CheckID != "workspace_integrity" || finding.Severity != "error" || len(finding.TicketIDs) != 0 || !strings.Contains(finding.Message, "APP-aaaaaa title") {
		t.Errorf("unexpected finding: %+v", finding)
	}
	if strings.Contains(stdout, "\u009b") || strings.Contains(stdout, "nitpicking") {
		t.Errorf("stdout shows the forged character or names the other CLI: %q", stdout)
	}
}

func TestBlackbox_ForgedText_NitpickingDoctorReportsTicketAndField(t *testing.T) {
	// Given
	dir := seedBlackboxForgedWorkspace(t, blackboxOperation(1, "alice", crdt.OpTicketCreate,
		crdt.Payload{Title: "a\x1b[2Jb", Priority: crdt.PriorityP2, State: crdt.StateOpen}))

	// When
	code, stdout, stderr := runCLI(t, binPath(t, "nitpicking"), dir, "", "workspace", "doctor")

	// Then
	if code != 0 || stderr != "" {
		t.Fatalf("expected exit 0 and empty stderr, got code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "workspace_integrity") || !strings.Contains(stdout, "APP-aaaaaa title") {
		t.Errorf("expected stdout to name the check, the ticket, and the field, got %q", stdout)
	}
	if strings.Contains(stdout, "\x1b") {
		t.Errorf("stdout shows the forged character: %q", stdout)
	}
}

func TestBlackbox_LegalInvisibleText_NitpickingPipesItVerbatim(t *testing.T) {
	// Given: characters that a terminal may hide or obey, but that NPB1-TYPE-001 allows.
	const title = "Override \u202e emoji \U0001F469\u200d\U0001F4BB hebrew \u05e9\u05dc\u05d5\u05dd"
	dir := seedBlackboxForgedWorkspace(t, blackboxOperation(1, "alice", crdt.OpTicketCreate,
		crdt.Payload{Title: title, Description: "one\ntwo", Priority: crdt.PriorityP2, State: crdt.StateOpen}))

	// When
	code, stdout, stderr := runCLI(t, binPath(t, "nitpicking"), dir, "", "ticket", "show", "APP-aaaaaa")

	// Then
	if code != 0 || stderr != "" || !strings.Contains(stdout, title) {
		t.Errorf("expected the verbatim title, got code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}
