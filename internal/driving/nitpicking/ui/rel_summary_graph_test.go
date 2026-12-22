package ui_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
)

func blockingChainsSection(t *testing.T, rendered string) string {
	t.Helper()
	start := strings.Index(rendered, "Blocking Chains (")
	if start < 0 {
		t.Fatalf("expected Blocking Chains section in output:\n%s", rendered)
	}
	rest := rendered[start:]
	for _, marker := range []string{"\n\nRelated Clusters (", "\n\n\x1b[1;97mRelated Clusters ("} {
		if end := strings.Index(rest, marker); end >= 0 {
			return rest[:end+1]
		}
	}
	return rest
}

func TestRenderRelSummary_BlockingChains_LinearAndDiamond_ASCIILarge(t *testing.T) {
	t.Parallel()

	// Given
	res := core.RelSummaryResult{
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
		},
	}
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)

	// When
	got := ui.RenderRelSummary(res, cfg, theme)

	// Then
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("expected no ANSI escape sequences in NO_COLOR output, got:\n%q", got)
	}
	want := strings.Join([]string{
		"Blocking Chains (2) [blocker v blocked] ────────────────────────────────────────",
		"  #1  o  AUTH-8z2v4w",
		"      |",
		"      v",
		"      o  AUTH-0r0t1v",
		"  --------------------------------",
		"  #2  o     AUTH-7k2m9p",
		`      |\`,
		`      | \`,
		"      |  v",
		"      |  o  AUTH-2d4f8h",
		"      | /",
		"      |/",
		"      v",
		"      o  AUTH-4c5d6e",
		"      |",
		"      v",
		"      o  AUTH-9p1q2r",
		"",
	}, "\n")
	if diff := cmp.Diff(want, blockingChainsSection(t, got)); diff != "" {
		t.Fatalf("blocking chains mismatch (-want +got):\n%s", diff)
	}
	for _, id := range res.BlockingChains[1].MemberIDs {
		if count := strings.Count(got, id); count != 1 {
			t.Fatalf("expected %s to appear once in diamond chain, got %d:\n%s", id, count, got)
		}
	}
}

func TestRenderRelSummary_BlockingChains_ComplexDAG_ColorStyling(t *testing.T) {
	t.Parallel()

	// Given
	res := core.RelSummaryResult{
		BlockingChains: []core.BlockingChainComponent{
			{
				MemberIDs: []string{"NP-5gg65a", "NP-6pfjkv", "NP-a5jkzt", "NP-cqsrp4", "NP-e2crgr", "NP-mdnegv", "NP-xgxm8k"},
				Edges: []core.BlockingEdge{
					{BlockerID: "NP-mdnegv", BlockedID: "NP-e2crgr"},
					{BlockerID: "NP-e2crgr", BlockedID: "NP-5gg65a"},
					{BlockerID: "NP-5gg65a", BlockedID: "NP-a5jkzt"},
					{BlockerID: "NP-5gg65a", BlockedID: "NP-cqsrp4"},
					{BlockerID: "NP-5gg65a", BlockedID: "NP-xgxm8k"},
					{BlockerID: "NP-5gg65a", BlockedID: "NP-6pfjkv"},
					{BlockerID: "NP-cqsrp4", BlockedID: "NP-xgxm8k"},
					{BlockerID: "NP-cqsrp4", BlockedID: "NP-6pfjkv"},
					{BlockerID: "NP-a5jkzt", BlockedID: "NP-6pfjkv"},
					{BlockerID: "NP-xgxm8k", BlockedID: "NP-6pfjkv"},
				},
			},
			{
				MemberIDs: []string{"NP-111111", "NP-222222"},
				Edges: []core.BlockingEdge{
					{BlockerID: "NP-111111", BlockedID: "NP-222222"},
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
		t.Fatalf("expected ANSI escape sequences in colored TTY output, got:\n%q", got)
	}
	wantFragments := []string{
		theme.S(theme.WhiteBold, "Blocking Chains (2) [blocker ▼ blocked]") + " " + theme.S(theme.Dim, strings.Repeat("─", 40)),
		theme.S(theme.Dim, "#1"),
		theme.S(theme.Dim, strings.Repeat("┄", 32)),
		theme.S(theme.Dim, "#2"),
		theme.S(theme.Cyan, "■"),
		theme.S(theme.Cyan, "NP-mdnegv"),
		theme.S(theme.Cyan, "NP-6pfjkv"),
		theme.S(theme.Dim, "▼"),
		theme.S(theme.Dim, "├─┬─┬─╮"),
	}
	for _, want := range wantFragments {
		if !strings.Contains(got, want) {
			t.Fatalf("expected styled fragment %q in output:\n%q", want, got)
		}
	}
	if strings.Contains(got, "●") {
		t.Fatalf("expected blocking chains not to use claimed glyph ●:\n%s", got)
	}
	for _, id := range res.BlockingChains[0].MemberIDs {
		if count := strings.Count(got, id); count != 1 {
			t.Fatalf("expected %s to appear exactly once in acyclic DAG, got %d:\n%s", id, count, got)
		}
	}
}

func TestRenderRelSummary_BlockingChains_CycleHandling(t *testing.T) {
	t.Parallel()

	t.Run("two-node cycle in colored TTY", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelSummaryResult{
			BlockingChains: []core.BlockingChainComponent{
				{
					MemberIDs:    []string{"AUTH-8c1d2e", "AUTH-8c1d3e"},
					BlockerCycle: true,
					Edges: []core.BlockingEdge{
						{BlockerID: "AUTH-8c1d2e", BlockedID: "AUTH-8c1d3e"},
						{BlockerID: "AUTH-8c1d3e", BlockedID: "AUTH-8c1d2e"},
					},
				},
			},
		}
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Width: 80}
		theme := ui.NewTheme(true)

		// When
		got := ui.RenderRelSummary(res, cfg, theme)

		// Then
		if strings.Contains(got, "[blocker_cycle]") {
			t.Fatalf("expected no [blocker_cycle] header badge, got:\n%s", got)
		}
		wantCycleLine := theme.S(theme.RedBold, "↻") + "  " + theme.S(theme.Cyan, "AUTH-8c1d2e") + theme.S(theme.RedBold, " [cycle]")
		if !strings.Contains(got, wantCycleLine) {
			t.Fatalf("expected styled cycle ghost line %q in output:\n%q", wantCycleLine, got)
		}
		wantSeq := strings.Join([]string{
			"  " + theme.S(theme.Dim, "#1") + "  " + theme.S(theme.Cyan, "■") + "  " + theme.S(theme.Cyan, "AUTH-8c1d2e"),
			"      " + theme.S(theme.Dim, "│"),
			"      " + theme.S(theme.Dim, "▼"),
			"      " + theme.S(theme.Cyan, "■") + "  " + theme.S(theme.Cyan, "AUTH-8c1d3e"),
			"      " + theme.S(theme.Dim, "│"),
			"      " + theme.S(theme.Dim, "▼"),
			"      " + wantCycleLine,
		}, "\n")
		if !strings.Contains(got, wantSeq) {
			t.Fatalf("expected aligned colored 2-node cycle:\nwant:\n%q\ngot:\n%q", wantSeq, got)
		}
	})

	t.Run("self-loop cycle renders ghost target cleanly", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelSummaryResult{
			BlockingChains: []core.BlockingChainComponent{
				{
					MemberIDs:    []string{"AUTH-111111"},
					BlockerCycle: true,
					Edges: []core.BlockingEdge{
						{BlockerID: "AUTH-111111", BlockedID: "AUTH-111111"},
					},
				},
			},
		}
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
		theme := ui.NewTheme(false)

		// When
		got := blockingChainsSection(t, ui.RenderRelSummary(res, cfg, theme))

		// Then
		want := strings.Join([]string{
			"Blocking Chains (1) [blocker v blocked] ────────────────────────────────────────",
			"  #1  o  AUTH-111111",
			"      |",
			"      v",
			"      @  AUTH-111111 [cycle]",
			"",
		}, "\n")
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("self-loop mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("three-node cycle with upstream entry and downstream tail", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelSummaryResult{
			BlockingChains: []core.BlockingChainComponent{
				{
					MemberIDs:    []string{"AUTH-111111", "AUTH-222222", "AUTH-333333", "AUTH-444444", "AUTH-555555"},
					BlockerCycle: true,
					Edges: []core.BlockingEdge{
						{BlockerID: "AUTH-111111", BlockedID: "AUTH-222222"},
						{BlockerID: "AUTH-222222", BlockedID: "AUTH-333333"},
						{BlockerID: "AUTH-333333", BlockedID: "AUTH-444444"},
						{BlockerID: "AUTH-444444", BlockedID: "AUTH-222222"},
						{BlockerID: "AUTH-333333", BlockedID: "AUTH-555555"},
					},
				},
			},
		}
		cfg := ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}
		theme := ui.NewTheme(false)

		// When
		got := ui.RenderRelSummary(res, cfg, theme)

		// Then
		if strings.Contains(got, "[blocker_cycle]") {
			t.Fatalf("expected no [blocker_cycle] header badge, got:\n%s", got)
		}
		if count := strings.Count(got, "AUTH-222222"); count != 2 {
			t.Fatalf("expected AUTH-222222 twice (real + shared ghost), got %d:\n%s", count, got)
		}
		if !strings.Contains(got, "@  AUTH-222222 [cycle]") {
			t.Fatalf("expected ASCII cycle ghost row in output:\n%s", got)
		}
		if strings.Count(got, "AUTH-555555") != 1 {
			t.Fatalf("expected downstream tail AUTH-555555 once:\n%s", got)
		}
	})

	t.Run("multi-back-edge cycle shares one ghost target", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelSummaryResult{
			BlockingChains: []core.BlockingChainComponent{
				{
					MemberIDs:    []string{"AUTH-a00001", "AUTH-b00002", "AUTH-c00003"},
					BlockerCycle: true,
					Edges: []core.BlockingEdge{
						{BlockerID: "AUTH-a00001", BlockedID: "AUTH-b00002"},
						{BlockerID: "AUTH-b00002", BlockedID: "AUTH-a00001"},
						{BlockerID: "AUTH-a00001", BlockedID: "AUTH-c00003"},
						{BlockerID: "AUTH-c00003", BlockedID: "AUTH-a00001"},
					},
				},
			},
		}
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
		theme := ui.NewTheme(false)

		// When
		got := ui.RenderRelSummary(res, cfg, theme)

		// Then
		want := strings.Join([]string{
			"Blocking Chains (1) [blocker v blocked] ────────────────────────────────────────",
			"  #1  o     AUTH-a00001",
			`      |\`,
			`      | \`,
			"      |  v",
			"      |  o  AUTH-c00003",
			"      |  |",
			"      v  |",
			"      o  |  AUTH-b00002",
			"      | /",
			"      |/",
			"      v",
			"      @  AUTH-a00001 [cycle]",
			"",
		}, "\n")
		if diff := cmp.Diff(want, blockingChainsSection(t, got)); diff != "" {
			t.Fatalf("multi-back-edge cycle mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("multiple distinct cycle targets are deterministic", func(t *testing.T) {
		t.Parallel()

		// Given
		res := core.RelSummaryResult{
			BlockingChains: []core.BlockingChainComponent{
				{
					MemberIDs:    []string{"AUTH-a00001", "AUTH-b00002", "AUTH-c00003", "AUTH-d00004"},
					BlockerCycle: true,
					Edges: []core.BlockingEdge{
						{BlockerID: "AUTH-a00001", BlockedID: "AUTH-b00002"},
						{BlockerID: "AUTH-b00002", BlockedID: "AUTH-a00001"},
						{BlockerID: "AUTH-b00002", BlockedID: "AUTH-c00003"},
						{BlockerID: "AUTH-c00003", BlockedID: "AUTH-d00004"},
						{BlockerID: "AUTH-d00004", BlockedID: "AUTH-c00003"},
					},
				},
			},
		}
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
		theme := ui.NewTheme(false)

		// When
		first := ui.RenderRelSummary(res, cfg, theme)
		second := ui.RenderRelSummary(res, cfg, theme)

		// Then
		if first != second {
			t.Fatalf("expected deterministic output across runs:\nfirst:\n%s\nsecond:\n%s", first, second)
		}
		if !strings.Contains(first, "@  |  AUTH-a00001 [cycle]") || !strings.Contains(first, "@  AUTH-c00003 [cycle]") {
			t.Fatalf("expected both cycle targets to appear as ghost rows:\n%s", first)
		}
	})
}

func TestRenderRelSummary_BlockingChains_ModeMatrixAndEdgeCases(t *testing.T) {
	t.Parallel()

	sampleRes := core.RelSummaryResult{
		BlockingChains: []core.BlockingChainComponent{
			{
				MemberIDs: []string{"AUTH-111111", "AUTH-222222"},
				Edges: []core.BlockingEdge{
					{BlockerID: "AUTH-111111", BlockedID: "AUTH-222222"},
				},
			},
		},
	}

	cases := []struct {
		name      string
		cfg       ui.DisplayConfig
		color     bool
		wantASCII bool
		wantANSI  bool
	}{
		{
			name:      "colored TTY uses BoxDrawing",
			cfg:       ui.DisplayConfig{IsTTY: true, Color: true, Width: 80},
			color:     true,
			wantASCII: false,
			wantANSI:  true,
		},
		{
			name:      "NO_COLOR TTY uses ASCIILarge",
			cfg:       ui.DisplayConfig{IsTTY: true, Color: false, Width: 80},
			color:     false,
			wantASCII: true,
			wantANSI:  false,
		},
		{
			name:      "piped non-TTY uses ASCIILarge",
			cfg:       ui.DisplayConfig{IsTTY: false, Color: false, Width: 80},
			color:     false,
			wantASCII: true,
			wantANSI:  false,
		},
		{
			name:      "accessible TERM=dumb uses ASCIILarge even if color flag set",
			cfg:       ui.DisplayConfig{IsTTY: true, Color: true, Accessible: true, Width: 80},
			color:     true,
			wantASCII: true,
			wantANSI:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			theme := ui.NewTheme(tc.color)

			// When
			got := blockingChainsSection(t, ui.RenderRelSummary(sampleRes, tc.cfg, theme))

			// Then
			if hasANSI := strings.Contains(got, "\x1b["); hasANSI != tc.wantANSI {
				t.Fatalf("hasANSI = %v, want %v:\n%q", hasANSI, tc.wantANSI, got)
			}
			if tc.wantASCII {
				if !strings.Contains(got, "  #1  o  AUTH-111111") || !strings.Contains(got, "[blocker v blocked]") {
					t.Fatalf("expected ASCIILarge output:\n%s", got)
				}
			} else {
				if !strings.Contains(got, "■") || !strings.Contains(got, "[blocker ▼ blocked]") {
					t.Fatalf("expected BoxDrawing output:\n%s", got)
				}
			}
		})
	}

	t.Run("empty blocking chains renders header only", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
		theme := ui.NewTheme(false)

		// When
		got := blockingChainsSection(t, ui.RenderRelSummary(core.RelSummaryResult{}, cfg, theme))

		// Then
		want := "Blocking Chains (0) [blocker v blocked] ────────────────────────────────────────\n"
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("empty blocking chains mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("ten chains align continuation lines under #10", func(t *testing.T) {
		t.Parallel()

		// Given
		chains := make([]core.BlockingChainComponent, 10)
		for i := range chains {
			a := fmt.Sprintf("APP-%06d", i*2)
			b := fmt.Sprintf("APP-%06d", i*2+1)
			chains[i] = core.BlockingChainComponent{
				MemberIDs: []string{a, b},
				Edges:     []core.BlockingEdge{{BlockerID: a, BlockedID: b}},
			}
		}
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 20}
		theme := ui.NewTheme(false)

		// When
		got := blockingChainsSection(t, ui.RenderRelSummary(core.RelSummaryResult{BlockingChains: chains}, cfg, theme))

		// Then
		if !strings.Contains(got, "  "+strings.Repeat("-", 18)+"\n") {
			t.Fatalf("expected narrow separator clamped to width-2 (18), got:\n%s", got)
		}
		wantTenth := strings.Join([]string{
			"  #10  o  APP-000018",
			"       |",
			"       v",
			"       o  APP-000019",
		}, "\n")
		if !strings.Contains(got, wantTenth) {
			t.Fatalf("expected #10 continuation lines aligned by 7 spaces, got:\n%s", got)
		}
	})
}
