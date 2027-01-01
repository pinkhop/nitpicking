package ui

import (
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
)

func TestRenderBundleMerge_ConflictValue_EscapesIdentifiersAndKeepsPipedFreeText(t *testing.T) {
	t.Parallel()

	const (
		labelWrite = "concurrent_label_write"
		fieldWrite = "concurrent_field_write"
		deletion   = "superseded_by_delete"
	)
	testCases := []struct {
		name      string
		category  string
		field     string
		value     string
		wantPiped string
		wantTTY   string
	}{
		{"valid label", labelWrite, "area", "Area:x:y", "Area:x:y", "Area:x:y"},
		{"valid removed label", labelWrite, "area", "removed Area", "removed Area", "removed Area"},
		{"label value with an override", labelWrite, "area", "area:x\u202ey", "area:x\u202ey", `area:x\u202ey`},
		{"forged label key", labelWrite, "a\x1b[2j b", "A\x1b[2J b:x\u202ey", "A\\x1b[2J\\x20b:x\u202ey", `A\x1b[2J\x20b:x\u202ey`},
		{"forged label key with a colon", labelWrite, "a:\x1b[2j", "a:\x1b[2J:x", `a:\x1b[2J:x`, `a:\x1b[2J:x`},
		{"forged label key that imitates a removal", labelWrite, "removed \x1b", "removed \x1b:x", `removed\x20\x1b:x`, `removed\x20\x1b:x`},
		{"forged removed label key", labelWrite, "a\x1b[2j:b", "removed a\x1b[2J:b", `removed a\x1b[2J:b`, `removed a\x1b[2J:b`},
		{"title", fieldWrite, "title", "a\tb \u202ec", "a\tb \u202ec", `a b \u202ec`},
		{"forged parent", fieldWrite, "parent", "APP\x1b[2J", `APP\x1b[2J`, `APP\x1b[2J`},
		{"free text of a deleted ticket", deletion, "", "a\r\nb \u202ec", "a\r\nb \u202ec", `a b \u202ec`},
		{"forged value of a deleted ticket", deletion, "", "a\x1b[2J", `a\x1b[2J`, `a\x1b[2J`},
	}
	for _, tc := range testCases {
		for _, isTTY := range []bool{true, false} {
			name, want := tc.name+" piped", tc.wantPiped
			if isTTY {
				name, want = tc.name+" on a TTY", tc.wantTTY
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				// Given
				winner := core.ConflictOpInfo{Side: "local", OpID: "op1", Author: "a", Value: tc.value}
				loser := core.ConflictOpInfo{Side: "incoming", OpID: "op2", Author: "b", Value: tc.value}
				report := core.MergeReport{Conflicts: []core.ConflictRecord{{
					Category: tc.category, TicketID: "APP-aaaaaa", FieldOrKey: tc.field, Winner: winner, Losers: []core.ConflictOpInfo{loser},
				}}}

				// When
				output := RenderBundleMerge(core.BundleMergeResult{InputPath: "a.npb", Report: report}, DisplayConfig{IsTTY: isTTY, Width: 200}, NewTheme(false))

				// Then
				if got := strings.Count(output, "("+want+")"); got != 2 {
					t.Errorf("expected value %q in both rows, found %d:\n%q", want, got, output)
				}
			})
		}
	}
}
