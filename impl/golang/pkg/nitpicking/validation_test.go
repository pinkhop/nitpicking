package nitpicking_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

func TestParseRFC3339Timestamp_ValidOffsetsAndFlooring(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		raw  string
		want time.Time
	}{
		{
			name: "utc_submillisecond_floored",
			raw:  "2026-12-11T08:00:00.1239Z",
			want: time.Date(2026, 12, 11, 8, 0, 0, 123_000_000, time.UTC),
		},
		{
			name: "negative_offset_converted_and_floored",
			raw:  "2026-12-11T02:00:00.0009-06:00",
			want: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC),
		},
		{
			name: "unix_epoch_exact",
			raw:  "1970-01-01T00:00:00Z",
			want: time.Unix(0, 0).UTC(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given/When:
			got, err := nitpicking.ParseRFC3339Timestamp(tc.raw, "reference_time")
			// Then:
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !got.Equal(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseRFC3339Timestamp_RejectsInvalidAndPreEpoch(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		raw  string
	}{
		{name: "leap_second_60", raw: "2026-12-31T23:59:60Z"},
		{name: "pre_1970", raw: "1969-12-31T23:59:59.999Z"},
		{name: "missing_offset", raw: "2026-12-11T08:00:00"},
		{name: "empty", raw: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given/When:
			_, err := nitpicking.ParseRFC3339Timestamp(tc.raw, "reference_time")
			// Then:
			if !nitpicking.HasCategory(err, nitpicking.ErrCategoryValidation) {
				t.Fatalf("got err=%v, want validation_error", err)
			}
		})
	}
}

func TestParseLabelPair_SplitsOnFirstColon(t *testing.T) {
	t.Parallel()

	// Given:
	raw := "url_key:a:b:c"

	// When:
	got, err := nitpicking.ParseLabelPair(raw, "label")
	// Then:
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := nitpicking.Label{Key: "url_key", Value: "a:b:c"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("mismatch (-want +got):\n%s", diff)
	}
}

func TestParseLabelPair_RejectsInvalidInputs(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{"no_colon", ":val", "np-reserved:val", "key:", "key:with space"} {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			// Given/When:
			_, err := nitpicking.ParseLabelPair(raw, "label")
			// Then:
			if !nitpicking.HasCategory(err, nitpicking.ErrCategoryValidation) {
				t.Fatalf("got err=%v, want validation_error", err)
			}
		})
	}
}

func TestParseLabelFilter_ExactAndWildcard(t *testing.T) {
	t.Parallel()

	// Given/When:
	wild, err := nitpicking.ParseLabelFilter("Area:*", "label")
	if err != nil {
		t.Fatalf("unexpected wildcard error: %v", err)
	}
	exact, err := nitpicking.ParseLabelFilter("Area:Auth:v2", "label")
	if err != nil {
		t.Fatalf("unexpected exact error: %v", err)
	}

	// Then:
	if diff := cmp.Diff(nitpicking.WildcardLabelFilter("Area"), wild); diff != "" {
		t.Fatalf("wildcard mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(nitpicking.ExactLabelFilter("Area", "Auth:v2"), exact); diff != "" {
		t.Fatalf("exact mismatch (-want +got):\n%s", diff)
	}
}

func TestParseTicketID_NormalizesAndChecksPrefix(t *testing.T) {
	t.Parallel()

	// Given/When:
	norm, err := nitpicking.ParseTicketID("APP-aILo1", "APP", "ticket_id")
	// Then:
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if norm != "APP-a1101" {
		t.Fatalf("got %q, want %q", norm, "APP-a1101")
	}

	// Given/When: prefix mismatch
	_, err = nitpicking.ParseTicketID("OTH-a1b2c", "APP", "ticket_id")
	// Then:
	if !nitpicking.HasCategory(err, nitpicking.ErrCategoryPrefixMismatch) {
		t.Fatalf("got err=%v, want prefix_mismatch", err)
	}
}

func TestParseCommentID_NormalizesAndValidates(t *testing.T) {
	t.Parallel()

	t.Run("normalizes crockford ticket, marker, and comment suffixes", func(t *testing.T) {
		t.Parallel()

		// Given/When:
		normCmt, normTicket, err := nitpicking.ParseCommentID("APP-iLo10-C0O1l2k", "APP", "comment_id")
		// Then:
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if normTicket != "APP-11010" || normCmt != "APP-11010-c00112k" {
			t.Fatalf("got (%q, %q), want (\"APP-11010-c00112k\", \"APP-11010\")", normCmt, normTicket)
		}
		if !nitpicking.IsCanonicalCommentID(normCmt, normTicket) {
			t.Fatalf("expected %q to be canonical for %q", normCmt, normTicket)
		}
	})

	t.Run("rejects invalid syntax before prefix mismatch", func(t *testing.T) {
		t.Parallel()

		for _, raw := range []string{
			"",
			"APP-a1b2c",
			"APP-a1b2c-d000001",
			"APP-a1b2c-c00001",
			"APP-a1b2c-c0000001",
			"OTHER-a1b2c-c00000u",
			"APP-a1b2c-c000-001",
			" APP-a1b2c-c000001",
		} {
			_, _, err := nitpicking.ParseCommentID(raw, "APP", "comment_id")
			if !nitpicking.HasCategory(err, nitpicking.ErrCategoryValidation) {
				t.Fatalf("raw=%q: got err=%v, want validation_error", raw, err)
			}
		}
	})

	t.Run("reports prefix_mismatch when syntax is valid", func(t *testing.T) {
		t.Parallel()

		_, _, err := nitpicking.ParseCommentID("OTH-a1b2c-c000001", "APP", "comment_id")
		if !nitpicking.HasCategory(err, nitpicking.ErrCategoryPrefixMismatch) {
			t.Fatalf("got err=%v, want prefix_mismatch", err)
		}
	})
}
