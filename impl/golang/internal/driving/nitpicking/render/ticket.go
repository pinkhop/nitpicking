package render

import (
	"fmt"
	"io"
	"strings"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// RenderTicketShow writes Pattern 2 (Editorial Document View) for `ticket show`,
// never emitting any claim_token.
func RenderTicketShow(w io.Writer, cfg Config, t domain.Ticket, includeComments bool) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(pal.Cyan(pal.Bold(t.ID)))
	b.WriteString("  ")
	b.WriteString(pal.Bold(t.Title))
	b.WriteByte('\n')
	b.WriteString(HorizontalRule("", res.Width))
	b.WriteByte('\n')

	b.WriteString(PadLabel(pal, "State:", 10))
	b.WriteString(pal.State(t.State))
	if pad := 26 - len(string(t.State)); pad > 0 {
		b.WriteString(strings.Repeat(" ", pad))
	}
	b.WriteString(pal.Dim("Priority:"))
	b.WriteByte(' ')
	b.WriteString(pal.Priority(t.Priority))
	b.WriteByte('\n')

	b.WriteString(PadLabel(pal, "Ready:", 10))
	if t.Ready {
		b.WriteString(pal.Green("✓ yes"))
	} else {
		reasons := make([]string, len(t.ReasonsNotReady))
		for i, r := range t.ReasonsNotReady {
			reasons[i] = string(r)
		}
		b.WriteString(pal.Orange("no"))
		if len(reasons) > 0 {
			b.WriteString(" (")
			b.WriteString(strings.Join(reasons, ", "))
			b.WriteByte(')')
		}
	}
	b.WriteByte('\n')

	b.WriteString(PadLabel(pal, "Created:", 10))
	b.WriteString(fmt.Sprintf("by %s · %s (%s)\n", t.Author, FormatUTC(t.CreatedAt), FormatRelativeAge(t.CreatedAt, res.Now)))

	b.WriteString(PadLabel(pal, "Claimed:", 10))
	if t.Claimed {
		at := "-"
		if t.ClaimedAt != nil {
			at = fmt.Sprintf("%s (%s)", FormatUTC(*t.ClaimedAt), FormatRelativeAge(*t.ClaimedAt, res.Now))
		}
		b.WriteString(pal.Orange("● yes"))
		b.WriteString(fmt.Sprintf(" (by %s · %s)\n", t.ClaimAuthor, at))
	} else {
		b.WriteString("no\n")
	}

	if t.Parent != nil {
		b.WriteString(PadLabel(pal, "Parent:", 10))
		b.WriteString(pal.Cyan(*t.Parent))
		b.WriteByte('\n')
	}

	if len(t.Labels) > 0 {
		b.WriteString(PadLabel(pal, "Labels:", 10))
		pairs := make([]string, len(t.Labels))
		for i, lbl := range t.Labels {
			pairs[i] = lbl.Key + ":" + lbl.Value
		}
		b.WriteString(strings.Join(pairs, "  "))
		b.WriteByte('\n')
	}

	if t.Description != "" {
		b.WriteByte('\n')
		b.WriteString(HorizontalRule("Description", res.Width))
		b.WriteByte('\n')
		writeProseBlock(&b, res.Mode, t.Description, "  ", res.Width, pal)
	}

	if t.AcceptanceCriteria != "" {
		b.WriteByte('\n')
		b.WriteString(HorizontalRule("Acceptance Criteria", res.Width))
		b.WriteByte('\n')
		writeProseBlock(&b, res.Mode, t.AcceptanceCriteria, "  ", res.Width, pal)
	}

	b.WriteByte('\n')
	b.WriteString(HorizontalRule("Relationships", res.Width))
	b.WriteByte('\n')
	b.WriteString(fmt.Sprintf("  children:    %d\n", t.ChildCount))
	if len(t.BlockedBy) > 0 {
		b.WriteString("  blocked_by:  ")
		b.WriteString(strings.Join(t.BlockedBy, ", "))
		b.WriteByte('\n')
	}
	if len(t.Blocks) > 0 {
		b.WriteString("  blocks:      ")
		b.WriteString(strings.Join(t.Blocks, ", "))
		b.WriteByte('\n')
	}
	if len(t.RelatedTo) > 0 {
		b.WriteString("  related_to:  ")
		b.WriteString(strings.Join(t.RelatedTo, ", "))
		b.WriteByte('\n')
	}

	b.WriteByte('\n')
	b.WriteString(HorizontalRule(fmt.Sprintf("Comments (%d)", len(t.Comments)), res.Width))
	b.WriteByte('\n')
	for i, c := range t.Comments {
		b.WriteString("  ")
		b.WriteString(pal.Cyan(c.ID))
		b.WriteString("  ")
		b.WriteString(fmt.Sprintf("%s · %s\n", c.Author, FormatUTC(c.CreatedAt)))
		if includeComments {
			writeProseBlock(&b, res.Mode, c.Body, "    ", res.Width, pal)
			if i < len(t.Comments)-1 {
				b.WriteByte('\n')
			}
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
}

// RenderTicketProgress writes descendant progress counts and completion status.
func RenderTicketProgress(w io.Writer, cfg Config, ticketID string, p domain.DescendantProgress) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(pal.Bold("Descendant Progress"))
	b.WriteString("  ")
	b.WriteString(pal.Cyan(ticketID))
	b.WriteString(fmt.Sprintf("  (%d total)\n", p.Total))

	b.WriteString(PadLabel(pal, "open:", 20))
	b.WriteString(fmt.Sprintf("%d\n", p.Open))
	b.WriteString(PadLabel(pal, "deferred:", 20))
	b.WriteString(fmt.Sprintf("%d\n", p.Deferred))
	b.WriteString(PadLabel(pal, "closed:", 20))
	b.WriteString(fmt.Sprintf("%d\n", p.Closed))
	b.WriteString(PadLabel(pal, "descendants_closed:", 20))
	if p.DescendantsClosed {
		b.WriteString(pal.Green("true"))
	} else {
		b.WriteString(pal.Orange("false"))
	}
	b.WriteByte('\n')

	_, err := io.WriteString(w, b.String())
	return err
}

func writeIndentedBlock(b *strings.Builder, text, indent string) {
	for line := range strings.Lines(text) {
		trimmed := strings.TrimRight(line, "\r\n")
		b.WriteString(indent)
		b.WriteString(trimmed)
		b.WriteByte('\n')
	}
}
