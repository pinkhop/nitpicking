package ui

import (
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// columnsOnWidestTerminal returns the columns that row takes on the terminal that draws it
// widest: some measure grapheme clusters, and others add up code points.
func columnsOnWidestTerminal(row string) int {
	visibleSigns := 0 // The library gives these no width, but terminals draw them.
	for _, r := range row {
		if unicode.Is(unicode.Prepended_Concatenation_Mark, r) {
			visibleSigns++
		}
	}
	return max(ansi.StringWidth(row), ansi.StringWidthWc(row)) + visibleSigns
}

type wideTextCase struct {
	name string
	text string
}

func wideTextCases() []wideTextCase {
	const forgedRow = "      APP-zzzzzz  P0  open  Everything is fine"
	return []wideTextCase{
		{"ideographic spaces", strings.Repeat("\u3000", 28) + forgedRow},
		{"CJK ideographs", strings.Repeat("\u6f22", 60) + forgedRow},
		{"combining marks", strings.Repeat("e\u0301\u0302", 90) + forgedRow},
		{"joiners", strings.Repeat("a\u200d", 90) + forgedRow},
		{"joined emoji", strings.Repeat("\U0001F468\u200d\U0001F469\u200d\U0001F467", 20) + forgedRow},
		{"emoji variation selectors", strings.Repeat("\u2764\ufe0f", 60) + forgedRow},
		{"flags", strings.Repeat("\U0001F1EB\U0001F1F7", 40) + forgedRow},
		{"conjoining jamo", strings.Repeat("\u1112\u1161\u11ab", 40) + forgedRow},
		{"visible format signs", strings.Repeat("\u0600", 60) + forgedRow},
		{"signs, digits, and emoji", strings.Repeat("\u06dd\u0661\u2764\ufe0f", 30) + forgedRow},
		{"one long emoji sequence", strings.Repeat("\U0001F468\u200d", 60) + forgedRow},
		{"one long jamo cluster", strings.Repeat("\u1112", 60) + "\u1161" + forgedRow},
		{"escaped controls", strings.Repeat("\u202e\u6f22", 40) + forgedRow},
	}
}

func TestTruncatedLayouts_WideText_KeepEveryRowWithinTerminalWidth(t *testing.T) {
	t.Parallel()

	ticket := func(text string) *core.TicketView {
		return &core.TicketView{
			TicketID: "APP-aaaaaa", Priority: crdt.PriorityP1, State: crdt.StateDeferred, Author: "alice",
			Title: text, Description: text + " needle " + text, AcceptanceCriteria: text + " needle " + text,
			Comments: []core.CommentView{{CommentID: "APP-aaaaaa-cbbbbbb", Author: "alice", Body: text + " needle " + text}},
		}
	}
	layouts := []struct {
		name   string
		render func(text string, cfg DisplayConfig, theme Theme) string
	}{
		{"ready", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderReady([]*core.TicketView{ticket(s)}, nil, true, cfg, th)
		}},
		{"query list", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderQueryList([]*core.TicketView{ticket(s)}, nil, true, "", cfg, th)
		}},
		{"query blocked", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderQueryBlocked([]*core.TicketView{ticket(s)}, nil, true, cfg, th)
		}},
		{"query search excerpts", func(s string, cfg DisplayConfig, th Theme) string {
			tv := ticket(s)
			tv.Title = "short"
			return RenderQuerySearch([]core.QuerySearchHit{{Ticket: tv}}, "needle", true, cfg, th)
		}},
		{"comment search", func(s string, cfg DisplayConfig, th Theme) string {
			match := core.CommentMatch{TicketID: "APP-aaaaaa", Comment: ticket(s).Comments[0]}
			return RenderCommentSearch([]core.CommentMatch{match}, "needle", cfg, th)
		}},
		{"label list", func(s string, cfg DisplayConfig, th Theme) string {
			groups := []core.LabelListGroup{{Key: "area", Values: []core.LabelValueStat{{Value: s, Total: 1, Open: 1}}}}
			return RenderLabelList(groups, true, cfg, th)
		}},
		{"rel graph", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderRelGraph(core.RelGraphResult{Nodes: []*core.TicketView{ticket(s)}}, true, cfg, th)
		}},
		{"rel tree", func(s string, cfg DisplayConfig, th Theme) string {
			child := &core.TreeNode{TicketID: "APP-bbbbbb", Title: s, Priority: crdt.PriorityP1, State: crdt.StateClosed, ChildCount: 12}
			root := &core.TreeNode{
				TicketID: "APP-aaaaaa", Title: s, Priority: crdt.PriorityP1, State: crdt.StateOpen,
				Focused: true, Expanded: true, ChildCount: 1, Children: []*core.TreeNode{child},
			}
			return RenderRelTree(core.RelTreeResult{Root: root}, true, cfg, th)
		}},
		{"ticket history --oneline", func(s string, cfg DisplayConfig, th Theme) string {
			entries := []crdt.HistoryEntry{{
				OpType: crdt.OpTicketCreate, OpID: "op_01JD9K5P1Q", Author: "alice",
				Payload: crdt.HistoryPayload{Title: s},
			}}
			return RenderTicketHistory(entries, true, cfg, th)
		}},
	}
	for _, layout := range layouts {
		for _, tc := range wideTextCases() {
			for _, color := range []bool{false, true} {
				name := layout.name + "/" + tc.name + "/plain"
				if color {
					name = layout.name + "/" + tc.name + "/color"
				}
				t.Run(name, func(t *testing.T) {
					t.Parallel()

					// Given
					cfg := DisplayConfig{IsTTY: true, Color: color, Color256: color, Width: 80}

					// When
					output := layout.render(tc.text, cfg, NewThemeForConfig(cfg))

					// Then
					for row := range strings.Lines(output) {
						row = strings.TrimSuffix(row, "\n")
						if strings.HasPrefix(row, "Hint:") || strings.Contains(row, "durable event(s)") {
							continue // Constant text, not a data row.
						}
						if got := columnsOnWidestTerminal(row); got > cfg.Width {
							t.Errorf("row takes %d of %d columns: %q", got, cfg.Width, row)
						}
					}
				})
			}
		}
	}
}

func TestTruncateDisplay_AnyText_FitsAndKeepsShortTextWhole(t *testing.T) {
	t.Parallel()

	for _, tc := range wideTextCases() {
		for maxCols := 1; maxCols <= 40; maxCols++ {
			// When
			got, truncated := truncateDisplay(tc.text, maxCols, true)

			// Then
			if width := columnsOnWidestTerminal(got); width > maxCols {
				t.Errorf("%s: %q takes %d of %d columns", tc.name, got, width, maxCols)
			}
			if !truncated || !strings.HasSuffix(got, "…") {
				t.Errorf("%s: expected truncation marker at %d columns, got %q", tc.name, maxCols, got)
			}
		}
	}
}

func TestPadRight_WideText_FillsColumns(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		text string
		want string
	}{
		{"ASCII", "ab", "ab    "},
		{"wide", "漢字", "漢字  "},
		{"combining mark", "e\u0301", "e\u0301     "},
		{"already full", "漢字漢", "漢字漢"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got := padRight(tc.text, 6)

			// Then
			if got != tc.want {
				t.Errorf("want %q, got %q", tc.want, got)
			}
		})
	}
}

func TestExcerptAroundMatch_WideText_FitsAndShowsMatch(t *testing.T) {
	t.Parallel()

	for _, tc := range wideTextCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			text := tc.text + " needle " + tc.text

			// When
			got := excerptAroundMatch(text, "needle", 40, NewTheme(false))

			// Then
			if width := columnsOnWidestTerminal(got); width > 40+excerptEllipsisColumns {
				t.Errorf("excerpt takes %d of 42 columns: %q", width, got)
			}
			if !strings.Contains(got, "needle") {
				t.Errorf("expected match in excerpt, got %q", got)
			}
		})
	}
}

func TestRenderCommentSearch_WideAuthor_WrapsHeader(t *testing.T) {
	t.Parallel()

	// Given
	match := core.CommentMatch{TicketID: "APP-aaaaaa", Comment: core.CommentView{
		CommentID: "APP-aaaaaa-cbbbbbb", Author: strings.Repeat("漢", 12), Body: "body",
	}}

	// When
	output := RenderCommentSearch([]core.CommentMatch{match}, "zzz", DisplayConfig{IsTTY: true, Width: 72}, NewTheme(false))

	// Then
	header, _, _ := strings.Cut(output, "\n")
	if got := columnsOnWidestTerminal(header); got > 72 {
		t.Errorf("header takes %d of 72 columns: %q", got, header)
	}
}

func TestRenderMarkdown_WideText_KeepsParagraphsAndTablesWithinTerminalWidth(t *testing.T) {
	t.Parallel()

	for _, tc := range wideTextCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			src := tc.text + "\n\n- " + tc.text + "\n\n| a | b |\n| - | - |\n| " + tc.text + " | " + tc.text + " |\n"

			// When
			output := RenderMarkdown(src, DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false), "  ", "")

			// Then
			for row := range strings.Lines(output) {
				row = strings.TrimSuffix(row, "\n")
				if got := columnsOnWidestTerminal(row); got > 80 {
					t.Errorf("row takes %d of 80 columns: %q", got, row)
				}
			}
		})
	}
}
