package render

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// ErrorDetail carries structured diagnostic fields for Pattern 8 stderr rendering.
type ErrorDetail struct {
	Category       string
	Detail         string
	ExitCode       int
	ExpectedPrefix string
	ActualPrefix   string
	TicketIDs      []string
	Hint           string
}

// RenderError formats an error block to w (typically stderr) per Pattern 8.
func RenderError(w io.Writer, cfg Config, detail ErrorDetail) error {
	res := cfg.Resolve()
	pal := NewPalette(res.StderrColor)

	var b strings.Builder
	prefix := fmt.Sprintf("error[%s]:", detail.Category)
	b.WriteString(pal.Red(pal.Bold(prefix)))
	b.WriteByte(' ')
	b.WriteString(detail.Detail)
	b.WriteByte('\n')

	if detail.ExpectedPrefix != "" && detail.ActualPrefix != "" {
		b.WriteString("  ")
		b.WriteString(pal.Dim("Expected prefix:"))
		b.WriteByte(' ')
		b.WriteString(detail.ExpectedPrefix)
		b.WriteByte('\n')

		b.WriteString("  ")
		b.WriteString(pal.Dim("Actual prefix:"))
		b.WriteString("   ")
		b.WriteString(detail.ActualPrefix)
		b.WriteByte('\n')
	}

	if len(detail.TicketIDs) > 0 {
		ids := slices.Clone(detail.TicketIDs)
		slices.Sort(ids)
		b.WriteString("  ")
		b.WriteString(pal.Dim("Conflicting tickets:"))
		b.WriteByte(' ')
		b.WriteString(strings.Join(ids, ", "))
		b.WriteByte('\n')
	}

	b.WriteString("  ")
	b.WriteString(pal.Dim("Exit code:"))
	b.WriteByte(' ')
	b.WriteString(fmt.Sprintf("%d", detail.ExitCode))
	b.WriteByte('\n')

	if detail.Hint != "" {
		b.WriteString("  ")
		b.WriteString(pal.Dim("Hint:"))
		b.WriteByte(' ')
		b.WriteString(detail.Hint)
		b.WriteByte('\n')
	}

	_, err := io.WriteString(w, b.String())
	return err
}
