package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"vsgo/internal/lsp"
)

const pickMaxRows = 10

var (
	pickBoxStyle = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("252"))
	pickSelStyle = lipgloss.NewStyle().Background(lipgloss.Color("#264F78")).Foreground(lipgloss.Color("255"))
)

// pickItem is one definition in the pick list.
type pickItem struct {
	label string // "<file label>:<1-based line>"
	loc   lsp.Location
}

// pickList is the modal list shown when F12 finds several definitions.
type pickList struct {
	title    string
	items    []pickItem
	sel, top int // selected item, first visible item
	rows     int // visible item rows; 0 = pickMaxRows
}

func (p *pickList) maxRows() int {
	if p.rows > 0 {
		return p.rows
	}
	return pickMaxRows
}

// scrollToSel keeps the selected item inside the visible rows.
func (p *pickList) scrollToSel() {
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+p.maxRows() {
		p.top = p.sel - p.maxRows() + 1
	}
}

// fitPick sizes the open pick list to the editor: the box (items plus two
// border rows) must fit, or its bottom and the selection could be cut off.
func (m *Model) fitPick() {
	if m.pick == nil {
		return
	}
	m.pick.rows = max(1, min(pickMaxRows, m.editorHeight()-2))
	m.pick.scrollToSel()
}

// newPickList builds the list for locs, labelled like the tab bar.
func newPickList(locs []lsp.Location) *pickList {
	paths := make([]string, len(locs))
	for i, l := range locs {
		paths[i] = lsp.URIToPath(l.URI)
	}
	labels := tabLabels(paths)
	p := &pickList{title: fmt.Sprintf("%d definitions", len(locs))}
	for i, l := range locs {
		p.items = append(p.items, pickItem{label: fmt.Sprintf("%s:%d", labels[i], l.Range.Start.Line+1), loc: l})
	}
	return p
}

// key handles one keystroke: Up/Down move, Enter chooses, anything else
// closes. It returns the chosen item (nil if none) and whether the list closed.
func (p *pickList) key(stroke string) (*pickItem, bool) {
	switch stroke {
	case "up":
		p.sel = max(0, p.sel-1)
	case "down":
		p.sel = min(len(p.items)-1, p.sel+1)
	case "enter":
		return &p.items[p.sel], true
	default:
		return nil, true
	}
	p.scrollToSel()
	return nil, false
}

// lines renders the box, at most maxW cells wide.
func (p *pickList) lines(maxW int) []string {
	inner := ansi.StringWidth(p.title) + 2
	for _, it := range p.items {
		inner = max(inner, ansi.StringWidth(it.label)+2)
	}
	inner = max(1, min(inner+2, maxW-2)) // 2 = borders
	fit := func(s string) string { return truncate(s, inner) }
	title := "┌ " + p.title + " "
	if ansi.StringWidth(title) > inner+1 {
		title = ansi.Truncate(title, inner+1, "")
	}
	title += strings.Repeat("─", max(0, inner+1-ansi.StringWidth(title))) + "┐"
	out := []string{pickBoxStyle.Render(title)}
	end := min(len(p.items), p.top+p.maxRows())
	for i := p.top; i < end; i++ {
		mark, st := "  ", pickBoxStyle
		if i == p.sel {
			mark, st = "> ", pickSelStyle
		}
		out = append(out, pickBoxStyle.Render("│")+st.Render(fit(mark+p.items[i].label))+pickBoxStyle.Render("│"))
	}
	out = append(out, pickBoxStyle.Render("└"+strings.Repeat("─", inner)+"┘"))
	return out
}

// overlayPick draws the open pick list over the editor column lines (each
// exactly w cells), below the cursor row, or above it when there is no room.
func (m Model) overlayPick(lines []string, w int) []string {
	if m.pick == nil || m.buf == nil {
		return lines
	}
	box := m.pick.lines(w)
	bw := ansi.StringWidth(box[0])
	bar := 0
	if len(m.tabs) > 0 {
		bar = 1
	}
	row := bar + m.cur.Line - m.top // cursor's line in lines
	at := row + 1
	if at+len(box) > len(lines) {
		at = max(bar, row-len(box))
	}
	col := m.gutterWidth() + visualCol(m.buf.Line(m.cur.Line), m.cur.Col) - m.lft
	col = max(0, min(col, w-bw))
	out := append([]string(nil), lines...)
	for i, b := range box {
		r := at + i
		if r < 0 || r >= len(out) {
			continue
		}
		left := ansi.Truncate(out[r], col, "")
		left += strings.Repeat(" ", col-ansi.StringWidth(left)) // a wide rune cut in half
		right := ansi.TruncateLeft(out[r], col+bw, "")
		out[r] = padRight(left+b+right, w)
	}
	return out
}
