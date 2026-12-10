package forms

import (
	"bytes"
	"testing"
)

func TestPrompter_AccessibleModeAndThemeSelection(t *testing.T) {
	t.Parallel()

	t.Run("TERM=dumb and ACCESSIBLE=1 enable accessible mode", func(t *testing.T) {
		t.Parallel()
		pDumb := New(Options{Term: "dumb"})
		pAcc := New(Options{Accessible: "1"})
		pNorm := New(Options{Term: "xterm-256color"})
		if !pDumb.IsAccessible() {
			t.Errorf("expected TERM=dumb to enable accessible mode")
		}
		if !pAcc.IsAccessible() {
			t.Errorf("expected ACCESSIBLE=1 to enable accessible mode")
		}
		if pNorm.IsAccessible() {
			t.Errorf("expected normal xterm-256color not to force accessible mode")
		}
	})

	t.Run("BlueFocusTheme builds styles for color and NO_COLOR", func(t *testing.T) {
		t.Parallel()
		var stderr bytes.Buffer
		pColor := New(Options{Stdin: bytes.NewReader(nil), Stderr: &stderr})
		pNoColor := New(Options{Stdin: bytes.NewReader(nil), Stderr: &stderr, NoColor: "1"})

		if s := pColor.BlueFocusTheme(true); s == nil {
			t.Errorf("expected non-nil color theme")
		}
		if s := pNoColor.BlueFocusTheme(false); s == nil {
			t.Errorf("expected non-nil NO_COLOR theme")
		}
	})
}
