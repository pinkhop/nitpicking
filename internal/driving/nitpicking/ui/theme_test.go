package ui_test

import (
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

func TestResolveDisplayConfig_Color256Detection(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		isTTY        bool
		env          map[string]string
		wantColor    bool
		wantColor256 bool
	}{
		{
			name:         "xterm-256color TTY enables 256-color",
			isTTY:        true,
			env:          map[string]string{"TERM": "xterm-256color"},
			wantColor:    true,
			wantColor256: true,
		},
		{
			name:         "COLORTERM truecolor enables 256-color even with basic TERM",
			isTTY:        true,
			env:          map[string]string{"TERM": "xterm", "COLORTERM": "truecolor"},
			wantColor:    true,
			wantColor256: true,
		},
		{
			name:         "basic xterm without COLORTERM falls back to 16-color",
			isTTY:        true,
			env:          map[string]string{"TERM": "xterm"},
			wantColor:    true,
			wantColor256: false,
		},
		{
			name:         "vt100 falls back to 16-color",
			isTTY:        true,
			env:          map[string]string{"TERM": "vt100"},
			wantColor:    true,
			wantColor256: false,
		},
		{
			name:         "modern ghostty TERM enables 256-color",
			isTTY:        true,
			env:          map[string]string{"TERM": "xterm-ghostty"},
			wantColor:    true,
			wantColor256: true,
		},
		{
			name:         "NO_COLOR disables both color and 256-color",
			isTTY:        true,
			env:          map[string]string{"TERM": "xterm-256color", "NO_COLOR": "1"},
			wantColor:    false,
			wantColor256: false,
		},
		{
			name:         "CLICOLOR_FORCE without TERM enables 256-color",
			isTTY:        false,
			env:          map[string]string{"CLICOLOR_FORCE": "1"},
			wantColor:    true,
			wantColor256: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			streams := shared.IOStreams{StdoutIsTTY: tc.isTTY}
			envLookup := func(k string) string { return tc.env[k] }

			// When
			cfg := ui.ResolveDisplayConfig(streams, envLookup)

			// Then
			if cfg.Color != tc.wantColor {
				t.Fatalf("Color = %v, want %v", cfg.Color, tc.wantColor)
			}
			if cfg.Color256 != tc.wantColor256 {
				t.Fatalf("Color256 = %v, want %v", cfg.Color256, tc.wantColor256)
			}
		})
	}
}

func TestNewThemeForConfig_MarkdownPaletteProfiles(t *testing.T) {
	t.Parallel()

	t.Run("256-color uses Bright Glacier scoped Markdown tokens", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Color256: true, Width: 80}

		// When
		theme := ui.NewThemeForConfig(cfg)

		// Then
		if !theme.Enabled || !theme.Color256 {
			t.Fatalf("expected Enabled=true and Color256=true, got Enabled=%v Color256=%v", theme.Enabled, theme.Color256)
		}
		h2 := theme.S(theme.MDH2, "## Section")
		code := theme.S(theme.MDCode, "cmd")
		if !strings.Contains(h2, "38;5;117") {
			t.Fatalf("expected H2 to use ANSI 256 color 117, got %q", h2)
		}
		if !strings.Contains(code, "38;5;115") {
			t.Fatalf("expected inline code to use ANSI 256 color 115, got %q", code)
		}
	})

	t.Run("16-color fallback avoids 256-color escape sequences in Markdown tokens", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Color256: false, Width: 80}

		// When
		theme := ui.NewThemeForConfig(cfg)

		// Then
		if !theme.Enabled || theme.Color256 {
			t.Fatalf("expected Enabled=true and Color256=false, got Enabled=%v Color256=%v", theme.Enabled, theme.Color256)
		}
		for _, rendered := range []string{
			theme.S(theme.MDH1, "# H1"),
			theme.S(theme.MDH2, "## H2"),
			theme.S(theme.MDH3, "### H3"),
			theme.S(theme.MDH4, "#### H4"),
			theme.S(theme.MDCode, "`code`"),
			theme.S(theme.MDTableHeader, "Col"),
			theme.S(theme.MDOrdered, "1. "),
		} {
			if strings.Contains(rendered, "38;5;") {
				t.Fatalf("expected 16-color fallback to avoid 256-color escapes, got %q", rendered)
			}
			if !strings.Contains(rendered, "\x1b[") {
				t.Fatalf("expected ANSI styling in 16-color mode, got %q", rendered)
			}
		}
	})

	t.Run("NO_COLOR disables all Markdown ANSI styling", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: false, Color256: false, Width: 80}

		// When
		theme := ui.NewThemeForConfig(cfg)

		// Then
		if theme.Enabled || theme.Color256 {
			t.Fatalf("expected Enabled=false and Color256=false, got Enabled=%v Color256=%v", theme.Enabled, theme.Color256)
		}
		if got := theme.S(theme.MDH1, "# H1"); got != "# H1" {
			t.Fatalf("expected unstyled output under NO_COLOR, got %q", got)
		}
	})

	t.Run("ACCESSIBLE=1 disables theme even if Color is true", func(t *testing.T) {
		t.Parallel()

		// Given
		cfg := ui.DisplayConfig{IsTTY: true, Color: true, Color256: true, Accessible: true, Width: 80}

		// When
		theme := ui.NewThemeForConfig(cfg)

		// Then
		if theme.Enabled || theme.Color256 {
			t.Fatalf("expected Enabled=false and Color256=false under Accessible, got Enabled=%v Color256=%v", theme.Enabled, theme.Color256)
		}
		if got := theme.S(theme.Cyan, "NP-hqk068"); got != "NP-hqk068" {
			t.Fatalf("expected unstyled output under Accessible, got %q", got)
		}
	})
}

func TestResolveDisplayConfig_AccessibleDisablesColor(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		isTTY     bool
		env       map[string]string
		wantIsTTY bool
	}{
		{
			name:      "ACCESSIBLE=1 on TTY disables all color flags while preserving IsTTY",
			isTTY:     true,
			env:       map[string]string{"TERM": "xterm-256color", "ACCESSIBLE": "1"},
			wantIsTTY: true,
		},
		{
			name:      "ACCESSIBLE=1 with CLICOLOR_FORCE=1 on non-TTY disables color and IsTTY",
			isTTY:     false,
			env:       map[string]string{"TERM": "xterm-256color", "CLICOLOR_FORCE": "1", "ACCESSIBLE": "1"},
			wantIsTTY: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			streams := shared.IOStreams{StdoutIsTTY: tc.isTTY, StderrIsTTY: tc.isTTY}
			envLookup := func(k string) string { return tc.env[k] }

			// When
			cfg := ui.ResolveDisplayConfig(streams, envLookup)

			// Then
			if !cfg.Accessible {
				t.Fatalf("Accessible = false, want true")
			}
			if cfg.IsTTY != tc.wantIsTTY {
				t.Fatalf("IsTTY = %v, want %v", cfg.IsTTY, tc.wantIsTTY)
			}
			if cfg.Color || cfg.Color256 || cfg.ErrColor || cfg.TTYColor {
				t.Fatalf("expected all color flags false under ACCESSIBLE=1, got Color=%v Color256=%v ErrColor=%v TTYColor=%v",
					cfg.Color, cfg.Color256, cfg.ErrColor, cfg.TTYColor)
			}
		})
	}
}
