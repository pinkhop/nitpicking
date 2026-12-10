package render

import (
	"fmt"
	"io"
	"strings"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// RenderHistory writes Pattern 5 (`jj log`-style timeline rail) for `ticket history`.
func RenderHistory(w io.Writer, cfg Config, ticketID string, entries []domain.HistoryEntry, oneline bool) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	if len(entries) == 0 {
		_, err := io.WriteString(w, fmt.Sprintf("No history entries for %s.\n", ticketID))
		return err
	}

	var b strings.Builder
	for i, e := range entries {
		glyph, colorFn := historyGlyph(pal, e.OpType)
		if oneline {
			b.WriteString(colorFn(glyph))
			b.WriteByte(' ')
			b.WriteString(PadRight(string(e.OpType), 13))
			b.WriteString("  ")
			b.WriteString(FormatUTC(e.WallTime))
			b.WriteString("  ")
			b.WriteString(pal.Dim(e.OpID))
			b.WriteString("  ")
			b.WriteString(e.Author)
			b.WriteString("  ")
			b.WriteString(oneLinePayloadSummary(e))
			b.WriteByte('\n')
			continue
		}

		b.WriteString(colorFn(glyph))
		b.WriteByte(' ')
		b.WriteString(pal.Bold(PadRight(string(e.OpType), 13)))
		b.WriteString("  ")
		b.WriteString(FormatUTC(e.WallTime))
		b.WriteString("  ")
		b.WriteString(pal.Dim(e.OpID))
		b.WriteString("  ")
		b.WriteString(e.Author)
		b.WriteByte('\n')

		writeHistoryPayload(&b, res, pal, e)

		if i < len(entries)-1 {
			b.WriteByte('\n')
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
}

func historyGlyph(pal Palette, opType domain.OpType) (string, func(string) string) {
	switch opType {
	case domain.OpTicketCreate:
		return "+", pal.Green
	case domain.OpFieldUpdate:
		return "~", pal.Blue
	case domain.OpStateSet:
		return "→", pal.Orange
	case domain.OpLabelSet, domain.OpLabelRemove:
		return "#", pal.Cyan
	case domain.OpRelAdd, domain.OpRelRemove:
		return "↔", pal.Blue
	case domain.OpCommentAdd:
		return "≡", pal.Dim
	case domain.OpTicketDelete:
		return "×", pal.Red
	default:
		return "·", pal.Dim
	}
}

func writeHistoryPayload(b *strings.Builder, res Resolved, pal Palette, e domain.HistoryEntry) {
	rail := pal.Dim("│") + " "
	switch p := e.Payload.(type) {
	case domain.TicketCreatePayload:
		b.WriteString(rail + fmt.Sprintf("title:    %s\n", p.Title))
		b.WriteString(rail + fmt.Sprintf("priority: %s\n", p.Priority))
		b.WriteString(rail + fmt.Sprintf("state:    %s\n", p.State))
		if p.Parent != nil {
			b.WriteString(rail + fmt.Sprintf("parent:   %s\n", *p.Parent))
		}
		if p.Description != "" {
			b.WriteString(rail + "description:\n")
			writeProseBlock(b, res.Mode, p.Description, rail+"  ", res.Width, pal)
		}
		if p.AcceptanceCriteria != "" {
			b.WriteString(rail + "acceptance_criteria:\n")
			writeProseBlock(b, res.Mode, p.AcceptanceCriteria, rail+"  ", res.Width, pal)
		}
	case domain.FieldUpdatePayload:
		val, cleared := fieldUpdateValue(p)
		if cleared {
			b.WriteString(rail + fmt.Sprintf("%s: <cleared>\n", p.Field))
		} else if isProseField(p.Field) {
			b.WriteString(rail + fmt.Sprintf("%s:\n", p.Field))
			writeProseBlock(b, res.Mode, val, rail+"  ", res.Width, pal)
		} else if strings.Contains(val, "\n") {
			b.WriteString(rail + fmt.Sprintf("%s:\n", p.Field))
			writeIndentedBlock(b, val, rail+"  ")
		} else {
			b.WriteString(rail + fmt.Sprintf("%s: %s\n", p.Field, val))
		}
	case domain.StateSetPayload:
		b.WriteString(rail + fmt.Sprintf("state: %s\n", p.State))
	case domain.LabelSetPayload:
		b.WriteString(rail + fmt.Sprintf("+ %s:%s\n", p.Key, p.Value))
	case domain.LabelRemovePayload:
		b.WriteString(rail + fmt.Sprintf("- %s\n", p.Key))
	case domain.RelAddPayload:
		b.WriteString(rail + fmt.Sprintf("+ %s %s\n", p.RelType, p.TargetID))
	case domain.RelRemovePayload:
		b.WriteString(rail + fmt.Sprintf("- %s %s\n", p.RelType, p.TargetID))
	case domain.CommentAddPayload:
		b.WriteString(rail + fmt.Sprintf("comment_id: %s\n", p.CommentID))
		writeProseBlock(b, res.Mode, p.Body, rail, res.Width, pal)
	}
}

func oneLinePayloadSummary(e domain.HistoryEntry) string {
	switch p := e.Payload.(type) {
	case domain.TicketCreatePayload:
		return fmt.Sprintf("%s (%s, %s)", p.Title, p.Priority, p.State)
	case domain.FieldUpdatePayload:
		val, cleared := fieldUpdateValue(p)
		if cleared {
			return fmt.Sprintf("%s=<cleared>", p.Field)
		}
		short, _ := Truncate(normalizeOneLineText(val), 40)
		return fmt.Sprintf("%s=%s", p.Field, short)
	case domain.StateSetPayload:
		return string(p.State)
	case domain.LabelSetPayload:
		return fmt.Sprintf("+%s:%s", p.Key, p.Value)
	case domain.LabelRemovePayload:
		return fmt.Sprintf("-%s", p.Key)
	case domain.RelAddPayload:
		return fmt.Sprintf("+%s %s", p.RelType, p.TargetID)
	case domain.RelRemovePayload:
		return fmt.Sprintf("-%s %s", p.RelType, p.TargetID)
	case domain.CommentAddPayload:
		val, _ := Truncate(normalizeOneLineText(p.Body), 40)
		return fmt.Sprintf("%s %s", p.CommentID, val)
	default:
		return ""
	}
}

func fieldUpdateValue(p domain.FieldUpdatePayload) (string, bool) {
	switch p.Field {
	case domain.FieldPriority:
		if p.PriorityValue == nil {
			return "", true
		}
		return string(*p.PriorityValue), false
	case domain.FieldParent:
		if p.ParentValue == nil {
			return "", true
		}
		return *p.ParentValue, false
	case domain.FieldTitle:
		if p.StringValue == nil {
			return "", true
		}
		return *p.StringValue, false
	case domain.FieldDescription, domain.FieldAcceptanceCriteria:
		if p.StringValue == nil || *p.StringValue == "" {
			return "", true
		}
		return *p.StringValue, false
	default:
		return "", true
	}
}

func isProseField(f domain.FieldName) bool {
	return f == domain.FieldDescription || f == domain.FieldAcceptanceCriteria
}

func normalizeOneLineText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
