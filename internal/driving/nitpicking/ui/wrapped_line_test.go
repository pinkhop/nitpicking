package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// longFieldCase renders text in one single-line field that is shown in full. fieldColumn is
// where the field starts, and rail is what continuation lines show before it, if not spaces.
type longFieldCase struct {
	name        string
	fieldColumn int
	rail        string
	render      func(text string, cfg DisplayConfig, theme Theme) string
}

func longFieldCases() []longFieldCase {
	now := time.Unix(0, 0)
	const id = "APP-aaaaaa"
	ticket := func(change func(*core.TicketView)) []*core.TicketView {
		tv := &core.TicketView{TicketID: id, Title: "t", Priority: crdt.PriorityP1, State: crdt.StateOpen, Author: "a", Claimed: true, ClaimAuthor: new("a"), ClaimedAtMS: new(int64(0))}
		change(tv)
		return []*core.TicketView{tv}
	}
	titled := func(text string) []*core.TicketView {
		return ticket(func(tv *core.TicketView) { tv.Title = text })
	}
	claimedBy := func(text string) []*core.TicketView {
		return ticket(func(tv *core.TicketView) { tv.ClaimAuthor = new(text) })
	}
	comment := func(author string) core.CommentView {
		return core.CommentView{CommentID: "APP-aaaaaa-cbbbbbb", Author: author, Body: "b"}
	}
	history := func(entry crdt.HistoryEntry, cfg DisplayConfig, th Theme) string {
		last := crdt.HistoryEntry{OpID: "op2", Author: "a", OpType: crdt.OpStateSet}
		return RenderTicketHistory([]crdt.HistoryEntry{entry, last}, false, cfg, th)
	}
	merge := func(winner, loser core.ConflictOpInfo, cfg DisplayConfig, th Theme) string {
		winner.Side, winner.OpID, loser.Side, loser.OpID = "local", "op1", "incoming", "op2"
		report := core.MergeReport{Conflicts: []core.ConflictRecord{{
			Category: "concurrent_field_write", TicketID: id, FieldOrKey: "title", Winner: winner, Losers: []core.ConflictOpInfo{loser},
		}}}
		return RenderBundleMerge(core.BundleMergeResult{InputPath: "a.npb", Report: report}, cfg, th)
	}
	return []longFieldCase{
		{"ready title", 17, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderReady(titled(s), nil, false, cfg, th)
		}},
		{"query list title", 34, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderQueryList(titled(s), nil, false, "", cfg, th)
		}},
		{"query blocked title", 20, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderQueryBlocked(titled(s), nil, false, cfg, th)
		}},
		{"claim list title", 27, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderClaimList(titled(s), nil, now, cfg, th)
		}},
		{"claim list author", 15, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderClaimList(claimedBy(s), nil, now, cfg, th)
		}},
		{"query search title", 34, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderQuerySearch([]core.QuerySearchHit{{Ticket: titled(s)[0]}}, "zz", false, cfg, th)
		}},
		{"query search author", 15, "", func(s string, cfg DisplayConfig, th Theme) string {
			hit := core.QuerySearchHit{Ticket: ticket(func(tv *core.TicketView) { tv.Author = s })[0], MatchedAuthor: true}
			return RenderQuerySearch([]core.QuerySearchHit{hit}, "zz", false, cfg, th)
		}},
		{"comment search author", 12, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderCommentSearch([]core.CommentMatch{{TicketID: id, Comment: comment(s), MatchedAuthor: true}}, "zz", cfg, th)
		}},
		{"rel graph title", 30, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderRelGraph(core.RelGraphResult{Nodes: titled(s)}, false, cfg, th)
		}},
		{"rel tree root title", 29, "", func(s string, cfg DisplayConfig, th Theme) string {
			root := &core.TreeNode{TicketID: id, Title: s, Priority: crdt.PriorityP1, State: crdt.StateOpen}
			return RenderRelTree(core.RelTreeResult{Root: root}, false, cfg, th)
		}},
		{"rel tree title above a sibling and a child", 32, strings.Repeat(" ", 17) + "|  |", func(s string, cfg DisplayConfig, th Theme) string {
			node := func(title string, children ...*core.TreeNode) *core.TreeNode {
				return &core.TreeNode{TicketID: id, Title: title, Priority: crdt.PriorityP1, State: crdt.StateOpen, Expanded: true, Children: children}
			}
			root := node("root", node(s, node("grandchild")), node("sibling"))
			return RenderRelTree(core.RelTreeResult{Root: root}, false, cfg, NewTheme(false))
		}},
		{"ticket show title", 12, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderTicketShow(titled(s)[0], false, now, cfg, th)
		}},
		{"ticket show author", 13, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderTicketShow(ticket(func(tv *core.TicketView) { tv.Author = s })[0], false, now, cfg, th)
		}},
		{"ticket show claim author", 15, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderTicketShow(claimedBy(s)[0], false, now, cfg, th)
		}},
		{"ticket show label", 10, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderTicketShow(ticket(func(tv *core.TicketView) { tv.Labels = map[string]string{"zz": s} })[0], false, now, cfg, th)
		}},
		{"ticket show comment author", 22, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderTicketShow(ticket(func(tv *core.TicketView) { tv.Comments = []core.CommentView{comment(s)} })[0], false, now, cfg, th)
		}},
		{"ticket show comment author with body", 3, "│", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderTicketShow(ticket(func(tv *core.TicketView) { tv.Comments = []core.CommentView{comment(s)} })[0], true, now, cfg, th)
		}},
		{"comment show author", 12, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderCommentShow(core.CommentMatch{TicketID: id, Comment: comment(s)}, cfg, th)
		}},
		{"ticket history author", 45, "│", func(s string, cfg DisplayConfig, th Theme) string {
			return history(crdt.HistoryEntry{OpID: "op1", Author: s, OpType: crdt.OpBranchDismiss}, cfg, th)
		}},
		{"ticket history title", 9, "│", func(s string, cfg DisplayConfig, th Theme) string {
			return history(crdt.HistoryEntry{OpID: "op1", OpType: crdt.OpTicketCreate, Payload: crdt.HistoryPayload{Title: s}}, cfg, th)
		}},
		{"ticket history field value", 9, "│", func(s string, cfg DisplayConfig, th Theme) string {
			return history(crdt.HistoryEntry{OpID: "op1", OpType: crdt.OpFieldUpdate, Payload: crdt.HistoryPayload{Field: crdt.FieldTitle, FieldValue: new(s)}}, cfg, th)
		}},
		{"ticket history label", 4, "│", func(s string, cfg DisplayConfig, th Theme) string {
			return history(crdt.HistoryEntry{OpID: "op1", OpType: crdt.OpLabelSet, Payload: crdt.HistoryPayload{LabelKey: "zz", LabelValue: s}}, cfg, th)
		}},
		{"ticket create claim author", 15, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderTicketCreate(core.TicketCreateResult{TicketID: id, Claimed: true, ClaimAuthor: s}, cfg, th)
		}},
		{"ticket update value", 20, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderTicketUpdate(core.TicketUpdateResult{TicketID: id, Changes: []core.FieldChange{{Field: crdt.FieldTitle, Value: s}}}, cfg, th)
		}},
		{"claim break author", 30, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderClaimBreak(core.ClaimBreakResult{TicketID: id, WasClaimed: true, ClaimAuthor: s}, cfg, th)
		}},
		{"label set value", 16, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderLabelSet(id, "zz", s, cfg, th)
		}},
		{"label propagate value", 13, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderLabelPropagate(core.LabelPropagateResult{Key: "zz", Value: s, UpdatedIDs: []string{id}}, cfg, th)
		}},
		{"merge winner author", 14, "", func(s string, cfg DisplayConfig, th Theme) string {
			return merge(core.ConflictOpInfo{Author: s}, core.ConflictOpInfo{}, cfg, th)
		}},
		{"merge winner value", 14, "", func(s string, cfg DisplayConfig, th Theme) string {
			return merge(core.ConflictOpInfo{Value: s}, core.ConflictOpInfo{}, cfg, th)
		}},
		{"merge loser author", 14, "", func(s string, cfg DisplayConfig, th Theme) string {
			return merge(core.ConflictOpInfo{}, core.ConflictOpInfo{Author: s}, cfg, th)
		}},
		{"merge loser value", 14, "", func(s string, cfg DisplayConfig, th Theme) string {
			return merge(core.ConflictOpInfo{}, core.ConflictOpInfo{Value: s}, cfg, th)
		}},
		{"doctor message", 13, "", func(s string, cfg DisplayConfig, th Theme) string {
			return RenderWorkspaceDoctor(core.DoctorReport{Findings: []core.DoctorFinding{{Severity: "error", Message: s}}}, cfg, th)
		}},
		{"error detail", 25, "", func(s string, cfg DisplayConfig, _ Theme) string {
			cfg.ErrIsTTY, cfg.ErrWidth, cfg.ErrColor = cfg.IsTTY, cfg.Width, cfg.Color
			return RenderError(core.NewError(core.CategoryValidationError, "r", "t", s), cfg)
		}},
		{"error claim author", 14, "", func(s string, cfg DisplayConfig, _ Theme) string {
			cfg.ErrIsTTY, cfg.ErrWidth, cfg.ErrColor = cfg.IsTTY, cfg.Width, cfg.Color
			ce := core.NewError(core.CategoryClaimConflict, "r", "t", "d")
			ce.Context = &core.ErrorContext{ClaimAuthor: s, ClaimedAtMS: new(int64(0))}
			return RenderError(ce, cfg)
		}},
	}
}

func longTexts() []wideTextCase {
	return []wideTextCase{
		{"ASCII words", "zz" + strings.Repeat(" zzforged  P0  open zz", 16)},
		{"one ASCII word", strings.Repeat("zz", 160)},
		{"spaces before a forged row", "zz" + strings.Repeat(" ", 90) + "zzz-zzzzzz  P0  open zz" + strings.Repeat(" zz", 60)},
		{"wide", strings.Repeat("漢字zz", 60)},
		{"wide words", strings.Repeat("漢字　zz ", 60) + "zz"},
		{"joined emoji", strings.Repeat("\U0001F468\u200d\U0001F469\u200d\U0001F467zz", 40)},
	}
}

func withoutSpaces(text string) string { return strings.ReplaceAll(text, " ", "") }

func TestSingleLineFields_LongTextOnTTY_WrapsAtFieldColumn(t *testing.T) {
	t.Parallel()

	for _, field := range longFieldCases() {
		for _, text := range longTexts() {
			for _, color := range []bool{false, true} {
				name := field.name + "/" + text.name + "/plain"
				if color {
					name = field.name + "/" + text.name + "/color"
				}
				t.Run(name, func(t *testing.T) {
					t.Parallel()

					// Given
					cfg := DisplayConfig{IsTTY: true, Color: color, Color256: color, Width: 80}

					// When
					output := ansi.Strip(field.render(text.text, cfg, NewThemeForConfig(cfg)))

					// Then
					var shown strings.Builder
					continuations := 0
					for line := range strings.Lines(output) {
						line = strings.TrimSuffix(line, "\n")
						if !strings.Contains(line, "zz") && !strings.Contains(line, "漢") {
							continue
						}
						if got := columnsOnWidestTerminal(line); got > cfg.Width {
							t.Errorf("line takes %d of %d columns: %q", got, cfg.Width, line)
						}
						if shown.Len() == 0 {
							shown.WriteString(line)
							continue
						}
						continuations++
						indent := field.rail + strings.Repeat(" ", field.fieldColumn-displayWidth(field.rail))
						rest, hasIndent := strings.CutPrefix(line, indent)
						if !hasIndent || strings.HasPrefix(rest, " ") {
							t.Errorf("continuation line does not start at column %d: %q", field.fieldColumn, line)
						}
						shown.WriteString(rest)
					}
					if continuations == 0 {
						t.Errorf("expected the field to wrap, got:\n%s", output)
					}
					if !strings.Contains(withoutSpaces(shown.String()), withoutSpaces(text.text)) {
						t.Errorf("expected the full text, got:\n%s", output)
					}
				})
			}
		}
	}
}

func TestSingleLineFields_LongTextWhenPiped_StaysOnOneLine(t *testing.T) {
	t.Parallel()

	for _, field := range longFieldCases() {
		t.Run(field.name, func(t *testing.T) {
			t.Parallel()

			// Given
			text := longTexts()[0].text
			if field.name == "label propagate value" {
				t.Skip("the piped layout does not show the value")
			}

			// When
			output := field.render(text, DisplayConfig{IsTTY: false, Width: 80}, NewTheme(false))

			// Then
			if !strings.Contains(output, text) {
				t.Errorf("expected the text unwrapped, got:\n%s", output)
			}
		})
	}
}

func TestSingleLineFields_NarrowTerminal_StillFitAndIndent(t *testing.T) {
	t.Parallel()

	for _, field := range longFieldCases() {
		for _, width := range []int{20, 30, 45} {
			t.Run(field.name, func(t *testing.T) {
				t.Parallel()

				// Given
				cfg := DisplayConfig{IsTTY: true, Width: width}

				// When
				output := field.render(longTexts()[0].text, cfg, NewTheme(false))

				// Then
				isContinuation := false
				for line := range strings.Lines(output) {
					line = strings.TrimSuffix(line, "\n")
					if !strings.Contains(line, "zz") {
						continue
					}
					if got := columnsOnWidestTerminal(line); got > width {
						t.Errorf("line takes %d of %d columns: %q", got, width, line)
					}
					if isContinuation && !strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "│ ") {
						t.Errorf("continuation line starts in the first columns: %q", line)
					}
					isContinuation = true
				}
			})
		}
	}
}

func TestRenderLabelList_LongLabelWithoutTruncation_WrapsInsideLabelColumn(t *testing.T) {
	t.Parallel()

	for _, text := range longTexts() {
		t.Run(text.name, func(t *testing.T) {
			t.Parallel()

			// Given
			groups := []core.LabelListGroup{{Key: "zz", Values: []core.LabelValueStat{{Value: text.text, Total: 7, Open: 7}}}}

			// When
			output := RenderLabelList(groups, false, DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false))

			// Then
			lines := strings.Split(output, "\n")
			first, continuation := lines[2], lines[3]
			if !strings.HasPrefix(first, "zz:") || !strings.Contains(first, "      7       7      0       0  [") {
				t.Errorf("expected the counts on the first line, got %q", first)
			}
			if got := columnsOnWidestTerminal(first); got > 80 {
				t.Errorf("first line takes %d of 80 columns: %q", got, first)
			}
			if !strings.HasPrefix(continuation, "  ") || strings.HasPrefix(continuation, "   ") {
				t.Errorf("expected a 2-column indent, got %q", continuation)
			}
			if got := columnsOnWidestTerminal(continuation); got > 25 {
				t.Errorf("continuation takes %d columns, beyond the 25-column label column: %q", got, continuation)
			}
		})
	}
}

func TestIDLists_ManyIDsOnTTY_WrapBetweenIDsAtListColumn(t *testing.T) {
	t.Parallel()

	ids := make([]string, 40)
	for i := range ids {
		ids[i] = "APP-aaaa" + string(rune('a'+i/20)) + string(rune('a'+i%20))
	}
	ticket := &core.TicketView{
		TicketID: "APP-zzzzzz", Title: "t", DirectBlockerIDs: ids, InheritedBlockerIDs: ids,
		Children: ids, ChildCount: len(ids), BlockedBy: ids, Blocks: ids, RelatedTo: ids,
	}
	testCases := []struct {
		name       string
		listColumn int
		lists      int
		render     func(cfg DisplayConfig, theme Theme) string
	}{
		{"query blocked", 13, 2, func(cfg DisplayConfig, th Theme) string {
			return RenderQueryBlocked([]*core.TicketView{ticket}, nil, true, cfg, th)
		}},
		{"ticket show", 15, 4, func(cfg DisplayConfig, th Theme) string {
			return RenderTicketShow(ticket, false, time.Unix(0, 0), cfg, th)
		}},
		{"error", 20, 1, func(cfg DisplayConfig, _ Theme) string {
			cfg.ErrIsTTY, cfg.ErrWidth = true, cfg.Width
			ce := core.NewError(core.CategoryClaimConflict, "r", "t", "d")
			ce.Context = &core.ErrorContext{TicketIDs: ids}
			return RenderError(ce, cfg)
		}},
		{"rel summary clusters", 6, 1, func(cfg DisplayConfig, th Theme) string {
			return RenderRelSummary(core.RelSummaryResult{RelatedClusters: []core.RelatedCluster{{MemberIDs: ids}}}, cfg, th)
		}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			output := tc.render(DisplayConfig{IsTTY: true, Width: 80}, NewTheme(false))

			// Then
			for line := range strings.Lines(output) {
				line = strings.TrimSuffix(line, "\n")
				column := strings.Index(line, "APP-aaaa")
				if column < 0 {
					continue
				}
				if column != tc.listColumn {
					t.Errorf("IDs start at column %d, want %d: %q", column, tc.listColumn, line)
				}
				if got := columnsOnWidestTerminal(line); got > 80 {
					t.Errorf("line takes %d of 80 columns: %q", got, line)
				}
			}
			for _, id := range ids {
				if got := strings.Count(output, id); got != tc.lists {
					t.Errorf("expected %s whole in each of %d lists, found %d", id, tc.lists, got)
				}
			}
		})
	}
}
