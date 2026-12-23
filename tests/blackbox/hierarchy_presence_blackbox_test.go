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

func createBlackboxTicket(t *testing.T, nitBin, dir, title, parent string, labels map[string]string) string {
	t.Helper()
	payload := map[string]any{"title": title}
	if parent != "" {
		payload["parent"] = parent
	}
	if len(labels) > 0 {
		payload["labels"] = labels
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("precondition failed: marshal ticket payload: %v", err)
	}
	code, out, errOut := runCLI(t, nitBin, dir, string(raw), "ticket", "create", "--author", "agent-1")
	if code != 0 {
		t.Fatalf("precondition failed: create ticket %q: code=%d err=%q", title, code, errOut)
	}
	var res struct {
		TicketID string `json:"ticket_id"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("precondition failed: unmarshal create ticket %q: %v", title, err)
	}
	return res.TicketID
}

func parseNitTicketIDs(t *testing.T, stdout string) []string {
	t.Helper()
	var items []struct {
		TicketID string `json:"ticket_id"`
	}
	if err := json.Unmarshal([]byte(stdout), &items); err != nil {
		t.Fatalf("unmarshal nit ticket list: %v\nstdout=%q", err, stdout)
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.TicketID
	}
	slices.Sort(ids)
	return ids
}

func parseNitpickingTicketIDs(t *testing.T, stdout string) []string {
	t.Helper()
	trimmed := strings.TrimSpace(stdout)
	if trimmed == "" {
		return []string{}
	}
	lines := strings.Split(trimmed, "\n")
	ids := make([]string, 0, len(lines))
	for _, line := range lines {
		fields := strings.SplitN(line, "\t", 2)
		if len(fields) > 0 && fields[0] != "" {
			ids = append(ids, fields[0])
		}
	}
	slices.Sort(ids)
	return ids
}

type blackboxLabelGroup struct {
	Key    string `json:"key"`
	Values []struct {
		Value    string `json:"value"`
		Total    int    `json:"total"`
		Open     int    `json:"open"`
		Deferred int    `json:"deferred"`
		Closed   int    `json:"closed"`
	} `json:"values"`
}

func TestBlackbox_HierarchyPresence_FourCombinationsAndParentInteraction(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given: a workspace with all four hierarchy positions.
	// standalone: no parent, no children (role:standalone)
	// top:        no parent, child interior (role:top)
	// interior:   parent top, child leaf (role:interior)
	// leaf:       parent interior, no children (role:leaf)
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init: %d %s", code, errOut)
	}
	standalone := createBlackboxTicket(t, nitBin, dir, "Standalone", "", map[string]string{"role": "standalone"})
	top := createBlackboxTicket(t, nitBin, dir, "Top", "", map[string]string{"role": "top"})
	interior := createBlackboxTicket(t, nitBin, dir, "Interior", top, map[string]string{"role": "interior"})
	leaf := createBlackboxTicket(t, nitBin, dir, "Leaf", interior, map[string]string{"role": "leaf"})

	cases := []struct {
		name      string
		args      []string
		wantIDs   []string
		wantRoles []string
	}{
		{
			name:      "standalone (ancestors=none, descendants=none)",
			args:      []string{"--ancestors", "none", "--descendants", "none"},
			wantIDs:   []string{standalone},
			wantRoles: []string{"standalone"},
		},
		{
			name:      "top-level container (ancestors=none, descendants=some)",
			args:      []string{"--ancestors=none", "--descendants=some"},
			wantIDs:   []string{top},
			wantRoles: []string{"top"},
		},
		{
			name:      "nested childless (ancestors=some, descendants=none)",
			args:      []string{"--ancestors", "some", "--descendants", "none"},
			wantIDs:   []string{leaf},
			wantRoles: []string{"leaf"},
		},
		{
			name:      "interior container (ancestors=some, descendants=some)",
			args:      []string{"--ancestors=some", "--descendants=some"},
			wantIDs:   []string{interior},
			wantRoles: []string{"interior"},
		},
	}

	for _, tc := range cases {
		t.Run("nit query list "+tc.name, func(t *testing.T) {
			// When
			code, out, errOut := runCLI(t, nitBin, dir, "", append([]string{"query", "list"}, tc.args...)...)

			// Then
			if code != 0 || errOut != "" {
				t.Fatalf("nit query list failed: code=%d err=%q", code, errOut)
			}
			want := slices.Clone(tc.wantIDs)
			slices.Sort(want)
			if diff := cmp.Diff(want, parseNitTicketIDs(t, out)); diff != "" {
				t.Fatalf("matched IDs mismatch:\n%s", diff)
			}
		})

		t.Run("nitpicking query list "+tc.name, func(t *testing.T) {
			// When
			code, out, errOut := runCLI(t, nitpickingBin, dir, "", append([]string{"query", "list"}, tc.args...)...)

			// Then
			if code != 0 || errOut != "" {
				t.Fatalf("nitpicking query list failed: code=%d err=%q", code, errOut)
			}
			want := slices.Clone(tc.wantIDs)
			slices.Sort(want)
			if diff := cmp.Diff(want, parseNitpickingTicketIDs(t, out)); diff != "" {
				t.Fatalf("matched IDs mismatch:\n%s", diff)
			}
		})

		t.Run("nit label list "+tc.name, func(t *testing.T) {
			// When
			code, out, errOut := runCLI(t, nitBin, dir, "", append([]string{"label", "list"}, tc.args...)...)

			// Then
			if code != 0 || errOut != "" {
				t.Fatalf("nit label list failed: code=%d err=%q", code, errOut)
			}
			var groups []blackboxLabelGroup
			if err := json.Unmarshal([]byte(out), &groups); err != nil {
				t.Fatalf("unmarshal label list: %v", err)
			}
			if len(groups) != 1 || groups[0].Key != "role" {
				t.Fatalf("unexpected groups: %+v", groups)
			}
			gotRoles := make([]string, len(groups[0].Values))
			for i, v := range groups[0].Values {
				gotRoles[i] = v.Value
			}
			if diff := cmp.Diff(tc.wantRoles, gotRoles); diff != "" {
				t.Fatalf("label values mismatch:\n%s", diff)
			}
		})

		t.Run("nitpicking label list "+tc.name, func(t *testing.T) {
			// When
			code, out, errOut := runCLI(t, nitpickingBin, dir, "", append([]string{"label", "list"}, tc.args...)...)

			// Then
			if code != 0 || errOut != "" {
				t.Fatalf("nitpicking label list failed: code=%d err=%q", code, errOut)
			}
			wantRows := make([]string, len(tc.wantRoles))
			for i, role := range tc.wantRoles {
				wantRows[i] = "role:" + role + "\t1\t1\t0\t0"
			}
			gotRows := strings.Split(strings.TrimSpace(out), "\n")
			if diff := cmp.Diff(wantRows, gotRows); diff != "" {
				t.Fatalf("nitpicking label list rows mismatch:\n%s", diff)
			}
		})
	}

	t.Run("parent with ancestors=some succeeds", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitBin, dir, "", "query", "list", "--parent", interior, "--ancestors=some")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("expected exit 0, got code=%d err=%q", code, errOut)
		}
		if diff := cmp.Diff([]string{leaf}, parseNitTicketIDs(t, out)); diff != "" {
			t.Fatalf("matched IDs mismatch:\n%s", diff)
		}
	})

	t.Run("parent with ancestors=none fails with validation_error exit 2", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitBin, dir, "", "query", "list", "--parent", interior, "--ancestors=none")

		// Then
		if code != 2 || out != "" {
			t.Fatalf("expected exit 2 empty stdout, got code=%d out=%q err=%q", code, out, errOut)
		}
		if !strings.Contains(errOut, `"category":"validation_error"`) {
			t.Fatalf("expected validation_error envelope, got %q", errOut)
		}
	})
}

func TestBlackbox_HierarchyPresence_RootAliasAndStderrBehavior(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init: %d %s", code, errOut)
	}
	rootID := createBlackboxTicket(t, nitBin, dir, "Root", "", nil)
	_ = createBlackboxTicket(t, nitBin, dir, "Child", rootID, nil)

	t.Run("nitpicking query list --root warns on stderr and keeps stdout clean", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitpickingBin, dir, "", "query", "list", "--root")

		// Then
		if code != 0 {
			t.Fatalf("expected exit 0, got code=%d err=%q", code, errOut)
		}
		if !strings.Contains(errOut, "--root") || !strings.Contains(errOut, "--ancestors=none") {
			t.Fatalf("expected deprecation warning on stderr, got %q", errOut)
		}
		if strings.Contains(out, "deprecated") {
			t.Fatalf("deprecation warning leaked into stdout: %q", out)
		}
		if diff := cmp.Diff([]string{rootID}, parseNitpickingTicketIDs(t, out)); diff != "" {
			t.Fatalf("matched IDs mismatch:\n%s", diff)
		}
	})

	t.Run("nit query list --root is silent on stderr and never mentions nitpicking", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitBin, dir, "", "query", "list", "--root")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("expected exit 0 empty stderr, got code=%d err=%q", code, errOut)
		}
		if strings.Contains(strings.ToLower(out), "nitpicking") {
			t.Fatalf("nit output must not mention nitpicking: %q", out)
		}
		if diff := cmp.Diff([]string{rootID}, parseNitTicketIDs(t, out)); diff != "" {
			t.Fatalf("matched IDs mismatch:\n%s", diff)
		}
	})

	t.Run("nit query list comma-containing value fails as invalid_value", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitBin, dir, "", "query", "list", "--ancestors=none,some")

		// Then
		if code != 2 || out != "" {
			t.Fatalf("expected exit 2 with empty stdout, got code=%d out=%q err=%q", code, out, errOut)
		}
		if !strings.Contains(errOut, `"reason":"invalid_value"`) {
			t.Fatalf("expected invalid_value reason for comma-containing value, got %q", errOut)
		}
	})

	for _, tc := range []struct {
		name string
		bin  string
		args []string
	}{
		{"nit query list --root --ancestors=none", nitBin, []string{"query", "list", "--root", "--ancestors=none"}},
		{"nit query list --root --ancestors=some", nitBin, []string{"query", "list", "--root", "--ancestors=some"}},
		{"nit query list --root --parent", nitBin, []string{"query", "list", "--root", "--parent", rootID}},
		{"nitpicking query list --root --ancestors=none", nitpickingBin, []string{"query", "list", "--root", "--ancestors=none"}},
		{"nitpicking query list --root --parent", nitpickingBin, []string{"query", "list", "--root", "--parent", rootID}},
		{"nit query list invalid ancestors", nitBin, []string{"query", "list", "--ancestors=any"}},
		{"nit query list uppercase ancestors", nitBin, []string{"query", "list", "--ancestors=NONE"}},
		{"nit query list duplicate ancestors", nitBin, []string{"query", "list", "--ancestors=none", "--ancestors=some"}},
		{"nit query list duplicate descendants", nitBin, []string{"query", "list", "--descendants=none", "--descendants=none"}},
		{"nit label list invalid descendants", nitBin, []string{"label", "list", "--descendants=all"}},
		{"nit label list duplicate ancestors", nitBin, []string{"label", "list", "--ancestors=none", "--ancestors=none"}},
		{"nit label list rejects --root", nitBin, []string{"label", "list", "--root"}},
		{"nitpicking label list rejects --root", nitpickingBin, []string{"label", "list", "--root"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// When
			code, out, errOut := runCLI(t, tc.bin, dir, "", tc.args...)

			// Then
			if code != 2 || out != "" || errOut == "" {
				t.Fatalf("expected exit 2 with empty stdout and error on stderr, got code=%d out=%q err=%q", code, out, errOut)
			}
		})
	}
}

func TestBlackbox_HierarchyPresence_HelpAndOrientationVisibility(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")
	dir := t.TempDir()

	for _, tc := range []struct {
		name string
		bin  string
		args []string
	}{
		{"nit query list --help", nitBin, []string{"query", "list", "--help"}},
		{"nit label list --help", nitBin, []string{"label", "list", "--help"}},
		{"nitpicking query list --help", nitpickingBin, []string{"query", "list", "--help"}},
		{"nitpicking label list --help", nitpickingBin, []string{"label", "list", "--help"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// When
			code, out, errOut := runCLI(t, tc.bin, dir, "", tc.args...)

			// Then
			if code != 0 || errOut != "" {
				t.Fatalf("help failed: code=%d err=%q", code, errOut)
			}
			if !strings.Contains(out, "--ancestors") || !strings.Contains(out, "--descendants") {
				t.Fatalf("expected --ancestors and --descendants in help output:\n%s", out)
			}
			if strings.Contains(out, "[ --ancestors") || strings.Contains(out, "[ --descendants") {
				t.Fatalf("single-occurrence flags must not render as repeatable in help output:\n%s", out)
			}
			if strings.Contains(out, "--root") {
				t.Fatalf("deprecated --root must be omitted from help output:\n%s", out)
			}
		})
	}

	t.Run("bare nit orientation omits --root", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitBin, dir, "")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("bare nit failed: code=%d err=%q", code, errOut)
		}
		if strings.Contains(out, "--root") {
			t.Fatalf("deprecated --root must be omitted from bare nit orientation:\n%s", out)
		}
	})
}

func TestBlackbox_HierarchyPresence_DanglingParentAndParentCycle(t *testing.T) {
	nitBin := binPath(t, "nit")
	nitpickingBin := binPath(t, "nitpicking")

	// Given: construct a workspace containing both a dangling-parent ticket and a 2-node parent_cycle
	// via legitimate CRDT bundle merges.
	ws1 := t.TempDir()
	ws2 := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, ws1, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: init ws1: %d %s", code, errOut)
	}
	parentToDelete := createBlackboxTicket(t, nitBin, ws1, "WillDelete", "", nil)
	cycleA := createBlackboxTicket(t, nitBin, ws1, "CycleA", "", map[string]string{"kind": "cycle"})
	cycleB := createBlackboxTicket(t, nitBin, ws1, "CycleB", "", map[string]string{"kind": "cycle"})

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

	// ws1: delete parentToDelete, link cycleB -> parent cycleA
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, ws1, "", "ticket", "delete", parentToDelete, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: delete parentToDelete: %d %s", code, errOut)
	}
	if code, _, errOut := runCLI(t, nitpickingBin, ws1, "", "ticket", "update", cycleB, "--parent", cycleA, "--author", "alice"); code != 0 {
		t.Fatalf("precondition failed: update cycleB: %d %s", code, errOut)
	}

	// ws2: create dangling child under parentToDelete, link cycleA -> parent cycleB
	danglingChild := createBlackboxTicket(t, nitBin, ws2, "DanglingChild", parentToDelete, map[string]string{"kind": "dangling"})
	if code, _, errOut := runCLI(t, nitpickingBin, ws2, "", "ticket", "update", cycleA, "--parent", cycleB, "--author", "bob"); code != 0 {
		t.Fatalf("precondition failed: update cycleA: %d %s", code, errOut)
	}

	ws2Bundle := filepath.Join(t.TempDir(), "ws2.npb")
	if code, _, errOut := runCLI(t, nitpickingBin, ws2, "", "bundle", "create", ws2Bundle); code != 0 {
		t.Fatalf("precondition failed: bundle create ws2: %d %s", code, errOut)
	}
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, ws1, "", "bundle", "merge", ws2Bundle); code != 0 {
		t.Fatalf("precondition failed: bundle merge ws2 into ws1: %d %s", code, errOut)
	}

	cyclePair := []string{cycleA, cycleB}
	slices.Sort(cyclePair)

	t.Run("ancestors=none matches neither dangling nor cycle", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitBin, ws1, "", "query", "list", "--ancestors=none")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("failed: code=%d err=%q", code, errOut)
		}
		if diff := cmp.Diff([]string{}, parseNitTicketIDs(t, out)); diff != "" {
			t.Fatalf("expected empty list:\n%s", diff)
		}
	})

	t.Run("ancestors=some matches cycle but excludes dangling", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitBin, ws1, "", "query", "list", "--ancestors=some")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("failed: code=%d err=%q", code, errOut)
		}
		if diff := cmp.Diff(cyclePair, parseNitTicketIDs(t, out)); diff != "" {
			t.Fatalf("expected cycle pair only:\n%s", diff)
		}
	})

	t.Run("descendants=none matches dangling childless ticket and excludes cycle", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitBin, ws1, "", "query", "list", "--descendants=none")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("failed: code=%d err=%q", code, errOut)
		}
		if diff := cmp.Diff([]string{danglingChild}, parseNitTicketIDs(t, out)); diff != "" {
			t.Fatalf("expected danglingChild only:\n%s", diff)
		}
	})

	t.Run("ancestors=some and descendants=some matches cycle pair in query list and label list", func(t *testing.T) {
		// When
		code, out, errOut := runCLI(t, nitBin, ws1, "", "query", "list", "--ancestors=some", "--descendants=some")
		lCode, lOut, lErr := runCLI(t, nitBin, ws1, "", "label", "list", "--ancestors=some", "--descendants=some")

		// Then
		if code != 0 || errOut != "" || lCode != 0 || lErr != "" {
			t.Fatalf("failed: query=(%d,%q) label=(%d,%q)", code, errOut, lCode, lErr)
		}
		if diff := cmp.Diff(cyclePair, parseNitTicketIDs(t, out)); diff != "" {
			t.Fatalf("query list mismatch:\n%s", diff)
		}
		var groups []blackboxLabelGroup
		if err := json.Unmarshal([]byte(lOut), &groups); err != nil {
			t.Fatalf("unmarshal label list: %v", err)
		}
		if len(groups) != 1 || groups[0].Key != "kind" || len(groups[0].Values) != 1 || groups[0].Values[0].Value != "cycle" || groups[0].Values[0].Total != 2 {
			t.Fatalf("unexpected label list groups: %+v", groups)
		}
	})
}
