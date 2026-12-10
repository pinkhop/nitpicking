package render

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// RenderBundleCreated writes `bundle create` confirmation.
func RenderBundleCreated(w io.Writer, cfg Config, outPath, prefix string, bundleVersion, opCount int) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(pal.Green(pal.Bold("Created")))
	b.WriteString(strings.Repeat(" ", 13-len("Created")))
	b.WriteString(outPath)
	b.WriteByte('\n')

	b.WriteString(PadLabel(pal, "Prefix:", 13))
	b.WriteString(pal.Cyan(prefix))
	b.WriteString("  ·  ")
	b.WriteString(pal.Dim("Bundle version:"))
	b.WriteString(fmt.Sprintf(" %d", bundleVersion))
	b.WriteString("  ·  ")
	b.WriteString(pal.Dim("Operations:"))
	b.WriteString(fmt.Sprintf(" %d\n", opCount))

	_, err := io.WriteString(w, b.String())
	return err
}

// RenderBundleRestored writes `bundle restore` confirmation.
func RenderBundleRestored(w io.Writer, cfg Config, wsPath, prefix string, opCount int) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(pal.Green(pal.Bold("Restored")))
	b.WriteString(strings.Repeat(" ", 13-len("Restored")))
	b.WriteString(wsPath)
	b.WriteByte('\n')

	b.WriteString(PadLabel(pal, "Prefix:", 13))
	b.WriteString(pal.Cyan(prefix))
	b.WriteString("  ·  ")
	b.WriteString(pal.Dim("Operations:"))
	b.WriteString(fmt.Sprintf(" %d", opCount))
	b.WriteString("  ·  ")
	b.WriteString(pal.Dim("Local claims:"))
	b.WriteString(" cleared\n")

	_, err := io.WriteString(w, b.String())
	return err
}

// RenderBundleMerge writes Pattern 7 (Conflicts + Structural Anomalies + bottom Summary + mode banner)
// for `bundle merge`.
func RenderBundleMerge(w io.Writer, cfg Config, inputPath string, dryRun bool, report domain.MergeReport) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	writeMergeReportDetails(&b, pal, res.Width, report)
	if len(report.Conflicts) > 0 || len(report.StructuralAnomalies) > 0 {
		b.WriteByte('\n')
	}

	bundleName := displayBundleName(inputPath)
	writeMergeSummarySection(
		&b,
		pal,
		res.Width,
		"workspace",
		bundleName,
		"added from "+bundleName,
		report,
	)

	if len(report.StructuralAnomalies) > 0 {
		b.WriteByte('\n')
		hintBody := "Run nitpicking workspace doctor to inspect structural anomalies and see how to fix them."
		if dryRun {
			hintBody = "After merging (without --dry-run), run nitpicking workspace doctor to inspect structural anomalies and see how to fix them."
		}
		writeWrappedDimHint(&b, pal, hintBody, res.Width)
	}

	b.WriteByte('\n')
	if dryRun {
		writeWrappedBanner(&b, pal.Orange(pal.Bold("[DRY RUN]")), pal.Orange, "No workspace state or local claims were modified.", res.Width)
	} else {
		writeWrappedBanner(&b, pal.Green(pal.Bold("[MERGED]")), pal.Green, fmt.Sprintf("Workspace updated from %s.", bundleName), res.Width)
	}

	_, err := io.WriteString(w, b.String())
	return err
}

// RenderBundleCombine writes confirmation and MergeReport for `bundle combine`.
func RenderBundleCombine(w io.Writer, cfg Config, outPath, prefix string, bundleVersion, opCount int, firstInput string, report domain.MergeReport) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(PadLabel(pal, "Output:", 12))
	b.WriteString(outPath)
	b.WriteByte('\n')

	b.WriteString(PadLabel(pal, "Prefix:", 12))
	b.WriteString(prefix)
	b.WriteString("  ")
	b.WriteString(pal.Dim("·"))
	b.WriteString("  ")
	b.WriteString(pal.Dim("Bundle version:"))
	b.WriteString(fmt.Sprintf(" %d", bundleVersion))
	b.WriteString("  ")
	b.WriteString(pal.Dim("·"))
	b.WriteString("  ")
	b.WriteString(pal.Dim("Total operations:"))
	b.WriteString(fmt.Sprintf(" %d\n", opCount))

	b.WriteByte('\n')
	writeMergeReportDetails(&b, pal, res.Width, report)
	if len(report.Conflicts) > 0 || len(report.StructuralAnomalies) > 0 {
		b.WriteByte('\n')
	}

	firstName := displayBundleName(firstInput)
	writeMergeSummarySection(
		&b,
		pal,
		res.Width,
		firstName,
		"other inputs",
		"added from other inputs",
		report,
	)

	b.WriteByte('\n')
	writeWrappedBanner(&b, pal.Green(pal.Bold("[COMBINED]")), pal.Green, fmt.Sprintf("Wrote %s; no workspace was modified.", displayBundleName(outPath)), res.Width)

	_, err := io.WriteString(w, b.String())
	return err
}

func displayBundleName(path string) string {
	base := filepath.Base(path)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return path
	}
	return base
}

func styledHorizontalRule(pal Palette, label string, width int) string {
	if width <= 0 {
		width = 80
	}
	lw := DisplayWidth(label)
	rem := max(width-lw-1, 3)
	return pal.Bold(label) + " " + pal.Dim(strings.Repeat("─", rem))
}

func writeMergeReportDetails(b *strings.Builder, pal Palette, width int, report domain.MergeReport) {
	if len(report.Conflicts) > 0 {
		b.WriteString(styledHorizontalRule(pal, fmt.Sprintf("Conflicts (%d)", len(report.Conflicts)), width))
		b.WriteByte('\n')
		for i, c := range report.Conflicts {
			writeConflictCard(b, pal, width, c)
			if i < len(report.Conflicts)-1 {
				b.WriteByte('\n')
			}
		}
	}

	if len(report.StructuralAnomalies) > 0 {
		if len(report.Conflicts) > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(styledHorizontalRule(pal, fmt.Sprintf("Structural Anomalies (%d)", len(report.StructuralAnomalies)), width))
		b.WriteByte('\n')
		for _, a := range report.StructuralAnomalies {
			writeStructuralAnomalyLine(b, pal, width, a)
		}
	}
}

func writeConflictCard(b *strings.Builder, pal Palette, width int, c domain.MergeConflict) {
	catToken := styledConflictCategory(pal, c.Category)
	headerPlainLen := 2 + DisplayWidth(c.TicketID) + 2 + DisplayWidth(string(c.Category))
	b.WriteString("  ")
	b.WriteString(pal.Cyan(pal.Bold(c.TicketID)))
	b.WriteString("  ")
	b.WriteString(catToken)

	if c.FieldOrKey != nil {
		label := "field:"
		if c.Category == domain.ConflictConcurrentLabelWrite {
			label = "key:"
		}
		suffixPlain := label + " " + *c.FieldOrKey
		if headerPlainLen+2+DisplayWidth(suffixPlain) <= width {
			b.WriteString("  ")
			b.WriteString(pal.Dim(label))
			b.WriteByte(' ')
			b.WriteString(*c.FieldOrKey)
		} else {
			b.WriteByte('\n')
			b.WriteString("    ")
			b.WriteString(pal.Dim(label))
			b.WriteByte(' ')
			b.WriteString(*c.FieldOrKey)
		}
	}
	b.WriteByte('\n')

	opWidth := max(DisplayWidth(c.LocalOp.OpID), DisplayWidth(c.IncomingOp.OpID))
	authorWidth := max(DisplayWidth(c.LocalOp.Author), DisplayWidth(c.IncomingOp.Author), 10)
	writeConflictOpRow(b, pal, width, "local:   ", c.LocalOp, opWidth, authorWidth, c.Winner == domain.ConflictWinnerLocal)
	writeConflictOpRow(b, pal, width, "incoming:", c.IncomingOp, opWidth, authorWidth, c.Winner == domain.ConflictWinnerIncoming)
}

func writeConflictOpRow(
	b *strings.Builder,
	pal Palette,
	width int,
	sideLabel string,
	op domain.ConflictOpRef,
	opWidth int,
	authorWidth int,
	won bool,
) {
	ts := formatUTCMillisSpace(op.WallTime)
	paddedOp := PadRight(op.OpID, opWidth)
	paddedAuthor := PadRight(op.Author, authorWidth)
	prefix := fmt.Sprintf("    %s %s", sideLabel, paddedOp)

	// Check if single-line fits within width.
	singlePlainLen := DisplayWidth(prefix) + 2 + DisplayWidth(paddedAuthor) + 2 + DisplayWidth(ts)
	if won {
		singlePlainLen += DisplayWidth("  [won]")
	}

	if singlePlainLen <= width {
		if !won {
			b.WriteString(pal.Dim(fmt.Sprintf("%s  %s  %s", prefix, paddedAuthor, ts)))
			b.WriteByte('\n')
			return
		}
		b.WriteString(pal.Dim(prefix))
		b.WriteString("  ")
		b.WriteString(pal.Bold(op.Author))
		if pad := authorWidth - DisplayWidth(op.Author); pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteString("  ")
		b.WriteString(pal.Dim(ts))
		b.WriteString("  ")
		b.WriteString(pal.Bold("[won]"))
		b.WriteByte('\n')
		return
	}

	// Narrow viewport wrap: place timestamp (and [won]) on a 14-space continuation line.
	const contIndent = "              "
	if !won {
		b.WriteString(pal.Dim(fmt.Sprintf("%s  %s", prefix, op.Author)))
		b.WriteByte('\n')
		b.WriteString(pal.Dim(contIndent + ts))
		b.WriteByte('\n')
		return
	}
	b.WriteString(pal.Dim(prefix))
	b.WriteString("  ")
	b.WriteString(pal.Bold(op.Author))
	b.WriteByte('\n')
	b.WriteString(contIndent)
	b.WriteString(pal.Dim(ts))
	b.WriteString("  ")
	b.WriteString(pal.Bold("[won]"))
	b.WriteByte('\n')
}

func formatUTCMillisSpace(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05.000Z")
}

func styledConflictCategory(pal Palette, cat domain.ConflictCategory) string {
	s := string(cat)
	switch cat {
	case domain.ConflictConcurrentFieldWrite,
		domain.ConflictConcurrentStateWrite,
		domain.ConflictConcurrentLabelWrite:
		return pal.Orange(pal.Bold(s))
	case domain.ConflictTicketIDCollision,
		domain.ConflictSupersededByDelete,
		domain.ConflictSupersededByClose:
		return pal.Red(pal.Bold(s))
	default:
		return pal.Orange(pal.Bold(s))
	}
}

func writeStructuralAnomalyLine(b *strings.Builder, pal Palette, width int, a domain.StructuralAnomaly) {
	token := "[" + string(a.Type) + "]"
	styledToken := styledAnomalyToken(pal, a.Type, token)
	b.WriteString("  ")
	b.WriteString(styledToken)
	b.WriteString("  ")

	indent := strings.Repeat(" ", 4+DisplayWidth(token))
	col := 4 + DisplayWidth(token)
	for i, id := range a.TicketIDs {
		sep := ""
		if i < len(a.TicketIDs)-1 {
			sep = ", "
		}
		itemWidth := DisplayWidth(id) + DisplayWidth(sep)
		if i > 0 && col+itemWidth > width {
			b.WriteByte('\n')
			b.WriteString(indent)
			col = DisplayWidth(indent)
		}
		b.WriteString(pal.Cyan(id))
		b.WriteString(sep)
		col += itemWidth
	}
	b.WriteByte('\n')
}

func styledAnomalyToken(pal Palette, t domain.AnomalyType, token string) string {
	switch t {
	case domain.AnomalyParentCycle, domain.AnomalyDepthExceeded:
		return pal.Red(pal.Bold(token))
	case domain.AnomalyDanglingParent:
		return pal.Orange(pal.Bold(token))
	default:
		return pal.Red(pal.Bold(token))
	}
}

func writeMergeSummarySection(
	b *strings.Builder,
	pal Palette,
	width int,
	baseName string,
	peerName string,
	addedDesc string,
	report domain.MergeReport,
) {
	b.WriteString(styledHorizontalRule(pal, "Summary", width))
	b.WriteByte('\n')

	addedStr := "+" + strconv.Itoa(report.OperationsAdded)
	sharedStr := strconv.Itoa(report.OperationsAlreadyPresent)
	localStr := strconv.Itoa(report.OperationsLocalOnly)
	conflictCount := len(report.Conflicts)
	anomalyCount := len(report.StructuralAnomalies)

	countWidth := max(6, len(addedStr), len(sharedStr), len(localStr))
	if conflictCount > 0 || anomalyCount > 0 {
		countWidth = max(countWidth, len(strconv.Itoa(conflictCount)))
	}
	contIndent := strings.Repeat(" ", countWidth+2)

	// Row 1: +N  added from <bundle / other inputs>
	writeSummaryCountRow(b, pal, width, countWidth, contIndent, addedStr, addedDesc, "", report.OperationsAdded > 0, true)

	// Row 2: N  already in <base> (shared with <peer>)
	writeSummaryCountRow(b, pal, width, countWidth, contIndent, sharedStr, "already in "+baseName, "(shared with "+peerName+")", report.OperationsAlreadyPresent > 0, false)

	// Row 3: N  in <base> only (not in <peer>)
	writeSummaryCountRow(b, pal, width, countWidth, contIndent, localStr, "in "+baseName+" only", "(not in "+peerName+")", report.OperationsLocalOnly > 0, false)

	// Row 4: Conflicts and anomalies
	if conflictCount == 0 && anomalyCount == 0 {
		if width <= 0 || DisplayWidth("  Conflicts: 0  ·  Structural Anomalies: 0") <= width {
			b.WriteString("  ")
			b.WriteString(pal.Dim("Conflicts: 0  ·  Structural Anomalies: 0"))
			b.WriteByte('\n')
		} else {
			b.WriteString("  ")
			b.WriteString(pal.Dim("Conflicts: 0"))
			b.WriteByte('\n')
			b.WriteString("  ")
			b.WriteString(pal.Dim("Structural Anomalies: 0"))
			b.WriteByte('\n')
		}
		return
	}

	cNoun := "conflicts"
	if conflictCount == 1 {
		cNoun = "conflict"
	}
	aNoun := "structural anomalies"
	if anomalyCount == 1 {
		aNoun = "structural anomaly"
	}
	cStr := strconv.Itoa(conflictCount)
	cPad := strings.Repeat(" ", max(0, countWidth-len(cStr)))
	leftPlain := cPad + cStr + "  " + cNoun
	rightPlain := fmt.Sprintf("%d %s", anomalyCount, aNoun)

	leftPart := leftPlain
	rightPart := rightPlain
	if conflictCount == 0 {
		leftPart = pal.Dim(leftPart)
	}
	if anomalyCount == 0 {
		rightPart = pal.Dim(rightPart)
	}
	if width <= 0 || DisplayWidth(leftPlain+"  ·  "+rightPlain) <= width {
		b.WriteString(leftPart)
		b.WriteString("  ")
		b.WriteString(pal.Dim("·"))
		b.WriteString("  ")
		b.WriteString(rightPart)
		b.WriteByte('\n')
		return
	}
	b.WriteString(leftPart)
	b.WriteByte('\n')
	b.WriteString(contIndent)
	b.WriteString(rightPart)
	b.WriteByte('\n')
}

func writeSummaryCountRow(
	b *strings.Builder,
	pal Palette,
	width int,
	countWidth int,
	contIndent string,
	countStr string,
	mainText string,
	parenText string,
	nonZero bool,
	isAdded bool,
) {
	pad := strings.Repeat(" ", max(0, countWidth-len(countStr)))
	leadPlain := pad + countStr + "  " + mainText

	if !nonZero {
		full := leadPlain
		if parenText != "" {
			full += " " + parenText
		}
		if DisplayWidth(full) <= width {
			b.WriteString(pal.Dim(full))
			b.WriteByte('\n')
			return
		}
		writeWrappedCountLine(b, pad, countStr, mainText, contIndent, width, pal.Dim)
		if parenText != "" {
			for _, line := range wrapIndentedText(parenText, contIndent, width) {
				b.WriteString(pal.Dim(line))
				b.WriteByte('\n')
			}
		}
		return
	}

	if isAdded {
		writeWrappedCountLine(b, pad, countStr, mainText, contIndent, width, func(s string) string {
			return pal.Green(pal.Bold(s))
		})
		return
	}

	if parenText == "" {
		writeWrappedCountLine(b, pad, countStr, mainText, contIndent, width, nil)
		return
	}

	if DisplayWidth(leadPlain+" "+parenText) <= width {
		b.WriteString(leadPlain)
		b.WriteByte(' ')
		b.WriteString(pal.Dim(parenText))
		b.WriteByte('\n')
		return
	}
	writeWrappedCountLine(b, pad, countStr, mainText, contIndent, width, nil)
	for _, line := range wrapIndentedText(parenText, contIndent, width) {
		trimmed := strings.TrimPrefix(line, contIndent)
		b.WriteString(contIndent)
		b.WriteString(pal.Dim(trimmed))
		b.WriteByte('\n')
	}
}

func writeWrappedCountLine(
	b *strings.Builder,
	pad string,
	countStr string,
	mainText string,
	contIndent string,
	width int,
	style func(string) string,
) {
	prefix := countStr + "  "
	full := pad + prefix + mainText
	if DisplayWidth(full) <= width {
		b.WriteString(pad)
		if style != nil {
			b.WriteString(style(prefix + mainText))
		} else {
			b.WriteString(prefix + mainText)
		}
		b.WriteByte('\n')
		return
	}

	words := strings.Fields(mainText)
	if len(words) == 0 {
		return
	}
	var lines []string
	cur := prefix + words[0]
	for _, w := range words[1:] {
		if DisplayWidth(pad)+DisplayWidth(cur)+1+DisplayWidth(w) <= width && len(lines) == 0 {
			cur += " " + w
		} else if len(lines) > 0 && DisplayWidth(cur)+1+DisplayWidth(w) <= width {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = contIndent + w
		}
	}
	lines = append(lines, cur)

	for i, line := range lines {
		if i == 0 {
			b.WriteString(pad)
			if style != nil {
				b.WriteString(style(line))
			} else {
				b.WriteString(line)
			}
			b.WriteByte('\n')
			continue
		}
		trimmed := strings.TrimPrefix(line, contIndent)
		b.WriteString(contIndent)
		if style != nil {
			b.WriteString(style(trimmed))
		} else {
			b.WriteString(trimmed)
		}
		b.WriteByte('\n')
	}
}

func wrapIndentedText(text, contIndent string, width int) []string {
	if width <= 0 {
		width = 80
	}
	if DisplayWidth(contIndent+text) <= width {
		return []string{contIndent + text}
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := contIndent + words[0]
	for _, w := range words[1:] {
		if DisplayWidth(cur)+1+DisplayWidth(w) <= width {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = contIndent + w
		}
	}
	lines = append(lines, cur)
	return lines
}

func writeWrappedDimHint(b *strings.Builder, pal Palette, text string, width int) {
	lines := wrapWordsToWidth("Hint: "+text, "      ", width)
	for _, line := range lines {
		b.WriteString(pal.Dim(line))
		b.WriteByte('\n')
	}
}

func writeWrappedBanner(b *strings.Builder, pill string, textStyle func(string) string, text string, width int) {
	pillWidth := VisibleDisplayWidth(pill)
	firstLine := pill + " " + textStyle(text)
	if VisibleDisplayWidth(firstLine) <= width {
		b.WriteString(firstLine)
		b.WriteByte('\n')
		return
	}
	indent := strings.Repeat(" ", pillWidth+1)
	avail := max(width-pillWidth-1, 16)
	words := strings.Fields(text)
	var cur strings.Builder
	first := true
	for _, w := range words {
		if cur.Len() == 0 {
			cur.WriteString(w)
			continue
		}
		if DisplayWidth(cur.String())+1+DisplayWidth(w) <= avail {
			cur.WriteByte(' ')
			cur.WriteString(w)
		} else {
			if first {
				b.WriteString(pill)
				b.WriteByte(' ')
				b.WriteString(textStyle(cur.String()))
				b.WriteByte('\n')
				first = false
			} else {
				b.WriteString(indent)
				b.WriteString(textStyle(cur.String()))
				b.WriteByte('\n')
			}
			cur.Reset()
			cur.WriteString(w)
		}
	}
	if cur.Len() > 0 {
		if first {
			b.WriteString(pill)
			b.WriteByte(' ')
			b.WriteString(textStyle(cur.String()))
			b.WriteByte('\n')
		} else {
			b.WriteString(indent)
			b.WriteString(textStyle(cur.String()))
			b.WriteByte('\n')
		}
	}
}

func wrapWordsToWidth(text, contIndent string, width int) []string {
	if width <= 0 {
		width = 80
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		if DisplayWidth(cur)+1+DisplayWidth(w) <= width {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = contIndent + w
		}
	}
	lines = append(lines, cur)
	return lines
}
