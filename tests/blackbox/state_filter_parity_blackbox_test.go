//go:build blackbox

package blackbox_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func parseNitStateTransition(t *testing.T, stdout string) (transitioned, skipped []string) {
	t.Helper()
	var res struct {
		TransitionedIDs   []string `json:"transitioned_ids"`
		SkippedClaimedIDs []string `json:"skipped_claimed_ids"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("unmarshal state transition JSON: %v\nstdout=%q", err, stdout)
	}
	return res.TransitionedIDs, res.SkippedClaimedIDs
}

func assertBlackboxTicketState(t *testing.T, nitBin, dir, ticketID, wantState string) {
	t.Helper()
	code, out, errOut := runCLI(t, nitBin, dir, "", "ticket", "show", ticketID)
	if code != 0 || errOut != "" {
		t.Fatalf("ticket show %s failed: code=%d err=%q", ticketID, code, errOut)
	}
	var tv struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(out), &tv); err != nil {
		t.Fatalf("unmarshal ticket show %s: %v", ticketID, err)
	}
	if tv.State != wantState {
		t.Fatalf("ticket %s state = %q, want %q", ticketID, tv.State, wantState)
	}
}

func TestBlackbox_StateCloseCompleted_FilterParity(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given: a workspace with closable parents across parents, priorities, authors, labels, and claim states.
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init: %d %s", code, errOut)
	}

	rootID, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Root", "P1", "", map[string]string{"team": "core"}, false)

	matchParent, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Match Closable", "P1", rootID, map[string]string{"team": "core"}, false)
	matchChild, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Match Child", "P2", matchParent, nil, false)
	if code, _, errOut := runCLI(t, nitBin, dir, `{"closing_reason":"done"}`, "state", "close", matchChild, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: close matchChild: %d %s", code, errOut)
	}

	claimedParent, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Claimed Closable", "P2", rootID, map[string]string{"team": "core"}, true)
	claimedChild, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Claimed Child", "P2", claimedParent, nil, false)
	if code, _, errOut := runCLI(t, nitBin, dir, `{"closing_reason":"done"}`, "state", "close", claimedChild, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: close claimedChild: %d %s", code, errOut)
	}

	bobParent, _ := createBlackboxTicketFull(t, nitBin, dir, "bob", "Bob Closable", "P1", rootID, map[string]string{"team": "core"}, false)
	bobChild, _ := createBlackboxTicketFull(t, nitBin, dir, "bob", "Bob Child", "P2", bobParent, nil, false)
	if code, _, errOut := runCLI(t, nitBin, dir, `{"closing_reason":"done"}`, "state", "close", bobChild, "--author", "bob"); code != 0 {
		t.Fatalf("precondition failed: close bobChild: %d %s", code, errOut)
	}

	rootClosable, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Root Closable", "P3", "", map[string]string{"team": "core"}, false)
	rootClosableChild, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Root Closable Child", "P3", rootClosable, nil, false)
	if code, _, errOut := runCLI(t, nitBin, dir, `{"closing_reason":"done"}`, "state", "close", rootClosableChild, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: close rootClosableChild: %d %s", code, errOut)
	}

	deletedParent, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Deleted Parent", "P2", "", nil, false)
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "ticket", "delete", deletedParent, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: delete parent: %d %s", code, errOut)
	}

	t.Run("nit state close-completed remains unavailable", func(t *testing.T) {
		code, out, errOut := runCLI(t, nitBin, dir, "", "state", "close-completed", "--unclaimed", "--author", "alice")
		if code != 2 || out != "" || !strings.Contains(errOut, "validation_error") {
			t.Fatalf("expected nit state close-completed exit 2 validation_error, got code=%d out=%q err=%q", code, out, errOut)
		}
	})

	t.Run("dry-run with full AND filter composition and redundant ancestors=some", func(t *testing.T) {
		code, out, errOut := runCLI(t, nitpickingBin, dir, "",
			"state", "close-completed",
			"--dry-run",
			"--author", "alice",
			"--label", "team:core",
			"--parent", rootID,
			"--ancestors", "some",
			"--priority", "P1",
			"--priority", "P2",
			"--unclaimed",
			"--created-by", "Alice",
			"--on-claimed", "fail",
		)
		if code != 0 || errOut != "" {
			t.Fatalf("dry-run failed: code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, matchParent) {
			t.Fatalf("expected %s in dry-run output:\n%s", matchParent, out)
		}
		for _, excluded := range []string{claimedParent, bobParent, rootClosable} {
			if strings.Contains(out, excluded) {
				t.Fatalf("did not expect %s in dry-run output:\n%s", excluded, out)
			}
		}
		assertBlackboxTicketState(t, nitBin, dir, matchParent, "open")
	})

	t.Run("dry-run with unclaimed and on-claimed skip succeeds", func(t *testing.T) {
		code, out, errOut := runCLI(t, nitpickingBin, dir, "",
			"state", "close-completed",
			"--dry-run",
			"--author", "alice",
			"--ancestors", "none",
			"--unclaimed",
			"--on-claimed", "skip",
		)
		if code != 0 || errOut != "" {
			t.Fatalf("dry-run failed: code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, rootClosable) || strings.Contains(out, matchParent) {
			t.Fatalf("unexpected ancestors=none dry-run output:\n%s", out)
		}
	})

	t.Run("parent and filter error contracts on dry-run and committed invocations", func(t *testing.T) {
		cases := []struct {
			name     string
			args     []string
			wantCode int
			confirm  bool
		}{
			{name: "invalid parent dry-run", args: []string{"state", "close-completed", "--dry-run", "--author", "alice", "--parent", "bad-id"}, wantCode: 2},
			{name: "empty parent dry-run", args: []string{"state", "close-completed", "--dry-run", "--author", "alice", "--parent", ""}, wantCode: 2},
			{name: "empty created-by dry-run", args: []string{"state", "close-completed", "--dry-run", "--author", "alice", "--created-by", ""}, wantCode: 2},
			{name: "parent with ancestors=none dry-run", args: []string{"state", "close-completed", "--dry-run", "--author", "alice", "--parent", rootID, "--ancestors", "none"}, wantCode: 2},
			{name: "prefix mismatch dry-run", args: []string{"state", "close-completed", "--dry-run", "--author", "alice", "--workspace", dir, "--parent", "OTH-aaaaaa"}, wantCode: 5},
			{name: "missing parent dry-run", args: []string{"state", "close-completed", "--dry-run", "--author", "alice", "--parent", "APP-zzzzzz"}, wantCode: 3},
			{name: "deleted parent dry-run", args: []string{"state", "close-completed", "--dry-run", "--author", "alice", "--parent", deletedParent}, wantCode: 3},
			{name: "parent with ancestors=none committed", args: []string{"state", "close-completed", "--author", "alice", "--parent", rootID, "--ancestors", "none"}, wantCode: 2},
			{name: "prefix mismatch committed", args: []string{"state", "close-completed", "--author", "alice", "--workspace", dir, "--parent", "OTH-aaaaaa"}, wantCode: 5, confirm: true},
			{name: "missing parent committed", args: []string{"state", "close-completed", "--author", "alice", "--parent", "APP-zzzzzz"}, wantCode: 3, confirm: true},
			{name: "deleted parent committed", args: []string{"state", "close-completed", "--author", "alice", "--parent", deletedParent}, wantCode: 3, confirm: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var code int
				var out, errOut string
				if tc.confirm {
					code, out, errOut = runCLIConfirmed(t, nitpickingBin, dir, "", tc.args...)
				} else {
					code, out, errOut = runCLI(t, nitpickingBin, dir, "", tc.args...)
				}
				if code != tc.wantCode || out != "" {
					t.Fatalf("expected exit %d and empty stdout, got code=%d out=%q err=%q", tc.wantCode, code, out, errOut)
				}
			})
		}
	})

	t.Run("excluded flags and duplicate ancestors fail with exit 2", func(t *testing.T) {
		excluded := [][]string{
			{"state", "close-completed", "--dry-run", "--author", "alice", "--descendants", "some"},
			{"state", "close-completed", "--dry-run", "--author", "alice", "--state", "open"},
			{"state", "close-completed", "--dry-run", "--author", "alice", "--claimed"},
			{"state", "close-completed", "--dry-run", "--author", "alice", "--ready"},
			{"state", "close-completed", "--dry-run", "--author", "alice", "--not-ready"},
			{"state", "close-completed", "--dry-run", "--author", "alice", "--root"},
			{"state", "close-completed", "--dry-run", "--author", "alice", "--ancestors", "none", "--ancestors", "some"},
		}
		for _, args := range excluded {
			code, out, _ := runCLI(t, nitpickingBin, dir, "", args...)
			if code != 2 || out != "" {
				t.Errorf("args %v: expected exit 2 and empty stdout, got code=%d out=%q", args, code, out)
			}
		}
	})

	t.Run("committed close-completed with unclaimed and on-claimed fail closes only matching unclaimed ticket", func(t *testing.T) {
		code, out, errOut := runCLIConfirmed(t, nitpickingBin, dir, "",
			"state", "close-completed",
			"--author", "alice",
			"--parent", rootID,
			"--priority", "P1",
			"--priority", "P2",
			"--unclaimed",
			"--created-by", "alice",
			"--on-claimed", "fail",
		)
		if code != 0 {
			t.Fatalf("committed close-completed failed: code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, matchParent) {
			t.Fatalf("expected %s in output:\n%s", matchParent, out)
		}
		assertBlackboxTicketState(t, nitBin, dir, matchParent, "closed")
		assertBlackboxTicketState(t, nitBin, dir, claimedParent, "open")
		assertBlackboxTicketState(t, nitBin, dir, bobParent, "open")
		assertBlackboxTicketState(t, nitBin, dir, rootClosable, "open")
	})

	t.Run("help surface lists parity flags and omits excluded flags", func(t *testing.T) {
		code, out, errOut := runCLI(t, nitpickingBin, dir, "", "state", "close-completed", "--help")
		if code != 0 || errOut != "" {
			t.Fatalf("help failed: code=%d err=%q", code, errOut)
		}
		for _, want := range []string{"--label", "--parent", "--ancestors", "--priority", "--unclaimed", "--created-by", "--on-claimed", "--[no-]dry-run"} {
			if !strings.Contains(out, want) {
				t.Errorf("expected %s in help:\n%s", want, out)
			}
		}
		for _, forbid := range []string{"--descendants", "--state", "--claimed", "--ready", "--not-ready", "--root"} {
			if strings.Contains(out, forbid) {
				t.Errorf("did not expect %s in help:\n%s", forbid, out)
			}
		}
	})
}

func TestBlackbox_StateUndefer_FilterParity(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	setupWorkspace := func(t *testing.T) (dir, parentID, childA, childB, rootDef, claimedDef, deletedParent string) {
		t.Helper()
		dir = t.TempDir()
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
			t.Fatalf("precondition failed: init: %d %s", code, errOut)
		}
		parentID, _ = createBlackboxTicketFull(t, nitBin, dir, "alice", "Parent", "P1", "", nil, false)
		childA, _ = createBlackboxTicketFull(t, nitBin, dir, "alice", "Child A", "P2", parentID, map[string]string{"batch": "one"}, false)
		childB, _ = createBlackboxTicketFull(t, nitBin, dir, "bob", "Child B", "P0", parentID, nil, false)
		rootDef, _ = createBlackboxTicketFull(t, nitBin, dir, "alice", "Root Deferred", "P3", "", nil, false)
		claimedDef, tok := createBlackboxTicketFull(t, nitBin, dir, "alice", "Claimed Deferred", "P4", "", nil, true)
		deletedParent, _ = createBlackboxTicketFull(t, nitBin, dir, "alice", "Deleted Parent", "P2", "", nil, false)

		for _, id := range []string{childA, childB, rootDef} {
			if code, _, errOut := runCLI(t, nitBin, dir, "", "state", "defer", id, "--author", "alice"); code != 0 {
				t.Fatalf("precondition failed: defer %s: %d %s", id, code, errOut)
			}
		}
		if code, _, errOut := runCLI(t, nitBin, dir, "", "state", "defer", claimedDef, "--author", "alice", "--claim-token", tok, "--retain-claim"); code != 0 {
			t.Fatalf("precondition failed: defer claimedDef: %d %s", code, errOut)
		}
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "ticket", "delete", deletedParent, "--author", "alice"); code != 0 {
			t.Fatalf("precondition failed: delete parent: %d %s", code, errOut)
		}
		return dir, parentID, childA, childB, rootDef, claimedDef, deletedParent
	}

	t.Run("every supported filter flag works standalone on both nit and nitpicking", func(t *testing.T) {
		type selectorCase struct {
			name    string
			argsFn  func(parentID string) []string
			wantFn  func(childA, childB, rootDef string) []string
			binName string
		}
		var cases []selectorCase
		for _, binName := range []string{"nit", "nitpicking"} {
			cases = append(cases,
				selectorCase{
					name: binName + "/--label",
					argsFn: func(_ string) []string {
						return []string{"state", "undefer", "--author", "alice", "--label", "batch:one"}
					},
					wantFn:  func(childA, _, _ string) []string { return []string{childA} },
					binName: binName,
				},
				selectorCase{
					name: binName + "/--parent",
					argsFn: func(parentID string) []string {
						return []string{"state", "undefer", "--author", "alice", "--parent", parentID}
					},
					wantFn:  func(childA, childB, _ string) []string { s := []string{childA, childB}; slices.Sort(s); return s },
					binName: binName,
				},
				selectorCase{
					name: binName + "/--ancestors=none",
					argsFn: func(_ string) []string {
						return []string{"state", "undefer", "--author", "alice", "--ancestors", "none", "--on-claimed", "skip"}
					},
					wantFn:  func(_, _, rootDef string) []string { return []string{rootDef} },
					binName: binName,
				},
				selectorCase{
					name: binName + "/--descendants=none",
					argsFn: func(_ string) []string {
						return []string{"state", "undefer", "--author", "alice", "--descendants", "none", "--on-claimed", "skip"}
					},
					wantFn: func(childA, childB, rootDef string) []string {
						s := []string{childA, childB, rootDef}
						slices.Sort(s)
						return s
					},
					binName: binName,
				},
				selectorCase{
					name:    binName + "/--priority",
					argsFn:  func(_ string) []string { return []string{"state", "undefer", "--author", "alice", "--priority", "P0"} },
					wantFn:  func(_, childB, _ string) []string { return []string{childB} },
					binName: binName,
				},
				selectorCase{
					name:   binName + "/--unclaimed",
					argsFn: func(_ string) []string { return []string{"state", "undefer", "--author", "alice", "--unclaimed"} },
					wantFn: func(childA, childB, rootDef string) []string {
						s := []string{childA, childB, rootDef}
						slices.Sort(s)
						return s
					},
					binName: binName,
				},
				selectorCase{
					name: binName + "/--created-by",
					argsFn: func(_ string) []string {
						return []string{"state", "undefer", "--author", "alice", "--created-by", "Bob"}
					},
					wantFn:  func(_, childB, _ string) []string { return []string{childB} },
					binName: binName,
				},
			)
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir, parentID, childA, childB, rootDef, claimedDef, _ := setupWorkspace(t)
				bin := nitBin
				if tc.binName == "nitpicking" {
					bin = nitpickingBin
				}

				code, out, errOut := runCLI(t, bin, dir, "", tc.argsFn(parentID)...)
				if code != 0 || errOut != "" {
					t.Fatalf("%s failed: code=%d err=%q", tc.name, code, errOut)
				}
				want := tc.wantFn(childA, childB, rootDef)
				if tc.binName == "nit" {
					got, _ := parseNitStateTransition(t, out)
					if diff := cmp.Diff(want, got); diff != "" {
						t.Fatalf("transitioned mismatch:\n%s", diff)
					}
				} else {
					for _, id := range want {
						if !strings.Contains(out, id) {
							t.Fatalf("expected %s in nitpicking output:\n%s", id, out)
						}
					}
				}
				for _, id := range want {
					assertBlackboxTicketState(t, nitBin, dir, id, "open")
				}
				assertBlackboxTicketState(t, nitBin, dir, claimedDef, "deferred")
			})
		}
	})

	t.Run("validation, mutual exclusivity, claim flags, excluded flags, and parent errors on both CLIs", func(t *testing.T) {
		dir, parentID, childA, _, _, _, deletedParent := setupWorkspace(t)

		cases := []struct {
			name     string
			args     []string
			wantCode int
		}{
			{name: "neither ticket_id nor filter", args: []string{"state", "undefer", "--author", "alice"}, wantCode: 2},
			{name: "ticket_id and --parent", args: []string{"state", "undefer", childA, "--parent", parentID, "--author", "alice"}, wantCode: 2},
			{name: "ticket_id and empty --parent", args: []string{"state", "undefer", childA, "--parent", "", "--author", "alice"}, wantCode: 2},
			{name: "ticket_id and --unclaimed", args: []string{"state", "undefer", childA, "--unclaimed", "--author", "alice"}, wantCode: 2},
			{name: "ticket_id and --priority", args: []string{"state", "undefer", childA, "--priority", "P2", "--author", "alice"}, wantCode: 2},
			{name: "ticket_id and --ancestors", args: []string{"state", "undefer", childA, "--ancestors", "some", "--author", "alice"}, wantCode: 2},
			{name: "ticket_id and --descendants", args: []string{"state", "undefer", childA, "--descendants", "none", "--author", "alice"}, wantCode: 2},
			{name: "ticket_id and empty --created-by", args: []string{"state", "undefer", childA, "--created-by", "", "--author", "alice"}, wantCode: 2},
			{name: "batch --unclaimed with --claim-token", args: []string{"state", "undefer", "--unclaimed", "--claim-token", "tok", "--author", "alice"}, wantCode: 2},
			{name: "batch --parent with --retain-claim", args: []string{"state", "undefer", "--parent", parentID, "--retain-claim", "--author", "alice"}, wantCode: 2},
			{name: "batch --priority with --no-retain-claim", args: []string{"state", "undefer", "--priority", "P0", "--no-retain-claim", "--author", "alice"}, wantCode: 2},
			{name: "batch --parent with --ancestors=none", args: []string{"state", "undefer", "--parent", parentID, "--ancestors", "none", "--author", "alice"}, wantCode: 2},
			{name: "batch empty --parent", args: []string{"state", "undefer", "--parent", "", "--author", "alice"}, wantCode: 2},
			{name: "batch empty --created-by", args: []string{"state", "undefer", "--created-by", "", "--author", "alice"}, wantCode: 2},
			{name: "batch invalid --parent", args: []string{"state", "undefer", "--parent", "not-an-id", "--author", "alice"}, wantCode: 2},
			{name: "batch prefix mismatch", args: []string{"state", "undefer", "--workspace", dir, "--parent", "OTH-aaaaaa", "--author", "alice"}, wantCode: 5},
			{name: "batch missing parent", args: []string{"state", "undefer", "--parent", "APP-zzzzzz", "--author", "alice"}, wantCode: 3},
			{name: "batch deleted parent", args: []string{"state", "undefer", "--parent", deletedParent, "--author", "alice"}, wantCode: 3},
			{name: "excluded --state", args: []string{"state", "undefer", "--state", "deferred", "--author", "alice"}, wantCode: 2},
			{name: "excluded --claimed", args: []string{"state", "undefer", "--claimed", "--author", "alice"}, wantCode: 2},
			{name: "excluded --ready", args: []string{"state", "undefer", "--ready", "--author", "alice"}, wantCode: 2},
			{name: "excluded --not-ready", args: []string{"state", "undefer", "--not-ready", "--author", "alice"}, wantCode: 2},
			{name: "excluded --root", args: []string{"state", "undefer", "--root", "--author", "alice"}, wantCode: 2},
			{name: "duplicate --ancestors", args: []string{"state", "undefer", "--ancestors", "none", "--ancestors", "some", "--author", "alice"}, wantCode: 2},
			{name: "duplicate --descendants", args: []string{"state", "undefer", "--descendants", "none", "--descendants", "some", "--author", "alice"}, wantCode: 2},
		}

		for _, tc := range cases {
			for _, bin := range []string{nitBin, nitpickingBin} {
				code, out, errOut := runCLI(t, bin, dir, "", tc.args...)
				if code != tc.wantCode || out != "" {
					t.Errorf("%s (%s): expected exit %d and empty stdout, got code=%d out=%q err=%q",
						filepath.Base(bin), tc.name, tc.wantCode, code, out, errOut)
				}
			}
		}
	})

	t.Run("unclaimed with on-claimed fail and skip under cascade", func(t *testing.T) {
		dir := t.TempDir()
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
			t.Fatalf("precondition failed: init: %d %s", code, errOut)
		}
		topID, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Top", "P1", "", map[string]string{"grp": "a"}, false)
		claimedDesc, tok := createBlackboxTicketFull(t, nitBin, dir, "alice", "Claimed Desc", "P2", topID, nil, true)
		grandID, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Grand", "P2", claimedDesc, nil, false)
		for _, id := range []string{topID, grandID} {
			if code, _, errOut := runCLI(t, nitBin, dir, "", "state", "defer", id, "--author", "alice"); code != 0 {
				t.Fatalf("precondition failed: defer %s: %d %s", id, code, errOut)
			}
		}
		if code, _, errOut := runCLI(t, nitBin, dir, "", "state", "defer", claimedDesc, "--author", "alice", "--claim-token", tok, "--retain-claim"); code != 0 {
			t.Fatalf("precondition failed: defer claimedDesc: %d %s", code, errOut)
		}

		// --unclaimed + --cascade + --on-claimed fail -> exit 4 claim_conflict, atomic no-op
		code, out, errOut := runCLI(t, nitBin, dir, "",
			"state", "undefer", "--author", "alice", "--label", "grp:a", "--unclaimed", "--cascade", "--on-claimed", "fail")
		if code != 4 || out != "" || !strings.Contains(errOut, claimedDesc) {
			t.Fatalf("expected exit 4 reporting %s, got code=%d out=%q err=%q", claimedDesc, code, out, errOut)
		}
		assertBlackboxTicketState(t, nitBin, dir, topID, "deferred")

		// --unclaimed + --cascade + --on-claimed skip -> skips claimedDesc, transitions topID
		code, out, errOut = runCLI(t, nitBin, dir, "",
			"state", "undefer", "--author", "alice", "--label", "grp:a", "--unclaimed", "--cascade", "--on-claimed", "skip")
		if code != 0 || errOut != "" {
			t.Fatalf("expected exit 0, got code=%d err=%q", code, errOut)
		}
		gotTrans, gotSkip := parseNitStateTransition(t, out)
		if diff := cmp.Diff([]string{topID}, gotTrans); diff != "" {
			t.Fatalf("transitioned mismatch:\n%s", diff)
		}
		if diff := cmp.Diff([]string{claimedDesc}, gotSkip); diff != "" {
			t.Fatalf("skipped mismatch:\n%s", diff)
		}
		assertBlackboxTicketState(t, nitBin, dir, topID, "open")
		assertBlackboxTicketState(t, nitBin, dir, claimedDesc, "deferred")
		assertBlackboxTicketState(t, nitBin, dir, grandID, "deferred")
	})

	t.Run("help surfaces on both CLIs", func(t *testing.T) {
		for _, bin := range []string{nitBin, nitpickingBin} {
			code, out, errOut := runCLI(t, bin, t.TempDir(), "", "state", "undefer", "--help")
			if code != 0 || errOut != "" {
				t.Fatalf("%s help failed: code=%d err=%q", filepath.Base(bin), code, errOut)
			}
			for _, want := range []string{"--label", "--parent", "--ancestors", "--descendants", "--priority", "--unclaimed", "--created-by"} {
				if !strings.Contains(out, want) {
					t.Errorf("%s help missing %s:\n%s", filepath.Base(bin), want, out)
				}
			}
			for _, forbid := range []string{"--state", "--claimed", "--ready", "--not-ready", "--root"} {
				if strings.Contains(out, forbid) {
					t.Errorf("%s help unexpectedly contains %s:\n%s", filepath.Base(bin), forbid, out)
				}
			}
		}
	})
}

func TestBlackbox_StateFilterParity_DanglingAndCycle(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given: a workspace with a dangling-parent ticket P1 that has a direct child C1 (with closed child),
	// and a 2-node parent_cycle (cycA <-> cycB) with direct child cycChild under cycA (with closed child),
	// plus deferred direct children under P1 and cycA.
	ws1 := t.TempDir()
	ws2 := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, ws1, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init ws1: %d %s", code, errOut)
	}
	willDelete := createBlackboxTicket(t, nitBin, ws1, "WillDelete", "", nil)
	cycA := createBlackboxTicket(t, nitBin, ws1, "CycleA", "", nil)
	cycB := createBlackboxTicket(t, nitBin, ws1, "CycleB", "", nil)

	baseBundle := filepath.Join(t.TempDir(), "base.npb")
	if code, _, errOut := runCLI(t, nitpickingBin, ws1, "", "bundle", "create", baseBundle); code != 0 {
		t.Fatalf("precondition failed: bundle create base: %d %s", code, errOut)
	}
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, ws2, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init ws2: %d %s", code, errOut)
	}
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, ws2, "", "bundle", "restore", baseBundle); code != 0 {
		t.Fatalf("precondition failed: bundle restore ws2: %d %s", code, errOut)
	}

	// ws1: delete willDelete; link cycB -> cycA
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, ws1, "", "ticket", "delete", willDelete, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: delete willDelete: %d %s", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitpickingBin, ws1, "", "ticket", "update", cycB, "--parent", cycA, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: update cycB: %d %s", code, errOut)
	}

	// ws2: create danglingParent under willDelete, plus its closable and deferred direct children,
	// and cycDeferred under cycA BEFORE linking cycA -> cycB and merging.
	danglingParent := createBlackboxTicket(t, nitBin, ws2, "DanglingParent", willDelete, nil)
	dangClosable := createBlackboxTicket(t, nitBin, ws2, "Dang Closable", danglingParent, nil)
	dangClosableChild := createBlackboxTicket(t, nitBin, ws2, "Dang Closable Child", dangClosable, nil)
	if code, _, errOut := runCLI(t, nitBin, ws2, `{"closing_reason":"done"}`, "state", "close", dangClosableChild, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: close dangClosableChild: %d %s", code, errOut)
	}
	dangDeferred := createBlackboxTicket(t, nitBin, ws2, "Dang Deferred", danglingParent, nil)
	if code, _, errOut := runCLI(t, nitBin, ws2, "", "state", "defer", dangDeferred, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: defer dangDeferred: %d %s", code, errOut)
	}
	cycDeferred := createBlackboxTicket(t, nitBin, ws2, "Cyc Deferred", cycA, nil)
	if code, _, errOut := runCLI(t, nitBin, ws2, "", "state", "defer", cycDeferred, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: defer cycDeferred: %d %s", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitpickingBin, ws2, "", "ticket", "update", cycA, "--parent", cycB, "--author", "bob"); code != 0 {
		t.Fatalf("precondition failed: update cycA: %d %s", code, errOut)
	}

	ws2Bundle := filepath.Join(t.TempDir(), "ws2.npb")
	if code, _, errOut := runCLI(t, nitpickingBin, ws2, "", "bundle", "create", ws2Bundle); code != 0 {
		t.Fatalf("precondition failed: bundle create ws2: %d %s", code, errOut)
	}
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, ws1, "", "bundle", "merge", ws2Bundle); code != 0 {
		t.Fatalf("precondition failed: bundle merge: %d %s", code, errOut)
	}

	// state close-completed --dry-run --parent danglingParent matches dangClosable strictly
	code, out, errOut := runCLI(t, nitpickingBin, ws1, "", "state", "close-completed", "--dry-run", "--author", "alice", "--parent", danglingParent, "--ancestors", "some")
	if code != 0 || errOut != "" || !strings.Contains(out, dangClosable) {
		t.Fatalf("close-completed --parent danglingParent failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// state undefer --parent danglingParent matches dangDeferred strictly
	code, out, errOut = runCLI(t, nitBin, ws1, "", "state", "undefer", "--author", "alice", "--parent", danglingParent, "--ancestors", "some")
	if code != 0 || errOut != "" {
		t.Fatalf("undefer --parent danglingParent failed: code=%d err=%q", code, errOut)
	}
	got, _ := parseNitStateTransition(t, out)
	if diff := cmp.Diff([]string{dangDeferred}, got); diff != "" {
		t.Fatalf("undefer danglingParent mismatch:\n%s", diff)
	}

	// state undefer --parent cycA matches cycDeferred strictly
	code, out, errOut = runCLI(t, nitBin, ws1, "", "state", "undefer", "--author", "alice", "--parent", cycA)
	if code != 0 || errOut != "" {
		t.Fatalf("undefer --parent cycA failed: code=%d err=%q", code, errOut)
	}
	got, _ = parseNitStateTransition(t, out)
	if diff := cmp.Diff([]string{cycDeferred}, got); diff != "" {
		t.Fatalf("undefer cycA mismatch:\n%s", diff)
	}
}
