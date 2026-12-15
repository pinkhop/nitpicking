package ui

import (
	"strings"
	"testing"
)

func TestTruncateDisplay_DisabledOrNonPositiveMaxCols_ReturnsOriginal(t *testing.T) {
	t.Parallel()

	// Given
	cases := []struct {
		name    string
		input   string
		maxCols int
		trunc   bool
	}{
		{name: "trunc disabled", input: "hello world", maxCols: 5, trunc: false},
		{name: "zero maxCols", input: "hello world", maxCols: 0, trunc: true},
		{name: "negative maxCols", input: "hello world", maxCols: -3, trunc: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			out, truncated := truncateDisplay(tc.input, tc.maxCols, tc.trunc)

			// Then
			if truncated {
				t.Fatalf("expected truncated=false, got true with %q", out)
			}
			if out != tc.input {
				t.Fatalf("expected %q, got %q", tc.input, out)
			}
		})
	}
}

func TestTruncateDisplay_WithinLimit_ReturnsOriginal(t *testing.T) {
	t.Parallel()

	// Given
	cases := []struct {
		name  string
		input string
		limit int
	}{
		{name: "empty input", input: "", limit: 5},
		{name: "exact rune limit", input: "αβγδε", limit: 5},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			out, truncated := truncateDisplay(tc.input, tc.limit, true)

			// Then
			if truncated {
				t.Fatalf("expected truncated=false, got true (%q)", out)
			}
			if out != tc.input {
				t.Fatalf("expected %q, got %q", tc.input, out)
			}
		})
	}
}

func TestTruncateDisplay_MaxColsOne_ReturnsEllipsis(t *testing.T) {
	t.Parallel()

	// Given
	input := "abcdef"

	// When
	out, truncated := truncateDisplay(input, 1, true)

	// Then
	if !truncated {
		t.Fatal("expected truncated=true")
	}
	if out != "…" {
		t.Fatalf("expected %q, got %q", "…", out)
	}
}

func TestTruncateDisplay_ExceedsLimit_TrimsTrailingSpacesAndAppendsEllipsis(t *testing.T) {
	t.Parallel()

	// Given
	input := "hello   world"

	// When
	out, truncated := truncateDisplay(input, 8, true)

	// Then
	if !truncated {
		t.Fatal("expected truncated=true")
	}
	if out != "hello…" {
		t.Fatalf("expected %q, got %q", "hello…", out)
	}
}

func TestTruncateDisplay_MultiByteUTF8_CountsRunesNotBytes(t *testing.T) {
	t.Parallel()

	// Given
	input := "αβγδεζ"

	// When
	out, truncated := truncateDisplay(input, 4, true)

	// Then
	if !truncated {
		t.Fatal("expected truncated=true")
	}
	if out != "αβγ…" {
		t.Fatalf("expected %q, got %q", "αβγ…", out)
	}
}

func TestHighlightSearchMatch_DisabledThemeOrEmptyQuery_ReturnsUnchanged(t *testing.T) {
	t.Parallel()

	// Given
	text := "Ticket search result"

	t.Run("disabled theme", func(t *testing.T) {
		t.Parallel()

		// When
		out := highlightSearchMatch(text, "search", NewTheme(false))

		// Then
		if out != text {
			t.Fatalf("expected %q, got %q", text, out)
		}
	})

	t.Run("empty query", func(t *testing.T) {
		t.Parallel()

		// When
		out := highlightSearchMatch(text, "", NewTheme(true))

		// Then
		if out != text {
			t.Fatalf("expected %q, got %q", text, out)
		}
	})
	t.Run("empty text", func(t *testing.T) {
		t.Parallel()

		// When
		out := highlightSearchMatch("", "search", NewTheme(true))

		// Then
		if out != "" {
			t.Fatalf("expected empty string, got %q", out)
		}
	})
}

func TestHighlightSearchMatch_NoMatch_ReturnsUnchanged(t *testing.T) {
	t.Parallel()

	// Given
	text := "Ticket search result"
	theme := NewTheme(true)

	// When
	out := highlightSearchMatch(text, "missing", theme)

	// Then
	if out != text {
		t.Fatalf("expected %q, got %q", text, out)
	}
}

func TestHighlightSearchMatch_CaseInsensitiveMatch_HighlightsOriginalCase(t *testing.T) {
	t.Parallel()

	// Given
	text := "Ticket Search Result"
	theme := NewTheme(true)

	// When
	out := highlightSearchMatch(text, "sEaRcH", theme)

	// Then
	want := "Ticket " + theme.S(theme.SearchMatch, "Search") + " Result"
	if out != want {
		t.Fatalf("expected %q, got %q", want, out)
	}
}

func TestHighlightSearchMatch_MultiByteUTF8_HighlightsMatch(t *testing.T) {
	t.Parallel()

	// Given
	text := "Ticket αβγ Search δ"
	theme := NewTheme(true)

	// When
	out := highlightSearchMatch(text, "ΑΒΓ", theme)

	// Then
	want := "Ticket " + theme.S(theme.SearchMatch, "αβγ") + " Search δ"
	if out != want {
		t.Fatalf("expected %q, got %q", want, out)
	}
}

func TestExcerptAroundMatch_EmptyOrWhitespace_ReturnsEmpty(t *testing.T) {
	t.Parallel()

	// Given
	theme := NewTheme(false)

	// When
	out := excerptAroundMatch("   \n\t  ", "query", 40, theme)

	// Then
	if out != "" {
		t.Fatalf("expected empty string, got %q", out)
	}
}

func TestExcerptAroundMatch_NoMatchOrShortText_TruncatesAndHighlights(t *testing.T) {
	t.Parallel()

	t.Run("no match truncates to maxLen", func(t *testing.T) {
		t.Parallel()

		// Given
		text := "alpha   beta\ngamma delta epsilon"
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "zzz", 12, theme)

		// Then
		if out != "alpha beta…" {
			t.Fatalf("expected %q, got %q", "alpha beta…", out)
		}
	})

	t.Run("short matching text highlights without ellipses", func(t *testing.T) {
		t.Parallel()

		// Given
		text := "alpha  beta\ngamma"
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "BETA", 40, theme)

		// Then
		want := "alpha " + theme.S(theme.SearchMatch, "beta") + " gamma"
		if out != want {
			t.Fatalf("expected %q, got %q", want, out)
		}
	})
}

func TestExcerptAroundMatch_MatchNearStart_OmitsLeadingEllipsis(t *testing.T) {
	t.Parallel()

	// Given
	text := "prefix target " + strings.Repeat("word ", 20)
	theme := NewTheme(true)

	// When
	out := excerptAroundMatch(text, "TARGET", 30, theme)

	// Then
	if strings.HasPrefix(out, "…") {
		t.Fatalf("expected no leading ellipsis when match is near start, got %q", out)
	}
	if !strings.HasSuffix(out, "…") {
		t.Fatalf("expected trailing ellipsis for long text, got %q", out)
	}
	if !strings.Contains(out, theme.S(theme.SearchMatch, "target")) {
		t.Fatalf("expected highlighted match in excerpt, got %q", out)
	}
}

func TestExcerptAroundMatch_MatchInMiddle_IncludesBothEllipsesAndHighlights(t *testing.T) {
	t.Parallel()

	// Given
	text := strings.Repeat("lead ", 10) + "Needle" + " " + strings.Repeat("tail ", 10)
	theme := NewTheme(true)

	// When
	out := excerptAroundMatch(text, "needle", 35, theme)

	// Then
	if !strings.HasPrefix(out, "…") || !strings.HasSuffix(out, "…") {
		t.Fatalf("expected both leading and trailing ellipses, got %q", out)
	}
	if !strings.Contains(out, theme.S(theme.SearchMatch, "Needle")) {
		t.Fatalf("expected highlighted match in excerpt, got %q", out)
	}
}

func TestExcerptAroundMatch_MatchNearEnd_IncludesLeadingEllipsisWithoutTrailing(t *testing.T) {
	t.Parallel()

	// Given
	text := strings.Repeat("prefix ", 15) + "finalmatch"
	theme := NewTheme(true)

	// When
	out := excerptAroundMatch(text, "FINALMATCH", 40, theme)

	// Then
	if !strings.HasPrefix(out, "…") {
		t.Fatalf("expected leading ellipsis, got %q", out)
	}
	if strings.HasSuffix(out, "…") {
		t.Fatalf("expected no trailing ellipsis when excerpt reaches end, got %q", out)
	}
	if !strings.Contains(out, theme.S(theme.SearchMatch, "finalmatch")) {
		t.Fatalf("expected highlighted match in excerpt, got %q", out)
	}
}

func TestExcerptAroundMatch_NarrowWidthAndMultiByteUTF8(t *testing.T) {
	t.Parallel()

	t.Run("narrow width with match at start", func(t *testing.T) {
		t.Parallel()

		// Given
		text := "target " + strings.Repeat("word ", 10)
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "TARGET", 10, theme)

		// Then
		if !strings.HasSuffix(out, "…") {
			t.Fatalf("expected trailing ellipsis for narrow excerpt, got %q", out)
		}
		if !strings.Contains(out, theme.S(theme.SearchMatch, "target")) {
			t.Fatalf("expected highlighted match in narrow excerpt, got %q", out)
		}
	})

	t.Run("short multi-byte UTF-8 text", func(t *testing.T) {
		t.Parallel()

		// Given
		text := "αβγδε match ζηθικ"
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "MATCH", 30, theme)

		// Then
		want := "αβγδε " + theme.S(theme.SearchMatch, "match") + " ζηθικ"
		if out != want {
			t.Fatalf("expected %q, got %q", want, out)
		}
	})
}
