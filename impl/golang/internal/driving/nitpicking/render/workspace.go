package render

import (
	"fmt"
	"io"
	"strings"

	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// RenderWorkspaceInit writes the confirmation for workspace init.
func RenderWorkspaceInit(w io.Writer, cfg Config, info domain.WorkspaceInfo) error {
	return renderWorkspaceIdentity(w, cfg, "Initialized", info, false)
}

// RenderWorkspaceInfo writes the confirmation for workspace info.
func RenderWorkspaceInfo(w io.Writer, cfg Config, info domain.WorkspaceInfo) error {
	return renderWorkspaceIdentity(w, cfg, "Workspace:", info, false)
}

// RenderWorkspaceReset writes the confirmation for workspace reset.
func RenderWorkspaceReset(w io.Writer, cfg Config, info domain.WorkspaceInfo) error {
	return renderWorkspaceIdentity(w, cfg, "Reset", info, true)
}

func renderWorkspaceIdentity(w io.Writer, cfg Config, verb string, info domain.WorkspaceInfo, isReset bool) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(PadRight(pal.Green(pal.Bold(verb)), 13))
	if res.Color != ColorNone {
		// PadRight counted ANSI escapes; pad plain verb instead.
		b.Reset()
		b.WriteString(pal.Green(pal.Bold(verb)))
		if pad := 13 - DisplayWidth(verb); pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
	}
	b.WriteString(info.Path)
	b.WriteByte('\n')

	b.WriteString(PadLabel(pal, "Prefix:", 13))
	b.WriteString(pal.Cyan(info.Prefix))
	b.WriteString("  ·  ")
	b.WriteString(pal.Dim("Replica ID:"))
	b.WriteByte(' ')
	b.WriteString(info.ReplicaID)
	b.WriteByte('\n')

	if isReset {
		b.WriteString(PadLabel(pal, "Local claims:", 13))
		b.WriteString("cleared (all tickets, operations, and tombstones removed)\n")
	}

	_, err := io.WriteString(w, b.String())
	return err
}

// RenderDoctor writes Pattern 5 (summary index table + numbered findings) for workspace doctor.
func RenderDoctor(w io.Writer, cfg Config, wsPath string, report domain.DiagnosticReport) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	count := len(report.Findings)
	if count == 0 {
		b.WriteString(pal.Green(pal.Bold("[HEALTHY]")))
		b.WriteString("  ")
		b.WriteString(wsPath)
		b.WriteString("  (0 findings)\n")
		_, err := io.WriteString(w, b.String())
		return err
	}

	b.WriteString(pal.Red(pal.Bold("[UNHEALTHY]")))
	b.WriteString("  ")
	b.WriteString(wsPath)
	b.WriteString(fmt.Sprintf("  (%d findings)\n\n", count))

	// Summary index table.
	checkWidth := len("CHECK_ID")
	for _, f := range report.Findings {
		if len(string(f.CheckID)) > checkWidth {
			checkWidth = len(string(f.CheckID))
		}
	}

	header := fmt.Sprintf("%-3s %-9s %-17s %s  %7s  %s",
		"#", "SEVERITY", "CATEGORY", PadRight("CHECK_ID", checkWidth), "TICKETS", "FIXABLE")
	b.WriteString(pal.Dim(header))
	b.WriteByte('\n')

	for i, f := range report.Findings {
		fixText := "no"
		if f.Fixable {
			fixText = "yes"
		}
		sevStr := PadRight(string(f.Severity), 9)
		switch f.Severity {
		case domain.DiagSeverityError:
			sevStr = pal.Red(sevStr)
		case domain.DiagSeverityWarning:
			sevStr = pal.Orange(sevStr)
		case domain.DiagSeverityInfo:
			sevStr = pal.Blue(sevStr)
		}
		b.WriteString(fmt.Sprintf("%-3d %s %-17s %s  %7d  %s\n",
			i+1,
			sevStr,
			string(f.Category),
			PadRight(string(f.CheckID), checkWidth),
			len(f.TicketIDs),
			fixText,
		))
	}

	b.WriteByte('\n')
	b.WriteString(HorizontalRule(fmt.Sprintf("Findings (%d)", count), res.Width))
	b.WriteByte('\n')

	for i, f := range report.Findings {
		b.WriteString(fmt.Sprintf("#%-2d ", i+1))
		b.WriteString(PadRight(string(f.Severity), 8))
		b.WriteByte(' ')
		b.WriteString(pal.Bold(string(f.CheckID)))
		if len(f.TicketIDs) > 0 {
			b.WriteString(" · ")
			b.WriteString(pal.Cyan(strings.Join(f.TicketIDs, ", ")))
		}
		b.WriteByte('\n')
		b.WriteString("    ")
		b.WriteString(pal.Dim("Message:"))
		b.WriteByte(' ')
		b.WriteString(f.Message)
		b.WriteByte('\n')
		b.WriteString("    ")
		b.WriteString(pal.Dim("Why:"))
		b.WriteString("     ")
		b.WriteString(f.WhyItMatters)
		b.WriteByte('\n')
		b.WriteString("    ")
		b.WriteString(pal.Dim("Fix:"))
		b.WriteString("     ")
		b.WriteString(f.Remediation)
		fixLabel := "fixable: false"
		if f.Fixable {
			fixLabel = "fixable: true"
		}
		b.WriteString(" (")
		b.WriteString(fixLabel)
		b.WriteString(")\n")
		if i < count-1 {
			b.WriteByte('\n')
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
}
