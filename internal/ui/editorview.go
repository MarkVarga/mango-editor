package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/highlight"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const tabWidth = 4

// controlPlaceholder is drawn for characters a terminal would act on or
// not draw at all (ESC, CR, form feed, BOM...).
const controlPlaceholder = '·'

func isInvisible(r rune) bool { return unicode.IsControl(r) || r == 0xFEFF }

var (
	gutterStyle            = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	errorMark              = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Render("●")
	warnMark               = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Render("●")
	cursorStyle            = lipgloss.NewStyle().Reverse(true)
	selectionBg            = lipgloss.Color("#264F78") // VS Code's dark-theme selection
	hintStyle              = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Italic(true)
	reloadFlashStyle       = lipgloss.NewStyle().Background(lipgloss.Color("#1E3A2F"))
	reloadFlashGutterStyle = lipgloss.NewStyle().Background(lipgloss.Color("#1E3A2F")).Foreground(lipgloss.Color("114")).Bold(true)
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
	if !m.cfg.ShowLineNumbers {
		return 2 // diagnostic marker + space
	}
	return 1 + len(fmt.Sprint(m.buf.LineCount())) + 1 // marker + number + space
}

func (m Model) textWidth() int { return max(1, m.editorWidth()-m.gutterWidth()) }

func (m *Model) scrollToCursor() {
	if m.buf == nil {
		return
	}
	h := m.editorHeight()
	if m.cur.Line < m.top {
		m.top = m.cur.Line
	}
	if m.cfg.WordWrap {
		m.lft = 0
		tw := m.textWidth()
		_, curSub := m.wrappedLineLayout(m.cur.Line, tw)
		// Walk backward from m.cur.Line-1 down to m.top counting wrapped rows
		// in a single O(viewport) pass instead of re-laying out from m.top on
		// every increment.
		rows := curSub + 1
		minTop := m.cur.Line
		for ln := m.cur.Line - 1; ln >= m.top; ln-- {
			ch, _ := m.wrappedLineLayout(ln, tw)
			if rows+len(ch) > h {
				break
			}
			rows += len(ch)
			minTop = ln
		}
		if m.top < minTop {
			m.top = minTop
		}
		return
	}
	if m.cur.Line >= m.top+h {
		m.top = m.cur.Line - h + 1
	}
	line := m.buf.Line(m.cur.Line)
	vc := visualCol(line, m.cur.Col) + m.inlayCellsBefore(line, m.cur.Line, m.cur.Col)
	cw := 1
	if m.cur.Col < len(line) && line[m.cur.Col] != '\t' {
		cw = max(1, runeCells(line[m.cur.Col]))
	}
	w := m.textWidth()
	if vc < m.lft {
		m.lft = vc
	}
	if vc+cw > m.lft+w {
		m.lft = max(0, vc+cw-w)
	}
}

// cell is one screen column of a line.
type cell struct {
	r        rune
	span     int   // index into the line's spans, -1 for unstyled
	cursor   bool  // the cursor is on this cell
	cont     bool  // right half of a wide rune
	sel      bool  // inside the selection
	match    uint8 // 0=none, 1=find match, 2=current find match
	bracket  bool  // matching bracket highlight
	virtual  bool  // non-buffer inline annotation (e.g. LSP inlay hint)
	meowHint bool  // Meow numeric step indicator badge (1..9)
}

// lineCells lays a line out in screen cells. Runes [selFrom, selTo) are
// selected; selTo > len(line) means the line break is selected too.
func lineCells(line []rune, spans []highlight.Span, cursorCol, selFrom, selTo int) []cell {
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
		sel := i >= selFrom && i < selTo
		if r == '\t' {
			n := tabWidth - len(cells)%tabWidth
			for j := 0; j < n; j++ {
				cells = append(cells, cell{r: ' ', span: span, cursor: cur && j == 0, sel: sel})
			}
			continue
		}
		if isInvisible(r) {
			r = controlPlaceholder
		}
		cells = append(cells, cell{r: r, span: span, cursor: cur, sel: sel})
		for j := 1; j < runeCells(r); j++ {
			cells = append(cells, cell{span: span, cont: true, sel: sel})
		}
	}
	if breakSel := selTo > len(line); cursorCol >= len(line) || breakSel {
		cells = append(cells, cell{r: ' ', span: -1, cursor: cursorCol >= len(line), sel: breakSel})
	}
	return cells
}

// editorUsesBlockCursor reports whether the active editor cursor should render
// as a Vim-style solid block (only in Meow NORMAL/BEACON mode) rather than a
// thin vertical bar cursor (standard editing and Meow INSERT mode).
func (m Model) editorUsesBlockCursor() bool {
	return m.meowEnabled() && m.meowNormal
}

// editorCursor returns the terminal hardware bar cursor (│) for the active
// editor pane whenever the editor is focused in non-Meow or Meow INSERT mode.
// In Meow NORMAL/BEACON mode, nil is returned so the solid themed block cell
// renders without a duplicate hardware cursor.
func (m Model) editorCursor() *tea.Cursor {
	if m.workspace != wsEditor || m.welcome != nil || m.editorUsesBlockCursor() {
		return nil
	}
	if m.focus != focusEditor || m.buf == nil || m.tab == nil || m.tab.mdPreview {
		return nil
	}
	if m.helpOpen || m.treeHelp || m.themePick != nil || m.treeOp != nil ||
		m.tabPick != nil || m.lspCfg != nil || m.fmtPick != nil || m.lintPick != nil ||
		m.projectPick != nil || m.cmdPal != nil || m.mentorPick != nil ||
		(m.mentorPop != nil && m.mentorPop.focused) || m.symPick != nil ||
		m.jump != nil || m.diagList != nil || m.search != nil || m.quick != nil ||
		m.find != nil || m.rename != nil || m.actions != nil || m.pick != nil ||
		m.lspPopOpen || (m.hover != nil && m.hover.focused) || m.hunkPop != nil ||
		m.chordArmed || m.quitArmed || m.closeArmed || m.overwriteArmed ||
		m.quitAgentsConfirmOpen() || m.updateModal != nil || m.notesModal != nil {
		return nil
	}
	if m.cur.Line < m.top || m.cur.Line >= m.buf.LineCount() {
		return nil
	}

	totalW := m.totalEditorWidth()
	bodyH := m.bodyHeight()
	paneX, paneY, paneW, paneH := m.activePaneRect(totalW, bodyH)
	gw := m.gutterWidth()
	tw := max(1, paneW-gw)

	var relRow, relCol int
	if m.cfg.WordWrap {
		row := 0
		for ln := m.top; ln < m.cur.Line && row < paneH; ln++ {
			ch, _ := m.wrappedLineLayout(ln, tw)
			row += len(ch)
		}
		chunks, curSub := m.wrappedLineLayout(m.cur.Line, tw)
		relRow = row + curSub
		if curSub >= 0 && curSub < len(chunks) {
			for i, c := range chunks[curSub] {
				if c.cursor {
					relCol = i
					break
				}
			}
		}
	} else {
		relRow = m.cur.Line - m.top
		line := m.buf.Line(m.cur.Line)
		vc := visualCol(line, m.cur.Col) + m.inlayCellsBefore(line, m.cur.Line, m.cur.Col)
		relCol = vc - m.lft
	}
	if relRow < 0 || relRow >= paneH || relCol < 0 || relCol >= tw {
		return nil
	}

	editorRelX := paneX + gw + relCol
	bodyRelY := paneY + relRow
	if m.mentorPop != nil && m.mentorPop.contains(editorRelX, bodyRelY) {
		return nil
	}

	screenX := editorRelX
	if m.treeVisible {
		screenX += m.treeWidth() + 1
	}
	screenY := m.workspaceBarHeight() + bodyRelY
	if screenX < 0 || screenX >= m.width || screenY < 0 || screenY >= m.height {
		return nil
	}

	c := tea.NewCursor(screenX, screenY)
	c.Shape = tea.CursorBar
	c.Blink = true
	if bg := cursorStyle.GetBackground(); bg != nil {
		if _, noColor := bg.(lipgloss.NoColor); !noColor {
			c.Color = bg
		}
	}
	return c
}

// renderEditor returns exactly h lines, each editorWidth() cells wide.
func (m Model) renderEditor(h int) []string {
	return m.renderEditorWithWidth(h, m.editorWidth())
}

func (m Model) renderEditorWithWidth(h, w int) []string {
	if m.buf != nil && m.tab != nil && m.tab.mdPreview {
		return m.renderMarkdownPreview(h, w)
	}
	out := make([]string, h)
	if m.buf == nil {
		blank := editorBgStyle.Render(strings.Repeat(" ", w))
		for i := range out {
			out[i] = blank
		}
		hint := hintStyle.Render(" Open a file from the tree (Enter). Ctrl+K for shortcuts.")
		out[0] = padRightBg(hint, w, editorBgStyle)
		return out
	}
	numW := m.gutterWidth() - 2
	tw := max(1, w-m.gutterWidth())
	m.tab.ensureViewportSpans(m.top, h)
	blank := editorBgStyle.Render(strings.Repeat(" ", w))
	bracketA, bracketB, hasBracket := buffer.Pos{}, buffer.Pos{}, false
	if m.focus == focusEditor {
		bracketA, bracketB, hasBracket = matchingBracket(m.buf, m.cur)
	}
	now := time.Now()
	row := 0
	for ln := m.top; row < h; ln++ {
		if ln >= m.buf.LineCount() {
			out[row] = blank
			row++
			continue
		}
		isCurLine := ln == m.cur.Line && m.focus == focusEditor
		hlLine := isCurLine && m.cfg.HighlightActiveLine
		flashed := m.tab.isReloadFlashed(ln, now)
		gStyle := gutterStyle
		baseStyle := editorBgStyle
		if flashed {
			gStyle = reloadFlashGutterStyle
			baseStyle = reloadFlashStyle
		} else if hlLine {
			gStyle = gutterActiveStyle
			baseStyle = activeLineStyle
		}
		var gutter string
		if m.cfg.ShowLineNumbers {
			gutter = m.lineMarker(ln, hlLine) + gStyle.Render(fmt.Sprintf("%*d", numW, ln+1)) + m.gitGutterMark(ln, hlLine)
		} else {
			gutter = m.lineMarker(ln, hlLine) + m.gitGutterMark(ln, hlLine)
		}
		spans := m.tab.lineSpans(ln)
		cursorCol := -1
		if isCurLine && m.editorUsesBlockCursor() {
			cursorCol = m.cur.Col
		}
		selFrom, selTo := m.selectionOnLine(ln)
		if m.jump != nil && m.jump.tab == m.tab && m.jump.matched != nil {
			selFrom, selTo = m.jumpPreviewSelection(ln)
		}
		line := m.buf.Line(ln)
		cells := lineCells(line, spans, cursorCol, selFrom, selTo)
		cells = m.applyExtraCursorCells(cells, line, ln)
		m.applyFindMatchCells(cells, line, ln)
		applyBracketMatchCells(cells, line, ln, hasBracket, bracketA, bracketB)
		cells = m.applyInlayHintCells(cells, line, ln)
		cells = m.applyMeowHintCells(cells, line, ln)
		blameNote := ""
		if isCurLine {
			blameNote = m.inlineBlameAnnotation(ln)
		}
		if m.cfg.WordWrap && (m.jump == nil || m.jump.tab != m.tab) {
			chunks := wrapCellChunks(cells, tw)
			contGutter := gStyle.Background(baseStyle.GetBackground()).Render(strings.Repeat(" ", m.gutterWidth()))
			for ci, ch := range chunks {
				if row >= h {
					break
				}
				g := gutter
				if ci > 0 {
					g = contGutter
				}
				note := ""
				if ci == len(chunks)-1 {
					note = blameNote
				}
				out[row] = g + m.renderCellsSlice(ch, spans, 0, tw, baseStyle, note)
				row++
			}
			continue
		}
		if m.jump != nil && m.jump.tab == m.tab {
			out[row] = gutter + m.renderJumpCells(ln, cells, tw, baseStyle)
		} else {
			out[row] = gutter + m.renderCellsSlice(cells, spans, m.lft, tw, baseStyle, blameNote)
		}
		row++
	}
	return out
}

func padRightBg(s string, w int, bg lipgloss.Style) string {
	n := lipgloss.Width(s)
	if n > w {
		s = ansi.Truncate(s, w, "")
		n = lipgloss.Width(s)
	}
	if n < w {
		s += strings.Repeat(" ", w-n)
	}
	open, closeSeq, ok := strings.Cut(bg.Render("x"), "x")
	if !ok || open == "" {
		return s
	}
	s = strings.ReplaceAll(s, "\x1b[m", closeSeq+open)
	s = strings.ReplaceAll(s, "\x1b[0m", closeSeq+open)
	return open + s + closeSeq
}

// renderCells draws cells [lft, lft+w) and pads to w, grouping runs of equal style.
func (m Model) renderCells(cells []cell, spans []highlight.Span, w int, base lipgloss.Style) string {
	return m.renderCellsWithSuffix(cells, spans, w, base, "")
}

func (m Model) renderCellsWithSuffix(cells []cell, spans []highlight.Span, w int, base lipgloss.Style, suffix string) string {
	return m.renderCellsSlice(cells, spans, m.lft, w, base, suffix)
}

func (m Model) renderCellsSlice(cells []cell, spans []highlight.Span, startX, w int, base lipgloss.Style, suffix string) string {
	var sb strings.Builder
	var run strings.Builder
	runSpan, runCursor, runSel, runMatch, runBracket, runVirtual, runMeowHint := -2, false, false, uint8(0), false, false, false
	flush := func() {
		if run.Len() == 0 {
			return
		}
		st := base
		if runMeowHint {
			st = meowHintStyle
		} else if runVirtual {
			st = hintStyle.Background(base.GetBackground())
		} else {
			if runSpan >= 0 {
				st = spans[runSpan].Style.Background(base.GetBackground())
			}
			if runBracket {
				st = st.Background(selectionBg).Underline(true).Bold(true)
			}
			if runMatch == 1 {
				st = st.Background(findMatchBg)
			} else if runMatch == 2 {
				st = st.Background(findCurMatchBg)
			}
			if runSel {
				st = st.Background(selectionBg)
			}
			if runCursor {
				st = cursorStyle
			}
		}
		sb.WriteString(st.Render(run.String()))
		run.Reset()
	}
	drawn := 0
	for x := startX; x < len(cells) && drawn < w; x++ {
		c := cells[x]
		if c.cont {
			if x == startX { // left half scrolled away
				c = cell{r: ' ', span: -1}
			} else {
				continue
			}
		}
		if c.span != runSpan || c.cursor != runCursor || c.sel != runSel || c.match != runMatch || c.bracket != runBracket || c.virtual != runVirtual || c.meowHint != runMeowHint {
			flush()
			runSpan, runCursor, runSel, runMatch, runBracket, runVirtual, runMeowHint = c.span, c.cursor, c.sel, c.match, c.bracket, c.virtual, c.meowHint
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
	if suffix != "" && drawn+4 < w {
		avail := w - drawn - 3
		note := truncate(suffix, min(lipgloss.Width(suffix), avail))
		note = strings.TrimRight(note, " ")
		if note != "" {
			gap := "   "
			sb.WriteString(base.Render(gap))
			drawn += len(gap)
			bStyle := hintStyle.Background(base.GetBackground())
			sb.WriteString(bStyle.Render(note))
			drawn += lipgloss.Width(note)
		}
	}
	if drawn < w {
		sb.WriteString(base.Render(strings.Repeat(" ", w-drawn)))
	}
	return sb.String()
}

// renderJumpCells renders one editor line while Jump Mode (Ctrl+K j) is active:
// code is dimmed and 2-letter target labels are overlaid in-place with zero
// layout shift.
func (m Model) renderJumpCells(ln int, cells []cell, w int, base lipgloss.Style) string {
	var sb strings.Builder
	dim := jumpDimStyle.Background(base.GetBackground())
	drawn := 0
	for x := m.lft; drawn < w; x++ {
		if r, st, ok := m.jumpLabelAt(ln, x); ok {
			sb.WriteString(st.Render(string(r)))
			drawn++
			continue
		}
		if x >= len(cells) {
			break
		}
		c := cells[x]
		if c.cont {
			// If a label overwrote the left half of a wide rune, fill the right half cleanly.
			if _, _, prevLbl := m.jumpLabelAt(ln, x-1); prevLbl {
				sb.WriteString(dim.Render(" "))
				drawn++
			} else if x == m.lft {
				sb.WriteString(dim.Render(" "))
				drawn++
			}
			continue
		}
		cw := 1
		if c.r != ' ' {
			cw = runeCells(c.r)
		}
		if drawn+cw > w {
			break
		}
		st := dim
		if c.sel {
			st = base.Background(selectionBg)
		}
		if c.cursor {
			st = cursorStyle
		}
		sb.WriteString(st.Render(string(c.r)))
		drawn += cw
	}
	if drawn < w {
		sb.WriteString(base.Render(strings.Repeat(" ", w-drawn)))
	}
	return sb.String()
}

// lineMarker is the gutter's first cell: the worst diagnostic on the line,
// or a Mentor mark glyph (◆ todo / ✓ done) when no error/warning is present.
func (m Model) lineMarker(line int, isCurLine bool) string {
	sev := m.worstDiagSeverityAt(line)
	if sev > 0 && sev <= lsp.SeverityError {
		if isCurLine {
			return lipgloss.NewStyle().Background(activeLineStyle.GetBackground()).Foreground(tabErrorFg).Render("●")
		}
		return errorMark
	}
	if sev == lsp.SeverityWarning {
		if isCurLine {
			return lipgloss.NewStyle().Background(activeLineStyle.GetBackground()).Foreground(tabWarnFg).Render("●")
		}
		return warnMark
	}
	if mk := m.mentorGutterMarkAt(line); mk != nil {
		if mk.Status == "done" {
			if isCurLine {
				return mentorDoneStyle.Background(activeLineStyle.GetBackground()).Render("✓")
			}
			return mentorDoneMark
		}
		if isCurLine {
			return mentorTodoStyle.Background(activeLineStyle.GetBackground()).Render("◆")
		}
		return mentorTodoMark
	}
	if isCurLine {
		return activeLineStyle.Render(" ")
	}
	return editorBgStyle.Render(" ")
}

// selectionOnLine returns the selected rune range on line ln, [-1, -1) when
// none. The end is len(line)+1 when the line break is selected.
func (m Model) selectionOnLine(ln int) (int, int) {
	a, e, ok := m.selection()
	if !ok || ln < a.Line || ln > e.Line {
		return -1, -1
	}
	from, to := 0, len(m.buf.Line(ln))+1
	if ln == a.Line {
		from = a.Col
	}
	if ln == e.Line {
		to = e.Col
	}
	return from, to
}
