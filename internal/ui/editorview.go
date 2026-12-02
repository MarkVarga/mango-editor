package ui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"vsgo/internal/highlight"
	"vsgo/internal/lsp"
)

const tabWidth = 4

// controlPlaceholder is drawn for characters a terminal would act on or
// not draw at all (ESC, CR, form feed, BOM...).
const controlPlaceholder = '·'

func isInvisible(r rune) bool { return unicode.IsControl(r) || r == 0xFEFF }

var (
	gutterStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	errorMark   = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Render("●")
	warnMark    = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Render("●")
	cursorStyle = lipgloss.NewStyle().Reverse(true)
	hintStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Italic(true)
)

func runeCells(r rune) int {
	if w := runewidth.RuneWidth(r); w > 0 {
		return w
	}
	return 1 // control and zero-width runes still get a cell so the cursor can sit on them
}

// visualCol is the screen column of rune index col on line (tab stops every 4).
func visualCol(line []rune, col int) int {
	v := 0
	for i := 0; i < col && i < len(line); i++ {
		if line[i] == '\t' {
			v += tabWidth - v%tabWidth
		} else {
			v += runeCells(line[i])
		}
	}
	return v
}

func (m Model) gutterWidth() int {
	if m.buf == nil {
		return 0
	}
	return 1 + len(fmt.Sprint(m.buf.LineCount())) + 1 // marker + number + space
}

func (m Model) textWidth() int { return max(1, m.editorWidth()-m.gutterWidth()) }

func (m *Model) scrollToCursor() {
	if m.buf == nil {
		return
	}
	h := m.bodyHeight()
	if m.cur.Line < m.top {
		m.top = m.cur.Line
	}
	if m.cur.Line >= m.top+h {
		m.top = m.cur.Line - h + 1
	}
	vc := visualCol(m.buf.Line(m.cur.Line), m.cur.Col)
	w := m.textWidth()
	if vc < m.lft {
		m.lft = vc
	}
	if vc >= m.lft+w {
		m.lft = vc - w + 1
	}
}

// cell is one screen column of a line.
type cell struct {
	r      rune
	span   int  // index into the line's spans, -1 for unstyled
	cursor bool // the cursor is on this cell
	cont   bool // right half of a wide rune
}

func lineCells(line []rune, spans []highlight.Span, cursorCol int) []cell {
	var cells []cell
	si := 0
	for i, r := range line {
		for si < len(spans) && spans[si].End <= i {
			si++
		}
		span := -1
		if si < len(spans) && spans[si].Start <= i {
			span = si
		}
		cur := i == cursorCol
		if r == '\t' {
			n := tabWidth - len(cells)%tabWidth
			for j := 0; j < n; j++ {
				cells = append(cells, cell{r: ' ', span: span, cursor: cur && j == 0})
			}
			continue
		}
		if isInvisible(r) {
			r = controlPlaceholder
		}
		cells = append(cells, cell{r: r, span: span, cursor: cur})
		for j := 1; j < runeCells(r); j++ {
			cells = append(cells, cell{span: span, cont: true})
		}
	}
	if cursorCol >= len(line) {
		cells = append(cells, cell{r: ' ', span: -1, cursor: true})
	}
	return cells
}

// renderEditor returns exactly h lines, each editorWidth() cells wide.
func (m Model) renderEditor(h int) []string {
	w := m.editorWidth()
	out := make([]string, h)
	if m.buf == nil {
		for i := range out {
			out[i] = strings.Repeat(" ", w)
		}
		out[0] = padRight(hintStyle.Render(" Open a file from the tree (Enter). Ctrl+B switches focus."), w)
		return out
	}
	numW := m.gutterWidth() - 2
	tw := m.textWidth()
	for i := range out {
		ln := m.top + i
		if ln >= m.buf.LineCount() {
			out[i] = strings.Repeat(" ", w)
			continue
		}
		gutter := m.lineMarker(ln) + gutterStyle.Render(fmt.Sprintf("%*d", numW, ln+1)) + " "
		var spans []highlight.Span
		if ln < len(m.spans) {
			spans = m.spans[ln]
		}
		cursorCol := -1
		if ln == m.cur.Line && m.focus == focusEditor {
			cursorCol = m.cur.Col
		}
		out[i] = gutter + m.renderCells(lineCells(m.buf.Line(ln), spans, cursorCol), spans, tw)
	}
	return out
}

// renderCells draws cells [lft, lft+w) and pads to w, grouping runs of equal style.
func (m Model) renderCells(cells []cell, spans []highlight.Span, w int) string {
	var sb strings.Builder
	var run strings.Builder
	runSpan, runCursor := -2, false
	flush := func() {
		if run.Len() == 0 {
			return
		}
		st := lipgloss.NewStyle()
		if runSpan >= 0 {
			st = spans[runSpan].Style
		}
		if runCursor {
			st = cursorStyle
		}
		sb.WriteString(st.Render(run.String()))
		run.Reset()
	}
	drawn := 0
	for x := m.lft; x < len(cells) && drawn < w; x++ {
		c := cells[x]
		if c.cont {
			if x == m.lft { // left half scrolled away
				c = cell{r: ' ', span: -1}
			} else {
				continue
			}
		}
		if c.span != runSpan || c.cursor != runCursor {
			flush()
			runSpan, runCursor = c.span, c.cursor
		}
		cw := 1
		if c.r != ' ' {
			cw = runeCells(c.r)
		}
		if drawn+cw > w { // wide rune doesn't fit at the right edge
			break
		}
		run.WriteRune(c.r)
		drawn += cw
	}
	flush()
	return sb.String() + strings.Repeat(" ", w-drawn)
}

// lineMarker is the gutter's first cell: the worst diagnostic on the line.
func (m Model) lineMarker(line int) string {
	ds := m.diagnosticsAt(line)
	if len(ds) == 0 {
		return " "
	}
	if ds[0].severity <= lsp.SeverityError {
		return errorMark
	}
	if ds[0].severity == lsp.SeverityWarning {
		return warnMark
	}
	return " "
}
