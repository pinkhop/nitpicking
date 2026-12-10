package render

import (
	"bytes"
	"strings"
	"testing"
	"time"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestRenderBundleMerge_OptionBLayoutAndColorDiscipline(t *testing.T) {
	t.Parallel()

	t.Run("dry-run with conflicts and anomalies renders conflicts, anomalies, bottom Summary, Hint, and [DRY RUN] within 80 cols", func(t *testing.T) {
		t.Parallel()

		// Given:
		var buf bytes.Buffer
		cfg := Config{StdoutIsTTY: true, TermWidth: 80}
		report := domain.MergeReport{
			OperationsAdded:          12,
			OperationsAlreadyPresent: 48,
			OperationsLocalOnly:      5,
			Conflicts: []domain.MergeConflict{
				{
					TicketID:   "AUTH-4c5d6",
					Category:   domain.ConflictConcurrentFieldWrite,
					FieldOrKey: new("priority"),
					LocalOp: domain.ConflictOpRef{
						OpID:     "op_01JD9K2A8M",
						Author:   "alice",
						WallTime: time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC),
					},
					IncomingOp: domain.ConflictOpRef{
						OpID:     "op_01JD9K5P1Q",
						Author:   "bob-laptop",
						WallTime: time.Date(2026, 12, 6, 14, 1, 12, 400_000_000, time.UTC),
					},
					Winner: domain.ConflictWinnerIncoming,
				},
				{
					TicketID: "AUTH-7k2m9",
					Category: domain.ConflictSupersededByClose,
					LocalOp: domain.ConflictOpRef{
						OpID:     "op_01JD9J8X0R",
						Author:   "alice",
						WallTime: time.Date(2026, 12, 6, 13, 40, 0, 0, time.UTC),
					},
					IncomingOp: domain.ConflictOpRef{
						OpID:     "op_01JD9J9Z4W",
						Author:   "carol-ci",
						WallTime: time.Date(2026, 12, 6, 13, 41, 5, 120_000_000, time.UTC),
					},
					Winner: domain.ConflictWinnerIncoming,
				},
			},
			StructuralAnomalies: []domain.StructuralAnomaly{
				{Type: domain.AnomalyParentCycle, TicketIDs: []string{"AUTH-6c1y2", "AUTH-6c1y3"}},
			},
		}

		// When:
		err := RenderBundleMerge(&buf, cfg, "/tmp/backups/peer.npb", true, report)
		// Then:
		if err != nil {
			t.Fatalf("RenderBundleMerge: %v", err)
		}
		out := buf.String()

		// Verify section ordering: Conflicts -> Structural Anomalies -> Summary -> Hint -> [DRY RUN].
		ordered := []string{
			"Conflicts (2)",
			"AUTH-4c5d6",
			"AUTH-7k2m9",
			"Structural Anomalies (1)",
			"[parent_cycle]",
			"Summary",
			"+12  added from peer.npb",
			"48  already in workspace",
			"(shared with peer.npb)",
			"5  in workspace only",
			"(not in peer.npb)",
			"2  conflicts",
			"1 structural anomaly",
			"Hint:",
			"[DRY RUN]",
		}
		lastIdx := -1
		for _, tok := range ordered {
			idx := strings.Index(out, tok)
			if idx <= lastIdx {
				t.Fatalf("token %q missing or out of order (idx=%d, last=%d) in:\n%s", tok, idx, lastIdx, out)
			}
			lastIdx = idx
		}

		// No blue on counts, no green on [won].
		if strings.Contains(out, "\x1b[38;5;75m") || strings.Contains(out, "\x1b[34m") {
			t.Errorf("unexpected blue ANSI escape in output:\n%s", out)
		}
		if strings.Contains(out, "\x1b[38;5;78m[won]") || strings.Contains(out, "\x1b[32m[won]") {
			t.Errorf("[won] must not be green:\n%s", out)
		}

		// Every line must fit within 80 display cells.
		for i, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
			if w := VisibleDisplayWidth(line); w > 80 {
				t.Errorf("line %d exceeds 80 columns (%d): %q", i+1, w, line)
			}
		}
	})

	t.Run("stale backup dry-run renders +0 added in dim and non-zero workspace-only count", func(t *testing.T) {
		t.Parallel()

		// Given:
		var buf bytes.Buffer
		cfg := Config{StdoutIsTTY: true, TermWidth: 80}
		report := domain.MergeReport{
			OperationsAdded:          0,
			OperationsAlreadyPresent: 48,
			OperationsLocalOnly:      5,
		}

		// When:
		err := RenderBundleMerge(&buf, cfg, "/backups/stale-backup.npb", true, report)
		// Then:
		if err != nil {
			t.Fatalf("RenderBundleMerge: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			"Summary",
			"+0  added from stale-backup.npb",
			"48  already in workspace",
			"(shared with stale-backup.npb)",
			"5  in workspace only",
			"(not in stale-backup.npb)",
			"Conflicts: 0",
			"Structural Anomalies: 0",
			"[DRY RUN]",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("output missing %q in:\n%s", want, out)
			}
		}
		if !strings.Contains(out, "\x1b[2m") {
			t.Errorf("expected dim styling on +0 row and parentheticals in:\n%s", out)
		}
		if strings.Contains(out, "\x1b[38;5;78m") || strings.Contains(out, "\x1b[32m") {
			t.Errorf("stale backup with +0 added and [DRY RUN] must not emit green ANSI escapes:\n%s", out)
		}
	})

	t.Run("committed merge with zero local-only renders +N in green bold, zero row in dim, and [MERGED]", func(t *testing.T) {
		t.Parallel()

		// Given:
		var buf bytes.Buffer
		cfg := Config{StdoutIsTTY: true, TermWidth: 80}
		report := domain.MergeReport{
			OperationsAdded:          8,
			OperationsAlreadyPresent: 48,
			OperationsLocalOnly:      0,
		}

		// When:
		err := RenderBundleMerge(&buf, cfg, "peer.npb", false, report)
		// Then:
		if err != nil {
			t.Fatalf("RenderBundleMerge: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			"Summary",
			"+8  added from peer.npb",
			"48  already in workspace",
			"0  in workspace only (not in peer.npb)",
			"[MERGED]",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("output missing %q in:\n%s", want, out)
			}
		}
		if !strings.Contains(out, "\x1b[38;5;78m") {
			t.Errorf("expected green ANSI escape on +8 added and [MERGED] in:\n%s", out)
		}
	})

	t.Run("NO_COLOR strips all ANSI escapes while preserving full Summary structure", func(t *testing.T) {
		t.Parallel()

		// Given:
		var buf bytes.Buffer
		cfg := Config{StdoutIsTTY: true, TermWidth: 80, NoColor: "1"}
		report := domain.MergeReport{
			OperationsAdded:          0,
			OperationsAlreadyPresent: 2,
			OperationsLocalOnly:      1,
		}

		// When:
		err := RenderBundleMerge(&buf, cfg, "stale.npb", true, report)
		// Then:
		if err != nil {
			t.Fatalf("RenderBundleMerge: %v", err)
		}
		out := buf.String()
		if strings.Contains(out, "\x1b[") {
			t.Errorf("NO_COLOR=1 emitted ANSI escape: %q", out)
		}
		for _, want := range []string{"Summary", "+0  added from stale.npb", "2  already in workspace", "1  in workspace only", "[DRY RUN]"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in:\n%s", want, out)
			}
		}
	})

	t.Run("narrow 60-column viewport wraps long conflict rows and long bundle names cleanly", func(t *testing.T) {
		t.Parallel()

		// Given:
		var buf bytes.Buffer
		cfg := Config{StdoutIsTTY: true, TermWidth: 60}
		report := domain.MergeReport{
			OperationsAdded:          3,
			OperationsAlreadyPresent: 10,
			OperationsLocalOnly:      2,
			Conflicts: []domain.MergeConflict{
				{
					TicketID:   "NITPICKING-a1b2c",
					Category:   domain.ConflictConcurrentLabelWrite,
					FieldOrKey: new("environment"),
					LocalOp: domain.ConflictOpRef{
						OpID:     "op_01JD9K2A8M",
						Author:   "alice",
						WallTime: time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC),
					},
					IncomingOp: domain.ConflictOpRef{
						OpID:     "op_01JD9K5P1Q",
						Author:   "codex-worker-auth-04",
						WallTime: time.Date(2026, 12, 6, 14, 1, 12, 400_000_000, time.UTC),
					},
					Winner: domain.ConflictWinnerIncoming,
				},
			},
			StructuralAnomalies: []domain.StructuralAnomaly{
				{Type: domain.AnomalyDanglingParent, TicketIDs: []string{"NITPICKING-a1b2c", "NITPICKING-d3e4f", "NITPICKING-g5h6j"}},
			},
		}

		// When:
		err := RenderBundleMerge(&buf, cfg, "very-long-team-backup-bundle-2026-12-09.npb", true, report)
		// Then:
		if err != nil {
			t.Fatalf("RenderBundleMerge: %v", err)
		}
		out := buf.String()
		for i, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
			if w := VisibleDisplayWidth(line); w > 60 {
				t.Errorf("line %d exceeds 60 columns (%d): %q", i+1, w, line)
			}
		}
		if !strings.Contains(out, "key:") {
			t.Errorf("expected key: label for concurrent_label_write in:\n%s", out)
		}
	})

	t.Run("16-color xterm degrades without 256-color escapes", func(t *testing.T) {
		t.Parallel()

		// Given:
		var buf bytes.Buffer
		cfg := Config{StdoutIsTTY: true, Term: "xterm", TermWidth: 80}
		report := domain.MergeReport{
			OperationsAdded:          2,
			OperationsAlreadyPresent: 3,
			OperationsLocalOnly:      1,
			Conflicts: []domain.MergeConflict{
				{
					TicketID:   "AUTH-4c5d6",
					Category:   domain.ConflictConcurrentFieldWrite,
					FieldOrKey: new("priority"),
					LocalOp: domain.ConflictOpRef{
						OpID:     "op_1",
						Author:   "alice",
						WallTime: time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC),
					},
					IncomingOp: domain.ConflictOpRef{
						OpID:     "op_2",
						Author:   "bob",
						WallTime: time.Date(2026, 12, 6, 14, 1, 0, 0, time.UTC),
					},
					Winner: domain.ConflictWinnerIncoming,
				},
			},
			StructuralAnomalies: []domain.StructuralAnomaly{
				{Type: domain.AnomalyParentCycle, TicketIDs: []string{"AUTH-1", "AUTH-2"}},
			},
		}

		// When:
		err := RenderBundleMerge(&buf, cfg, "peer.npb", true, report)
		// Then:
		if err != nil {
			t.Fatalf("RenderBundleMerge: %v", err)
		}
		out := buf.String()
		if strings.Contains(out, "\x1b[38;5;") {
			t.Errorf("16-color xterm emitted 256-color escape:\n%s", out)
		}
		for _, want := range []string{"\x1b[36m", "\x1b[33m", "\x1b[31m", "\x1b[32m"} {
			if !strings.Contains(out, want) {
				t.Errorf("16-color xterm missing %q in:\n%s", want, out)
			}
		}
	})
}

func TestRenderBundleCombine_OptionBLayoutAndColorDiscipline(t *testing.T) {
	t.Parallel()

	t.Run("renders Output and non-cyan Prefix at top, Conflicts, bottom Summary naming first input, and [COMBINED]", func(t *testing.T) {
		t.Parallel()

		// Given:
		var buf bytes.Buffer
		cfg := Config{StdoutIsTTY: true, TermWidth: 80}
		report := domain.MergeReport{
			OperationsAdded:          12,
			OperationsAlreadyPresent: 48,
			OperationsLocalOnly:      5,
			Conflicts: []domain.MergeConflict{
				{
					TicketID:   "AUTH-4c5d6",
					Category:   domain.ConflictConcurrentFieldWrite,
					FieldOrKey: new("priority"),
					LocalOp: domain.ConflictOpRef{
						OpID:     "op_01JD9K2A8M",
						Author:   "alice",
						WallTime: time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC),
					},
					IncomingOp: domain.ConflictOpRef{
						OpID:     "op_01JD9K5P1Q",
						Author:   "bob-laptop",
						WallTime: time.Date(2026, 12, 6, 14, 1, 12, 400_000_000, time.UTC),
					},
					Winner: domain.ConflictWinnerIncoming,
				},
			},
		}

		// When:
		err := RenderBundleCombine(&buf, cfg, "combined.npb", "AUTH", 1, 65, "/in/alice.npb", report)
		// Then:
		if err != nil {
			t.Fatalf("RenderBundleCombine: %v", err)
		}
		out := buf.String()

		ordered := []string{
			"Output:",
			"combined.npb",
			"Prefix:",
			"AUTH",
			"Bundle version:",
			"Total operations:",
			"65",
			"Conflicts (1)",
			"Summary",
			"+12  added from other inputs",
			"48  already in alice.npb",
			"(shared with other inputs)",
			"5  in alice.npb only",
			"(not in other inputs)",
			"1  conflict",
			"0 structural anomalies",
			"[COMBINED]",
		}
		lastIdx := -1
		for _, tok := range ordered {
			idx := strings.Index(out, tok)
			if idx <= lastIdx {
				t.Fatalf("token %q missing or out of order (idx=%d, last=%d) in:\n%s", tok, idx, lastIdx, out)
			}
			lastIdx = idx
		}

		// Prefix must never be styled in cyan.
		if strings.Contains(out, "\x1b[38;5;80mAUTH") || strings.Contains(out, "\x1b[36mAUTH\x1b[0m") {
			t.Errorf("Prefix AUTH must not be cyan:\n%s", out)
		}
		// No blue on counts.
		if strings.Contains(out, "\x1b[38;5;75m") || strings.Contains(out, "\x1b[34m") {
			t.Errorf("unexpected blue ANSI escape in output:\n%s", out)
		}

		for i, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
			if w := VisibleDisplayWidth(line); w > 80 {
				t.Errorf("line %d exceeds 80 columns (%d): %q", i+1, w, line)
			}
		}
	})
}
