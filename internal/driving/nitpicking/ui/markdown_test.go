package ui_test

import (
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
)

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

func TestRenderMarkdown_HeadingAndHorizontalRule_PlainAndColored(t *testing.T) {
	t.Parallel()

	t.Run("plain", func(t *testing.T) {
		t.Parallel()

		// Given
		src := "# Title\n\n---\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
		theme := ui.NewTheme(false)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		if !strings.Contains(rendered, "Title") {
			t.Fatalf("expected heading text in output, got:\n%s", rendered)
		}
		if !strings.Contains(rendered, strings.Repeat("─", 40)) {
			t.Fatalf("expected 40-char horizontal rule, got:\n%s", rendered)
		}
		if strings.Contains(rendered, "\x1b[") {
			t.Fatalf("expected no ANSI codes in plain output, got:\n%s", rendered)
		}
	})

	t.Run("colored", func(t *testing.T) {
		t.Parallel()

		// Given
		src := "## Section\n\n---\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Width: 80}
		theme := ui.NewTheme(true)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		if !strings.Contains(rendered, "Section") {
			t.Fatalf("expected heading text in output, got:\n%s", rendered)
		}
		if !strings.Contains(rendered, "\x1b[") {
			t.Fatalf("expected ANSI styling in colored output, got:\n%s", rendered)
		}
		if !strings.Contains(rendered, strings.Repeat("─", 40)) {
			t.Fatalf("expected 40-char horizontal rule, got:\n%s", rendered)
		}
	})
}

func TestRenderMarkdown_GFMTable_AlignsColumnsAndDrawsSeparator(t *testing.T) {
	t.Parallel()

	// Given
	src := "| Name | Status | Note |\n| :--- | :---: | ---: |\n| αβ | ok | ready |\n| longername | deferred | pending |\n"
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 80}
	theme := ui.NewTheme(false)

	// When
	rendered := ui.RenderMarkdown(src, cfg, theme, "  ", "")

	// Then
	lines := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 table lines (header, separator, 2 rows), got %d:\n%s", len(lines), rendered)
	}
	if !strings.Contains(lines[0], "Name        Status    Note") {
		t.Fatalf("expected aligned header columns, got %q", lines[0])
	}
	if !strings.Contains(lines[1], "──────────  ────────  ───────") {
		t.Fatalf("expected separator matching max rune widths, got %q", lines[1])
	}
	if !strings.Contains(lines[2], "αβ          ok        ready") {
		t.Fatalf("expected multi-byte rune column alignment, got %q", lines[2])
	}
}

func TestRenderMarkdown_CodeBlocks_RendersFencedAndIndented(t *testing.T) {
	t.Parallel()

	// Given
	src := "```go\nfmt.Println(\"hi\")\n```\n\n    indented := true\n"
	cfg := ui.DisplayConfig{IsTTY: true, Color: true, Width: 80}
	theme := ui.NewTheme(true)

	// When
	rendered := ui.RenderMarkdown(src, cfg, theme, "  ", "")

	// Then
	if !strings.Contains(rendered, "fmt.Println(\"hi\")") {
		t.Fatalf("expected fenced code block content, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "indented := true") {
		t.Fatalf("expected indented code block content, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "\x1b[") {
		t.Fatalf("expected ANSI styling on code blocks, got:\n%s", rendered)
	}
}

func TestRenderMarkdown_Lists_RendersOrderedUnorderedNestedAndTasks(t *testing.T) {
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
		"   - Nested bullet",
		"   - [x] Done task",
		"   - [ ] Open task",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected %q in rendered list, got:\n%s", want, rendered)
		}
	}
}

func TestRenderMarkdown_BlockquoteAndInlineFormatting_RendersQuotesCodeSpanLinksAndRawHTML(t *testing.T) {
	t.Parallel()

	// Given
	src := "> Quoted `code` and **bold** text\n>\n> With [guide](https://example.com/guide), [https://same.example](https://same.example), <https://auto.example>, and <placeholder>\n"
	cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 96}
	theme := ui.NewTheme(false)

	// When
	rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

	// Then
	for _, want := range []string{
		"│ Quoted `code` and bold text",
		"│ With guide (https://example.com/guide)",
		"https://same.example",
		"https://auto.example",
		"<placeholder>",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected %q in rendered blockquote, got:\n%s", want, rendered)
		}
	}
	if strings.Contains(rendered, "https://same.example (https://same.example)") {
		t.Fatalf("expected duplicate link destination to be omitted when label equals dest, got:\n%s", rendered)
	}
}

func TestRenderMarkdown_Wrapping_ClampsNarrowAndWideWidths(t *testing.T) {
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
		if len([]rune(lines[0])) > 40 {
			t.Fatalf("expected first line <= 40 runes, got %d: %q", len([]rune(lines[0])), lines[0])
		}
	})

	t.Run("wide width caps wrap ceiling at 96", func(t *testing.T) {
		t.Parallel()

		// Given
		src := strings.Repeat("word ", 25) + "\n"
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Width: 200}
		theme := ui.NewTheme(false)

		// When
		rendered := ui.RenderMarkdown(src, cfg, theme, "", "")

		// Then
		lines := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
		if len(lines) < 2 {
			t.Fatalf("expected wrapping at 96-col cap even when terminal width is 200, got:\n%s", rendered)
		}
		for i, line := range lines {
			if len([]rune(line)) > 96 {
				t.Fatalf("line %d exceeded 96-col cap (%d runes): %q", i, len([]rune(line)), line)
			}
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
