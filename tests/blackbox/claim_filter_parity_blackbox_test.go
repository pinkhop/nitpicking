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

func parseNitClaimReceiptID(t *testing.T, stdout string) (ticketID, claimToken string) {
	t.Helper()
	var rec struct {
		TicketID   string `json:"ticket_id"`
		ClaimToken string `json:"claim_token"`
	}
	if err := json.Unmarshal([]byte(stdout), &rec); err != nil {
		t.Fatalf("unmarshal claim receipt: %v\nstdout=%q", err, stdout)
	}
	return rec.TicketID, rec.ClaimToken
}

func TestBlackbox_ClaimFilterParity_AllThreeCommands(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given: a workspace exercising claim list, claim acquire, and claim next across both CLIs.
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init: %d %s", code, errOut)
	}

	rootAlice, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Root Alice", "P1", "", map[string]string{"team": "core"}, true)
	childAliceP2, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Child Alice P2", "P2", rootAlice, map[string]string{"team": "core", "worker": "agent"}, true)
	childBobP1, _ := createBlackboxTicketFull(t, nitBin, dir, "bob", "Child Bob P1", "P1", rootAlice, map[string]string{"team": "ui"}, true)
	grandAlice, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Grandchild Alice", "P0", childAliceP2, map[string]string{"team": "core"}, true)

	// Unclaimed tickets for claim acquire and claim next.
	readyRoot, _ := createBlackboxTicketFull(t, nitBin, dir, "bob", "Ready Root", "P0", "", map[string]string{"team": "ops"}, false)
	parentOpen, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Parent Open", "P1", "", map[string]string{"team": "core"}, false)
	readyChildAlice, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Ready Child Alice", "P2", parentOpen, map[string]string{"team": "core", "worker": "agent"}, false)
	readyChildBob, _ := createBlackboxTicketFull(t, nitBin, dir, "bob", "Ready Child Bob", "P1", parentOpen, map[string]string{"team": "core", "worker": "agent"}, false)
	deferredChild, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Deferred Child", "P3", parentOpen, map[string]string{"team": "core"}, false)
	if code, _, errOut := runCLI(t, nitBin, dir, "", "state", "defer", deferredChild, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: defer: %d %s", code, errOut)
	}

	deletedParent, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Deleted Parent", "P2", "", nil, false)
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "ticket", "delete", deletedParent, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: delete parent: %d %s", code, errOut)
	}

	t.Run("claim list filters by parent, ancestors, descendants, ready/not-ready, created-by on both CLIs", func(t *testing.T) {
		// Direct children of rootAlice (excludes grandchild).
		code, out, errOut := runCLI(t, nitBin, dir, "", "claim", "list", "--parent", rootAlice, "--ancestors", "some")
		if code != 0 || errOut != "" {
			t.Fatalf("nit claim list failed: code=%d err=%q", code, errOut)
		}
		wantDirectChildren := []string{childBobP1, childAliceP2}
		slices.Sort(wantDirectChildren)
		if diff := cmp.Diff(wantDirectChildren, parseNitTicketIDs(t, out)); diff != "" {
			t.Fatalf("claim list --parent mismatch:\n%s", diff)
		}

		// Narrow by --descendants=some --created-by ALICE --not-ready --label team:core.
		code, out, errOut = runCLI(t, nitBin, dir, "", "claim", "list",
			"--parent", rootAlice, "--descendants", "some", "--created-by", "ALICE", "--not-ready", "--label", "team:core")
		if code != 0 || errOut != "" {
			t.Fatalf("nit claim list combined failed: code=%d err=%q", code, errOut)
		}
		if diff := cmp.Diff([]string{childAliceP2}, parseNitTicketIDs(t, out)); diff != "" {
			t.Fatalf("claim list combined mismatch:\n%s", diff)
		}

		// nitpicking claim list shows matching ID and excludes non-matching IDs.
		code, outNP, errNP := runCLI(t, nitpickingBin, dir, "", "claim", "list",
			"--parent", rootAlice, "--descendants", "some", "--created-by", "ALICE", "--not-ready", "--label", "team:core")
		if code != 0 || errNP != "" {
			t.Fatalf("nitpicking claim list failed: code=%d err=%q", code, errNP)
		}
		if !strings.Contains(outNP, childAliceP2) || strings.Contains(outNP, childBobP1) || strings.Contains(outNP, grandAlice) {
			t.Fatalf("unexpected nitpicking claim list output:\n%s", outNP)
		}

		// --ready returns empty array on claim list because claimed tickets are never ready.
		code, outReady, errReady := runCLI(t, nitBin, dir, "", "claim", "list", "--ready")
		if code != 0 || errReady != "" {
			t.Fatalf("nit claim list --ready failed: code=%d err=%q", code, errReady)
		}
		if diff := cmp.Diff([]string{}, parseNitTicketIDs(t, outReady)); diff != "" {
			t.Fatalf("claim list --ready expected empty:\n%s", diff)
		}

		// --ancestors=none returns only rootAlice.
		code, outAncestors, errAncestors := runCLI(t, nitBin, dir, "", "claim", "list", "--ancestors", "none")
		if code != 0 || errAncestors != "" {
			t.Fatalf("nit claim list --ancestors=none failed: code=%d err=%q", code, errAncestors)
		}
		if diff := cmp.Diff([]string{rootAlice}, parseNitTicketIDs(t, outAncestors)); diff != "" {
			t.Fatalf("claim list --ancestors=none mismatch:\n%s", diff)
		}
	})

	t.Run("claim acquire guardrails, precedence, and no-claim-on-failure on both CLIs", func(t *testing.T) {
		// Failing guardrails fail with exit 2 without creating a claim.
		failingArgs := [][]string{
			{"claim", "acquire", readyChildAlice, "--author", "agent-1", "--parent", rootAlice},
			{"claim", "acquire", readyChildAlice, "--author", "agent-1", "--ancestors", "none"},
			{"claim", "acquire", readyChildAlice, "--author", "agent-1", "--descendants", "some"},
			{"claim", "acquire", readyChildAlice, "--author", "agent-1", "--state", "deferred"},
			{"claim", "acquire", readyChildAlice, "--author", "agent-1", "--priority", "P0"},
			{"claim", "acquire", readyChildAlice, "--author", "agent-1", "--not-ready"},
			{"claim", "acquire", readyChildAlice, "--author", "agent-1", "--created-by", "bob"},
			{"claim", "acquire", readyChildAlice, "--author", "agent-1", "--label", "team:ui"},
			// Guardrail failure takes precedence over claim_conflict on an already-claimed ticket.
			{"claim", "acquire", childAliceP2, "--author", "agent-1", "--ready"},
		}
		for _, args := range failingArgs {
			for _, bin := range []string{nitBin, nitpickingBin} {
				code, out, errOut := runCLI(t, bin, dir, "", args...)
				if code != 2 || out != "" || errOut == "" {
					t.Errorf("%s %v: expected exit 2, got code=%d out=%q err=%q", filepath.Base(bin), args, code, out, errOut)
				}
			}
		}

		// Verify readyChildAlice is still unclaimed.
		code, outList, _ := runCLI(t, nitBin, dir, "", "claim", "list")
		if code != 0 {
			t.Fatalf("claim list failed: %d", code)
		}
		if slices.Contains(parseNitTicketIDs(t, outList), readyChildAlice) {
			t.Fatalf("failed guardrail must not create claim on %s", readyChildAlice)
		}

		// Passing guardrails on an already-claimed ticket returns exit 4 (claim_conflict).
		for _, bin := range []string{nitBin, nitpickingBin} {
			code, _, _ := runCLI(t, bin, dir, "", "claim", "acquire", childAliceP2, "--author", "agent-1", "--not-ready", "--state", "open")
			if code != 4 {
				t.Errorf("%s claim acquire already-claimed with passing guardrails: expected exit 4, got %d", filepath.Base(bin), code)
			}
		}

		// Passing all combined guardrails succeeds on nit, then release; repeat on nitpicking.
		code, outAcq, errAcq := runCLI(t, nitBin, dir, "", "claim", "acquire", readyChildAlice,
			"--author", "agent-1", "--label", "team:core", "--label", "worker:*",
			"--parent", parentOpen, "--ancestors", "some", "--descendants", "none",
			"--state", "open", "--priority", "P2", "--ready", "--created-by", "ALICE")
		if code != 0 || errAcq != "" {
			t.Fatalf("nit claim acquire failed: code=%d err=%q", code, errAcq)
		}
		gotID, tok := parseNitClaimReceiptID(t, outAcq)
		if gotID != readyChildAlice || !strings.HasPrefix(tok, "npt_") {
			t.Fatalf("unexpected receipt: id=%q tok=%q", gotID, tok)
		}
		if code, _, errOut := runCLI(t, nitBin, dir, "", "claim", "release", readyChildAlice, "--claim-token", tok); code != 0 {
			t.Fatalf("precondition failed: release: %d %s", code, errOut)
		}

		code, outNP, errNP := runCLI(t, nitpickingBin, dir, "", "claim", "acquire", deferredChild,
			"--author", "alice", "--parent", parentOpen, "--state", "deferred", "--not-ready", "--created-by", "alice")
		if code != 0 || errNP != "" || !strings.Contains(outNP, deferredChild) || !strings.Contains(outNP, "npt_") {
			t.Fatalf("nitpicking claim acquire failed: code=%d out=%q err=%q", code, outNP, errNP)
		}
	})

	t.Run("claim next filters and no_ready_ticket vs not_found on both CLIs", func(t *testing.T) {
		// No matching ready tickets returns exit 6 (no_ready_ticket) on both CLIs.
		for _, bin := range []string{nitBin, nitpickingBin} {
			code, out, errOut := runCLI(t, bin, dir, "", "claim", "next", "--author", "agent-1", "--parent", parentOpen, "--priority", "P4")
			if code != 6 || out != "" || errOut == "" {
				t.Errorf("%s claim next empty: expected exit 6, got code=%d out=%q err=%q", filepath.Base(bin), code, out, errOut)
			}
		}

		// Filter by --ancestors=none claims readyRoot via nit.
		code, out, errOut := runCLI(t, nitBin, dir, "", "claim", "next", "--author", "agent-1", "--ancestors", "none", "--created-by", "BOB")
		if code != 0 || errOut != "" {
			t.Fatalf("nit claim next --ancestors=none failed: code=%d err=%q", code, errOut)
		}
		gotID, _ := parseNitClaimReceiptID(t, out)
		if gotID != readyRoot {
			t.Fatalf("expected %s, got %s", readyRoot, gotID)
		}

		// Filter by --parent and --priority claims readyChildBob via nitpicking.
		code, outNP, errNP := runCLI(t, nitpickingBin, dir, "", "claim", "next",
			"--author", "alice", "--parent", parentOpen, "--ancestors", "some", "--priority", "P1", "--label", "team:core")
		if code != 0 || errNP != "" || !strings.Contains(outNP, readyChildBob) {
			t.Fatalf("nitpicking claim next failed: code=%d out=%q err=%q", code, outNP, errNP)
		}

		// Remaining ready child under parentOpen is readyChildAlice (P2, alice).
		code, out, errOut = runCLI(t, nitBin, dir, "", "claim", "next",
			"--author", "agent-1", "--parent", parentOpen, "--created-by", "alice")
		if code != 0 || errOut != "" {
			t.Fatalf("nit claim next remaining child failed: code=%d err=%q", code, errOut)
		}
		gotID, _ = parseNitClaimReceiptID(t, out)
		if gotID != readyChildAlice {
			t.Fatalf("expected %s, got %s", readyChildAlice, gotID)
		}
	})

	t.Run("error contracts, prefix mismatch, excluded flags, and help across all 3 commands", func(t *testing.T) {
		errCases := []struct {
			name     string
			args     []string
			wantCode int
		}{
			{"claim list missing parent", []string{"claim", "list", "--parent", "APP-zzzzzz"}, 3},
			{"claim list deleted parent", []string{"claim", "list", "--parent", deletedParent}, 3},
			{"claim list parent prefix mismatch", []string{"claim", "list", "--workspace", dir, "--parent", "OTHER-aaaaaa"}, 5},
			{"claim list parent + ancestors=none", []string{"claim", "list", "--parent", rootAlice, "--ancestors", "none"}, 2},
			{"claim list ready + not-ready", []string{"claim", "list", "--ready", "--not-ready"}, 2},
			{"claim list empty parent", []string{"claim", "list", "--parent", ""}, 2},
			{"claim list empty created-by", []string{"claim", "list", "--created-by", ""}, 2},
			{"claim list excluded --claimed", []string{"claim", "list", "--claimed"}, 2},
			{"claim list excluded --unclaimed", []string{"claim", "list", "--unclaimed"}, 2},
			{"claim list duplicate --ancestors", []string{"claim", "list", "--ancestors", "none", "--ancestors", "some"}, 2},

			{"claim acquire missing target", []string{"claim", "acquire", "APP-zzzzzz", "--author", "alice"}, 3},
			{"claim acquire deleted target", []string{"claim", "acquire", deletedParent, "--author", "alice"}, 3},
			{"claim acquire missing parent", []string{"claim", "acquire", parentOpen, "--author", "alice", "--parent", "APP-zzzzzz"}, 3},
			{"claim acquire deleted parent", []string{"claim", "acquire", parentOpen, "--author", "alice", "--parent", deletedParent}, 3},
			{"claim acquire parent prefix mismatch", []string{"claim", "acquire", parentOpen, "--author", "alice", "--parent", "OTHER-aaaaaa"}, 5},
			{"claim acquire parent + ancestors=none", []string{"claim", "acquire", parentOpen, "--author", "alice", "--parent", rootAlice, "--ancestors", "none"}, 2},
			{"claim acquire ready + not-ready", []string{"claim", "acquire", parentOpen, "--author", "alice", "--ready", "--not-ready"}, 2},
			{"claim acquire excluded --claimed", []string{"claim", "acquire", parentOpen, "--author", "alice", "--claimed"}, 2},
			{"claim acquire excluded --unclaimed", []string{"claim", "acquire", parentOpen, "--author", "alice", "--unclaimed"}, 2},
			{"claim acquire duplicate --descendants", []string{"claim", "acquire", parentOpen, "--author", "alice", "--descendants", "none", "--descendants", "some"}, 2},

			{"claim next missing parent", []string{"claim", "next", "--author", "alice", "--parent", "APP-zzzzzz"}, 3},
			{"claim next deleted parent", []string{"claim", "next", "--author", "alice", "--parent", deletedParent}, 3},
			{"claim next parent prefix mismatch", []string{"claim", "next", "--author", "alice", "--workspace", dir, "--parent", "OTHER-aaaaaa"}, 5},
			{"claim next parent + ancestors=none", []string{"claim", "next", "--author", "alice", "--parent", rootAlice, "--ancestors", "none"}, 2},
			{"claim next excluded --descendants", []string{"claim", "next", "--author", "alice", "--descendants", "none"}, 2},
			{"claim next excluded --state", []string{"claim", "next", "--author", "alice", "--state", "open"}, 2},
			{"claim next excluded --claimed", []string{"claim", "next", "--author", "alice", "--claimed"}, 2},
			{"claim next excluded --unclaimed", []string{"claim", "next", "--author", "alice", "--unclaimed"}, 2},
			{"claim next excluded --ready", []string{"claim", "next", "--author", "alice", "--ready"}, 2},
			{"claim next excluded --not-ready", []string{"claim", "next", "--author", "alice", "--not-ready"}, 2},
			{"claim next duplicate --ancestors", []string{"claim", "next", "--author", "alice", "--ancestors", "none", "--ancestors", "some"}, 2},
		}

		for _, tc := range errCases {
			for _, bin := range []string{nitBin, nitpickingBin} {
				code, out, errOut := runCLI(t, bin, dir, "", tc.args...)
				if code != tc.wantCode || out != "" {
					t.Errorf("%s (%s): want exit %d and empty stdout, got code=%d out=%q err=%q",
						filepath.Base(bin), tc.name, tc.wantCode, code, out, errOut)
				}
				if bin == nitBin && strings.Contains(strings.ToLower(errOut), "nitpicking") {
					t.Errorf("nit leaked nitpicking in error for %s: %q", tc.name, errOut)
				}
			}
		}

		// Verify --help surfaces on both compiled binaries.
		for _, sub := range []string{"list", "acquire", "next"} {
			for _, bin := range []string{nitBin, nitpickingBin} {
				code, out, errOut := runCLI(t, bin, dir, "", "claim", sub, "--help")
				if code != 0 || errOut != "" || !strings.Contains(out, "--parent") || !strings.Contains(out, "--created-by") {
					t.Errorf("%s claim %s --help failed: code=%d err=%q out=%q", filepath.Base(bin), sub, code, errOut, out)
				}
			}
		}
	})
}

func TestBlackbox_ClaimFilterParity_DanglingAndCycle(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given: a workspace with a dangling-parent ticket (danglingParent -> directChild)
	// and a 2-node parent_cycle (cycA <-> cycB) produced via bundle merge.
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

	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, ws1, "", "ticket", "delete", willDelete, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: delete willDelete: %d %s", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitpickingBin, ws1, "", "ticket", "update", cycB, "--parent", cycA, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: update cycB: %d %s", code, errOut)
	}

	danglingParent := createBlackboxTicket(t, nitBin, ws2, "DanglingParent", willDelete, nil)
	directChild := createBlackboxTicket(t, nitBin, ws2, "DirectChild", danglingParent, nil)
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

	// claim next with --parent danglingParent or --parent cycA returns exit 6 (no_ready_ticket), not exit 3 (not_found).
	for _, parentID := range []string{danglingParent, cycA} {
		code, _, _ := runCLI(t, nitBin, ws1, "", "claim", "next", "--author", "agent-1", "--parent", parentID)
		if code != 6 {
			t.Fatalf("claim next --parent %s: expected exit 6 (no_ready_ticket), got %d", parentID, code)
		}
	}

	// danglingParent matches neither --ancestors=none nor --ancestors=some on claim acquire.
	for _, ancestorsMode := range []string{"none", "some"} {
		code, _, _ := runCLI(t, nitBin, ws1, "", "claim", "acquire", danglingParent, "--author", "agent-1", "--ancestors", ancestorsMode)
		if code != 2 {
			t.Fatalf("claim acquire danglingParent --ancestors=%s: expected exit 2, got %d", ancestorsMode, code)
		}
	}

	// claim acquire succeeds with strict --parent on directChild and cycB, plus danglingParent with --descendants=some.
	if code, _, errOut := runCLI(t, nitBin, ws1, "", "claim", "acquire", danglingParent, "--author", "agent-1", "--descendants", "some"); code != 0 {
		t.Fatalf("claim acquire danglingParent --descendants=some failed: code=%d err=%q", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitBin, ws1, "", "claim", "acquire", directChild, "--author", "agent-1", "--parent", danglingParent, "--ancestors", "some", "--descendants", "none"); code != 0 {
		t.Fatalf("claim acquire directChild failed: code=%d err=%q", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitBin, ws1, "", "claim", "acquire", cycB, "--author", "agent-1", "--parent", cycA, "--ancestors", "some", "--descendants", "some"); code != 0 {
		t.Fatalf("claim acquire cycB failed: code=%d err=%q", code, errOut)
	}

	// claim list strictly matches direct children of danglingParent and cycA, and classifies --ancestors/--descendants per NP-e76xdq.
	code, outD, errD := runCLI(t, nitBin, ws1, "", "claim", "list", "--parent", danglingParent)
	if code != 0 || errD != "" {
		t.Fatalf("claim list --parent danglingParent failed: code=%d err=%q", code, errD)
	}
	if diff := cmp.Diff([]string{directChild}, parseNitTicketIDs(t, outD)); diff != "" {
		t.Fatalf("claim list dangling direct child mismatch:\n%s", diff)
	}

	code, outC, errC := runCLI(t, nitBin, ws1, "", "claim", "list", "--parent", cycA)
	if code != 0 || errC != "" {
		t.Fatalf("claim list --parent cycA failed: code=%d err=%q", code, errC)
	}
	if diff := cmp.Diff([]string{cycB}, parseNitTicketIDs(t, outC)); diff != "" {
		t.Fatalf("claim list cycle direct child mismatch:\n%s", diff)
	}

	code, outAncestorsNone, _ := runCLI(t, nitBin, ws1, "", "claim", "list", "--ancestors", "none")
	if code != 0 || len(parseNitTicketIDs(t, outAncestorsNone)) != 0 {
		t.Fatalf("expected empty --ancestors=none on dangling+cycle claims, got code=%d out=%q", code, outAncestorsNone)
	}

	code, outDescNone, _ := runCLI(t, nitBin, ws1, "", "claim", "list", "--descendants", "none")
	if code != 0 {
		t.Fatalf("claim list --descendants=none failed: %d", code)
	}
	if diff := cmp.Diff([]string{directChild}, parseNitTicketIDs(t, outDescNone)); diff != "" {
		t.Fatalf("claim list --descendants=none mismatch:\n%s", diff)
	}
}
