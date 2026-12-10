package render

import (
	"fmt"
	"io"
	"strings"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// RenderReady writes `nitpicking ready` output in TTY table or piped TSV mode.
func RenderReady(w io.Writer, cfg Config, tickets []domain.Ticket, trunc bool) error {
	res := cfg.Resolve()
	if res.Mode == ModePiped {
		for _, t := range tickets {
			if err := WriteTSVRow(w, t.ID, string(t.Priority), t.Title); err != nil {
				return err
			}
		}
		return nil
	}

	if len(tickets) == 0 {
		_, err := io.WriteString(w, "No ready tickets matched the supplied filters.\nHint: Run nitpicking query list to see blocked or deferred tickets.\n")
		return err
	}

	pal := NewPalette(res.Color)
	idW := maxIDWidth(tickets, 10)
	// Fixed columns: ID + 2 + PRI(3) + 2 = idW + 7.
	titleBudget := max(res.Width-(idW+7), 12)

	var b strings.Builder
	b.WriteString(pal.Dim(fmt.Sprintf("%s  %-3s  %s", PadRight("ID", idW), "PRI", "TITLE")))
	b.WriteByte('\n')

	anyTrunc := false
	for _, t := range tickets {
		title := t.Title
		if trunc {
			var wasTrunc bool
			title, wasTrunc = Truncate(title, titleBudget)
			if wasTrunc {
				anyTrunc = true
			}
		}
		b.WriteString(pal.Cyan(PadRight(t.ID, idW)))
		b.WriteString("  ")
		b.WriteString(pal.Priority(t.Priority))
		b.WriteString("   ")
		b.WriteString(title)
		b.WriteByte('\n')
	}

	b.WriteByte('\n')
	b.WriteString(pal.Dim(fmt.Sprintf("%d ready tickets", len(tickets))))
	b.WriteByte('\n')
	if anyTrunc {
		b.WriteString(pal.Dim("Hint:") + " Some titles were truncated; pass --no-trunc to show full titles.\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// RenderTicketList writes `query list` or `query closable` output.
func RenderTicketList(w io.Writer, cfg Config, tickets []domain.Ticket, trunc bool, emptyMsg, emptyHint string) error {
	res := cfg.Resolve()
	if res.Mode == ModePiped {
		for _, t := range tickets {
			if err := WriteTSVRow(
				w,
				t.ID,
				string(t.Priority),
				string(t.State),
				fmt.Sprintf("%t", t.Ready),
				fmt.Sprintf("%t", t.Claimed),
				t.Title,
			); err != nil {
				return err
			}
		}
		return nil
	}

	if len(tickets) == 0 {
		var b strings.Builder
		b.WriteString(emptyMsg)
		b.WriteByte('\n')
		if emptyHint != "" {
			b.WriteString("Hint: ")
			b.WriteString(emptyHint)
			b.WriteByte('\n')
		}
		_, err := io.WriteString(w, b.String())
		return err
	}

	pal := NewPalette(res.Color)
	idW := maxIDWidth(tickets, 10)
	// Fixed columns: ID + 2 + PRI(3) + 2 + STATE(8) + 2 + R(1) + 1 + C(1) + 2 = idW + 22.
	titleBudget := max(res.Width-(idW+22), 12)

	var b strings.Builder
	b.WriteString(pal.Dim(fmt.Sprintf("%s  %-3s  %-8s  R C  %s", PadRight("ID", idW), "PRI", "STATE", "TITLE")))
	b.WriteByte('\n')

	anyTrunc := false
	for _, t := range tickets {
		title := t.Title
		if trunc {
			var wasTrunc bool
			title, wasTrunc = Truncate(title, titleBudget)
			if wasTrunc {
				anyTrunc = true
			}
		}
		rGlyph := pal.Dim("-")
		if t.Ready {
			rGlyph = pal.Green("✓")
		}
		cGlyph := pal.Dim("-")
		if t.Claimed {
			cGlyph = pal.Orange("●")
		}
		b.WriteString(pal.Cyan(PadRight(t.ID, idW)))
		b.WriteString("  ")
		b.WriteString(pal.Priority(t.Priority))
		b.WriteString("   ")
		b.WriteString(pal.State(t.State))
		if pad := 8 - len(string(t.State)); pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteString("  ")
		b.WriteString(rGlyph)
		b.WriteByte(' ')
		b.WriteString(cGlyph)
		b.WriteString("  ")
		b.WriteString(title)
		b.WriteByte('\n')
	}

	b.WriteByte('\n')
	b.WriteString(pal.Dim(fmt.Sprintf("%d tickets  ·  R: ✓ ready, C: ● claimed", len(tickets))))
	b.WriteByte('\n')
	if anyTrunc {
		b.WriteString(pal.Dim("Hint:") + " Some titles were truncated; pass --no-trunc to show full titles.\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// RenderClaimList writes `claim list` output (Two-Line Claim Ledger or piped TSV),
// always redacting claim_token values.
func RenderClaimList(w io.Writer, cfg Config, tickets []domain.Ticket) error {
	res := cfg.Resolve()
	if res.Mode == ModePiped {
		for _, t := range tickets {
			claimedAt := ""
			if t.ClaimedAt != nil {
				claimedAt = FormatUTCMillis(*t.ClaimedAt)
			}
			if err := WriteTSVRow(
				w,
				t.ID,
				string(t.Priority),
				string(t.State),
				t.ClaimAuthor,
				claimedAt,
				t.Title,
			); err != nil {
				return err
			}
		}
		return nil
	}

	if len(tickets) == 0 {
		_, err := io.WriteString(w, "No active local claims in this workspace.\n")
		return err
	}

	pal := NewPalette(res.Color)
	idW := maxIDWidth(tickets, 10)

	var b strings.Builder
	for i, t := range tickets {
		b.WriteString(pal.Cyan(PadRight(t.ID, idW)))
		b.WriteString("  ")
		b.WriteString(pal.Priority(t.Priority))
		b.WriteString("   ")
		b.WriteString(pal.State(t.State))
		if pad := 8 - len(string(t.State)); pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteString("  ")
		b.WriteString(t.Title)
		b.WriteByte('\n')

		claimedAt := "-"
		if t.ClaimedAt != nil {
			claimedAt = fmt.Sprintf("%s (%s)", FormatUTC(*t.ClaimedAt), FormatRelativeAge(*t.ClaimedAt, res.Now))
		}
		b.WriteString("  ")
		b.WriteString(pal.Orange("●"))
		b.WriteByte(' ')
		b.WriteString(pal.Dim(fmt.Sprintf("claimed by %s · %s", t.ClaimAuthor, claimedAt)))
		b.WriteByte('\n')
		if i < len(tickets)-1 {
			b.WriteByte('\n')
		}
	}

	b.WriteByte('\n')
	b.WriteString(pal.Dim(fmt.Sprintf("%d active local claims  ·  claim tokens redacted", len(tickets))))
	b.WriteByte('\n')
	b.WriteString(pal.Dim("Hint:") + " To release a stuck claim without its token, run:\n      nitpicking claim break <ticket_id>\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// RenderBlocked writes `query blocked` output (Two-Line Blocker Sub-Row or piped TSV).
func RenderBlocked(w io.Writer, cfg Config, items []domain.BlockedTicket, trunc bool) error {
	res := cfg.Resolve()
	if res.Mode == ModePiped {
		for _, item := range items {
			t := item.Ticket
			if err := WriteTSVRow(
				w,
				t.ID,
				string(t.Priority),
				fmt.Sprintf("%t", t.Claimed),
				strings.Join(item.DirectBlockerIDs, ","),
				strings.Join(item.InheritedBlockerIDs, ","),
				t.Title,
			); err != nil {
				return err
			}
		}
		return nil
	}

	if len(items) == 0 {
		_, err := io.WriteString(w, "No blocked open tickets matched.\n")
		return err
	}

	pal := NewPalette(res.Color)
	idW := 10
	for _, item := range items {
		if w := DisplayWidth(item.Ticket.ID); w > idW {
			idW = w
		}
	}
	titleBudget := max(res.Width-(idW+12), 12)

	var b strings.Builder
	anyTrunc := false
	for i, item := range items {
		t := item.Ticket
		title := t.Title
		if trunc {
			var wasTrunc bool
			title, wasTrunc = Truncate(title, titleBudget)
			if wasTrunc {
				anyTrunc = true
			}
		}
		cGlyph := pal.Dim("-")
		if t.Claimed {
			cGlyph = pal.Orange("●")
		}
		b.WriteString(pal.Cyan(PadRight(t.ID, idW)))
		b.WriteString("  ")
		b.WriteString(pal.Priority(t.Priority))
		b.WriteString("   ")
		b.WriteString(cGlyph)
		b.WriteString("  ")
		b.WriteString(title)
		b.WriteByte('\n')

		if len(item.DirectBlockerIDs) > 0 {
			b.WriteString("  ")
			b.WriteString(pal.Dim("direct:"))
			b.WriteString("    ")
			b.WriteString(strings.Join(item.DirectBlockerIDs, ", "))
			b.WriteByte('\n')
		}
		if len(item.InheritedBlockerIDs) > 0 {
			b.WriteString("  ")
			b.WriteString(pal.Dim("inherited:"))
			b.WriteByte(' ')
			b.WriteString(strings.Join(item.InheritedBlockerIDs, ", "))
			b.WriteByte('\n')
		}
		if i < len(items)-1 {
			b.WriteByte('\n')
		}
	}

	b.WriteByte('\n')
	b.WriteString(pal.Dim(fmt.Sprintf("%d blocked tickets  ·  ● claimed", len(items))))
	b.WriteByte('\n')
	if anyTrunc {
		b.WriteString(pal.Dim("Hint:") + " Some titles were truncated; pass --no-trunc to show full titles.\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func maxIDWidth(tickets []domain.Ticket, minW int) int {
	w := minW
	for _, t := range tickets {
		if dw := DisplayWidth(t.ID); dw > w {
			w = dw
		}
	}
	return w
}
