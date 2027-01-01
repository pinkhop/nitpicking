//go:build blackbox && !windows

package blackbox_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// recoveryStep matches the steps that recovery advice names. The submatches are the path to
// move, its new name, and the arguments of the command, which runs as printed with its placeholders filled in.
var recoveryStep = regexp.MustCompile(`Move (\S+) out of the project and rename it \(for example, to ([a-z-]+)\)|nitpicking ((?:workspace|bundle) [a-z]+(?: <[a-z_]+>)? --workspace \S+[^\s.,;:])`)

// TestBlackbox_RecoveryAdvice_FollowedAsPrintedRestoresTheBundle damages a workspace and runs
// the commands that doctor prints, then those in the hint of any command that fails.
func TestBlackbox_RecoveryAdvice_FollowedAsPrintedRestoresTheBundle(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	seedCurrent := func(t *testing.T) (dir, bundlePath string) {
		dir, _, _, bundlePath = seedBlackboxWorkspace(t, nitpickingBin, nitBin)
		return dir, bundlePath
	}
	seedV1 := func(t *testing.T) (dir, bundlePath string) {
		dir = t.TempDir()
		seedBlackboxV1Workspace(t, dir, "APP", 1)
		upgradedDir := t.TempDir()
		if err := os.CopyFS(upgradedDir, os.DirFS(dir)); err != nil {
			t.Fatalf("precondition failed: copy workspace: %v", err)
		}
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, upgradedDir, "", "workspace", "upgrade"); code != 0 {
			t.Fatalf("precondition failed: workspace upgrade: code=%d err=%q", code, errOut)
		}
		bundlePath = filepath.Join(upgradedDir, "snapshot.npb")
		if code, _, errOut := runCLI(t, nitpickingBin, upgradedDir, "", "bundle", "create", bundlePath); code != 0 {
			t.Fatalf("precondition failed: bundle create: code=%d err=%q", code, errOut)
		}
		return dir, bundlePath
	}

	for _, tt := range []struct {
		name         string
		seed         func(t *testing.T) (dir, bundlePath string)
		damage       string
		keepsAll     bool // The operations are intact, so nothing may be lost.
		wantFailures int
	}{
		{"tampered ticket", seedCurrent, `UPDATE tickets SET title = 'forged';`, true, 0},
		{"tampered metadata", seedCurrent, `UPDATE workspace_meta SET val_text = 'FORGED' WHERE key = 'prefix';`, false, 0},
		{"old schema with a tampered ticket", seedV1, `UPDATE tickets SET title = 'forged';`, false, 1},
		{"old schema with tampered metadata", seedV1, `UPDATE workspace_meta SET val_text = 'FORGED' WHERE key = 'prefix';`, false, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Given
			dir, bundlePath := tt.seed(t)
			currentPath := bundlePath
			if tt.keepsAll {
				if code, _, errOut := runCLI(t, nitBin, dir, `{"title":"Newer than the bundle"}`, "ticket", "create", "--author", "alice"); code != 0 {
					t.Fatalf("precondition failed: ticket create: code=%d err=%q", code, errOut)
				}
				currentPath = filepath.Join(t.TempDir(), "current.npb")
				if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "bundle", "create", currentPath); code != 0 {
					t.Fatalf("precondition failed: bundle create: code=%d err=%q", code, errOut)
				}
			}
			conn, err := sqlite.OpenConn(filepath.Join(dir, ".np", "replica.npdb"), sqlite.OpenReadWrite)
			if err != nil {
				t.Fatalf("precondition failed: open database: %v", err)
			}
			execErr := sqlitex.ExecuteTransient(conn, tt.damage, nil)
			if closeErr := conn.Close(); execErr != nil || closeErr != nil {
				t.Fatalf("precondition failed: damage workspace: exec=%v close=%v", execErr, closeErr)
			}
			_, nitReport, _ := runCLI(t, nitBin, dir, "", "workspace", "doctor")

			// When: the operator works from an unrelated directory.
			elsewhere := t.TempDir()
			_, advice, _ := runCLI(t, nitpickingBin, elsewhere, "", "workspace", "doctor", "--workspace", dir)
			failures := 0
			for advice != "" {
				steps := recoveryStep.FindAllStringSubmatch(advice, -1)
				if len(steps) == 0 || failures > tt.wantFailures {
					t.Fatalf("advice does not lead to recovery after %d failure(s): %s", failures, advice)
				}
				nextAdvice := ""
				for _, step := range steps {
					if pathToMove := step[1]; pathToMove != "" {
						if err := os.Rename(pathToMove, filepath.Join(t.TempDir(), step[2])); err != nil {
							t.Fatalf("%s: %v", step[0], err)
						}
						continue
					}
					newPath := filepath.Join(t.TempDir(), "saved.npb")
					args := strings.Fields(strings.NewReplacer("<prefix>", "APP", "<bundle>", bundlePath, "<new_bundle>", newPath).Replace(step[3]))
					if strings.HasPrefix(step[3], "bundle create") {
						if code, _, _ := runCLI(t, nitpickingBin, elsewhere, "", args...); code == 0 {
							bundlePath = newPath
						}
						continue
					}
					if code, _, errOut := runCLIConfirmed(t, nitpickingBin, elsewhere, "", args...); code != 0 {
						failures++
						nextAdvice = errOut
						break
					}
				}
				advice = nextAdvice
			}

			// Then
			if failures != tt.wantFailures {
				t.Errorf("expected %d failed command(s), got %d", tt.wantFailures, failures)
			}
			if !strings.Contains(nitReport, `"healthy":false`) || strings.Contains(strings.ToLower(nitReport), "nitpicking") {
				t.Errorf("unexpected nit report on the damaged workspace: %s", nitReport)
			}
			if _, report, _ := runCLI(t, nitBin, dir, "", "workspace", "doctor"); !strings.Contains(report, `"healthy":true`) {
				t.Errorf("expected a healthy workspace, got %s", report)
			}
			restoredPath := filepath.Join(t.TempDir(), "restored.npb")
			if code, _, errOut := runCLI(t, nitpickingBin, dir, "", "bundle", "create", restoredPath); code != 0 {
				t.Fatalf("bundle create after recovery: code=%d err=%q", code, errOut)
			}
			want, got := readOptionalFile(t, currentPath), readOptionalFile(t, restoredPath)
			if len(want) == 0 || string(got) != string(want) {
				t.Errorf("expected the workspace to hold the expected operations (%d byte(s)), got %d byte(s)", len(want), len(got))
			}
		})
	}
}
