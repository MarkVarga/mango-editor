package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	pickMaxRows = 10
	pickMaxCode = 512 // runes of a source line kept per entry
)

var (
	pickBoxStyle = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("252"))
	pickSelStyle = lipgloss.NewStyle().Background(lipgloss.Color("#264F78")).Foreground(lipgloss.Color("255"))
	// pickCodeStyle dims the source line next to a label.
	pickCodeStyle = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("244"))
)

// pickItem is one location in the pick list.
type pickItem struct {
	label string // "<file label>:<1-based line>"
	code  string // source line shown after the label, "" = none
	loc   lsp.Location
}

// pickList is the modal list of locations: F12 results and Shift+F12 references.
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

// newPickList builds the list for locs, labelled like the tab bar. noun is
// the singular title noun ("definition", "reference"). code is nil or holds one
// source line per loc ("" = none); sel is the preselected item.
func newPickList(noun string, locs []lsp.Location, code []string, sel int) *pickList {
	// Several entries in one file must share its label: tabLabels treats equal
	// paths as clashing base names and would widen them to the full path.
	paths := make([]string, len(locs))
	var distinct []string
	at := map[string]int{} // path -> index in distinct
	for i, l := range locs {
		paths[i] = lsp.URIToPath(l.URI)
		if _, ok := at[paths[i]]; !ok {
			at[paths[i]] = len(distinct)
			distinct = append(distinct, paths[i])
		}
	}
	distinctLabels := tabLabels(distinct)
	labels := make([]string, len(locs))
	for i := range locs {
		labels[i] = distinctLabels[at[paths[i]]]
	}
	if len(locs) != 1 {
		noun += "s"
	}
	p := &pickList{title: fmt.Sprintf("%d %s", len(locs), noun), sel: sel}
	for i, l := range locs {
		// a file name can carry control characters (URIToPath decodes %1B)
		it := pickItem{label: cleanText(fmt.Sprintf("%s:%d", labels[i], l.Range.Start.Line+1)), loc: l}
		if code != nil {
			it.code = strings.TrimLeft(cleanText(code[i]), " ")
			// a minified file has megabyte lines; measuring them every frame is slow
			if r := []rune(it.code); len(r) > pickMaxCode {
				it.code = string(r[:pickMaxCode])
			}
		}
		p.items = append(p.items, it)
	}
	p.scrollToSel()
	return p
}

// key handles one keystroke: Up/Down/PgUp/PgDn/Home/End move, Enter chooses,
// anything else closes. It returns the chosen item (nil if none) and whether
// the list closed.
func (p *pickList) key(stroke string) (*pickItem, bool) {
	last := len(p.items) - 1
	switch stroke {
	case "up", "ctrl+p":
		p.sel = max(0, p.sel-1)
	case "down", "ctrl+n":
		p.sel = min(last, p.sel+1)
	case "pgup":
		p.sel = max(0, p.sel-p.maxRows())
	case "pgdown":
		p.sel = min(last, p.sel+p.maxRows())
	case "home":
		p.sel = 0
	case "end":
		p.sel = last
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
	labelW := 0
	for _, it := range p.items {
		labelW = max(labelW, ansi.StringWidth(it.label))
	}
	inner := ansi.StringWidth(p.title) + 2
	for _, it := range p.items {
		row := 2 + labelW // mark + label
		if it.code != "" {
			row += 2 + ansi.StringWidth(it.code)
		}
		inner = max(inner, row)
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
		it := p.items[i]
		var body string
		if headW := 2 + labelW + 2; it.code == "" || headW >= inner {
			// no code, or no room for any: label only, as before
			body = st.Render(fit(mark + it.label))
		} else {
			head := mark + it.label + strings.Repeat(" ", labelW-ansi.StringWidth(it.label)+2)
			codeSt := pickCodeStyle
			if i == p.sel {
				codeSt = st
			}
			body = st.Render(head) + codeSt.Render(truncate(it.code, inner-headW))
		}
		out = append(out, pickBoxStyle.Render("│")+body+pickBoxStyle.Render("│"))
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
	paneX, paneY, paneW, paneH := m.activePaneRect(w, len(lines))
	row := m.cur.Line - m.top
	col := m.gutterWidth() + visualCol(m.buf.Line(m.cur.Line), m.cur.Col) - m.lft
	return overlayBoxInPane(lines, m.pick.lines(paneW), w, paneX, paneY, paneW, paneH, row, col, false)
}
