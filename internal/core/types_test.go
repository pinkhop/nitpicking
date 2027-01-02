package core_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func assertValidationError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected validation_error, got nil")
	}
	ce, ok := errors.AsType[*core.Error](err)
	if !ok {
		t.Fatalf("expected *core.Error, got %T (%v)", err, err)
	}
	if ce.Category != core.CategoryValidationError {
		t.Fatalf("Category = %v, want %v", ce.Category, core.CategoryValidationError)
	}
}

func TestParseTicketID(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		name       string
		raw        string
		wantPrefix string
		wantID     string
	}{
		{
			name:       "canonical_lowercase",
			raw:        "NP-012abc",
			wantPrefix: "NP",
			wantID:     "NP-012abc",
		},
		{
			name:       "normalizes_uppercase_and_i_l_o",
			raw:        "NP-iLoABc",
			wantPrefix: "NP",
			wantID:     "NP-110abc",
		},
		{
			name:       "normalizes_uppercase_I_L_O",
			raw:        "NP-ILOZ90",
			wantPrefix: "NP",
			wantID:     "NP-110z90",
		},
		{
			name:       "single_char_prefix",
			raw:        "A-000000",
			wantPrefix: "A",
			wantID:     "A-000000",
		},
		{
			name:       "ten_char_prefix",
			raw:        "ABCDEFGHIJ-999999",
			wantPrefix: "ABCDEFGHIJ",
			wantID:     "ABCDEFGHIJ-999999",
		},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			prefix, id, err := core.ParseTicketID(tc.raw)
			// Then
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if prefix != tc.wantPrefix {
				t.Fatalf("prefix = %q, want %q", prefix, tc.wantPrefix)
			}
			if id != tc.wantID {
				t.Fatalf("id = %q, want %q", id, tc.wantID)
			}
		})
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{name: "empty", raw: ""},
		{name: "invalid_utf8", raw: "\xff-000000"},
		{name: "missing_dash", raw: "NP000000"},
		{name: "empty_prefix", raw: "-000000"},
		{name: "prefix_too_long", raw: "ABCDEFGHIJK-000000"},
		{name: "lowercase_prefix", raw: "np-000000"},
		{name: "digit_in_prefix", raw: "N1-000000"},
		{name: "suffix_too_short", raw: "NP-12345"},
		{name: "suffix_too_long", raw: "NP-1234567"},
		{name: "rejects_lowercase_u", raw: "NP-12u456"},
		{name: "rejects_uppercase_U", raw: "NP-12U456"},
		{name: "rejects_interior_hyphen_in_suffix", raw: "NP-123-456"},
		{name: "rejects_interior_hyphen_6_chars", raw: "NP-12-345"},
		{name: "rejects_leading_whitespace", raw: " NP-000000"},
		{name: "rejects_trailing_whitespace", raw: "NP-000000 "},
		{name: "rejects_punctuation_in_suffix", raw: "NP-12345!"},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			_, _, err := core.ParseTicketID(tc.raw)

			// Then
			assertValidationError(t, err)
		})
	}
}

func TestParseCommentID(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		name          string
		raw           string
		wantPrefix    string
		wantTicketID  string
		wantCommentID string
	}{
		{
			name:          "canonical",
			raw:           "NP-123456-cabcdef",
			wantPrefix:    "NP",
			wantTicketID:  "NP-123456",
			wantCommentID: "NP-123456-cabcdef",
		},
		{
			name:          "normalizes_uppercase_marker_and_crockford_suffixes",
			raw:           "NP-iLo012-CoLi987",
			wantPrefix:    "NP",
			wantTicketID:  "NP-110012",
			wantCommentID: "NP-110012-c011987",
		},
		{
			name:          "single_and_ten_char_prefix_boundary",
			raw:           "ABCDEFGHIJ-000000-Czzzzzz",
			wantPrefix:    "ABCDEFGHIJ",
			wantTicketID:  "ABCDEFGHIJ-000000",
			wantCommentID: "ABCDEFGHIJ-000000-czzzzzz",
		},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			prefix, tid, cid, err := core.ParseCommentID(tc.raw)
			// Then
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if prefix != tc.wantPrefix || tid != tc.wantTicketID || cid != tc.wantCommentID {
				t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)", prefix, tid, cid, tc.wantPrefix, tc.wantTicketID, tc.wantCommentID)
			}
		})
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{name: "empty", raw: ""},
		{name: "invalid_utf8", raw: "\xff-123456-cabcdef"},
		{name: "missing_dash", raw: "NP123456cabcdef"},
		{name: "prefix_too_long", raw: "ABCDEFGHIJK-123456-cabcdef"},
		{name: "lowercase_prefix", raw: "np-123456-cabcdef"},
		{name: "wrong_marker", raw: "NP-123456-dabcdef"},
		{name: "missing_marker", raw: "NP-123456-abcdef"},
		{name: "short_comment_suffix", raw: "NP-123456-cabcde"},
		{name: "long_comment_suffix", raw: "NP-123456-cabcdefg"},
		{name: "u_in_ticket_suffix", raw: "NP-12u456-cabcdef"},
		{name: "U_in_comment_suffix", raw: "NP-123456-cabcdeU"},
		{name: "interior_hyphen_in_comment_suffix", raw: "NP-123456-cab-def"},
		{name: "trailing_whitespace", raw: "NP-123456-cabcdef "},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			_, _, _, err := core.ParseCommentID(tc.raw)

			// Then
			assertValidationError(t, err)
		})
	}
}

func TestParsePriority(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		raw  string
		want crdt.Priority
	}{
		{raw: "P0", want: crdt.PriorityP0},
		{raw: "p0", want: crdt.PriorityP0},
		{raw: "0", want: crdt.PriorityP0},
		{raw: "P1", want: crdt.PriorityP1},
		{raw: "p1", want: crdt.PriorityP1},
		{raw: "1", want: crdt.PriorityP1},
		{raw: "P2", want: crdt.PriorityP2},
		{raw: "p2", want: crdt.PriorityP2},
		{raw: "2", want: crdt.PriorityP2},
		{raw: "P3", want: crdt.PriorityP3},
		{raw: "p3", want: crdt.PriorityP3},
		{raw: "3", want: crdt.PriorityP3},
		{raw: "P4", want: crdt.PriorityP4},
		{raw: "p4", want: crdt.PriorityP4},
		{raw: "4", want: crdt.PriorityP4},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.raw, func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.ParsePriority(tc.raw)
			// Then
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ParsePriority(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}

	for _, raw := range []string{"", "P5", "p-1", "5", "high", " P2", "P2 "} {
		t.Run("invalid/"+raw, func(t *testing.T) {
			t.Parallel()

			// When
			_, err := core.ParsePriority(raw)

			// Then
			assertValidationError(t, err)
		})
	}
}

func TestParseLabelAssignment(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		name      string
		raw       string
		wantKey   string
		wantValue string
	}{
		{name: "simple", raw: "team:backend", wantKey: "team", wantValue: "backend"},
		{name: "preserves_case", raw: "Env:Prod", wantKey: "Env", wantValue: "Prod"},
		{name: "splits_on_first_colon", raw: "url:https://example.com", wantKey: "url", wantValue: "https://example.com"},
		{name: "underscore_key_start", raw: "_scope:v1", wantKey: "_scope", wantValue: "v1"},
		{name: "np_without_hyphen_is_not_reserved", raw: "np:allowed", wantKey: "np", wantValue: "allowed"},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			k, v, err := core.ParseLabelAssignment(tc.raw)
			// Then
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if k != tc.wantKey || v != tc.wantValue {
				t.Fatalf("got (%q, %q), want (%q, %q)", k, v, tc.wantKey, tc.wantValue)
			}
		})
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{name: "invalid_utf8", raw: "team:\xff"},
		{name: "missing_colon", raw: "teambackend"},
		{name: "empty_key", raw: ":value"},
		{name: "key_starts_with_digit", raw: "1team:ok"},
		{name: "key_too_long", raw: strings.Repeat("a", 65) + ":ok"},
		{name: "reserved_np_lowercase", raw: "np-ready:true"},
		{name: "reserved_np_uppercase", raw: "NP-ready:true"},
		{name: "reserved_np_mixedcase", raw: "Np-type:bug"},
		{name: "reserved_np_prefix_only", raw: "nP-:1"},
		{name: "empty_value", raw: "team:"},
		{name: "value_with_whitespace", raw: "team:a b"},
		{name: "value_without_letter_or_number", raw: "team:---"},
		{name: "value_too_long", raw: "team:" + strings.Repeat("a", 257)},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			_, _, err := core.ParseLabelAssignment(tc.raw)

			// Then
			assertValidationError(t, err)
		})
	}
}

func TestParseLabelKeyForUser_And_IsReservedLabelKey(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{"team", "_meta", "np", "np_ready", "A-1"} {
		t.Run("valid/"+raw, func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.ParseLabelKeyForUser(raw)
			// Then
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != raw {
				t.Fatalf("got %q, want %q", got, raw)
			}
			if core.IsReservedLabelKey(raw) {
				t.Fatalf("IsReservedLabelKey(%q) = true, want false", raw)
			}
		})
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{name: "invalid_utf8", raw: "a\xff"},
		{name: "empty", raw: ""},
		{name: "contains_colon", raw: "a:b"},
		{name: "reserved_np_lower", raw: "np-ready"},
		{name: "reserved_np_upper", raw: "NP-READY"},
		{name: "reserved_np_mixed", raw: "Np-foo"},
		{name: "reserved_nP_bare", raw: "nP-"},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			_, err := core.ParseLabelKeyForUser(tc.raw)

			// Then
			assertValidationError(t, err)
		})
	}
}

func TestParseLabelFilter(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		name string
		raw  string
		want core.LabelFilter
	}{
		{
			name: "exact_folds_key_preserves_value",
			raw:  "Team:Backend",
			want: core.LabelFilter{KeyLower: "team", Wildcard: false, Value: "Backend"},
		},
		{
			name: "wildcard",
			raw:  "Team:*",
			want: core.LabelFilter{KeyLower: "team", Wildcard: true},
		},
		{
			name: "permits_np_prefix_exact",
			raw:  "NP-ready:true",
			want: core.LabelFilter{KeyLower: "np-ready", Wildcard: false, Value: "true"},
		},
		{
			name: "permits_np_prefix_wildcard",
			raw:  "np-type:*",
			want: core.LabelFilter{KeyLower: "np-type", Wildcard: true},
		},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.ParseLabelFilter(tc.raw)
			// Then
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{name: "invalid_utf8", raw: "team:\xff"},
		{name: "missing_colon", raw: "team"},
		{name: "invalid_key", raw: "1bad:val"},
		{name: "empty_value", raw: "team:"},
		{name: "whitespace_in_value", raw: "team:a b"},
		{name: "punctuation_only_value", raw: "team:***"},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			_, err := core.ParseLabelFilter(tc.raw)

			// Then
			assertValidationError(t, err)
		})
	}
}

func TestParseSortSpec(t *testing.T) {
	t.Parallel()

	allFields := []core.SortField{
		core.SortAuthor,
		core.SortChildCount,
		core.SortClaimAuthor,
		core.SortClaimed,
		core.SortClaimedAt,
		core.SortCreatedAt,
		core.SortPriority,
		core.SortReady,
		core.SortState,
		core.SortTicketID,
		core.SortTitle,
	}

	for _, f := range allFields {
		t.Run("valid/"+string(f)+"/default_asc", func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.ParseSortSpec(string(f))
			// Then
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != (core.SortSpec{Field: f, Direction: core.SortAsc}) {
				t.Fatalf("got %+v, want field=%q dir=asc", got, f)
			}
		})

		t.Run("valid/"+string(f)+"/explicit_asc", func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.ParseSortSpec(string(f) + ":asc")
			// Then
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != (core.SortSpec{Field: f, Direction: core.SortAsc}) {
				t.Fatalf("got %+v, want field=%q dir=asc", got, f)
			}
		})

		t.Run("valid/"+string(f)+"/explicit_desc", func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.ParseSortSpec(string(f) + ":desc")
			// Then
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != (core.SortSpec{Field: f, Direction: core.SortDesc}) {
				t.Fatalf("got %+v, want field=%q dir=desc", got, f)
			}
		})
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{name: "empty", raw: ""},
		{name: "invalid_utf8", raw: "\xff"},
		{name: "unknown_field", raw: "unknown"},
		{name: "uppercase_field", raw: "Priority"},
		{name: "empty_direction", raw: "priority:"},
		{name: "invalid_direction", raw: "priority:up"},
		{name: "uppercase_direction", raw: "priority:ASC"},
		{name: "extra_colon", raw: "priority:asc:extra"},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			_, err := core.ParseSortSpec(tc.raw)

			// Then
			assertValidationError(t, err)
		})
	}
}

func TestValidSortFields_ReturnsAllCanonicalFieldsInAlphabeticalOrder(t *testing.T) {
	t.Parallel()

	// Given
	want := []core.SortField{
		core.SortAuthor,
		core.SortChildCount,
		core.SortClaimAuthor,
		core.SortClaimed,
		core.SortClaimedAt,
		core.SortCreatedAt,
		core.SortPriority,
		core.SortReady,
		core.SortState,
		core.SortTicketID,
		core.SortTitle,
	}

	// When
	got := core.ValidSortFields()

	// Then
	if !slices.Equal(got, want) {
		t.Fatalf("ValidSortFields() = %v, want %v", got, want)
	}
}

func TestParseSortSpec_UnknownField_ListsAllValidFields(t *testing.T) {
	t.Parallel()

	// Given
	wantFields := []string{
		"author",
		"child_count",
		"claim_author",
		"claimed",
		"claimed_at",
		"created_at",
		"priority",
		"ready",
		"state",
		"ticket_id",
		"title",
	}

	// When
	_, err := core.ParseSortSpec("bogus")

	// Then
	ce, ok := errors.AsType[*core.Error](err)
	if !ok {
		t.Fatalf("expected *core.Error, got %T (%v)", err, err)
	}
	if ce.Category != core.CategoryValidationError {
		t.Fatalf("Category = %v, want %v", ce.Category, core.CategoryValidationError)
	}
	if ce.Reason != "invalid_value" {
		t.Fatalf("Reason = %q, want %q", ce.Reason, "invalid_value")
	}
	_, afterFields, ok := strings.Cut(ce.Detail, "valid fields:")
	if !ok {
		t.Fatalf("unknown sort field detail %q missing 'valid fields:' list", ce.Detail)
	}
	var gotFields []string
	for item := range strings.SplitSeq(afterFields, ",") {
		gotFields = append(gotFields, strings.TrimSpace(item))
	}
	if !slices.Equal(gotFields, wantFields) {
		t.Fatalf("unknown sort field detail listed %v, want %v (detail: %q)", gotFields, wantFields, ce.Detail)
	}
}

func TestParseTimestampRFC3339_And_FormatTimestampRFC3339Millis(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		name string
		raw  string
		want int64
	}{
		{
			name: "unix_epoch_Z",
			raw:  "1970-01-01T00:00:00Z",
			want: 0,
		},
		{
			name: "unix_epoch_millis_Z",
			raw:  "1970-01-01T00:00:00.000Z",
			want: 0,
		},
		{
			name: "max_supported_9999",
			raw:  "9999-12-31T23:59:59.999Z",
			want: core.MaxSupportedTimestampMS,
		},
		{
			name: "positive_offset_resolving_to_epoch",
			raw:  "1970-01-01T01:00:00+01:00",
			want: 0,
		},
		{
			name: "negative_offset_from_1969_resolving_to_epoch",
			raw:  "1969-12-31T23:00:00-01:00",
			want: 0,
		},
		{
			name: "sub_millisecond_floored_toward_epoch",
			raw:  "1970-01-01T00:00:00.123999999Z",
			want: 123,
		},
		{
			name: "negative_offset_with_millis",
			raw:  "2026-12-15T10:30:00.456-05:00",
			want: 1797348600456,
		},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got, err := core.ParseTimestampRFC3339(tc.raw)
			// Then
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ParseTimestampRFC3339(%q) = %d, want %d", tc.raw, got, tc.want)
			}
		})
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{name: "empty", raw: ""},
		{name: "date_only", raw: "2026-12-15"},
		{name: "space_separator", raw: "2026-12-15 00:00:00Z"},
		{name: "leap_second_60", raw: "2016-12-31T23:59:60Z"},
		{name: "pre_1970_utc", raw: "1969-12-31T23:59:59.999Z"},
		{name: "offset_shifted_pre_1970", raw: "1970-01-01T00:30:00+01:00"},
		{name: "offset_shifted_post_9999", raw: "9999-12-31T23:59:59.999-01:00"},
		{name: "malformed", raw: "not-a-timestamp"},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			_, err := core.ParseTimestampRFC3339(tc.raw)

			// Then
			assertValidationError(t, err)
		})
	}

	formatCases := []struct {
		name string
		ms   int64
		want string
	}{
		{name: "epoch", ms: 0, want: "1970-01-01T00:00:00.000Z"},
		{name: "max_9999", ms: core.MaxSupportedTimestampMS, want: "9999-12-31T23:59:59.999Z"},
		{name: "mid_range", ms: 1797348600456, want: "2026-12-15T15:30:00.456Z"},
	}

	for _, tc := range formatCases {
		t.Run("format/"+tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got := core.FormatTimestampRFC3339Millis(tc.ms)

			// Then
			if got != tc.want {
				t.Fatalf("FormatTimestampRFC3339Millis(%d) = %q, want %q", tc.ms, got, tc.want)
			}
		})
	}
}

func TestIsCanonicalTicketID_AcceptsOnlyTheDisplayedForm(t *testing.T) {
	t.Parallel()

	for id, want := range map[string]bool{
		"APP-0a1b2c":        true,
		"ABCDEFGHIJ-zzzzzz": true,
		"APP-0A1B2C":        false, // Accepted as input, but never displayed.
		"APP-0a1b2":         false,
		"app-0a1b2c":        false,
		"APP-0a1b2c ":       false,
		"run this command":  false,
		"APP-\x1b[2Jaa":     false,
		"":                  false,
	} {
		// When
		got := core.IsCanonicalTicketID(id)

		// Then
		if got != want {
			t.Errorf("IsCanonicalTicketID(%q) = %t, want %t", id, got, want)
		}
	}
}
