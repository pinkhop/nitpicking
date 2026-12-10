package render

import (
	"fmt"
	"io"
	"strings"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// RenderSearchTickets writes `query search` results.
func RenderSearchTickets(w io.Writer, cfg Config, tickets []domain.Ticket, trunc bool) error {
	return RenderTicketList(w, cfg, tickets, trunc, "No tickets matched the search query.", "")
}

// RenderCommentShow writes `comment show` detail view.
func RenderCommentShow(w io.Writer, cfg Config, rec domain.CommentRecord) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(pal.Cyan(rec.TicketID))
	b.WriteString("  ")
	b.WriteString(fmt.Sprintf("%s · %s · %s\n", rec.Comment.Author, FormatUTC(rec.Comment.CreatedAt), pal.Cyan(rec.Comment.ID)))
	b.WriteString(HorizontalRule("", res.Width))
	b.WriteByte('\n')
	writeProseBlock(&b, res.Mode, rec.Comment.Body, "  ", res.Width, pal)
	_, err := io.WriteString(w, b.String())
	return err
}

// RenderCommentSearch writes `comment search` results.
func RenderCommentSearch(w io.Writer, cfg Config, results []domain.CommentSearchResult) error {
	res := cfg.Resolve()
	if res.Mode == ModePiped {
		for _, r := range results {
			if err := WriteTSVRow(
				w,
				r.TicketID,
				r.Comment.ID,
				r.Comment.Author,
				FormatUTCMillis(r.Comment.CreatedAt),
				r.Comment.Body,
			); err != nil {
				return err
			}
		}
		return nil
	}

	if len(results) == 0 {
		_, err := io.WriteString(w, "No comments matched the search query.\n")
		return err
	}

	pal := NewPalette(res.Color)
	var b strings.Builder
	for i, r := range results {
		b.WriteString(pal.Cyan(r.TicketID))
		b.WriteString("  ")
		b.WriteString(pal.Cyan(r.Comment.ID))
		b.WriteString(fmt.Sprintf("  %s · %s\n", r.Comment.Author, FormatUTC(r.Comment.CreatedAt)))
		writeProseBlock(&b, res.Mode, r.Comment.Body, "  ", res.Width, pal)
		if i < len(results)-1 {
			b.WriteByte('\n')
		}
	}

	b.WriteByte('\n')
	b.WriteString(pal.Dim(fmt.Sprintf("%d matching comments\n", len(results))))
	_, err := io.WriteString(w, b.String())
	return err
}
