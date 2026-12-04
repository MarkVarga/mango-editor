package ui

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"sync"
)

//go:embed assets/logo.png
var logoPNG []byte

var (
	logoOnce      sync.Once
	logoImg       *image.NRGBA
	logoCacheMu   sync.Mutex
	logoCacheKey  string
	logoCacheRows []string
	logoCacheW    int
)

func loadLogoImage() *image.NRGBA {
	logoOnce.Do(func() {
		img, err := png.Decode(bytes.NewReader(logoPNG))
		if err != nil {
			return
		}
		b := img.Bounds()
		nrgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				nrgba.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		logoImg = nrgba
	})
	return logoImg
}

func parseHexRGB(hex string) (r, g, b uint8) {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) != 6 {
		return 25, 22, 29 // fallback #19161D
	}
	rv, _ := strconv.ParseUint(hex[0:2], 16, 8)
	gv, _ := strconv.ParseUint(hex[2:4], 16, 8)
	bv, _ := strconv.ParseUint(hex[4:6], 16, 8)
	return uint8(rv), uint8(gv), uint8(bv)
}

// sampleBox averages src pixels over [x0,x1) x [y0,y1) and composites smooth
// alpha edges onto (bgR, bgG, bgB).
func sampleBox(src *image.NRGBA, x0, y0, x1, y1 int, bgR, bgG, bgB uint8) (r, g, b uint8, opaque bool) {
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}
	var sr, sg, sb, sa, count int64
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := src.NRGBAAt(x, y)
			count++
			if c.A > 0 {
				a := int64(c.A)
				sr += int64(c.R) * a
				sg += int64(c.G) * a
				sb += int64(c.B) * a
				sa += a
			}
		}
	}
	if count == 0 || sa < count*32 {
		return bgR, bgG, bgB, false
	}
	// Premultiplied alpha composite over bgHex for smooth anti-aliased edges.
	total := count * 255
	invA := total - sa
	cr := (sr + int64(bgR)*invA) / total
	cg := (sg + int64(bgG)*invA) / total
	cb := (sb + int64(bgB)*invA) / total
	return uint8(min(255, cr)), uint8(min(255, cg)), uint8(min(255, cb)), true
}

// renderHalfBlockLogo dynamically scales the embedded 128x122 Mango logo to
// fit within maxCols x maxRows terminal cells using TrueColor Unicode half
// blocks (▀ / ▄), blending transparent edges seamlessly into bgHex.
func renderHalfBlockLogo(bgHex string, maxCols, maxRows int) ([]string, int) {
	img := loadLogoImage()
	if img == nil || maxCols < 12 || maxRows < 6 {
		return nil, 0
	}
	srcW := img.Bounds().Dx()
	srcH := img.Bounds().Dy()

	// Each terminal cell is 1 pixel wide x 2 pixels tall.
	// Pick the largest pixel dimensions (dstW, dstH) fitting maxCols x (maxRows*2).
	dstW := min(maxCols, srcW)
	dstH := int(float64(dstW)*float64(srcH)/float64(srcW) + 0.5)
	if dstH > maxRows*2 {
		dstH = maxRows * 2
		dstW = int(float64(dstH)*float64(srcW)/float64(srcH) + 0.5)
	}
	if dstH%2 != 0 {
		dstH--
	}
	if dstW < 12 || dstH < 12 {
		return nil, 0
	}

	key := fmt.Sprintf("%s:%dx%d", bgHex, dstW, dstH)
	logoCacheMu.Lock()
	if logoCacheKey == key {
		rows, w := logoCacheRows, logoCacheW
		logoCacheMu.Unlock()
		return rows, w
	}
	logoCacheMu.Unlock()

	bgR, bgG, bgB := parseHexRGB(bgHex)
	bgEsc := fmt.Sprintf("\x1b[48;2;%d;%d;%dm", bgR, bgG, bgB)

	rows := make([]string, 0, dstH/2)
	for dy := 0; dy < dstH; dy += 2 {
		ty0 := dy * srcH / dstH
		ty1 := (dy + 1) * srcH / dstH
		by0 := (dy + 1) * srcH / dstH
		by1 := (dy + 2) * srcH / dstH
		var sb strings.Builder
		for dx := 0; dx < dstW; dx++ {
			x0 := dx * srcW / dstW
			x1 := (dx + 1) * srcW / dstW
			tr, tg, tb, topOn := sampleBox(img, x0, ty0, x1, ty1, bgR, bgG, bgB)
			br, bg_, bb, botOn := sampleBox(img, x0, by0, x1, by1, bgR, bgG, bgB)
			switch {
			case !topOn && !botOn:
				sb.WriteString(bgEsc)
				sb.WriteByte(' ')
			case topOn && !botOn:
				fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm%s▀", tr, tg, tb, bgEsc)
			case !topOn && botOn:
				fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm%s▄", br, bg_, bb, bgEsc)
			default:
				fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm▀", tr, tg, tb, br, bg_, bb)
			}
		}
		sb.WriteString("\x1b[0m")
		rows = append(rows, sb.String())
	}

	logoCacheMu.Lock()
	logoCacheKey = key
	logoCacheRows = rows
	logoCacheW = dstW
	logoCacheMu.Unlock()
	return rows, dstW
}

// Keep color.NRGBA import satisfied if needed; unused otherwise.
var _ color.NRGBA
