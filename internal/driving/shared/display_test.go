package shared

import "testing"

func TestIsUnsafeToDisplay_UnsafeAndSafeRunes_ClassifiesCorrectly(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		r    rune
		want bool
	}{
		{"NUL control", '\x00', true},
		{"tab", '\t', true},
		{"line feed", '\n', true},
		{"carriage return", '\r', true},
		{"ESC control", '\x1b', true},
		{"DEL control", '\x7f', true},
		{"C1 PAD control", '\u0080', true},
		{"C1 CSI control", '\u009b', true},
		{"C1 APC control", '\u009f', true},
		{"soft hyphen", '\u00AD', true},
		{"zero-width space", '\u200B', true},
		{"left-to-right embedding", '\u202A', true},
		{"right-to-left override", '\u202E', true},
		{"left-to-right isolate", '\u2066', true},
		{"line separator", '\u2028', true},
		{"paragraph separator", '\u2029', true},
		{"byte order mark", '\uFEFF', true},
		{"shorthand format character above BMP", '\U0001BCA0', true},
		{"tag character above BMP", '\U000E0041', true},
		{"printable ASCII space", ' ', false},
		{"printable ASCII letter", 'A', false},
		{"no-break space", '\u00A0', false},
		{"ideographic space", '\u3000', false},
		{"zero-width non-joiner", '\u200C', false},
		{"zero-width joiner", '\u200D', false},
		{"left-to-right mark", '\u200E', false},
		{"right-to-left mark", '\u200F', false},
		{"Arabic letter mark", '\u061C', false},
		{"Arabic number sign", '\u0600', false},
		{"Arabic end of ayah", '\u06DD', false},
		{"Syriac abbreviation mark", '\u070F', false},
		{"Kaithi number sign above BMP", '\U000110BD', false},
		{"Kaithi number sign above above BMP", '\U000110CD', false},
		{"emoji", '\U0001F600', false},
		{"CJK ideograph", '漢', false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			r := tc.r

			// When
			got := IsUnsafeToDisplay(r)

			// Then
			if got != tc.want {
				t.Errorf("IsUnsafeToDisplay(%U): want %v, got %v", r, tc.want, got)
			}
		})
	}
}

func TestIsVisibleFormatCharacter_PrependedConcatenationMarks_ReturnsTrue(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		r    rune
		want bool
	}{
		{"Arabic number sign", '\u0600', true},
		{"Arabic end of ayah", '\u06DD', true},
		{"Syriac abbreviation mark", '\u070F', true},
		{"Kaithi number sign", '\U000110BD', true},
		{"Kaithi number sign above", '\U000110CD', true},
		{"right-to-left override", '\u202E', false},
		{"zero-width joiner", '\u200D', false},
		{"ordinary ASCII letter", 'a', false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			r := tc.r

			// When
			got := IsVisibleFormatCharacter(r)

			// Then
			if got != tc.want {
				t.Errorf("IsVisibleFormatCharacter(%U): want %v, got %v", r, tc.want, got)
			}
		})
	}
}
