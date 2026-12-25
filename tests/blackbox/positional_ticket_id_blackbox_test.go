//go:build blackbox

package blackbox_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBlackbox_PositionalTicketID_RelTreeAndCommentAdd(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given: a workspace with a parent and child ticket.
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init: %d %s", code, errOut)
	}
	parentID := createBlackboxTicket(t, nitBin, dir, "Parent", "", nil)
	childID := createBlackboxTicket(t, nitBin, dir, "Child", parentID, nil)

	t.Run("rel tree positional matches deprecated --ticket output", func(t *testing.T) {
		// Given: both nit and nitpicking binaries

		// When
		nitPosCode, nitPosOut, nitPosErr := runCLI(t, nitBin, dir, "", "rel", "tree", childID, "--expand", "siblings")
		nitDepCode, nitDepOut, nitDepErr := runCLI(t, nitBin, dir, "", "rel", "tree", "--ticket", childID, "--expand", "siblings")

		// Then
		if nitPosCode != 0 || nitPosErr != "" {
			t.Fatalf("nit rel tree positional failed: code=%d err=%q", nitPosCode, nitPosErr)
		}
		if nitDepCode != 0 || nitDepErr != "" {
			t.Fatalf("nit rel tree --ticket must succeed with silent stderr: code=%d err=%q", nitDepCode, nitDepErr)
		}
		if nitPosOut != nitDepOut {
			t.Fatalf("nit rel tree stdout differs between positional and --ticket:\npositional=%s\ndeprecated=%s", nitPosOut, nitDepOut)
		}

		// When
		npPosCode, npPosOut, npPosErr := runCLI(t, nitpickingBin, dir, "", "rel", "tree", childID, "--expand", "siblings")
		npDepCode, npDepOut, npDepErr := runCLI(t, nitpickingBin, dir, "", "rel", "tree", "--ticket", childID, "--expand", "siblings")

		// Then
		if npPosCode != 0 || npPosErr != "" {
			t.Fatalf("nitpicking rel tree positional failed: code=%d err=%q", npPosCode, npPosErr)
		}
		if npDepCode != 0 || !strings.Contains(npDepErr, "--ticket") || !strings.Contains(npDepErr, "positional") {
			t.Fatalf("nitpicking rel tree --ticket must succeed with stderr warning: code=%d err=%q", npDepCode, npDepErr)
		}
		if npPosOut != npDepOut {
			t.Fatalf("nitpicking rel tree stdout differs between positional and --ticket:\npositional=%s\ndeprecated=%s", npPosOut, npDepOut)
		}
	})

	t.Run("comment add positional and deprecated --ticket", func(t *testing.T) {
		// When: nit positional
		code, out, errOut := runCLI(t, nitBin, dir, `{"body":"positional nit"}`, "comment", "add", childID, "--author", "agent-1")
		// Then
		if code != 0 || errOut != "" || !strings.Contains(out, childID+"-c") {
			t.Fatalf("nit comment add positional failed: code=%d out=%q err=%q", code, out, errOut)
		}

		// When: nit deprecated --ticket
		code, out, errOut = runCLI(t, nitBin, dir, `{"body":"deprecated nit"}`, "comment", "add", "--ticket", childID, "--author", "agent-1")
		// Then
		if code != 0 || errOut != "" || !strings.Contains(out, childID+"-c") {
			t.Fatalf("nit comment add --ticket must succeed with silent stderr: code=%d out=%q err=%q", code, out, errOut)
		}

		// When: nitpicking positional
		code, out, errOut = runCLI(t, nitpickingBin, dir, "", "comment", "add", childID, "--body", "positional np", "--author", "alice")
		// Then
		if code != 0 || errOut != "" || !strings.Contains(out, childID+"-c") {
			t.Fatalf("nitpicking comment add positional failed: code=%d out=%q err=%q", code, out, errOut)
		}

		// When: nitpicking deprecated --ticket
		code, out, errOut = runCLI(t, nitpickingBin, dir, "", "comment", "add", "--ticket", childID, "--body", "deprecated np", "--author", "alice")
		// Then
		if code != 0 || !strings.Contains(errOut, "--ticket") || !strings.Contains(errOut, "positional") {
			t.Fatalf("nitpicking comment add --ticket must succeed with stderr warning: code=%d err=%q", code, errOut)
		}
		if strings.Contains(out, "Warning:") || !strings.Contains(out, childID+"-c") {
			t.Fatalf("nitpicking comment add stdout must stay clean and contain comment ID: %q", out)
		}
	})

	t.Run("deprecated --ticket does not emit warning on error in nitpicking", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitpickingBin, dir, "", "rel", "tree", "--ticket", "APP-zzzzzz")
		// Then
		if code != 3 || out != "" || strings.Contains(errOut, "Warning: --ticket is deprecated") {
			t.Fatalf("expected exit 3 without deprecation warning, got code=%d out=%q err=%q", code, out, errOut)
		}

		// When
		code, out, errOut = runCLI(t, nitpickingBin, dir, "", "comment", "add", "--ticket", "APP-zzzzzz", "--body", "hi", "--author", "alice")
		// Then
		if code != 3 || out != "" || strings.Contains(errOut, "Warning: --ticket is deprecated") {
			t.Fatalf("expected exit 3 without deprecation warning, got code=%d out=%q err=%q", code, out, errOut)
		}
	})

	t.Run("conflicts, missing ID, and extra args return validation_error exit 2", func(t *testing.T) {
		lowerUpper := strings.ToLower(childID[:3]) + "-" + strings.ToUpper(childID[4:])
		cases := []struct {
			name  string
			bin   string
			stdin string
			args  []string
		}{
			{"nit rel tree same ID", nitBin, "", []string{"rel", "tree", childID, "--ticket", childID}},
			{"nit rel tree differing case", nitBin, "", []string{"rel", "tree", childID, "--ticket", lowerUpper}},
			{"nit rel tree different IDs", nitBin, "", []string{"rel", "tree", childID, "--ticket", parentID}},
			{"nit rel tree missing", nitBin, "", []string{"rel", "tree"}},
			{"nit rel tree extra", nitBin, "", []string{"rel", "tree", childID, parentID}},
			{"np rel tree same ID", nitpickingBin, "", []string{"rel", "tree", childID, "--ticket", childID}},
			{"np rel tree differing case", nitpickingBin, "", []string{"rel", "tree", childID, "--ticket", lowerUpper}},
			{"np rel tree different IDs", nitpickingBin, "", []string{"rel", "tree", childID, "--ticket", parentID}},
			{"np rel tree missing", nitpickingBin, "", []string{"rel", "tree"}},
			{"np rel tree extra", nitpickingBin, "", []string{"rel", "tree", childID, parentID}},
			{"nit comment add same ID", nitBin, `{"body":"x"}`, []string{"comment", "add", childID, "--ticket", childID, "--author", "agent-1"}},
			{"nit comment add differing case", nitBin, `{"body":"x"}`, []string{"comment", "add", childID, "--ticket", lowerUpper, "--author", "agent-1"}},
			{"nit comment add different IDs", nitBin, `{"body":"x"}`, []string{"comment", "add", childID, "--ticket", parentID, "--author", "agent-1"}},
			{"nit comment add missing", nitBin, `{"body":"x"}`, []string{"comment", "add", "--author", "agent-1"}},
			{"nit comment add extra", nitBin, `{"body":"x"}`, []string{"comment", "add", childID, parentID, "--author", "agent-1"}},
			{"np comment add same ID", nitpickingBin, "", []string{"comment", "add", childID, "--ticket", childID, "--body", "x", "--author", "alice"}},
			{"np comment add differing case", nitpickingBin, "", []string{"comment", "add", childID, "--ticket", lowerUpper, "--body", "x", "--author", "alice"}},
			{"np comment add different IDs", nitpickingBin, "", []string{"comment", "add", childID, "--ticket", parentID, "--body", "x", "--author", "alice"}},
			{"np comment add missing", nitpickingBin, "", []string{"comment", "add", "--body", "x", "--author", "alice"}},
			{"np comment add extra", nitpickingBin, "", []string{"comment", "add", childID, parentID, "--body", "x", "--author", "alice"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				code, out, errOut := runCLI(t, tc.bin, dir, tc.stdin, tc.args...)
				if code != 2 || out != "" {
					t.Fatalf("expected exit 2 and empty stdout, got code=%d out=%q err=%q", code, out, errOut)
				}
				if tc.bin == nitBin {
					var env struct {
						Category string `json:"category"`
						ExitCode int    `json:"exit_code"`
					}
					if err := json.Unmarshal([]byte(errOut), &env); err != nil {
						t.Fatalf("unmarshal nit error: %v (raw=%q)", err, errOut)
					}
					if env.Category != "validation_error" || env.ExitCode != 2 {
						t.Fatalf("unexpected error envelope: %+v", env)
					}
				}
			})
		}
	})

	t.Run("prefix-aware upward workspace discovery works for both forms", func(t *testing.T) {
		// Given: outer workspace APP, inner workspace OTH, cwd nested under inner.
		outerDir := t.TempDir()
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, outerDir, "", "workspace", "init", "APP"); code != 0 {
			t.Fatalf("init outer APP: %d %s", code, errOut)
		}
		outerID := createBlackboxTicket(t, nitBin, outerDir, "Outer ticket", "", nil)

		innerDir := filepath.Join(outerDir, "sub")
		if err := os.MkdirAll(innerDir, 0o755); err != nil {
			t.Fatalf("mkdir inner: %v", err)
		}
		if code, _, errOut := runCLIConfirmed(t, nitpickingBin, innerDir, "", "workspace", "init", "OTH"); code != 0 {
			t.Fatalf("init inner OTH: %d %s", code, errOut)
		}

		// When/Then: rel tree discovers outer APP workspace with both positional and --ticket
		for _, tc := range []struct {
			name string
			bin  string
			args []string
		}{
			{"nit rel tree positional", nitBin, []string{"rel", "tree", outerID}},
			{"nit rel tree --ticket", nitBin, []string{"rel", "tree", "--ticket", outerID}},
			{"np rel tree positional", nitpickingBin, []string{"rel", "tree", outerID}},
			{"np rel tree --ticket", nitpickingBin, []string{"rel", "tree", "--ticket", outerID}},
		} {
			code, out, errOut := runCLI(t, tc.bin, innerDir, "", tc.args...)
			if code != 0 || !strings.Contains(out, outerID) {
				t.Fatalf("%s failed: code=%d out=%q err=%q", tc.name, code, out, errOut)
			}
			if tc.bin == nitBin && errOut != "" {
				t.Fatalf("%s must have empty stderr, got %q", tc.name, errOut)
			}
		}

		// When/Then: comment add discovers outer APP workspace with both positional and --ticket
		for _, tc := range []struct {
			name  string
			bin   string
			stdin string
			args  []string
		}{
			{"nit comment add positional", nitBin, `{"body":"outer pos"}`, []string{"comment", "add", outerID, "--author", "agent-1"}},
			{"nit comment add --ticket", nitBin, `{"body":"outer dep"}`, []string{"comment", "add", "--ticket", outerID, "--author", "agent-1"}},
			{"np comment add positional", nitpickingBin, "", []string{"comment", "add", outerID, "--body", "outer np pos", "--author", "alice"}},
			{"np comment add --ticket", nitpickingBin, "", []string{"comment", "add", "--ticket", outerID, "--body", "outer np dep", "--author", "alice"}},
		} {
			code, out, errOut := runCLI(t, tc.bin, innerDir, tc.stdin, tc.args...)
			if code != 0 || !strings.Contains(out, outerID+"-c") {
				t.Fatalf("%s failed: code=%d out=%q err=%q", tc.name, code, out, errOut)
			}
			if tc.bin == nitBin && errOut != "" {
				t.Fatalf("%s must have empty stderr, got %q", tc.name, errOut)
			}
		}
	})

	t.Run("help and bare nit orientation show positional <ticket_id> and omit deprecated --ticket", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			bin  string
			args []string
		}{
			{"nit rel tree --help", nitBin, []string{"rel", "tree", "--help"}},
			{"nit comment add --help", nitBin, []string{"comment", "add", "--help"}},
			{"nitpicking rel tree --help", nitpickingBin, []string{"rel", "tree", "--help"}},
			{"nitpicking comment add --help", nitpickingBin, []string{"comment", "add", "--help"}},
		} {
			code, out, errOut := runCLI(t, tc.bin, dir, "", tc.args...)
			if code != 0 || errOut != "" {
				t.Fatalf("%s failed: code=%d err=%q", tc.name, code, errOut)
			}
			if !strings.Contains(out, "<ticket_id>") {
				t.Fatalf("%s missing <ticket_id>:\n%s", tc.name, out)
			}
			if strings.Contains(out, "--ticket") {
				t.Fatalf("%s must omit deprecated --ticket:\n%s", tc.name, out)
			}
			if tc.bin == nitBin && strings.Contains(strings.ToLower(out), "nitpicking") {
				t.Fatalf("%s must not mention nitpicking:\n%s", tc.name, out)
			}
		}

		code, out, errOut := runCLI(t, nitBin, dir, "")
		if code != 0 || errOut != "" {
			t.Fatalf("bare nit failed: code=%d err=%q", code, errOut)
		}
		if !strings.Contains(out, "nit comment add <ticket_id>") || strings.Contains(out, "comment add --ticket") {
			t.Fatalf("bare nit orientation must use positional comment add <ticket_id>:\n%s", out)
		}
		if strings.Contains(strings.ToLower(out), "nitpicking") {
			t.Fatalf("bare nit orientation must not mention nitpicking:\n%s", out)
		}
	})
}
