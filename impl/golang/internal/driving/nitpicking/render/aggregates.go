package render

import (
	"fmt"
	"io"
	"strings"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// RenderTally writes Pattern 4 (proportion bars + overlapping reasons table) for `query tally`.
func RenderTally(w io.Writer, cfg Config, tally domain.Tally) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(pal.Bold(fmt.Sprintf("Workspace Tally (%d tickets)", tally.Total)))
	b.WriteByte('\n')
	b.WriteString(pal.Dim(fmt.Sprintf("%-13s  %6s  %6s  %s", "STATE", "COUNT", "SHARE", "DISTRIBUTION")))
	b.WriteByte('\n')
	b.WriteString(HorizontalRule("", res.Width))
	b.WriteByte('\n')

	writeStateRow(&b, pal, "open", tally.Open, tally.Total, pal.Green,
		fmt.Sprintf("(%d ready, %d not ready)", tally.Ready, max(tally.Open-tally.Ready, 0)))
	writeStateRow(&b, pal, "deferred", tally.Deferred, tally.Total, pal.Orange, "")
	writeStateRow(&b, pal, "closed", tally.Closed, tally.Total, pal.Gray, "")

	b.WriteString(HorizontalRule("", res.Width))
	b.WriteByte('\n')
	totalShare := 0.0
	if tally.Total > 0 {
		totalShare = 100.0
	}
	b.WriteString(fmt.Sprintf("%-13s  %6d  %5.1f%%  ready: %d   claimed (all states): %d\n",
		"Total", tally.Total, totalShare, tally.Ready, tally.Claimed))

	b.WriteByte('\n')
	b.WriteString(HorizontalRule("Reasons Not Ready (counts overlap)", res.Width))
	b.WriteByte('\n')
	b.WriteString(pal.Dim(fmt.Sprintf("  %-22s  %6s  %s", "REASON", "COUNT", fmt.Sprintf("OF OPEN (%d)", tally.Open))))
	b.WriteByte('\n')

	hasReasons := false
	for _, r := range domain.AllReasonsNotReady() {
		cnt := tally.ReasonsNotReady[r]
		if cnt == 0 {
			continue
		}
		hasReasons = true
		label := string(r)
		if r == domain.ReasonClaimed {
			label = "claimed (open only)"
		}
		bar := proportionBar(cnt, max(tally.Open, 1), 10)
		b.WriteString(fmt.Sprintf("  %-22s  %6d  %s\n", label, cnt, bar))
	}
	if !hasReasons {
		b.WriteString("  (none)\n")
	}

	_, err := io.WriteString(w, b.String())
	return err
}

func writeStateRow(b *strings.Builder, _ Palette, name string, count, total int, colorFn func(string) string, note string) {
	share := 0.0
	if total > 0 {
		share = float64(count) * 100 / float64(total)
	}
	bar := colorFn(proportionBar(count, max(total, 1), 10))
	b.WriteString(fmt.Sprintf("%-13s  %6d  %5.1f%%  %s", name, count, share, bar))
	if note != "" {
		b.WriteString("  ")
		b.WriteString(note)
	}
	b.WriteByte('\n')
}

func proportionBar(count, denom, width int) string {
	if denom <= 0 || count <= 0 {
		return "[" + strings.Repeat("─", width) + "]"
	}
	filled := min((count*width+denom/2)/denom, width)
	if count > 0 && filled == 0 {
		filled = 1
	}
	return "[" + strings.Repeat("█", filled) + strings.Repeat("─", width-filled) + "]"
}

// RenderLabelList writes `label list` (`tokei`-style grouped table or piped TSV).
func RenderLabelList(w io.Writer, cfg Config, labels []domain.LabelSummary) error {
	res := cfg.Resolve()
	if res.Mode == ModePiped {
		for _, ls := range labels {
			for _, v := range ls.Values {
				total := v.Open + v.Deferred + v.Closed
				if err := WriteTSVRow(
					w,
					ls.Key+":"+v.Value,
					fmt.Sprintf("%d", total),
					fmt.Sprintf("%d", v.Open),
					fmt.Sprintf("%d", v.Deferred),
					fmt.Sprintf("%d", v.Closed),
				); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if len(labels) == 0 {
		_, err := io.WriteString(w, "No labels in use in this workspace.\n")
		return err
	}

	pal := NewPalette(res.Color)
	labelW := len("LABEL")
	totalRows := 0
	for _, ls := range labels {
		for _, v := range ls.Values {
			totalRows++
			if dw := DisplayWidth(ls.Key + ":" + v.Value); dw > labelW {
				labelW = dw
			}
		}
	}
	labelW = max(labelW, 17)

	var b strings.Builder
	b.WriteString(pal.Dim(fmt.Sprintf("%s  %6s  %6s  %6s  %6s  %s",
		PadRight("LABEL", labelW), "TOTAL", "OPEN", "DEF", "CLOSED", "DISTRIBUTION")))
	b.WriteByte('\n')
	b.WriteString(HorizontalRule("", res.Width))
	b.WriteByte('\n')

	for i, ls := range labels {
		for _, v := range ls.Values {
			total := v.Open + v.Deferred + v.Closed
			kv := ls.Key + ":" + v.Value
			bar := stackedLabelBar(v.Open, v.Deferred, v.Closed, 20)
			b.WriteString(fmt.Sprintf("%s  %6d  %6d  %6d  %6d  %s\n",
				PadRight(kv, labelW), total, v.Open, v.Deferred, v.Closed, bar))
		}
		if i < len(labels)-1 {
			b.WriteString(HorizontalRule("", res.Width))
			b.WriteByte('\n')
		}
	}

	b.WriteString(HorizontalRule("", res.Width))
	b.WriteByte('\n')
	b.WriteString(pal.Dim(fmt.Sprintf("%d labels (%d keys)  ·  █ open  ▒ deferred  ░ closed\n", totalRows, len(labels))))
	_, err := io.WriteString(w, b.String())
	return err
}

func stackedLabelBar(open, def, closed, width int) string {
	total := open + def + closed
	if total <= 0 {
		return "[" + strings.Repeat(" ", width) + "]"
	}
	oCells := (open * width) / total
	dCells := (def * width) / total
	cCells := width - oCells - dCells
	if open > 0 && oCells == 0 {
		oCells = 1
		if cCells > 0 {
			cCells--
		} else if dCells > 0 {
			dCells--
		}
	}
	return "[" + strings.Repeat("█", oCells) + strings.Repeat("▒", dCells) + strings.Repeat("░", max(cCells, 0)) + "]"
}
