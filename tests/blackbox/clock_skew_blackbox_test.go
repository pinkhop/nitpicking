//go:build blackbox

package blackbox_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/bundle"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestBlackbox_BundleAheadOfLocalClock_HintNamesToleranceFlag(t *testing.T) {
	t.Parallel()

	nitpickingBin := binPath(t, "nitpicking")
	testCases := []struct {
		name string
		args []string
		run  func(t *testing.T, bin, cwd, stdin string, args ...string) (int, string, string)
	}{
		{name: "restore", args: []string{"bundle", "restore"}, run: runCLIConfirmed},
		{name: "merge", args: []string{"bundle", "merge"}, run: runCLIConfirmed},
		{name: "merge dry run", args: []string{"bundle", "merge", "--dry-run"}, run: runCLIWithoutTTY},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given: a bundle written by a machine whose clock is two hours ahead.
			dir := t.TempDir()
			if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
				t.Fatalf("precondition failed: workspace init: code=%d err=%q", code, errOut)
			}
			path := writeBundleAhead(t, dir, 2*time.Hour)

			// When
			code, out, errOut := tc.run(t, nitpickingBin, dir, "", append(tc.args, path)...)

			// Then
			if code != 2 || out != "" {
				t.Fatalf("expected exit 2 and empty stdout, got code=%d out=%q err=%q", code, out, errOut)
			}
			_, hint, found := strings.Cut(errOut, "Hint: ")
			if !found || !strings.Contains(hint, "--tolerance-seconds") {
				t.Errorf("expected a hint that names --tolerance-seconds, got:\n%s", errOut)
			}
		})
	}
}

func TestBlackbox_BundleAheadByDifferentAmounts_ReportedSecondsWorkAsTolerance(t *testing.T) {
	t.Parallel()

	nitpickingBin := binPath(t, "nitpicking")
	testCases := []struct {
		name string
		args []string
		run  func(t *testing.T, bin, cwd, stdin string, args ...string) (int, string, string)
	}{
		{name: "restore", args: []string{"bundle", "restore"}, run: runCLIConfirmed},
		{name: "merge", args: []string{"bundle", "merge"}, run: runCLIConfirmed},
		{name: "merge dry run", args: []string{"bundle", "merge", "--dry-run"}, run: runCLIWithoutTTY},
	}
	aheadBy := regexp.MustCompile(`Ahead by: (\d+)s`)
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			dir := t.TempDir()
			if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
				t.Fatalf("precondition failed: workspace init: code=%d err=%q", code, errOut)
			}
			path := writeBundleAhead(t, dir, 10*time.Minute, time.Hour, 2*time.Hour)
			args := append(tc.args, path)
			code, _, errOut := tc.run(t, nitpickingBin, dir, "", args...)
			reported := aheadBy.FindStringSubmatch(errOut)
			if code != 2 || reported == nil {
				t.Fatalf("precondition failed: expected exit 2 and the seconds ahead, got code=%d err=%q", code, errOut)
			}

			// When
			code, _, errOut = tc.run(t, nitpickingBin, dir, "", append(args, "--tolerance-seconds", reported[1])...)

			// Then
			if code != 0 {
				t.Errorf("expected a tolerance of %s to be accepted, got code=%d err=%q", reported[1], code, errOut)
			}
		})
	}
}

// writeBundleAhead writes an APP bundle that creates one ticket for each offset,
// stamped that far ahead of the current time, and returns its path. Offsets must
// be in ascending order.
func writeBundleAhead(t *testing.T, dir string, offsets ...time.Duration) string {
	t.Helper()
	now := time.Now()
	ops := make([]crdt.Operation, 0, len(offsets))
	for i, offset := range offsets {
		aheadMS := uint64(now.Add(offset).UnixMilli()) // #nosec G115 -- the current time is positive
		ops = append(ops, crdt.Operation{
			OpID:       fmt.Sprintf("op-ahead-%d", i),
			ReplicaID:  "fast-clock-replica",
			HLC:        crdt.HLC{PhysicalMS: aheadMS},
			WallTimeMS: aheadMS,
			Author:     "bob",
			TicketID:   fmt.Sprintf("APP-bbbbb%d", i),
			OpType:     crdt.OpTicketCreate,
			Payload:    crdt.Payload{Title: "From a fast clock", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		})
	}
	encoded, err := bundle.Encode(crdt.Bundle{Version: 1, Prefix: "APP", Operations: ops})
	if err != nil {
		t.Fatalf("precondition failed: encode bundle: %v", err)
	}
	path := filepath.Join(dir, "ahead.npb")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatalf("precondition failed: write bundle: %v", err)
	}
	return path
}
