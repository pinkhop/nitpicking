// Package render implements stateless human-readable TTY and piped TSV
// renderers for the nitpicking CLI.
package render

import (
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

// Mode selects TTY-formatted human presentation vs. plain piped output.
type Mode int

const (
	ModePiped Mode = iota
	ModeTTY
)

// ColorMode selects ANSI color capability.
type ColorMode int

const (
	ColorNone ColorMode = iota
	Color16
	ColorANSI
)

// Config configures rendering behavior from terminal state and environment.
type Config struct {
	StdoutIsTTY bool
	StderrIsTTY bool
	TermWidth   int
	NoColor     string
	ColorForce  string
	Term        string
	Now         func() time.Time
}

// Resolved captures the resolved output mode, color mode, and viewport width.
type Resolved struct {
	Mode        Mode
	Color       ColorMode
	StderrColor ColorMode
	Width       int
	Now         time.Time
}

// Resolve computes the effective output mode, color modes, and viewport width.
// Precedence follows NITPICKING_UI_DESIGN.html Section 18:
// NO_COLOR > TERM=dumb > CLICOLOR_FORCE > TTY > piped.
func (c Config) Resolve() Resolved {
	width := c.TermWidth
	if width <= 0 {
		width = 80
	}
	now := time.Now().UTC()
	if c.Now != nil {
		now = c.Now().UTC()
	}

	var mode Mode
	if c.StdoutIsTTY {
		mode = ModeTTY
	}

	colorDisabled := c.NoColor != "" || c.Term == "dumb"
	colorForced := !colorDisabled && c.ColorForce != "" && c.ColorForce != "0"

	if colorForced {
		mode = ModeTTY
	}

	var stdoutColor ColorMode
	if !colorDisabled && (mode == ModeTTY) {
		if c.Term == "xterm" {
			stdoutColor = Color16
		} else {
			stdoutColor = ColorANSI
		}
	}

	var stderrColor ColorMode
	if !colorDisabled && (c.StderrIsTTY || colorForced) {
		if c.Term == "xterm" {
			stderrColor = Color16
		} else {
			stderrColor = ColorANSI
		}
	}

	return Resolved{
		Mode:        mode,
		Color:       stdoutColor,
		StderrColor: stderrColor,
		Width:       width,
		Now:         now,
	}
}

// Palette provides semantic ANSI styling functions that become no-ops under ColorNone.
type Palette struct {
	color ColorMode
}

// NewPalette returns a Palette for the given ColorMode.
func NewPalette(c ColorMode) Palette {
	return Palette{color: c}
}

func (p Palette) wrap(ansi16, ansi256, s string) string {
	switch p.color {
	case ColorNone:
		return s
	case Color16:
		return ansi16 + s + "\x1b[0m"
	case ColorANSI:
		return ansi256 + s + "\x1b[0m"
	default:
		return s
	}
}

// Bold renders s in bold.
func (p Palette) Bold(s string) string { return p.wrap("\x1b[1m", "\x1b[1m", s) }

// Dim renders s in dim/faint style.
func (p Palette) Dim(s string) string { return p.wrap("\x1b[2m", "\x1b[2m", s) }

// Italic renders s in italic.
func (p Palette) Italic(s string) string { return p.wrap("\x1b[3m", "\x1b[3m", s) }

// Underline renders s underlined.
func (p Palette) Underline(s string) string { return p.wrap("\x1b[4m", "\x1b[4m", s) }

// Strikethrough renders s with strikethrough.
func (p Palette) Strikethrough(s string) string { return p.wrap("\x1b[9m", "\x1b[9m", s) }

// Red renders s in semantic error / P0 red.
func (p Palette) Red(s string) string { return p.wrap("\x1b[31m", "\x1b[38;5;203m", s) }

// Orange renders s in semantic warning / P1 / claimed orange-yellow.
func (p Palette) Orange(s string) string { return p.wrap("\x1b[33m", "\x1b[38;5;214m", s) }

// Blue renders s in semantic accent / info blue.
func (p Palette) Blue(s string) string { return p.wrap("\x1b[34m", "\x1b[38;5;75m", s) }

// Green renders s in semantic healthy / ready green.
func (p Palette) Green(s string) string { return p.wrap("\x1b[32m", "\x1b[38;5;78m", s) }

// Gray renders s in muted gray.
func (p Palette) Gray(s string) string { return p.wrap("\x1b[90m", "\x1b[38;5;244m", s) }

// Cyan renders s in semantic identifier / label cyan.
func (p Palette) Cyan(s string) string { return p.wrap("\x1b[36m", "\x1b[38;5;80m", s) }

// Priority styles a canonical priority token.
func (p Palette) Priority(pri nitpicking.Priority) string {
	s := string(pri)
	switch pri {
	case nitpicking.PriorityP0:
		return p.Red(p.Bold(s))
	case nitpicking.PriorityP1:
		return p.Orange(s)
	case nitpicking.PriorityP2:
		return p.Blue(s)
	case nitpicking.PriorityP3, nitpicking.PriorityP4:
		return p.Gray(s)
	default:
		return s
	}
}

// State styles a canonical state token.
func (p Palette) State(st nitpicking.State) string {
	s := string(st)
	switch st {
	case nitpicking.StateOpen:
		return p.Green(s)
	case nitpicking.StateDeferred:
		return p.Orange(s)
	case nitpicking.StateClosed:
		return p.Gray(s)
	default:
		return s
	}
}
