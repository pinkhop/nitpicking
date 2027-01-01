package ui_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
)

func TestRenderMarkdown_PreservesPlaceholdersAndLineBreaks(t *testing.T) {
	t.Parallel()

	// Given
	src := "First line\nSecond line with <ticket_id> and [docs](https://example.com/docs)\n"
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)

	// When
	rendered := ui.RenderMarkdown(src, cfg, theme, "  ", "")

	// Then
	if !strings.Contains(rendered, "First line\n  Second line") {
		t.Fatalf("expected single line break preserved, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "<ticket_id>") {
		t.Fatalf("expected literal <ticket_id> preserved, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "https://example.com/docs") {
		t.Fatalf("expected visible link URL, got:\n%s", rendered)
	}
}

func TestRenderTicketCreate_ClaimIncludesClaimAuthor(t *testing.T) {
	t.Parallel()

	// Given
	res := core.TicketCreateResult{
		TicketID:    "APP-000001",
		CreatedAtMS: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC).UnixMilli(),
		Claimed:     true,
		ClaimToken:  "npt_secret123",
		ClaimAuthor: "alice",
		ClaimedAtMS: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC).UnixMilli(),
	}

	// When
	out := ui.RenderTicketCreate(res, ui.DisplayConfig{}, ui.NewTheme(false))

	// Then
	if !strings.Contains(out, "alice") || !strings.Contains(out, "npt_secret123") || !strings.Contains(out, "APP-000001") {
		t.Fatalf("expected claim_author, claim_token, and ticket_id in output:\n%s", out)
	}
}

func TestRenderTicketHistory_IncludesCommentIDAndBranchDismiss(t *testing.T) {
	t.Parallel()

	// Given
	entries := []crdt.HistoryEntry{
		{
			OpID:       "op-1",
			Author:     "alice",
			WallTimeMS: 1700000000000,
			OpType:     crdt.OpCommentAdd,
			Payload:    crdt.HistoryPayload{CommentID: "APP-000001-c000001", CommentBody: "Note"},
		},
		{
			OpID:       "op-2",
			Author:     "alice",
			WallTimeMS: 1700000001000,
			OpType:     crdt.OpBranchDismiss,
			Payload:    crdt.HistoryPayload{DismissedOpID: "op-lost"},
		},
	}
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}

	// When
	out := ui.RenderTicketHistory(entries, false, cfg, ui.NewTheme(false))

	// Then
	if !strings.Contains(out, "APP-000001-c000001") || !strings.Contains(out, "branch_dismiss") || !strings.Contains(out, "op-lost") {
		t.Fatalf("expected comment_id and branch_dismiss in history output:\n%s", out)
	}
}

func TestTheme_AppliesANSIOnlyWhenEnabled(t *testing.T) {
	t.Parallel()

	// Given
	enabled := ui.NewTheme(true)
	disabled := ui.NewTheme(false)

	// When
	colored := enabled.S(enabled.CyanBold, "APP-000001")
	plain := disabled.S(disabled.CyanBold, "APP-000001")

	// Then
	if plain != "APP-000001" {
		t.Fatalf("expected plain text when theme disabled, got %q", plain)
	}
	if !strings.Contains(colored, "\x1b[") || !strings.Contains(colored, "APP-000001") {
		t.Fatalf("expected ANSI-styled text when theme enabled, got %q", colored)
	}
}
