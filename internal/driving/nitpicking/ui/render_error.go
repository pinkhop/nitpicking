package ui

import (
	"fmt"
	"strings"

	"github.com/pinkhop/nitpicking/internal/core"
)

// RenderError formats a *core.Error in rustc/Cargo style for stderr (never leaking claim_token).
func RenderError(ce *core.Error, cfg DisplayConfig) string {
	theme := NewTheme(cfg.ErrColor)
	var sb strings.Builder

	prefix := fmt.Sprintf("error[%s]:", ce.Category.String())
	fmt.Fprintf(&sb, "%s %s\n", theme.S(theme.RedBold, prefix), ce.Detail)

	if ce.Context != nil {
		ctx := ce.Context
		if ctx.ExpectedPrefix != "" || ctx.ActualPrefix != "" {
			fmt.Fprintf(&sb, "  %s %s  %s  %s %s\n",
				theme.S(theme.Dim, "Expected prefix:"), ctx.ExpectedPrefix,
				theme.S(theme.Dim, "·"),
				theme.S(theme.Dim, "Actual prefix:"), ctx.ActualPrefix)
		}
		if ctx.TicketID != "" {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "Ticket:"), theme.S(theme.CyanBold, ctx.TicketID))
		}
		if len(ctx.TicketIDs) > 0 {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "Affected tickets:"), formatCyanIDList(ctx.TicketIDs, theme))
		}
		if ctx.CommentID != "" {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "Comment:"), ctx.CommentID)
		}
		if ctx.OpID != "" && ctx.AheadSeconds != nil && ctx.ToleranceSeconds != nil {
			fmt.Fprintf(&sb, "  %s %s  %s  %s %ds  %s  %s %ds\n",
				theme.S(theme.Dim, "Operation:"), ctx.OpID,
				theme.S(theme.Dim, "·"),
				theme.S(theme.Dim, "Ahead by:"), *ctx.AheadSeconds,
				theme.S(theme.Dim, "·"),
				theme.S(theme.Dim, "Tolerance:"), *ctx.ToleranceSeconds)
		} else if ctx.OpID != "" {
			fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "Operation:"), ctx.OpID)
		}
		if ctx.ClaimAuthor != "" {
			if ctx.ClaimedAtMS != nil {
				fmt.Fprintf(&sb, "  %s %s  %s  %s %s\n",
					theme.S(theme.Dim, "Claimed by:"), theme.S(theme.WhiteBold, ctx.ClaimAuthor),
					theme.S(theme.Dim, "·"),
					theme.S(theme.Dim, "Since:"), formatUTCSecond(*ctx.ClaimedAtMS))
			} else {
				fmt.Fprintf(&sb, "  %s %s\n", theme.S(theme.Dim, "Claimed by:"), theme.S(theme.WhiteBold, ctx.ClaimAuthor))
			}
		}
	}

	fmt.Fprintf(&sb, "  %s\n", theme.S(theme.Dim, fmt.Sprintf("Exit code: %d", ce.Category.ExitCode())))
	if ce.Hint != "" {
		fmt.Fprintf(&sb, "  %s\n", theme.S(theme.Dim, "Hint: "+ce.Hint))
	}
	return sb.String()
}
