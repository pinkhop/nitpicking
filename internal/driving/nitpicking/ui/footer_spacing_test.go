package ui_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
)

func assertBlankLineBeforeFooter(t *testing.T, out string, color bool, lastBodySubstr string, footerLines []string) {
	t.Helper()
	if color && !strings.Contains(out, "\x1b[") {
		t.Fatalf("expected ANSI sequences when Color=true, got:\n%q", out)
	}
	if !color && strings.Contains(out, "\x1b[") {
		t.Fatalf("expected no ANSI sequences when Color=false, got:\n%q", out)
	}

	plain := stripANSI(out)
	lines := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
	if len(lines) < len(footerLines)+2 {
		t.Fatalf("output too short (%d lines):\n%s", len(lines), plain)
	}

	footerStart := len(lines) - len(footerLines)
	for i, wantPrefix := range footerLines {
		gotLine := lines[footerStart+i]
		if !strings.Contains(gotLine, wantPrefix) {
			t.Fatalf("footer line %d = %q, want substring %q\nfull output:\n%s", i, gotLine, wantPrefix, plain)
		}
	}

	if lines[footerStart-1] != "" {
		t.Fatalf("expected blank line immediately before footer line %q, got %q\nfull output:\n%s",
			lines[footerStart], lines[footerStart-1], plain)
	}
	if footerStart >= 2 && lines[footerStart-2] == "" {
		t.Fatalf("expected only a single blank line before footer, got two\nfull output:\n%s", plain)
	}
	if lastBodySubstr != "" && (footerStart < 2 || !strings.Contains(lines[footerStart-2], lastBodySubstr)) {
		t.Fatalf("expected last body line before blank line to contain %q, got %q\nfull output:\n%s",
			lastBodySubstr, lines[footerStart-2], plain)
	}
}

func TestFooterBlankLine_AllAffectedCommands(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	tsMS := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC).UnixMilli()
	longTitle := "A deliberately very long ticket title that forces truncation on an 80-column TTY display"

	for _, color := range []bool{false, true} {
		mode := "plain"
		if color {
			mode = "color"
		}
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			cfg := ui.DisplayConfig{IsTTY: true, Color: color, Width: 80}
			theme := ui.NewTheme(color)

			t.Run("ready without hint", func(t *testing.T) {
				t.Parallel()
				tickets := []*core.TicketView{
					{TicketID: "APP-aaaaaa", Priority: crdt.PriorityP1, Title: "First task"},
				}
				got := ui.RenderReady(tickets, nil, true, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "First task", []string{"1 ready ticket(s)"})
			})

			t.Run("ready with truncation hint", func(t *testing.T) {
				t.Parallel()
				tickets := []*core.TicketView{
					{TicketID: "APP-aaaaaa", Priority: crdt.PriorityP1, Title: longTitle},
				}
				got := ui.RenderReady(tickets, nil, true, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "APP-aaaaaa", []string{
					"1 ready ticket(s)",
					"Hint: Pass --no-trunc to display full titles.",
				})
			})

			t.Run("query list without hint", func(t *testing.T) {
				t.Parallel()
				tickets := []*core.TicketView{
					{TicketID: "APP-aaaaaa", Priority: crdt.PriorityP1, State: crdt.StateOpen, Ready: true, Title: "First task"},
				}
				got := ui.RenderQueryList(tickets, nil, true, "No tickets matched.", cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "First task", []string{"1 ticket(s)"})
			})

			t.Run("query list and closable with truncation hint", func(t *testing.T) {
				t.Parallel()
				tickets := []*core.TicketView{
					{TicketID: "APP-aaaaaa", Priority: crdt.PriorityP1, State: crdt.StateOpen, Ready: false, Title: longTitle},
				}
				got := ui.RenderQueryList(tickets, nil, true, "No closable tickets matched.", cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "APP-aaaaaa", []string{
					"1 ticket(s)",
					"Hint: Pass --no-trunc to display full titles.",
				})
			})

			t.Run("rel tree without hints", func(t *testing.T) {
				t.Parallel()
				res := core.RelTreeResult{
					FocusedID: "APP-aaaaaa",
					Expand:    core.ExpandAll,
					Root: &core.TreeNode{
						TicketID: "APP-aaaaaa",
						Title:    "Root ticket",
						Priority: crdt.PriorityP1,
						State:    crdt.StateOpen,
						Focused:  true,
						Expanded: true,
					},
				}
				got := ui.RenderRelTree(res, true, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "Root ticket", []string{"focused ticket"})
			})

			t.Run("rel tree with collapsed and truncation hints", func(t *testing.T) {
				t.Parallel()
				res := core.RelTreeResult{
					FocusedID: "APP-bbbbbb",
					Expand:    core.ExpandTarget,
					Root: &core.TreeNode{
						TicketID: "APP-aaaaaa",
						Title:    "Root ticket",
						Priority: crdt.PriorityP1,
						State:    crdt.StateOpen,
						Expanded: true,
						Children: []*core.TreeNode{
							{TicketID: "APP-bbbbbb", Title: longTitle, Priority: crdt.PriorityP2, State: crdt.StateOpen, Focused: true, Expanded: true},
							{TicketID: "APP-cccccc", Title: "Collapsed", Priority: crdt.PriorityP3, State: crdt.StateOpen, ChildCount: 2, Expanded: false},
						},
					},
				}
				got := ui.RenderRelTree(res, true, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "(+2 children)", []string{
					"focused ticket",
					"Hint: Pass --expand siblings or --expand all to expand collapsed branches.",
					"Hint: Pass --no-trunc to display full titles.",
				})
			})

			t.Run("ticket history timeline", func(t *testing.T) {
				t.Parallel()
				entries := []crdt.HistoryEntry{
					{
						OpType:     crdt.OpTicketCreate,
						OpID:       "0123456789abcdef",
						Author:     "alice",
						WallTimeMS: uint64(tsMS), // #nosec G115 -- fixed positive test timestamp
						Payload: crdt.HistoryPayload{
							Title:    "Created ticket",
							Priority: crdt.PriorityP2,
							State:    crdt.StateOpen,
						},
					},
				}
				got := ui.RenderTicketHistory(entries, false, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "priority:", []string{"1 durable event(s)"})
			})

			t.Run("ticket show compact comments", func(t *testing.T) {
				t.Parallel()
				tv := &core.TicketView{
					TicketID:    "APP-aaaaaa",
					Title:       "Ticket with comment",
					Priority:    crdt.PriorityP2,
					State:       crdt.StateOpen,
					Author:      "alice",
					CreatedAtMS: tsMS,
					Ready:       true,
					Comments: []core.CommentView{
						{CommentID: "APP-aaaaaa-c123456", Author: "alice", Body: "Note body", CreatedAtMS: tsMS},
					},
				}
				got := ui.RenderTicketShow(tv, false, now, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "APP-aaaaaa-c123456", []string{
					"Hint: Pass --include-comments to display full comment bodies.",
				})
			})

			t.Run("ticket delete parent detach mode", func(t *testing.T) {
				t.Parallel()
				res := core.TicketDeleteResult{
					TicketID:      "APP-aaaaaa",
					HadChildren:   true,
					ChildrenMode:  core.ChildrenDetach,
					DeletedCount:  1,
					DetachedCount: 1,
					TicketOutcomes: []core.TicketDeleteOutcome{
						{TicketID: "APP-aaaaaa", Outcome: "deleted"},
						{TicketID: "APP-bbbbbb", Outcome: "detached"},
					},
				}
				got := ui.RenderTicketDelete(res, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "detached (parent cleared)", []string{
					"1 deleted  ·  1 children detached",
				})
			})

			t.Run("ticket delete parent delete mode", func(t *testing.T) {
				t.Parallel()
				res := core.TicketDeleteResult{
					TicketID:     "APP-aaaaaa",
					HadChildren:  true,
					ChildrenMode: core.ChildrenDelete,
					DeletedCount: 2,
					TicketOutcomes: []core.TicketDeleteOutcome{
						{TicketID: "APP-aaaaaa", Outcome: "deleted"},
						{TicketID: "APP-bbbbbb", Outcome: "deleted_descendant"},
					},
				}
				got := ui.RenderTicketDelete(res, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "deleted (descendant)", []string{
					"2 deleted",
				})
			})

			t.Run("state close cascade", func(t *testing.T) {
				t.Parallel()
				res := core.StateTransitionResult{
					TransitionedIDs:   []string{"APP-aaaaaa"},
					SkippedClaimedIDs: []string{"APP-bbbbbb"},
				}
				got := ui.RenderStateTransition(res, crdt.StateClosed, true, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "skipped (claimed)", []string{
					"1 transitioned to closed  ·  1 skipped (claimed)",
				})
			})

			t.Run("state defer cascade", func(t *testing.T) {
				t.Parallel()
				res := core.StateTransitionResult{
					TransitionedIDs: []string{"APP-aaaaaa", "APP-bbbbbb"},
				}
				got := ui.RenderStateTransition(res, crdt.StateDeferred, true, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "APP-bbbbbb", []string{
					"2 transitioned to deferred  ·  0 skipped (claimed)",
				})
			})

			t.Run("state undefer batch", func(t *testing.T) {
				t.Parallel()
				res := core.StateTransitionResult{
					TransitionedIDs:   []string{"APP-aaaaaa"},
					SkippedClaimedIDs: []string{"APP-bbbbbb"},
				}
				got := ui.RenderStateTransition(res, crdt.StateOpen, true, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "skipped (claimed)", []string{
					"1 transitioned to open  ·  1 skipped (claimed)",
				})
			})

			t.Run("state close-completed apply", func(t *testing.T) {
				t.Parallel()
				res := core.StateCloseCompletedResult{
					ClosedIDs:         []string{"APP-aaaaaa"},
					SkippedClaimedIDs: []string{"APP-bbbbbb"},
					Entries: []core.CloseCompletedEntry{
						{TicketID: "APP-aaaaaa", Outcome: "closed"},
						{TicketID: "APP-bbbbbb", Outcome: "skipped_claimed"},
					},
				}
				got := ui.RenderStateCloseCompleted(res, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "skipped (claimed)", []string{
					"1 closed  ·  1 skipped (claimed)",
				})
			})

			t.Run("state close-completed dry-run", func(t *testing.T) {
				t.Parallel()
				res := core.StateCloseCompletedResult{
					DryRun:            true,
					SkippedClaimedIDs: []string{"APP-bbbbbb"},
					Entries: []core.CloseCompletedEntry{
						{TicketID: "APP-aaaaaa", Outcome: "would_close"},
						{TicketID: "APP-bbbbbb", Outcome: "would_skip_claimed"},
					},
				}
				got := ui.RenderStateCloseCompleted(res, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "would skip (claimed)", []string{
					"2 candidate(s)  ·  1 claimed (●)",
					"[DRY RUN] No workspace state or local claims were modified.",
				})
			})

			t.Run("label propagate", func(t *testing.T) {
				t.Parallel()
				res := core.LabelPropagateResult{
					Key:        "area",
					Value:      "cli",
					UpdatedIDs: []string{"APP-aaaaaa"},
					SkippedIDs: []string{"APP-bbbbbb"},
				}
				got := ui.RenderLabelPropagate(res, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "skipped (already matched)", []string{
					"1 updated  ·  1 skipped",
				})
			})

			t.Run("workspace fix apply", func(t *testing.T) {
				t.Parallel()
				res := core.FixResult{
					CheckID:      "dangling_parent",
					AppliedCount: 1,
					ModifiedTickets: []core.ModifiedTicket{
						{TicketID: "APP-aaaaaa", ClearedParentID: "APP-zzzzzz"},
					},
				}
				got := ui.RenderWorkspaceFix(res, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "cleared parent APP-zzzzzz", []string{
					"1 repaired",
				})
			})

			t.Run("workspace fix dry-run", func(t *testing.T) {
				t.Parallel()
				res := core.FixResult{
					CheckID: "dangling_parent",
					DryRun:  true,
					ModifiedTickets: []core.ModifiedTicket{
						{TicketID: "APP-aaaaaa", ClearedParentID: "APP-zzzzzz"},
					},
				}
				got := ui.RenderWorkspaceFix(res, cfg, theme)
				assertBlankLineBeforeFooter(t, got, color, "would clear parent APP-zzzzzz", []string{
					"1 planned repair(s)",
					"[DRY RUN] No workspace state or local claims were modified.",
				})
			})
		})
	}
}

func TestFooterBlankLine_NonTTYAndOnelineUnchanged(t *testing.T) {
	t.Parallel()

	cfg := ui.DisplayConfig{IsTTY: false, Color: false, Width: 80}
	theme := ui.NewTheme(false)
	tsMS := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC).UnixMilli()

	tickets := []*core.TicketView{
		{TicketID: "APP-aaaaaa", Priority: crdt.PriorityP1, State: crdt.StateOpen, Ready: true, Title: "Task A"},
	}

	checks := []struct {
		name string
		got  string
		want string
	}{
		{"ready TSV", ui.RenderReady(tickets, nil, true, cfg, theme), "APP-aaaaaa\tP1\tTask A\n"},
		{"query list TSV", ui.RenderQueryList(tickets, nil, true, "empty", cfg, theme), "APP-aaaaaa\tP1\topen\ttrue\tfalse\tfalse\tTask A\n"},
		{"ticket delete TSV", ui.RenderTicketDelete(core.TicketDeleteResult{
			TicketID: "APP-aaaaaa", HadChildren: true, ChildrenMode: core.ChildrenDetach,
			TicketOutcomes: []core.TicketDeleteOutcome{{TicketID: "APP-aaaaaa", Outcome: "deleted"}},
		}, cfg, theme), "APP-aaaaaa\tdeleted\n"},
		{"state transition TSV", ui.RenderStateTransition(core.StateTransitionResult{
			TransitionedIDs: []string{"APP-aaaaaa"},
		}, crdt.StateClosed, true, cfg, theme), "APP-aaaaaa\tclosed\n"},
		{"state close-completed TSV", ui.RenderStateCloseCompleted(core.StateCloseCompletedResult{
			Entries: []core.CloseCompletedEntry{{TicketID: "APP-aaaaaa", Outcome: "closed"}},
		}, cfg, theme), "APP-aaaaaa\tclosed\n"},
		{"label propagate TSV", ui.RenderLabelPropagate(core.LabelPropagateResult{
			UpdatedIDs: []string{"APP-aaaaaa"},
		}, cfg, theme), "APP-aaaaaa\tupdated\n"},
		{"workspace fix TSV", ui.RenderWorkspaceFix(core.FixResult{
			ModifiedTickets: []core.ModifiedTicket{{TicketID: "APP-aaaaaa", ClearedParentID: "APP-zzzzzz"}},
		}, cfg, theme), "APP-aaaaaa\tcleared_parent:APP-zzzzzz\n"},
	}
	for _, tc := range checks {
		if tc.got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, tc.got, tc.want)
		}
	}

	// ticket history --oneline has no footer and no blank line.
	entries := []crdt.HistoryEntry{
		{
			OpType: crdt.OpTicketCreate, OpID: "0123456789abcdef", Author: "alice",
			WallTimeMS: uint64(tsMS), // #nosec G115 -- fixed positive test timestamp
			Payload:    crdt.HistoryPayload{Title: "Created", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
	}
	if got := ui.RenderTicketHistory(entries, true, cfg, theme); strings.Contains(got, "\n\n") || strings.Contains(got, "durable event") {
		t.Errorf("ticket history --oneline unexpected blank line or footer: %q", got)
	}
}
