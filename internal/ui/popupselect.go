package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

// popupSelection provides cursor navigation, text highlighting, and clipboard
// copy over rendered popup content (shared by Hover and Error popups).
type popupSelection struct {
	active    bool
	selecting bool
	visual    bool // true when selection was explicitly toggled via 'v'
	cur       buffer.Pos
	anchor    buffer.Pos
}

func stripPopupLines(content []string) [][]rune {
	plain := make([][]rune, len(content))
	for i, l := range content {
		plain[i] = []rune(ansi.Strip(l))
	}
	return plain
}

func clampPopupPos(p buffer.Pos, plain [][]rune) buffer.Pos {
	if len(plain) == 0 {
		return buffer.Pos{}
	}
	p.Line = max(0, min(p.Line, len(plain)-1))
	p.Col = max(0, min(p.Col, len(plain[p.Line])))
	return p
}

func (ps *popupSelection) bounds(plain [][]rune) (start, end buffer.Pos, hasSel bool) {
	if !ps.active || !ps.selecting || len(plain) == 0 {
		return buffer.Pos{}, buffer.Pos{}, false
	}
	a := clampPopupPos(ps.anchor, plain)
	c := clampPopupPos(ps.cur, plain)
	if a == c {
		return a, c, false
	}
	start, end = buffer.Ordered(a, c)
	return start, end, true
}

func (ps *popupSelection) selectedText(plain [][]rune) string {
	start, end, ok := ps.bounds(plain)
	if !ok {
		return ""
	}
	if start.Line == end.Line {
		return string(plain[start.Line][start.Col:end.Col])
	}
	var parts []string
	parts = append(parts, string(plain[start.Line][start.Col:]))
	for l := start.Line + 1; l < end.Line; l++ {
		parts = append(parts, string(plain[l]))
	}
	parts = append(parts, string(plain[end.Line][:end.Col]))
	return strings.Join(parts, "\n")
}

func plainPopupAllText(plain [][]rune) string {
	lines := make([]string, len(plain))
	for i, r := range plain {
		lines[i] = strings.TrimRight(string(r), " ")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func (ps *popupSelection) moveCursor(dir string, plain [][]rune, rows int) {
	if len(plain) == 0 {
		return
	}
	p := clampPopupPos(ps.cur, plain)
	switch dir {
	case "left":
		if p.Col > 0 {
			p.Col--
		} else if p.Line > 0 {
			p.Line--
			p.Col = len(plain[p.Line])
		}
	case "right":
		if p.Col < len(plain[p.Line]) {
			p.Col++
		} else if p.Line+1 < len(plain) {
			p.Line++
			p.Col = 0
		}
	case "up":
		if p.Line > 0 {
			p.Line--
			p.Col = min(p.Col, len(plain[p.Line]))
		}
	case "down":
		if p.Line+1 < len(plain) {
			p.Line++
			p.Col = min(p.Col, len(plain[p.Line]))
		}
	case "home":
		p.Col = 0
	case "end":
		p.Col = len(plain[p.Line])
	case "pgup":
		p.Line = max(0, p.Line-max(1, rows))
		p.Col = min(p.Col, len(plain[p.Line]))
	case "pgdown":
		p.Line = min(len(plain)-1, p.Line+max(1, rows))
		p.Col = min(p.Col, len(plain[p.Line]))
	}
	ps.cur = clampPopupPos(p, plain)
}

// enterCursor activates cursor navigation inside a popup without starting a
// text selection. The cursor starts at the first non-space rune on top.
func (ps *popupSelection) enterCursor(plain [][]rune, top int) {
	if len(plain) == 0 {
		return
	}
	ps.active = true
	ps.selecting = false
	ps.visual = false
	line := max(0, min(top, len(plain)-1))
	col := 0
	for col < len(plain[line]) && plain[line][col] == ' ' {
		col++
	}
	ps.cur = buffer.Pos{Line: line, Col: col}
	ps.anchor = ps.cur
}

// handleKey processes cursor navigation, text selection, and copy keys for a popup.
// handleKey processes cursor navigation, selection, and copy keys inside a
// focused popup (hover or error detail). When meow is true, Meow-style
// selection-first keys (w, b, x, H/J/K/L, ;, g, 0/$) also work inside the
// popup and stray printable keys are swallowed instead of closing the popup.
// Returns (handled, copyText).
func (ps *popupSelection) handleKey(stroke, text string, plain [][]rune, top *int, rows int, meow bool) (handled bool, copied string) {
	if len(plain) == 0 {
		return false, ""
	}
	ensureCursor := func() {
		if !ps.active {
			ps.enterCursor(plain, *top)
		}
	}
	keepVisible := func() {
		if ps.cur.Line < *top {
			*top = ps.cur.Line
		}
		if ps.cur.Line >= *top+rows {
			*top = ps.cur.Line - rows + 1
		}
		*top = max(0, min(*top, max(0, len(plain)-rows)))
	}
	popupWordNext := func() {
		pos := clampPopupPos(ps.cur, plain)
		for {
			line := plain[pos.Line]
			if pos.Col < len(line) && isMeowWordRune(line[pos.Col]) {
				break
			}
			if pos.Col < len(line) {
				pos.Col++
			} else if pos.Line+1 < len(plain) {
				pos.Line++
				pos.Col = 0
			} else {
				return
			}
		}
		start := pos
		line := plain[pos.Line]
		for pos.Col < len(line) && isMeowWordRune(line[pos.Col]) {
			pos.Col++
		}
		if ps.visual {
			ps.selecting = true
		} else if meow {
			ps.anchor = start
			ps.selecting = true
		} else {
			ps.selecting = false
			ps.anchor = pos
		}
		ps.cur = pos
	}
	popupWordPrev := func() {
		pos := clampPopupPos(ps.cur, plain)
		for {
			if pos.Col > 0 {
				pos.Col--
			} else if pos.Line > 0 {
				pos.Line--
				pos.Col = len(plain[pos.Line])
				continue
			} else {
				return
			}
			if isMeowWordRune(plain[pos.Line][pos.Col]) {
				break
			}
		}
		end := buffer.Pos{Line: pos.Line, Col: pos.Col + 1}
		line := plain[pos.Line]
		for pos.Col > 0 && isMeowWordRune(line[pos.Col-1]) {
			pos.Col--
		}
		if ps.visual {
			ps.selecting = true
		} else if meow {
			ps.anchor = end
			ps.selecting = true
		} else {
			ps.selecting = false
			ps.anchor = pos
		}
		ps.cur = pos
	}

	// Ctrl+A selects all popup content.
	if stroke == "ctrl+a" {
		ps.active = true
		ps.selecting = true
		ps.visual = false
		ps.anchor = buffer.Pos{Line: 0, Col: 0}
		last := len(plain) - 1
		ps.cur = buffer.Pos{Line: last, Col: len(plain[last])}
		return true, ""
	}

	// Ctrl+C or y copies current selection (or full popup text when nothing selected).
	if stroke == "ctrl+c" || stroke == "y" || text == "y" {
		if s := ps.selectedText(plain); s != "" {
			ps.selecting = false
			ps.visual = false
			return true, s
		}
		return true, plainPopupAllText(plain)
	}

	// 'v' toggles visual/cursor selection mode inside the popup.
	if stroke == "v" || text == "v" {
		if !ps.active {
			ensureCursor()
			ps.selecting = true
			ps.visual = true
		} else {
			ps.selecting = !ps.selecting
			ps.visual = ps.selecting
			ps.anchor = ps.cur
		}
		keepVisible()
		return true, ""
	}

	// Shift+movement starts or extends selection immediately.
	if base, ok := shiftMovement(stroke); ok {
		ensureCursor()
		if !ps.selecting {
			ps.anchor = ps.cur
			ps.selecting = true
		}
		ps.moveCursor(base, plain, rows)
		keepVisible()
		return true, ""
	}

	if !ps.active {
		return false, ""
	}

	// While selection is active, Esc clears the selection and stays in cursor mode.
	// When not selecting, return false so the popup caller decides whether to exit
	// cursor mode or close the popup.
	if stroke == "esc" {
		if ps.selecting {
			ps.selecting = false
			ps.visual = false
			ps.anchor = ps.cur
			return true, ""
		}
		return false, ""
	}
	if stroke == "q" || text == "q" {
		return false, ""
	}

	key := stroke
	if len(text) == 1 && (stroke == text || stroke == "shift+"+strings.ToLower(text)) {
		key = text
	}

	// Plain non-extending movement clears transient (non-'v') selections —
	// matching Meow's main-editor behavior where h/j/k/l move without
	// extending a prior w/e/b/x selection while H/J/K/L extend it.
	movePlain := func(dir string) {
		if ps.selecting && !ps.visual {
			ps.selecting = false
		}
		ps.moveCursor(dir, plain, rows)
		if !ps.selecting {
			ps.anchor = ps.cur
		}
		keepVisible()
	}

	// Movement keys inside active cursor mode.
	switch key {
	case "left", "right", "up", "down", "home", "end", "pgup", "pgdown":
		movePlain(key)
		return true, ""
	case "ctrl+n", "j":
		movePlain("down")
		return true, ""
	case "ctrl+p", "k":
		movePlain("up")
		return true, ""
	case "h":
		movePlain("left")
		return true, ""
	case "l":
		movePlain("right")
		return true, ""
	case "H", "J", "K", "L":
		if !ps.selecting {
			ps.anchor = ps.cur
			ps.selecting = true
		}
		dir := map[string]string{"H": "left", "J": "down", "K": "up", "L": "right"}[key]
		ps.moveCursor(dir, plain, rows)
		keepVisible()
		return true, ""
	case "0", "^":
		movePlain("home")
		return true, ""
	case "$":
		movePlain("end")
		return true, ""
	case "w", "e":
		popupWordNext()
		keepVisible()
		return true, ""
	case "b":
		popupWordPrev()
		keepVisible()
		return true, ""
	case ";":
		if ps.selecting && ps.anchor != ps.cur {
			ps.anchor, ps.cur = ps.cur, ps.anchor
			keepVisible()
		}
		return true, ""
	case "g":
		ps.selecting = false
		ps.visual = false
		ps.anchor = ps.cur
		return true, ""
	}
	if meow {
		if key == "x" {
			cur := clampPopupPos(ps.cur, plain)
			if ps.selecting {
				s, e, _ := ps.bounds(plain)
				nextLine := min(len(plain)-1, e.Line+1)
				ps.anchor = buffer.Pos{Line: s.Line, Col: 0}
				ps.cur = buffer.Pos{Line: nextLine, Col: len(plain[nextLine])}
			} else {
				ps.anchor = buffer.Pos{Line: cur.Line, Col: 0}
				ps.cur = buffer.Pos{Line: cur.Line, Col: len(plain[cur.Line])}
				ps.selecting = true
			}
			keepVisible()
			return true, ""
		}
		if len(text) > 0 {
			// Swallow other printable letters in Meow mode so focused hover doesn't
			// unexpectedly close and leak subsequent keys into the buffer.
			return true, ""
		}
	}
	return false, ""
}

// renderLine renders lineIdx with selection highlight and popup cursor when
// ps.active is true; lines without the cursor or selection keep their original
// ANSI styling.
func (ps *popupSelection) renderLine(lineIdx int, styled string, plain [][]rune) string {
	if !ps.active || lineIdx < 0 || lineIdx >= len(plain) {
		return styled
	}
	start, end, hasSel := ps.bounds(plain)
	cur := clampPopupPos(ps.cur, plain)
	lineInSel := hasSel && lineIdx >= start.Line && lineIdx <= end.Line
	if lineIdx != cur.Line && !lineInSel {
		return styled
	}
	runes := plain[lineIdx]
	selHighlight := lipgloss.NewStyle().Background(selectionBg)

	var sb strings.Builder
	for col, r := range runes {
		s := string(r)
		inSel := hasSel && (lineIdx > start.Line || (lineIdx == start.Line && col >= start.Col)) &&
			(lineIdx < end.Line || (lineIdx == end.Line && col < end.Col))
		if lineIdx == cur.Line && col == cur.Col {
			sb.WriteString(cursorStyle.Render(s))
		} else if inSel {
			sb.WriteString(selHighlight.Render(s))
		} else {
			sb.WriteString(s)
		}
	}
	// Cursor at end of line.
	if lineIdx == cur.Line && cur.Col >= len(runes) {
		sb.WriteString(cursorStyle.Render(" "))
	}
	return sb.String()
}

func (m *Model) copyPopupText(text string) tea.Cmd {
	if text == "" {
		return nil
	}
	cmd := m.copyText(text)
	if !strings.HasPrefix(m.status, "clipboard:") {
		m.status = fmt.Sprintf("copied %d chars", len([]rune(text)))
	}
	return cmd
}
