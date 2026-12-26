package ui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	diagPopupMaxRows = 10
	diagPopupMaxW    = 78
	diagListMaxRows  = 8
	diagListMaxW     = 78
)

var (
	diagErrBadge  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("203"))
	diagWarnBadge = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	diagInfoBadge = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("111"))
	diagHintBadge = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
)

type fileDiag struct {
	pos      buffer.Pos
	endCol   int
	severity int
	source   string
	code     string
	msg      string // first-line sanitized summary
	fullMsg  string // full sanitized multi-line message
}

// diagPopup is a hover-style floating box displaying full diagnostic details
// for the cursor line.
type diagPopup struct {
	tab   *tab
	line  int
	items []fileDiag
	index int // 1-based index in file (0 = not indexed)
	total int // total diagnostics in file
	top   int // vertical scroll offset
	sel   popupSelection

	cacheInner   int
	cacheContent []string
	cachePlain   [][]rune
	cacheWidth   int
}

// diagEntry is one diagnostic in the project-wide diagnostics palette (Ctrl+K E).
type diagEntry struct {
	rel      string
	full     string
	line     int // 0-based
	col      int // rune col
	endCol   int // rune col
	severity int
	source   string
	code     string
	msg      string
	fullMsg  string
	preview  []previewLine
}

// diagPalette is the project-wide diagnostics modal (Ctrl+K E) with live
// context preview, matching the Project Search (Ctrl+K /) layout.
type diagPalette struct {
	items     []diagEntry
	fileCount int
	sel, top  int
}

func severityTag(sev int) string {
	switch sev {
	case lsp.SeverityError:
		return "[E]"
	case lsp.SeverityWarning:
		return "[W]"
	case lsp.SeverityInfo:
		return "[I]"
	case lsp.SeverityHint:
		return "[H]"
	default:
		return "[?]"
	}
}

func severityName(sev int) string {
	switch sev {
	case lsp.SeverityError:
		return "Error"
	case lsp.SeverityWarning:
		return "Warning"
	case lsp.SeverityInfo:
		return "Info"
	case lsp.SeverityHint:
		return "Hint"
	default:
		return "Diagnostic"
	}
}

func renderSeverityBadge(sev int, label string) string {
	switch sev {
	case lsp.SeverityError:
		return diagErrBadge.Render(label)
	case lsp.SeverityWarning:
		return diagWarnBadge.Render(label)
	case lsp.SeverityInfo:
		return diagInfoBadge.Render(label)
	default:
		return diagHintBadge.Render(label)
	}
}

func cleanDiagLine(msg string) string {
	first, _, _ := strings.Cut(msg, "\n")
	return sanitizeSingleLine(first)
}

func sanitizeSingleLine(s string) string {
	s = strings.TrimSpace(s)
	var sb strings.Builder
	for _, r := range s {
		if r == '\t' {
			sb.WriteByte(' ')
		} else if !unicode.IsControl(r) && !isInvisible(r) {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func cleanDiagMultiline(msg string) string {
	msg = strings.ReplaceAll(msg, "\r\n", "\n")
	msg = strings.ReplaceAll(msg, "\r", "\n")
	rawLines := strings.Split(msg, "\n")
	out := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		var sb strings.Builder
		for _, r := range l {
			if r == '\t' {
				sb.WriteString("  ")
			} else if !unicode.IsControl(r) && !isInvisible(r) {
				sb.WriteRune(r)
			}
		}
		out = append(out, strings.TrimRight(sb.String(), " "))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// wrapDiagText word-wraps s into lines of at most width cells, preserving
// explicit newlines.
func wrapDiagText(s string, width int) []string {
	if width < 1 {
		return nil
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		// Preserve leading indentation (up to 4 spaces) for indented sub-lines.
		lead := 0
		for lead < len(para) && lead < 4 && para[lead] == ' ' {
			lead++
		}
		cur := strings.Repeat(" ", lead)
		for i, w := range words {
			add := w
			if i > 0 {
				add = " " + w
			}
			if ansi.StringWidth(cur)+ansi.StringWidth(add) <= width {
				cur += add
				continue
			}
			if strings.TrimSpace(cur) != "" {
				out = append(out, cur)
				cur = strings.Repeat(" ", lead)
			}
			// Hard-break a single word wider than width.
			for ansi.StringWidth(w) > width {
				part := ansi.Truncate(w, width, "")
				if part == "" {
					break
				}
				out = append(out, part)
				w = w[len(part):]
			}
			cur += w
		}
		if cur != "" {
			out = append(out, cur)
		}
	}
	return out
}

func formatDiagCode(raw json.RawMessage) string {
	raw = []byte(strings.TrimSpace(string(raw)))
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return sanitizeSingleLine(s)
	}
	var n int64
	if json.Unmarshal(raw, &n) == nil {
		return strconv.FormatInt(n, 10)
	}
	return ""
}

func formatDiagOrigin(source, code string) string {
	source = sanitizeSingleLine(source)
	code = sanitizeSingleLine(code)
	switch {
	case source != "" && code != "":
		return source + " (" + code + ")"
	case source != "":
		return source
	case code != "":
		return "(" + code + ")"
	default:
		return ""
	}
}

func sortedFileDiags(b *buffer.Buffer, ds []lsp.Diagnostic) []fileDiag {
	if len(ds) == 0 {
		return nil
	}
	out := make([]fileDiag, 0, len(ds))
	for _, d := range ds {
		line := max(0, min(d.Range.Start.Line, b.LineCount()-1))
		col := lsp.UTF16ToRuneCol(b.Line(line), max(0, d.Range.Start.Character))
		endCol := col + 1
		if d.Range.End.Line == d.Range.Start.Line {
			ec := lsp.UTF16ToRuneCol(b.Line(line), max(0, d.Range.End.Character))
			if ec > col {
				endCol = ec
			}
		} else {
			endCol = len(b.Line(line))
		}
		out = append(out, fileDiag{
			pos:      buffer.Pos{Line: line, Col: col},
			endCol:   endCol,
			severity: d.Severity,
			source:   sanitizeSingleLine(d.Source),
			code:     formatDiagCode(d.Code),
			msg:      cleanDiagLine(d.Message),
			fullMsg:  cleanDiagMultiline(d.Message),
		})
	}
	slices.SortStableFunc(out, func(a, b fileDiag) int {
		if a.pos.Line != b.pos.Line {
			return cmp.Compare(a.pos.Line, b.pos.Line)
		}
		if a.pos.Col != b.pos.Col {
			return cmp.Compare(a.pos.Col, b.pos.Col)
		}
		return cmp.Compare(a.severity, b.severity)
	})
	return out
}

// enterDiagTransient enters the Emacs/Spacemacs-style File Errors transient
// state (Ctrl+K e), keeping a bottom Which-Key bar with n (next) / p (prev)
// and displaying the diagnostic at the cursor in a floating popup.
func (m *Model) enterDiagTransient() {
	if m.buf == nil {
		return
	}
	m.focus = focusEditor
	m.hover = nil
	m.pick = nil
	m.endCompletion()
	m.endSignature()
	m.diagMode = true
	m.status = ""

	ds := sortedFileDiags(m.buf, m.lsp.diags[m.bufKey])
	if len(ds) == 0 {
		m.diagPop = nil
		return
	}
	// If the cursor is already on a line with diagnostics, show them right away;
	// otherwise jump to the nearest diagnostic at or after the cursor.
	for i, d := range ds {
		if d.pos.Line == m.cur.Line {
			m.openDiagPopupForLine(ds, i)
			return
		}
	}
	m.jumpDiagnostic(1)
}

func (m *Model) exitDiagTransient() {
	m.diagMode = false
	m.diagPop = nil
}

func (m *Model) openDiagPopupForLine(ds []fileDiag, focusIdx int) {
	line := ds[focusIdx].pos.Line
	var onLine []fileDiag
	for _, d := range ds {
		if d.pos.Line == line {
			onLine = append(onLine, d)
		}
	}
	m.diagPop = &diagPopup{
		tab:   m.tab,
		line:  line,
		items: onLine,
		index: focusIdx + 1,
		total: len(ds),
	}
}

// jumpDiagnostic moves the cursor to the next (delta > 0) or previous
// (delta < 0) diagnostic in the active file, wrapping around the ends, and
// displays its floating diagnostic popup.
func (m *Model) jumpDiagnostic(delta int) {
	if m.buf == nil {
		return
	}
	ds := sortedFileDiags(m.buf, m.lsp.diags[m.bufKey])
	if len(ds) == 0 {
		m.diagPop = nil
		m.status = "no diagnostics in file"
		return
	}

	idx := -1
	if delta > 0 {
		for i, d := range ds {
			if buffer.Less(m.cur, d.pos) {
				idx = i
				break
			}
		}
		if idx < 0 {
			idx = 0
		}
	} else {
		for i := len(ds) - 1; i >= 0; i-- {
			if buffer.Less(ds[i].pos, m.cur) {
				idx = i
				break
			}
		}
		if idx < 0 {
			idx = len(ds) - 1
		}
	}

	target := ds[idx]
	if target.pos != m.cur {
		m.pushBack(place{path: m.buf.Path, pos: m.cur})
	}
	m.clearSelection()
	m.endCompletion()
	m.endSignature()
	m.cur = m.buf.Clamp(target.pos)
	m.buf.BreakUndoGroup()
	m.scrollToCursor()
	m.openDiagPopupForLine(ds, idx)
}

// handleDiagTransientKey handles keystrokes while the File Errors transient
// state (Ctrl+K e) is active. handled == false means transient mode exited and
// the caller should dispatch the key normally.
func (m *Model) handleDiagTransientKey(stroke, text string) (bool, tea.Cmd) {
	if !m.diagMode {
		return false, nil
	}
	if m.diagPop != nil {
		content, plain, _ := m.diagPop.rendered(max(1, min(diagPopupMaxW, m.editorWidth()-2)))
		rows := max(1, min(diagPopupMaxRows, len(content)))
		if stroke == "enter" {
			if !m.diagPop.sel.active {
				m.diagPop.sel.enterCursor(plain, m.diagPop.top)
			}
			return true, nil
		}
		if handled, copied := m.diagPop.sel.handleKey(stroke, text, plain, &m.diagPop.top, rows, m.meowEnabled()); handled {
			if copied != "" {
				return true, m.copyPopupText(copied)
			}
			return true, nil
		}
		if m.diagPop.sel.active && stroke == "esc" {
			m.diagPop.sel.active = false
			m.diagPop.sel.selecting = false
			return true, nil
		}
	}
	switch {
	case stroke == "n" || text == "n":
		m.jumpDiagnostic(1)
		return true, nil
	case stroke == "p" || text == "p":
		m.jumpDiagnostic(-1)
		return true, nil
	case stroke == "E" || stroke == "shift+e" || text == "E":
		m.exitDiagTransient()
		m.openDiagPalette()
		return true, nil
	case stroke == "esc" || stroke == "q" || text == "q":
		m.exitDiagTransient()
		return true, nil
	case stroke == "up" || stroke == "down" || stroke == "pgup" || stroke == "pgdown" || stroke == "ctrl+p" || stroke == "ctrl+n":
		if m.diagPop != nil {
			m.scrollDiagPopup(stroke)
			return true, nil
		}
	}
	// Any other key exits transient mode and runs normally.
	m.exitDiagTransient()
	return false, nil
}

func (m *Model) scrollDiagPopup(stroke string) {
	if m.diagPop == nil {
		return
	}
	content, _, _ := m.diagPop.rendered(max(1, min(diagPopupMaxW, m.editorWidth()-2)))
	rows := max(1, min(diagPopupMaxRows, len(content)))
	switch stroke {
	case "up", "ctrl+p":
		m.diagPop.top--
	case "down", "ctrl+n":
		m.diagPop.top++
	case "pgup":
		m.diagPop.top -= rows
	case "pgdown":
		m.diagPop.top += rows
	}
	m.diagPop.top = max(0, min(m.diagPop.top, max(0, len(content)-rows)))
}

func (p *diagPopup) contentLines(inner int) []string {
	var out []string
	for i, d := range p.items {
		if i > 0 {
			out = append(out, "")
		}
		header := renderSeverityBadge(d.severity, "["+severityName(d.severity)+"]")
		if origin := formatDiagOrigin(d.source, d.code); origin != "" {
			header += " " + wkDimStyle.Render(origin)
		}
		out = append(out, " "+header)
		wrapped := wrapDiagText(d.fullMsg, max(1, inner-2))
		for _, w := range wrapped {
			out = append(out, " "+w)
		}
	}
	return out
}

func (p *diagPopup) rendered(maxInner int) ([]string, [][]rune, int) {
	if p.cacheContent != nil && p.cacheInner == maxInner {
		return p.cacheContent, p.cachePlain, p.cacheWidth
	}
	content := p.contentLines(maxInner)
	plain := stripPopupLines(content)
	contentW := 1
	for _, l := range content {
		contentW = max(contentW, ansi.StringWidth(l)+1)
	}
	p.cacheInner = maxInner
	p.cacheContent = content
	p.cachePlain = plain
	p.cacheWidth = contentW
	return content, plain, contentW
}

func (p *diagPopup) lines(editorW, room int) []string {
	if room < 3 || editorW < 12 || len(p.items) == 0 {
		return nil
	}
	maxInner := max(1, min(diagPopupMaxW, editorW-2))
	content, plain, contentW := p.rendered(maxInner)
	if len(content) == 0 {
		return nil
	}
	rows := max(1, min(diagPopupMaxRows, min(room-2, len(content))))
	top := max(0, min(p.top, max(0, len(content)-rows)))

	title := " Diagnostic "
	if p.total > 0 {
		title = fmt.Sprintf(" Diagnostic %d/%d ", p.index, p.total)
	}
	foot := " Enter focus · Ctrl+C/y copy · v/Shift select "
	switch {
	case p.sel.active && p.sel.selecting:
		foot = " SELECT · ↑/↓/←/→ extend · Ctrl+C/y copy · v/Esc "
	case p.sel.active:
		foot = " ↑/↓/←/→ move · v/Shift select · Ctrl+C/y copy · Esc "
	case len(content) > rows:
		foot = fmt.Sprintf(" %d-%d of %d · Enter focus · Ctrl+C copy ", top+1, top+rows, len(content))
	}

	inner := max(ansi.StringWidth(title), ansi.StringWidth(foot), contentW)
	inner = max(1, min(inner, maxInner))

	tTrunc := ansi.Truncate(title, inner, "")
	out := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}
	for i, l := range content[top : top+rows] {
		rendered := l
		if p.sel.active {
			rendered = p.sel.renderLine(top+i, l, plain)
		}
		out = append(out, pickBoxStyle.Render("│")+boxFill(rendered, inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	out = append(out, pickBoxStyle.Render("└"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"┘"))
	return out
}

// overlayDiagPopup draws the hover-style diagnostic popup near the cursor line.
func (m Model) overlayDiagPopup(lines []string, w int) []string {
	if m.diagPop == nil || m.buf == nil || m.diagPop.tab != m.tab {
		return lines
	}
	paneX, paneY, paneW, paneH := m.activePaneRect(w, len(lines))
	// Reserve space for the bottom transient Which-Key bar if active.
	availH := paneH
	if m.diagMode {
		usable := max(paneY+1, len(lines)-4)
		availH = max(0, min(paneY+paneH, usable)-paneY)
	}
	row := m.cur.Line - m.top
	below := max(0, availH-row-1)
	above := max(0, row)
	room := max(below, above)
	col := m.gutterWidth() + visualCol(m.buf.Line(m.cur.Line), m.cur.Col) - m.lft
	box := m.diagPop.lines(paneW, room)
	if len(box) == 0 {
		return lines
	}
	return overlayBoxInPane(lines, box, w, paneX, paneY, paneW, availH, row, col, false)
}

// overlayDiagTransient draws the Spacemacs-style transient Which-Key bar at
// the bottom of the editor while m.diagMode is active.
func (m Model) overlayDiagTransient(lines []string, w int) []string {
	if !m.diagMode || w < 12 || len(lines) < 4 {
		return lines
	}
	inner := max(1, w-2)
	ds := sortedFileDiags(m.buf, m.lsp.diags[m.bufKey])
	title := fmt.Sprintf(" File Errors (%d) ", len(ds))
	if m.diagPop != nil && m.diagPop.total > 0 {
		title = fmt.Sprintf(" File Errors (%d/%d) ", m.diagPop.index, m.diagPop.total)
	}
	foot := " ↑/↓ scroll · E project diagnostics · Esc / q exit "

	opt1 := " " + wkKeyStyle.Render("n") + "  Next diagnostic"
	opt2 := " " + wkKeyStyle.Render("p") + "  Previous diagnostic"
	opt3 := " " + wkKeyStyle.Render("Enter") + "  Focus popup"
	var body []string
	if inner >= 66 {
		pad1 := max(2, 22-ansi.StringWidth(opt1))
		pad2 := max(2, 26-ansi.StringWidth(opt2))
		body = append(body, opt1+strings.Repeat(" ", pad1)+opt2+strings.Repeat(" ", pad2)+opt3)
	} else if inner >= 46 {
		pad := max(2, 24-ansi.StringWidth(opt1))
		body = append(body, opt1+strings.Repeat(" ", pad)+opt2)
	} else {
		body = append(body, opt1, opt2)
	}

	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}
	for _, b := range body {
		box = append(box, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("└"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"┘"))

	out := append([]string(nil), lines...)
	startRow := max(0, len(out)-len(box))
	for i, b := range box {
		r := startRow + i
		if r >= 0 && r < len(out) {
			out[r] = padRight(ansi.Truncate(b, w, ""), w)
		}
	}
	return out
}

// --- Project-wide Diagnostics Palette (Ctrl+K E) ---

func (m *Model) openDiagPalette() {
	m.hover = nil
	m.pick = nil
	m.actions = nil
	m.rename = nil
	m.find = nil
	m.quick = nil
	m.search = nil
	m.diagMode = false
	m.diagPop = nil
	m.endCompletion()
	m.endSignature()
	m.awaitingPaste = false

	pathByKey := map[string]string{}
	bufByKey := map[string]*buffer.Buffer{}
	for _, t := range m.tabs {
		pathByKey[t.bufKey] = t.buf.Path
		bufByKey[t.bufKey] = t.buf
	}

	var keys []string
	for k, ds := range m.lsp.diags {
		if len(ds) == 0 {
			continue
		}
		keys = append(keys, k)
		if _, ok := pathByKey[k]; !ok {
			pathByKey[k] = k
		}
	}
	if len(keys) == 0 {
		m.status = "no project diagnostics"
		return
	}

	activeKey := ""
	if m.buf != nil {
		activeKey = m.bufKey
	}
	slices.SortFunc(keys, func(a, b string) int {
		if a == activeKey && b != activeKey {
			return -1
		}
		if b == activeKey && a != activeKey {
			return 1
		}
		return cmp.Compare(m.relPath(pathByKey[a]), m.relPath(pathByKey[b]))
	})

	var items []diagEntry
	sel := 0
	foundSel := false

	for _, k := range keys {
		fullPath := pathByKey[k]
		rel := m.relPath(fullPath)
		fileLines := loadPreviewSource(bufByKey[k], fullPath)

		ds := append([]lsp.Diagnostic(nil), m.lsp.diags[k]...)
		slices.SortStableFunc(ds, func(a, b lsp.Diagnostic) int {
			if a.Range.Start.Line != b.Range.Start.Line {
				return cmp.Compare(a.Range.Start.Line, b.Range.Start.Line)
			}
			if a.Range.Start.Character != b.Range.Start.Character {
				return cmp.Compare(a.Range.Start.Character, b.Range.Start.Character)
			}
			return cmp.Compare(a.Severity, b.Severity)
		})

		for _, d := range ds {
			line := max(0, d.Range.Start.Line)
			if len(fileLines) > 0 && line >= len(fileLines) {
				line = len(fileLines) - 1
			}
			col := max(0, d.Range.Start.Character)
			endCol := col + 1
			if line < len(fileLines) {
				rs := []rune(fileLines[line])
				col = lsp.UTF16ToRuneCol(rs, col)
				if d.Range.End.Line == d.Range.Start.Line {
					ec := lsp.UTF16ToRuneCol(rs, max(0, d.Range.End.Character))
					if ec > col {
						endCol = ec
					} else {
						endCol = min(len(rs), col+1)
					}
				} else {
					endCol = len(rs)
				}
			}
			if !foundSel && k == activeKey && m.buf != nil {
				if !buffer.Less(buffer.Pos{Line: line, Col: col}, m.cur) {
					sel = len(items)
					foundSel = true
				}
			}
			items = append(items, diagEntry{
				rel:      rel,
				full:     fullPath,
				line:     line,
				col:      col,
				endCol:   endCol,
				severity: d.Severity,
				source:   sanitizeSingleLine(d.Source),
				code:     formatDiagCode(d.Code),
				msg:      cleanDiagLine(d.Message),
				fullMsg:  cleanDiagMultiline(d.Message),
				preview:  buildDiagPreview(fileLines, line, col, endCol),
			})
		}
	}

	m.diagList = &diagPalette{
		items:     items,
		fileCount: len(keys),
		sel:       sel,
	}
	if m.diagList.sel >= diagListMaxRows {
		m.diagList.top = m.diagList.sel - diagListMaxRows + 1
	}
}

func loadPreviewSource(b *buffer.Buffer, path string) []string {
	if b != nil {
		out := make([]string, b.LineCount())
		for i := range out {
			out[i] = string(b.Line(i))
		}
		return out
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	return strings.Split(text, "\n")
}

func buildDiagPreview(lines []string, matchLine, startCol, endCol int) []previewLine {
	if len(lines) == 0 || matchLine < 0 || matchLine >= len(lines) {
		return nil
	}
	from := max(0, matchLine-2)
	to := min(len(lines)-1, matchLine+2)
	out := make([]previewLine, 0, to-from+1)
	for i := from; i <= to; i++ {
		pl := previewLine{
			lineNum: i + 1,
			text:    lines[i],
			isMatch: i == matchLine,
		}
		if i == matchLine {
			pl.start = startCol
			pl.end = endCol
		}
		out = append(out, pl)
	}
	return out
}

func (m *Model) handleDiagPaletteKey(stroke string) {
	dp := m.diagList
	if dp == nil {
		return
	}
	switch stroke {
	case "esc":
		m.diagList = nil
		return
	case "enter":
		if dp.sel >= 0 && dp.sel < len(dp.items) {
			it := dp.items[dp.sel]
			m.diagList = nil
			if m.buf != nil {
				m.pushBack(place{path: m.buf.Path, pos: m.cur})
			}
			if m.OpenFile(it.full) == nil {
				m.cur = m.buf.Clamp(buffer.Pos{Line: it.line, Col: it.col})
				m.scrollToCursor()
				// Show the full diagnostic popup for the error we just jumped to.
				ds := sortedFileDiags(m.buf, m.lsp.diags[m.bufKey])
				for i, d := range ds {
					if d.pos.Line == m.cur.Line {
						m.openDiagPopupForLine(ds, i)
						break
					}
				}
			}
		} else {
			m.diagList = nil
		}
		return
	case "up", "k", "ctrl+p":
		if dp.sel > 0 {
			dp.sel--
		}
	case "down", "j", "ctrl+n":
		if dp.sel+1 < len(dp.items) {
			dp.sel++
		}
	case "pgup":
		dp.sel = max(0, dp.sel-diagListMaxRows)
	case "pgdown":
		dp.sel = min(max(0, len(dp.items)-1), dp.sel+diagListMaxRows)
	case "home":
		dp.sel = 0
	case "end":
		dp.sel = max(0, len(dp.items)-1)
	}
	if dp.sel < dp.top {
		dp.top = dp.sel
	}
	if dp.sel >= dp.top+diagListMaxRows {
		dp.top = dp.sel - diagListMaxRows + 1
	}
}

func (dp *diagPalette) lines(editorW, maxBody int) []string {
	if editorW < 12 || maxBody < 6 {
		return nil
	}
	inner := max(1, min(diagListMaxW, editorW-2))

	title := fmt.Sprintf(" Project Diagnostics (%d in %d files) ", len(dp.items), dp.fileCount)
	tTrunc := ansi.Truncate(title, inner, "")
	out := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}

	// Reserve room for detail + code preview pane if terminal height permits.
	var selItem *diagEntry
	var detailLines []string
	var prevLines []previewLine
	if len(dp.items) > 0 && dp.sel >= 0 && dp.sel < len(dp.items) && maxBody >= 12 {
		selItem = &dp.items[dp.sel]
		detailText := selItem.fullMsg
		if origin := formatDiagOrigin(selItem.source, selItem.code); origin != "" {
			detailText = origin + ": " + detailText
		}
		detailLines = wrapDiagText(detailText, max(1, inner-2))
		if len(detailLines) > 3 {
			detailLines = detailLines[:3]
		}
		prevLines = selItem.preview
	}
	prevReserve := 0
	if selItem != nil {
		prevReserve = 1 + len(detailLines) // divider + detail lines
		if len(prevLines) > 0 {
			prevReserve += 1 + len(prevLines) // divider + code context lines
		}
	}
	maxListRows := min(diagListMaxRows, max(1, maxBody-3-prevReserve))

	if len(dp.items) == 0 {
		out = append(out, pickBoxStyle.Render("│")+boxFill("  no diagnostics", inner)+pickBoxStyle.Render("│"))
	} else {
		rows := min(len(dp.items), maxListRows)
		top := max(0, min(dp.top, len(dp.items)-rows))
		pathColW := min(26, max(12, inner/3))
		for i := 0; i < rows; i++ {
			idx := top + i
			it := dp.items[idx]
			sel := idx == dp.sel
			prefix := "  "
			if sel {
				prefix = "▶ "
			}
			badge := severityTag(it.severity)
			if !sel {
				badge = renderSeverityBadge(it.severity, badge)
			}
			loc := fmt.Sprintf("%s:%d", it.rel, it.line+1)
			locTrunc := ansi.Truncate(loc, pathColW, "…")
			locPad := locTrunc + strings.Repeat(" ", max(0, pathColW-ansi.StringWidth(locTrunc)))
			if !sel {
				locPad = searchPathStyle.Render(locPad)
			}
			row := ansi.Truncate(prefix+badge+" "+locPad+"  "+it.msg, inner, "")
			row += strings.Repeat(" ", max(0, inner-ansi.StringWidth(row)))
			if sel {
				row = pickSelStyle.Render(row)
			} else {
				row = boxFill(row, inner)
			}
			out = append(out, pickBoxStyle.Render("│")+row+pickBoxStyle.Render("│"))
		}
	}

	if selItem != nil {
		out = append(out, pickBoxStyle.Render("├"+strings.Repeat("─", inner)+"┤"))
		for i, dl := range detailLines {
			line := " " + dl
			if i == 0 {
				line = " " + renderSeverityBadge(selItem.severity, "["+severityName(selItem.severity)+"]") + " " + dl
			}
			out = append(out, pickBoxStyle.Render("│")+boxFill(line, inner)+pickBoxStyle.Render("│"))
		}
		if len(prevLines) > 0 {
			out = append(out, pickBoxStyle.Render("├"+strings.Repeat("─", inner)+"┤"))
			for _, pl := range prevLines {
				var numStr string
				if pl.isMatch {
					numStr = searchPreviewCurLn.Render(fmt.Sprintf(">%4d ", pl.lineNum))
				} else {
					numStr = gutterStyle.Render(fmt.Sprintf(" %4d ", pl.lineNum))
				}
				code := highlightSpan(pl.text, pl.start, pl.end, !pl.isMatch)
				if !pl.isMatch {
					code = highlightSpan(pl.text, -1, -1, false)
				}
				out = append(out, pickBoxStyle.Render("│")+boxFill(numStr+code, inner)+pickBoxStyle.Render("│"))
			}
		}
	}

	foot := " ↑/↓ · Enter open · Esc close "
	fTrunc := ansi.Truncate(foot, inner, "")
	out = append(out, pickBoxStyle.Render("└"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"┘"))
	return out
}

func (m Model) overlayDiagPalette(lines []string, w int) []string {
	if m.diagList == nil || len(lines) == 0 {
		return lines
	}
	bar := 0
	if len(m.tabs) > 0 {
		bar = 1
	}
	box := m.diagList.lines(w, len(lines)-bar)
	if len(box) == 0 {
		return lines
	}
	bw := 0
	for _, b := range box {
		bw = max(bw, ansi.StringWidth(b))
	}
	col := max(0, (w-bw)/2)
	out := append([]string(nil), lines...)
	for i, b := range box {
		r := bar + i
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
