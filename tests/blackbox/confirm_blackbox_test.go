//go:build blackbox && !windows

package blackbox_test

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readOptionalFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- test reads temp workspace db file
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func seedBlackboxWorkspace(t *testing.T, nitpickingBin, nitBin string) (dir, parentID, childID, bundlePath string) {
	t.Helper()
	dir = t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: workspace init: code=%d err=%q", code, errOut)
	}

	code, out, errOut := runCLI(t, nitBin, dir, `{"title":"Parent","priority":"P1"}`, "ticket", "create", "--author", "seed")
	if code != 0 {
		t.Fatalf("precondition failed: create parent: code=%d err=%q", code, errOut)
	}
	var p struct {
		TicketID string `json:"ticket_id"`
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("precondition failed: unmarshal parent: %v", err)
	}
	parentID = p.TicketID

	code, out, errOut = runCLI(t, nitBin, dir, `{"title":"Child","parent":"`+parentID+`"}`, "ticket", "create", "--author", "seed", "--claim")
	if code != 0 {
		t.Fatalf("precondition failed: create child: code=%d err=%q", code, errOut)
	}
	var c struct {
		TicketID string `json:"ticket_id"`
	}
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		t.Fatalf("precondition failed: unmarshal child: %v", err)
	}
	childID = c.TicketID

	bundlePath = filepath.Join(dir, "snapshot.npb")
	if code, _, errOut := runCLIWithoutTTY(t, nitpickingBin, dir, "", "bundle", "create", bundlePath); code != 0 {
		t.Fatalf("precondition failed: bundle create: code=%d err=%q", code, errOut)
	}
	return dir, parentID, childID, bundlePath
}

func TestBlackbox_ConfirmationGate_RejectsAll8WithoutTTYAndWithPipedStdin(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	t.Run("workspace init in fresh directory leaves no .np directory", func(t *testing.T) {
		// Given
		dir := t.TempDir()

		// When
		code, out, errOut := runCLIWithoutTTY(t, nitpickingBin, dir, "yes\n", "workspace", "init", "APP")

		// Then
		if code != 2 || out != "" || !strings.Contains(errOut, "controlling terminal") {
			t.Fatalf("expected exit 2 controlling terminal error, got code=%d out=%q err=%q", code, out, errOut)
		}
		if _, err := os.Stat(filepath.Join(dir, ".np")); !os.IsNotExist(err) {
			t.Fatalf("expected .np not to exist after rejected init, stat err=%v", err)
		}
	})

	dir, parentID, childID, bundlePath := seedBlackboxWorkspace(t, nitpickingBin, nitBin)
	dbPath := filepath.Join(dir, ".np", "replica.npdb")
	walPath := dbPath + "-wal"
	dbBefore := readOptionalFile(t, dbPath)
	walBefore := readOptionalFile(t, walPath)

	cases := []struct {
		name string
		args []string
	}{
		{name: "ticket delete", args: []string{"ticket", "delete", parentID, "--children", "detach", "--author", "alice"}},
		{name: "state close-completed", args: []string{"state", "close-completed", "--reason", "done", "--author", "alice"}},
		{name: "claim break", args: []string{"claim", "break", childID}},
		{name: "workspace reset", args: []string{"workspace", "reset"}},
		{name: "workspace fix search_index", args: []string{"workspace", "fix", "search_index", "--author", "alice"}},
		{name: "bundle restore", args: []string{"bundle", "restore", bundlePath}},
		{name: "bundle merge", args: []string{"bundle", "merge", bundlePath}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// When
			code, out, errOut := runCLIWithoutTTY(t, nitpickingBin, dir, "yes\n000-000\n", tc.args...)

			// Then
			if code != 2 || out != "" || !strings.Contains(errOut, "controlling terminal") {
				t.Fatalf("expected exit 2 controlling terminal error for %v, got code=%d out=%q err=%q",
					tc.args, code, out, errOut)
			}
		})
	}

	// Verify workspace database bytes were completely untouched by all 7 rejected commands.
	dbAfter := readOptionalFile(t, dbPath)
	walAfter := readOptionalFile(t, walPath)
	if !bytes.Equal(dbBefore, dbAfter) || !bytes.Equal(walBefore, walAfter) {
		t.Fatalf("expected workspace db and wal bytes unchanged after rejected commands")
	}

	// Verify workspace state remains readable with both tickets and child claim intact.
	code, listOut, errOut := runCLI(t, nitBin, dir, "", "query", "list")
	if code != 0 || errOut != "" || !strings.Contains(listOut, parentID) || !strings.Contains(listOut, childID) {
		t.Fatalf("expected both tickets to remain after rejected commands: code=%d err=%q out=%q", code, errOut, listOut)
	}
	code, claimOut, errOut := runCLI(t, nitBin, dir, "", "claim", "list")
	if code != 0 || errOut != "" || !strings.Contains(claimOut, childID) {
		t.Fatalf("expected child claim to remain after rejected claim break: code=%d err=%q out=%q", code, errOut, claimOut)
	}
}

func TestBlackbox_ConfirmationGate_DryRunAndNonGatedCommandsWorkWithoutTTY(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	dir, _, _, bundlePath := seedBlackboxWorkspace(t, nitpickingBin, nitBin)
	combinedPath := filepath.Join(dir, "combined.npb")
	createdPath := filepath.Join(dir, "created.npb")

	cases := []struct {
		name string
		args []string
	}{
		{name: "state close-completed --dry-run", args: []string{"state", "close-completed", "--reason", "done", "--dry-run", "--author", "alice"}},
		{name: "workspace fix search_index --dry-run", args: []string{"workspace", "fix", "search_index", "--dry-run", "--author", "alice"}},
		{name: "workspace fix local_claims --dry-run", args: []string{"workspace", "fix", "local_claims", "--dry-run", "--author", "alice"}},
		{name: "workspace fix local_claims without damage", args: []string{"workspace", "fix", "local_claims", "--author", "alice"}},
		{name: "bundle merge --dry-run", args: []string{"bundle", "merge", bundlePath, "--dry-run"}},
		{name: "workspace fix dangling_parent", args: []string{"workspace", "fix", "dangling_parent", "--author", "alice"}},
		{name: "workspace fix parent_cycle", args: []string{"workspace", "fix", "parent_cycle", "--author", "alice"}},
		{name: "workspace fix depth_exceeded", args: []string{"workspace", "fix", "depth_exceeded", "--author", "alice"}},
		{name: "bundle create", args: []string{"bundle", "create", createdPath}},
		{name: "bundle combine", args: []string{"bundle", "combine", "--input", bundlePath, "--output", combinedPath}},
		{name: "bundle compare", args: []string{"bundle", "compare", bundlePath}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// When
			code, _, errOut := runCLIWithoutTTY(t, nitpickingBin, dir, "", tc.args...)

			// Then
			if code != 0 || errOut != "" {
				t.Fatalf("expected %v to succeed without TTY, got code=%d err=%q", tc.args, code, errOut)
			}
		})
	}
}

func TestBlackbox_ConfirmationGate_PermissiveMatchMismatchEOFAndBypassFlags(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	t.Run("permissive lowercase without hyphen with redirected stdin succeeds", func(t *testing.T) {
		// Given
		dir := t.TempDir()

		// When
		res := runCLIWithPTYMode(t, nitpickingBin, dir, "ignored-piped-input\n", "lower_no_hyphen", "workspace", "init", "APP")

		// Then
		if !res.Prompted || res.Code != 0 || res.Stderr != "" {
			t.Fatalf("expected permissive confirmation to succeed, got prompted=%v code=%d stderr=%q tty=%q",
				res.Prompted, res.Code, res.Stderr, res.TTY)
		}
		if _, err := os.Stat(filepath.Join(dir, ".np", "replica.npdb")); err != nil {
			t.Fatalf("expected workspace db to be created: %v", err)
		}
	})

	t.Run("permissive uppercase I/O substitution succeeds", func(t *testing.T) {
		// Retry up to 50 times so we deterministically exercise a challenge code
		// containing '1' or '0' rather than passing vacuously without substitution.
		exercisedSubstitution := false
		for range 50 {
			// Given
			dir := t.TempDir()

			// When
			res := runCLIWithPTYMode(t, nitpickingBin, dir, "", "subst_i_o", "workspace", "init", "APP")

			// Then
			if !res.Prompted || res.Code != 0 || res.Stderr != "" {
				t.Fatalf("expected I/O substitution confirmation to succeed, got prompted=%v code=%d stderr=%q tty=%q",
					res.Prompted, res.Code, res.Stderr, res.TTY)
			}
			if strings.ContainsAny(res.ChallengeCode, "10") {
				exercisedSubstitution = true
				break
			}
		}
		if !exercisedSubstitution {
			t.Fatal("failed to observe a challenge code containing '1' or '0' within 50 attempts")
		}
	})

	t.Run("empty input exits non-zero and leaves workspace unchanged", func(t *testing.T) {
		// Given
		dir, _, childID, _ := seedBlackboxWorkspace(t, nitpickingBin, nitBin)

		// When
		res := runCLIWithPTYMode(t, nitpickingBin, dir, "", "empty", "claim", "break", childID)

		// Then
		if !res.Prompted || res.Code != 2 || res.Stdout != "" || !strings.Contains(res.Stderr, "empty") {
			t.Fatalf("expected empty abort exit 2, got prompted=%v code=%d stdout=%q stderr=%q tty=%q",
				res.Prompted, res.Code, res.Stdout, res.Stderr, res.TTY)
		}
		code, claimOut, errOut := runCLI(t, nitBin, dir, "", "claim", "list")
		if code != 0 || errOut != "" || !strings.Contains(claimOut, childID) {
			t.Fatalf("expected claim on %s to remain after empty input: code=%d err=%q out=%q", childID, code, errOut, claimOut)
		}
	})

	t.Run("mismatch exits non-zero and leaves workspace unchanged", func(t *testing.T) {
		// Given
		dir, parentID, childID, _ := seedBlackboxWorkspace(t, nitpickingBin, nitBin)

		// When
		res := runCLIWithPTYMode(t, nitpickingBin, dir, "", "mismatch", "claim", "break", childID)

		// Then
		if !res.Prompted || res.Code != 2 || res.Stdout != "" || !strings.Contains(res.Stderr, "did not match") {
			t.Fatalf("expected mismatch exit 2, got prompted=%v code=%d stdout=%q stderr=%q tty=%q",
				res.Prompted, res.Code, res.Stdout, res.Stderr, res.TTY)
		}
		code, claimOut, errOut := runCLI(t, nitBin, dir, "", "claim", "list")
		if code != 0 || errOut != "" || !strings.Contains(claimOut, childID) {
			t.Fatalf("expected claim on %s (child of %s) to remain after mismatch: code=%d err=%q out=%q",
				childID, parentID, code, errOut, claimOut)
		}
	})

	t.Run("EOF exits non-zero and leaves workspace unchanged", func(t *testing.T) {
		// Given
		dir, _, childID, _ := seedBlackboxWorkspace(t, nitpickingBin, nitBin)

		// When
		res := runCLIWithPTYMode(t, nitpickingBin, dir, "", "eof", "claim", "break", childID)

		// Then
		if !res.Prompted || res.Code != 2 || res.Stdout != "" || !strings.Contains(res.Stderr, "aborted") {
			t.Fatalf("expected EOF abort exit 2, got prompted=%v code=%d stdout=%q stderr=%q tty=%q",
				res.Prompted, res.Code, res.Stdout, res.Stderr, res.TTY)
		}
		code, claimOut, errOut := runCLI(t, nitBin, dir, "", "claim", "list")
		if code != 0 || errOut != "" || !strings.Contains(claimOut, childID) {
			t.Fatalf("expected claim on %s to remain after EOF: code=%d err=%q out=%q", childID, code, errOut, claimOut)
		}
	})

	t.Run("rejects bypass flags on gated commands", func(t *testing.T) {
		// Given
		dir := t.TempDir()

		for _, flag := range []string{"--yes", "--force", "--non-interactive"} {
			// When
			code, out, errOut := runCLIWithoutTTY(t, nitpickingBin, dir, "", "workspace", "init", "APP", flag)

			// Then
			if code != 2 || out != "" || errOut == "" {
				t.Fatalf("expected exit 2 rejecting %s, got code=%d out=%q err=%q", flag, code, out, errOut)
			}
		}
	})
}
