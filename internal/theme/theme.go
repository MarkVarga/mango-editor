// Package theme defines the official color palettes and pre-compiled Lip Gloss
// styles for Mango Editor (mg): Mango Midnight Dusk (dark) and Mango Sunlit
// Parchment (light).
package theme

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// Palette defines the raw hex color tokens for a Mango Editor theme.
type Palette struct {
	Name        string
	DisplayName string
	IsDark      bool

	Background  string
	Foreground  string
	Subtle      string
	ActiveLine  string
	StatusBG    string
	StatusFG    string
	PopupBG     string
	SelectionBG string
	Accent      string
	AccentFG    string
	Keyword     string
	Type        string
	Function    string
	String      string
	Number      string
	Comment     string
	Error       string
	Warning     string
}

// MangoMidnightDusk is the default low-light dark theme.
var MangoMidnightDusk = Palette{
	Name:        "mango-midnight-dusk",
	DisplayName: "Mango Midnight Dusk (Dark)",
	IsDark:      true,
	Background:  "#19161D",
	Foreground:  "#EDE6DC",
	Subtle:      "#4A4352",
	ActiveLine:  "#26202D",
	StatusBG:    "#282330",
	StatusFG:    "#D6CFC7",
	PopupBG:     "#231E29",
	SelectionBG: "#3A2F4A",
	Accent:      "#F2A65A",
	AccentFG:    "#19161D",
	Keyword:     "#E07A5F",
	Type:        "#72C1D6",
	Function:    "#E8B885",
	String:      "#F2A65A",
	Number:      "#D49A6A",
	Comment:     "#8AB17D",
	Error:       "#F2645A",
	Warning:     "#F2A65A",
}

// MangoSunlitParchment is the high-contrast daylight theme on warm paper.
var MangoSunlitParchment = Palette{
	Name:        "mango-sunlit-parchment",
	DisplayName: "Mango Sunlit Parchment (Light)",
	IsDark:      false,
	Background:  "#F5F2EA",
	Foreground:  "#1C1B18",
	Subtle:      "#8F8A7E",
	ActiveLine:  "#ECE7DB",
	StatusBG:    "#E2DDD0",
	StatusFG:    "#2E2C27",
	PopupBG:     "#EAE5D9",
	SelectionBG: "#DDD4C2",
	Accent:      "#C2410C",
	AccentFG:    "#FAF8F2",
	Keyword:     "#C2410C",
	Type:        "#0E7490",
	Function:    "#0F766E",
	String:      "#854D0E",
	Number:      "#6B21A8",
	Comment:     "#365314",
	Error:       "#B91C1C",
	Warning:     "#B45309",
}

// All returns all built-in palettes in display order.
func All() []Palette {
	return []Palette{MangoMidnightDusk, MangoSunlitParchment}
}

// Default returns the default palette (Mango Midnight Dusk).
func Default() Palette { return MangoMidnightDusk }

// ByName looks up a palette by canonical name or short alias ("dark", "light").
func ByName(name string) (Palette, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "mango-midnight-dusk", "dark", "dusk", "midnight":
		return MangoMidnightDusk, true
	case "mango-sunlit-parchment", "light", "parchment", "sunlit":
		return MangoSunlitParchment, true
	default:
		return Default(), false
	}
}

// Color converts a hex string to a Lip Gloss v2 color.Color (TrueColor with
// automatic ANSI 256/16 downsampling by Lip Gloss v2).
func Color(hex string) color.Color { return lipgloss.Color(hex) }

// WithOverrides returns a copy of p with any valid semantic color overrides
// applied from overrides (keys match config.json customColors).
func (p Palette) WithOverrides(overrides map[string]string) Palette {
	if len(overrides) == 0 {
		return p
	}
	for k, v := range overrides {
		if len(v) != 7 || v[0] != '#' {
			continue
		}
		switch k {
		case "background":
			p.Background = v
		case "foreground":
			p.Foreground = v
		case "subtle":
			p.Subtle = v
		case "activeLine":
			p.ActiveLine = v
		case "statusBG":
			p.StatusBG = v
		case "statusFG":
			p.StatusFG = v
		case "popupBG":
			p.PopupBG = v
		case "selectionBG":
			p.SelectionBG = v
		case "accent":
			p.Accent = v
		case "accentFG":
			p.AccentFG = v
		case "keyword":
			p.Keyword = v
		case "type":
			p.Type = v
		case "function":
			p.Function = v
		case "string":
			p.String = v
		case "number":
			p.Number = v
		case "comment":
			p.Comment = v
		case "error":
			p.Error = v
		case "warning":
			p.Warning = v
		}
	}
	return p
}

// Styles holds pre-compiled Lip Gloss styles for a Palette.
type Styles struct {
	Palette        Palette
	Editor         lipgloss.Style
	Gutter         lipgloss.Style
	GutterActive   lipgloss.Style
	ActiveLine     lipgloss.Style
	StatusBar      lipgloss.Style
	ModeBadge      lipgloss.Style
	Cursor         lipgloss.Style
	SyntaxKeyword  lipgloss.Style
	SyntaxType     lipgloss.Style
	SyntaxFunction lipgloss.Style
	SyntaxString   lipgloss.Style
	SyntaxNumber   lipgloss.Style
	SyntaxComment  lipgloss.Style
	SyntaxError    lipgloss.Style
}

// NewStyles compiles p into reusable Lip Gloss styles.
func NewStyles(p Palette) Styles {
	return Styles{
		Palette: p,
		Editor: lipgloss.NewStyle().
			Background(Color(p.Background)).
			Foreground(Color(p.Foreground)),
		Gutter: lipgloss.NewStyle().
			Background(Color(p.Background)).
			Foreground(Color(p.Subtle)),
		GutterActive: lipgloss.NewStyle().
			Background(Color(p.ActiveLine)).
			Foreground(Color(p.Accent)).
			Bold(true),
		ActiveLine: lipgloss.NewStyle().
			Background(Color(p.ActiveLine)),
		StatusBar: lipgloss.NewStyle().
			Background(Color(p.StatusBG)).
			Foreground(Color(p.StatusFG)),
		ModeBadge: lipgloss.NewStyle().
			Background(Color(p.Accent)).
			Foreground(Color(p.AccentFG)).
			Bold(true).
			Padding(0, 1),
		Cursor: lipgloss.NewStyle().
			Background(Color(p.Accent)).
			Foreground(Color(p.AccentFG)),
		SyntaxKeyword:  lipgloss.NewStyle().Foreground(Color(p.Keyword)).Bold(true),
		SyntaxType:     lipgloss.NewStyle().Foreground(Color(p.Type)),
		SyntaxFunction: lipgloss.NewStyle().Foreground(Color(p.Function)),
		SyntaxString:   lipgloss.NewStyle().Foreground(Color(p.String)),
		SyntaxNumber:   lipgloss.NewStyle().Foreground(Color(p.Number)),
		SyntaxComment:  lipgloss.NewStyle().Foreground(Color(p.Comment)).Italic(true),
		SyntaxError:    lipgloss.NewStyle().Foreground(Color(p.Error)).Underline(true),
	}
}
