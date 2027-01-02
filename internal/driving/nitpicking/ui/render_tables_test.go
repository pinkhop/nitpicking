package ui

import (
	"math"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
)

func countStackedBarCells(bar string) (openCells, deferredCells, closedCells int) {
	return strings.Count(bar, "█"), strings.Count(bar, "▒"), strings.Count(bar, "░")
}

func TestRenderStackedBar20_ZeroTotal_RendersTwentyEmptyCells(t *testing.T) {
	t.Parallel()

	// Given
	theme := NewTheme(false)

	// When
	bar := renderStackedBar20(0, 0, 0, theme)

	// Then
	if bar != "["+strings.Repeat("░", 20)+"]" {
		t.Fatalf("expected 20 empty cells, got %q", bar)
	}
}

func TestRenderStackedBar20_SingleStateFull_RendersTwentyCellsOfState(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		open         int
		def          int
		closed       int
		wantOpen     int
		wantDeferred int
		wantClosed   int
	}{
		{name: "100% open", open: 5, def: 0, closed: 0, wantOpen: 20},
		{name: "100% deferred", open: 0, def: 5, closed: 0, wantDeferred: 20},
		{name: "100% closed", open: 0, def: 0, closed: 5, wantClosed: 20},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			theme := NewTheme(true)

			// When
			bar := renderStackedBar20(tc.open, tc.def, tc.closed, theme)

			// Then
			o, d, c := countStackedBarCells(bar)
			if o != tc.wantOpen || d != tc.wantDeferred || c != tc.wantClosed {
				t.Fatalf("got cells (%d, %d, %d), want (%d, %d, %d) in %q", o, d, c, tc.wantOpen, tc.wantDeferred, tc.wantClosed, bar)
			}
			if o+d+c != 20 {
				t.Fatalf("expected total 20 cells, got %d", o+d+c)
			}
		})
	}
}

func TestRenderStackedBar20_MixedStates_PreservesTwentyCellInvariant(t *testing.T) {
	t.Parallel()

	// Given
	theme := NewTheme(false)

	// When
	bar := renderStackedBar20(5, 3, 2, theme)

	// Then
	o, d, c := countStackedBarCells(bar)
	if o != 10 || d != 6 || c != 4 {
		t.Fatalf("expected (10, 6, 4) cells, got (%d, %d, %d) in %q", o, d, c, bar)
	}
	if o+d+c != 20 {
		t.Fatalf("expected total 20 cells, got %d", o+d+c)
	}
}

func TestRenderStackedBar20_TinyNonZeroCounts_GuaranteesMinimumOneCellAndTotalTwenty(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		open         int
		def          int
		closed       int
		wantOpen     int
		wantDeferred int
		wantClosed   int
	}{
		{name: "tiny open steals from closed", open: 1, def: 0, closed: 99, wantOpen: 1, wantDeferred: 0, wantClosed: 19},
		{name: "tiny open steals from deferred", open: 1, def: 99, closed: 0, wantOpen: 1, wantDeferred: 19, wantClosed: 0},
		{name: "tiny deferred steals from closed", open: 0, def: 1, closed: 99, wantOpen: 0, wantDeferred: 1, wantClosed: 19},
		{name: "tiny deferred steals from open", open: 99, def: 1, closed: 0, wantOpen: 19, wantDeferred: 1, wantClosed: 0},
		{name: "tiny closed steals from open", open: 99, def: 0, closed: 1, wantOpen: 19, wantDeferred: 0, wantClosed: 1},
		{name: "tiny closed steals from deferred", open: 0, def: 99, closed: 1, wantOpen: 0, wantDeferred: 19, wantClosed: 1},
		{name: "two tiny states with large third", open: 1, def: 1, closed: 98, wantOpen: 1, wantDeferred: 1, wantClosed: 18},
		{name: "tiny open and closed with large deferred", open: 1, def: 99, closed: 1, wantOpen: 1, wantDeferred: 18, wantClosed: 1},
		{name: "all three states rounding", open: 1, def: 1, closed: 1, wantOpen: 7, wantDeferred: 7, wantClosed: 6},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			theme := NewTheme(true)

			// When
			bar := renderStackedBar20(tc.open, tc.def, tc.closed, theme)

			// Then
			o, d, c := countStackedBarCells(bar)
			if o != tc.wantOpen || d != tc.wantDeferred || c != tc.wantClosed {
				t.Fatalf("got cells (%d, %d, %d), want (%d, %d, %d) in %q", o, d, c, tc.wantOpen, tc.wantDeferred, tc.wantClosed, bar)
			}
		})
	}
}

func TestRenderStackedBar20_AnyCounts_FillsBarAndRespectsZeroStates(t *testing.T) {
	t.Parallel()

	counts := []int{math.MinInt, -1, 0, 1, 2, 19, 20, 21, 1000, math.MaxInt}
	for _, open := range counts {
		for _, deferred := range counts {
			for _, closed := range counts {
				// When
				bar := renderStackedBar20(open, deferred, closed, NewTheme(false))

				// Then
				if got := len([]rune(bar)); got != 22 {
					t.Fatalf("open=%d deferred=%d closed=%d: expected 20 cells in brackets, got %q", open, deferred, closed, bar)
				}
				o, d, c := countStackedBarCells(bar)
				if o+d+c != stackedBarCells {
					t.Fatalf("open=%d deferred=%d closed=%d: expected %d cells, got (%d,%d,%d)", open, deferred, closed, stackedBarCells, o, d, c)
				}
				if open <= 0 && deferred <= 0 && closed <= 0 {
					continue
				}
				if open <= 0 && o != 0 || open > 0 && o < 1 {
					t.Fatalf("open=%d deferred=%d closed=%d: unexpected open cells %d in %q", open, deferred, closed, o, bar)
				}
				if deferred <= 0 && d != 0 || deferred > 0 && d < 1 {
					t.Fatalf("open=%d deferred=%d closed=%d: unexpected deferred cells %d in %q", open, deferred, closed, d, bar)
				}
				if closed <= 0 && c != 0 || closed > 0 && c < 1 {
					t.Fatalf("open=%d deferred=%d closed=%d: unexpected closed cells %d in %q", open, deferred, closed, c, bar)
				}
			}
		}
	}
}

func TestRenderLabelList_DamagedCounts_RendersValidBars(t *testing.T) {
	t.Parallel()

	// Given: counts whose Total does not match Open+Deferred+Closed, or with negative values.
	groups := []core.LabelListGroup{{
		Key: "area",
		Values: []core.LabelValueStat{
			{Value: "beyond-total", Total: 1, Open: 5, Deferred: 5, Closed: 5},
			{Value: "below-total", Total: 100, Open: 2, Deferred: 1, Closed: 0},
			{Value: "negative", Total: 2, Open: -3, Deferred: 2, Closed: 1},
			{Value: "all-zero", Total: 5, Open: 0, Deferred: 0, Closed: 0},
		},
	}}

	// When
	output := RenderLabelList(groups, true, DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false))

	// Then
	wantBars := []struct {
		label string
		bar   string
	}{
		{label: "area:beyond-total", bar: "[███████▒▒▒▒▒▒▒░░░░░░]"},
		{label: "area:below-total", bar: "[█████████████▒▒▒▒▒▒▒]"},
		{label: "area:negative", bar: "[▒▒▒▒▒▒▒▒▒▒▒▒▒░░░░░░░]"},
		{label: "area:all-zero", bar: "[░░░░░░░░░░░░░░░░░░░░]"},
	}
	for _, want := range wantBars {
		got := extractLabelListBar(t, output, want.label)
		if got != want.bar {
			t.Errorf("%s: got bar %s, want %s", want.label, got, want.bar)
		}
	}
}

func extractLabelListBar(t *testing.T, output, label string) string {
	t.Helper()
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.HasPrefix(line, label+" ") {
			continue
		}
		_, bar, found := strings.Cut(line, "  [")
		if !found {
			t.Fatalf("expected distribution bar on row for %q, got %q", label, line)
		}
		return "[" + bar
	}
	t.Fatalf("expected row for %q in output:\n%s", label, output)
	return ""
}

func TestRenderLabelList_ZeroCountState_RendersNoCellsForZeroState(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		open         int
		def          int
		closed       int
		wantOpen     int
		wantDeferred int
		wantClosed   int
	}{
		{name: "zero closed with 2 open 1 deferred", open: 2, def: 1, closed: 0, wantOpen: 13, wantDeferred: 7, wantClosed: 0},
		{name: "zero closed with 1 open 2 deferred", open: 1, def: 2, closed: 0, wantOpen: 7, wantDeferred: 13, wantClosed: 0},
		{name: "zero closed with tiny open", open: 1, def: 99, closed: 0, wantOpen: 1, wantDeferred: 19, wantClosed: 0},
		{name: "zero closed with tiny deferred", open: 99, def: 1, closed: 0, wantOpen: 19, wantDeferred: 1, wantClosed: 0},
		{name: "zero deferred with 2 open 1 closed", open: 2, def: 0, closed: 1, wantOpen: 13, wantDeferred: 0, wantClosed: 7},
		{name: "zero deferred with 1 open 2 closed", open: 1, def: 0, closed: 2, wantOpen: 7, wantDeferred: 0, wantClosed: 13},
		{name: "zero deferred with tiny open", open: 1, def: 0, closed: 99, wantOpen: 1, wantDeferred: 0, wantClosed: 19},
		{name: "zero deferred with tiny closed", open: 99, def: 0, closed: 1, wantOpen: 19, wantDeferred: 0, wantClosed: 1},
		{name: "zero open with 2 deferred 1 closed", open: 0, def: 2, closed: 1, wantOpen: 0, wantDeferred: 13, wantClosed: 7},
		{name: "zero open with 1 deferred 2 closed", open: 0, def: 1, closed: 2, wantOpen: 0, wantDeferred: 7, wantClosed: 13},
		{name: "zero open with tiny deferred", open: 0, def: 1, closed: 99, wantOpen: 0, wantDeferred: 1, wantClosed: 19},
		{name: "zero open with tiny closed", open: 0, def: 99, closed: 1, wantOpen: 0, wantDeferred: 19, wantClosed: 1},
		{name: "only open", open: 3, def: 0, closed: 0, wantOpen: 20, wantDeferred: 0, wantClosed: 0},
		{name: "only deferred", open: 0, def: 3, closed: 0, wantOpen: 0, wantDeferred: 20, wantClosed: 0},
		{name: "only closed", open: 0, def: 0, closed: 3, wantOpen: 0, wantDeferred: 0, wantClosed: 20},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			groups := []core.LabelListGroup{{
				Key: "area",
				Values: []core.LabelValueStat{{
					Value:    "demo",
					Total:    tc.open + tc.def + tc.closed,
					Open:     tc.open,
					Deferred: tc.def,
					Closed:   tc.closed,
				}},
			}}

			// When
			output := RenderLabelList(groups, true, DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false))

			// Then
			bar := extractLabelListBar(t, output, "area:demo")
			o, d, c := countStackedBarCells(bar)
			if o != tc.wantOpen || d != tc.wantDeferred || c != tc.wantClosed {
				t.Fatalf("got cells (%d, %d, %d), want (%d, %d, %d) in %q", o, d, c, tc.wantOpen, tc.wantDeferred, tc.wantClosed, bar)
			}
		})
	}
}

func TestRenderLabelList_UnevenShares_AppliesLargestRemainderAndMinimumCell(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		open         int
		def          int
		closed       int
		wantOpen     int
		wantDeferred int
		wantClosed   int
	}{
		{name: "largest remainders go to closed then deferred", open: 45, def: 12, closed: 85, wantOpen: 6, wantDeferred: 2, wantClosed: 12},
		{name: "tie between open and deferred breaks to open", open: 16, def: 2, closed: 10, wantOpen: 12, wantDeferred: 1, wantClosed: 7},
		{name: "three-way remainder tie breaks to open", open: 4, def: 1, closed: 1, wantOpen: 14, wantDeferred: 3, wantClosed: 3},
		{name: "single remainder goes to deferred", open: 30, def: 8, closed: 57, wantOpen: 6, wantDeferred: 2, wantClosed: 12},
		{name: "equal open and closed with larger deferred remainder", open: 25, def: 4, closed: 25, wantOpen: 9, wantDeferred: 2, wantClosed: 9},
		{name: "three equal counts break two-cell tie to open and deferred", open: 1, def: 1, closed: 1, wantOpen: 7, wantDeferred: 7, wantClosed: 6},
		{name: "distinct positive remainders with single rounding cell", open: 1, def: 2, closed: 3, wantOpen: 3, wantDeferred: 7, wantClosed: 10},
		{name: "tiny open with two large states preserves monotonicity", open: 1, def: 48, closed: 51, wantOpen: 1, wantDeferred: 9, wantClosed: 10},
		{name: "tiny open with exact closed share preserves monotonicity", open: 1, def: 49, closed: 50, wantOpen: 1, wantDeferred: 9, wantClosed: 10},
		{name: "tiny open with two rounding cells leaves one for larger states", open: 2, def: 49, closed: 49, wantOpen: 1, wantDeferred: 10, wantClosed: 9},
		{name: "two tiny states with two rounding cells", open: 4, def: 4, closed: 92, wantOpen: 1, wantDeferred: 1, wantClosed: 18},
		{name: "two tiny states with single rounding cell reclaims from dominant", open: 1, def: 1, closed: 98, wantOpen: 1, wantDeferred: 1, wantClosed: 18},
		{name: "tiny open and closed reclaim from dominant deferred", open: 1, def: 98, closed: 1, wantOpen: 1, wantDeferred: 18, wantClosed: 1},
		{name: "tiny deferred and closed reclaim from dominant open", open: 98, def: 1, closed: 1, wantOpen: 18, wantDeferred: 1, wantClosed: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			groups := []core.LabelListGroup{{
				Key: "area",
				Values: []core.LabelValueStat{{
					Value:    "demo",
					Total:    tc.open + tc.def + tc.closed,
					Open:     tc.open,
					Deferred: tc.def,
					Closed:   tc.closed,
				}},
			}}

			// When
			output := RenderLabelList(groups, true, DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false))

			// Then
			bar := extractLabelListBar(t, output, "area:demo")
			o, d, c := countStackedBarCells(bar)
			if o != tc.wantOpen || d != tc.wantDeferred || c != tc.wantClosed {
				t.Fatalf("got cells (%d, %d, %d), want (%d, %d, %d) in %q", o, d, c, tc.wantOpen, tc.wantDeferred, tc.wantClosed, bar)
			}
		})
	}
}

func TestRenderLabelList_DesignDocumentSample_MatchesDocumentedBars(t *testing.T) {
	t.Parallel()

	// Given: the 7 rows from the label list sample in docs/NITPICKING_UI_DESIGN.html.
	groups := []core.LabelListGroup{
		{
			Key: "area",
			Values: []core.LabelValueStat{
				{Value: "auth", Total: 142, Open: 45, Deferred: 12, Closed: 85},
				{Value: "api", Total: 28, Open: 16, Deferred: 2, Closed: 10},
				{Value: "cli", Total: 6, Open: 4, Deferred: 1, Closed: 1},
				{Value: "storage", Total: 2, Open: 1, Deferred: 0, Closed: 1},
			},
		},
		{
			Key: "kind",
			Values: []core.LabelValueStat{
				{Value: "bug", Total: 95, Open: 30, Deferred: 8, Closed: 57},
				{Value: "feature", Total: 54, Open: 25, Deferred: 4, Closed: 25},
				{Value: "docs", Total: 1, Open: 1, Deferred: 0, Closed: 0},
			},
		},
	}

	// When
	output := RenderLabelList(groups, true, DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false))

	// Then
	wantBars := []struct {
		label string
		bar   string
	}{
		{label: "area:auth", bar: "[██████▒▒░░░░░░░░░░░░]"},
		{label: "area:api", bar: "[████████████▒░░░░░░░]"},
		{label: "area:cli", bar: "[██████████████▒▒▒░░░]"},
		{label: "area:storage", bar: "[██████████░░░░░░░░░░]"},
		{label: "kind:bug", bar: "[██████▒▒░░░░░░░░░░░░]"},
		{label: "kind:feature", bar: "[█████████▒▒░░░░░░░░░]"},
		{label: "kind:docs", bar: "[████████████████████]"},
	}
	for _, want := range wantBars {
		got := extractLabelListBar(t, output, want.label)
		if got != want.bar {
			t.Errorf("%s: got bar %s, want %s", want.label, got, want.bar)
		}
	}
}

func TestRenderLabelList_PipedOutput_EmitsTabSeparatedCountsWithoutBars(t *testing.T) {
	t.Parallel()

	// Given
	groups := []core.LabelListGroup{{
		Key: "area",
		Values: []core.LabelValueStat{
			{Value: "auth", Total: 142, Open: 45, Deferred: 12, Closed: 85},
			{Value: "open-only", Total: 3, Open: 2, Deferred: 1, Closed: 0},
		},
	}}

	// When
	output := RenderLabelList(groups, true, DisplayConfig{IsTTY: false, Width: 80}, NewTheme(false))

	// Then
	want := "area:auth\t142\t45\t12\t85\narea:open-only\t3\t2\t1\t0\n"
	if output != want {
		t.Fatalf("got piped output %q, want %q", output, want)
	}
}

func TestRenderStackedBar20_ShareGrid_SatisfiesLargestRemainderInvariants(t *testing.T) {
	t.Parallel()

	// Given
	counts := []int{0, 1, 2, 3, 4, 7, 19, 20, 21, 48, 49, 51, 99, 1000}
	theme := NewTheme(false)

	for _, open := range counts {
		for _, def := range counts {
			for _, closed := range counts {
				sum := open + def + closed
				if sum == 0 {
					continue
				}

				// When
				bar := renderStackedBar20(open, def, closed, theme)

				// Then
				o, d, c := countStackedBarCells(bar)
				alloc := [3]int{o, d, c}
				in := [3]int{open, def, closed}
				if o+d+c != stackedBarCells {
					t.Fatalf("(%d,%d,%d): got %d cells (%d,%d,%d), want %d", open, def, closed, o+d+c, o, d, c, stackedBarCells)
				}
				needsMin := false
				for i, count := range in {
					if count == 0 && alloc[i] != 0 {
						t.Fatalf("(%d,%d,%d): zero-count state %d got %d cells in %q", open, def, closed, i, alloc[i], bar)
					}
					if count > 0 && alloc[i] < 1 {
						t.Fatalf("(%d,%d,%d): non-zero state %d got %d cells in %q", open, def, closed, i, alloc[i], bar)
					}
					if count > 0 && count*stackedBarCells < sum {
						needsMin = true
					}
				}
				if needsMin {
					continue
				}
				var floors, rems [3]int
				for i, count := range in {
					floors[i] = (count * stackedBarCells) / sum
					rems[i] = (count * stackedBarCells) % sum
					diff := alloc[i]*sum - count*stackedBarCells
					if diff <= -sum || diff >= sum {
						t.Fatalf("(%d,%d,%d): state %d alloc %d differs from exact share by >= 1 cell (diff=%d, sum=%d)", open, def, closed, i, alloc[i], diff, sum)
					}
					if alloc[i] != floors[i] && alloc[i] != floors[i]+1 {
						t.Fatalf("(%d,%d,%d): state %d alloc %d not in {floor=%d, floor+1}", open, def, closed, i, alloc[i], floors[i])
					}
				}
				for a := range 3 {
					if alloc[a] != floors[a]+1 {
						continue
					}
					for b := range 3 {
						if in[b] > 0 && alloc[b] == floors[b] && rems[a] < rems[b] {
							t.Fatalf("(%d,%d,%d): rounding cell went to state %d (rem=%d) over state %d (rem=%d), alloc=%v", open, def, closed, a, rems[a], b, rems[b], alloc)
						}
					}
				}
			}
		}
	}
}
