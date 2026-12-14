package ui

import (
	"golang.org/x/term"

	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

// DisplayConfig captures terminal capabilities and color/width settings for nitpicking.
type DisplayConfig struct {
	IsTTY      bool
	Color      bool
	ErrColor   bool
	Accessible bool
	Width      int
	ErrWidth   int
}

// ResolveDisplayConfig determines TTY, color, accessibility, and viewport width
// following the precedence in NITPICKING_UI_DESIGN.html.
func ResolveDisplayConfig(streams shared.IOStreams, env shared.EnvLookup) DisplayConfig {
	getEnv := func(k string) string {
		if env == nil {
			return ""
		}
		return env(k)
	}

	noColor := getEnv("NO_COLOR") != ""
	termDumb := getEnv("TERM") == "dumb"
	accessible := termDumb || getEnv("ACCESSIBLE") == "1"
	clicolorForce := getEnv("CLICOLOR_FORCE")
	colorForce := clicolorForce != "" && clicolorForce != "0"

	isTTY := streams.StdoutIsTTY || (colorForce && !noColor && !termDumb)
	color := isTTY && !noColor && !termDumb
	errColor := (streams.StderrIsTTY || colorForce) && !noColor && !termDumb

	width := 80
	if streams.StdoutIsTTY && streams.StdoutFD != 0 {
		if w, _, err := term.GetSize(int(streams.StdoutFD)); err == nil && w > 0 { // #nosec G115 -- valid terminal fd
			width = w
		}
	}
	errWidth := 80
	if streams.StderrIsTTY && streams.StderrFD != 0 {
		if w, _, err := term.GetSize(int(streams.StderrFD)); err == nil && w > 0 { // #nosec G115 -- valid terminal fd
			errWidth = w
		}
	}

	return DisplayConfig{
		IsTTY:      isTTY,
		Color:      color,
		ErrColor:   errColor,
		Accessible: accessible,
		Width:      width,
		ErrWidth:   errWidth,
	}
}
