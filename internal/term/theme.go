package term

import (
	"image/color"
	"math"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// Theme configures the default canvas colors and light-mode contrast behavior
// for an embedded terminal session.
type Theme struct {
	IsDark     bool
	Foreground color.Color
	Background color.Color
}

// enabled reports whether themed rendering is configured.
func (t Theme) enabled() bool {
	return t.Foreground != nil || t.Background != nil
}

// lightANSI16 maps the 16 standard ANSI colors (0..15) to high-contrast colors
// tuned for light paper backgrounds (such as Mango Sunlit Parchment #F5F2EA).
var lightANSI16 = [16]color.RGBA{
	0:  {R: 0x1C, G: 0x1B, B: 0x18, A: 0xFF}, // Black -> deep ink
	1:  {R: 0xB9, G: 0x1C, B: 0x1C, A: 0xFF}, // Red
	2:  {R: 0x16, G: 0x65, B: 0x34, A: 0xFF}, // Green
	3:  {R: 0x85, G: 0x4D, B: 0x0E, A: 0xFF}, // Yellow -> deep ochre
	4:  {R: 0x1D, G: 0x4E, B: 0xD8, A: 0xFF}, // Blue
	5:  {R: 0x7E, G: 0x22, B: 0xCE, A: 0xFF}, // Magenta
	6:  {R: 0x0E, G: 0x74, B: 0x90, A: 0xFF}, // Cyan
	7:  {R: 0x44, G: 0x40, B: 0x3C, A: 0xFF}, // White -> dark warm gray
	8:  {R: 0x57, G: 0x53, B: 0x4E, A: 0xFF}, // Bright Black (gray) -> readable stone
	9:  {R: 0xB9, G: 0x1C, B: 0x1C, A: 0xFF}, // Bright Red
	10: {R: 0x15, G: 0x80, B: 0x3D, A: 0xFF}, // Bright Green
	11: {R: 0xA1, G: 0x62, B: 0x07, A: 0xFF}, // Bright Yellow -> burnt amber
	12: {R: 0x25, G: 0x63, B: 0xEB, A: 0xFF}, // Bright Blue
	13: {R: 0x93, G: 0x33, B: 0xEA, A: 0xFF}, // Bright Magenta
	14: {R: 0x0F, G: 0x76, B: 0x6E, A: 0xFF}, // Bright Cyan -> deep teal
	15: {R: 0x1C, G: 0x1B, B: 0x18, A: 0xFF}, // Bright White -> deep ink
}

var (
	lightModeDarkInk   = color.RGBA{R: 0x1C, G: 0x1B, B: 0x18, A: 0xFF}
	lightModeLightInk  = color.RGBA{R: 0xFA, G: 0xF8, B: 0xF2, A: 0xFF}
	lightModeFaintInk  = color.RGBA{R: 0x57, G: 0x53, B: 0x4E, A: 0xFF}
	minLightContrast   = 4.5
	minExplicitBgRatio = 3.0
)

func toRGBA(c color.Color) color.RGBA {
	if c == nil {
		return color.RGBA{}
	}
	r, g, b, a := c.RGBA()
	return color.RGBA{
		R: uint8(r >> 8),
		G: uint8(g >> 8),
		B: uint8(b >> 8),
		A: uint8(a >> 8),
	}
}

// relativeLuminance computes the WCAG 2.1 relative luminance in [0, 1].
func relativeLuminance(c color.RGBA) float64 {
	lin := func(u uint8) float64 {
		s := float64(u) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// contrastRatio computes the WCAG 2.1 contrast ratio between a and b in [1, 21].
func contrastRatio(a, b color.RGBA) float64 {
	la := relativeLuminance(a)
	lb := relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// ensureContrastOnLight darkens fg while preserving its hue until it achieves
// at least minRatio contrast against bg.
func ensureContrastOnLight(fg, bg color.RGBA, minRatio float64) color.RGBA {
	if contrastRatio(fg, bg) >= minRatio {
		return fg
	}
	// If fg is very close to achromatic white/gray, blend directly toward dark ink
	// so white/light-gray text on light canvas becomes crisp dark ink.
	maxC := max(fg.R, max(fg.G, fg.B))
	minC := min(fg.R, min(fg.G, fg.B))
	if int(maxC)-int(minC) <= 18 {
		// Binary search blend factor t in [0, 1] from fg toward lightModeDarkInk.
		lo, hi := 0.0, 1.0
		for i := 0; i < 12; i++ {
			mid := (lo + hi) / 2
			cand := color.RGBA{
				R: uint8(math.Round(float64(fg.R)*(1-mid) + float64(lightModeDarkInk.R)*mid)),
				G: uint8(math.Round(float64(fg.G)*(1-mid) + float64(lightModeDarkInk.G)*mid)),
				B: uint8(math.Round(float64(fg.B)*(1-mid) + float64(lightModeDarkInk.B)*mid)),
				A: 0xFF,
			}
			if contrastRatio(cand, bg) >= minRatio {
				hi = mid
			} else {
				lo = mid
			}
		}
		return color.RGBA{
			R: uint8(math.Round(float64(fg.R)*(1-hi) + float64(lightModeDarkInk.R)*hi)),
			G: uint8(math.Round(float64(fg.G)*(1-hi) + float64(lightModeDarkInk.G)*hi)),
			B: uint8(math.Round(float64(fg.B)*(1-hi) + float64(lightModeDarkInk.B)*hi)),
			A: 0xFF,
		}
	}

	// Chromatic color: scale RGB down toward black to preserve hue.
	lo, hi := 0.0, 1.0
	for i := 0; i < 12; i++ {
		mid := (lo + hi) / 2
		cand := color.RGBA{
			R: uint8(math.Round(float64(fg.R) * mid)),
			G: uint8(math.Round(float64(fg.G) * mid)),
			B: uint8(math.Round(float64(fg.B) * mid)),
			A: 0xFF,
		}
		if contrastRatio(cand, bg) >= minRatio {
			lo = mid
		} else {
			hi = mid
		}
	}
	return color.RGBA{
		R: uint8(math.Round(float64(fg.R) * lo)),
		G: uint8(math.Round(float64(fg.G) * lo)),
		B: uint8(math.Round(float64(fg.B) * lo)),
		A: 0xFF,
	}
}

func adaptCellStyle(orig uv.Style, th Theme) uv.Style {
	st := orig
	hadExplicitFg := orig.Fg != nil
	hadExplicitBg := orig.Bg != nil
	reversed := orig.Attrs&uv.AttrReverse != 0

	if st.Fg == nil && th.Foreground != nil {
		st.Fg = th.Foreground
	}
	if st.Bg == nil && th.Background != nil {
		st.Bg = th.Background
	}

	// Resolve reverse video explicitly so contrast checks see the actual fg/bg pair.
	if reversed {
		st.Fg, st.Bg = st.Bg, st.Fg
		st.Attrs &^= uv.AttrReverse
		hadExplicitFg, hadExplicitBg = hadExplicitBg, hadExplicitFg
	}

	if th.IsDark {
		return st
	}

	// Light mode: ensure readable contrast against the light canvas.
	bgRGBA := toRGBA(st.Bg)
	if !hadExplicitBg {
		if !hadExplicitFg {
			if st.Attrs&uv.AttrFaint != 0 {
				st.Attrs &^= uv.AttrFaint
				st.Fg = lightModeFaintInk
			}
			return st
		}
		// Map ANSI 16 colors directly to our light-mode palette.
		if bc, ok := st.Fg.(ansi.BasicColor); ok && int(bc) < len(lightANSI16) {
			st.Fg = lightANSI16[bc]
		} else {
			st.Fg = ensureContrastOnLight(toRGBA(st.Fg), bgRGBA, minLightContrast)
		}
		if st.Attrs&uv.AttrFaint != 0 {
			st.Attrs &^= uv.AttrFaint
		}
		return st
	}

	// Explicit background was set by the subprocess.
	if !hadExplicitFg {
		if relativeLuminance(bgRGBA) < 0.35 {
			st.Fg = lightModeLightInk
		} else {
			st.Fg = lightModeDarkInk
		}
		return st
	}

	// Both explicit fg and explicit bg: preserve intent unless contrast is broken.
	fgRGBA := toRGBA(st.Fg)
	if contrastRatio(fgRGBA, bgRGBA) < minExplicitBgRatio {
		if relativeLuminance(bgRGBA) >= 0.45 {
			st.Fg = ensureContrastOnLight(fgRGBA, bgRGBA, minLightContrast)
		} else {
			st.Fg = lightModeLightInk
		}
	}
	return st
}

func renderThemedRow(w int, cellAt func(x int) *uv.Cell, th Theme) string {
	var sb strings.Builder
	var prev uv.Style
	for x := 0; x < w; x++ {
		c := cellAt(x)
		var content string
		var rawStyle uv.Style
		if c != nil {
			if c.Width == 0 {
				continue // trailing cell of a wide grapheme
			}
			content = c.Content
			rawStyle = c.Style
		}
		if content == "" {
			content = " "
		}
		st := adaptCellStyle(rawStyle, th)
		if !st.Equal(&prev) {
			sb.WriteString(st.Diff(&prev))
			prev = st
		}
		sb.WriteString(content)
	}
	if !prev.IsZero() {
		sb.WriteString("\x1b[0m")
	}
	return sb.String()
}
