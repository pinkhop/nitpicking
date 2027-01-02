package nit

import (
	"bytes"
	"encoding/json/v2"
	"strings"
	"testing"
	"unicode"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

func TestMarshalJSONLine_EveryUnsafeCharacter_IsEscapedAndRoundTrips(t *testing.T) {
	t.Parallel()

	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !shared.IsUnsafeToDisplay(r) {
			continue
		}

		// Given
		want := "a" + string(r) + "b"
		payload := struct {
			Value string `json:"value"`
		}{Value: want}

		// When
		got, err := marshalJSONLine(payload)
		// Then
		if err != nil {
			t.Fatalf("marshalJSONLine(%U): unexpected error: %v", r, err)
		}
		if !bytes.HasSuffix(got, []byte{'\n'}) {
			t.Fatalf("marshalJSONLine(%U): missing trailing newline: %q", r, got)
		}
		body := bytes.TrimSuffix(got, []byte{'\n'})
		if bytes.ContainsRune(body, r) {
			t.Errorf("marshalJSONLine(%U): raw rune reached output: %q", r, body)
		}
		var decoded struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(got, &decoded); err != nil {
			t.Fatalf("marshalJSONLine(%U): produced invalid JSON %q: %v", r, got, err)
		}
		if decoded.Value != want {
			t.Errorf("marshalJSONLine(%U): round-trip mismatch: want %+q, got %+q", r, want, decoded.Value)
		}
	}
}

func TestMarshalJSONLine_UnsafeCharacters_UseRFC8259UnicodeEscapes(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name           string
		value          string
		wantJSONString string
	}{
		{"DEL control", "a\x7fb", `"a\u007fb"`},
		{"C1 CSI control", "a\u009bb", `"a\u009bb"`},
		{"right-to-left override", "a\u202eb", `"a\u202eb"`},
		{"line separator", "a\u2028b", `"a\u2028b"`},
		{"paragraph separator", "a\u2029b", `"a\u2029b"`},
		{"zero-width space", "a\u200bb", `"a\u200bb"`},
		{"byte order mark", "a\ufeffb", `"a\ufeffb"`},
		{"soft hyphen", "a\u00adb", `"a\u00adb"`},
		{"tag character above BMP", "a\U000E0041b", `"a\udb40\udc41b"`},
		{"shorthand format above BMP", "a\U0001BCA0b", `"a\ud82f\udca0b"`},
		{"backslash before unsafe character", "a\\\u202eb", `"a\\\u202eb"`},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			wantJSON := tc.wantJSONString + "\n"

			// When
			got, err := marshalJSONLine(tc.value)
			// Then
			if err != nil {
				t.Fatalf("marshalJSONLine: unexpected error: %v", err)
			}
			if string(got) != wantJSON {
				t.Errorf("encoded JSON: want %s, got %s", wantJSON, string(got))
			}
			var decoded string
			if err := json.Unmarshal(got, &decoded); err != nil {
				t.Fatalf("unmarshal %q: %v", got, err)
			}
			if decoded != tc.value {
				t.Errorf("round-trip value: want %+q, got %+q", tc.value, decoded)
			}
		})
	}
}

func TestMarshalJSONLine_UnsafeCharacterInObjectKey_IsEscapedAndRoundTrips(t *testing.T) {
	t.Parallel()

	// Given
	unsafeKey := "k\u202e\U000E0041"
	payload := map[string]string{unsafeKey: "v"}

	// When
	got, err := marshalJSONLine(payload)
	// Then
	if err != nil {
		t.Fatalf("marshalJSONLine: unexpected error: %v", err)
	}
	wantRaw := "{\"k\\u202e\\udb40\\udc41\":\"v\"}\n"
	if string(got) != wantRaw {
		t.Errorf("encoded JSON: want %q, got %q", wantRaw, string(got))
	}
	var decoded map[string]string
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("unmarshal %q: %v", got, err)
	}
	if decoded[unsafeKey] != "v" || len(decoded) != 1 {
		t.Errorf("round-trip map: want %+v, got %+v", payload, decoded)
	}
}

func TestMarshalJSONLine_SafeOutput_IsByteForByteIdenticalToJSONMarshal(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name  string
		value any
	}{
		{
			"plain ASCII with punctuation and C0 whitespace",
			ticketSummaryJSON{
				TicketID:   "NP-abc123",
				Title:      "Fix <tag> & \"quotes\" \\path\nline2\tend",
				Priority:   "P2",
				State:      "open",
				Ready:      true,
				Claimed:    false,
				ChildCount: 0,
			},
		},
		{
			"emoji ZWJ and joiners",
			map[string]string{"title": "family 👨‍👩‍👧‍👦 a\u200C\u200Db"},
		},
		{
			"implicit directional marks",
			map[string]string{"title": "a\u200E\u200F\u061Cb"},
		},
		{
			"visible prepended concatenation marks",
			map[string]string{"title": "\u0600\u0605\u06DD\u070F\u0890\u0891\u08E2\U000110BD\U000110CD1"},
		},
		{
			"non-ASCII scripts and spaces",
			map[string]string{"title": "漢字 café العربية\u00A0\u3000"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			want, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatalf("precondition json.Marshal failed: %v", err)
			}
			want = append(want, '\n')

			// When
			got, err := marshalJSONLine(tc.value)
			// Then
			if err != nil {
				t.Fatalf("marshalJSONLine: unexpected error: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("bytes differ:\nwant: %q\ngot:  %q", want, got)
			}
		})
	}
}

func TestFormatErrorJSON_UnsafeCharacters_AreEscapedAndRoundTrip(t *testing.T) {
	t.Parallel()

	// Given
	unsafe := "a\x7f\u009b\u202e\u2028\u2029\U000E0041b"
	ce := core.NewError(core.CategoryStorageError, "io_error", "Title "+unsafe, "Detail "+unsafe)
	ce.Hint = "Hint " + unsafe
	ce.Context = &core.ErrorContext{
		TicketID:    "NP-" + unsafe,
		ClaimAuthor: "author-" + unsafe,
	}

	// When
	got := formatErrorJSON(ce)

	// Then
	body := string(bytes.TrimSuffix(got, []byte{'\n'}))
	for _, r := range []rune{'\x7f', '\u009b', '\u202e', '\u2028', '\u2029', '\U000E0041'} {
		if strings.ContainsRune(body, r) {
			t.Errorf("raw rune %U reached error JSON: %q", r, body)
		}
	}
	for _, wantEscape := range []string{`\u007f`, `\u009b`, `\u202e`, `\u2028`, `\u2029`, `\udb40\udc41`} {
		if !strings.Contains(body, wantEscape) {
			t.Errorf("expected escape %s in error JSON: %s", wantEscape, body)
		}
	}
	var decoded errorEnvelopeJSON
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("error JSON invalid %q: %v", got, err)
	}
	if decoded.Title != ce.Title || decoded.Detail != ce.Detail || decoded.Hint != ce.Hint {
		t.Errorf("decoded text mismatch: got %+v", decoded)
	}
	if decoded.Context == nil || decoded.Context.TicketID != ce.Context.TicketID || decoded.Context.ClaimAuthor != ce.Context.ClaimAuthor {
		t.Errorf("decoded context mismatch: got %+v", decoded.Context)
	}
}

func TestFormatErrorJSON_SafeError_IsByteForByteIdenticalToJSONMarshal(t *testing.T) {
	t.Parallel()

	// Given
	ce := core.NewError(
		core.CategoryValidationError,
		"invalid_value",
		"Invalid title 👨‍👩‍👧‍👦",
		"Value \u200E\u200F\u061C\u0600\U000110BD rejected",
	)
	ce.Hint = "Use valid input"
	wantEnv := errorEnvelopeJSON{
		Category: ce.Category.String(),
		Reason:   ce.Reason,
		Title:    ce.Title,
		Detail:   ce.Detail,
		ExitCode: ce.Category.ExitCode(),
		Hint:     ce.Hint,
	}
	want, err := json.Marshal(wantEnv)
	if err != nil {
		t.Fatalf("precondition json.Marshal failed: %v", err)
	}
	want = append(want, '\n')

	// When
	got := formatErrorJSON(ce)

	// Then
	if !bytes.Equal(got, want) {
		t.Errorf("bytes differ:\nwant: %q\ngot:  %q", want, got)
	}
}
