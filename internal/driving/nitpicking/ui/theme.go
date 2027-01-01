package ui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// Theme provides semantic Lip Gloss styles adhering to NITPICKING_UI_DESIGN.html.
type Theme struct {
	Enabled  bool
	Color256 bool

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

	// Scoped Markdown palette (Bright Glacier 256-color with 16-color neutral fallback)
	MDH1          lipgloss.Style
	MDH2          lipgloss.Style
	MDH3          lipgloss.Style
	MDH4          lipgloss.Style
	MDBold        lipgloss.Style
	MDItalic      lipgloss.Style
	MDStrike      lipgloss.Style
	MDCode        lipgloss.Style
	MDCodeBlock   lipgloss.Style
	MDLink        lipgloss.Style
	MDQuote       lipgloss.Style
	MDBullet      lipgloss.Style
	MDOrdered     lipgloss.Style
	MDTableHeader lipgloss.Style
	MDTableRule   lipgloss.Style
}

// NewTheme builds a Theme with color enabled (256-color capable) or disabled.
func NewTheme(enabled bool) Theme {
	return NewThemeForConfig(DisplayConfig{Color: enabled, Color256: enabled})
}

// NewThemeForConfig builds a Theme honoring Color, Color256, and Accessible capabilities.
func NewThemeForConfig(cfg DisplayConfig) Theme {
	if !cfg.Color || cfg.Accessible {
		return Theme{Enabled: false, Color256: false}
	}
	t := Theme{
		Enabled:     true,
		Color256:    cfg.Color256,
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

		MDBold:      lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true),
		MDItalic:    lipgloss.NewStyle().Italic(true),
		MDStrike:    lipgloss.NewStyle().Faint(true).Strikethrough(true),
		MDCodeBlock: lipgloss.NewStyle().Faint(true),
		MDLink:      lipgloss.NewStyle().Foreground(lipgloss.Color("4")).Underline(true),
		MDQuote:     lipgloss.NewStyle().Faint(true),
		MDBullet:    lipgloss.NewStyle().Faint(true),
		MDTableRule: lipgloss.NewStyle().Faint(true),
	}

	if cfg.Color256 {
		t.MDH1 = lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true).Underline(true)
		t.MDH2 = lipgloss.NewStyle().Foreground(lipgloss.Color("117")).Bold(true)
		t.MDH3 = lipgloss.NewStyle().Foreground(lipgloss.Color("159")).Bold(true).Italic(true)
		t.MDH4 = lipgloss.NewStyle().Foreground(lipgloss.Color("153")).Italic(true)
		t.MDCode = lipgloss.NewStyle().Foreground(lipgloss.Color("115"))
		t.MDOrdered = lipgloss.NewStyle().Foreground(lipgloss.Color("117"))
		t.MDTableHeader = lipgloss.NewStyle().Foreground(lipgloss.Color("153")).Bold(true)
	} else {
		t.MDH1 = lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true).Underline(true)
		t.MDH2 = lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true)
		t.MDH3 = lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true).Italic(true)
		t.MDH4 = lipgloss.NewStyle().Faint(true).Italic(true)
		t.MDCode = lipgloss.NewStyle().Faint(true)
		t.MDOrdered = lipgloss.NewStyle().Faint(true)
		t.MDTableHeader = lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true)
	}
	return t
}

func (t Theme) S(st lipgloss.Style, text string) string {
	if !t.Enabled || text == "" {
		return text
	}
	return st.Render(text)
}

func (t Theme) Priority(p crdt.Priority) string {
	return t.S(t.priorityStyle(p), string(p))
}

func (t Theme) priorityStyle(p crdt.Priority) lipgloss.Style {
	switch p {
	case crdt.PriorityP0:
		return t.RedBold
	case crdt.PriorityP1:
		return t.YellowBold
	case crdt.PriorityP2:
		return lipgloss.NewStyle()
	case crdt.PriorityP3, crdt.PriorityP4:
		return t.Dim
	default:
		return lipgloss.NewStyle()
	}
}

func (t Theme) State(st crdt.State) string {
	return t.S(t.stateStyle(st), string(st))
}

func (t Theme) stateStyle(st crdt.State) lipgloss.Style {
	switch st {
	case crdt.StateOpen:
		return t.Green
	case crdt.StateDeferred:
		return t.Yellow
	case crdt.StateClosed:
		return t.Dim
	default:
		return lipgloss.NewStyle()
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
	rem := max(3, w-len([]rune(title))-1)
	return t.S(t.WhiteBold, title) + " " + t.S(t.Dim, strings.Repeat("─", rem))
}
