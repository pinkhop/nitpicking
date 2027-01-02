package shared

import "unicode"

// IsUnsafeToDisplay reports whether a terminal would obey or hide r instead of displaying it:
// a control character (Cc), an invisible format character (Cf), or a line or paragraph
// separator (Zl, Zp).
//
// These format characters are allowed:
//
//   - U+200C and U+200D join or separate letters in some scripts, and U+200D also builds emoji
//     sequences. Escaping them would make correct text unreadable.
//   - U+200E, U+200F, and U+061C mark a direction. They reorder no more text than an ordinary
//     right-to-left letter does, unlike the bidirectional embeddings, overrides, and isolates.
//   - Prepended concatenation marks, such as U+0600 ARABIC NUMBER SIGN, are ordinary visible
//     signs despite their category.
//
// The tag characters U+E0000 to U+E007F are not allowed, because they can hide text. The flag
// emoji of England, Scotland, and Wales are built from them, so those display with escapes.
func IsUnsafeToDisplay(r rune) bool {
	switch r {
	case '\u200C', '\u200D', '\u200E', '\u200F', '\u061C':
		return false
	}
	if IsVisibleFormatCharacter(r) {
		return false
	}
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
}

// IsVisibleFormatCharacter reports whether r is a format character that terminals draw.
func IsVisibleFormatCharacter(r rune) bool {
	return unicode.Is(unicode.Prepended_Concatenation_Mark, r)
}
