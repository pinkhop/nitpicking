package ui

import (
	"strings"

	"golang.org/x/term"

	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

// DisplayConfig captures terminal capabilities and color/width settings for nitpicking.
type DisplayConfig struct {
	IsTTY      bool
	ErrIsTTY   bool
	Color      bool
	Color256   bool
	ErrColor   bool
	TTYColor   bool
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

	isTTY := streams.StdoutIsTTY || (colorForce && !noColor && !accessible)
	color := isTTY && !noColor && !accessible
	color256 := color && supports256Color(getEnv("TERM"), getEnv("COLORTERM"))
	errColor := (streams.StderrIsTTY || colorForce) && !noColor && !accessible
	ttyColor := !noColor && !accessible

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
		ErrIsTTY:   streams.StderrIsTTY,
		Color:      color,
		Color256:   color256,
		ErrColor:   errColor,
		TTYColor:   ttyColor,
		Accessible: accessible,
		Width:      width,
		ErrWidth:   errWidth,
	}
}

func supports256Color(termName, colorTerm string) bool {
	ct := strings.ToLower(strings.TrimSpace(colorTerm))
	if ct == "truecolor" || ct == "24bit" {
		return true
	}
	t := strings.ToLower(strings.TrimSpace(termName))
	if t == "" {
		return true
	}
	for _, token := range []string{"256color", "direct", "kitty", "alacritty", "wezterm", "ghostty", "foot", "contour"} {
		if strings.Contains(t, token) {
			return true
		}
	}
	return false
}
