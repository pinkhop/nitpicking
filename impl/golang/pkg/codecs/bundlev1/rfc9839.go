package bundlev1

import "unicode/utf8"

// isValidAssignablesText reports whether s is well-formed UTF-8 (RFC 3629) containing
// exclusively RFC 9839 Unicode Assignables (NPB1-FRAME-005).
func isValidAssignablesText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !isUnicodeAssignable(r) {
			return false
		}
	}
	return true
}

func isUnicodeAssignable(r rune) bool {
	switch {
	case r == 0x09 || r == 0x0A || r == 0x0D:
		return true
	case r >= 0x20 && r <= 0x7E:
		return true
	case r >= 0xA0 && r <= 0xD7FF:
		return true
	case r >= 0xE000 && r <= 0xFDCF:
		return true
	case r >= 0xFDF0 && r <= 0xFFFD:
		return true
	case r >= 0x10000 && r <= 0x10FFFF:
		// Exclude noncharacters U+nFFFE and U+nFFFF on every supplementary plane.
		return (r & 0xFFFE) != 0xFFFE
	default:
		return false
	}
}
