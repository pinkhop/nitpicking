package validation

import (
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestParseTicketID_CrockfordNormalizationAndPrefixErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		raw            string
		expectedPrefix string
		want           string
		wantCat        nitpicking.ErrorCategory
	}{
		{name: "folds I L O and uppercase", raw: "PRJ-A1Ilo", expectedPrefix: "PRJ", want: "PRJ-a1110"},
		{name: "rejects letter U", raw: "PRJ-abcdu", expectedPrefix: "PRJ", wantCat: nitpicking.ErrCategoryValidation},
		{name: "rejects hyphen inside suffix", raw: "PRJ-ab-cd", expectedPrefix: "PRJ", wantCat: nitpicking.ErrCategoryValidation},
		{name: "rejects leading whitespace", raw: " PRJ-00001", expectedPrefix: "PRJ", wantCat: nitpicking.ErrCategoryValidation},
		{name: "rejects lowercase prefix", raw: "prj-00001", expectedPrefix: "PRJ", wantCat: nitpicking.ErrCategoryValidation},
		{name: "detects prefix mismatch", raw: "OTH-00001", expectedPrefix: "PRJ", wantCat: nitpicking.ErrCategoryPrefixMismatch},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got, err := ParseTicketID(tc.raw, tc.expectedPrefix, "ticket_id")

			// Then
			if tc.wantCat != "" {
				gotCat, ok := nitpicking.CategoryOf(err)
				if !ok || gotCat != tc.wantCat {
					t.Fatalf("ParseTicketID() error = %v (cat=%q), want %q", err, gotCat, tc.wantCat)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseTicketID() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ParseTicketID() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidateAssignables_RFC9839Rules(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "allows tab cr lf and emoji", input: "hello\t\r\n🚀", wantErr: false},
		{name: "rejects nul", input: "a\x00b", wantErr: true},
		{name: "rejects vertical tab", input: "a\x0bb", wantErr: true},
		{name: "rejects del", input: "a\x7fb", wantErr: true},
		{name: "rejects c1 nel", input: "a\u0085b", wantErr: true},
		{name: "rejects noncharacter FDD0", input: "a\ufdd0b", wantErr: true},
		{name: "rejects noncharacter FFFE", input: "a\ufffeb", wantErr: true},
		{name: "rejects supplementary noncharacter 1FFFE", input: "a\U0001FFFEb", wantErr: true},
		{name: "rejects invalid utf8", input: string([]byte{0xff, 0xfe}), wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			err := ValidateAssignables(tc.input, "text")

			// Then
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateAssignables() err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestValidateLabelKey_EnforcesSyntaxAndReservedPrefix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		key     string
		wantErr bool
	}{
		{name: "valid key", key: "_env.prod-1", wantErr: false},
		{name: "reserved lowercase np-", key: "np-internal", wantErr: true},
		{name: "reserved uppercase NP-", key: "NP-internal", wantErr: true},
		{name: "rejects colon", key: "env:prod", wantErr: true},
		{name: "rejects digit first byte", key: "1env", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			err := ValidateLabelKey(tc.key, "key")

			// Then
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateLabelKey(%q) err = %v, wantErr = %v", tc.key, err, tc.wantErr)
			}
		})
	}
}

func TestValidateAndFloorTimestamp_PreEpochAndSubMillisecond(t *testing.T) {
	t.Parallel()

	t.Run("rejects pre-epoch -500us", func(t *testing.T) {
		t.Parallel()

		// Given
		preEpoch, err := time.Parse(time.RFC3339Nano, "1969-12-31T23:59:59.999500Z")
		if err != nil {
			t.Fatalf("time.Parse failed: %v", err)
		}

		// When
		_, gotErr := ValidateAndFloorTimestamp(preEpoch, "wall_time")

		// Then
		if !nitpicking.HasCategory(gotErr, nitpicking.ErrCategoryValidation) {
			t.Fatalf("got error %v, want validation_error", gotErr)
		}
	})

	t.Run("floors sub-millisecond toward epoch", func(t *testing.T) {
		t.Parallel()

		// Given
		ts, err := time.Parse(time.RFC3339Nano, "2026-12-01T12:00:00.999999Z")
		if err != nil {
			t.Fatalf("time.Parse failed: %v", err)
		}

		// When
		got, gotErr := ValidateAndFloorTimestamp(ts, "wall_time")

		// Then
		if gotErr != nil {
			t.Fatalf("unexpected error: %v", gotErr)
		}
		want := time.UnixMilli(1796126400999).UTC()
		if !got.Equal(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
}

func TestComparisonKeys_UnicodeEquivalence(t *testing.T) {
	t.Parallel()

	// Given
	authorNFD := "Cafe\u0301"
	authorNFCUpper := "CAFÉ"

	// When
	k1 := AuthorComparisonKey(authorNFD)
	k2 := AuthorComparisonKey(authorNFCUpper)
	lv1 := LabelValueComparisonKey("Cafe\u0301")
	lv2 := LabelValueComparisonKey("Café")
	lv3 := LabelValueComparisonKey("café")

	// Then
	if k1 != k2 {
		t.Fatalf("AuthorComparisonKey(%q)=%q != AuthorComparisonKey(%q)=%q", authorNFD, k1, authorNFCUpper, k2)
	}
	if lv1 != lv2 {
		t.Fatalf("LabelValueComparisonKey NFC equivalence failed: %q != %q", lv1, lv2)
	}
	if lv2 == lv3 {
		t.Fatalf("LabelValueComparisonKey must remain case-sensitive: %q == %q", lv2, lv3)
	}
}

func TestContainsWholeWordASCIIFold_RecallFloor(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		haystack string
		query    string
		want     bool
	}{
		{name: "exact whole word case-insensitive", haystack: "Fix OAuth login", query: "  oauth ", want: true},
		{name: "bounded by punctuation", haystack: "Use (OAuth2), please.", query: "oauth2", want: true},
		{name: "rejected when adjacent to underscore", haystack: "oauth_token", query: "oauth", want: false},
		{name: "rejected when substring of word", haystack: "reauthorization", query: "auth", want: false},
		{name: "multi-word phrase whole-word", haystack: "Fix OAuth login flow", query: "oauth login", want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got := ContainsWholeWordASCIIFold(tc.haystack, tc.query)

			// Then
			if got != tc.want {
				t.Fatalf("ContainsWholeWordASCIIFold(%q, %q) = %v, want %v", tc.haystack, tc.query, got, tc.want)
			}
		})
	}
}
