package render

import (
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

var ansiRegexp = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string {
	return ansiRegexp.ReplaceAllString(s, "")
}

func TestRenderMarkdown_WordWrappingAndMeasureCap(t *testing.T) {
	t.Parallel()

	t.Run("wraps at word boundaries within 60-col width and preserves section indent", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "Viewing multi-line or multi-paragraph ticket fields in nitpicking is currently hard to read in interactive terminals without proper wrapping."
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 60, pal)

		// Then:
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if len(lines) < 3 {
			t.Fatalf("expected at least 3 wrapped lines, got %d:\n%s", len(lines), out)
		}
		for i, line := range lines {
			if !strings.HasPrefix(line, "  ") {
				t.Errorf("line %d missing 2-space indent: %q", i, line)
			}
			if w := DisplayWidth(line); w > 60 {
				t.Errorf("line %d exceeds 60 cells (width=%d): %q", i, w, line)
			}
		}
		// Ensure no mid-word splits occurred.
		rejoined := strings.Join(func() []string {
			trimmed := make([]string, len(lines))
			for i, l := range lines {
				trimmed[i] = strings.TrimSpace(l)
			}
			return trimmed
		}(), " ")
		if diff := cmp.Diff(src, rejoined); diff != "" {
			t.Errorf("wrapped text altered words (-want +got):\n%s", diff)
		}
	})

	t.Run("caps prose measure at 96 columns on wide 140-col terminal", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := strings.Repeat("word ", 40) + "end."
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 140, pal)

		// Then:
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if len(lines) < 2 {
			t.Fatalf("expected wrapping at 96-col cap on 140-col terminal, got:\n%s", out)
		}
		for i, line := range lines {
			if w := DisplayWidth(line); w > maxProseWidth {
				t.Errorf("line %d exceeded maxProseWidth=%d (width=%d): %q", i, maxProseWidth, w, line)
			}
		}
	})

	t.Run("preserves single line breaks inside paragraphs", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "key_one: alpha\nkey_two: beta\nkey_three: gamma"
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 80, pal)

		// Then:
		want := "  key_one: alpha\n  key_two: beta\n  key_three: gamma\n"
		if diff := cmp.Diff(want, out); diff != "" {
			t.Errorf("single line breaks not preserved (-want +got):\n%s", diff)
		}
	})
}

func TestRenderMarkdown_ListsAndTaskLists(t *testing.T) {
	t.Parallel()

	t.Run("bulleted list uses hanging indent aligned with item text", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "- First bullet item that is long enough to wrap cleanly onto a second continuation line\n* Second bullet item"
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 50, pal)

		// Then:
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if len(lines) < 3 {
			t.Fatalf("expected wrapped list lines, got:\n%s", out)
		}
		if !strings.HasPrefix(lines[0], "  • First bullet") {
			t.Errorf("unexpected first line: %q", lines[0])
		}
		// Continuation line must align with "First" (2 section spaces + 2 marker cells = 4 spaces).
		if !strings.HasPrefix(lines[1], "    ") {
			t.Errorf("continuation line missing 4-space hanging indent: %q", lines[1])
		}
		for i, l := range lines {
			if w := DisplayWidth(l); w > 50 {
				t.Errorf("line %d exceeds 50 cells (%d): %q", i, w, l)
			}
		}
	})

	t.Run("ordered list aligns hanging indent with marker width including multi-digit", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "1. First ordered item that wraps onto a continuation line\n\n---\n\n10. Tenth ordered item that also wraps cleanly onto another line"
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 45, pal)

		// Then:
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		var cont1, cont10 string
		for i, l := range lines {
			if strings.HasPrefix(l, "  1. ") && i+1 < len(lines) {
				cont1 = lines[i+1]
			}
			if strings.HasPrefix(l, "  10. ") && i+1 < len(lines) {
				cont10 = lines[i+1]
			}
		}
		if !strings.HasPrefix(cont1, "     ") { // 2 + len("1. ") = 5
			t.Errorf("1. continuation expected 5 leading spaces, got %q", cont1)
		}
		if !strings.HasPrefix(cont10, "      ") { // 2 + len("10. ") = 6
			t.Errorf("10. continuation expected 6 leading spaces, got %q", cont10)
		}
	})

	t.Run("nested lists and multi-paragraph items preserve cumulative indent", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "- Outer item\n\n  Second paragraph in outer item that wraps\n  - Nested child item that wraps onto a second line"
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 40, pal)

		// Then:
		if !strings.Contains(out, "    Second paragraph") {
			t.Errorf("expected 4-space indented second paragraph in:\n%s", out)
		}
		if !strings.Contains(out, "    • Nested child") {
			t.Errorf("expected nested bullet at 4-space indent in:\n%s", out)
		}
		if !strings.Contains(out, "\n      ") {
			t.Errorf("expected 6-space hanging indent for nested child continuation in:\n%s", out)
		}
	})

	t.Run("task list renders checkboxes with hanging indent", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "- [ ] Unchecked task item that wraps cleanly\n- [x] Checked task item"
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 36, pal)

		// Then:
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if !strings.HasPrefix(lines[0], "  [ ] Unchecked") {
			t.Errorf("expected unchecked task line, got %q", lines[0])
		}
		if !strings.HasPrefix(lines[1], "      ") { // 2 + len("[ ] ") = 6
			t.Errorf("expected 6-space hanging indent for task continuation, got %q", lines[1])
		}
		if !strings.Contains(out, "  [x] Checked task item") {
			t.Errorf("expected checked task item in:\n%s", out)
		}
	})
}

func TestRenderMarkdown_GFMConstructs(t *testing.T) {
	t.Parallel()

	t.Run("headings, emphasis, inline code, and strikethrough render with ANSI and degrade cleanly", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "### Section Title\n\nText with **bold**, *italic*, ~~old~~, and `inline_code`."

		// When:
		ansiOut := RenderMarkdown(src, "  ", 80, NewPalette(ColorANSI))
		plainOut := RenderMarkdown(src, "  ", 80, NewPalette(ColorNone))

		// Then:
		if !strings.Contains(ansiOut, "\x1b[1m") || !strings.Contains(ansiOut, "\x1b[3m") || !strings.Contains(ansiOut, "\x1b[9m") {
			t.Errorf("expected bold/italic/strikethrough ANSI codes in:\n%q", ansiOut)
		}
		if !strings.Contains(ansiOut, "inline_code") {
			t.Errorf("missing inline_code in:\n%q", ansiOut)
		}
		if strings.Contains(plainOut, "\x1b[") {
			t.Errorf("ColorNone emitted ANSI escapes:\n%q", plainOut)
		}
		if !strings.Contains(plainOut, "`inline_code`") {
			t.Errorf("ColorNone should preserve backticks around inline code:\n%s", plainOut)
		}
		if !strings.Contains(stripANSI(ansiOut), "Section Title") {
			t.Errorf("missing heading text in:\n%s", ansiOut)
		}
	})

	t.Run("fenced and indented code blocks preserve content verbatim without wrapping", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "```go\nfunc longExample() string { return \"this line is intentionally longer than 40 columns\" }\n```\n\n    indented_code_line := true"
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 40, pal)

		// Then:
		if !strings.Contains(out, `func longExample() string { return "this line is intentionally longer than 40 columns" }`) {
			t.Errorf("code block line was wrapped or altered:\n%s", out)
		}
		if !strings.Contains(out, "indented_code_line := true") {
			t.Errorf("indented code block missing:\n%s", out)
		}
	})

	t.Run("blockquotes and thematic breaks render cleanly", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "> Quoted prose that wraps cleanly inside a narrow terminal viewport\n\n---"
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 45, pal)

		// Then:
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if len(lines) < 3 {
			t.Fatalf("expected wrapped blockquote + thematic break, got:\n%s", out)
		}
		if !strings.HasPrefix(lines[0], "  │ ") || !strings.HasPrefix(lines[1], "  │ ") {
			t.Errorf("blockquote lines missing │ prefix:\n%s", out)
		}
		if !strings.Contains(out, "───") {
			t.Errorf("expected thematic break rule in:\n%s", out)
		}
	})

	t.Run("GFM tables align columns and wrap narrow tables without dropping content", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "| Command | Behavior |\n| --- | --- |\n| `ticket show` | Renders wrapped GFM on a TTY and verbatim UTF-8 when piped |"
		pal := NewPalette(ColorNone)

		// When:
		wideOut := RenderMarkdown(src, "  ", 100, pal)
		narrowOut := RenderMarkdown(src, "  ", 46, pal)

		// Then:
		if !strings.Contains(wideOut, "Command") || !strings.Contains(wideOut, "───") || !strings.Contains(wideOut, "Renders wrapped GFM") {
			t.Errorf("wide table missing content:\n%s", wideOut)
		}
		for i, line := range strings.Split(strings.TrimSuffix(narrowOut, "\n"), "\n") {
			if w := DisplayWidth(line); w > 46 {
				t.Errorf("narrow table line %d exceeds 46 cells (%d): %q", i, w, line)
			}
		}
		if !strings.Contains(narrowOut, "verbatim") || !strings.Contains(narrowOut, "piped") {
			t.Errorf("narrow table dropped content:\n%s", narrowOut)
		}
	})
}

func TestRenderMarkdown_LinksHTMLAndEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("links show text and URL while autolinks avoid duplication", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "Read [the spec](https://example.com/spec) and https://example.com/auto.\n\n![logo](https://example.com/logo.png)"
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 120, pal)

		// Then:
		if !strings.Contains(out, "the spec (https://example.com/spec)") {
			t.Errorf("expected link text and URL in:\n%s", out)
		}
		if strings.Contains(out, "https://example.com/auto (https://example.com/auto)") {
			t.Errorf("autolink URL was duplicated in:\n%s", out)
		}
		if !strings.Contains(out, "https://example.com/auto") {
			t.Errorf("autolink URL missing in:\n%s", out)
		}
		if !strings.Contains(out, "logo (https://example.com/logo.png)") {
			t.Errorf("image alt/URL missing in:\n%s", out)
		}
	})

	t.Run("raw HTML placeholders and HTML blocks are emitted verbatim", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "Pass `--ticket <ticket_id>` and `--children <delete|detach|dangling>`.\n\n<details><summary>Raw block</summary></details>"
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 90, pal)

		// Then:
		for _, want := range []string{"<ticket_id>", "<delete|detach|dangling>", "<details><summary>Raw block</summary></details>"} {
			if !strings.Contains(out, want) {
				t.Errorf("raw HTML %q was stripped or altered:\n%s", want, out)
			}
		}
	})

	t.Run("handles empty input, CRLF, wide runes, and overlong tokens without panic", func(t *testing.T) {
		t.Parallel()
		// Given:
		pal := NewPalette(Color16)
		longURL := "https://example.com/" + strings.Repeat("a", 80)

		// When:
		emptyOut := RenderMarkdown("", "  ", 80, pal)
		crlfOut := RenderMarkdown("Line 1\r\nLine 2\r\n", "  ", 80, pal)
		wideOut := RenderMarkdown("日本語テスト 🎉 "+longURL, "  ", 40, pal)

		// Then:
		if emptyOut != "" {
			t.Errorf("expected empty output for empty input, got %q", emptyOut)
		}
		if strings.Contains(crlfOut, "\r") {
			t.Errorf("CR leaked into output: %q", crlfOut)
		}
		if !strings.Contains(stripANSI(wideOut), longURL) {
			t.Errorf("overlong token was broken or dropped:\n%s", wideOut)
		}
	})

	t.Run("writeProseBlock is verbatim in ModePiped and wrapped GFM in ModeTTY", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "Long **bold** line " + strings.Repeat("word ", 20) + "with <placeholder>."

		// When:
		var piped, tty strings.Builder
		writeProseBlock(&piped, ModePiped, src, "  ", 50, NewPalette(ColorNone))
		writeProseBlock(&tty, ModeTTY, src, "  ", 50, NewPalette(ColorANSI))

		// Then:
		if diff := cmp.Diff("  "+src+"\n", piped.String()); diff != "" {
			t.Errorf("piped output should be verbatim (-want +got):\n%s", diff)
		}
		if !strings.Contains(tty.String(), "\x1b[1mbold\x1b[0m") {
			t.Errorf("TTY output should render bold GFM:\n%q", tty.String())
		}
		if !strings.Contains(stripANSI(tty.String()), "<placeholder>") {
			t.Errorf("TTY output dropped <placeholder>:\n%s", tty.String())
		}
		for i, line := range strings.Split(strings.TrimSuffix(stripANSI(tty.String()), "\n"), "\n") {
			if w := DisplayWidth(line); w > 50 {
				t.Errorf("TTY line %d exceeded 50 cells (%d): %q", i, w, line)
			}
		}
	})
}

func TestRenderMarkdown_BlockSeparation(t *testing.T) {
	t.Parallel()

	assertCleanSeparators := func(t *testing.T, out string) {
		t.Helper()
		if strings.HasPrefix(out, "\n") {
			t.Errorf("unexpected leading blank line in:\n%q", out)
		}
		if strings.HasSuffix(out, "\n\n") {
			t.Errorf("unexpected trailing blank line in:\n%q", out)
		}
		if strings.Contains(out, "\n\n\n") {
			t.Errorf("unexpected duplicate consecutive blank lines in:\n%q", out)
		}
		for i, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
			if strings.HasSuffix(line, " ") {
				t.Errorf("line %d has trailing space (raw): %q", i, line)
			}
			if strings.HasSuffix(stripANSI(line), " ") {
				t.Errorf("line %d has trailing space (stripped): %q", i, line)
			}
		}
	}

	t.Run("separates all adjacent GFM block types with a single blank line", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := strings.Join([]string{
			"### Heading",
			"",
			"First paragraph.",
			"",
			"Second paragraph.",
			"",
			"- Bullet one",
			"- Bullet two",
			"",
			"1. Ordered one",
			"2. Ordered two",
			"",
			"- [ ] Task one",
			"",
			"> Blockquote text",
			"",
			"```go",
			"x := 1",
			"```",
			"",
			"    indented := 2",
			"",
			"| ColA | ColB |",
			"| --- | --- |",
			"| v1 | v2 |",
			"",
			"---",
			"",
			"<div>html</div>",
		}, "\n")
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 80, pal)

		// Then:
		assertCleanSeparators(t, out)
		wantFragments := []string{
			"  Heading\n\n  First paragraph.",
			"  First paragraph.\n\n  Second paragraph.",
			"  Second paragraph.\n\n  • Bullet one\n  • Bullet two\n\n  1. Ordered one",
			"  2. Ordered two\n\n  [ ] Task one\n\n  │ Blockquote text",
			"  │ Blockquote text\n\n  │ x := 1\n\n  │ indented := 2",
			"  │ indented := 2\n\n  ColA  ColB",
			"  v1    v2\n\n  ───",
			"───\n\n  <div>html</div>\n",
		}
		for _, frag := range wantFragments {
			if !strings.Contains(out, frag) {
				t.Errorf("missing expected block separation %q in:\n%s", frag, out)
			}
		}
	})

	t.Run("keeps tight lists compact while separating from adjacent blocks", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "Intro paragraph.\n\n- Item A\n  - Nested A1\n  - Nested A2\n- Item B\n\nOutro paragraph."
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 80, pal)

		// Then:
		assertCleanSeparators(t, out)
		want := "  Intro paragraph.\n\n  • Item A\n    • Nested A1\n    • Nested A2\n  • Item B\n\n  Outro paragraph.\n"
		if diff := cmp.Diff(want, out); diff != "" {
			t.Errorf("tight list separation mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("separates multi-block blockquotes and loose list items without trailing spaces", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := strings.Join([]string{
			"> First quote paragraph.",
			">",
			"> Second quote paragraph.",
			">",
			"> - Quoted bullet 1",
			"> - Quoted bullet 2",
			"",
			"- First loose item",
			"",
			"  Second paragraph in first item.",
			"",
			"  ```",
			"  line1",
			"",
			"  line3",
			"  ```",
			"",
			"- Second loose item",
		}, "\n")

		for _, mode := range []ColorMode{ColorNone, Color16, ColorANSI} {
			out := RenderMarkdown(src, "  ", 80, NewPalette(mode))
			assertCleanSeparators(t, out)

			stripped := stripANSI(out)
			want := strings.Join([]string{
				"  │ First quote paragraph.",
				"  │",
				"  │ Second quote paragraph.",
				"  │",
				"  │ • Quoted bullet 1",
				"  │ • Quoted bullet 2",
				"",
				"  • First loose item",
				"",
				"    Second paragraph in first item.",
				"",
				"    │ line1",
				"    │",
				"    │ line3",
				"",
				"  • Second loose item",
				"",
			}, "\n")
			if diff := cmp.Diff(want, stripped); diff != "" {
				t.Errorf("mode %v container block separation mismatch (-want +got):\n%s", mode, diff)
			}
		}
	})

	t.Run("avoids leading, trailing, or duplicate blank lines around empty blocks", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := ">\n\nFirst visible paragraph.\n\n```\n```\n\n### Trailing Heading\n\n>"
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 80, pal)

		// Then:
		assertCleanSeparators(t, out)
		want := "  First visible paragraph.\n\n  Trailing Heading\n"
		if diff := cmp.Diff(want, out); diff != "" {
			t.Errorf("empty block handling mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("renders NP-6r79b description structure with clean vertical rhythm", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := strings.Join([]string{
			"### Why",
			"",
			"Viewing multi-line fields is hard.",
			"",
			"### What",
			"",
			"Concretely:",
			"",
			"- First bullet.",
			"- Second bullet.",
			"",
			"Type note: Filed as P1.",
			"",
			"### Suggested Approach",
			"",
			"> Note: Advisory only.",
		}, "\n")
		pal := NewPalette(ColorNone)

		// When:
		out := RenderMarkdown(src, "  ", 80, pal)

		// Then:
		assertCleanSeparators(t, out)
		want := strings.Join([]string{
			"  Why",
			"",
			"  Viewing multi-line fields is hard.",
			"",
			"  What",
			"",
			"  Concretely:",
			"",
			"  • First bullet.",
			"  • Second bullet.",
			"",
			"  Type note: Filed as P1.",
			"",
			"  Suggested Approach",
			"",
			"  │ Note: Advisory only.",
			"",
		}, "\n")
		if diff := cmp.Diff(want, out); diff != "" {
			t.Errorf("NP-6r79b structure mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("trims trailing spaces on empty HTML lines, empty headings/tasks, and sparse table rows", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := strings.Join([]string{
			"> <!--",
			">",
			"> -->",
			"",
			"###",
			"",
			"- [ ]",
			"",
			"| A | B |",
			"| --- | --- |",
			"| 1 | |",
		}, "\n")

		// When / Then:
		for _, mode := range []ColorMode{ColorNone, ColorANSI} {
			out := RenderMarkdown(src, "  ", 80, NewPalette(mode))
			assertCleanSeparators(t, out)
		}
	})
}

func TestRenderMarkdown_TableInlineStylingAndCodeSpans(t *testing.T) {
	t.Parallel()

	t.Run("preserves bold headers, inline styles, and cyan code spans on ColorANSI and Color16", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "| Command | Behavior |\n| --- | --- |\n| `code_token` | **bold** *italic* ~~strike~~ [link text](https://example.com) |"
		modes := []struct {
			name     string
			mode     ColorMode
			wantCyan string
		}{
			{name: "ColorANSI", mode: ColorANSI, wantCyan: "\x1b[38;5;80mcode_token\x1b[0m"},
			{name: "Color16", mode: Color16, wantCyan: "\x1b[36mcode_token\x1b[0m"},
		}

		for _, tc := range modes {
			// When:
			out := RenderMarkdown(src, "  ", 120, NewPalette(tc.mode))

			// Then:
			if !strings.Contains(out, "\x1b[1mCommand\x1b[0m") {
				t.Errorf("%s: header not bold in:\n%q", tc.name, out)
			}
			if !strings.Contains(out, tc.wantCyan) {
				t.Errorf("%s: inline code missing cyan styling (%q) in:\n%q", tc.name, tc.wantCyan, out)
			}
			for _, wantANSI := range []string{"\x1b[1mbold\x1b[0m", "\x1b[3mitalic\x1b[0m", "\x1b[9mstrike\x1b[0m", "\x1b[4mlink text\x1b[0m"} {
				if !strings.Contains(out, wantANSI) {
					t.Errorf("%s: missing styled cell content %q in:\n%q", tc.name, wantANSI, out)
				}
			}
			stripped := stripANSI(out)
			lines := strings.Split(strings.TrimSuffix(stripped, "\n"), "\n")
			if len(lines) < 3 {
				t.Fatalf("%s: expected 3 table lines, got %d:\n%s", tc.name, len(lines), stripped)
			}
			col1Hdr := strings.Index(lines[0], "Behavior")
			col1Row := strings.Index(lines[2], "bold")
			if col1Hdr != col1Row || col1Hdr <= 0 {
				t.Errorf("%s: table columns misaligned (hdr=%d, row=%d):\n%s", tc.name, col1Hdr, col1Row, stripped)
			}
		}
	})

	t.Run("retains literal backticks and emits zero ANSI escapes under ColorNone", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "| Command | Notes |\n| --- | --- |\n| `code_token` | **bold** |"

		// When:
		out := RenderMarkdown(src, "  ", 100, NewPalette(ColorNone))

		// Then:
		if strings.Contains(out, "\x1b[") {
			t.Errorf("ColorNone emitted ANSI escapes:\n%q", out)
		}
		if !strings.Contains(out, "`code_token`") {
			t.Errorf("ColorNone dropped backticks around inline code:\n%s", out)
		}
	})
}

func TestRenderMarkdown_StyledIndentPrefixWidth(t *testing.T) {
	t.Parallel()

	t.Run("dimmed and 256-color rail prefixes match unstyled prefix of equal visible width", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := strings.Join([]string{
			"This paragraph should wrap at the exact same word boundaries regardless of ANSI escapes in the prefix.",
			"",
			"---",
			"",
			"| ColA | ColB |",
			"| --- | --- |",
			"| alpha beta | gamma delta epsilon zeta |",
		}, "\n")
		plainPrefix := "│  "
		dimPrefix := NewPalette(ColorANSI).Dim("│") + "  "
		grayPrefix := NewPalette(ColorANSI).Gray("│") + "  "

		// When:
		want := RenderMarkdown(src, plainPrefix, 50, NewPalette(ColorNone))
		gotDim := RenderMarkdown(src, dimPrefix, 50, NewPalette(ColorNone))
		gotGray := RenderMarkdown(src, grayPrefix, 50, NewPalette(ColorNone))

		// Then:
		for _, res := range []struct {
			name string
			out  string
		}{
			{name: "dim", out: gotDim},
			{name: "gray256", out: gotGray},
		} {
			stripped := stripANSI(res.out)
			if diff := cmp.Diff(want, stripped); diff != "" {
				t.Errorf("%s prefix altered layout (-want +got):\n%s", res.name, diff)
			}
			for i, line := range strings.Split(strings.TrimSuffix(stripped, "\n"), "\n") {
				if w := DisplayWidth(line); w > 50 {
					t.Errorf("%s line %d exceeds 50 cells (%d): %q", res.name, i, w, line)
				}
				if strings.HasSuffix(line, " ") {
					t.Errorf("%s line %d has trailing space: %q", res.name, i, line)
				}
			}
		}
	})
}

func TestRenderMarkdown_MultiWordStyledSpans(t *testing.T) {
	t.Parallel()

	t.Run("styles spaces continuously inside strikethrough, links, and nested spans without leaking outside", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "~~word one two~~ and [word one two](https://example.com) and ~~first~~ ~~second~~ and [**bold** link text](https://example.com/2)."

		for _, mode := range []ColorMode{ColorANSI, Color16} {
			// When:
			out := RenderMarkdown(src, "  ", 200, NewPalette(mode))

			// Then:
			if !strings.Contains(out, "\x1b[9mword one two\x1b[0m") {
				t.Errorf("mode %v: expected continuous strikethrough across spaces in:\n%q", mode, out)
			}
			if !strings.Contains(out, "\x1b[4mword one two\x1b[0m \x1b[2m(https://example.com)\x1b[0m") {
				t.Errorf("mode %v: expected continuous underline with unstyled space before URL in:\n%q", mode, out)
			}
			if !strings.Contains(out, "\x1b[9mfirst\x1b[0m \x1b[9msecond\x1b[0m") {
				t.Errorf("mode %v: expected unstyled space between separate strikethrough spans in:\n%q", mode, out)
			}
			if !strings.Contains(out, "\x1b[1m\x1b[4mbold\x1b[0m\x1b[0m\x1b[4m link text\x1b[0m") {
				t.Errorf("mode %v: expected continuous underline on space after nested bold in:\n%q", mode, out)
			}
		}
	})

	t.Run("wrapped multi-word styled span closes style at EOL without trailing spaces", func(t *testing.T) {
		t.Parallel()
		// Given:
		src := "~~alpha beta gamma delta epsilon~~"

		// When:
		out := RenderMarkdown(src, "  ", 22, NewPalette(ColorANSI))

		// Then:
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if len(lines) < 2 {
			t.Fatalf("expected wrapped lines, got:\n%q", out)
		}
		for i, line := range lines {
			if strings.HasSuffix(stripANSI(line), " ") {
				t.Errorf("line %d has trailing space: %q", i, line)
			}
			if !strings.HasPrefix(line, "  \x1b[9m") || !strings.HasSuffix(line, "\x1b[0m") {
				t.Errorf("line %d should open and close strikethrough cleanly: %q", i, line)
			}
		}
	})
}

func TestRenderMarkdown_MultilineInlineCodeSpans(t *testing.T) {
	t.Parallel()

	t.Run("preserves spaces at soft line breaks and CRLF inside inline code spans", func(t *testing.T) {
		t.Parallel()
		// Given:
		cases := []struct {
			name string
			src  string
			want string
		}{
			{name: "two lines LF", src: "Run `foo\nbar` now.", want: "  Run `foo bar` now.\n"},
			{name: "two lines CRLF", src: "Run `foo\r\nbar` now.", want: "  Run `foo bar` now.\n"},
			{name: "three lines", src: "Run `foo\nbar\nbaz` now.", want: "  Run `foo bar baz` now.\n"},
			{name: "inside blockquote", src: "> Run `foo\n> bar` now.", want: "  │ Run `foo bar` now.\n"},
		}

		for _, tc := range cases {
			// When:
			plain := RenderMarkdown(tc.src, "  ", 80, NewPalette(ColorNone))
			ansi := RenderMarkdown(tc.src, "  ", 80, NewPalette(ColorANSI))

			// Then:
			if diff := cmp.Diff(tc.want, plain); diff != "" {
				t.Errorf("%s plain mismatch (-want +got):\n%s", tc.name, diff)
			}
			if !strings.Contains(ansi, "\x1b[38;5;80mfoo bar") {
				t.Errorf("%s ANSI missing cyan code span:\n%q", tc.name, ansi)
			}
		}
	})
}
