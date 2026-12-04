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
	logoOnce sync.Once
	logoImg  *image.NRGBA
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

// renderHalfBlockLogo renders the embedded Mango logo as TrueColor Unicode
// half-block lines (▀ / ▄), blending transparent pixels seamlessly into bgHex.
func renderHalfBlockLogo(bgHex string) ([]string, int) {
	img := loadLogoImage()
	if img == nil {
		return nil, 0
	}
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	bgR, bgG, bgB := parseHexRGB(bgHex)
	bgEsc := fmt.Sprintf("\x1b[48;2;%d;%d;%dm", bgR, bgG, bgB)

	rows := make([]string, 0, (h+1)/2)
	for y := 0; y < h; y += 2 {
		var sb strings.Builder
		for x := 0; x < w; x++ {
			top := img.NRGBAAt(x, y)
			var bot color.NRGBA
			if y+1 < h {
				bot = img.NRGBAAt(x, y+1)
			}
			topOn := top.A >= 128
			botOn := bot.A >= 128
			switch {
			case !topOn && !botOn:
				sb.WriteString(bgEsc)
				sb.WriteByte(' ')
			case topOn && !botOn:
				fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm%s▀", top.R, top.G, top.B, bgEsc)
			case !topOn && botOn:
				fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm%s▄", bot.R, bot.G, bot.B, bgEsc)
			default:
				fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm▀", top.R, top.G, top.B, bot.R, bot.G, bot.B)
			}
		}
		sb.WriteString("\x1b[0m")
		rows = append(rows, sb.String())
	}
	return rows, w
}
