package ui

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

func isLightHex(hex string) bool {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) != 6 {
		return false
	}
	r, err1 := strconv.ParseUint(hex[0:2], 16, 8)
	g, err2 := strconv.ParseUint(hex[2:4], 16, 8)
	b, err3 := strconv.ParseUint(hex[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return false
	}
	return (299*r+587*g+114*b)/1000 > 128
}

var mangoBannerArt = []string{
	`███╗   ███╗ █████╗ ███╗   ██╗ ██████╗  ██████╗ `,
	`████╗ ████║██╔══██╗████╗  ██║██╔════╝ ██╔═══██╗`,
	`██╔████╔██║███████║██╔██╗ ██║██║  ███╗██║   ██║`,
	`██║╚██╔╝██║██╔══██║██║╚██╗██║██║   ██║██║   ██║`,
	`██║ ╚═╝ ██║██║  ██║██║ ╚████║╚██████╔╝╚██████╔╝`,
	`╚═╝     ╚═╝╚═╝  ╚═╝╚═╝  ╚═══╝ ╚═════╝  ╚═════╝ `,
}

// mangoBannerDarkGradient and mangoBannerLightGradient give the MANGO wordmark
// a warm sunlit-mango-to-coral vertical tint that stays crisp on both themes.
var (
	mangoBannerDarkGradient  = []string{"#F6C177", "#F4B266", "#F2A65A", "#EC9357", "#E6845B", "#E07A5F"}
	mangoBannerLightGradient = []string{"#C87A19", "#C06B19", "#B85D19", "#AF511B", "#A5471E", "#9B3E22"}
)

const mangoBannerWidth = 47

// renderWelcomeBanner renders the typographic MANGO wordmark with a subtle
// vertical gradient on the solid blocks (█) and muted 3D shadow bevels
// (╔╗║═╚╝) so it stays razor-sharp in every terminal emulator and font.
func renderWelcomeBanner() ([]string, int) {
	bg := lipgloss.Color(activeTheme.Background)
	bevelStyle := lipgloss.NewStyle().Background(bg).Foreground(lipgloss.Color(activeTheme.Subtle))
	grad := mangoBannerDarkGradient
	if isLightHex(activeTheme.Background) {
		grad = mangoBannerLightGradient
	}

	out := make([]string, 0, len(mangoBannerArt))
	for i, row := range mangoBannerArt {
		col := grad[min(i, len(grad)-1)]
		blockStyle := lipgloss.NewStyle().Background(bg).Foreground(lipgloss.Color(col)).Bold(true)
		var sb strings.Builder
		var run strings.Builder
		mode := 0 // 0=space, 1=block, 2=bevel
		flush := func() {
			if run.Len() == 0 {
				return
			}
			switch mode {
			case 1:
				sb.WriteString(blockStyle.Render(run.String()))
			case 2:
				sb.WriteString(bevelStyle.Render(run.String()))
			default:
				sb.WriteString(editorBgStyle.Render(run.String()))
			}
			run.Reset()
		}
		for _, r := range row {
			next := 2
			if r == ' ' {
				next = 0
			} else if r == '█' {
				next = 1
			}
			if next != mode {
				flush()
				mode = next
			}
			run.WriteRune(r)
		}
		flush()
		out = append(out, sb.String())
	}
	return out, mangoBannerWidth
}
