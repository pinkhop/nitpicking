package ui_test

import (
	"regexp"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
)

var ansiCSIRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string {
	return ansiCSIRe.ReplaceAllString(s, "")
}

func TestRenderMarkdown_EmptyInput_ReturnsEmpty(t *testing.T) {
	t.Parallel()

	// Given
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)

	// When
	rendered := ui.RenderMarkdown("", cfg, theme, "  ", "")

	// Then
	if rendered != "" {
		t.Fatalf("expected empty output for empty input, got %q", rendered)
	}
}

func TestRenderMarkdown_NonTTYWithoutPrefix_ReturnsVerbatim(t *testing.T) {
	t.Parallel()

	// Given
	src := "Line one\n\nLine two with very long text that should not be wrapped even past ninety six columns in piped output\n"
	cfg := ui.DisplayConfig{IsTTY: false, Color: false, Width: 40}
	theme := ui.NewTheme(false)

	// When
	rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

	// Then
	if rendered != src {
		t.Fatalf("expected verbatim output %q, got %q", src, rendered)
	}
}

func TestRenderMarkdown_NonTTYWithPrefix_PrefixesLinesAndUsesBlankLine(t *testing.T) {
	t.Parallel()

	// Given
	src := "First line\n\nSecond line\n"
	cfg := ui.DisplayConfig{IsTTY: false, Color: false, Width: 40}
	theme := ui.NewTheme(false)

	// When
	rendered := ui.RenderMarkdown(src, cfg, theme, "  ", "--")

	// Then
	want := "  First line\n--\n  Second line\n"
	if rendered != want {
		t.Fatalf("expected %q, got %q", want, rendered)
	}
}

func TestRenderMarkdown_Headings_ATXAndSetextDepthPrefixesAndLevels(t *testing.T) {
	t.Parallel()

	src := "Setext H1\n=========\n\nSetext H2\n---------\n\n### ATX H3\n\n#### ATX H4\n\n##### ATX H5\n\n###### ATX H6\n"

	t.Run("plain NO_COLOR preserves depth prefixes without ANSI", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
		theme := ui.NewThemeForConfig(cfg)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		if strings.Contains(rendered, "\x1b[") {
			t.Fatalf("expected no ANSI codes in plain output, got:\n%s", rendered)
		}
		for _, want := range []string{"# Setext H1", "## Setext H2", "### ATX H3", "#### ATX H4"} {
			if !strings.Contains(rendered, want) {
				t.Fatalf("expected %q in rendered headings, got:\n%s", want, rendered)
			}
		}
	})

	t.Run("256-color applies Bright Glacier per-level styling", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Color256: true, Width: 80}
		theme := ui.NewThemeForConfig(cfg)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		if !strings.Contains(rendered, "1;4;") {
			t.Fatalf("expected H1 bold+underline styling, got:\n%q", rendered)
		}
		if !strings.Contains(rendered, "38;5;117") {
			t.Fatalf("expected H2 Bright Sky 117 styling, got:\n%q", rendered)
		}
		if !strings.Contains(rendered, "38;5;159") {
			t.Fatalf("expected H3 Bright Ice 159 styling, got:\n%q", rendered)
		}
		if !strings.Contains(rendered, "38;5;153") {
			t.Fatalf("expected H4-H6 Soft Sky 153 styling, got:\n%q", rendered)
		}
		plain := stripANSI(rendered)
		for _, want := range []string{"# Setext H1", "## Setext H2", "### ATX H3", "#### ATX H4", "##### ATX H5", "###### ATX H6"} {
			if !strings.Contains(plain, want) {
				t.Fatalf("expected depth prefix %q, got:\n%q", want, rendered)
			}
		}
	})

	t.Run("16-color avoids 256-color escapes while keeping depth prefixes", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Color256: false, Width: 80}
		theme := ui.NewThemeForConfig(cfg)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		if strings.Contains(rendered, "38;5;") {
			t.Fatalf("expected no 256-color escapes in 16-color fallback, got:\n%q", rendered)
		}
		if !strings.Contains(rendered, "\x1b[") {
			t.Fatalf("expected ANSI styling in 16-color fallback, got:\n%q", rendered)
		}
		plain := stripANSI(rendered)
		for _, want := range []string{"# Setext H1", "## Setext H2", "### ATX H3", "#### ATX H4", "##### ATX H5", "###### ATX H6"} {
			if !strings.Contains(plain, want) {
				t.Fatalf("expected depth prefix %q in 16-color fallback, got:\n%q", want, rendered)
			}
		}
	})
}

func TestRenderMarkdown_InlineFormatting_Color16AndNoColor(t *testing.T) {
	t.Parallel()

	src := "Use **bold**, *italic*, ~~old caps~~, `claim_token`, `a  b`, ~~`deprecated_flag`~~, [multi word](https://example.com/guide), [https://same.example](https://same.example), <https://auto.example>, and <placeholder>.\n"

	t.Run("256-color strips inline code backticks and styles emphasis", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Color256: true, Width: 240}
		theme := ui.NewThemeForConfig(cfg)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		if strings.Contains(rendered, "`claim_token`") {
			t.Fatalf("expected backticks stripped around inline code in 256-color mode, got:\n%q", rendered)
		}
		if !strings.Contains(rendered, "38;5;115") {
			t.Fatalf("expected styled inline code with color 115, got:\n%q", rendered)
		}
		if !strings.Contains(rendered, "\x1b[1;97mbold\x1b[m") {
			t.Fatalf("expected ANSI bold styling on **bold**, got:\n%q", rendered)
		}
		if !strings.Contains(rendered, "\x1b[3mitalic\x1b[m") {
			t.Fatalf("expected ANSI italic styling on *italic*, got:\n%q", rendered)
		}
		if !strings.Contains(rendered, ";9m") {
			t.Fatalf("expected ANSI strikethrough styling on ~~old caps~~, got:\n%q", rendered)
		}
		// Inter-word space inside ~~old caps~~ must carry strikethrough (not a bare unstyled space).
		if strings.Contains(rendered, "\x1b[m \x1b[2;9m") {
			t.Fatalf("expected continuous strikethrough across space in ~~old caps~~, got:\n%q", rendered)
		}
		// Inline code inside strikethrough must keep both color 115 and strikethrough (9).
		if !strings.Contains(rendered, "38;5;115;9") {
			t.Fatalf("expected strikethrough preserved on inline code ~~`deprecated_flag`~~, got:\n%q", rendered)
		}
		// Link must carry blue underline (4;34) and continuous styling across space in "multi word".
		if !strings.Contains(rendered, "4;34") {
			t.Fatalf("expected blue underline on links, got:\n%q", rendered)
		}
		if strings.Contains(rendered, "\x1b[m \x1b[4;34") {
			t.Fatalf("expected continuous underline across space in multi-word link label, got:\n%q", rendered)
		}
		plain := stripANSI(rendered)
		if !strings.Contains(plain, "a  b") {
			t.Fatalf("expected consecutive spaces preserved inside inline code `a  b`, got:\n%q", plain)
		}
		if !strings.Contains(plain, "<placeholder>") {
			t.Fatalf("expected literal <placeholder> preserved, got:\n%s", rendered)
		}
		if !strings.Contains(plain, "https://example.com/guide") || strings.Contains(plain, "https://same.example (https://same.example)") {
			t.Fatalf("expected visible link URLs without duplicating identical label/dest, got:\n%q", rendered)
		}
	})

	t.Run("16-color retains inline code backticks", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Color256: false, Width: 200}
		theme := ui.NewThemeForConfig(cfg)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		if !strings.Contains(rendered, "`claim_token`") {
			t.Fatalf("expected backticks retained in 16-color fallback, got:\n%q", rendered)
		}
		if strings.Contains(rendered, "38;5;") {
			t.Fatalf("expected no 256-color escapes in 16-color fallback, got:\n%q", rendered)
		}
	})

	t.Run("NO_COLOR retains inline code backticks and emits no ANSI", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Color256: false, Width: 200}
		theme := ui.NewThemeForConfig(cfg)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		if strings.Contains(rendered, "\x1b[") {
			t.Fatalf("expected no ANSI codes under NO_COLOR, got:\n%q", rendered)
		}
		if !strings.Contains(rendered, "`claim_token`") {
			t.Fatalf("expected backticks retained under NO_COLOR, got:\n%s", rendered)
		}
	})
}

func TestRenderMarkdown_Wrapping_UsesFullTTYWidthAndANSIAwareMeasurement(t *testing.T) {
	t.Parallel()

	t.Run("narrow width clamps wrap floor to 40", func(t *testing.T) {
		t.Parallel()

		// Given
		src := "alpha beta gamma delta epsilon zeta eta theta iota kappa\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 10}
		theme := ui.NewTheme(false)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		lines := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
		if len(lines) != 2 {
			t.Fatalf("expected 2 wrapped lines at clamped 40-col width, got %d:\n%s", len(lines), rendered)
		}
		if lipgloss.Width(lines[0]) > 40 {
			t.Fatalf("expected first line <= 40 cells, got %d: %q", lipgloss.Width(lines[0]), lines[0])
		}
	})

	t.Run("wide TTY uses full width without 96-column cap", func(t *testing.T) {
		t.Parallel()

		// Given: 115-char paragraph should stay on 1 line at Width=140
		src := strings.Repeat("word ", 22) + "end\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 140}
		theme := ui.NewTheme(false)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "  ", "")

		// Then
		lines := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
		if len(lines) != 1 {
			t.Fatalf("expected 1 line on 140-col TTY without 96-col cap, got %d:\n%s", len(lines), rendered)
		}
		if lipgloss.Width(lines[0]) > 140 {
			t.Fatalf("line exceeded 140 cells (%d): %q", lipgloss.Width(lines[0]), lines[0])
		}
	})

	t.Run("ANSI-styled inline spans wrap by visible display width", func(t *testing.T) {
		t.Parallel()

		// Given: many styled tokens whose raw ANSI bytes far exceed 60, but visible width wraps at 60
		src := "Run `nitpicking` with **bold emphasis** and *italic prose* across `claim_token` and **more bold words** to verify accurate display-width wrapping.\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Color256: true, Width: 60}
		theme := ui.NewThemeForConfig(cfg)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "  ", "")

		// Then
		lines := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
		if len(lines) < 3 {
			t.Fatalf("expected wrapped output at 60 cols, got %d lines:\n%s", len(lines), rendered)
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w > 60 {
				t.Fatalf("line %d visible width %d exceeded 60: %q", i, w, line)
			}
			if !strings.HasPrefix(line, "  ") {
				t.Fatalf("line %d missing 2-space basePrefix: %q", i, line)
			}
		}
	})
}

func TestRenderMarkdown_Lists_BulletsOrderedHangingIndentAndTightVsLoose(t *testing.T) {
	t.Parallel()

	t.Run("unordered bullets, ordered markers, nested items, and tasks", func(t *testing.T) {
		t.Parallel()

		// Given
		src := "3. Third\n4. Fourth\n   - Nested bullet\n   - [x] Done task\n   - [ ] Open task\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
		theme := ui.NewTheme(false)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		for _, want := range []string{
			"3. Third",
			"4. Fourth",
			"   • Nested bullet",
			"   • [x] Done task",
			"   • [ ] Open task",
		} {
			if !strings.Contains(rendered, want) {
				t.Fatalf("expected %q in rendered list, got:\n%s", want, rendered)
			}
		}
	})

	t.Run("zero-indexed ordered lists preserve 0. start number", func(t *testing.T) {
		t.Parallel()

		// Given
		src := "0. Zero\n1. One\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
		theme := ui.NewTheme(false)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		if rendered != "0. Zero\n1. One\n" {
			t.Fatalf("expected zero-indexed ordered list preserved, got %q", rendered)
		}
	})

	t.Run("hanging indent aligns wrapped inline-styled lines in color TTY", func(t *testing.T) {
		t.Parallel()

		// Given
		src := "- **Lead:** First bullet item with `inline_code` and enough words to wrap onto a second line.\n10. **Step ten:** Ordered item with `claim_token` and enough words to wrap cleanly.\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Color256: true, Width: 50}
		theme := ui.NewThemeForConfig(cfg)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		lines := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
		for i, line := range lines {
			if w := lipgloss.Width(line); w > 50 {
				t.Fatalf("line %d visible width %d exceeded 50: %q", i, w, line)
			}
		}
		plainLines := strings.Split(strings.TrimSuffix(stripANSI(rendered), "\n"), "\n")
		if len(plainLines) < 4 {
			t.Fatalf("expected wrapped list items, got:\n%s", stripANSI(rendered))
		}
		if !strings.HasPrefix(plainLines[0], "• ") {
			t.Fatalf("expected bullet prefix on line 0, got %q", plainLines[0])
		}
		if !strings.HasPrefix(plainLines[1], "  ") || strings.HasPrefix(plainLines[1], "   ") {
			t.Fatalf("expected exact 2-space hanging indent under styled bullet, got %q", plainLines[1])
		}
		foundTen := false
		for i := range len(plainLines) - 1 {
			if strings.HasPrefix(plainLines[i], "10. ") {
				foundTen = true
				if !strings.HasPrefix(plainLines[i+1], "    ") || strings.HasPrefix(plainLines[i+1], "     ") {
					t.Fatalf("expected exact 4-space hanging indent under styled '10. ', got %q", plainLines[i+1])
				}
			}
		}
		if !foundTen {
			t.Fatalf("expected '10. ' item in rendered output:\n%s", stripANSI(rendered))
		}
	})

	t.Run("tight lists are compact while loose lists keep blank lines", func(t *testing.T) {
		t.Parallel()

		// Given
		tightSrc := "- Alpha\n- Beta\n"
		looseSrc := "- Alpha\n\n- Beta\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
		theme := ui.NewTheme(false)

		// When
		tightOut := ui.RenderMarkdown(tightSrc, cfg, theme, "", "")
		looseOut := ui.RenderMarkdown(looseSrc, cfg, theme, "", "")

		// Then
		if tightOut != "• Alpha\n• Beta\n" {
			t.Fatalf("expected compact tight list, got %q", tightOut)
		}
		if looseOut != "• Alpha\n\n• Beta\n" {
			t.Fatalf("expected blank-separated loose list, got %q", looseOut)
		}
	})
}

func TestRenderMarkdown_BlockquoteAndCodeBlocks(t *testing.T) {
	t.Parallel()

	// Given
	src := "> Quoted `code` and **bold** text\n>\n> Second paragraph\n\n```go\nfmt.Println(\"hi\")\n```\n\n    indented := true\n"
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)

	// When
	rendered := ui.RenderMarkdown(src, cfg, theme, "│ ", "│")

	// Then
	for _, want := range []string{
		"│ > Quoted `code` and bold text",
		"│ > Second paragraph",
		"│   fmt.Println(\"hi\")",
		"│   indented := true",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected %q in rendered output, got:\n%s", want, rendered)
		}
	}
}

func TestRenderMarkdown_GFMTable_RowRulesPaddingAndWidthAwareWrapping(t *testing.T) {
	t.Parallel()

	t.Run("natural-fit table uses bold header, heavy header rule, light body rules, and 1-space padding", func(t *testing.T) {
		t.Parallel()

		// Given
		src := "| Name | Status | Note |\n| :--- | :---: | ---: |\n| αβ | ok | ready |\n| longername | deferred | pending |\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
		theme := ui.NewTheme(false)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "  ", "")

		// Then
		lines := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
		// header + ━ rule + row 1 + ─ rule + row 2 = 5 lines
		if len(lines) != 5 {
			t.Fatalf("expected 5 table lines (header, header rule, row 1, body rule, row 2), got %d:\n%s", len(lines), rendered)
		}
		if !strings.Contains(lines[1], "━━━━━━━━━━━━") {
			t.Fatalf("expected heavy ━ header separator rule with cell padding, got %q", lines[1])
		}
		if !strings.Contains(lines[3], "────────────") {
			t.Fatalf("expected light ─ body separator rule between rows, got %q", lines[3])
		}
		if strings.Contains(rendered, "|") {
			t.Fatalf("expected no vertical pipe borders in aligned table, got:\n%s", rendered)
		}
		// Verify left (:---), center (:---:), and right (---:) alignment on row 1 (lines[2]).
		// Col 0 width=10 ("αβ" left-aligned), Col 1 width=8 ("ok" centered -> 3 spaces left), Col 2 width=7 ("ready" right-aligned -> 2 spaces left).
		if lines[2] != "   αβ               ok         ready" {
			t.Fatalf("expected left/center/right column alignment on row 1, got %q", lines[2])
		}
	})

	t.Run("wide table wraps narrative column to fit 152-col TTY while keeping compact column unwrapped", func(t *testing.T) {
		t.Parallel()

		// Given: NP-x9a4fd reproducer table
		src := strings.Join([]string{
			"| Criterion | Met? | Notes |",
			"| --- | --- | --- |",
			"| Positive and negative cases per category, for merge and combine | Yes | All six categories, run both ways by `runConflictCases` |",
			"| Repeated identical merges give an identical winner | Yes | Operation lists, slot walks and pairs are now ordered; most conflict tests rebuild the report 100 times. Finding 4 notes the unpinned multi-close and multi-delete choice, which is still deterministic |",
		}, "\n") + "\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Color256: true, Width: 152}
		theme := ui.NewThemeForConfig(cfg)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "  ", "")

		// Then
		lines := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
		for i, line := range lines {
			if w := lipgloss.Width(line); w > 152 {
				t.Fatalf("table line %d overflowed 152 cols (%d cells): %q", i, w, line)
			}
			if !strings.HasPrefix(line, "  ") {
				t.Fatalf("table line %d missing 2-space prefix: %q", i, line)
			}
		}
		if !strings.Contains(rendered, "Met?") || !strings.Contains(rendered, "Yes") {
			t.Fatalf("expected compact column kept intact, got:\n%s", rendered)
		}
		// Header + ━ rule + row 1 + ─ rule + multi-line row 2 -> must have > 5 lines (proving Notes wrapped).
		if len(lines) <= 5 {
			t.Fatalf("expected wide narrative Notes column to wrap across multiple lines, got %d lines:\n%s", len(lines), rendered)
		}
		// Compact Met? column should stay at width 4 (6 ━ chars with 1-space padding on each side).
		plainLines := strings.Split(strings.TrimSuffix(stripANSI(rendered), "\n"), "\n")
		if !strings.Contains(plainLines[1], "  ━━━━━━  ") {
			t.Fatalf("expected compact Met? column separator to stay 6 cells wide (4 + 2 padding), got %q", plainLines[1])
		}
		if !strings.Contains(rendered, "38;5;115") {
			t.Fatalf("expected inline code styled inside table cell, got:\n%q", rendered)
		}
		if !strings.Contains(rendered, "38;5;153") {
			t.Fatalf("expected table header styled with color 153, got:\n%q", rendered)
		}
	})

	t.Run("very narrow TTY falls back to stacked key-value records without overflowing", func(t *testing.T) {
		t.Parallel()

		// Given: 6 columns cannot fit in 40 cols (6 * (3 + 2) + 5*2 = 40 -> with 2-space prefix = 38 < 40)
		src := "| C1 | C2 | C3 | C4 | C5 | C6 |\n| --- | --- | --- | --- | --- | --- |\n| alpha | beta | gamma | delta | epsilon | zeta |\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 40}
		theme := ui.NewTheme(false)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "  ", "")

		// Then
		for i, line := range strings.Split(strings.TrimSuffix(rendered, "\n"), "\n") {
			if w := lipgloss.Width(line); w > 40 {
				t.Fatalf("fallback line %d overflowed 40 cols (%d cells): %q", i, w, line)
			}
		}
		if !strings.Contains(rendered, "C1: alpha") || !strings.Contains(rendered, "C6: zeta") {
			t.Fatalf("expected stacked key-value fallback, got:\n%s", rendered)
		}
	})
}

func TestRenderMarkdown_InlineLineBreaks_PreservesSoftAndHardBreaks(t *testing.T) {
	t.Parallel()

	// Given
	src := "Soft one\nSoft two  \nHard spaces\\\nHard backslash\n"
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)

	// When
	rendered := ui.RenderMarkdown(src, cfg, theme, "  ", "")

	// Then
	want := "  Soft one\n  Soft two\n  Hard spaces\n  Hard backslash\n"
	if rendered != want {
		t.Fatalf("expected preserved soft and hard line breaks %q, got %q", want, rendered)
	}
}
