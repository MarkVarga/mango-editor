// Package theme defines the official color palettes and pre-compiled Lip Gloss
// styles for Mango Editor (mg), including Mango Midnight Dusk, Sunlit
// Parchment, and five vision-science-calibrated dark/light pairs (Quietude,
// Clarity, Ink, Canopy, and the Optic hybrid).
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
	Description string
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
	Description: "Classic warm plum-charcoal with amber accents",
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
	Description: "Classic warm paper with terracotta accents",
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

// MangoQuietudeSlate is an OKLCH iso-luminant, bounded-chroma dark theme on
// neutral mineral slate to prevent chromostereopsis during long sessions.
var MangoQuietudeSlate = Palette{
	Name:        "mango-quietude-slate",
	DisplayName: "Mango Quietude Slate (Dark)",
	Description: "OKLCH iso-luminant · bounded chroma · neutral slate",
	IsDark:      true,
	Background:  "#1A1D21",
	Foreground:  "#DCE0E6",
	Subtle:      "#6A7382",
	ActiveLine:  "#232830",
	StatusBG:    "#21262E",
	StatusFG:    "#C8CFD9",
	PopupBG:     "#20252C",
	SelectionBG: "#323E52",
	Accent:      "#76BDEE",
	AccentFG:    "#14171B",
	Keyword:     "#EB9C96",
	Type:        "#6BC3D8",
	Function:    "#91B5F1",
	String:      "#D4AE6C",
	Number:      "#C7A3E2",
	Comment:     "#86AA86",
	Error:       "#F38C8A",
	Warning:     "#E3B160",
}

// MangoQuietudeAlabaster is the OKLCH iso-luminant light companion to Quietude Slate.
var MangoQuietudeAlabaster = Palette{
	Name:        "mango-quietude-alabaster",
	DisplayName: "Mango Quietude Alabaster (Light)",
	Description: "OKLCH iso-luminant · bounded chroma · soft alabaster",
	IsDark:      false,
	Background:  "#F6F7F8",
	Foreground:  "#1E232A",
	Subtle:      "#757E8B",
	ActiveLine:  "#ECEFF2",
	StatusBG:    "#E5E9EE",
	StatusFG:    "#2B323B",
	PopupBG:     "#EDF0F3",
	SelectionBG: "#D3DFEE",
	Accent:      "#085F96",
	AccentFG:    "#F8F9FA",
	Keyword:     "#8E3E3A",
	Type:        "#016774",
	Function:    "#3D5896",
	String:      "#7A5103",
	Number:      "#6D4886",
	Comment:     "#4D714E",
	Error:       "#992B2D",
	Warning:     "#865400",
}

// MangoClarityNoir is a Modus-inspired dark theme targeting WCAG AAA (>= 7:1)
// contrast on every syntax token with deuteranopia-safe hue axes.
var MangoClarityNoir = Palette{
	Name:        "mango-clarity-noir",
	DisplayName: "Mango Clarity Noir (Dark)",
	Description: "WCAG AAA >=7:1 on every syntax token · CVD-safe",
	IsDark:      true,
	Background:  "#14161A",
	Foreground:  "#ECEEF2",
	Subtle:      "#7C8391",
	ActiveLine:  "#1F232A",
	StatusBG:    "#1D2128",
	StatusFG:    "#DDE1E8",
	PopupBG:     "#1B1F26",
	SelectionBG: "#2C3B57",
	Accent:      "#79C2FF",
	AccentFG:    "#101216",
	Keyword:     "#F09BE8",
	Type:        "#5DDAE0",
	Function:    "#8BBEFE",
	String:      "#E8BE62",
	Number:      "#C3AFFE",
	Comment:     "#A3BCA3",
	Error:       "#FF8F8D",
	Warning:     "#F7BC50",
}

// MangoClarityPaper is the WCAG AAA (>= 7:1) light companion to Clarity Noir.
var MangoClarityPaper = Palette{
	Name:        "mango-clarity-paper",
	DisplayName: "Mango Clarity Paper (Light)",
	Description: "WCAG AAA >=7:1 on every syntax token · CVD-safe",
	IsDark:      false,
	Background:  "#FBFBF9",
	Foreground:  "#16181C",
	Subtle:      "#6A707C",
	ActiveLine:  "#F0F1EE",
	StatusBG:    "#E8EAE6",
	StatusFG:    "#1E2229",
	PopupBG:     "#F2F3F0",
	SelectionBG: "#CFE0F7",
	Accent:      "#014990",
	AccentFG:    "#FBFBF9",
	Keyword:     "#7D1C6F",
	Type:        "#05585F",
	Function:    "#124391",
	String:      "#6F4502",
	Number:      "#573289",
	Comment:     "#3C583D",
	Error:       "#920917",
	Warning:     "#764503",
}

// MangoInkGraphite is a minimal-chroma, low-cognitive-load dark theme inspired
// by Alabaster: calm neutral keywords and gentle semantic accents.
var MangoInkGraphite = Palette{
	Name:        "mango-ink-graphite",
	DisplayName: "Mango Ink Graphite (Dark)",
	Description: "Minimal-chroma semantic · low visual noise · graphite",
	IsDark:      true,
	Background:  "#1C1E20",
	Foreground:  "#DCDEDB",
	Subtle:      "#75797E",
	ActiveLine:  "#25282B",
	StatusBG:    "#232629",
	StatusFG:    "#C9CCC8",
	PopupBG:     "#222528",
	SelectionBG: "#343E4B",
	Accent:      "#75BEE8",
	AccentFG:    "#16181A",
	Keyword:     "#E6E8E5",
	Type:        "#C5CCD4",
	Function:    "#84BFE9",
	String:      "#95C696",
	Number:      "#C4AAE4",
	Comment:     "#D7A76C",
	Error:       "#F48681",
	Warning:     "#E5B562",
}

// MangoInkVellum is the matte e-paper light companion to Ink Graphite.
var MangoInkVellum = Palette{
	Name:        "mango-ink-vellum",
	DisplayName: "Mango Ink Vellum (Light)",
	Description: "Minimal-chroma semantic · low visual noise · e-paper",
	IsDark:      false,
	Background:  "#F4F5F2",
	Foreground:  "#202224",
	Subtle:      "#767A78",
	ActiveLine:  "#EAECE7",
	StatusBG:    "#E2E5DF",
	StatusFG:    "#2B2E30",
	PopupBG:     "#ECEDE9",
	SelectionBG: "#D3DFEA",
	Accent:      "#04578A",
	AccentFG:    "#F7F8F5",
	Keyword:     "#181A1C",
	Type:        "#3B4552",
	Function:    "#1B558A",
	String:      "#2A6336",
	Number:      "#634484",
	Comment:     "#7E4A00",
	Error:       "#972527",
	Warning:     "#835003",
}

// MangoCanopyMoss is a 555 nm botanical-rest dark theme tuned around peak
// human photopic sensitivity with reduced short-wavelength blue scatter.
var MangoCanopyMoss = Palette{
	Name:        "mango-canopy-moss",
	DisplayName: "Mango Canopy Moss (Dark)",
	Description: "555nm botanical rest · reduced blue-light scatter",
	IsDark:      true,
	Background:  "#1C211E",
	Foreground:  "#DEE3DA",
	Subtle:      "#6D7A71",
	ActiveLine:  "#252C28",
	StatusBG:    "#232A26",
	StatusFG:    "#CBD3C7",
	PopupBG:     "#222925",
	SelectionBG: "#34443A",
	Accent:      "#99C68B",
	AccentFG:    "#161B18",
	Keyword:     "#EC978C",
	Type:        "#79C8BE",
	Function:    "#A4C888",
	String:      "#D4BC75",
	Number:      "#D2A1D4",
	Comment:     "#8DAB8D",
	Error:       "#F58B88",
	Warning:     "#E2BC64",
}

// MangoCanopyOat is the glare-free oat-linen light companion to Canopy Moss.
var MangoCanopyOat = Palette{
	Name:        "mango-canopy-oat",
	DisplayName: "Mango Canopy Oat (Light)",
	Description: "555nm botanical rest · glare-free oat-linen",
	IsDark:      false,
	Background:  "#F3F5F0",
	Foreground:  "#1E2420",
	Subtle:      "#6F7A72",
	ActiveLine:  "#E9EDE5",
	StatusBG:    "#E1E6DC",
	StatusFG:    "#2A322D",
	PopupBG:     "#EAEFE6",
	SelectionBG: "#D2E0D2",
	Accent:      "#2F6332",
	AccentFG:    "#F5F7F2",
	Keyword:     "#8F3830",
	Type:        "#016260",
	Function:    "#34622F",
	String:      "#755405",
	Number:      "#754178",
	Comment:     "#4E6C52",
	Error:       "#942126",
	Warning:     "#7E5401",
}

// MangoOpticObsidian is the hybrid dark theme combining Quietude's OKLCH
// iso-luminance and bounded chroma with Clarity's strict WCAG AAA (>= 7:1)
// contrast on every token and CVD-safe hue axes.
var MangoOpticObsidian = Palette{
	Name:        "mango-optic-obsidian",
	DisplayName: "Mango Optic Obsidian (Dark)",
	Description: "Hybrid: OKLCH iso-luminant + WCAG AAA >=7:1 · CVD-safe",
	IsDark:      true,
	Background:  "#171A1F",
	Foreground:  "#E6E9EF",
	Subtle:      "#7A8290",
	ActiveLine:  "#21262E",
	StatusBG:    "#1F242C",
	StatusFG:    "#D4DAE3",
	PopupBG:     "#1E232B",
	SelectionBG: "#2F3D55",
	Accent:      "#80C8FD",
	AccentFG:    "#121519",
	Keyword:     "#EAA6DA",
	Type:        "#73D1D6",
	Function:    "#8DC4FE",
	String:      "#E0B972",
	Number:      "#C7B2F8",
	Comment:     "#A3C5A7",
	Error:       "#FF9B94",
	Warning:     "#EBBC69",
}

// MangoOpticDaylight is the OKLCH iso-luminant + WCAG AAA (>= 7:1) light
// companion to Optic Obsidian.
var MangoOpticDaylight = Palette{
	Name:        "mango-optic-daylight",
	DisplayName: "Mango Optic Daylight (Light)",
	Description: "Hybrid: OKLCH iso-luminant + WCAG AAA >=7:1 · CVD-safe",
	IsDark:      false,
	Background:  "#F8F9FA",
	Foreground:  "#181B20",
	Subtle:      "#6C7380",
	ActiveLine:  "#EEF0F3",
	StatusBG:    "#E6E9ED",
	StatusFG:    "#23272E",
	PopupBG:     "#F0F2F5",
	SelectionBG: "#D0DFF4",
	Accent:      "#014E84",
	AccentFG:    "#F8F9FA",
	Keyword:     "#702F64",
	Type:        "#06565D",
	Function:    "#1B4C86",
	String:      "#684303",
	Number:      "#563B7E",
	Comment:     "#39573D",
	Error:       "#8B1E20",
	Warning:     "#714401",
}

// All returns all built-in palettes in display order.
func All() []Palette {
	return []Palette{
		MangoMidnightDusk,
		MangoSunlitParchment,
		MangoQuietudeSlate,
		MangoQuietudeAlabaster,
		MangoClarityNoir,
		MangoClarityPaper,
		MangoInkGraphite,
		MangoInkVellum,
		MangoCanopyMoss,
		MangoCanopyOat,
		MangoOpticObsidian,
		MangoOpticDaylight,
	}
}

// Default returns the default palette (Mango Midnight Dusk).
func Default() Palette { return MangoMidnightDusk }

// ByName looks up a palette by canonical name or short alias ("dark", "light", etc.).
func ByName(name string) (Palette, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "mango-midnight-dusk", "dark", "dusk", "midnight":
		return MangoMidnightDusk, true
	case "mango-sunlit-parchment", "light", "parchment", "sunlit":
		return MangoSunlitParchment, true
	case "mango-quietude-slate", "quietude-dark", "quietude", "slate":
		return MangoQuietudeSlate, true
	case "mango-quietude-alabaster", "quietude-light", "alabaster":
		return MangoQuietudeAlabaster, true
	case "mango-clarity-noir", "clarity-dark", "clarity", "noir":
		return MangoClarityNoir, true
	case "mango-clarity-paper", "clarity-light", "paper":
		return MangoClarityPaper, true
	case "mango-ink-graphite", "ink-dark", "ink", "graphite":
		return MangoInkGraphite, true
	case "mango-ink-vellum", "ink-light", "vellum":
		return MangoInkVellum, true
	case "mango-canopy-moss", "canopy-dark", "canopy", "moss":
		return MangoCanopyMoss, true
	case "mango-canopy-oat", "canopy-light", "oat":
		return MangoCanopyOat, true
	case "mango-optic-obsidian", "optic-dark", "optic", "obsidian":
		return MangoOpticObsidian, true
	case "mango-optic-daylight", "optic-light", "daylight":
		return MangoOpticDaylight, true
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
