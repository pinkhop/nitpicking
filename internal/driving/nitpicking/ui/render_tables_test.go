package ui

import (
	"strings"
	"testing"
)

func countStackedBarCells(bar string) (openCells, deferredCells, closedCells int) {
	return strings.Count(bar, "█"), strings.Count(bar, "▒"), strings.Count(bar, "░")
}

func TestRenderStackedBar20_ZeroTotal_RendersTwentyEmptyCells(t *testing.T) {
	t.Parallel()

	// Given
	theme := NewTheme(false)

	// When
	bar := renderStackedBar20(0, 0, 0, 0, theme)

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
		total        int
		wantOpen     int
		wantDeferred int
		wantClosed   int
	}{
		{name: "100% open", open: 5, def: 0, closed: 0, total: 5, wantOpen: 20},
		{name: "100% deferred", open: 0, def: 5, closed: 0, total: 5, wantDeferred: 20},
		{name: "100% closed", open: 0, def: 0, closed: 5, total: 5, wantClosed: 20},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			theme := NewTheme(true)

			// When
			bar := renderStackedBar20(tc.open, tc.def, tc.closed, tc.total, theme)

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
	bar := renderStackedBar20(5, 3, 2, 10, theme)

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
		name   string
		open   int
		def    int
		closed int
		total  int
	}{
		{name: "tiny open steals from closed", open: 1, def: 0, closed: 99, total: 100},
		{name: "tiny open steals from deferred", open: 1, def: 99, closed: 0, total: 100},
		{name: "tiny deferred steals from closed", open: 0, def: 1, closed: 99, total: 100},
		{name: "tiny deferred steals from open", open: 99, def: 1, closed: 0, total: 100},
		{name: "tiny closed steals from open", open: 99, def: 0, closed: 1, total: 100},
		{name: "tiny closed steals from deferred", open: 0, def: 99, closed: 1, total: 100},
		{name: "two tiny states with large third", open: 1, def: 1, closed: 98, total: 100},
		{name: "tiny open and closed with large deferred", open: 1, def: 99, closed: 1, total: 101},
		{name: "all three states rounding", open: 1, def: 1, closed: 1, total: 3},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			theme := NewTheme(true)

			// When
			bar := renderStackedBar20(tc.open, tc.def, tc.closed, tc.total, theme)

			// Then
			o, d, c := countStackedBarCells(bar)
			if o+d+c != 20 {
				t.Fatalf("expected 20 total cells, got %d (%d+%d+%d) in %q", o+d+c, o, d, c, bar)
			}
			if tc.open > 0 && o < 1 {
				t.Fatalf("expected at least 1 open cell for open=%d, got %d", tc.open, o)
			}
			if tc.def > 0 && d < 1 {
				t.Fatalf("expected at least 1 deferred cell for def=%d, got %d", tc.def, d)
			}
			if tc.closed > 0 && c < 1 {
				t.Fatalf("expected at least 1 closed cell for closed=%d, got %d", tc.closed, c)
			}
		})
	}
}
