package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestOrderByFooter_TerminalOf80Columns_ListsEveryCriterionWithinWidth(t *testing.T) {
	t.Parallel()

	const width = 80
	claimAuthor := "bob"
	claimedAtMS := time.Date(2026, 12, 15, 11, 30, 0, 0, time.UTC).UnixMilli()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	tickets := []*core.TicketView{{
		TicketID: "APP-111111", Title: "Rotate keys", Priority: crdt.PriorityP1, State: crdt.StateOpen,
		Claimed: true, ClaimAuthor: &claimAuthor, ClaimedAtMS: &claimedAtMS, DirectBlockerIDs: []string{"APP-222222"},
	}}

	views := []struct {
		name    string
		render  func(orderBy []string, cfg DisplayConfig, theme Theme) string
		summary string
	}{
		{
			name: "ready",
			render: func(orderBy []string, cfg DisplayConfig, theme Theme) string {
				return RenderReady(tickets, orderBy, true, cfg, theme)
			},
			summary: "1 ready ticket(s)\n",
		},
		{
			name: "query list and query closable",
			render: func(orderBy []string, cfg DisplayConfig, theme Theme) string {
				return RenderQueryList(tickets, orderBy, true, "", cfg, theme)
			},
			summary: "1 ticket(s)  ·  R: ✓ ready, C: ● claimed, D: + has descendants\n",
		},
		{
			name: "claim list",
			render: func(orderBy []string, cfg DisplayConfig, theme Theme) string {
				return RenderClaimList(tickets, orderBy, now, cfg, theme)
			},
			summary: "1 active local claim(s)  ·  claim tokens redacted\n",
		},
		{
			name: "query blocked",
			render: func(orderBy []string, cfg DisplayConfig, theme Theme) string {
				return RenderQueryBlocked(tickets, orderBy, true, cfg, theme)
			},
			summary: "1 blocked ticket(s)  ·  ● claimed\n",
		},
	}
	// The 11 fields with their longest direction, as typed on the command line.
	allFields := []string{
		"author:desc", "child_count:desc", "claim_author:desc", "claimed:desc", "claimed_at:desc", "created_at:desc",
		"priority:desc", "ready:desc", "state:desc", "ticket_id:desc", "title:desc",
	}
	if len(allFields) != len(core.ValidSortFields()) {
		t.Fatalf("test covers %d sort fields, want all %d", len(allFields), len(core.ValidSortFields()))
	}
	orders := []struct {
		name    string
		orderBy []string
		want    string
	}{
		{name: "no criteria", orderBy: nil, want: ""},
		{name: "one criterion", orderBy: []string{"priority:asc"}, want: "ordered by priority:asc, ticket_id\n"},
		{
			name:    "all 11 fields",
			orderBy: allFields,
			want: "ordered by author:desc, child_count:desc, claim_author:desc, claimed:desc,\n" +
				"           claimed_at:desc, created_at:desc, priority:desc, ready:desc,\n" +
				"           state:desc, ticket_id:desc, title:desc, ticket_id\n",
		},
	}

	for _, view := range views {
		for _, order := range orders {
			for _, color := range []bool{false, true} {
				name := view.name + "/" + order.name + "/plain"
				if color {
					name = view.name + "/" + order.name + "/color"
				}
				t.Run(name, func(t *testing.T) {
					t.Parallel()

					// Given
					cfg := DisplayConfig{IsTTY: true, Color: color, Width: width}

					// When
					output := view.render(order.orderBy, cfg, NewTheme(color))

					// Then
					_, footer, _ := strings.Cut(ansi.Strip(output), "\n\n")
					beforeHints, _, _ := strings.Cut(footer, "Hint:")
					if want := view.summary + order.want; beforeHints != want {
						t.Errorf("got footer:\n%s\nwant:\n%s", beforeHints, want)
					}
					for line := range strings.Lines(footer) {
						if columns := displayWidth(strings.TrimSuffix(line, "\n")); columns > width {
							t.Errorf("footer line takes %d columns, want at most %d: %q", columns, width, line)
						}
					}
				})
			}
		}
	}
}
