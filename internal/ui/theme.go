package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/highlight"
	"github.com/MarkVarga/mango-editor/internal/term"
	"github.com/MarkVarga/mango-editor/internal/theme"
)

var (
	activeTheme       = theme.Default()
	activeStyles      = theme.NewStyles(activeTheme)
	editorBgStyle     lipgloss.Style
	activeLineStyle   lipgloss.Style
	gutterActiveStyle lipgloss.Style
	treeItemStyle     lipgloss.Style
)

func init() {
	applyTheme(theme.Default())
}

// applyTheme updates Chroma and all pre-compiled Lip Gloss styles across the UI.
func applyTheme(p theme.Palette) {
	activeTheme = p
	activeStyles = theme.NewStyles(p)
	highlight.SetPalette(p)

	bg := theme.Color(p.Background)
	fg := theme.Color(p.Foreground)
	subtle := theme.Color(p.Subtle)
	activeLine := theme.Color(p.ActiveLine)
	statusBG := theme.Color(p.StatusBG)
	statusFG := theme.Color(p.StatusFG)
	popupBG := theme.Color(p.PopupBG)
	accent := theme.Color(p.Accent)
	accentFG := theme.Color(p.AccentFG)
	selBG := theme.Color(p.SelectionBG)
	errCol := theme.Color(p.Error)
	warnCol := theme.Color(p.Warning)
	typeCol := theme.Color(p.Type)

	// Editor & gutter
	editorBgStyle = lipgloss.NewStyle().Background(bg).Foreground(fg)
	activeLineStyle = lipgloss.NewStyle().Background(activeLine).Foreground(fg)
	gutterStyle = lipgloss.NewStyle().Background(bg).Foreground(subtle)
	gutterActiveStyle = lipgloss.NewStyle().Background(activeLine).Foreground(accent).Bold(true)
	errorMark = lipgloss.NewStyle().Background(bg).Foreground(errCol).Render("●")
	warnMark = lipgloss.NewStyle().Background(bg).Foreground(warnCol).Render("●")
	cursorStyle = lipgloss.NewStyle().Background(accent).Foreground(accentFG)
	selectionBg = selBG
	hintStyle = lipgloss.NewStyle().Background(bg).Foreground(subtle).Italic(true)
	separatorStyle = lipgloss.NewStyle().Background(bg).Foreground(subtle)

	// Status bar
	statusStyle = lipgloss.NewStyle().Background(statusBG).Foreground(statusFG)
	statusBadgeStyle = lipgloss.NewStyle().Background(accent).Foreground(accentFG).Bold(true)
	statusLspReadyStyle = lipgloss.NewStyle().Background(statusBG).Foreground(theme.Color(p.Comment))
	statusGitStyle = lipgloss.NewStyle().Background(statusBG).Foreground(accent).Bold(true)

	// Top workspace bar (1 Editor | 2 Git)
	wsBarStyle = lipgloss.NewStyle().Background(statusBG).Foreground(subtle)
	wsTabActive = lipgloss.NewStyle().Background(accent).Foreground(accentFG).Bold(true)
	wsTabInactive = lipgloss.NewStyle().Background(statusBG).Foreground(statusFG)
	wsTabBadgeStyle = lipgloss.NewStyle().Background(statusBG).Foreground(accent).Bold(true)
	wsWaitingStyle = lipgloss.NewStyle().Background(statusBG).Foreground(warnCol).Bold(true)
	wsArkawStyle = lipgloss.NewStyle().Background(warnCol).Foreground(accentFG).Bold(true)
	wsHintStyle = lipgloss.NewStyle().Background(statusBG).Foreground(statusFG)

	// Agents & Terminals workspace
	agentRunningStyle = lipgloss.NewStyle().Foreground(theme.Color(p.Comment)).Bold(true)
	agentWaitingStyle = lipgloss.NewStyle().Foreground(warnCol).Bold(true)
	agentExitedStyle = lipgloss.NewStyle().Foreground(subtle)
	agentFailedStyle = lipgloss.NewStyle().Foreground(errCol).Bold(true)
	agentHdrBarStyle = lipgloss.NewStyle().Background(statusBG).Foreground(statusFG)
	agentFocusBadge = lipgloss.NewStyle().Background(accent).Foreground(accentFG).Bold(true)
	agentNavBadge = lipgloss.NewStyle().Background(activeLine).Foreground(fg).Bold(true)

	// Git awareness (tree badges & editor gutter diff signs)
	gitAddedStyle = lipgloss.NewStyle().Foreground(theme.Color(p.Comment))
	gitModifiedStyle = lipgloss.NewStyle().Foreground(warnCol)
	gitDeletedStyle = lipgloss.NewStyle().Foreground(errCol)
	gitUntrackedStyle = lipgloss.NewStyle().Foreground(typeCol)
	gitIgnoredStyle = lipgloss.NewStyle().Background(bg).Foreground(subtle)
	gitContextStyle = lipgloss.NewStyle().Foreground(statusFG)

	// File tree
	treeItemStyle = lipgloss.NewStyle().Background(bg).Foreground(fg)
	treeSelFocused = lipgloss.NewStyle().Background(accent).Foreground(accentFG).Bold(true)
	treeSelBlurred = lipgloss.NewStyle().Background(activeLine).Foreground(fg).Bold(true)
	treeDirStyle = lipgloss.NewStyle().Background(bg).Foreground(typeCol)
	treeMarkedStyle = lipgloss.NewStyle().Background(bg).Foreground(accent).Bold(true)

	// Tab bar
	tabStyle = lipgloss.NewStyle().Background(bg).Foreground(subtle)
	tabActiveStyle = lipgloss.NewStyle().Background(statusBG).Foreground(accent).Bold(true)
	tabErrorFg = errCol
	tabWarnFg = warnCol

	// Modals, pick lists, hover, Which-Key
	pickBoxStyle = lipgloss.NewStyle().Background(popupBG).Foreground(fg)
	pickSelStyle = lipgloss.NewStyle().Background(accent).Foreground(accentFG).Bold(true)
	pickCodeStyle = lipgloss.NewStyle().Background(popupBG).Foreground(subtle)
	boxOpen, boxClose, _ = strings.Cut(pickBoxStyle.Render("x"), "x")

	wkKeyStyle = lipgloss.NewStyle().Bold(true).Foreground(accent)
	wkGroupStyle = lipgloss.NewStyle().Bold(true).Foreground(typeCol)
	wkDimStyle = lipgloss.NewStyle().Foreground(subtle)
	sigActiveParamStyle = lipgloss.NewStyle().Bold(true).Foreground(accent).Underline(true)
	sigDocStyle = lipgloss.NewStyle().Foreground(subtle)

	// Search, find, diagnostics, rename, tree ops
	searchMatchStyle = lipgloss.NewStyle().Bold(true).Foreground(accent)
	searchPathStyle = lipgloss.NewStyle().Foreground(typeCol)
	searchPreviewCurLn = lipgloss.NewStyle().Bold(true).Foreground(accent)

	diagErrBadge = lipgloss.NewStyle().Bold(true).Foreground(errCol)
	diagWarnBadge = lipgloss.NewStyle().Bold(true).Foreground(warnCol)
	diagInfoBadge = lipgloss.NewStyle().Bold(true).Foreground(typeCol)
	diagHintBadge = lipgloss.NewStyle().Foreground(subtle)
	treeOpWarnStyle = lipgloss.NewStyle().Bold(true).Foreground(errCol)

	renameSelStyle = lipgloss.NewStyle().Background(selBG).Foreground(fg)
	renameCurStyle = lipgloss.NewStyle().Background(accent).Foreground(accentFG)

	// Jump Mode (Ctrl+K j)
	jumpDimStyle = lipgloss.NewStyle().Background(bg).Foreground(subtle)
	jumpLabelStyle = lipgloss.NewStyle().Background(accent).Foreground(accentFG).Bold(true)
	jumpMatchedFirstStyle = lipgloss.NewStyle().Background(activeLine).Foreground(subtle)
	jumpSecondStyle = lipgloss.NewStyle().Background(errCol).Foreground(accentFG).Bold(true)

	// Welcome screen
	welcomeTitleStyle = lipgloss.NewStyle().Background(bg).Bold(true).Foreground(accent)
	welcomeSubStyle = lipgloss.NewStyle().Background(bg).Foreground(subtle)
	welcomeSecStyle = lipgloss.NewStyle().Background(bg).Bold(true).Foreground(typeCol)
}

func termThemeFromPalette(p theme.Palette) term.Theme {
	return term.Theme{
		IsDark:     p.IsDark,
		Foreground: theme.Color(p.Foreground),
		Background: theme.Color(p.Background),
	}
}

// setTheme applies p (plus any customColors in m.cfg) immediately and
// re-highlights every open tab.
func (m *Model) setTheme(p theme.Palette) {
	applyTheme(p.WithOverrides(m.cfg.CustomColors))
	m.cfg.Theme = p.Name
	for _, t := range m.tabs {
		t.rehighlight()
	}
	if m.agentView != nil {
		th := termThemeFromPalette(activeTheme)
		for _, s := range m.agentView.sessions {
			s.SetTheme(th)
		}
	}
}

// --- Theme Selector Modal (Ctrl+K t) ---

type themePicker struct {
	themes []theme.Palette
	sel    int
	orig   theme.Palette
}

func (m *Model) openThemePicker() {
	m.hover = nil
	m.pick = nil
	m.actions = nil
	m.rename = nil
	m.find = nil
	m.quick = nil
	m.search = nil
	m.diagMode = false
	m.diagPop = nil
	m.diagList = nil
	m.endCompletion()
	m.endSignature()
	m.awaitingPaste = false

	all := theme.All()
	cur, _ := theme.ByName(m.cfg.Theme)
	sel := 0
	for i, p := range all {
		if p.Name == cur.Name {
			sel = i
			break
		}
	}
	m.themePick = &themePicker{
		themes: all,
		sel:    sel,
		orig:   cur,
	}
}

func (m *Model) handleThemePickerKey(stroke string) {
	tp := m.themePick
	if tp == nil {
		return
	}
	switch stroke {
	case "esc":
		m.setTheme(tp.orig)
		m.themePick = nil
		m.status = ""
	case "enter":
		chosen := tp.themes[tp.sel]
		m.setTheme(chosen)
		m.themePick = nil
		if m.recordState {
			_ = config.Save(m.cfg)
		}
		m.status = "theme: " + chosen.DisplayName
	case "up", "k", "ctrl+p":
		if tp.sel > 0 {
			tp.sel--
			m.setTheme(tp.themes[tp.sel])
		}
	case "down", "j", "ctrl+n":
		if tp.sel+1 < len(tp.themes) {
			tp.sel++
			m.setTheme(tp.themes[tp.sel])
		}
	}
}

func renderThemeSwatches(p theme.Palette) string {
	cols := []string{p.Background, p.Accent, p.Keyword, p.Type, p.Comment}
	var sb strings.Builder
	for i, hex := range cols {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(lipgloss.NewStyle().Foreground(theme.Color(hex)).Render("■"))
	}
	return sb.String()
}

func (m Model) overlayThemePicker(lines []string, w int) []string {
	tp := m.themePick
	if tp == nil || w < 16 || len(lines) < 5 {
		return lines
	}
	inner := max(14, min(58, w-2))
	title := " Select Theme "
	foot := " ↑/↓ preview · Enter apply · Esc cancel "

	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}

	for i, p := range tp.themes {
		sel := i == tp.sel
		prefix := "  "
		if sel {
			prefix = "▶ "
		}
		tag := ""
		if p.Name == tp.orig.Name {
			tag = " (current)"
		}
		swatches := renderThemeSwatches(p)
		label := fmt.Sprintf("%s%s%s", prefix, p.DisplayName, tag)
		gap := max(2, inner-ansi.StringWidth(label)-ansi.StringWidth(swatches)-1)
		row := ansi.Truncate(label+strings.Repeat(" ", gap)+swatches+" ", inner, "")
		row += strings.Repeat(" ", max(0, inner-ansi.StringWidth(row)))
		if sel {
			row = pickSelStyle.Render(row)
		} else {
			row = boxFill(row, inner)
		}
		box = append(box, pickBoxStyle.Render("│")+row+pickBoxStyle.Render("│"))
	}

	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))

	bw := ansi.StringWidth(box[0])
	col := max(0, (w-bw)/2)
	startRow := max(0, (len(lines)-len(box))/2)
	out := append([]string(nil), lines...)
	for i, b := range box {
		r := startRow + i
		if r < 0 || r >= len(out) {
			continue
		}
		left := ansi.Truncate(out[r], col, "")
		left += strings.Repeat(" ", col-ansi.StringWidth(left))
		right := ansi.TruncateLeft(out[r], col+bw, "")
		out[r] = padRight(ansi.Truncate(left+b+right, w, ""), w)
	}
	return out
}
