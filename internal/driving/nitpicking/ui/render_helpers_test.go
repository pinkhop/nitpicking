package ui

import (
	"strings"
	"testing"
	"unicode/utf8"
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

func TestHighlightSearchMatch_CaseFoldByteLengthChange_HighlightsWithoutPanic(t *testing.T) {
	t.Parallel()

	theme := NewTheme(true)
	cases := []struct {
		name  string
		text  string
		query string
		want  string
	}{
		{
			name:  "dotted capital I before match",
			text:  "İİİ target end",
			query: "target",
			want:  "İİİ " + theme.S(theme.SearchMatch, "target") + " end",
		},
		{
			name:  "dotted capital I inside match",
			text:  "prefix İsmail suffix",
			query: "ismail",
			want:  "prefix " + theme.S(theme.SearchMatch, "İsmail") + " suffix",
		},
		{
			name:  "kelvin sign before and inside match",
			text:  "KK Kelvin scale",
			query: "kelvin",
			want:  "KK " + theme.S(theme.SearchMatch, "Kelvin") + " scale",
		},
		{
			name:  "capital A with stroke grows on lowercase without panic",
			text:  "ȺȺȺa",
			query: "a",
			want:  "ȺȺȺ" + theme.S(theme.SearchMatch, "a"),
		},
		{
			name:  "query with capital A with stroke matches lowercase",
			text:  "prefix ⱥ suffix",
			query: "Ⱥ",
			want:  "prefix " + theme.S(theme.SearchMatch, "ⱥ") + " suffix",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			out := highlightSearchMatch(tc.text, tc.query, theme)

			// Then
			if !utf8.ValidString(out) {
				t.Fatalf("expected valid UTF-8, got %q", out)
			}
			if out != tc.want {
				t.Fatalf("expected %q, got %q", tc.want, out)
			}
		})
	}
}

func TestExcerptAroundMatch_NarrowWidthLateMatch_IncludesHighlightedMatch(t *testing.T) {
	t.Parallel()

	t.Run("maxLen 15 with match past byte 40", func(t *testing.T) {
		t.Parallel()

		// Given
		text := strings.Repeat("alpha ", 9) + "target " + strings.Repeat("omega ", 6)
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "TARGET", 15, theme)

		// Then
		if !utf8.ValidString(out) {
			t.Fatalf("expected valid UTF-8, got %q", out)
		}
		if !strings.HasPrefix(out, "…") || !strings.HasSuffix(out, "…") {
			t.Fatalf("expected both leading and trailing ellipses, got %q", out)
		}
		if !strings.Contains(out, theme.S(theme.SearchMatch, "target")) {
			t.Fatalf("expected highlighted match in narrow excerpt, got %q", out)
		}
	})

	t.Run("maxLen equals match length", func(t *testing.T) {
		t.Parallel()

		// Given
		text := strings.Repeat("lead ", 10) + "target" + strings.Repeat(" tail", 10)
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "target", 6, theme)

		// Then
		want := "…" + theme.S(theme.SearchMatch, "target") + "…"
		if out != want {
			t.Fatalf("expected %q, got %q", want, out)
		}
	})

	t.Run("maxLen shorter than match length", func(t *testing.T) {
		t.Parallel()

		// Given
		text := strings.Repeat("lead ", 10) + "longtarget" + strings.Repeat(" tail", 10)
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "longtarget", 4, theme)

		// Then
		if !utf8.ValidString(out) {
			t.Fatalf("expected valid UTF-8, got %q", out)
		}
		if out != "…long…" {
			t.Fatalf("expected %q, got %q", "…long…", out)
		}
	})

	t.Run("narrow width with match at end", func(t *testing.T) {
		t.Parallel()

		// Given
		text := strings.Repeat("lead ", 10) + "endmatch"
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "ENDMATCH", 12, theme)

		// Then
		if !utf8.ValidString(out) {
			t.Fatalf("expected valid UTF-8, got %q", out)
		}
		if !strings.HasPrefix(out, "…") {
			t.Fatalf("expected leading ellipsis, got %q", out)
		}
		if strings.HasSuffix(out, "…") {
			t.Fatalf("expected no trailing ellipsis at end of text, got %q", out)
		}
		if !strings.Contains(out, theme.S(theme.SearchMatch, "endmatch")) {
			t.Fatalf("expected highlighted match at end, got %q", out)
		}
	})
}

func TestExcerptAroundMatch_MultiByteUTF8Window_SlicesOnRuneBoundaries(t *testing.T) {
	t.Parallel()

	t.Run("Greek text sliced on rune boundaries and measured in runes", func(t *testing.T) {
		t.Parallel()

		// Given
		text := strings.Repeat("αβγδε ", 8) + "στόχο " + strings.Repeat("ζηθικ ", 8)
		theme := NewTheme(false)

		// When
		out := excerptAroundMatch(text, "ΣΤΌΧΟ", 16, theme)

		// Then
		if !utf8.ValidString(out) {
			t.Fatalf("expected valid UTF-8, got %q", out)
		}
		if !strings.HasPrefix(out, "…") || !strings.HasSuffix(out, "…") {
			t.Fatalf("expected leading and trailing ellipses, got %q", out)
		}
		if !strings.Contains(out, "στόχο") {
			t.Fatalf("expected match in excerpt, got %q", out)
		}
		body := strings.TrimSuffix(strings.TrimPrefix(out, "…"), "…")
		if got := utf8.RuneCountInString(body); got != 16 {
			t.Fatalf("expected excerpt body of 16 runes, got %d (%q)", got, body)
		}
	})

	t.Run("CJK text with narrow maxLen highlights match validly", func(t *testing.T) {
		t.Parallel()

		// Given
		text := strings.Repeat("日本語テスト", 6) + "検索語" + strings.Repeat("結果表示", 6)
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "検索語", 10, theme)

		// Then
		if !utf8.ValidString(out) {
			t.Fatalf("expected valid UTF-8, got %q", out)
		}
		if !strings.HasPrefix(out, "…") || !strings.HasSuffix(out, "…") {
			t.Fatalf("expected leading and trailing ellipses, got %q", out)
		}
		if !strings.Contains(out, theme.S(theme.SearchMatch, "検索語")) {
			t.Fatalf("expected highlighted CJK match in excerpt, got %q", out)
		}
	})

	t.Run("case-folding byte-length shrinking around match", func(t *testing.T) {
		t.Parallel()

		// Given
		text := strings.Repeat("İ", 30) + "target" + strings.Repeat("K", 30)
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "TARGET", 14, theme)

		// Then
		if !utf8.ValidString(out) {
			t.Fatalf("expected valid UTF-8, got %q", out)
		}
		if !strings.HasPrefix(out, "…") || !strings.HasSuffix(out, "…") {
			t.Fatalf("expected leading and trailing ellipses, got %q", out)
		}
		if !strings.Contains(out, theme.S(theme.SearchMatch, "target")) {
			t.Fatalf("expected highlighted match in excerpt, got %q", out)
		}
	})

	t.Run("case-folding byte-length growing around match without panic", func(t *testing.T) {
		t.Parallel()

		// Given
		text := strings.Repeat("Ⱥ", 30) + "match" + strings.Repeat("Ⱥ", 10)
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "MATCH", 12, theme)

		// Then
		if !utf8.ValidString(out) {
			t.Fatalf("expected valid UTF-8, got %q", out)
		}
		if !strings.HasPrefix(out, "…") || !strings.HasSuffix(out, "…") {
			t.Fatalf("expected leading and trailing ellipses, got %q", out)
		}
		if !strings.Contains(out, theme.S(theme.SearchMatch, "match")) {
			t.Fatalf("expected highlighted match in excerpt, got %q", out)
		}
	})
}

func TestExcerptAroundMatch_EdgeMaxLenAndEmptyQuery_HandlesSafely(t *testing.T) {
	t.Parallel()

	t.Run("non-positive maxLen returns full highlighted text", func(t *testing.T) {
		t.Parallel()

		// Given
		text := "alpha target omega"
		theme := NewTheme(true)

		// When
		out := excerptAroundMatch(text, "TARGET", 0, theme)

		// Then
		want := "alpha " + theme.S(theme.SearchMatch, "target") + " omega"
		if out != want {
			t.Fatalf("expected %q, got %q", want, out)
		}
	})

	t.Run("empty query truncates on rune boundaries", func(t *testing.T) {
		t.Parallel()

		// Given
		text := strings.Repeat("αβγδε ", 5)
		theme := NewTheme(false)

		// When
		out := excerptAroundMatch(text, "", 10, theme)

		// Then
		if !utf8.ValidString(out) {
			t.Fatalf("expected valid UTF-8, got %q", out)
		}
		if got := utf8.RuneCountInString(out); got > 10 {
			t.Fatalf("expected at most 10 runes, got %d (%q)", got, out)
		}
	})
}
