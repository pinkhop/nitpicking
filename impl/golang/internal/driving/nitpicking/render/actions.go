package render

import (
	"fmt"
	"io"
	"strings"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// ActionDeltaRow represents one ticket affected by a batch or multi-ticket operation.
type ActionDeltaRow struct {
	TicketID string
	Outcome  string
}

// ActionDeltaOptions configures Pattern 6 Action-Delta Table rendering.
type ActionDeltaOptions struct {
	EmptyMessage string
	Summary      string
	DryRun       bool
	Hint         string
}

// RenderActionDelta writes Pattern 6 (Action-Delta Table) or piped TSV rows.
func RenderActionDelta(w io.Writer, cfg Config, rows []ActionDeltaRow, opts ActionDeltaOptions) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	if len(rows) == 0 {
		msg := opts.EmptyMessage
		if msg == "" {
			msg = "No tickets affected."
		}
		if opts.DryRun {
			msg = "[DRY RUN] " + msg
		}
		_, err := io.WriteString(w, msg+"\n")
		return err
	}

	if res.Mode == ModePiped {
		for _, r := range rows {
			if err := WriteTSVRow(w, r.TicketID, r.Outcome); err != nil {
				return err
			}
		}
		return nil
	}

	idWidth := len("TICKET")
	for _, r := range rows {
		if w := DisplayWidth(r.TicketID); w > idWidth {
			idWidth = w
		}
	}

	var b strings.Builder
	b.WriteString(pal.Dim(fmt.Sprintf("%s  %s", PadRight("TICKET", idWidth), "OUTCOME")))
	b.WriteByte('\n')

	for _, r := range rows {
		b.WriteString(pal.Cyan(r.TicketID))
		if pad := idWidth - DisplayWidth(r.TicketID); pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteString("  ")
		b.WriteString(r.Outcome)
		b.WriteByte('\n')
	}

	if opts.Summary != "" || opts.DryRun {
		b.WriteByte('\n')
		if opts.DryRun {
			b.WriteString(pal.Orange(pal.Bold("[DRY RUN]")))
			if opts.Summary != "" {
				b.WriteByte(' ')
			}
		}
		if opts.Summary != "" {
			b.WriteString(opts.Summary)
		}
		b.WriteByte('\n')
	}
	if opts.Hint != "" {
		b.WriteString(pal.Dim("Hint:"))
		b.WriteByte(' ')
		b.WriteString(opts.Hint)
		b.WriteByte('\n')
	}

	_, err := io.WriteString(w, b.String())
	return err
}

// RenderClaimTokenBlock writes the borderless one-time secret claim_token block
// used exclusively by ticket create --claim, claim acquire, and claim next.
func RenderClaimTokenBlock(w io.Writer, cfg Config, header, ticketID string, atFmt, token string) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(pal.Green(pal.Bold(header)))
	b.WriteByte(' ')
	b.WriteString(pal.Cyan(ticketID))
	b.WriteString("  ·  ")
	b.WriteString(atFmt)
	b.WriteByte('\n')
	if token != "" {
		b.WriteString(pal.Orange("Claim token (shown once — cannot be retrieved later):"))
		b.WriteByte('\n')
		b.WriteString("  ")
		b.WriteString(pal.Bold(token))
		b.WriteByte('\n')
		b.WriteString(pal.Dim("Hint:") + " Pass --claim-token <token> to state close, state defer, state undefer,\n      claim release, or ticket delete. If lost, use nitpicking claim break.\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// RenderTicketCreated writes `ticket create` confirmation (including one-time token if claimed).
func RenderTicketCreated(w io.Writer, cfg Config, resCreate domain.CreateTicketResult) error {
	if resCreate.ClaimToken != "" {
		at := FormatUTC(resCreate.Ticket.CreatedAt)
		if resCreate.Ticket.ClaimedAt != nil {
			at = FormatUTC(*resCreate.Ticket.ClaimedAt)
		}
		return RenderClaimTokenBlock(w, cfg, "Created & Claimed", resCreate.Ticket.ID, at, resCreate.ClaimToken)
	}
	res := cfg.Resolve()
	pal := NewPalette(res.Color)
	_, err := io.WriteString(w, fmt.Sprintf("%s %s  ·  %s  ·  %s\n",
		pal.Green(pal.Bold("Created")),
		pal.Cyan(resCreate.Ticket.ID),
		resCreate.Ticket.Priority,
		FormatUTC(resCreate.Ticket.CreatedAt),
	))
	return err
}

// RenderTicketUpdated writes `ticket update` confirmation.
func RenderTicketUpdated(w io.Writer, cfg Config, ticketID string, details []string) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)
	if len(details) == 0 {
		_, err := io.WriteString(w, fmt.Sprintf("%s %s\n", pal.Green(pal.Bold("Updated")), pal.Cyan(ticketID)))
		return err
	}
	_, err := io.WriteString(w, fmt.Sprintf("%s %s  (%s)\n", pal.Green(pal.Bold("Updated")), pal.Cyan(ticketID), strings.Join(details, ", ")))
	return err
}

// RenderTicketDeleted writes `ticket delete` leaf confirmation or Action-Delta Table.
func RenderTicketDeleted(w io.Writer, cfg Config, resDel domain.DeleteTicketResult) error {
	if resDel.AppliedChildMode == "" {
		res := cfg.Resolve()
		pal := NewPalette(res.Color)
		_, err := io.WriteString(w, fmt.Sprintf("%s %s\n", pal.Red(pal.Bold("Deleted")), pal.Cyan(resDel.TicketID)))
		return err
	}

	var rows []ActionDeltaRow
	for _, id := range resDel.DeletedIDs {
		rows = append(rows, ActionDeltaRow{
			TicketID: id,
			Outcome:  fmt.Sprintf("deleted (children: %s)", resDel.AppliedChildMode),
		})
	}
	for _, id := range resDel.DetachedIDs {
		rows = append(rows, ActionDeltaRow{
			TicketID: id,
			Outcome:  "detached (parent cleared)",
		})
	}
	for _, id := range resDel.DanglingIDs {
		rows = append(rows, ActionDeltaRow{
			TicketID: id,
			Outcome:  "kept (dangling parent)",
		})
	}
	return RenderActionDelta(w, cfg, rows, ActionDeltaOptions{
		Summary: fmt.Sprintf("Deleted %s (children mode: %s)", resDel.TicketID, resDel.AppliedChildMode),
	})
}

// RenderSingleTransition writes single-ticket state transition confirmation.
func RenderSingleTransition(w io.Writer, cfg Config, ticketID string, targetState domain.State, extra string) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)
	msg := fmt.Sprintf("%s  → %s", pal.Cyan(ticketID), pal.State(targetState))
	if extra != "" {
		msg += "  ·  " + extra
	}
	_, err := io.WriteString(w, msg+"\n")
	return err
}

// RenderClaimReleased writes `claim release` confirmation without leaking tokens.
func RenderClaimReleased(w io.Writer, cfg Config, ticketID string) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)
	_, err := io.WriteString(w, fmt.Sprintf("%s %s\n", pal.Green(pal.Bold("Released claim")), pal.Cyan(ticketID)))
	return err
}

// RenderClaimBroken writes `claim break` confirmation without leaking tokens.
func RenderClaimBroken(w io.Writer, cfg Config, ticketID string, br domain.BreakClaimResult) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)
	if !br.Broken {
		_, err := io.WriteString(w, fmt.Sprintf("%s %s  (no active claim)\n", pal.Dim("Unclaimed"), pal.Cyan(ticketID)))
		return err
	}
	at := "-"
	if br.PriorClaimedAt != nil {
		at = FormatUTC(*br.PriorClaimedAt)
	}
	_, err := io.WriteString(w, fmt.Sprintf("%s %s  (prior claim by %s · %s)\n",
		pal.Orange(pal.Bold("Broke claim")), pal.Cyan(ticketID), br.PriorAuthor, at))
	return err
}

// RenderRelMutation writes `rel add` / `rel remove` confirmation.
func RenderRelMutation(w io.Writer, cfg Config, verb, sourceID string, relType domain.RelationshipType, targetID string) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)
	_, err := io.WriteString(w, fmt.Sprintf("%s %s %s %s\n",
		pal.Green(pal.Bold(verb)), pal.Cyan(sourceID), string(relType), pal.Cyan(targetID)))
	return err
}

// RenderLabelMutation writes `label set` / `label remove` confirmation.
func RenderLabelMutation(w io.Writer, cfg Config, verb, ticketID, labelOrKey string) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)
	_, err := io.WriteString(w, fmt.Sprintf("%s %s on %s\n",
		pal.Green(pal.Bold(verb)), labelOrKey, pal.Cyan(ticketID)))
	return err
}

// RenderCommentAdded writes `comment add` confirmation.
func RenderCommentAdded(w io.Writer, cfg Config, cmt domain.Comment) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)
	_, err := io.WriteString(w, fmt.Sprintf("%s %s  ·  %s\n",
		pal.Green(pal.Bold("Added comment")), pal.Cyan(cmt.ID), FormatUTC(cmt.CreatedAt)))
	return err
}
