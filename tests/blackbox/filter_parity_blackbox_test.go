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

func createBlackboxTicketFull(
	t *testing.T,
	nitBin, dir, author, title, priority, parent string,
	labels map[string]string,
	claim bool,
) (ticketID, claimToken string) {
	t.Helper()
	payload := map[string]any{"title": title}
	if priority != "" {
		payload["priority"] = priority
	}
	if parent != "" {
		payload["parent"] = parent
	}
	if len(labels) > 0 {
		payload["labels"] = labels
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("precondition failed: marshal payload: %v", err)
	}
	args := []string{"ticket", "create", "--author", author}
	if claim {
		args = append(args, "--claim")
	}
	code, out, errOut := runCLI(t, nitBin, dir, string(raw), args...)
	if code != 0 {
		t.Fatalf("precondition failed: create ticket %q: code=%d err=%q", title, code, errOut)
	}
	var res struct {
		TicketID   string `json:"ticket_id"`
		ClaimToken string `json:"claim_token"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("precondition failed: unmarshal create ticket %q: %v", title, err)
	}
	return res.TicketID, res.ClaimToken
}

func addBlackboxComment(t *testing.T, nitBin, dir, author, ticketID, body string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		t.Fatalf("precondition failed: marshal comment: %v", err)
	}
	code, out, errOut := runCLI(t, nitBin, dir, string(raw), "comment", "add", "--ticket", ticketID, "--author", author)
	if code != 0 {
		t.Fatalf("precondition failed: comment add: code=%d err=%q", code, errOut)
	}
	var res struct {
		CommentID string `json:"comment_id"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("precondition failed: unmarshal comment add: %v", err)
	}
	return res.CommentID
}

func parseNitCommentIDs(t *testing.T, stdout string) []string {
	t.Helper()
	var items []struct {
		Comment struct {
			CommentID string `json:"comment_id"`
		} `json:"comment"`
	}
	if err := json.Unmarshal([]byte(stdout), &items); err != nil {
		t.Fatalf("unmarshal nit comment search: %v\nstdout=%q", err, stdout)
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.Comment.CommentID
	}
	slices.Sort(ids)
	return ids
}

func TestBlackbox_FilterParity_AllSixCommands(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given: a workspace with tickets exercising all filter dimensions across ready, query *, and comment search.
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init: %d %s", code, errOut)
	}

	parentID, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Parent Needle", "P1", "", map[string]string{"team": "core"}, false)
	blockerID, _ := createBlackboxTicketFull(t, nitBin, dir, "bob", "Blocker", "P0", "", nil, false)
	readyHitP1, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Ready Needle P1", "P1", parentID, map[string]string{"team": "core", "env": "prod"}, false)
	readyHitP2, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Ready Needle P2", "P2", parentID, map[string]string{"team": "core", "env": "prod"}, false)
	_, _ = createBlackboxTicketFull(t, nitBin, dir, "bob", "Ready Other Author", "P1", parentID, map[string]string{"team": "core", "env": "prod"}, false)

	blockedHit, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Blocked Needle", "P1", parentID, map[string]string{"team": "core"}, true)
	if code, _, errOut := runCLI(t, nitBin, dir, "", "rel", "add", "--source", blockerID, "--type", "blocks", "--target", blockedHit, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: rel add: %d %s", code, errOut)
	}

	closableHit, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Closable Parent", "P1", parentID, map[string]string{"team": "core"}, false)
	closedChild, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Closed Child", "P2", closableHit, nil, false)
	if code, _, errOut := runCLI(t, nitBin, dir, `{"closing_reason":"done"}`, "state", "close", closedChild, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: close child: %d %s", code, errOut)
	}

	deletedParent, _ := createBlackboxTicketFull(t, nitBin, dir, "alice", "Deleted Parent", "P2", "", nil, false)
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "ticket", "delete", deletedParent, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: delete parent: %d %s", code, errOut)
	}

	hitCommentID := addBlackboxComment(t, nitBin, dir, "bob", readyHitP1, "Shared parity needle")
	_ = addBlackboxComment(t, nitBin, dir, "bob", blockedHit, "Shared parity needle")

	t.Run("ready matches query list --ready identically across shared flags on both CLIs", func(t *testing.T) {
		sharedArgs := []string{
			"--parent", parentID,
			"--ancestors", "some",
			"--priority", "p1",
			"--priority", "2",
			"--label", "team:core",
			"--label", "env:prod",
			"--created-by", "ALICE",
			"--order-by", "priority:asc",
			"--order-by", "ticket_id:asc",
		}

		// When
		codeReady, outReady, errReady := runCLI(t, nitBin, dir, "", append([]string{"ready"}, sharedArgs...)...)
		codeQL, outQL, errQL := runCLI(t, nitBin, dir, "", append([]string{"query", "list", "--ready"}, sharedArgs...)...)
		codeNP, outNP, errNP := runCLI(t, nitpickingBin, dir, "", append([]string{"ready"}, sharedArgs...)...)

		// Then
		if codeReady != 0 || errReady != "" {
			t.Fatalf("nit ready failed: code=%d err=%q", codeReady, errReady)
		}
		if codeQL != 0 || errQL != "" {
			t.Fatalf("nit query list --ready failed: code=%d err=%q", codeQL, errQL)
		}
		if codeNP != 0 || errNP != "" {
			t.Fatalf("nitpicking ready failed: code=%d err=%q", codeNP, errNP)
		}
		if diff := cmp.Diff(outQL, outReady); diff != "" {
			t.Fatalf("nit ready must be observably identical to nit query list --ready:\n%s", diff)
		}
		want := []string{readyHitP1, readyHitP2}
		slices.Sort(want)
		if diff := cmp.Diff(want, parseNitTicketIDs(t, outReady)); diff != "" {
			t.Fatalf("ready IDs mismatch:\n%s", diff)
		}
		if !strings.Contains(outNP, readyHitP1) || !strings.Contains(outNP, readyHitP2) {
			t.Fatalf("nitpicking ready missing expected IDs: %s", outNP)
		}
	})

	t.Run("query blocked filters by parent, ancestors, descendants, priority, claimed, created-by, and label", func(t *testing.T) {
		args := []string{
			"query", "blocked",
			"--parent", parentID,
			"--ancestors", "some",
			"--descendants", "none",
			"--priority", "P1",
			"--claimed",
			"--created-by", "alice",
			"--label", "team:core",
		}

		// When
		codeNit, outNit, errNit := runCLI(t, nitBin, dir, "", args...)
		codeNP, outNP, errNP := runCLI(t, nitpickingBin, dir, "", args...)

		// Then
		if codeNit != 0 || errNit != "" {
			t.Fatalf("nit query blocked failed: code=%d err=%q", codeNit, errNit)
		}
		if codeNP != 0 || errNP != "" {
			t.Fatalf("nitpicking query blocked failed: code=%d err=%q", codeNP, errNP)
		}
		if diff := cmp.Diff([]string{blockedHit}, parseNitTicketIDs(t, outNit)); diff != "" {
			t.Fatalf("nit query blocked IDs mismatch:\n%s", diff)
		}
		if !strings.Contains(outNP, blockedHit) {
			t.Fatalf("nitpicking query blocked missing %s: %s", blockedHit, outNP)
		}
	})

	t.Run("query closable filters by parent, ancestors, priority, unclaimed, created-by, and label", func(t *testing.T) {
		args := []string{
			"query", "closable",
			"--parent", parentID,
			"--ancestors", "some",
			"--priority", "P1",
			"--unclaimed",
			"--created-by", "alice",
			"--label", "team:core",
		}

		// When
		codeNit, outNit, errNit := runCLI(t, nitBin, dir, "", args...)
		codeNP, outNP, errNP := runCLI(t, nitpickingBin, dir, "", args...)

		// Then
		if codeNit != 0 || errNit != "" {
			t.Fatalf("nit query closable failed: code=%d err=%q", codeNit, errNit)
		}
		if codeNP != 0 || errNP != "" {
			t.Fatalf("nitpicking query closable failed: code=%d err=%q", codeNP, errNP)
		}
		if diff := cmp.Diff([]string{closableHit}, parseNitTicketIDs(t, outNit)); diff != "" {
			t.Fatalf("nit query closable IDs mismatch:\n%s", diff)
		}
		if !strings.Contains(outNP, closableHit) {
			t.Fatalf("nitpicking query closable missing %s: %s", closableHit, outNP)
		}
	})

	t.Run("query search composes all ticket filter dimensions", func(t *testing.T) {
		args := []string{
			"query", "search", "Needle",
			"--state", "open",
			"--priority", "P1",
			"--label", "team:core",
			"--parent", parentID,
			"--ancestors", "some",
			"--descendants", "none",
			"--unclaimed",
			"--ready",
			"--created-by", "alice",
		}

		// When
		codeNit, outNit, errNit := runCLI(t, nitBin, dir, "", args...)
		codeNP, outNP, errNP := runCLI(t, nitpickingBin, dir, "", args...)

		// Then
		if codeNit != 0 || errNit != "" {
			t.Fatalf("nit query search failed: code=%d err=%q", codeNit, errNit)
		}
		if codeNP != 0 || errNP != "" {
			t.Fatalf("nitpicking query search failed: code=%d err=%q", codeNP, errNP)
		}
		if diff := cmp.Diff([]string{readyHitP1}, parseNitTicketIDs(t, outNit)); diff != "" {
			t.Fatalf("nit query search IDs mismatch:\n%s", diff)
		}
		if !strings.Contains(outNP, readyHitP1) {
			t.Fatalf("nitpicking query search missing %s: %s", readyHitP1, outNP)
		}
	})

	t.Run("comment search composes comment-specific and ticket-level filters", func(t *testing.T) {
		args := []string{
			"comment", "search", "parity",
			"--comment-author", "BOB",
			"--label", "team:core",
			"--parent", parentID,
			"--ancestors", "some",
			"--descendants", "none",
			"--state", "open",
			"--priority", "P1",
			"--unclaimed",
			"--ready",
			"--created-by", "alice",
		}

		// When
		codeNit, outNit, errNit := runCLI(t, nitBin, dir, "", args...)
		codeNP, outNP, errNP := runCLI(t, nitpickingBin, dir, "", args...)

		// Then
		if codeNit != 0 || errNit != "" {
			t.Fatalf("nit comment search failed: code=%d err=%q", codeNit, errNit)
		}
		if codeNP != 0 || errNP != "" {
			t.Fatalf("nitpicking comment search failed: code=%d err=%q", codeNP, errNP)
		}
		if diff := cmp.Diff([]string{hitCommentID}, parseNitCommentIDs(t, outNit)); diff != "" {
			t.Fatalf("nit comment search IDs mismatch:\n%s", diff)
		}
		if !strings.Contains(outNP, hitCommentID) {
			t.Fatalf("nitpicking comment search missing %s: %s", hitCommentID, outNP)
		}
	})

	t.Run("parent error contracts across all 6 commands: missing, deleted, invalid, prefix_mismatch, and ancestors=none conflict", func(t *testing.T) {
		commands := [][]string{
			{"ready"},
			{"query", "list"},
			{"query", "blocked"},
			{"query", "closable"},
			{"query", "search", "Needle"},
			{"comment", "search", "parity"},
		}

		for _, base := range commands {
			cmdName := strings.Join(base, " ")

			// Missing parent -> exit 3 (not_found)
			for _, bin := range []string{nitBin, nitpickingBin} {
				code, _, _ := runCLI(t, bin, dir, "", append(slices.Clone(base), "--parent", "APP-999999")...)
				if code != 3 {
					t.Errorf("%s (%s) missing --parent: got exit %d, want 3", cmdName, filepath.Base(bin), code)
				}

				// Deleted parent -> exit 3 (not_found)
				code, _, _ = runCLI(t, bin, dir, "", append(slices.Clone(base), "--parent", deletedParent)...)
				if code != 3 {
					t.Errorf("%s (%s) deleted --parent: got exit %d, want 3", cmdName, filepath.Base(bin), code)
				}

				// Invalid parent syntax -> exit 2 (validation_error)
				code, _, _ = runCLI(t, bin, dir, "", append(slices.Clone(base), "--parent", "not-valid")...)
				if code != 2 {
					t.Errorf("%s (%s) invalid --parent: got exit %d, want 2", cmdName, filepath.Base(bin), code)
				}

				// Explicitly empty parent -> exit 2 (validation_error)
				code, _, _ = runCLI(t, bin, dir, "", append(slices.Clone(base), "--parent", "")...)
				if code != 2 {
					t.Errorf("%s (%s) empty --parent: got exit %d, want 2", cmdName, filepath.Base(bin), code)
				}

				// Prefix mismatch -> exit 5 (prefix_mismatch)
				code, _, _ = runCLI(t, bin, dir, "", append(slices.Clone(base), "--prefix", "APP", "--parent", "OTH-999999")...)
				if code != 5 {
					t.Errorf("%s (%s) prefix mismatch --parent: got exit %d, want 5", cmdName, filepath.Base(bin), code)
				}

				// --parent + --ancestors=none -> exit 2 (validation_error)
				code, _, _ = runCLI(t, bin, dir, "", append(slices.Clone(base), "--parent", parentID, "--ancestors", "none")...)
				if code != 2 {
					t.Errorf("%s (%s) --parent + --ancestors=none: got exit %d, want 2", cmdName, filepath.Base(bin), code)
				}

				// --parent + --ancestors=some -> exit 0 (accepted as redundant)
				code, _, errOut := runCLI(t, bin, dir, "", append(slices.Clone(base), "--parent", parentID, "--ancestors", "some")...)
				if code != 0 {
					t.Errorf("%s (%s) --parent + --ancestors=some: got exit %d (err=%q), want 0", cmdName, filepath.Base(bin), code, errOut)
				}
			}
		}
	})

	t.Run("excluded flags fail with exit code 2 on both compiled binaries", func(t *testing.T) {
		excludedCases := [][]string{
			{"ready", "--descendants", "none"},
			{"ready", "--state", "open"},
			{"ready", "--claimed"},
			{"ready", "--ready"},
			{"query", "blocked", "--state", "open"},
			{"query", "blocked", "--not-ready"},
			{"query", "closable", "--descendants", "some"},
			{"query", "closable", "--state", "open"},
			{"query", "search", "Needle", "--root"},
			{"comment", "search", "parity", "--root"},
		}
		for _, args := range excludedCases {
			for _, bin := range []string{nitBin, nitpickingBin} {
				code, out, _ := runCLI(t, bin, dir, "", args...)
				if code != 2 || out != "" {
					t.Errorf("%s %v: expected exit 2 and empty stdout, got code=%d out=%q",
						filepath.Base(bin), args, code, out)
				}
			}
		}
	})
}

func TestBlackbox_FilterParity_ParentDirectChildWithDanglingAndCycle(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given: a workspace with a dangling-parent ticket P1 that has a direct child C1,
	// and a 2-node parent_cycle (cycA <-> cycB) with direct child cycChild under cycA.
	ws1 := t.TempDir()
	ws2 := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, ws1, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init ws1: %d %s", code, errOut)
	}
	willDelete := createBlackboxTicket(t, nitBin, ws1, "WillDelete", "", nil)
	cycA := createBlackboxTicket(t, nitBin, ws1, "CycleA Needle", "", nil)
	cycB := createBlackboxTicket(t, nitBin, ws1, "CycleB Needle", "", nil)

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

	// ws2: create danglingParent under willDelete, and directChild under danglingParent; link cycA -> cycB
	danglingParent := createBlackboxTicket(t, nitBin, ws2, "DanglingParent Needle", willDelete, nil)
	directChild := createBlackboxTicket(t, nitBin, ws2, "DirectChild Needle", danglingParent, nil)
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

	t.Run("query list and query search match direct child of dangling parent strictly", func(t *testing.T) {
		// When
		codeQL, outQL, errQL := runCLI(t, nitBin, ws1, "", "query", "list", "--parent", danglingParent)
		codeQS, outQS, errQS := runCLI(t, nitBin, ws1, "", "query", "search", "Needle", "--parent", danglingParent)

		// Then
		if codeQL != 0 || errQL != "" {
			t.Fatalf("query list failed: code=%d err=%q", codeQL, errQL)
		}
		if codeQS != 0 || errQS != "" {
			t.Fatalf("query search failed: code=%d err=%q", codeQS, errQS)
		}
		if diff := cmp.Diff([]string{directChild}, parseNitTicketIDs(t, outQL)); diff != "" {
			t.Fatalf("query list direct child mismatch:\n%s", diff)
		}
		if diff := cmp.Diff([]string{directChild}, parseNitTicketIDs(t, outQS)); diff != "" {
			t.Fatalf("query search direct child mismatch:\n%s", diff)
		}
	})

	t.Run("query list and query search match direct child of parent_cycle member strictly", func(t *testing.T) {
		// When
		codeQL, outQL, errQL := runCLI(t, nitBin, ws1, "", "query", "list", "--parent", cycA)
		codeQS, outQS, errQS := runCLI(t, nitBin, ws1, "", "query", "search", "Needle", "--parent", cycA)

		// Then
		if codeQL != 0 || errQL != "" {
			t.Fatalf("query list failed: code=%d err=%q", codeQL, errQL)
		}
		if codeQS != 0 || errQS != "" {
			t.Fatalf("query search failed: code=%d err=%q", codeQS, errQS)
		}
		if diff := cmp.Diff([]string{cycB}, parseNitTicketIDs(t, outQL)); diff != "" {
			t.Fatalf("query list cycle direct child mismatch:\n%s", diff)
		}
		if diff := cmp.Diff([]string{cycB}, parseNitTicketIDs(t, outQS)); diff != "" {
			t.Fatalf("query search cycle direct child mismatch:\n%s", diff)
		}
	})
}
