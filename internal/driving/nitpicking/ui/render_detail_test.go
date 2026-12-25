package ui_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

func sampleTicketWithComments() (*core.TicketView, time.Time) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	createdMS := time.Date(2026, 12, 1, 14, 22, 5, 0, time.UTC).UnixMilli()
	c1MS := time.Date(2026, 12, 2, 9, 15, 0, 0, time.UTC).UnixMilli()
	c2MS := time.Date(2026, 12, 6, 16, 45, 12, 0, time.UTC).UnixMilli()
	c3MS := time.Date(2026, 12, 7, 10, 12, 33, 0, time.UTC).UnixMilli()

	tv := &core.TicketView{
		TicketID:    "AUTH-4c5d6e",
		Title:       "Rotate signing keys without dropping sessions",
		Priority:    crdt.PriorityP1,
		State:       crdt.StateOpen,
		Author:      "alice",
		CreatedAtMS: createdMS,
		Ready:       true,
		ChildCount:  0,
		Comments: []core.CommentView{
			{
				CommentID:   "AUTH-4c5d6e-c7k2m9p",
				Author:      "alice",
				CreatedAtMS: c1MS,
				Body: strings.Join([]string{
					"Confirmed with ops that the rotation window should default to 24 hours.",
					"",
					"## Rollout Notes",
					"",
					"- Rotate staging keys first and monitor JWT verification errors.",
					"- Keep the retiring key active for one full TTL window.",
				}, "\n"),
			},
			{
				CommentID:             "AUTH-4c5d6e-c9a4k7m",
				Author:                "brisk-heron-6cee3ef7",
				CreatedAtMS:           c2MS,
				PossiblyDivergedSlots: []string{"description", "acceptance_criteria"},
				Body:                  "Dual-key verification is live on staging.",
			},
			{
				CommentID:   "AUTH-4c5d6e-c2p9v4q",
				Author:      "bob",
				CreatedAtMS: c3MS,
				Body:        "Approved for production rollout; proceed once CI is green.",
			},
		},
	}
	return tv, now
}

func commentsSection(t *testing.T, rendered string) string {
	t.Helper()
	idx := strings.Index(rendered, "Comments (")
	if idx < 0 {
		t.Fatalf("expected Comments section in output:\n%s", rendered)
	}
	return rendered[idx:]
}

func TestRenderTicketShow_IncludeComments_OpenRightRailPlain(t *testing.T) {
	t.Parallel()

	// Given
	tv, now := sampleTicketWithComments()
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)

	// When
	got := ui.RenderTicketShow(tv, true, now, cfg, theme)

	// Then
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("expected no ANSI escape sequences in NO_COLOR output, got:\n%q", got)
	}
	if strings.Contains(got, "Hint: Pass --include-comments") {
		t.Fatalf("expected --include-comments hint to be omitted when comments are included, got:\n%s", got)
	}

	wantComments := strings.Join([]string{
		"Comments (3) ───────────────────────────────────────────────────────────────────",
		"",
		"╭─ alice · 2026-12-02 09:15:00Z · AUTH-4c5d6e-c7k2m9p",
		"│",
		"│ Confirmed with ops that the rotation window should default to 24 hours.",
		"│",
		"│ ## Rollout Notes",
		"│",
		"│ • Rotate staging keys first and monitor JWT verification errors.",
		"│ • Keep the retiring key active for one full TTL window.",
		"",
		"╭─ brisk-heron-6cee3ef7 · 2026-12-06 16:45:12Z · AUTH-4c5d6e-c9a4k7m",
		"│ possibly diverged: description, acceptance_criteria",
		"│",
		"│ Dual-key verification is live on staging.",
		"",
		"╭─ bob · 2026-12-07 10:12:33Z · AUTH-4c5d6e-c2p9v4q",
		"│",
		"│ Approved for production rollout; proceed once CI is green.",
		"",
	}, "\n")

	if diff := cmp.Diff(wantComments, commentsSection(t, got)); diff != "" {
		t.Fatalf("comments section mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderTicketShow_IncludeComments_ColorStyling(t *testing.T) {
	t.Parallel()

	// Given
	tv, now := sampleTicketWithComments()
	// 74-character line: fits in 80 columns behind 2-col "│ " prefix without wrapping.
	line74 := "Confirming that a seventy-four character line stays unwrapped in color TTY"
	tv.Comments[2].Body = line74
	cfg := ui.DisplayConfig{IsTTY: true, Color: true, Width: 80}
	theme := ui.NewTheme(true)

	// When
	got := ui.RenderTicketShow(tv, true, now, cfg, theme)

	// Then
	if !strings.Contains(got, "\x1b[") {
		t.Fatalf("expected ANSI escape sequences when color is enabled, got:\n%q", got)
	}

	dimElbow := theme.S(theme.Dim, "╭─")
	dimRail := theme.S(theme.Dim, "│")
	authorStyled := theme.S(theme.WhiteBold, "brisk-heron-6cee3ef7")
	metaStyled := theme.S(theme.Dim, "· 2026-12-06 16:45:12Z · AUTH-4c5d6e-c9a4k7m")
	wantHeader := dimElbow + " " + authorStyled + " " + metaStyled
	wantAdvisory := dimRail + " " + theme.S(theme.Yellow, "possibly diverged:") + " description, acceptance_criteria"
	wantSpacer := "\n" + dimRail + "\n"
	wantBody := dimRail + " Dual-key verification is live on staging."
	wantUnwrapped74 := dimRail + " " + line74 + "\n"

	for _, want := range []string{wantHeader, wantAdvisory, wantSpacer, wantBody, wantUnwrapped74} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected styled fragment %q in output:\n%q", want, got)
		}
	}
}

func TestRenderTicketShow_IncludeComments_CodeBlockBlankLineHasNoTrailingSpaces(t *testing.T) {
	t.Parallel()

	// Given
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	createdMS := time.Date(2026, 12, 2, 9, 15, 0, 0, time.UTC).UnixMilli()
	tv := &core.TicketView{
		TicketID:    "AUTH-4c5d6e",
		Title:       "Code block blank line test",
		Priority:    crdt.PriorityP2,
		State:       crdt.StateOpen,
		Author:      "alice",
		CreatedAtMS: createdMS,
		Ready:       true,
		Comments: []core.CommentView{
			{
				CommentID:   "AUTH-4c5d6e-c7k2m9p",
				Author:      "alice",
				CreatedAtMS: createdMS,
				Body:        "```go\nfunc a() {}\n\nfunc b() {}\n```",
			},
		},
	}
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)

	// When
	got := ui.RenderTicketShow(tv, true, now, cfg, theme)

	// Then
	wantComments := strings.Join([]string{
		"Comments (1) ───────────────────────────────────────────────────────────────────",
		"",
		"╭─ alice · 2026-12-02 09:15:00Z · AUTH-4c5d6e-c7k2m9p",
		"│",
		"│   func a() {}",
		"│",
		"│   func b() {}",
		"",
	}, "\n")

	if diff := cmp.Diff(wantComments, commentsSection(t, got)); diff != "" {
		t.Fatalf("code block comments section mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderTicketShow_IncludeComments_PipedNonTTYUnwrappedBehindRail(t *testing.T) {
	t.Parallel()

	// Given
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	createdMS := time.Date(2026, 12, 2, 9, 15, 0, 0, time.UTC).UnixMilli()
	longLine := "This is a deliberately long single line in a piped comment body that exceeds eighty and even ninety-six columns without wrapping."
	tv := &core.TicketView{
		TicketID:    "AUTH-4c5d6e",
		Title:       "Piped comment test",
		Priority:    crdt.PriorityP2,
		State:       crdt.StateOpen,
		Author:      "alice",
		CreatedAtMS: createdMS,
		Ready:       true,
		Comments: []core.CommentView{
			{
				CommentID:   "AUTH-4c5d6e-c7k2m9p",
				Author:      "alice",
				CreatedAtMS: createdMS,
				Body:        longLine + "\n\nSecond paragraph.",
			},
		},
	}
	cfg := ui.DisplayConfig{IsTTY: false, Color: false, Width: 40}
	theme := ui.NewTheme(false)

	// When
	got := ui.RenderTicketShow(tv, true, now, cfg, theme)

	// Then
	wantComments := strings.Join([]string{
		"Comments (1) ───────────────────────────",
		"",
		"╭─ alice · 2026-12-02 09:15:00Z · AUTH-4c5d6e-c7k2m9p",
		"│",
		"│ " + longLine,
		"│",
		"│ Second paragraph.",
		"",
	}, "\n")

	if diff := cmp.Diff(wantComments, commentsSection(t, got)); diff != "" {
		t.Fatalf("piped comments section mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderTicketShow_SummaryMode_Unchanged(t *testing.T) {
	t.Parallel()

	// Given
	tv, now := sampleTicketWithComments()
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)

	// When
	got := ui.RenderTicketShow(tv, false, now, cfg, theme)

	// Then
	wantComments := strings.Join([]string{
		"Comments (3) ───────────────────────────────────────────────────────────────────",
		"  AUTH-4c5d6e-c7k2m9p  alice · 2026-12-02 09:15:00Z",
		"  AUTH-4c5d6e-c9a4k7m  brisk-heron-6cee3ef7 · 2026-12-06 16:45:12Z",
		"  possibly diverged: description, acceptance_criteria",
		"  AUTH-4c5d6e-c2p9v4q  bob · 2026-12-07 10:12:33Z",
		"",
		"Hint: Pass --include-comments to display full comment bodies.",
		"",
	}, "\n")

	if diff := cmp.Diff(wantComments, commentsSection(t, got)); diff != "" {
		t.Fatalf("summary comments section mismatch (-want +got):\n%s", diff)
	}
	if strings.Contains(got, "╭─") {
		t.Fatalf("expected no rail elbow in summary mode, got:\n%s", got)
	}
	if strings.Contains(got, "Confirmed with ops") {
		t.Fatalf("expected comment bodies omitted in summary mode, got:\n%s", got)
	}
}

func hierarchiesSection(t *testing.T, rendered string) string {
	t.Helper()
	idx := strings.Index(rendered, "Blocking Chains (")
	if idx < 0 {
		t.Fatalf("expected Blocking Chains section in output:\n%s", rendered)
	}
	return rendered[:idx]
}

func TestRenderRelSummary_Hierarchies_BlankLineBetweenComponents(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		hierarchies []core.HierarchyComponent
		want        string
	}{
		{
			name:        "zero hierarchies",
			hierarchies: nil,
			want: strings.Join([]string{
				"Hierarchies (0) ────────────────────────────────────────────────────────────────",
				"",
				"",
			}, "\n"),
		},
		{
			name: "single hierarchy",
			hierarchies: []core.HierarchyComponent{
				{
					RootIDs:   []string{"AUTH-0r0t1v"},
					MemberIDs: []string{"AUTH-0r0t1v", "AUTH-2d4f8h"},
					Edges: []core.HierarchyEdge{
						{ChildID: "AUTH-2d4f8h", ParentID: "AUTH-0r0t1v"},
					},
				},
			},
			want: strings.Join([]string{
				"Hierarchies (1) ────────────────────────────────────────────────────────────────",
				"  #1  AUTH-0r0t1v (2 tickets)",
				"      \\- AUTH-2d4f8h",
				"",
				"",
			}, "\n"),
		},
		{
			name: "multiple hierarchies separated by one blank line",
			hierarchies: []core.HierarchyComponent{
				{
					RootIDs:   []string{"AUTH-0r0t1v"},
					MemberIDs: []string{"AUTH-0r0t1v", "AUTH-2d4f8h", "AUTH-4c5d6e"},
					Edges: []core.HierarchyEdge{
						{ChildID: "AUTH-2d4f8h", ParentID: "AUTH-0r0t1v"},
						{ChildID: "AUTH-4c5d6e", ParentID: "AUTH-0r0t1v"},
					},
				},
				{
					RootIDs:   []string{"AUTH-592dz5"},
					MemberIDs: []string{"AUTH-592dz5", "AUTH-51z324"},
					Edges: []core.HierarchyEdge{
						{ChildID: "AUTH-51z324", ParentID: "AUTH-592dz5"},
					},
				},
				{
					RootIDs:           []string{"AUTH-8z2v4w"},
					MemberIDs:         []string{"AUTH-8z2v4w", "AUTH-8z2v5w"},
					HasDanglingParent: true,
					Edges: []core.HierarchyEdge{
						{ChildID: "AUTH-8z2v4w", ParentID: "AUTH-dead00", Dangling: true},
						{ChildID: "AUTH-8z2v5w", ParentID: "AUTH-8z2v4w"},
					},
				},
			},
			want: strings.Join([]string{
				"Hierarchies (3) ────────────────────────────────────────────────────────────────",
				"  #1  AUTH-0r0t1v (3 tickets)",
				"      |- AUTH-2d4f8h",
				"      \\- AUTH-4c5d6e",
				"",
				"  #2  AUTH-592dz5 (2 tickets)",
				"      \\- AUTH-51z324",
				"",
				"  #3  AUTH-8z2v4w -> AUTH-dead00 [dangling_parent] (2 tickets)",
				"      \\- AUTH-8z2v5w",
				"",
				"",
			}, "\n"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			res := core.RelSummaryResult{Hierarchies: tc.hierarchies}
			cfg := ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}
			theme := ui.NewTheme(false)

			// When
			got := ui.RenderRelSummary(res, cfg, theme)

			// Then
			if strings.Contains(got, "\x1b[") {
				t.Fatalf("expected no ANSI escape sequences in plain output, got:\n%q", got)
			}
			if diff := cmp.Diff(tc.want, hierarchiesSection(t, got)); diff != "" {
				t.Fatalf("hierarchies section mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRenderRelSummary_Hierarchies_ColorPreservesBlankLineBetweenComponents(t *testing.T) {
	t.Parallel()

	// Given
	res := core.RelSummaryResult{
		Hierarchies: []core.HierarchyComponent{
			{
				RootIDs:   []string{"AUTH-0r0t1v"},
				MemberIDs: []string{"AUTH-0r0t1v", "AUTH-2d4f8h"},
				Edges: []core.HierarchyEdge{
					{ChildID: "AUTH-2d4f8h", ParentID: "AUTH-0r0t1v"},
				},
			},
			{
				RootIDs:   []string{"AUTH-592dz5"},
				MemberIDs: []string{"AUTH-592dz5", "AUTH-51z324"},
				Edges: []core.HierarchyEdge{
					{ChildID: "AUTH-51z324", ParentID: "AUTH-592dz5"},
				},
			},
		},
	}
	cfg := ui.DisplayConfig{IsTTY: true, Color: true, Width: 80}
	theme := ui.NewTheme(true)

	// When
	got := ui.RenderRelSummary(res, cfg, theme)

	// Then
	if !strings.Contains(got, "\x1b[") {
		t.Fatalf("expected ANSI escape sequences when color is enabled, got:\n%q", got)
	}
	wantSep := "      " + theme.S(theme.Dim, "└─ ") + theme.S(theme.Cyan, "AUTH-2d4f8h") + "\n\n  " + theme.S(theme.Dim, "#2") + "  "
	if !strings.Contains(got, wantSep) {
		t.Fatalf("expected single blank line between #1 and #2 in colored output:\ngot:  %q\nwant substring: %q", got, wantSep)
	}
}

func TestRenderQueryTally_CommentsSection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		res      core.TallyResult
		wantSubs []string
	}{
		{
			name: "zero comments",
			res:  core.TallyResult{ReasonsNotReady: map[string]int{}},
			wantSubs: []string{
				"Comments (0 total)",
				"open: 0   deferred: 0   closed: 0",
			},
		},
		{
			name: "populated comments across all states",
			res: core.TallyResult{
				Total:           3,
				Open:            1,
				Deferred:        1,
				Closed:          1,
				Ready:           1,
				Comments:        core.TallyComments{Total: 18, Open: 10, Deferred: 2, Closed: 6},
				ReasonsNotReady: map[string]int{"deferred": 1, "closed": 1},
			},
			wantSubs: []string{
				"Comments (18 total)",
				"open: 10   deferred: 2   closed: 6",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			cfg := ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}
			theme := ui.NewTheme(false)

			// When
			got := ui.RenderQueryTally(tc.res, cfg, theme)

			// Then
			for _, sub := range tc.wantSubs {
				if !strings.Contains(got, sub) {
					t.Errorf("expected %q in rendered tally:\n%s", sub, got)
				}
			}
			commentsIdx := strings.Index(got, "Comments (")
			reasonsIdx := strings.Index(got, "Reasons Not Ready")
			if commentsIdx < 0 || reasonsIdx < 0 || commentsIdx >= reasonsIdx {
				t.Errorf("expected Comments section before Reasons Not Ready section:\n%s", got)
			}
		})
	}
}

func TestRenderRelSummary_AccessibleDisablesANSIAllSections(t *testing.T) {
	t.Parallel()

	baseRes := core.RelSummaryResult{
		Hierarchies: []core.HierarchyComponent{
			{
				RootIDs:   []string{"AUTH-0r0t1v"},
				MemberIDs: []string{"AUTH-0r0t1v", "AUTH-2d4f8h"},
				Edges: []core.HierarchyEdge{
					{ChildID: "AUTH-2d4f8h", ParentID: "AUTH-0r0t1v"},
				},
			},
		},
		BlockingChains: []core.BlockingChainComponent{
			{
				MemberIDs: []string{"AUTH-111111", "AUTH-222222"},
				Edges: []core.BlockingEdge{
					{BlockerID: "AUTH-111111", BlockedID: "AUTH-222222"},
				},
			},
		},
		RelatedClusters: []core.RelatedCluster{
			{
				MemberIDs: []string{"AUTH-333333", "AUTH-444444"},
			},
		},
	}

	envAccessible := func(k string) string {
		switch k {
		case "TERM":
			return "xterm-256color"
		case "ACCESSIBLE":
			return "1"
		default:
			return ""
		}
	}

	cases := []struct {
		name          string
		includeClosed bool
		cfg           ui.DisplayConfig
		theme         ui.Theme
		wantScope     string
		wantHint      bool
	}{
		{
			name:          "TTY with ACCESSIBLE=1 via ResolveDisplayConfig (active only)",
			includeClosed: false,
			cfg:           ui.ResolveDisplayConfig(shared.IOStreams{StdoutIsTTY: true}, envAccessible),
			theme:         ui.NewThemeForConfig(ui.ResolveDisplayConfig(shared.IOStreams{StdoutIsTTY: true}, envAccessible)),
			wantScope:     "Active tickets only (open, deferred)",
			wantHint:      true,
		},
		{
			name:          "TTY with ACCESSIBLE=1 via ResolveDisplayConfig (include closed)",
			includeClosed: true,
			cfg:           ui.ResolveDisplayConfig(shared.IOStreams{StdoutIsTTY: true}, envAccessible),
			theme:         ui.NewThemeForConfig(ui.ResolveDisplayConfig(shared.IOStreams{StdoutIsTTY: true}, envAccessible)),
			wantScope:     "All non-deleted tickets (including closed)",
			wantHint:      false,
		},
		{
			name:          "direct caller with Color=true Accessible=true and enabled theme",
			includeClosed: false,
			cfg:           ui.DisplayConfig{IsTTY: true, Color: true, Accessible: true, Width: 80},
			theme:         ui.NewTheme(true),
			wantScope:     "Active tickets only (open, deferred)",
			wantHint:      true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			res := baseRes
			res.IncludeClosed = tc.includeClosed

			// When
			got := ui.RenderRelSummary(res, tc.cfg, tc.theme)

			// Then
			if strings.Contains(got, "\x1b[") {
				t.Fatalf("expected zero ANSI escape sequences across all sections under ACCESSIBLE=1, got:\n%q", got)
			}
			for _, want := range []string{"Hierarchies (1)", "Blocking Chains (1)", "Related Clusters (1)", "AUTH-333333", "AUTH-444444", tc.wantScope} {
				if !strings.Contains(got, want) {
					t.Errorf("expected %q in output:\n%s", want, got)
				}
			}
			hasHint := strings.Contains(got, "Hint: Pass --include-closed to include closed tickets.")
			if hasHint != tc.wantHint {
				t.Errorf("hasHint = %v, want %v:\n%s", hasHint, tc.wantHint, got)
			}
		})
	}
}
