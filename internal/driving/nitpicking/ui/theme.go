package ui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// Theme provides semantic Lip Gloss styles adhering to NITPICKING_UI_DESIGN.html.
type Theme struct {
	Enabled bool

	CyanBold    lipgloss.Style
	Cyan        lipgloss.Style
	MagentaBold lipgloss.Style
	Magenta     lipgloss.Style
	GreenBold   lipgloss.Style
	Green       lipgloss.Style
	YellowBold  lipgloss.Style
	Yellow      lipgloss.Style
	RedBold     lipgloss.Style
	Red         lipgloss.Style
	BlueBold    lipgloss.Style
	Blue        lipgloss.Style
	WhiteBold   lipgloss.Style
	Dim         lipgloss.Style

	// Scoped audit event styles (ticket history only)
	RoseBold   lipgloss.Style
	IndigoBold lipgloss.Style
	OrangeBold lipgloss.Style

	// Banners & highlights
	BannerDryRun lipgloss.Style
	BannerErr    lipgloss.Style
	BannerOK     lipgloss.Style
	SearchMatch  lipgloss.Style
	FocusLine    lipgloss.Style
	HeadingMD    lipgloss.Style
	CodeMD       lipgloss.Style
}

// NewTheme builds a Theme with color enabled or disabled.
func NewTheme(enabled bool) Theme {
	if !enabled {
		return Theme{Enabled: false}
	}
	return Theme{
		Enabled:     true,
		CyanBold:    lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true),
		Cyan:        lipgloss.NewStyle().Foreground(lipgloss.Color("6")),
		MagentaBold: lipgloss.NewStyle().Foreground(lipgloss.Color("5")).Bold(true),
		Magenta:     lipgloss.NewStyle().Foreground(lipgloss.Color("5")),
		GreenBold:   lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true),
		Green:       lipgloss.NewStyle().Foreground(lipgloss.Color("2")),
		YellowBold:  lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true),
		Yellow:      lipgloss.NewStyle().Foreground(lipgloss.Color("3")),
		RedBold:     lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true),
		Red:         lipgloss.NewStyle().Foreground(lipgloss.Color("1")),
		BlueBold:    lipgloss.NewStyle().Foreground(lipgloss.Color("4")).Bold(true),
		Blue:        lipgloss.NewStyle().Foreground(lipgloss.Color("4")),
		WhiteBold:   lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true),
		Dim:         lipgloss.NewStyle().Faint(true),

		RoseBold:   lipgloss.NewStyle().Foreground(lipgloss.Color("205")).Bold(true),
		IndigoBold: lipgloss.NewStyle().Foreground(lipgloss.Color("105")).Bold(true),
		OrangeBold: lipgloss.NewStyle().Foreground(lipgloss.Color("209")).Bold(true),

		BannerDryRun: lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Background(lipgloss.Color("58")).Bold(true),
		BannerErr:    lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Background(lipgloss.Color("52")).Bold(true),
		BannerOK:     lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Background(lipgloss.Color("22")).Bold(true),
		SearchMatch:  lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Background(lipgloss.Color("58")).Bold(true),
		FocusLine:    lipgloss.NewStyle().Background(lipgloss.Color("17")),
		HeadingMD:    lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true),
		CodeMD:       lipgloss.NewStyle().Faint(true),
	}
}

func (t Theme) S(st lipgloss.Style, text string) string {
	if !t.Enabled || text == "" {
		return text
	}
	return st.Render(text)
}

func (t Theme) Priority(p crdt.Priority) string {
	s := string(p)
	switch p {
	case crdt.PriorityP0:
		return t.S(t.RedBold, s)
	case crdt.PriorityP1:
		return t.S(t.YellowBold, s)
	case crdt.PriorityP2:
		return s
	case crdt.PriorityP3, crdt.PriorityP4:
		return t.S(t.Dim, s)
	default:
		return s
	}
}

func (t Theme) State(st crdt.State) string {
	s := string(st)
	switch st {
	case crdt.StateOpen:
		return t.S(t.Green, s)
	case crdt.StateDeferred:
		return t.S(t.Yellow, s)
	case crdt.StateClosed:
		return t.S(t.Dim, s)
	default:
		return s
	}
}

func (t Theme) StatePadded(st crdt.State, width int) string {
	pad := max(0, width-len(st))
	return t.State(st) + strings.Repeat(" ", pad)
}

func (t Theme) Rule(width int) string {
	w := max(40, min(width, 100))
	return t.S(t.Dim, strings.Repeat("─", w))
}

func (t Theme) SectionHeader(title string, width int) string {
	w := max(40, min(width, 100))
	rem := max(3, w-len(title)-1)
	return t.S(t.WhiteBold, title) + " " + t.S(t.Dim, strings.Repeat("─", rem))
}
