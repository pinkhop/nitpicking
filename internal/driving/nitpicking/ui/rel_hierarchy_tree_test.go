package ui_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

func TestRenderRelSummary_Hierarchies_MultiLevelAndDangling(t *testing.T) {
	t.Parallel()

	t.Run("multi-level branching tree with sorted canonical sibling IDs", func(t *testing.T) {
		t.Parallel()

		// Given: edges supplied out of order to prove sibling sorting.
		res := core.RelSummaryResult{
			Hierarchies: []core.HierarchyComponent{
				{
					RootIDs:   []string{"AUTH-0r0t1v"},
					MemberIDs: []string{"AUTH-0r0t1v", "AUTH-2d4f8h", "AUTH-3x8y1z", "AUTH-4c5d6e", "AUTH-4c5d7e", "AUTH-5t6v7w"},
					Edges: []core.HierarchyEdge{
						{ChildID: "AUTH-4c5d6e", ParentID: "AUTH-0r0t1v"},
						{ChildID: "AUTH-3x8y1z", ParentID: "AUTH-0r0t1v"},
						{ChildID: "AUTH-2d4f8h", ParentID: "AUTH-0r0t1v"},
						{ChildID: "AUTH-5t6v7w", ParentID: "AUTH-2d4f8h"},
						{ChildID: "AUTH-4c5d7e", ParentID: "AUTH-4c5d6e"},
					},
				},
			},
		}

		// When: pure ASCII mode
		gotASCII := hierarchiesSection(t, ui.RenderRelSummary(res, ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}, ui.NewTheme(false)))

		// Then
		wantASCII := strings.Join([]string{
			"Hierarchies (1) ────────────────────────────────────────────────────────────────",
			"  #1  AUTH-0r0t1v (6 tickets)",
			"      |- AUTH-2d4f8h",
			"      |  \\- AUTH-5t6v7w",
			"      |- AUTH-3x8y1z",
			"      \\- AUTH-4c5d6e",
			"         \\- AUTH-4c5d7e",
			"",
			"",
		}, "\n")
		if diff := cmp.Diff(wantASCII, gotASCII); diff != "" {
			t.Fatalf("ASCII multi-level hierarchy mismatch (-want +got):\n%s", diff)
		}

		// When: rich TTY mode
		richTheme := ui.NewTheme(true)
		gotRich := hierarchiesSection(t, ui.RenderRelSummary(res, ui.DisplayConfig{IsTTY: true, Color: true, Width: 80}, richTheme))

		// Then
		for _, want := range []string{
			richTheme.S(richTheme.Dim, "├─ ") + richTheme.S(richTheme.Cyan, "AUTH-2d4f8h"),
			richTheme.S(richTheme.Dim, "│  └─ ") + richTheme.S(richTheme.Cyan, "AUTH-5t6v7w"),
			richTheme.S(richTheme.Dim, "├─ ") + richTheme.S(richTheme.Cyan, "AUTH-3x8y1z"),
			richTheme.S(richTheme.Dim, "└─ ") + richTheme.S(richTheme.Cyan, "AUTH-4c5d6e"),
			richTheme.S(richTheme.Dim, "   └─ ") + richTheme.S(richTheme.Cyan, "AUTH-4c5d7e"),
		} {
			if !strings.Contains(gotRich, want) {
				t.Fatalf("expected rich tree fragment %q in:\n%q", want, gotRich)
			}
		}
	})

	t.Run("one-ticket dangling-parent component shows dangling parent inline on root line", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelSummaryResult{
			Hierarchies: []core.HierarchyComponent{
				{
					RootIDs:           []string{"AUTH-8z2v4w"},
					MemberIDs:         []string{"AUTH-8z2v4w"},
					HasDanglingParent: true,
					Edges: []core.HierarchyEdge{
						{ChildID: "AUTH-8z2v4w", ParentID: "AUTH-dead00", Dangling: true},
					},
				},
			},
		}

		// When
		got := hierarchiesSection(t, ui.RenderRelSummary(res, ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}, ui.NewTheme(false)))

		// Then
		want := strings.Join([]string{
			"Hierarchies (1) ────────────────────────────────────────────────────────────────",
			"  #1  AUTH-8z2v4w -> AUTH-dead00 [dangling_parent] (1 tickets)",
			"",
			"",
		}, "\n")
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("1-ticket dangling-parent mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestRenderRelSummary_Hierarchies_ParentCycles(t *testing.T) {
	t.Parallel()

	t.Run("two-node cycle starts at lexicographically smallest ID with no parent_cycle badge", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelSummaryResult{
			Hierarchies: []core.HierarchyComponent{
				{
					RootIDs:   nil,
					MemberIDs: []string{"AUTH-8c1d2e", "AUTH-8c1d3e"},
					HasCycle:  true,
					Edges: []core.HierarchyEdge{
						{ChildID: "AUTH-8c1d2e", ParentID: "AUTH-8c1d3e"},
						{ChildID: "AUTH-8c1d3e", ParentID: "AUTH-8c1d2e"},
					},
				},
			},
		}

		// When
		got := hierarchiesSection(t, ui.RenderRelSummary(res, ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}, ui.NewTheme(false)))

		// Then
		if strings.Contains(got, "[parent_cycle]") {
			t.Fatalf("unexpected [parent_cycle] header badge in:\n%s", got)
		}
		want := strings.Join([]string{
			"Hierarchies (1) ────────────────────────────────────────────────────────────────",
			"  #1  AUTH-8c1d2e (2 tickets)",
			"      \\- AUTH-8c1d3e",
			"         \\- AUTH-8c1d2e [cycle]",
			"",
			"",
		}, "\n")
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("2-node cycle mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("three-node cycle with attached descendant branches renders without duplication", func(t *testing.T) {
		t.Parallel()

		// Given: cycle APP-bbbbbb -> APP-aaaaaa -> APP-cccccc -> APP-bbbbbb
		// plus non-cycle hanging branch APP-hhhhhh -> APP-aaaaaa and APP-dddddd -> APP-bbbbbb.
		// Lexicographically smallest cycle member is APP-aaaaaa.
		// Under APP-aaaaaa: child APP-cccccc (on cycle) and APP-hhhhhh (hanging).
		// Under APP-cccccc: child APP-bbbbbb (on cycle).
		// Under APP-bbbbbb: child APP-dddddd (hanging) and back-edge APP-aaaaaa [cycle].
		res := core.RelSummaryResult{
			Hierarchies: []core.HierarchyComponent{
				{
					RootIDs:   nil,
					MemberIDs: []string{"APP-aaaaaa", "APP-bbbbbb", "APP-cccccc", "APP-dddddd", "APP-hhhhhh"},
					HasCycle:  true,
					Edges: []core.HierarchyEdge{
						{ChildID: "APP-aaaaaa", ParentID: "APP-bbbbbb"},
						{ChildID: "APP-bbbbbb", ParentID: "APP-cccccc"},
						{ChildID: "APP-cccccc", ParentID: "APP-aaaaaa"},
						{ChildID: "APP-dddddd", ParentID: "APP-bbbbbb"},
						{ChildID: "APP-hhhhhh", ParentID: "APP-aaaaaa"},
					},
				},
			},
		}

		// When: pure ASCII
		gotASCII := hierarchiesSection(t, ui.RenderRelSummary(res, ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}, ui.NewTheme(false)))

		// Then
		if strings.Contains(gotASCII, "[parent_cycle]") {
			t.Fatalf("unexpected [parent_cycle] header badge in:\n%s", gotASCII)
		}
		wantASCII := strings.Join([]string{
			"Hierarchies (1) ────────────────────────────────────────────────────────────────",
			"  #1  APP-aaaaaa (5 tickets)",
			"      |- APP-cccccc",
			"      |  \\- APP-bbbbbb",
			"      |     |- APP-dddddd",
			"      |     \\- APP-aaaaaa [cycle]",
			"      \\- APP-hhhhhh",
			"",
			"",
		}, "\n")
		if diff := cmp.Diff(wantASCII, gotASCII); diff != "" {
			t.Fatalf("3-node cycle with branches mismatch (-want +got):\n%s", diff)
		}

		// When: rich TTY color mode highlights [cycle] in RedBold
		richTheme := ui.NewTheme(true)
		gotRich := hierarchiesSection(t, ui.RenderRelSummary(res, ui.DisplayConfig{IsTTY: true, Color: true, Width: 80}, richTheme))
		if strings.Contains(gotRich, "[parent_cycle]") {
			t.Fatalf("unexpected [parent_cycle] header badge in colored output:\n%s", gotRich)
		}
		wantCycle := richTheme.S(richTheme.Cyan, "APP-aaaaaa") + " " + richTheme.S(richTheme.RedBold, "[cycle]")
		if !strings.Contains(gotRich, wantCycle) {
			t.Fatalf("expected colored [cycle] marker %q in:\n%q", wantCycle, gotRich)
		}
	})

	t.Run("self-loop cycle terminates immediately with [cycle]", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelSummaryResult{
			Hierarchies: []core.HierarchyComponent{
				{
					RootIDs:   nil,
					MemberIDs: []string{"APP-self00"},
					HasCycle:  true,
					Edges: []core.HierarchyEdge{
						{ChildID: "APP-self00", ParentID: "APP-self00"},
					},
				},
			},
		}

		// When
		got := hierarchiesSection(t, ui.RenderRelSummary(res, ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}, ui.NewTheme(false)))

		// Then
		want := strings.Join([]string{
			"Hierarchies (1) ────────────────────────────────────────────────────────────────",
			"  #1  APP-self00 (1 tickets)",
			"      \\- APP-self00 [cycle]",
			"",
			"",
		}, "\n")
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("self-loop cycle mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestRenderRelTree_ParentCycles(t *testing.T) {
	t.Parallel()

	t.Run("cycle with attached branch renders inline [cycle] without [parent_cycle] banner", func(t *testing.T) {
		t.Parallel()

		// Given: path APP-cccccc -> APP-bbbbbb -> APP-aaaaaa (focused), cycle closes APP-aaaaaa -> APP-cccccc.
		// APP-aaaaaa also has hanging descendant APP-hhhhhh.
		res := core.RelTreeResult{
			FocusedID:     "APP-aaaaaa",
			CycleDetected: true,
			CycleParentID: "APP-aaaaaa",
			Expand:        core.ExpandTarget,
			Root: &core.TreeNode{
				TicketID: "APP-cccccc",
				Title:    "Cycle C",
				Priority: crdt.PriorityP2,
				State:    crdt.StateOpen,
				Expanded: true,
				Children: []*core.TreeNode{
					{
						TicketID: "APP-bbbbbb",
						Title:    "Cycle B",
						Priority: crdt.PriorityP2,
						State:    crdt.StateOpen,
						Expanded: true,
						Children: []*core.TreeNode{
							{
								TicketID:   "APP-aaaaaa",
								Title:      "Cycle A",
								Priority:   crdt.PriorityP2,
								State:      crdt.StateOpen,
								Focused:    true,
								Expanded:   true,
								ChildCount: 2,
								Children: []*core.TreeNode{
									{
										TicketID: "APP-hhhhhh",
										Title:    "Hanging branch",
										Priority: crdt.PriorityP3,
										State:    crdt.StateOpen,
										Expanded: true,
									},
								},
							},
						},
					},
				},
			},
		}

		// When: pure ASCII mode
		gotASCII := ui.RenderRelTree(res, true, ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}, ui.NewTheme(false))

		// Then
		if strings.Contains(gotASCII, "[parent_cycle]") {
			t.Fatalf("unexpected [parent_cycle] banner in:\n%s", gotASCII)
		}
		wantASCII := strings.Join([]string{
			"  PRI  STATE     HIERARCHY",
			"  P2   open      APP-cccccc  Cycle C",
			"  P2   open      \\- APP-bbbbbb  Cycle B",
			"> P2   open         \\- APP-aaaaaa  Cycle A",
			"  P3   open            |- APP-hhhhhh  Hanging branch",
			"                       \\- APP-cccccc [cycle]",
			"",
			"> focused ticket  |  (+N children) collapsed branch",
			"",
		}, "\n")
		if diff := cmp.Diff(wantASCII, gotASCII); diff != "" {
			t.Fatalf("ASCII cyclic rel tree mismatch (-want +got):\n%s", diff)
		}

		// When: rich TTY color mode
		richTheme := ui.NewTheme(true)
		gotRich := ui.RenderRelTree(res, true, ui.DisplayConfig{IsTTY: true, Color: true, Width: 80}, richTheme)

		// Then
		if strings.Contains(gotRich, "[parent_cycle]") {
			t.Fatalf("unexpected [parent_cycle] banner in colored output:\n%s", gotRich)
		}
		wantCycleLine := "                 " + richTheme.S(richTheme.Dim, "      └─ ") + richTheme.S(richTheme.Cyan, "APP-cccccc") + " " + richTheme.S(richTheme.RedBold, "[cycle]")
		if !strings.Contains(gotRich, wantCycleLine) {
			t.Fatalf("expected colored inline [cycle] row %q in:\n%q", wantCycleLine, gotRich)
		}
	})

	t.Run("self-loop renders inline [cycle] directly under root", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelTreeResult{
			FocusedID:     "APP-self00",
			CycleDetected: true,
			CycleParentID: "APP-self00",
			Expand:        core.ExpandTarget,
			Root: &core.TreeNode{
				TicketID:   "APP-self00",
				Title:      "Self loop",
				Priority:   crdt.PriorityP2,
				State:      crdt.StateOpen,
				Focused:    true,
				Expanded:   true,
				ChildCount: 1,
			},
		}

		// When
		got := ui.RenderRelTree(res, true, ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}, ui.NewTheme(false))

		// Then
		want := strings.Join([]string{
			"  PRI  STATE     HIERARCHY",
			"> P2   open      APP-self00  Self loop",
			"                 \\- APP-self00 [cycle]",
			"",
			"> focused ticket  |  (+N children) collapsed branch",
			"",
		}, "\n")
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("self-loop rel tree mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("cycle with sibling below root preserves continuation rail down to [cycle]", func(t *testing.T) {
		t.Parallel()

		// Given: root APP-cccccc has two children: APP-bbbbbb (on cycle) and APP-zzzzzz (collapsed sibling).
		// APP-bbbbbb's back-edge closes to APP-cccccc [cycle].
		res := core.RelTreeResult{
			FocusedID:     "APP-bbbbbb",
			CycleDetected: true,
			CycleParentID: "APP-bbbbbb",
			Expand:        core.ExpandTarget,
			Root: &core.TreeNode{
				TicketID: "APP-cccccc",
				Title:    "Cycle C",
				Priority: crdt.PriorityP2,
				State:    crdt.StateOpen,
				Expanded: true,
				Children: []*core.TreeNode{
					{
						TicketID:   "APP-bbbbbb",
						Title:      "Cycle B",
						Priority:   crdt.PriorityP2,
						State:      crdt.StateOpen,
						Focused:    true,
						Expanded:   true,
						ChildCount: 1,
					},
					{
						TicketID:   "APP-zzzzzz",
						Title:      "Sibling branch",
						Priority:   crdt.PriorityP3,
						State:      crdt.StateOpen,
						ChildCount: 1,
						Expanded:   false,
					},
				},
			},
		}

		// When: pure ASCII mode
		gotASCII := ui.RenderRelTree(res, true, ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}, ui.NewTheme(false))

		// Then: "|  " rail stays intact between Cycle B and Sibling branch.
		wantASCII := strings.Join([]string{
			"  PRI  STATE     HIERARCHY",
			"  P2   open      APP-cccccc  Cycle C",
			"> P2   open      |- APP-bbbbbb  Cycle B",
			"                 |  \\- APP-cccccc [cycle]",
			"  P3   open      \\- APP-zzzzzz  Sibling branch (+1 children)",
			"",
			"> focused ticket  |  (+N children) collapsed branch",
			"Hint: Pass --expand siblings or --expand all to expand collapsed branches.",
			"",
		}, "\n")
		if diff := cmp.Diff(wantASCII, gotASCII); diff != "" {
			t.Fatalf("ASCII cycle with sibling continuation rail mismatch (-want +got):\n%s", diff)
		}

		// When: rich TTY mode preserves Unicode "│  " rail down to [cycle].
		richTheme := ui.NewTheme(true)
		gotRich := ui.RenderRelTree(res, true, ui.DisplayConfig{IsTTY: true, Color: true, Width: 80}, richTheme)
		wantRail := "                 " + richTheme.S(richTheme.Dim, "│  └─ ") + richTheme.S(richTheme.Cyan, "APP-cccccc") + " " + richTheme.S(richTheme.RedBold, "[cycle]")
		if !strings.Contains(gotRich, wantRail) {
			t.Fatalf("expected Unicode continuation rail %q in:\n%q", wantRail, gotRich)
		}
	})
}

func TestRenderHierarchyTrees_ModeMatrix(t *testing.T) {
	t.Parallel()

	summaryRes := core.RelSummaryResult{
		Hierarchies: []core.HierarchyComponent{
			{
				RootIDs:   []string{"AUTH-0r0t1v"},
				MemberIDs: []string{"AUTH-0r0t1v", "AUTH-2d4f8h", "AUTH-4c5d6e", "AUTH-5t6v7w"},
				Edges: []core.HierarchyEdge{
					{ChildID: "AUTH-2d4f8h", ParentID: "AUTH-0r0t1v"},
					{ChildID: "AUTH-4c5d6e", ParentID: "AUTH-0r0t1v"},
					{ChildID: "AUTH-5t6v7w", ParentID: "AUTH-2d4f8h"},
				},
			},
		},
	}
	treeRes := core.RelTreeResult{
		FocusedID: "AUTH-2d4f8h",
		Expand:    core.ExpandTarget,
		Root: &core.TreeNode{
			TicketID: "AUTH-0r0t1v",
			Title:    "Root",
			Priority: crdt.PriorityP1,
			State:    crdt.StateOpen,
			Expanded: true,
			Children: []*core.TreeNode{
				{
					TicketID: "AUTH-2d4f8h",
					Title:    "Child A",
					Priority: crdt.PriorityP2,
					State:    crdt.StateOpen,
					Focused:  true,
					Expanded: true,
					Children: []*core.TreeNode{
						{
							TicketID: "AUTH-5t6v7w",
							Title:    "Grandchild",
							Priority: crdt.PriorityP3,
							State:    crdt.StateOpen,
							Expanded: true,
						},
					},
				},
				{
					TicketID: "AUTH-4c5d6e",
					Title:    "Child B",
					Priority: crdt.PriorityP3,
					State:    crdt.StateOpen,
					Expanded: true,
				},
			},
		},
	}

	cases := []struct {
		name      string
		cfg       ui.DisplayConfig
		wantASCII bool
		wantANSI  bool
	}{
		{name: "rich TTY", cfg: ui.DisplayConfig{IsTTY: true, Color: true, Accessible: false, Width: 80}, wantASCII: false, wantANSI: true},
		{name: "NO_COLOR", cfg: ui.DisplayConfig{IsTTY: true, Color: false, Accessible: false, Width: 80}, wantASCII: true, wantANSI: false},
		{name: "non-TTY", cfg: ui.DisplayConfig{IsTTY: false, Color: false, Accessible: false, Width: 80}, wantASCII: true, wantANSI: false},
		{name: "TERM=dumb via ResolveDisplayConfig", cfg: ui.ResolveDisplayConfig(shared.IOStreams{StdoutIsTTY: true}, func(k string) string {
			if k == "TERM" {
				return "dumb"
			}
			return ""
		}), wantASCII: true, wantANSI: false},
		{name: "ACCESSIBLE=1 overrides color", cfg: ui.DisplayConfig{IsTTY: true, Color: true, Accessible: true, Width: 80}, wantASCII: true, wantANSI: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			theme := ui.NewTheme(tc.cfg.Color)
			gotSummary := hierarchiesSection(t, ui.RenderRelSummary(summaryRes, tc.cfg, theme))
			gotTree := ui.RenderRelTree(treeRes, true, tc.cfg, theme)

			for label, out := range map[string]string{"rel summary": gotSummary, "rel tree": gotTree} {
				if hasANSI := strings.Contains(out, "\x1b["); hasANSI != tc.wantANSI {
					t.Fatalf("%s (%s): hasANSI=%v, want %v:\n%q", label, tc.name, hasANSI, tc.wantANSI, out)
				}
				if tc.wantASCII {
					for _, forbidden := range []string{"├─", "└─", "│", "▶", "·"} {
						if strings.Contains(out, forbidden) {
							t.Fatalf("%s (%s): unexpected Unicode glyph %q in ASCII mode:\n%s", label, tc.name, forbidden, out)
						}
					}
					for _, required := range []string{"|- ", "|  ", "\\- "} {
						if !strings.Contains(out, required) {
							t.Fatalf("%s (%s): missing ASCII connector %q in:\n%s", label, tc.name, required, out)
						}
					}
				} else {
					for _, required := range []string{"├─ ", "│  ", "└─ "} {
						if !strings.Contains(out, required) {
							t.Fatalf("%s (%s): missing Unicode connector %q in:\n%s", label, tc.name, required, out)
						}
					}
				}
			}

			if tc.wantASCII {
				if !strings.Contains(gotTree, "> ") || !strings.Contains(gotTree, "> focused ticket  |  ") {
					t.Fatalf("rel tree (%s): missing ASCII focus marker/legend in:\n%s", tc.name, gotTree)
				}
			} else {
				if !strings.Contains(gotTree, "▶") || !strings.Contains(gotTree, "▶ focused ticket  ·  ") {
					t.Fatalf("rel tree (%s): missing Unicode focus marker/legend in:\n%s", tc.name, gotTree)
				}
			}
		})
	}
}
