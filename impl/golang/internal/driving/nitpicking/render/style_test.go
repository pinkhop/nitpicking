package render

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestConfigResolve_Precedence(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		cfg       Config
		wantMode  Mode
		wantColor ColorMode
		wantErrC  ColorMode
		wantWidth int
	}{
		{
			name:      "interactive TTY defaults to ANSI color and 80 width",
			cfg:       Config{StdoutIsTTY: true, StderrIsTTY: true},
			wantMode:  ModeTTY,
			wantColor: ColorANSI,
			wantErrC:  ColorANSI,
			wantWidth: 80,
		},
		{
			name:      "piped stdout defaults to piped mode with zero ANSI",
			cfg:       Config{StdoutIsTTY: false, StderrIsTTY: false, TermWidth: 120},
			wantMode:  ModePiped,
			wantColor: ColorNone,
			wantErrC:  ColorNone,
			wantWidth: 120,
		},
		{
			name:      "NO_COLOR overrides CLICOLOR_FORCE while preserving TTY layout",
			cfg:       Config{StdoutIsTTY: true, StderrIsTTY: true, NoColor: "1", ColorForce: "1"},
			wantMode:  ModeTTY,
			wantColor: ColorNone,
			wantErrC:  ColorNone,
			wantWidth: 80,
		},
		{
			name:      "TERM dumb disables color and overrides CLICOLOR_FORCE",
			cfg:       Config{StdoutIsTTY: true, StderrIsTTY: true, Term: "dumb", ColorForce: "1"},
			wantMode:  ModeTTY,
			wantColor: ColorNone,
			wantErrC:  ColorNone,
			wantWidth: 80,
		},
		{
			name:      "CLICOLOR_FORCE enables TTY layout and color even when piped",
			cfg:       Config{StdoutIsTTY: false, StderrIsTTY: false, ColorForce: "1"},
			wantMode:  ModeTTY,
			wantColor: ColorANSI,
			wantErrC:  ColorANSI,
			wantWidth: 80,
		},
		{
			name:      "CLICOLOR_FORCE zero does not force color",
			cfg:       Config{StdoutIsTTY: false, StderrIsTTY: false, ColorForce: "0"},
			wantMode:  ModePiped,
			wantColor: ColorNone,
			wantErrC:  ColorNone,
			wantWidth: 80,
		},
		{
			name:      "TERM xterm selects 16-color degradation",
			cfg:       Config{StdoutIsTTY: true, StderrIsTTY: true, Term: "xterm", TermWidth: 60},
			wantMode:  ModeTTY,
			wantColor: Color16,
			wantErrC:  Color16,
			wantWidth: 60,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given: tc.cfg
			// When:
			got := tc.cfg.Resolve()

			// Then:
			if diff := cmp.Diff(tc.wantMode, got.Mode); diff != "" {
				t.Errorf("Mode mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantColor, got.Color); diff != "" {
				t.Errorf("Color mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantErrC, got.StderrColor); diff != "" {
				t.Errorf("StderrColor mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantWidth, got.Width); diff != "" {
				t.Errorf("Width mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestPalette_ColorNoneEmitsZeroEscapes(t *testing.T) {
	t.Parallel()

	// Given:
	pal := NewPalette(ColorNone)

	// When:
	got := []string{
		pal.Bold("x"),
		pal.Dim("x"),
		pal.Red("x"),
		pal.Orange("x"),
		pal.Blue("x"),
		pal.Green("x"),
		pal.Gray("x"),
		pal.Cyan("x"),
		pal.Italic("x"),
		pal.Underline("x"),
		pal.Strikethrough("x"),
	}

	// Then:
	for i, s := range got {
		if s != "x" {
			t.Errorf("palette helper %d emitted %q; want plain %q", i, s, "x")
		}
	}
}
