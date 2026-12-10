package render

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestRenderReady_WidthsPrefixAndPipedTSV(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	tickets := []domain.Ticket{
		{
			ID:        "NITPICKING-7k2m9",
			Priority:  domain.PriorityP0,
			Title:     "Fix JWT expiry off-by-one at midnight UTC when clock skew exceeds threshold",
			CreatedAt: now,
		},
	}

	t.Run("60-col TTY truncates long title with 10-char prefix and emits hint", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		err := RenderReady(&buf, Config{StdoutIsTTY: true, TermWidth: 60, NoColor: "1"}, tickets, true)
		if err != nil {
			t.Fatalf("RenderReady: %v", err)
		}
		out := buf.String()
		if !strings.Contains(out, "NITPICKING-7k2m9") || !strings.Contains(out, "…") || !strings.Contains(out, "--no-trunc") {
			t.Errorf("unexpected 60-col output:\n%s", out)
		}
	})

	t.Run("120-col TTY or --no-trunc shows full title without truncation hint", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		err := RenderReady(&buf, Config{StdoutIsTTY: true, TermWidth: 120, NoColor: "1"}, tickets, true)
		if err != nil {
			t.Fatalf("RenderReady: %v", err)
		}
		out := buf.String()
		if !strings.Contains(out, tickets[0].Title) || strings.Contains(out, "--no-trunc") {
			t.Errorf("unexpected 120-col output:\n%s", out)
		}
	})

	t.Run("piped stdout emits headerless untruncated TSV and 0 bytes when empty", func(t *testing.T) {
		t.Parallel()
		var nonEmpty, empty bytes.Buffer
		if err := RenderReady(&nonEmpty, Config{StdoutIsTTY: false}, tickets, true); err != nil {
			t.Fatalf("RenderReady nonEmpty: %v", err)
		}
		if err := RenderReady(&empty, Config{StdoutIsTTY: false}, nil, true); err != nil {
			t.Fatalf("RenderReady empty: %v", err)
		}
		want := "NITPICKING-7k2m9\tP0\tFix JWT expiry off-by-one at midnight UTC when clock skew exceeds threshold\n"
		if diff := cmp.Diff(want, nonEmpty.String()); diff != "" {
			t.Errorf("TSV mismatch (-want +got):\n%s", diff)
		}
		if empty.Len() != 0 {
			t.Errorf("expected 0 bytes on empty piped ready; got %q", empty.String())
		}
	})
}

func TestRenderTicketListAndClaimList_PipedAndTTY(t *testing.T) {
	t.Parallel()

	claimedAt := time.Date(2026, 12, 6, 16, 10, 0, 0, time.UTC)
	now := time.Date(2026, 12, 6, 18, 10, 0, 0, time.UTC)
	tickets := []domain.Ticket{
		{
			ID:          "AUTH-4c5d6",
			Priority:    domain.PriorityP1,
			State:       domain.StateOpen,
			Ready:       false,
			Claimed:     true,
			ClaimAuthor: "codex-worker-auth-04",
			ClaimedAt:   &claimedAt,
			Title:       "Rotate signing keys without dropping sessions",
		},
	}

	t.Run("query list piped TSV", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		err := RenderTicketList(&buf, Config{StdoutIsTTY: false}, tickets, true, "No tickets matched.", "")
		if err != nil {
			t.Fatalf("RenderTicketList: %v", err)
		}
		want := "AUTH-4c5d6\tP1\topen\tfalse\ttrue\tRotate signing keys without dropping sessions\n"
		if diff := cmp.Diff(want, buf.String()); diff != "" {
			t.Errorf("TSV mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("claim list TTY includes relative age and redacts tokens", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		err := RenderClaimList(&buf, Config{StdoutIsTTY: true, Now: func() time.Time { return now }, NoColor: "1"}, tickets)
		if err != nil {
			t.Fatalf("RenderClaimList: %v", err)
		}
		out := buf.String()
		for _, want := range []string{"AUTH-4c5d6", "codex-worker-auth-04", "2026-12-06 16:10:00Z", "2h ago", "claim tokens redacted"} {
			if !strings.Contains(out, want) {
				t.Errorf("claim list missing %q in:\n%s", want, out)
			}
		}
	})

	t.Run("claim list piped TSV emits RFC3339 UTC timestamp", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		err := RenderClaimList(&buf, Config{StdoutIsTTY: false}, tickets)
		if err != nil {
			t.Fatalf("RenderClaimList piped: %v", err)
		}
		want := "AUTH-4c5d6\tP1\topen\tcodex-worker-auth-04\t2026-12-06T16:10:00.000Z\tRotate signing keys without dropping sessions\n"
		if diff := cmp.Diff(want, buf.String()); diff != "" {
			t.Errorf("TSV mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestRenderTallyAndLabelList_AndColorModes(t *testing.T) {
	t.Parallel()

	tally := domain.Tally{
		Total:    24,
		Open:     14,
		Deferred: 3,
		Closed:   7,
		Ready:    5,
		Claimed:  4,
		ReasonsNotReady: map[domain.ReasonNotReady]int{
			domain.ReasonClaimed:           3,
			domain.ReasonBlocked:           4,
			domain.ReasonDescendantsOpen:   3,
			domain.ReasonDescendantsClosed: 1,
		},
	}

	t.Run("tally distinguishes claimed open only from total claimed", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		err := RenderTally(&buf, Config{StdoutIsTTY: true, TermWidth: 80, NoColor: "1"}, tally)
		if err != nil {
			t.Fatalf("RenderTally: %v", err)
		}
		out := buf.String()
		for _, want := range []string{"claimed (all states): 4", "claimed (open only)", "descendants_closed"} {
			if !strings.Contains(out, want) {
				t.Errorf("tally missing %q in:\n%s", want, out)
			}
		}
	})

	t.Run("label list piped TSV", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		labels := []domain.LabelSummary{
			{
				Key: "area",
				Values: []domain.LabelValueCount{
					{Value: "auth", Open: 45, Deferred: 12, Closed: 85},
				},
			},
		}
		err := RenderLabelList(&buf, Config{StdoutIsTTY: false}, labels)
		if err != nil {
			t.Fatalf("RenderLabelList: %v", err)
		}
		if diff := cmp.Diff("area:auth\t142\t45\t12\t85\n", buf.String()); diff != "" {
			t.Errorf("TSV mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("ticket history 16-color fallback vs NO_COLOR and oneline", func(t *testing.T) {
		t.Parallel()
		entries := []domain.HistoryEntry{
			{
				OpID:     "op_01",
				Author:   "alice",
				WallTime: time.Date(2026, 12, 1, 14, 22, 5, 0, time.UTC),
				OpType:   domain.OpTicketCreate,
				Payload: domain.TicketCreatePayload{
					Title:    "Rotate signing keys",
					Priority: domain.PriorityP2,
					State:    domain.StateDeferred,
				},
			},
			{
				OpID:     "op_02",
				Author:   "alice",
				WallTime: time.Date(2026, 12, 2, 9, 15, 0, 0, time.UTC),
				OpType:   domain.OpCommentAdd,
				Payload: domain.CommentAddPayload{
					CommentID: "AUTH-4c5d6-c7k2m9p",
					Body:      "Line one\nLine two",
				},
			},
		}
		var term16, noColor, oneline bytes.Buffer
		if err := RenderHistory(&term16, Config{StdoutIsTTY: true, Term: "xterm"}, "AUTH-4c5d6", entries, false); err != nil {
			t.Fatalf("RenderHistory term16: %v", err)
		}
		if err := RenderHistory(&noColor, Config{StdoutIsTTY: true, NoColor: "1"}, "AUTH-4c5d6", entries, false); err != nil {
			t.Fatalf("RenderHistory noColor: %v", err)
		}
		if err := RenderHistory(&oneline, Config{StdoutIsTTY: true, NoColor: "1"}, "AUTH-4c5d6", entries, true); err != nil {
			t.Fatalf("RenderHistory oneline: %v", err)
		}
		if !strings.Contains(term16.String(), "\x1b[32m+") {
			t.Errorf("expected 16-color green '+' in:\n%q", term16.String())
		}
		if strings.Contains(noColor.String(), "\x1b[") {
			t.Errorf("unexpected ANSI in NO_COLOR output")
		}
		if strings.Count(strings.TrimSpace(oneline.String()), "\n") != 1 {
			t.Errorf("expected 2 single-line entries in oneline mode:\n%s", oneline.String())
		}
	})
}

func TestRenderRelTreeAndSummaryAndGraph(t *testing.T) {
	t.Parallel()

	tree := domain.TicketTree{
		FocusTicketID:    "AUTH-4c5d6",
		DanglingParent:   true,
		DanglingParentID: "AUTH-dead0",
		Root: domain.TicketTreeNode{
			Ticket:              domain.Ticket{ID: "AUTH-0r0t1", Priority: domain.PriorityP1, State: domain.StateOpen, Title: "Root"},
			OnAncestryPath:      true,
			DescendantsExpanded: true,
			Children: []domain.TicketTreeNode{
				{
					Ticket:              domain.Ticket{ID: "AUTH-2d4f8", Priority: domain.PriorityP1, State: domain.StateOpen, Title: "Sibling", ChildCount: 2},
					DescendantsExpanded: false,
				},
				{
					Ticket:              domain.Ticket{ID: "AUTH-4c5d6", Priority: domain.PriorityP1, State: domain.StateOpen, Title: "Focused"},
					IsFocus:             true,
					OnAncestryPath:      true,
					DescendantsExpanded: true,
				},
			},
		},
	}

	var buf bytes.Buffer
	if err := RenderRelTree(&buf, Config{StdoutIsTTY: true, TermWidth: 80, NoColor: "1"}, tree, "", true); err != nil {
		t.Fatalf("RenderRelTree: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"[dangling_parent] AUTH-dead0", "▶ P1", "(+2 children)", "AUTH-4c5d6"} {
		if !strings.Contains(out, want) {
			t.Errorf("rel tree missing %q in:\n%s", want, out)
		}
	}
}

func TestRenderTicketShowAndCommentShow_GFMTTYvsPiped(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	ticket := domain.Ticket{
		ID:                 "AUTH-4c5d6",
		Title:              "Render GFM prose cleanly",
		Description:        "### Why\n\nA **bold** paragraph with `<ticket_id>` that wraps cleanly at word boundaries inside a narrow viewport.\n\n- First bullet item that wraps onto a hanging continuation line",
		AcceptanceCriteria: "- [x] Verified **GFM** rendering on TTY",
		Priority:           domain.PriorityP1,
		State:              domain.StateOpen,
		Author:             "alice",
		CreatedAt:          now,
		Ready:              true,
		Comments: []domain.Comment{
			{
				ID:        "AUTH-4c5d6-c7k2m9p",
				Author:    "bob",
				CreatedAt: now,
				Body:      "Comment with *emphasis* and a long sentence that wraps cleanly inside 60 columns.",
			},
		},
	}

	t.Run("ticket show TTY wraps GFM prose and preserves placeholders", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		var buf bytes.Buffer
		err := RenderTicketShow(&buf, Config{StdoutIsTTY: true, TermWidth: 60, Now: func() time.Time { return now }}, ticket, true)
		if err != nil {
			t.Fatalf("RenderTicketShow TTY: %v", err)
		}

		// Then:
		out := buf.String()
		if !strings.Contains(out, "\x1b[1mbold\x1b[0m") {
			t.Errorf("expected bold ANSI in TTY ticket show:\n%q", out)
		}
		if !strings.Contains(stripANSI(out), "<ticket_id>") {
			t.Errorf("expected literal <ticket_id> in TTY ticket show:\n%s", out)
		}
		if !strings.Contains(out, "  • First bullet item") {
			t.Errorf("expected bulleted item in TTY ticket show:\n%s", out)
		}
		if !strings.Contains(out, "  [x] Verified") {
			t.Errorf("expected task list item in acceptance criteria:\n%s", out)
		}
		if !strings.Contains(out, "\x1b[3memphasis\x1b[0m") {
			t.Errorf("expected italic ANSI in included comment:\n%q", out)
		}
	})

	t.Run("ticket show NO_COLOR and TERM dumb degrade without ANSI escapes", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		var noColor, dumb, term16 bytes.Buffer
		if err := RenderTicketShow(&noColor, Config{StdoutIsTTY: true, TermWidth: 60, NoColor: "1", Now: func() time.Time { return now }}, ticket, true); err != nil {
			t.Fatalf("NO_COLOR: %v", err)
		}
		if err := RenderTicketShow(&dumb, Config{StdoutIsTTY: true, TermWidth: 60, Term: "dumb", Now: func() time.Time { return now }}, ticket, true); err != nil {
			t.Fatalf("TERM=dumb: %v", err)
		}
		if err := RenderTicketShow(&term16, Config{StdoutIsTTY: true, TermWidth: 60, Term: "xterm", Now: func() time.Time { return now }}, ticket, true); err != nil {
			t.Fatalf("TERM=xterm: %v", err)
		}

		// Then:
		if strings.Contains(noColor.String(), "\x1b[") || strings.Contains(dumb.String(), "\x1b[") {
			t.Errorf("NO_COLOR / TERM=dumb emitted ANSI escapes")
		}
		if !strings.Contains(noColor.String(), "  • First bullet item") {
			t.Errorf("NO_COLOR should still wrap GFM:\n%s", noColor.String())
		}
		if !strings.Contains(term16.String(), "\x1b[36m") {
			t.Errorf("TERM=xterm should use 16-color ANSI escapes:\n%q", term16.String())
		}
	})

	t.Run("ticket show piped emits verbatim prose and CLICOLOR_FORCE forces TTY GFM", func(t *testing.T) {
		t.Parallel()
		// Given/When:
		var piped, forced bytes.Buffer
		if err := RenderTicketShow(&piped, Config{StdoutIsTTY: false, TermWidth: 60, Now: func() time.Time { return now }}, ticket, true); err != nil {
			t.Fatalf("piped: %v", err)
		}
		if err := RenderTicketShow(&forced, Config{StdoutIsTTY: false, ColorForce: "1", TermWidth: 60, Now: func() time.Time { return now }}, ticket, true); err != nil {
			t.Fatalf("forced: %v", err)
		}

		// Then:
		pipedOut := piped.String()
		if strings.Contains(pipedOut, "\x1b[") {
			t.Errorf("piped output emitted ANSI escapes")
		}
		if !strings.Contains(pipedOut, "  ### Why\n") || !strings.Contains(pipedOut, "  - First bullet item that wraps onto a hanging continuation line\n") {
			t.Errorf("piped output did not emit verbatim description:\n%s", pipedOut)
		}
		if !strings.Contains(pipedOut, "    Comment with *emphasis* and a long sentence that wraps cleanly inside 60 columns.\n") {
			t.Errorf("piped output did not emit verbatim comment body:\n%s", pipedOut)
		}
		if !strings.Contains(forced.String(), "\x1b[1mbold\x1b[0m") {
			t.Errorf("CLICOLOR_FORCE=1 should force GFM TTY rendering:\n%q", forced.String())
		}
	})

	t.Run("comment show wraps GFM on TTY and emits verbatim when piped", func(t *testing.T) {
		t.Parallel()
		// Given:
		rec := domain.CommentRecord{
			TicketID: "AUTH-4c5d6",
			Comment: domain.Comment{
				ID:        "AUTH-4c5d6-c7k2m9p",
				Author:    "bob",
				CreatedAt: now,
				Body:      "Closing with **GFM** and `<ticket_id>` and a long line that should wrap cleanly on a 50-column TTY.",
			},
		}

		// When:
		var tty, piped bytes.Buffer
		if err := RenderCommentShow(&tty, Config{StdoutIsTTY: true, TermWidth: 50}, rec); err != nil {
			t.Fatalf("RenderCommentShow TTY: %v", err)
		}
		if err := RenderCommentShow(&piped, Config{StdoutIsTTY: false, TermWidth: 50}, rec); err != nil {
			t.Fatalf("RenderCommentShow piped: %v", err)
		}

		// Then:
		if !strings.Contains(tty.String(), "\x1b[1mGFM\x1b[0m") {
			t.Errorf("expected bold GFM in TTY comment show:\n%q", tty.String())
		}
		if !strings.Contains(stripANSI(tty.String()), "<ticket_id>") {
			t.Errorf("expected literal <ticket_id> in TTY comment show:\n%s", tty.String())
		}
		if !strings.Contains(piped.String(), "  "+rec.Comment.Body+"\n") {
			t.Errorf("piped comment show should be verbatim:\n%s", piped.String())
		}
	})

	t.Run("ticket show and comment show separate GFM blocks on TTY and remain verbatim when piped", func(t *testing.T) {
		t.Parallel()
		// Given:
		multiTicket := domain.Ticket{
			ID:                 "AUTH-9z8y7",
			Title:              "Multi-block GFM prose",
			Description:        "### Why\n\nFirst paragraph.\n\n- Bullet 1\n- Bullet 2\n\n> Quoted note",
			AcceptanceCriteria: "Criteria intro.\n\n- [x] Done\n- [ ] Pending",
			Priority:           domain.PriorityP2,
			State:              domain.StateOpen,
			Author:             "alice",
			CreatedAt:          now,
			Ready:              true,
			Comments: []domain.Comment{
				{
					ID:        "AUTH-9z8y7-c1a2b3c",
					Author:    "bob",
					CreatedAt: now,
					Body:      "### Review\n\nComment paragraph.\n\n> Quoted feedback",
				},
			},
		}
		commentRec := domain.CommentRecord{
			TicketID: multiTicket.ID,
			Comment:  multiTicket.Comments[0],
		}

		// When:
		var ttyTicket, pipedTicket, ttyComment, pipedComment bytes.Buffer
		if err := RenderTicketShow(&ttyTicket, Config{StdoutIsTTY: true, TermWidth: 80, NoColor: "1", Now: func() time.Time { return now }}, multiTicket, true); err != nil {
			t.Fatalf("RenderTicketShow TTY: %v", err)
		}
		if err := RenderTicketShow(&pipedTicket, Config{StdoutIsTTY: false, TermWidth: 80, Now: func() time.Time { return now }}, multiTicket, true); err != nil {
			t.Fatalf("RenderTicketShow piped: %v", err)
		}
		if err := RenderCommentShow(&ttyComment, Config{StdoutIsTTY: true, TermWidth: 80, NoColor: "1"}, commentRec); err != nil {
			t.Fatalf("RenderCommentShow TTY: %v", err)
		}
		if err := RenderCommentShow(&pipedComment, Config{StdoutIsTTY: false, TermWidth: 80}, commentRec); err != nil {
			t.Fatalf("RenderCommentShow piped: %v", err)
		}

		// Then:
		ttyTicketOut := ttyTicket.String()
		for _, want := range []string{
			"  Why\n\n  First paragraph.\n\n  • Bullet 1\n  • Bullet 2\n\n  │ Quoted note\n",
			"  Criteria intro.\n\n  [x] Done\n  [ ] Pending\n",
			"    Review\n\n    Comment paragraph.\n\n    │ Quoted feedback\n",
		} {
			if !strings.Contains(ttyTicketOut, want) {
				t.Errorf("TTY ticket show missing expected block separation %q in:\n%s", want, ttyTicketOut)
			}
		}
		if strings.Contains(ttyTicketOut, "\n\n\n") {
			t.Errorf("TTY ticket show emitted duplicate blank lines:\n%s", ttyTicketOut)
		}

		ttyCommentOut := ttyComment.String()
		if !strings.Contains(ttyCommentOut, "  Review\n\n  Comment paragraph.\n\n  │ Quoted feedback\n") {
			t.Errorf("TTY comment show missing expected block separation:\n%s", ttyCommentOut)
		}

		pipedTicketOut := pipedTicket.String()
		if !strings.Contains(pipedTicketOut, "  ### Why\n  \n  First paragraph.\n") {
			t.Errorf("piped ticket show altered verbatim description:\n%s", pipedTicketOut)
		}
		if !strings.Contains(pipedComment.String(), "  ### Review\n  \n  Comment paragraph.\n") {
			t.Errorf("piped comment show altered verbatim body:\n%s", pipedComment.String())
		}

		// Verify RenderCommentSearch also separates GFM blocks on TTY and emits TSV when piped.
		var ttySearch, pipedSearch bytes.Buffer
		searchResults := []domain.CommentSearchResult{
			{TicketID: multiTicket.ID, Comment: multiTicket.Comments[0]},
		}
		if err := RenderCommentSearch(&ttySearch, Config{StdoutIsTTY: true, TermWidth: 80, NoColor: "1"}, searchResults); err != nil {
			t.Fatalf("RenderCommentSearch TTY: %v", err)
		}
		if err := RenderCommentSearch(&pipedSearch, Config{StdoutIsTTY: false, TermWidth: 80}, searchResults); err != nil {
			t.Fatalf("RenderCommentSearch piped: %v", err)
		}
		if !strings.Contains(ttySearch.String(), "  Review\n\n  Comment paragraph.\n\n  │ Quoted feedback\n") {
			t.Errorf("TTY comment search missing expected block separation:\n%s", ttySearch.String())
		}
		if !strings.Contains(pipedSearch.String(), "\t### Review\\n\\nComment paragraph.\\n\\n> Quoted feedback\n") &&
			!strings.Contains(pipedSearch.String(), "### Review") {
			t.Errorf("piped comment search missing verbatim body:\n%s", pipedSearch.String())
		}
	})
}

func TestRenderViews_GFMTableAndInlineFixes_TTYvsPiped(t *testing.T) {
	t.Parallel()

	// Given:
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	prose := strings.Join([]string{
		"| Col | Details |",
		"| --- | --- |",
		"| `code_cell` | **bold** ~~old text~~ [link text](https://example.com) |",
		"",
		"Multi-word ~~strike two three~~ and [link two three](https://example.com/2) plus `foo",
		"bar`.",
	}, "\n")
	ticket := domain.Ticket{
		ID:          "NP-1a2b3",
		Title:       "GFM rendering verification",
		Priority:    domain.PriorityP2,
		State:       domain.StateOpen,
		Author:      "alice",
		CreatedAt:   now,
		Description: prose,
		Ready:       true,
	}

	// When:
	var colorTTY, noColorTTY, dumbTTY, piped bytes.Buffer
	if err := RenderTicketShow(&colorTTY, Config{StdoutIsTTY: true, TermWidth: 100, Now: func() time.Time { return now }}, ticket, false); err != nil {
		t.Fatalf("colorTTY: %v", err)
	}
	if err := RenderTicketShow(&noColorTTY, Config{StdoutIsTTY: true, NoColor: "1", TermWidth: 100, Now: func() time.Time { return now }}, ticket, false); err != nil {
		t.Fatalf("noColorTTY: %v", err)
	}
	if err := RenderTicketShow(&dumbTTY, Config{StdoutIsTTY: true, Term: "dumb", TermWidth: 100, Now: func() time.Time { return now }}, ticket, false); err != nil {
		t.Fatalf("dumbTTY: %v", err)
	}
	if err := RenderTicketShow(&piped, Config{StdoutIsTTY: false, TermWidth: 100, Now: func() time.Time { return now }}, ticket, false); err != nil {
		t.Fatalf("piped: %v", err)
	}

	// Then:
	colorOut := colorTTY.String()
	for _, want := range []string{
		"\x1b[1mCol\x1b[0m",
		"\x1b[38;5;80mcode_cell\x1b[0m",
		"\x1b[1mbold\x1b[0m",
		"\x1b[9mold text\x1b[0m",
		"\x1b[4mlink text\x1b[0m",
		"\x1b[9mstrike two three\x1b[0m",
		"\x1b[4mlink two three\x1b[0m",
		"\x1b[38;5;80mfoo bar\x1b[0m",
	} {
		if !strings.Contains(colorOut, want) {
			t.Errorf("colorTTY missing %q in:\n%q", want, colorOut)
		}
	}

	for _, tc := range []struct {
		name string
		out  string
	}{
		{name: "NO_COLOR", out: noColorTTY.String()},
		{name: "TERM=dumb", out: dumbTTY.String()},
	} {
		if strings.Contains(tc.out, "\x1b[") {
			t.Errorf("%s emitted ANSI escapes:\n%q", tc.name, tc.out)
		}
		if !strings.Contains(tc.out, "`code_cell`") {
			t.Errorf("%s dropped backticks in table cell:\n%s", tc.name, tc.out)
		}
		if !strings.Contains(tc.out, "`foo bar`") {
			t.Errorf("%s did not preserve space in multiline code span:\n%s", tc.name, tc.out)
		}
	}

	pipedOut := piped.String()
	if strings.Contains(pipedOut, "\x1b[") {
		t.Errorf("piped output emitted ANSI escapes:\n%q", pipedOut)
	}
	if !strings.Contains(pipedOut, "  | `code_cell` | **bold**") || !strings.Contains(pipedOut, "plus `foo\n  bar`.") {
		t.Errorf("piped output did not preserve verbatim prose:\n%s", pipedOut)
	}
}

func TestRenderHistory_GFMProseAndOnelineNormalization(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	t.Run("TTY color renders wrapped GFM for create, single-line and multi-line field updates, and comments", func(t *testing.T) {
		t.Parallel()
		// Given:
		entries := []domain.HistoryEntry{
			{
				OpID:     "op_01",
				Author:   "alice",
				WallTime: now,
				OpType:   domain.OpTicketCreate,
				Payload: domain.TicketCreatePayload{
					Title:              "Initial **raw** title",
					Description:        "### Context\n\nParagraph with **bold** and `code_val` that wraps cleanly at word boundaries inside sixty columns.\n\n- Bullet item that also wraps onto a hanging continuation line\n\n---",
					AcceptanceCriteria: "- [x] Done item\n- [ ] Pending item",
					Priority:           domain.PriorityP1,
					State:              domain.StateOpen,
				},
			},
			{
				OpID:     "op_02",
				Author:   "alice",
				WallTime: now.Add(time.Minute),
				OpType:   domain.OpFieldUpdate,
				Payload: domain.FieldUpdatePayload{
					Field:       domain.FieldTitle,
					StringValue: new("Plain **raw** title"),
				},
			},
			{
				OpID:     "op_03",
				Author:   "alice",
				WallTime: now.Add(2 * time.Minute),
				OpType:   domain.OpFieldUpdate,
				Payload: domain.FieldUpdatePayload{
					Field:       domain.FieldDescription,
					StringValue: new("Single-line **updated** description with `inline_tok` that wraps cleanly at sixty columns."),
				},
			},
			{
				OpID:     "op_04",
				Author:   "bob",
				WallTime: now.Add(3 * time.Minute),
				OpType:   domain.OpFieldUpdate,
				Payload: domain.FieldUpdatePayload{
					Field:       domain.FieldAcceptanceCriteria,
					StringValue: new("First criteria paragraph.\n\nSecond criteria paragraph."),
				},
			},
			{
				OpID:     "op_05",
				Author:   "bob",
				WallTime: now.Add(4 * time.Minute),
				OpType:   domain.OpFieldUpdate,
				Payload: domain.FieldUpdatePayload{
					Field:       domain.FieldDescription,
					StringValue: new(""),
				},
			},
			{
				OpID:     "op_06",
				Author:   "bob",
				WallTime: now.Add(5 * time.Minute),
				OpType:   domain.OpFieldUpdate,
				Payload: domain.FieldUpdatePayload{
					Field:       domain.FieldParent,
					ParentValue: nil,
				},
			},
			{
				OpID:     "op_07",
				Author:   "carol",
				WallTime: now.Add(6 * time.Minute),
				OpType:   domain.OpCommentAdd,
				Payload: domain.CommentAddPayload{
					CommentID: "AUTH-4c5d6-c1a2b3c",
					Body:      "Closing with *emphasis*, `<ticket_id>`, and [docs](https://example.com) that wraps cleanly.\n\nSecond paragraph.",
				},
			},
		}

		// When:
		var buf bytes.Buffer
		err := RenderHistory(&buf, Config{StdoutIsTTY: true, TermWidth: 60}, "AUTH-4c5d6", entries, false)
		if err != nil {
			t.Fatalf("RenderHistory TTY: %v", err)
		}

		// Then:
		out := buf.String()
		plain := stripANSI(out)
		for _, wantANSI := range []string{
			"\x1b[1mContext\x1b[0m",
			"\x1b[1mbold\x1b[0m",
			"\x1b[38;5;80mcode_val\x1b[0m",
			"\x1b[1mupdated\x1b[0m",
			"\x1b[38;5;80minline_tok\x1b[0m",
			"\x1b[3memphasis\x1b[0m",
			"\x1b[38;5;80m<ticket_id>\x1b[0m",
			"\x1b[4mdocs\x1b[0m",
		} {
			if !strings.Contains(out, wantANSI) {
				t.Errorf("missing ANSI GFM %q in:\n%q", wantANSI, out)
			}
		}
		for _, wantPlain := range []string{
			"│ title:    Initial **raw** title\n",
			"│ title: Plain **raw** title\n",
			"│ description:\n│   Single-line updated description",
			"│ acceptance_criteria:\n│   First criteria paragraph.\n│\n│   Second criteria paragraph.\n",
			"│ description: <cleared>\n",
			"│ parent: <cleared>\n",
			"│   [x] Done item\n│   [ ] Pending item\n",
			"│   • Bullet item",
			"│ Closing with emphasis, <ticket_id>, and docs\n│ (https://example.com) that wraps cleanly.\n",
			"│\n│ Second paragraph.\n",
		} {
			if !strings.Contains(plain, wantPlain) {
				t.Errorf("missing plain snippet %q in:\n%s", wantPlain, plain)
			}
		}
		// Blank rail lines inside GFM blocks must not carry trailing spaces.
		if strings.Contains(plain, "│ \n") || strings.Contains(plain, "│   \n") {
			t.Errorf("found trailing whitespace on blank rail line:\n%q", plain)
		}
		// Every prose line must stay within TermWidth=60 (excluding header lines).
		for line := range strings.Lines(plain) {
			trimmed := strings.TrimRight(line, "\n")
			if strings.HasPrefix(trimmed, "│ ") && DisplayWidth(trimmed) > 60 {
				t.Errorf("rail line exceeded width 60 (%d cols): %q", DisplayWidth(trimmed), trimmed)
			}
		}
	})

	t.Run("TTY color preserves visible width across ANSI-styled rail prefix and caps at 96 columns", func(t *testing.T) {
		t.Parallel()
		// Given:
		entries := []domain.HistoryEntry{
			{
				OpID:     "op_01",
				Author:   "alice",
				WallTime: now,
				OpType:   domain.OpCommentAdd,
				Payload: domain.CommentAddPayload{
					CommentID: "AUTH-4c5d6-c1a2b3c",
					Body:      "Alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november oscar papa quebec romeo sierra tango.\n\n---",
				},
			},
		}

		// When:
		var colorNarrow, noColorNarrow, colorWide bytes.Buffer
		if err := RenderHistory(&colorNarrow, Config{StdoutIsTTY: true, TermWidth: 50}, "AUTH-4c5d6", entries, false); err != nil {
			t.Fatalf("colorNarrow: %v", err)
		}
		if err := RenderHistory(&noColorNarrow, Config{StdoutIsTTY: true, NoColor: "1", TermWidth: 50}, "AUTH-4c5d6", entries, false); err != nil {
			t.Fatalf("noColorNarrow: %v", err)
		}
		if err := RenderHistory(&colorWide, Config{StdoutIsTTY: true, TermWidth: 140}, "AUTH-4c5d6", entries, false); err != nil {
			t.Fatalf("colorWide: %v", err)
		}

		// Then:
		if diff := cmp.Diff(noColorNarrow.String(), stripANSI(colorNarrow.String())); diff != "" {
			t.Errorf("ANSI rail narrowed wrap/rule vs NO_COLOR (-noColor +strippedColor):\n%s", diff)
		}
		for line := range strings.Lines(stripANSI(colorWide.String())) {
			trimmed := strings.TrimRight(line, "\n")
			if strings.HasPrefix(trimmed, "│ ") && DisplayWidth(trimmed) > maxProseWidth {
				t.Errorf("wide rail line exceeded maxProseWidth (%d > %d): %q", DisplayWidth(trimmed), maxProseWidth, trimmed)
			}
		}
	})

	t.Run("NO_COLOR, TERM=dumb, and 16-color degrade cleanly without trailing spaces on blank rail lines", func(t *testing.T) {
		t.Parallel()
		// Given:
		entries := []domain.HistoryEntry{
			{
				OpID:     "op_01",
				Author:   "alice",
				WallTime: now,
				OpType:   domain.OpCommentAdd,
				Payload: domain.CommentAddPayload{
					CommentID: "AUTH-4c5d6-c1a2b3c",
					Body:      "Paragraph one with **bold** and `code_tok`.\n\n- Bullet item",
				},
			},
		}

		// When:
		var noColor, dumb, term16 bytes.Buffer
		if err := RenderHistory(&noColor, Config{StdoutIsTTY: true, NoColor: "1", TermWidth: 80}, "AUTH-4c5d6", entries, false); err != nil {
			t.Fatalf("NO_COLOR: %v", err)
		}
		if err := RenderHistory(&dumb, Config{StdoutIsTTY: true, Term: "dumb", TermWidth: 80}, "AUTH-4c5d6", entries, false); err != nil {
			t.Fatalf("TERM=dumb: %v", err)
		}
		if err := RenderHistory(&term16, Config{StdoutIsTTY: true, Term: "xterm", TermWidth: 80}, "AUTH-4c5d6", entries, false); err != nil {
			t.Fatalf("TERM=xterm: %v", err)
		}

		// Then:
		for _, tc := range []struct {
			name string
			out  string
		}{
			{name: "NO_COLOR", out: noColor.String()},
			{name: "TERM=dumb", out: dumb.String()},
		} {
			if strings.Contains(tc.out, "\x1b[") {
				t.Errorf("%s emitted ANSI escapes:\n%q", tc.name, tc.out)
			}
			if !strings.Contains(tc.out, "`code_tok`") || !strings.Contains(tc.out, "│ • Bullet item\n") {
				t.Errorf("%s did not render degraded GFM:\n%s", tc.name, tc.out)
			}
			if !strings.Contains(tc.out, "│\n") || strings.Contains(tc.out, "│ \n") {
				t.Errorf("%s blank rail line formatting wrong:\n%q", tc.name, tc.out)
			}
		}

		term16Out := term16.String()
		if !strings.Contains(term16Out, "\x1b[1mbold\x1b[0m") || !strings.Contains(term16Out, "\x1b[36mcode_tok\x1b[0m") {
			t.Errorf("TERM=xterm missing 16-color GFM escapes:\n%q", term16Out)
		}
		if !strings.Contains(term16Out, "\x1b[2m│\x1b[0m\n") {
			t.Errorf("TERM=xterm blank rail line had trailing whitespace or wrong dim escape:\n%q", term16Out)
		}
	})

	t.Run("piped emits verbatim prose and CLICOLOR_FORCE forces TTY GFM", func(t *testing.T) {
		t.Parallel()
		// Given:
		entries := []domain.HistoryEntry{
			{
				OpID:     "op_01",
				Author:   "alice",
				WallTime: now,
				OpType:   domain.OpTicketCreate,
				Payload: domain.TicketCreatePayload{
					Title:              "Piped test",
					Description:        "### Why\n\nLong single paragraph with **bold** and `code` that would wrap on a 40-column TTY if rendered.",
					AcceptanceCriteria: "- [ ] Item one",
					Priority:           domain.PriorityP2,
					State:              domain.StateOpen,
				},
			},
			{
				OpID:     "op_02",
				Author:   "alice",
				WallTime: now.Add(time.Minute),
				OpType:   domain.OpFieldUpdate,
				Payload: domain.FieldUpdatePayload{
					Field:       domain.FieldDescription,
					StringValue: new("Single-line **raw** update"),
				},
			},
			{
				OpID:     "op_03",
				Author:   "bob",
				WallTime: now.Add(2 * time.Minute),
				OpType:   domain.OpCommentAdd,
				Payload: domain.CommentAddPayload{
					CommentID: "AUTH-4c5d6-c1a2b3c",
					Body:      "Verbatim **comment** with `raw`",
				},
			},
		}

		// When:
		var piped, forced bytes.Buffer
		if err := RenderHistory(&piped, Config{StdoutIsTTY: false, TermWidth: 40}, "AUTH-4c5d6", entries, false); err != nil {
			t.Fatalf("piped: %v", err)
		}
		if err := RenderHistory(&forced, Config{StdoutIsTTY: false, ColorForce: "1", TermWidth: 40}, "AUTH-4c5d6", entries, false); err != nil {
			t.Fatalf("forced: %v", err)
		}

		// Then:
		pipedOut := piped.String()
		if strings.Contains(pipedOut, "\x1b[") {
			t.Errorf("piped output emitted ANSI escapes:\n%q", pipedOut)
		}
		for _, want := range []string{
			"│   ### Why\n",
			"│   Long single paragraph with **bold** and `code` that would wrap on a 40-column TTY if rendered.\n",
			"│   - [ ] Item one\n",
			"│   Single-line **raw** update\n",
			"│ Verbatim **comment** with `raw`\n",
		} {
			if !strings.Contains(pipedOut, want) {
				t.Errorf("piped output missing verbatim %q:\n%s", want, pipedOut)
			}
		}
		if !strings.Contains(forced.String(), "\x1b[1mbold\x1b[0m") {
			t.Errorf("CLICOLOR_FORCE=1 should force GFM TTY rendering:\n%q", forced.String())
		}
	})

	t.Run("oneline normalizes CRLF and CR line endings to spaces and shows cleared prose", func(t *testing.T) {
		t.Parallel()
		// Given:
		entries := []domain.HistoryEntry{
			{
				OpID:     "op_01",
				Author:   "alice",
				WallTime: now,
				OpType:   domain.OpFieldUpdate,
				Payload: domain.FieldUpdatePayload{
					Field:       domain.FieldDescription,
					StringValue: new("First\r\nSecond\rThird\nFourth"),
				},
			},
			{
				OpID:     "op_02",
				Author:   "alice",
				WallTime: now.Add(time.Minute),
				OpType:   domain.OpFieldUpdate,
				Payload: domain.FieldUpdatePayload{
					Field:       domain.FieldAcceptanceCriteria,
					StringValue: new(""),
				},
			},
			{
				OpID:     "op_03",
				Author:   "bob",
				WallTime: now.Add(2 * time.Minute),
				OpType:   domain.OpCommentAdd,
				Payload: domain.CommentAddPayload{
					CommentID: "AUTH-4c5d6-c1a2b3c",
					Body:      "Closed:\r\nReason\rDetail\nEnd",
				},
			},
		}

		// When:
		var buf bytes.Buffer
		err := RenderHistory(&buf, Config{StdoutIsTTY: true, NoColor: "1"}, "AUTH-4c5d6", entries, true)
		if err != nil {
			t.Fatalf("RenderHistory oneline: %v", err)
		}

		// Then:
		out := buf.String()
		if strings.Contains(out, "\r") {
			t.Errorf("oneline output contains raw carriage return:\n%q", out)
		}
		if strings.Count(strings.TrimSpace(out), "\n") != 2 {
			t.Errorf("expected 3 single-line entries in oneline mode:\n%s", out)
		}
		for _, want := range []string{
			"description=First Second Third Fourth",
			"acceptance_criteria=<cleared>",
			"AUTH-4c5d6-c1a2b3c Closed: Reason Detail End",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("oneline output missing %q:\n%s", want, out)
			}
		}
	})
}
