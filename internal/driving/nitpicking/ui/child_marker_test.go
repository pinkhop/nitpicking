package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestQueryViews_AnyChildCount_ShowSameMarkerForEveryParent(t *testing.T) {
	t.Parallel()

	views := []struct {
		name      string
		render    func(tv *core.TicketView, cfg DisplayConfig) string
		rowInTerm string // The terminal row, with %s for the marker.
		rowPiped  string // The piped row, with %t for the field.
		footer    string
	}{
		{
			name: "query list and query closable",
			render: func(tv *core.TicketView, cfg DisplayConfig) string {
				return RenderQueryList([]*core.TicketView{tv}, nil, true, "", cfg, NewTheme(false))
			},
			rowInTerm: "APP-111111  P1   open      - ● %s  Rotate keys\n",
			rowPiped:  "APP-111111\tP1\topen\tfalse\ttrue\t%t\tRotate keys\n",
			footer:    "1 ticket(s)  ·  R: ✓ ready, C: ● claimed, D: + has descendants\n",
		},
		{
			name: "query search",
			render: func(tv *core.TicketView, cfg DisplayConfig) string {
				return RenderQuerySearch([]core.QuerySearchHit{{Ticket: tv}}, "rotate", false, cfg, NewTheme(false))
			},
			rowInTerm: "APP-111111  P1   open      - ● %s  Rotate keys\n",
			rowPiped:  "APP-111111\tP1\topen\tfalse\ttrue\t%t\tbob\tfalse\tRotate keys\n",
			footer:    "1 matching ticket(s)  ·  R: ✓ ready, C: ● claimed, D: + has descendants\n",
		},
	}
	counts := []struct {
		childCount int
		marker     string
		isParent   bool
	}{
		{0, "-", false},
		{1, "+", true},
		{12, "+", true},
	}
	for _, view := range views {
		for _, count := range counts {
			// Given
			tv := &core.TicketView{
				TicketID: "APP-111111", Title: "Rotate keys", Priority: crdt.PriorityP1, State: crdt.StateOpen,
				Author: "bob", Claimed: true, ChildCount: count.childCount,
			}

			t.Run(fmt.Sprintf("%s/terminal/%d children", view.name, count.childCount), func(t *testing.T) {
				t.Parallel()

				// When
				output := view.render(tv, DisplayConfig{IsTTY: true, Width: 80})

				// Then
				if want := fmt.Sprintf(view.rowInTerm, count.marker); !strings.Contains(output, want) {
					t.Errorf("expected row %q in:\n%s", want, output)
				}
				if !strings.HasSuffix(output, "\n"+view.footer) {
					t.Errorf("expected footer %q in:\n%s", view.footer, output)
				}
			})

			t.Run(fmt.Sprintf("%s/piped/%d children", view.name, count.childCount), func(t *testing.T) {
				t.Parallel()

				// When
				output := view.render(tv, DisplayConfig{Width: 80})

				// Then
				if want := fmt.Sprintf(view.rowPiped, count.isParent); output != want {
					t.Errorf("got  %q\nwant %q", output, want)
				}
			})
		}
	}
}
