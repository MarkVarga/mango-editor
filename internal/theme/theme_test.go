package theme

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestByNameAndAliases(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"mango-midnight-dusk", MangoMidnightDusk.Name, true},
		{"dark", MangoMidnightDusk.Name, true},
		{"DARK", MangoMidnightDusk.Name, true},
		{"mango-sunlit-parchment", MangoSunlitParchment.Name, true},
		{"light", MangoSunlitParchment.Name, true},
		{"mango-quietude-slate", MangoQuietudeSlate.Name, true},
		{"quietude", MangoQuietudeSlate.Name, true},
		{"quietude-light", MangoQuietudeAlabaster.Name, true},
		{"mango-clarity-noir", MangoClarityNoir.Name, true},
		{"clarity-light", MangoClarityPaper.Name, true},
		{"mango-ink-graphite", MangoInkGraphite.Name, true},
		{"vellum", MangoInkVellum.Name, true},
		{"mango-canopy-moss", MangoCanopyMoss.Name, true},
		{"canopy-light", MangoCanopyOat.Name, true},
		{"mango-optic-obsidian", MangoOpticObsidian.Name, true},
		{"optic", MangoOpticObsidian.Name, true},
		{"optic-light", MangoOpticDaylight.Name, true},
		{"unknown", MangoMidnightDusk.Name, false},
	}
	for _, tc := range cases {
		got, ok := ByName(tc.in)
		if ok != tc.ok || got.Name != tc.want {
			t.Errorf("ByName(%q) = (%q, %v), want (%q, %v)", tc.in, got.Name, ok, tc.want, tc.ok)
		}
	}
}

func TestAllAndNewStyles(t *testing.T) {
	all := All()
	if len(all) != 12 {
		t.Fatalf("expected 12 themes, got %d", len(all))
	}
	seen := map[string]bool{}
	for _, p := range all {
		if seen[p.Name] {
			t.Fatalf("duplicate theme name %q", p.Name)
		}
		seen[p.Name] = true
		if _, ok := ByName(p.Name); !ok {
			t.Fatalf("ByName(%q) failed for theme in All()", p.Name)
		}
		if p.Description == "" {
			t.Fatalf("theme %q missing description", p.Name)
		}
		st := NewStyles(p)
		if st.Palette.Name != p.Name {
			t.Fatalf("NewStyles palette name = %q, want %q", st.Palette.Name, p.Name)
		}
		if st.Editor.Render("x") == "" {
			t.Fatalf("empty render for %s", p.Name)
		}
	}
}

// --- Perceptual & Contrast Science Verification ---

func parseHexRGB(hex string) (float64, float64, float64) {
	h := strings.TrimPrefix(hex, "#")
	r, _ := strconv.ParseUint(h[0:2], 16, 8)
	g, _ := strconv.ParseUint(h[2:4], 16, 8)
	b, _ := strconv.ParseUint(h[4:6], 16, 8)
	return float64(r) / 255.0, float64(g) / 255.0, float64(b) / 255.0
}

func srgbToLinear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func wcagLuminance(hex string) float64 {
	r, g, b := parseHexRGB(hex)
	return 0.2126*srgbToLinear(r) + 0.7152*srgbToLinear(g) + 0.0722*srgbToLinear(b)
}

func wcagContrast(h1, h2 string) float64 {
	l1, l2 := wcagLuminance(h1), wcagLuminance(h2)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func apcaLc(fgHex, bgHex string) float64 {
	softY := func(hex string) float64 {
		r, g, b := parseHexRGB(hex)
		y := 0.2126729*math.Pow(r, 2.4) + 0.7151522*math.Pow(g, 2.4) + 0.0721750*math.Pow(b, 2.4)
		if y < 0.022 {
			y += math.Pow(0.022-y, 1.414)
		}
		return y
	}
	yt, yb := softY(fgHex), softY(bgHex)
	if math.Abs(yb-yt) < 0.0005 {
		return 0
	}
	if yb > yt {
		sapc := (math.Pow(yb, 0.56) - math.Pow(yt, 0.57)) * 1.14
		if sapc < 0.1 {
			return 0
		}
		return (sapc - 0.027) * 100.0
	}
	sapc := (math.Pow(yb, 0.65) - math.Pow(yt, 0.62)) * 1.14
	if sapc > -0.1 {
		return 0
	}
	return math.Abs((sapc + 0.027) * 100.0)
}

func hexToOKLCH(hex string) (L, C, H float64) {
	r, g, b := parseHexRGB(hex)
	lr, lg, lb := srgbToLinear(r), srgbToLinear(g), srgbToLinear(b)
	l := math.Cbrt(0.4122214708*lr + 0.5363325363*lg + 0.0514459929*lb)
	m := math.Cbrt(0.2119034982*lr + 0.6806995451*lg + 0.1073969566*lb)
	s := math.Cbrt(0.0883024619*lr + 0.2817188376*lg + 0.6299787005*lb)
	L = 0.2104542553*l + 0.7936177850*m - 0.0040720468*s
	a := 1.9779984951*l - 2.4285922050*m + 0.4505937099*s
	bVal := 0.0259040371*l + 0.7827717662*m - 0.8086757660*s
	C = math.Hypot(a, bVal)
	H = math.Mod(math.Atan2(bVal, a)*180.0/math.Pi+360.0, 360.0)
	return L, C, H
}

func TestScientificThemesErgonomicsAndContrast(t *testing.T) {
	scientific := []Palette{
		MangoQuietudeSlate, MangoQuietudeAlabaster,
		MangoClarityNoir, MangoClarityPaper,
		MangoInkGraphite, MangoInkVellum,
		MangoCanopyMoss, MangoCanopyOat,
		MangoOpticObsidian, MangoOpticDaylight,
	}

	for _, p := range scientific {
		t.Run(p.Name, func(t *testing.T) {
			// Anti-halation: never pure black (#000000) or pure white (#FFFFFF).
			if strings.EqualFold(p.Background, "#000000") || strings.EqualFold(p.Background, "#FFFFFF") {
				t.Fatalf("background %s violates anti-halation rule", p.Background)
			}
			// Body text: high legibility on Background, ActiveLine, SelectionBG, and PopupBG.
			if cr := wcagContrast(p.Foreground, p.Background); cr < 12.0 {
				t.Errorf("Foreground/Background WCAG contrast = %.2f, want >= 12.0", cr)
			}
			if lc := apcaLc(p.Foreground, p.Background); lc < 82.0 {
				t.Errorf("Foreground/Background APCA Lc = %.1f, want >= 82.0", lc)
			}
			if cr := wcagContrast(p.Foreground, p.SelectionBG); cr < 7.5 {
				t.Errorf("Foreground/SelectionBG WCAG contrast = %.2f, want >= 7.5", cr)
			}
			if cr := wcagContrast(p.Foreground, p.PopupBG); cr < 11.0 {
				t.Errorf("Foreground/PopupBG WCAG contrast = %.2f, want >= 11.0", cr)
			}
			if cr := wcagContrast(p.StatusFG, p.StatusBG); cr < 9.0 {
				t.Errorf("StatusFG/StatusBG WCAG contrast = %.2f, want >= 9.0", cr)
			}
			if cr := wcagContrast(p.AccentFG, p.Accent); cr < 6.0 {
				t.Errorf("AccentFG/Accent WCAG contrast = %.2f, want >= 6.0", cr)
			}

			// Every syntax token must exceed WCAG AA (4.5:1), including comments.
			tokens := map[string]string{
				"Keyword":  p.Keyword,
				"Type":     p.Type,
				"Function": p.Function,
				"String":   p.String,
				"Number":   p.Number,
				"Comment":  p.Comment,
				"Error":    p.Error,
				"Warning":  p.Warning,
			}
			for tok, hex := range tokens {
				cr := wcagContrast(hex, p.Background)
				if cr < 5.0 {
					t.Errorf("%s (%s) WCAG contrast = %.2f, want >= 5.0", tok, hex, cr)
				}
			}
		})
	}

	// Clarity and Optic (Hybrid) must satisfy strict WCAG AAA (>= 7.0:1) on EVERY syntax token.
	for _, p := range []Palette{MangoClarityNoir, MangoClarityPaper, MangoOpticObsidian, MangoOpticDaylight} {
		tokens := map[string]string{
			"Keyword":  p.Keyword,
			"Type":     p.Type,
			"Function": p.Function,
			"String":   p.String,
			"Number":   p.Number,
			"Comment":  p.Comment,
			"Error":    p.Error,
			"Warning":  p.Warning,
		}
		for tok, hex := range tokens {
			if cr := wcagContrast(hex, p.Background); cr < 7.0 {
				t.Errorf("%s: %s (%s) WCAG contrast = %.2f, want AAA >= 7.0", p.Name, tok, hex, cr)
			}
		}
	}

	// Quietude and Optic (Hybrid) must satisfy OKLCH iso-luminance (L-spread <= 0.01)
	// and bounded chroma (C <= 0.12) across core syntax tokens.
	for _, p := range []Palette{MangoQuietudeSlate, MangoQuietudeAlabaster, MangoOpticObsidian, MangoOpticDaylight} {
		core := []string{p.Keyword, p.Type, p.Function, p.String, p.Number}
		minL, maxL := 1.0, 0.0
		for _, hex := range core {
			L, C, _ := hexToOKLCH(hex)
			if L < minL {
				minL = L
			}
			if L > maxL {
				maxL = L
			}
			if C > 0.12 {
				t.Errorf("%s: core token %s chroma = %.3f, want <= 0.12", p.Name, hex, C)
			}
		}
		if spread := maxL - minL; spread > 0.01 {
			t.Errorf("%s: core syntax OKLCH L-spread = %.4f, want <= 0.01", p.Name, spread)
		}
	}
}
