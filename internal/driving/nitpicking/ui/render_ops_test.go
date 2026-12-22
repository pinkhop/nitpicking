package ui

import (
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
)

func TestRenderBundleCombine_NoConflictsOrAnomalies_OmitsTicketsChangedAndShowsCounts(t *testing.T) {
	t.Parallel()

	// Given
	result := core.BundleCombineResult{
		OutputPath:    "combined.npb",
		FirstInput:    "alice.npb",
		Prefix:        "AUTH",
		BundleVersion: 1,
		Report: core.MergeReport{
			AddedCount:       4,
			AlreadyPresent:   10,
			LocalOnlyCount:   2,
			TotalCombinedOps: 16,
		},
	}
	cfg := DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := NewTheme(false)

	// When
	output := RenderBundleCombine(result, cfg, theme)

	// Then
	if strings.Contains(strings.ToLower(output), "tickets changed") {
		t.Errorf("expected combine output to omit Tickets changed, got:\n%s", output)
	}
	wantSummaryLine := "\n  Conflicts: 0  ·  Structural Anomalies: 0\n"
	if !strings.Contains(output, wantSummaryLine) {
		t.Errorf("expected summary line %q in output, got:\n%s", wantSummaryLine, output)
	}
	if !strings.Contains(output, "[COMBINED]") {
		t.Errorf("expected [COMBINED] banner in output, got:\n%s", output)
	}
}

func TestRenderBundleCombine_WithConflictsAndAnomalies_OmitsTicketsChangedAndShowsCounts(t *testing.T) {
	t.Parallel()

	// Given
	result := core.BundleCombineResult{
		OutputPath:    "combined.npb",
		FirstInput:    "alice.npb",
		Prefix:        "AUTH",
		BundleVersion: 1,
		Report: core.MergeReport{
			AddedCount:       5,
			AlreadyPresent:   8,
			LocalOnlyCount:   1,
			TicketsChanged:   3,
			TotalCombinedOps: 14,
			Conflicts: []core.ConflictRecord{
				{
					Category:   "concurrent_field_write",
					TicketID:   "AUTH-4c5d6e",
					FieldOrKey: "priority",
					Winner: core.ConflictOpInfo{
						Side:       "input",
						OpID:       "op_02",
						Author:     "bob",
						WallTimeMS: 1700000002000,
						Value:      "P1",
					},
					Losers: []core.ConflictOpInfo{
						{
							Side:       "input",
							OpID:       "op_01",
							Author:     "alice",
							WallTimeMS: 1700000001000,
							Value:      "P2",
						},
					},
				},
				{
					Category: "superseded_by_close",
					TicketID: "AUTH-7k2m9p",
					Winner: core.ConflictOpInfo{
						Side:       "input",
						OpID:       "op_04",
						Author:     "carol",
						WallTimeMS: 1700000004000,
						Value:      "closed",
					},
					Losers: []core.ConflictOpInfo{
						{
							Side:       "input",
							OpID:       "op_03",
							Author:     "alice",
							WallTimeMS: 1700000003000,
							Value:      "deferred",
						},
					},
				},
			},
			Anomalies: []core.StructuralAnomaly{
				{
					CheckID:   "parent_cycle",
					TicketIDs: []string{"AUTH-6c1y2z", "AUTH-6c1y3z"},
				},
			},
		},
	}
	cfg := DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := NewTheme(false)

	// When
	output := RenderBundleCombine(result, cfg, theme)

	// Then
	if strings.Contains(strings.ToLower(output), "tickets changed") {
		t.Errorf("expected combine output to omit Tickets changed, got:\n%s", output)
	}
	wantSummaryLine := "\n  Conflicts: 2  ·  Structural Anomalies: 1\n"
	if !strings.Contains(output, wantSummaryLine) {
		t.Errorf("expected summary line %q in output, got:\n%s", wantSummaryLine, output)
	}
	if !strings.Contains(output, "Conflicts (2)") {
		t.Errorf("expected Conflicts section in output, got:\n%s", output)
	}
	if !strings.Contains(output, "Structural Anomalies (1)") {
		t.Errorf("expected Structural Anomalies section in output, got:\n%s", output)
	}
}

func TestRenderBundleMerge_Committed_ShowsTicketsChangedAndCounts(t *testing.T) {
	t.Parallel()

	// Given
	result := core.BundleMergeResult{
		InputPath:     "peer.npb",
		WorkspacePath: "/tmp/example/.np",
		DryRun:        false,
		Report: core.MergeReport{
			AddedCount:     6,
			AlreadyPresent: 12,
			LocalOnlyCount: 1,
			TicketsChanged: 3,
			Conflicts: []core.ConflictRecord{
				{
					Category:   "concurrent_field_write",
					TicketID:   "AUTH-4c5d6e",
					FieldOrKey: "priority",
					Winner: core.ConflictOpInfo{
						Side:       "incoming",
						OpID:       "op_02",
						Author:     "bob",
						WallTimeMS: 1700000002000,
						Value:      "P1",
					},
					Losers: []core.ConflictOpInfo{
						{
							Side:       "local",
							OpID:       "op_01",
							Author:     "alice",
							WallTimeMS: 1700000001000,
							Value:      "P2",
						},
					},
				},
			},
			Anomalies: []core.StructuralAnomaly{
				{
					CheckID:   "parent_cycle",
					TicketIDs: []string{"AUTH-6c1y2z", "AUTH-6c1y3z"},
				},
				{
					CheckID:   "dangling_parent",
					TicketIDs: []string{"AUTH-9a1b2c"},
				},
			},
		},
	}
	cfg := DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := NewTheme(false)

	// When
	output := RenderBundleMerge(result, cfg, theme)

	// Then
	wantSummaryLine := "\n  Tickets changed: 3  ·  Conflicts: 1  ·  Structural Anomalies: 2\n"
	if !strings.Contains(output, wantSummaryLine) {
		t.Errorf("expected summary line %q in output, got:\n%s", wantSummaryLine, output)
	}
	if !strings.Contains(output, "[MERGED]") {
		t.Errorf("expected [MERGED] banner in output, got:\n%s", output)
	}
}

func TestRenderBundleMerge_DryRun_ShowsTicketsChangedAndCounts(t *testing.T) {
	t.Parallel()

	// Given
	result := core.BundleMergeResult{
		InputPath:     "peer.npb",
		WorkspacePath: "/tmp/example/.np",
		DryRun:        true,
		Report: core.MergeReport{
			AddedCount:     8,
			AlreadyPresent: 20,
			LocalOnlyCount: 0,
			TicketsChanged: 5,
		},
	}
	cfg := DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := NewTheme(false)

	// When
	output := RenderBundleMerge(result, cfg, theme)

	// Then
	wantSummaryLine := "\n  Tickets changed: 5  ·  Conflicts: 0  ·  Structural Anomalies: 0\n"
	if !strings.Contains(output, wantSummaryLine) {
		t.Errorf("expected summary line %q in output, got:\n%s", wantSummaryLine, output)
	}
	if !strings.Contains(output, "[DRY RUN]") {
		t.Errorf("expected [DRY RUN] banner in output, got:\n%s", output)
	}
}

func TestRenderBundleCombine_WithAnomalies_OmitsWorkspaceDoctorHint(t *testing.T) {
	t.Parallel()

	// Given
	result := core.BundleCombineResult{
		OutputPath:    "combined.npb",
		FirstInput:    "alice.npb",
		Prefix:        "AUTH",
		BundleVersion: 1,
		Report: core.MergeReport{
			AddedCount:       2,
			AlreadyPresent:   5,
			LocalOnlyCount:   1,
			TotalCombinedOps: 8,
			Anomalies: []core.StructuralAnomaly{
				{
					CheckID:   "parent_cycle",
					TicketIDs: []string{"AUTH-6c1y2z", "AUTH-6c1y3z"},
				},
			},
		},
	}
	cfg := DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := NewTheme(false)

	// When
	output := RenderBundleCombine(result, cfg, theme)

	// Then
	if !strings.Contains(output, "Structural Anomalies (1)") {
		t.Errorf("expected Structural Anomalies section in output, got:\n%s", output)
	}
	if strings.Contains(output, "workspace doctor") {
		t.Errorf("expected combine output to omit workspace doctor hint, got:\n%s", output)
	}
	if strings.Contains(output, "Hint:") {
		t.Errorf("expected combine output to omit Hint line, got:\n%s", output)
	}
}

func TestRenderBundleCombine_NoAnomalies_OmitsAnomalyHint(t *testing.T) {
	t.Parallel()

	// Given
	result := core.BundleCombineResult{
		OutputPath:    "combined.npb",
		FirstInput:    "alice.npb",
		Prefix:        "AUTH",
		BundleVersion: 1,
		Report: core.MergeReport{
			AddedCount:       3,
			AlreadyPresent:   7,
			LocalOnlyCount:   0,
			TotalCombinedOps: 10,
		},
	}
	cfg := DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := NewTheme(false)

	// When
	output := RenderBundleCombine(result, cfg, theme)

	// Then
	if strings.Contains(output, "Hint:") {
		t.Errorf("expected combine output without anomalies to omit Hint line, got:\n%s", output)
	}
	if strings.Contains(output, "workspace doctor") {
		t.Errorf("expected combine output without anomalies to omit workspace doctor hint, got:\n%s", output)
	}
}

func TestRenderBundleMerge_CommittedWithAnomalies_ShowsWorkspaceDoctorHint(t *testing.T) {
	t.Parallel()

	// Given
	result := core.BundleMergeResult{
		InputPath:     "peer.npb",
		WorkspacePath: "/tmp/example/.np",
		DryRun:        false,
		Report: core.MergeReport{
			AddedCount:     2,
			AlreadyPresent: 6,
			LocalOnlyCount: 1,
			TicketsChanged: 1,
			Anomalies: []core.StructuralAnomaly{
				{
					CheckID:   "dangling_parent",
					TicketIDs: []string{"AUTH-9a1b2c"},
				},
			},
		},
	}
	cfg := DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := NewTheme(false)

	// When
	output := RenderBundleMerge(result, cfg, theme)

	// Then
	wantHint := "\nHint: Run nitpicking workspace doctor to inspect post-merge anomalies.\n"
	if !strings.Contains(output, wantHint) {
		t.Errorf("expected workspace doctor hint %q in output, got:\n%s", wantHint, output)
	}
	if !strings.Contains(output, "[MERGED]") {
		t.Errorf("expected [MERGED] banner in output, got:\n%s", output)
	}
}

func TestRenderBundleMerge_DryRunWithAnomalies_ShowsWorkspaceDoctorHint(t *testing.T) {
	t.Parallel()

	// Given
	result := core.BundleMergeResult{
		InputPath:     "peer.npb",
		WorkspacePath: "/tmp/example/.np",
		DryRun:        true,
		Report: core.MergeReport{
			AddedCount:     2,
			AlreadyPresent: 6,
			LocalOnlyCount: 1,
			TicketsChanged: 1,
			Anomalies: []core.StructuralAnomaly{
				{
					CheckID:   "parent_cycle",
					TicketIDs: []string{"AUTH-6c1y2z", "AUTH-6c1y3z"},
				},
			},
		},
	}
	cfg := DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := NewTheme(false)

	// When
	output := RenderBundleMerge(result, cfg, theme)

	// Then
	wantHint := "\nHint: Run nitpicking workspace doctor to inspect post-merge anomalies.\n"
	if !strings.Contains(output, wantHint) {
		t.Errorf("expected workspace doctor hint %q in output, got:\n%s", wantHint, output)
	}
	if !strings.Contains(output, "[DRY RUN]") {
		t.Errorf("expected [DRY RUN] banner in output, got:\n%s", output)
	}
}

func TestRenderBundleMerge_NoAnomalies_OmitsWorkspaceDoctorHint(t *testing.T) {
	t.Parallel()

	// Given
	result := core.BundleMergeResult{
		InputPath:     "peer.npb",
		WorkspacePath: "/tmp/example/.np",
		DryRun:        false,
		Report: core.MergeReport{
			AddedCount:     4,
			AlreadyPresent: 10,
			LocalOnlyCount: 0,
			TicketsChanged: 2,
		},
	}
	cfg := DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := NewTheme(false)

	// When
	output := RenderBundleMerge(result, cfg, theme)

	// Then
	if strings.Contains(output, "Hint:") {
		t.Errorf("expected merge output without anomalies to omit Hint line, got:\n%s", output)
	}
	if strings.Contains(output, "workspace doctor") {
		t.Errorf("expected merge output without anomalies to omit workspace doctor hint, got:\n%s", output)
	}
}
