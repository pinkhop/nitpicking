package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// cell is the text that a row must show in the column under header.
type cell struct {
	header string
	value  string
}

// headerColumns maps each word of a table header to the display column where it starts.
func headerColumns(header string) map[string]int {
	columns := make(map[string]int)
	offset := 0
	for _, word := range strings.Fields(header) {
		start := offset + strings.Index(header[offset:], word)
		columns[word] = columnsOnWidestTerminal(header[:start])
		offset = start + len(word)
	}
	return columns
}

// splitAtColumn splits row at a display column. It reports false if row has no character that
// starts there.
func splitAtColumn(row string, column int) (before, after string, ok bool) {
	for i := range row {
		if columnsOnWidestTerminal(row[:i]) == column {
			return row[:i], row[i:], true
		}
	}
	return "", "", false
}

// assertCellsUnderHeaders fails unless each cell's value starts in the same display column as
// its header. A space must precede it, so that a value cannot match in the middle of another.
func assertCellsUnderHeaders(t *testing.T, header, row string, cells []cell) {
	t.Helper()
	columns := headerColumns(header)
	for _, c := range cells {
		column, found := columns[c.header]
		if !found {
			t.Fatalf("header %q is missing from %q", c.header, header)
		}
		before, after, ok := splitAtColumn(row, column)
		startsField := before == "" || strings.HasSuffix(before, " ")
		if !ok || !startsField || !strings.HasPrefix(after, c.value) {
			t.Errorf("expected %q under %s in column %d:\n%s\n%s", c.value, c.header, column, header, row)
		}
	}
}

func flagGlyph(isSet bool, glyph string) string {
	if isSet {
		return glyph
	}
	return "-"
}

// alignmentTickets returns a ticket for every priority and state, with short and long ticket
// IDs, set and unset flags, and unbroken titles too long for an 80-column terminal.
func alignmentTickets() []*core.TicketView {
	priorities := []crdt.Priority{crdt.PriorityP0, crdt.PriorityP1, crdt.PriorityP2, crdt.PriorityP3, crdt.PriorityP4}
	states := []crdt.State{crdt.StateOpen, crdt.StateDeferred, crdt.StateClosed}
	prefixes := []string{"A", "NITPICKING"}
	var tickets []*core.TicketView
	for _, priority := range priorities {
		for _, state := range states {
			n := len(tickets)
			tickets = append(tickets, &core.TicketView{
				TicketID: fmt.Sprintf("%s-%06d", prefixes[n%len(prefixes)], n),
				Title:    "Title" + strings.Repeat("x", 150),
				Priority: priority,
				State:    state,
				Ready:    n%4 == 0,
				Claimed:  n%4 == 1,
				// Sets and clears the marker in every combination with the other two flags.
				ChildCount: n % 3,
			})
		}
	}
	return tickets
}

func TestTableViews_TerminalOutput_AlignsValuesUnderHeadersWithinWidth(t *testing.T) {
	t.Parallel()

	readyCells := func(tv *core.TicketView) []cell {
		return []cell{{"ID", tv.TicketID}, {"PRI", string(tv.Priority)}, {"TITLE", "Title"}}
	}
	queryListCells := func(tv *core.TicketView) []cell {
		return []cell{
			{"ID", tv.TicketID},
			{"PRI", string(tv.Priority)},
			{"STATE", string(tv.State)},
			{"R", flagGlyph(tv.Ready, "✓")},
			{"C", flagGlyph(tv.Claimed, "●")},
			{"D", flagGlyph(tv.ChildCount > 0, "+")},
			{"TITLE", "Title"},
		}
	}
	views := []struct {
		name   string
		render func(tickets []*core.TicketView, cfg DisplayConfig, theme Theme) string
		cells  func(tv *core.TicketView) []cell
	}{
		{"ready", func(tickets []*core.TicketView, cfg DisplayConfig, theme Theme) string {
			return RenderReady(tickets, nil, true, cfg, theme)
		}, readyCells},
		{"query list and query closable", func(tickets []*core.TicketView, cfg DisplayConfig, theme Theme) string {
			return RenderQueryList(tickets, nil, true, "", cfg, theme)
		}, queryListCells},
	}
	allTickets := alignmentTickets()
	ticketSets := []struct {
		name    string
		tickets []*core.TicketView
	}{
		{"mixed ID lengths", allTickets},
		{"short ID only", allTickets[:1]},
		{"long ID only", allTickets[1:2]},
	}
	for _, view := range views {
		for _, set := range ticketSets {
			for _, color := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/color=%t", view.name, set.name, color), func(t *testing.T) {
					t.Parallel()

					// Given
					cfg := DisplayConfig{IsTTY: true, Color: color, Color256: color, Width: 80}

					// When
					output := view.render(set.tickets, cfg, NewThemeForConfig(cfg))

					// Then
					lines := strings.Split(ansi.Strip(output), "\n")
					if len(lines) <= len(set.tickets) {
						t.Fatalf("expected a header and %d rows, got:\n%s", len(set.tickets), output)
					}
					for i, tv := range set.tickets {
						row := lines[i+1]
						assertCellsUnderHeaders(t, lines[0], row, view.cells(tv))
						if got := columnsOnWidestTerminal(row); got > cfg.Width {
							t.Errorf("row takes %d of %d columns: %q", got, cfg.Width, row)
						}
					}
				})
			}
		}
	}
}

func TestRenderRelTree_AnyTerminalStyle_AlignsValuesUnderHeaders(t *testing.T) {
	t.Parallel()

	configs := []struct {
		name string
		cfg  DisplayConfig
	}{
		{"plain", DisplayConfig{IsTTY: true, Width: 80}},
		{"color", DisplayConfig{IsTTY: true, Color: true, Color256: true, Width: 80}},
	}
	for _, tc := range configs {
		for _, root := range alignmentTickets() {
			t.Run(fmt.Sprintf("%s/%s %s", tc.name, root.Priority, root.State), func(t *testing.T) {
				t.Parallel()

				// Given: untruncated titles that wrap, and a parent cycle whose closing row follows the child.
				child := &core.TreeNode{TicketID: "APP-cccccc", Title: root.Title, Priority: root.Priority, State: root.State, Focused: true, Expanded: true}
				res := core.RelTreeResult{
					CycleDetected: true,
					CycleParentID: root.TicketID,
					Root: &core.TreeNode{
						TicketID: root.TicketID, Title: root.Title, Priority: root.Priority, State: root.State,
						Expanded: true, ChildCount: 1, Children: []*core.TreeNode{child},
					},
				}

				// When
				output := RenderRelTree(res, false, tc.cfg, NewThemeForConfig(tc.cfg))

				// Then
				table, _, _ := strings.Cut(ansi.Strip(output), "\n\n")
				lines := strings.Split(table, "\n")
				header := lines[0]
				hierarchyColumn := headerColumns(header)["HIERARCHY"]
				rootRows, childRows, cycleRows, wrappedRows := 0, 0, 0, 0
				for _, row := range lines[1:] {
					priorityAndState := []cell{{"PRI", string(root.Priority)}, {"STATE", string(root.State)}}
					switch {
					case strings.Contains(row, "[cycle]"):
						cycleRows++
						assertTreeStartsAt(t, hierarchyColumn, header, row)
					case strings.Contains(row, child.TicketID):
						childRows++
						assertCellsUnderHeaders(t, header, row, priorityAndState)
						before, tree, _ := splitAtColumn(row, hierarchyColumn)
						if !strings.HasSuffix(before, " ") || strings.HasPrefix(tree, " ") {
							t.Errorf("expected the tree to start in column %d:\n%s\n%s", hierarchyColumn, header, row)
						}
					case strings.Contains(row, root.TicketID):
						rootRows++
						assertCellsUnderHeaders(t, header, row, append(priorityAndState, cell{"HIERARCHY", root.TicketID}))
					default:
						wrappedRows++
						assertTreeStartsAt(t, hierarchyColumn, header, row)
					}
				}
				if rootRows != 1 || childRows != 1 || cycleRows != 1 || wrappedRows == 0 {
					t.Fatalf("expected a root, a child, a cycle, and wrapped rows, got:\n%s", table)
				}
			})
		}
	}
}

// assertTreeStartsAt fails unless the first visible character of row, a tree connector or
// rail, is in the given display column.
func assertTreeStartsAt(t *testing.T, column int, header, row string) {
	t.Helper()
	indent := len(row) - len(strings.TrimLeft(row, " "))
	if indent != column {
		t.Errorf("expected the tree to start in column %d, got %d:\n%s\n%s", column, indent, header, row)
	}
}

func TestHeaderlessViews_TerminalOutput_PadPriorityLikeTables(t *testing.T) {
	t.Parallel()

	// Given
	claimedAtMS := time.Date(2026, 12, 15, 11, 30, 0, 0, time.UTC).UnixMilli()
	tickets := []*core.TicketView{{
		TicketID: "APP-111111", Title: "Rotate keys", Priority: crdt.PriorityP1, State: crdt.StateOpen,
		Claimed: true, ClaimAuthor: new("alice"), ClaimedAtMS: &claimedAtMS, DirectBlockerIDs: []string{"APP-222222"},
	}}
	cfg := DisplayConfig{IsTTY: true, Width: 80}
	theme := NewTheme(false)

	cases := []struct {
		name   string
		output string
		want   string
	}{
		{"claim list", RenderClaimList(tickets, nil, time.UnixMilli(claimedAtMS), cfg, theme), "APP-111111  P1   open      Rotate keys"},
		{"query blocked", RenderQueryBlocked(tickets, nil, true, cfg, theme), "APP-111111  P1   ●  Rotate keys"},
		{"query search", RenderQuerySearch([]core.QuerySearchHit{{Ticket: tickets[0]}}, "rotate", false, cfg, theme), "APP-111111  P1   open      - ● -  Rotate keys"},
		{"rel graph", RenderRelGraph(core.RelGraphResult{Nodes: tickets}, true, cfg, theme), "APP-111111  P1   open      ●  Rotate keys"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Then
			got, _, _ := strings.Cut(tc.output, "\n")
			if got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// A row that is too wide does not overflow the terminal: it wraps, and its ellipsis moves to a
// line of its own. This test therefore checks where the ellipsis is instead of the row's width.
func TestTruncatingViews_LongTitle_KeepEllipsisOnTitleLine(t *testing.T) {
	t.Parallel()

	cfg := DisplayConfig{IsTTY: true, Width: 80}
	theme := NewTheme(false)
	views := []struct {
		name   string
		render func(tickets []*core.TicketView) string
	}{
		{"ready", func(tickets []*core.TicketView) string { return RenderReady(tickets, nil, true, cfg, theme) }},
		{"query list", func(tickets []*core.TicketView) string {
			return RenderQueryList(tickets, nil, true, "", cfg, theme)
		}},
		{"query blocked", func(tickets []*core.TicketView) string {
			return RenderQueryBlocked(tickets, nil, true, cfg, theme)
		}},
		{"rel graph", func(tickets []*core.TicketView) string {
			return RenderRelGraph(core.RelGraphResult{Nodes: tickets}, true, cfg, theme)
		}},
	}
	for _, view := range views {
		for _, tv := range alignmentTickets()[:2] {
			t.Run(view.name+"/"+tv.TicketID, func(t *testing.T) {
				t.Parallel()

				// When
				output := view.render([]*core.TicketView{tv})

				// Then
				_, fromTitle, found := strings.Cut(output, "Title")
				if !found {
					t.Fatalf("expected the title, got:\n%s", output)
				}
				title, _, _ := strings.Cut(fromTitle, "\n")
				if !strings.HasSuffix(title, "x…") {
					t.Errorf("expected the title line to end in an ellipsis, got:\n%s", output)
				}
			})
		}
	}
}

func TestRenderRelTree_TruncatedTitles_FillTerminalWidthWithoutWrapping(t *testing.T) {
	t.Parallel()

	type expectedRow struct {
		ticketID      string
		suffix        string
		wantTitleCols int // checked when > 0
	}
	longTitle := "Title" + strings.Repeat("x", 150)

	cases := []struct {
		name  string
		width int
		build func() (core.RelTreeResult, []expectedRow)
	}{
		{
			name:  "depth 5 with 10-char prefix at 80 cols",
			width: 80,
			build: func() (core.RelTreeResult, []expectedRow) {
				d5 := &core.TreeNode{
					TicketID: "NITPICKING-5d6e7f", Title: longTitle,
					Priority: crdt.PriorityP2, State: crdt.StateOpen, Focused: true, Expanded: true,
				}
				d4 := &core.TreeNode{
					TicketID: "NITPICKING-7k2m9p", Title: longTitle,
					Priority: crdt.PriorityP0, State: crdt.StateOpen, Expanded: true, ChildCount: 1,
					Children: []*core.TreeNode{d5},
				}
				d3 := &core.TreeNode{
					TicketID: "NITPICKING-4c5d6e", Title: longTitle,
					Priority: crdt.PriorityP1, State: crdt.StateDeferred, Expanded: true, ChildCount: 1,
					Children: []*core.TreeNode{d4},
				}
				d2 := &core.TreeNode{
					TicketID: "NITPICKING-2d4f8h", Title: longTitle,
					Priority: crdt.PriorityP1, State: crdt.StateClosed, Expanded: true, ChildCount: 1,
					Children: []*core.TreeNode{d3},
				}
				d1 := &core.TreeNode{
					TicketID: "NITPICKING-0r0t1v", Title: longTitle,
					Priority: crdt.PriorityP1, State: crdt.StateOpen, Expanded: true, ChildCount: 1,
					Children: []*core.TreeNode{d2},
				}
				return core.RelTreeResult{FocusedID: d5.TicketID, Expand: core.ExpandTarget, Root: d1}, []expectedRow{
					{ticketID: d1.TicketID, suffix: "x…", wantTitleCols: 44},
					{ticketID: d2.TicketID, suffix: "x…", wantTitleCols: 41},
					{ticketID: d3.TicketID, suffix: "x…", wantTitleCols: 38},
					{ticketID: d4.TicketID, suffix: "x…", wantTitleCols: 35},
					{ticketID: d5.TicketID, suffix: "x…", wantTitleCols: 32},
				}
			},
		},
		{
			name:  "with and without collapsed notes at 80 cols (10-char prefix)",
			width: 80,
			build: func() (core.RelTreeResult, []expectedRow) {
				d5Collapsed := &core.TreeNode{
					TicketID: "NITPICKING-5d6e7f", Title: longTitle,
					Priority: crdt.PriorityP2, State: crdt.StateOpen, Expanded: false, ChildCount: 12,
				}
				d5Leaf := &core.TreeNode{
					TicketID: "NITPICKING-5d6e8f", Title: longTitle,
					Priority: crdt.PriorityP3, State: crdt.StateClosed, Focused: true, Expanded: true,
				}
				d4 := &core.TreeNode{
					TicketID: "NITPICKING-7k2m9p", Title: longTitle,
					Priority: crdt.PriorityP0, State: crdt.StateOpen, Expanded: true, ChildCount: 2,
					Children: []*core.TreeNode{d5Collapsed, d5Leaf},
				}
				d3 := &core.TreeNode{
					TicketID: "NITPICKING-4c5d6e", Title: longTitle,
					Priority: crdt.PriorityP1, State: crdt.StateOpen, Expanded: true, ChildCount: 1,
					Children: []*core.TreeNode{d4},
				}
				d2Expanded := &core.TreeNode{
					TicketID: "NITPICKING-2d4f9h", Title: longTitle,
					Priority: crdt.PriorityP1, State: crdt.StateOpen, Expanded: true, ChildCount: 1,
					Children: []*core.TreeNode{d3},
				}
				d2Collapsed := &core.TreeNode{
					TicketID: "NITPICKING-2d4f8h", Title: longTitle,
					Priority: crdt.PriorityP4, State: crdt.StateDeferred, Expanded: false, ChildCount: 2,
				}
				d1 := &core.TreeNode{
					TicketID: "NITPICKING-0r0t1v", Title: longTitle,
					Priority: crdt.PriorityP1, State: crdt.StateOpen, Expanded: true, ChildCount: 2,
					Children: []*core.TreeNode{d2Collapsed, d2Expanded},
				}
				return core.RelTreeResult{FocusedID: d5Leaf.TicketID, Expand: core.ExpandTarget, Root: d1}, []expectedRow{
					{ticketID: d1.TicketID, suffix: "x…"},
					{ticketID: d2Collapsed.TicketID, suffix: "x… (+2 children)"},
					{ticketID: d2Expanded.TicketID, suffix: "x…"},
					{ticketID: d3.TicketID, suffix: "x…"},
					{ticketID: d4.TicketID, suffix: "x…"},
					{ticketID: d5Collapsed.TicketID, suffix: "x… (+12 children)"},
					{ticketID: d5Leaf.TicketID, suffix: "x…", wantTitleCols: 32},
				}
			},
		},
		{
			name:  "short prefix with and without collapsed notes at 80 cols",
			width: 80,
			build: func() (core.RelTreeResult, []expectedRow) {
				collapsed := &core.TreeNode{
					TicketID: "A-222222", Title: longTitle,
					Priority: crdt.PriorityP2, State: crdt.StateDeferred, Expanded: false, ChildCount: 3,
				}
				leaf := &core.TreeNode{
					TicketID: "A-333333", Title: longTitle,
					Priority: crdt.PriorityP1, State: crdt.StateOpen, Focused: true, Expanded: true,
				}
				root := &core.TreeNode{
					TicketID: "A-111111", Title: longTitle,
					Priority: crdt.PriorityP0, State: crdt.StateOpen, Expanded: true, ChildCount: 2,
					Children: []*core.TreeNode{collapsed, leaf},
				}
				return core.RelTreeResult{FocusedID: leaf.TicketID, Expand: core.ExpandTarget, Root: root}, []expectedRow{
					{ticketID: root.TicketID, suffix: "x…"},
					{ticketID: collapsed.TicketID, suffix: "x… (+3 children)"},
					{ticketID: leaf.TicketID, suffix: "x…"},
				}
			},
		},
		{
			name:  "wider 100-col terminal with and without collapsed notes",
			width: 100,
			build: func() (core.RelTreeResult, []expectedRow) {
				collapsed := &core.TreeNode{
					TicketID: "NITPICKING-222222", Title: longTitle,
					Priority: crdt.PriorityP2, State: crdt.StateOpen, Expanded: false, ChildCount: 5,
				}
				leaf := &core.TreeNode{
					TicketID: "NITPICKING-333333", Title: longTitle,
					Priority: crdt.PriorityP1, State: crdt.StateOpen, Focused: true, Expanded: true,
				}
				root := &core.TreeNode{
					TicketID: "NITPICKING-111111", Title: longTitle,
					Priority: crdt.PriorityP1, State: crdt.StateOpen, Expanded: true, ChildCount: 2,
					Children: []*core.TreeNode{collapsed, leaf},
				}
				return core.RelTreeResult{FocusedID: leaf.TicketID, Expand: core.ExpandTarget, Root: root}, []expectedRow{
					{ticketID: root.TicketID, suffix: "x…"},
					{ticketID: collapsed.TicketID, suffix: "x… (+5 children)"},
					{ticketID: leaf.TicketID, suffix: "x…"},
				}
			},
		},
	}

	styles := []struct {
		name  string
		color bool
	}{
		{"plain", false},
		{"color", true},
	}

	for _, tc := range cases {
		for _, style := range styles {
			t.Run(tc.name+"/"+style.name, func(t *testing.T) {
				t.Parallel()

				// Given
				res, wantRows := tc.build()
				cfg := DisplayConfig{IsTTY: true, Color: style.color, Color256: style.color, Width: tc.width}

				// When
				output := RenderRelTree(res, true, cfg, NewThemeForConfig(cfg))

				// Then
				table, _, _ := strings.Cut(ansi.Strip(output), "\n\n")
				lines := strings.Split(table, "\n")
				if len(lines) != 1+len(wantRows) {
					t.Fatalf("expected 1 header + %d single-line rows (no wrapping), got %d lines:\n%s", len(wantRows), len(lines), table)
				}
				for i, want := range wantRows {
					row := lines[i+1]
					if !strings.Contains(row, want.ticketID) {
						t.Errorf("row %d: expected ticket ID %s, got %q", i+1, want.ticketID, row)
					}
					if !strings.HasSuffix(row, want.suffix) {
						t.Errorf("row %d (%s): expected row to end with %q, got %q", i+1, want.ticketID, want.suffix, row)
					}
					if gotWidth := columnsOnWidestTerminal(row); gotWidth != cfg.Width {
						t.Errorf("row %d (%s): got width %d, want exact terminal width %d: %q", i+1, want.ticketID, gotWidth, cfg.Width, row)
					}
					if want.wantTitleCols > 0 {
						_, fromTitle, found := strings.Cut(row, want.ticketID+"  ")
						if !found {
							t.Fatalf("row %d (%s): missing title after ticket ID in %q", i+1, want.ticketID, row)
						}
						if gotTitleCols := columnsOnWidestTerminal(fromTitle); gotTitleCols != want.wantTitleCols {
							t.Errorf("row %d (%s): title took %d columns, want %d: %q", i+1, want.ticketID, gotTitleCols, want.wantTitleCols, fromTitle)
						}
					}
				}
			})
		}
	}
}

func TestHeaderlessViews_PipedOutput_KeepPriorityUnpadded(t *testing.T) {
	t.Parallel()

	// Given
	claimedAtMS := time.Date(2026, 12, 15, 11, 30, 0, 0, time.UTC).UnixMilli()
	tickets := []*core.TicketView{{
		TicketID: "APP-111111", Title: "Rotate keys", Priority: crdt.PriorityP1, State: crdt.StateOpen, Author: "bob",
		Claimed: true, ClaimAuthor: new("alice"), ClaimedAtMS: &claimedAtMS, DirectBlockerIDs: []string{"APP-222222"},
	}}
	cfg := DisplayConfig{Width: 80}
	theme := NewTheme(false)

	cases := []struct {
		name string
		got  string
		want string
	}{
		{"claim list", RenderClaimList(tickets, nil, time.UnixMilli(claimedAtMS), cfg, theme), "APP-111111\tP1\topen\talice\t2026-12-15T11:30:00Z\tRotate keys\n"},
		{"query blocked", RenderQueryBlocked(tickets, nil, true, cfg, theme), "APP-111111\tP1\ttrue\tAPP-222222\t\tRotate keys\n"},
		{"query search", RenderQuerySearch([]core.QuerySearchHit{{Ticket: tickets[0]}}, "rotate", false, cfg, theme), "APP-111111\tP1\topen\tfalse\ttrue\tfalse\tbob\tfalse\tRotate keys\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Then
			if tc.got != tc.want {
				t.Errorf("got  %q\nwant %q", tc.got, tc.want)
			}
		})
	}
}

func TestRenderLabelList_AnyTerminalWidth_RulesMatchRowWidth(t *testing.T) {
	t.Parallel()

	const narrowestTable = 44 // LABEL keeps 14 columns, however narrow the terminal is.
	widths := []struct {
		terminal        int
		table           int
		hasDistribution bool
	}{
		{terminal: 30, table: narrowestTable},
		{terminal: 44, table: narrowestTable},
		{terminal: 47, table: 45},
		{terminal: 60, table: 58},
		{terminal: 71, table: 69},
		{terminal: 72, table: 72, hasDistribution: true},
		{terminal: 78, table: 78, hasDistribution: true},
		{terminal: 79, table: 79, hasDistribution: true},
		{terminal: 80, table: 79, hasDistribution: true},
		{terminal: 81, table: 80, hasDistribution: true},
		{terminal: 95, table: 94, hasDistribution: true},
		{terminal: 100, table: 94, hasDistribution: true},
		{terminal: 120, table: 94, hasDistribution: true},
	}
	for _, width := range widths {
		for _, color := range []bool{false, true} {
			for _, trunc := range []bool{false, true} {
				t.Run(fmt.Sprintf("width=%d/color=%t/trunc=%t", width.terminal, color, trunc), func(t *testing.T) {
					t.Parallel()

					// Given: three keys, whose labels are short, too long for any LABEL column, and wide.
					groups := []core.LabelListGroup{
						{Key: "area", Values: []core.LabelValueStat{
							{Value: "cli", Total: 4, Open: 2, Deferred: 1, Closed: 1},
							{Value: strings.Repeat("x", 60), Total: 3, Closed: 3},
						}},
						{Key: "team", Values: []core.LabelValueStat{{Value: strings.Repeat("界", 30), Total: 2, Deferred: 2}}},
						{Key: "type", Values: []core.LabelValueStat{{Value: "fix", Total: 99999, Open: 99999}}},
					}
					cfg := DisplayConfig{IsTTY: true, Color: color, Color256: color, Width: width.terminal}

					// When
					output := RenderLabelList(groups, trunc, cfg, NewThemeForConfig(cfg))

					// Then
					if hasColor := output != ansi.Strip(output); hasColor != color {
						t.Fatalf("expected color=%t, got:\n%q", color, output)
					}
					lines := strings.Split(ansi.Strip(output), "\n")
					if got := strings.Contains(lines[0], "DISTRIBUTION"); got != width.hasDistribution {
						t.Errorf("expected DISTRIBUTION shown=%t, got header %q", width.hasDistribution, lines[0])
					}
					rules, rows := 0, 0
					for _, line := range lines[1:] {
						isRule := line != "" && strings.Trim(line, "─") == ""
						isRow := strings.HasPrefix(line, "area:") || strings.HasPrefix(line, "team:") || strings.HasPrefix(line, "type:")
						if !isRule && !isRow {
							continue
						}
						if got := columnsOnWidestTerminal(line); got != width.table {
							t.Errorf("expected %d columns, got %d: %q", width.table, got, line)
						}
						if isRule {
							rules++
							continue
						}
						rows++
						counts, _, _ := strings.Cut(line, "  [")
						headerThroughCounts, _, _ := strings.Cut(lines[0], "  DISTRIBUTION")
						if want, got := columnsOnWidestTerminal(counts), columnsOnWidestTerminal(headerThroughCounts); got != want {
							t.Errorf("expected CLOSED to end in column %d like its counts, got %d:\n%s\n%s", want, got, lines[0], line)
						}
						if got := strings.HasSuffix(line, "]"); got != width.hasDistribution {
							t.Errorf("expected row to end with a bar=%t: %q", width.hasDistribution, line)
						}
					}
					// One rule under the header, one between each pair of keys, and one above the footer.
					if rules != 4 || rows != 4 {
						t.Errorf("expected 4 rules and 4 rows, got %d and %d:\n%s", rules, rows, strings.Join(lines, "\n"))
					}
				})
			}
		}
	}
}
