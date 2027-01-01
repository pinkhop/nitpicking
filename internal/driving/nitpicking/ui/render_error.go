package ui

import (
	"fmt"
	"strings"

	"github.com/pinkhop/nitpicking/internal/core"
)

// RenderError formats a *core.Error in rustc/Cargo style for stderr (never leaking claim_token).
// It sanitizes every value, because details can quote paths, operating system errors, and
// command-line arguments.
func RenderError(ce *core.Error, cfg DisplayConfig) string {
	theme := NewTheme(cfg.ErrColor)
	errCfg := DisplayConfig{IsTTY: cfg.ErrIsTTY, Width: cfg.ErrWidth}
	var sb strings.Builder

	detail := new(fieldLine).styled(theme.RedBold, fmt.Sprintf("error[%s]:", ce.Category.String())).
		text(" ").startField().text(sanitizeLine(ce.Detail))
	sb.WriteString(detail.render(errCfg, theme))

	if ce.Context != nil {
		ctx := ce.Context
		if ctx.ExpectedPrefix != "" || ctx.ActualPrefix != "" {
			fmt.Fprintf(&sb, "  %s %s  %s  %s %s\n",
				theme.S(theme.Dim, "Expected prefix:"), sanitizeIdentifier(ctx.ExpectedPrefix),
				theme.S(theme.Dim, "·"),
				theme.S(theme.Dim, "Actual prefix:"), sanitizeIdentifier(ctx.ActualPrefix))
		}
		if ctx.TicketID != "" {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "Ticket:"), theme.S(theme.CyanBold, sanitizeIdentifier(ctx.TicketID)))
		}
		if len(ctx.TicketIDs) > 0 {
			affected := new(fieldLine).text("  ").styled(theme.Dim, "Affected tickets:").text(" ").startField().ids(ctx.TicketIDs, theme)
			sb.WriteString(affected.render(errCfg, theme))
		}
		if ctx.CommentID != "" {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "Comment:"), sanitizeIdentifier(ctx.CommentID))
		}
		if ctx.OpID != "" && ctx.AheadSeconds != nil && ctx.ToleranceSeconds != nil {
			fmt.Fprintf(&sb, "  %s %s  %s  %s %ds  %s  %s %ds\n",
				theme.S(theme.Dim, "Operation:"), sanitizeIdentifier(ctx.OpID),
				theme.S(theme.Dim, "·"),
				theme.S(theme.Dim, "Ahead by:"), *ctx.AheadSeconds,
				theme.S(theme.Dim, "·"),
				theme.S(theme.Dim, "Tolerance:"), *ctx.ToleranceSeconds)
		} else if ctx.OpID != "" {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "Operation:"), sanitizeIdentifier(ctx.OpID))
		}
		if ctx.ClaimAuthor != "" {
			claim := new(fieldLine).text("  ").styled(theme.Dim, "Claimed by:").
				text(" ").startField().styled(theme.WhiteBold, sanitizeLine(ctx.ClaimAuthor))
			if ctx.ClaimedAtMS != nil {
				claim.text("  ").styled(theme.Dim, "·").
					text("  ").styled(theme.Dim, "Since:").text(" " + formatUTCSecond(*ctx.ClaimedAtMS))
			}
			sb.WriteString(claim.render(errCfg, theme))
		}
	}

	fmt.Fprintf(&sb, "  %s\n", theme.S(theme.Dim, fmt.Sprintf("Exit code: %d", ce.Category.ExitCode())))
	if ce.Hint != "" {
		// A hint can hold commands to copy, so leave wrapping to the terminal, as for the
		// remediation in RenderWorkspaceDoctor.
		fmt.Fprintf(&sb, "  %s\n", theme.S(theme.Dim, "Hint: "+sanitizeLine(ce.Hint)))
	}
	return sb.String()
}
