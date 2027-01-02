package ui_test

import (
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
)

func readGolden(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(os.DirFS("testdata"), name)
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	return string(b)
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	want := readGolden(t, name)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("%s mismatch (-want +got):\n%s", name, diff)
	}
}

func TestUI_GoldenTablesAndDetailViews(t *testing.T) {
	t.Parallel()

	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	createdMS := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC).UnixMilli()
	claimedMS := time.Date(2026, 12, 15, 11, 30, 0, 0, time.UTC).UnixMilli()

	t.Run("ready table", func(t *testing.T) {
		t.Parallel()

		// Given
		tickets := []*core.TicketView{
			{TicketID: "APP-111111", Title: "Fix login timeout", Priority: crdt.PriorityP0},
			{TicketID: "APP-222222", Title: "Add golden tests for tables", Priority: crdt.PriorityP2},
		}

		// When
		got := ui.RenderReady(tickets, []string{"priority:asc"}, true, cfg, theme)

		// Then
		checkGolden(t, "ready_table.golden", got)
	})

	t.Run("query list table", func(t *testing.T) {
		t.Parallel()

		// Given
		tickets := []*core.TicketView{
			{TicketID: "APP-111111", Title: "Ready leaf", Priority: crdt.PriorityP1, State: crdt.StateOpen, Ready: true},
			{TicketID: "APP-222222", Title: "Claimed task", Priority: crdt.PriorityP2, State: crdt.StateOpen, Claimed: true},
			{TicketID: "APP-333333", Title: "Done task", Priority: crdt.PriorityP3, State: crdt.StateClosed},
			{TicketID: "APP-444444", Title: "Open parent", Priority: crdt.PriorityP4, State: crdt.StateOpen, ChildCount: 2},
		}

		// When
		got := ui.RenderQueryList(tickets, nil, true, "No tickets matched.", cfg, theme)

		// Then
		checkGolden(t, "query_list_table.golden", got)
	})

	t.Run("label list table", func(t *testing.T) {
		t.Parallel()

		// Given
		groups := []core.LabelListGroup{
			{
				Key: "area",
				Values: []core.LabelValueStat{
					{Value: "cli", Total: 4, Open: 2, Deferred: 1, Closed: 1},
				},
			},
			{
				Key: "type",
				Values: []core.LabelValueStat{
					{Value: "test", Total: 2, Open: 2, Deferred: 0, Closed: 0},
				},
			},
		}

		// When
		got := ui.RenderLabelList(groups, true, cfg, theme)

		// Then
		checkGolden(t, "label_list_table.golden", got)
	})

	t.Run("ticket show detail", func(t *testing.T) {
		t.Parallel()

		// Given
		tv := &core.TicketView{
			TicketID:           "APP-111111",
			Title:              "Wire CLI commands",
			Description:        "Check flags and exit codes.",
			AcceptanceCriteria: "- All commands covered",
			Priority:           crdt.PriorityP1,
			State:              crdt.StateOpen,
			Author:             "alice",
			Parent:             new("APP-000000"),
			Labels:             map[string]string{"cli": "both", "type": "test"},
			CreatedAtMS:        createdMS,
			Ready:              false,
			ReasonsNotReady:    []string{"claimed", "blocked"},
			Claimed:            true,
			ClaimAuthor:        new("agent-1"),
			ClaimedAtMS:        &claimedMS,
			BlockedBy:          []string{"APP-999999"},
			ChildCount:         0,
			Comments: []core.CommentView{
				{
					CommentID:             "APP-111111-c000001",
					Author:                "alice",
					Body:                  "Initial note.",
					CreatedAtMS:           claimedMS,
					PossiblyDivergedSlots: []string{"title"},
				},
			},
		}

		// When
		got := ui.RenderTicketShow(tv, true, now, cfg, theme)

		// Then
		checkGolden(t, "ticket_show_detail.golden", got)
	})

	t.Run("rel summary detail", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelSummaryResult{
			Hierarchies: []core.HierarchyComponent{
				{
					RootIDs:   []string{"AUTH-0r0t1v"},
					MemberIDs: []string{"AUTH-0r0t1v", "AUTH-2d4f8h", "AUTH-4c5d6e"},
					Edges: []core.HierarchyEdge{
						{ChildID: "AUTH-2d4f8h", ParentID: "AUTH-0r0t1v"},
						{ChildID: "AUTH-4c5d6e", ParentID: "AUTH-0r0t1v"},
					},
				},
			},
			BlockingChains: []core.BlockingChainComponent{
				{
					MemberIDs: []string{"AUTH-0r0t1v", "AUTH-8z2v4w"},
					Edges: []core.BlockingEdge{
						{BlockerID: "AUTH-8z2v4w", BlockedID: "AUTH-0r0t1v"},
					},
				},
				{
					MemberIDs: []string{"AUTH-2d4f8h", "AUTH-4c5d6e", "AUTH-7k2m9p", "AUTH-9p1q2r"},
					Edges: []core.BlockingEdge{
						{BlockerID: "AUTH-2d4f8h", BlockedID: "AUTH-4c5d6e"},
						{BlockerID: "AUTH-4c5d6e", BlockedID: "AUTH-9p1q2r"},
						{BlockerID: "AUTH-7k2m9p", BlockedID: "AUTH-2d4f8h"},
						{BlockerID: "AUTH-7k2m9p", BlockedID: "AUTH-4c5d6e"},
					},
				},
				{
					MemberIDs:    []string{"AUTH-8c1d2e", "AUTH-8c1d3e"},
					BlockerCycle: true,
					Edges: []core.BlockingEdge{
						{BlockerID: "AUTH-8c1d2e", BlockedID: "AUTH-8c1d3e"},
						{BlockerID: "AUTH-8c1d3e", BlockedID: "AUTH-8c1d2e"},
					},
				},
			},
			RelatedClusters: []core.RelatedCluster{
				{MemberIDs: []string{"AUTH-3x8y1z", "AUTH-4c5d6e", "AUTH-9p1q2r"}},
			},
		}

		// When
		got := ui.RenderRelSummary(res, cfg, theme)

		// Then
		checkGolden(t, "rel_summary_detail.golden", got)
	})

	t.Run("rel tree detail", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelTreeResult{
			FocusedID: "APP-222222",
			Expand:    core.ExpandTarget,
			Root: &core.TreeNode{
				TicketID: "APP-000000",
				Title:    "Root Epic",
				Priority: crdt.PriorityP1,
				State:    crdt.StateOpen,
				Expanded: true,
				Children: []*core.TreeNode{
					{
						TicketID: "APP-222222",
						Title:    "Focused Child",
						Priority: crdt.PriorityP2,
						State:    crdt.StateOpen,
						Focused:  true,
						Expanded: true,
					},
					{
						TicketID:   "APP-333333",
						Title:      "Collapsed Sibling",
						Priority:   crdt.PriorityP3,
						State:      crdt.StateClosed,
						ChildCount: 2,
						Expanded:   false,
					},
				},
			},
		}

		// When
		got := ui.RenderRelTree(res, true, cfg, theme)

		// Then
		checkGolden(t, "rel_tree_detail.golden", got)
	})

	t.Run("bundle compare detail", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.BundleCompareResult{
			FirstLabel:  ".np",
			SecondLabel: "peer.npb",
			FirstIsWS:   true,
			Result: core.CompareResult{
				Prefix:          "APP",
				CommonCount:     10,
				CommonLatestMS:  &createdMS,
				FirstOnlyCount:  1,
				FirstLatestMS:   &claimedMS,
				SecondOnlyCount: 2,
				SecondLatestMS:  &claimedMS,
			},
		}

		// When
		got := ui.RenderBundleCompare(res, now, cfg, theme)

		// Then
		checkGolden(t, "bundle_compare_detail.golden", got)
	})

	t.Run("markdown codex layout", func(t *testing.T) {
		t.Parallel()

		// Given
		src := strings.Join([]string{
			"Nitpicking Overview",
			"===================",
			"",
			"Local-first issue tracking with `CRDT` merges, **bold emphasis**, *italic prose*, and ~~old caps~~ removed. See [spec](https://example.com/spec) and <ticket_id>.",
			"",
			"## Highlights",
			"",
			"- Full TTY width wrapping with exact hanging indentation across long bullet lines.",
			"- Collision-free local claims with one-time `claim_token` secrets.",
			"",
			"1. Initialize `.np/` with `nitpicking workspace init APP`.",
			"2. Claim ready leaf work with `nit claim next`.",
			"",
			"> Keep non-TTY piped output verbatim and unwrapped.",
			"",
			"```sh",
			"make build && make test-all",
			"```",
			"",
			"| Dimension | nitpicking | nit |",
			"| --- | --- | --- |",
			"| Audience | Human developers | Autonomous agents |",
			"| Output | Styled TTY with `lipgloss/v2` and GFM Markdown | Strict RFC 8259 JSON on `stdout` and `stderr` |",
			"",
		}, "\n")

		// When
		got := ui.RenderMarkdown(src, cfg, theme, "  ", "")

		// Then
		checkGolden(t, "markdown_codex_layout.golden", got)
	})
}

func TestRenderBundleCompare_RelationLines(t *testing.T) {
	t.Parallel()

	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name     string
		first    int
		second   int
		wantText string
	}{
		{name: "equal", first: 0, second: 0, wantText: "Relation:   equal"},
		{name: "subset", first: 0, second: 2, wantText: "Relation:   first is a subset of second"},
		{name: "superset", first: 3, second: 0, wantText: "Relation:   first is a superset of second"},
		{name: "diverged", first: 1, second: 2, wantText: "Relation:   diverged"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			res := core.BundleCompareResult{
				FirstLabel:  "a.npb",
				SecondLabel: "b.npb",
				Result: core.CompareResult{
					Prefix:          "APP",
					CommonCount:     5,
					FirstOnlyCount:  tc.first,
					SecondOnlyCount: tc.second,
				},
			}

			// When
			got := ui.RenderBundleCompare(res, now, cfg, theme)

			// Then
			if !strings.Contains(got, tc.wantText) {
				t.Fatalf("expected %q in output:\n%s", tc.wantText, got)
			}
		})
	}
}
