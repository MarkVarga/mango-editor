package ui

import (
	"fmt"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
)

var (
	meowNormalBadgeStyle = lipgloss.NewStyle().Background(lipgloss.Color("75")).Foreground(lipgloss.Color("234")).Bold(true)
	meowInsertBadgeStyle = lipgloss.NewStyle().Background(lipgloss.Color("114")).Foreground(lipgloss.Color("234")).Bold(true)
	meowBeaconBadgeStyle = lipgloss.NewStyle().Background(lipgloss.Color("213")).Foreground(lipgloss.Color("234")).Bold(true)
)

func (m Model) meowEnabled() bool {
	return m.cfg.ModalMode == "meow"
}

func (m *Model) toggleMeowMode() {
	if m.cfg.ModalMode == "meow" {
		m.cfg.ModalMode = ""
		m.meowNormal = false
		m.meowPending = ""
		m.meowSelKind = ""
		m.status = "Meow modal mode: off"
	} else {
		m.cfg.ModalMode = "meow"
		m.meowNormal = true
		m.meowPending = ""
		m.meowSelKind = ""
		m.status = "Meow modal mode: on (NORMAL · Space for Ctrl+K · i/a to insert)"
	}
	if m.recordState {
		_ = config.Save(m.cfg)
	}
}

func (m Model) meowStatusBadge() string {
	if !m.meowEnabled() {
		return ""
	}
	if m.meowNormal {
		if m.hasMultiCursor() {
			return meowBeaconBadgeStyle.Render(" BEACON ")
		}
		if m.meowPending != "" {
			return meowNormalBadgeStyle.Render(fmt.Sprintf(" NORMAL %s ", m.meowPending))
		}
		return meowNormalBadgeStyle.Render(" NORMAL ")
	}
	return meowInsertBadgeStyle.Render(" INSERT ")
}

// handleMeowKey intercepts editor keystrokes when Meow modal editing is enabled.
// Returns (edited, cmd, handled).
func (m *Model) handleMeowKey(stroke, text string) (bool, tea.Cmd, bool) {
	if !m.meowEnabled() || m.buf == nil {
		return false, nil, false
	}
	if !m.meowNormal {
		// INSERT mode: Esc returns to NORMAL mode; everything else runs normal Mango editing.
		if stroke == "esc" {
			m.endCompletion()
			m.endSignature()
			m.meowNormal = true
			m.meowPending = ""
			m.meowSelKind = ""
			m.buf.BreakUndoGroup()
			return false, nil, true
		}
		return false, nil, false
	}

	// NORMAL / BEACON mode: handle pending two-key sequences first (f/t/,/.).
	if m.meowPending != "" {
		pend := m.meowPending
		m.meowPending = ""
		if stroke == "esc" {
			return false, nil, true
		}
		ch := rune(0)
		if runes := []rune(text); len(runes) == 1 {
			ch = runes[0]
		} else if runes := []rune(stroke); len(runes) == 1 {
			ch = runes[0]
		}
		if ch != 0 {
			switch pend {
			case "f":
				m.meowFindChar(ch, false)
			case "t":
				m.meowFindChar(ch, true)
			case ",":
				m.meowSelectThing(ch, true)
			case ".":
				m.meowSelectThing(ch, false)
			}
			m.scrollToCursor()
		}
		return false, nil, true
	}

	key := stroke
	if len(text) == 1 && (stroke == text || stroke == "shift+"+string(unicode.ToLower(rune(text[0])))) {
		key = text
	}

	// Numeric expand (1-9) extends the active word/line selection just like Meow's meow-expand.
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		n := int(key[0] - '0')
		m.meowExpand(n)
		m.scrollToCursor()
		return false, nil, true
	}

	b := m.buf
	switch key {
	// Leader bridge: Space opens Mango's Ctrl+K Which-Key menu.
	case "space", " ":
		m.chordArmed = true
		m.chordGroup = ""
		m.status = chordWaiting
		return false, nil, true

	// Mode transitions.
	case "i":
		m.meowEnterInsert(false)
		return false, nil, true
	case "a":
		m.meowEnterInsert(true)
		return false, nil, true
	case "o":
		m.clearExtraCursors()
		m.clearSelection()
		edited := m.insertLineBelow()
		m.meowNormal = false
		m.meowSelKind = ""
		m.scrollToCursor()
		return edited, nil, true
	case "O":
		m.clearExtraCursors()
		m.clearSelection()
		edited := m.insertLineAbove()
		m.meowNormal = false
		m.meowSelKind = ""
		m.scrollToCursor()
		return edited, nil, true
	case "c":
		edited := m.meowChange()
		m.meowNormal = false
		m.meowSelKind = ""
		m.scrollToCursor()
		return edited, nil, true

	// Selection-first basic movement (h/j/k/l move, H/J/K/L extend).
	case "h":
		m.clearSelection()
		m.meowSelKind = ""
		m.move("left")
		m.scrollToCursor()
		return false, nil, true
	case "j":
		m.clearSelection()
		m.meowSelKind = ""
		m.move("down")
		m.scrollToCursor()
		return false, nil, true
	case "k":
		m.clearSelection()
		m.meowSelKind = ""
		m.move("up")
		m.scrollToCursor()
		return false, nil, true
	case "l":
		m.clearSelection()
		m.meowSelKind = ""
		m.move("right")
		m.scrollToCursor()
		return false, nil, true
	case "H":
		m.meowExtendMove("left")
		return false, nil, true
	case "J":
		m.meowExtendMove("down")
		return false, nil, true
	case "K":
		m.meowExtendMove("up")
		return false, nil, true
	case "L":
		m.meowExtendMove("right")
		return false, nil, true
	case "0", "^":
		m.clearSelection()
		m.meowSelKind = ""
		m.move("home")
		m.scrollToCursor()
		return false, nil, true
	case "$":
		m.clearSelection()
		m.meowSelKind = ""
		m.move("end")
		m.scrollToCursor()
		return false, nil, true
	case "G":
		m.clearSelection()
		m.meowSelKind = ""
		last := b.LineCount() - 1
		m.cur = buffer.Pos{Line: last, Col: len(b.Line(last))}
		m.scrollToCursor()
		return false, nil, true

	// Selection-first word / line / find / thing motions.
	case "w":
		m.meowNextWord(false)
		m.scrollToCursor()
		return false, nil, true
	case "e":
		m.meowNextWord(true)
		m.scrollToCursor()
		return false, nil, true
	case "b":
		m.meowBackWord()
		m.scrollToCursor()
		return false, nil, true
	case "x":
		m.meowSelectLine()
		m.scrollToCursor()
		return false, nil, true
	case "f", "t", ",", ".":
		m.meowPending = key
		return false, nil, true
	case ";":
		if m.selecting && m.anchor != m.cur {
			m.anchor, m.cur = m.cur, m.anchor
			m.scrollToCursor()
		}
		return false, nil, true
	case "g", "esc":
		m.clearExtraCursors()
		m.clearSelection()
		m.meowSelKind = ""
		if m.sig != nil {
			m.endSignature()
		}
		return false, nil, true

	// Operators (act on selection or char under cursor).
	case "d":
		edited, cmd := m.meowDelete(true)
		m.meowSelKind = ""
		m.scrollToCursor()
		return edited, cmd, true
	case "D":
		m.clearExtraCursors()
		line := b.Line(m.cur.Line)
		if m.cur.Col < len(line) {
			m.anchor = m.cur
			m.cur = buffer.Pos{Line: m.cur.Line, Col: len(line)}
			m.selecting = true
			edited, cmd := m.meowDelete(true)
			m.scrollToCursor()
			return edited, cmd, true
		}
		return false, nil, true
	case "y":
		cmd := m.copySelection()
		m.clearSelection()
		m.meowSelKind = ""
		return false, cmd, true
	case "p":
		cmd := m.meowPaste()
		m.meowSelKind = ""
		m.scrollToCursor()
		return true, cmd, true
	case "u":
		m.clearExtraCursors()
		m.clearSelection()
		m.meowSelKind = ""
		if p, ok := b.Undo(); ok {
			m.cur = b.Clamp(p)
			m.scrollToCursor()
			return true, nil, true
		}
		return false, nil, true
	case "U":
		m.clearExtraCursors()
		m.clearSelection()
		m.meowSelKind = ""
		if p, ok := b.Redo(); ok {
			m.cur = b.Clamp(p)
			m.scrollToCursor()
			return true, nil, true
		}
		return false, nil, true

	// Search, Smart Select & Beacon (Multicursor!).
	case "/":
		m.openFind(false)
		return false, nil, true
	case "n":
		m.meowRepeatFind(1)
		return false, nil, true
	case "N":
		m.meowRepeatFind(-1)
		return false, nil, true
	case "v":
		return false, m.startSmartSelect(), true
	case "m":
		m.selectAllOccurrences()
		m.meowSelKind = ""
		return false, nil, true
	}

	// Pass through navigation arrows, Ctrl/Alt shortcuts (Ctrl+D, Ctrl+], Alt+Z, etc.),
	// and swallow printable letters so stray keypresses never insert text in NORMAL mode.
	if len(text) > 0 {
		return false, nil, true
	}
	return false, nil, false
}

func (m *Model) meowEnterInsert(appendMode bool) {
	m.meowNormal = false
	m.meowPending = ""
	m.meowSelKind = ""
	if m.hasMultiCursor() {
		// Position every cursor at the start (i) or end (a) of its selection.
		if s, e, ok := m.selection(); ok {
			if appendMode {
				m.cur = e
			} else {
				m.cur = s
			}
			m.clearSelection()
		} else if appendMode {
			line := m.buf.Line(m.cur.Line)
			if m.cur.Col < len(line) {
				m.cur.Col++
			}
		}
		for idx := range m.tab.extraCursors {
			ec := &m.tab.extraCursors[idx]
			if ec.selecting && ec.anchor != ec.cur {
				s, e := orderPos(ec.anchor, ec.cur)
				if appendMode {
					ec.cur = e
				} else {
					ec.cur = s
				}
				ec.selecting = false
				ec.anchor = ec.cur
			} else if appendMode {
				line := m.buf.Line(ec.cur.Line)
				if ec.cur.Col < len(line) {
					ec.cur.Col++
				}
			}
		}
		m.scrollToCursor()
		return
	}
	if s, e, ok := m.selection(); ok {
		if appendMode {
			m.cur = e
		} else {
			m.cur = s
		}
		m.clearSelection()
	} else if appendMode {
		line := m.buf.Line(m.cur.Line)
		if m.cur.Col < len(line) {
			m.cur.Col++
		}
	}
	m.scrollToCursor()
}

func (m *Model) meowExtendMove(dir string) {
	if !m.selecting {
		m.anchor = m.cur
		m.selecting = true
	}
	m.meowSelKind = ""
	m.move(dir)
	m.scrollToCursor()
}

func bufNextPos(b *buffer.Buffer, p buffer.Pos) buffer.Pos {
	if p.Col < len(b.Line(p.Line)) {
		return buffer.Pos{Line: p.Line, Col: p.Col + 1}
	}
	if p.Line+1 < b.LineCount() {
		return buffer.Pos{Line: p.Line + 1, Col: 0}
	}
	return p
}

func bufPrevPos(b *buffer.Buffer, p buffer.Pos) buffer.Pos {
	if p.Col > 0 {
		return buffer.Pos{Line: p.Line, Col: p.Col - 1}
	}
	if p.Line > 0 {
		return buffer.Pos{Line: p.Line - 1, Col: len(b.Line(p.Line - 1))}
	}
	return p
}

func (m *Model) meowChange() bool {
	if m.hasMultiCursor() {
		return m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
			s, e, hasSel := c.bounds()
			if hasSel {
				p := b.DeleteRange(s, e)
				return e, cursorState{cur: p}, true
			}
			next := bufNextPos(b, c.cur)
			if next != c.cur {
				p := b.DeleteRange(c.cur, next)
				return next, cursorState{cur: p}, true
			}
			return c.cur, c, false
		})
	}
	if _, _, ok := m.selection(); ok {
		edited := false
		m.buf.Atomic(func() { edited = m.deleteSelection() })
		return edited
	}
	next := bufNextPos(m.buf, m.cur)
	if next != m.cur {
		m.cur = m.buf.DeleteRange(m.cur, next)
		return true
	}
	return false
}

func (m *Model) meowDelete(yank bool) (bool, tea.Cmd) {
	var cmd tea.Cmd
	if m.hasMultiCursor() {
		if yank {
			cmd = m.copyMultiSelection()
		}
		edited := m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
			s, e, hasSel := c.bounds()
			if hasSel {
				p := b.DeleteRange(s, e)
				return e, cursorState{cur: p}, true
			}
			next := bufNextPos(b, c.cur)
			if next != c.cur {
				p := b.DeleteRange(c.cur, next)
				return next, cursorState{cur: p}, true
			}
			return c.cur, c, false
		})
		return edited, cmd
	}
	if _, _, ok := m.selection(); ok {
		if yank {
			cmd = m.copySelection()
		}
		edited := false
		m.buf.Atomic(func() { edited = m.deleteSelection() })
		return edited, cmd
	}
	next := bufNextPos(m.buf, m.cur)
	if next != m.cur {
		if yank {
			m.anchor = m.cur
			m.cur = next
			m.selecting = true
			cmd = m.copySelection()
			m.clearSelection()
		}
		m.cur = m.buf.DeleteRange(m.cur, next)
		return true, cmd
	}
	return false, nil
}

func (m *Model) meowPaste() tea.Cmd {
	s, err := m.clip.Read()
	if err != nil {
		if m.localClip != "" {
			return m.paste(m.localClip)
		}
		m.status = "clipboard: " + err.Error()
		return nil
	}
	return m.paste(s)
}

func isMeowWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func (m *Model) meowNextWord(extend bool) {
	b := m.buf
	pos := m.cur
	line := b.Line(pos.Line)

	// Skip non-word characters (crossing line boundaries if needed).
	for {
		if pos.Col < len(line) && isMeowWordRune(line[pos.Col]) {
			break
		}
		if pos.Col < len(line) {
			pos.Col++
		} else if pos.Line+1 < b.LineCount() {
			pos.Line++
			pos.Col = 0
			line = b.Line(pos.Line)
		} else {
			return
		}
	}
	wordStart := pos
	for pos.Col < len(line) && isMeowWordRune(line[pos.Col]) {
		pos.Col++
	}
	if !extend || !m.selecting {
		m.anchor = wordStart
		m.selecting = true
	}
	m.cur = pos
	m.meowSelKind = "word"
}

func (m *Model) meowBackWord() {
	b := m.buf
	pos := m.cur
	for {
		if pos.Col > 0 {
			pos.Col--
		} else if pos.Line > 0 {
			pos.Line--
			pos.Col = len(b.Line(pos.Line))
			continue
		} else {
			return
		}
		if isMeowWordRune(b.Line(pos.Line)[pos.Col]) {
			break
		}
	}
	wordEnd := buffer.Pos{Line: pos.Line, Col: pos.Col + 1}
	line := b.Line(pos.Line)
	for pos.Col > 0 && isMeowWordRune(line[pos.Col-1]) {
		pos.Col--
	}
	m.anchor = wordEnd
	m.cur = pos
	m.selecting = true
	m.meowSelKind = "word"
}

func (m *Model) meowSelectLine() {
	b := m.buf
	if m.selecting && m.meowSelKind == "line" {
		// Repeat x extends the selection down by one more line.
		s, e := orderPos(m.anchor, m.cur)
		nextLine := e.Line
		if e.Col == 0 && e.Line > s.Line {
			// Already ends at start of nextLine; include nextLine too.
			if nextLine+1 < b.LineCount() {
				m.anchor = s
				m.cur = buffer.Pos{Line: nextLine + 1, Col: 0}
			} else {
				m.anchor = s
				m.cur = buffer.Pos{Line: nextLine, Col: len(b.Line(nextLine))}
			}
		} else if e.Line+1 < b.LineCount() {
			m.anchor = s
			m.cur = buffer.Pos{Line: e.Line + 1, Col: len(b.Line(e.Line + 1))}
		}
		return
	}
	ln := m.cur.Line
	m.anchor = buffer.Pos{Line: ln, Col: 0}
	if ln+1 < b.LineCount() {
		m.cur = buffer.Pos{Line: ln + 1, Col: 0}
	} else {
		m.cur = buffer.Pos{Line: ln, Col: len(b.Line(ln))}
	}
	m.selecting = true
	m.meowSelKind = "line"
}

func (m *Model) meowExpand(n int) {
	if !m.selecting {
		return
	}
	switch m.meowSelKind {
	case "line":
		for i := 0; i < n; i++ {
			m.meowSelectLine()
		}
	case "word":
		for i := 0; i < n; i++ {
			m.meowNextWord(true)
		}
	default:
		for i := 0; i < n; i++ {
			m.move("right")
		}
	}
}

func (m *Model) meowFindChar(target rune, till bool) {
	line := m.buf.Line(m.cur.Line)
	start := m.cur.Col + 1
	for i := start; i < len(line); i++ {
		if line[i] == target {
			m.anchor = m.cur
			endCol := i + 1
			if till {
				endCol = i
			}
			m.cur = buffer.Pos{Line: m.cur.Line, Col: endCol}
			m.selecting = m.cur != m.anchor
			m.meowSelKind = ""
			return
		}
	}
}

func (m *Model) meowSelectThing(thing rune, inner bool) {
	b := m.buf
	switch thing {
	case 'w':
		line := b.Line(m.cur.Line)
		col := m.cur.Col
		if col >= len(line) && col > 0 {
			col--
		}
		if col < len(line) && isMeowWordRune(line[col]) {
			s, e := col, col+1
			for s > 0 && isMeowWordRune(line[s-1]) {
				s--
			}
			for e < len(line) && isMeowWordRune(line[e]) {
				e++
			}
			m.anchor = buffer.Pos{Line: m.cur.Line, Col: s}
			m.cur = buffer.Pos{Line: m.cur.Line, Col: e}
			m.selecting = true
			m.meowSelKind = "word"
		}
	case 'l':
		m.meowSelKind = ""
		m.meowSelectLine()
	case 'd':
		ranges := computeStructuralRanges(b, m.cur, nil)
		if len(ranges) > 0 {
			sp := ranges[len(ranges)-1]
			if inner && len(ranges) >= 2 {
				sp = ranges[len(ranges)-2]
			}
			m.anchor = sp.start
			m.cur = sp.end
			m.selecting = m.cur != m.anchor
			m.meowSelKind = ""
		}
	case '(', ')', '[', ']', '{', '}':
		open, close := pairDelims(thing)
		if s, e, ok := findEnclosingPair(b, m.cur, open, close); ok {
			if inner {
				s = bufNextPos(b, s)
				e = bufPrevPos(b, e)
			}
			m.anchor = s
			m.cur = e
			m.selecting = m.cur != m.anchor
			m.meowSelKind = ""
		}
	case '"', '\'', '`':
		line := b.Line(m.cur.Line)
		left, right := -1, -1
		for i := min(m.cur.Col, len(line)-1); i >= 0; i-- {
			if line[i] == thing && (i == 0 || line[i-1] != '\\') {
				left = i
				break
			}
		}
		if left >= 0 {
			for i := max(left+1, m.cur.Col); i < len(line); i++ {
				if line[i] == thing && line[i-1] != '\\' {
					right = i
					break
				}
			}
		}
		if left >= 0 && right > left {
			sCol, eCol := left, right+1
			if inner {
				sCol = left + 1
				eCol = right
			}
			m.anchor = buffer.Pos{Line: m.cur.Line, Col: sCol}
			m.cur = buffer.Pos{Line: m.cur.Line, Col: eCol}
			m.selecting = m.cur != m.anchor
			m.meowSelKind = ""
		}
	}
}

func pairDelims(r rune) (rune, rune) {
	switch r {
	case '(', ')':
		return '(', ')'
	case '[', ']':
		return '[', ']'
	default:
		return '{', '}'
	}
}

func findEnclosingPair(b *buffer.Buffer, cur buffer.Pos, open, close rune) (buffer.Pos, buffer.Pos, bool) {
	// Scan backward for unmatched open delimiter, then forward for its matching close.
	depth := 0
	var openPos buffer.Pos
	foundOpen := false
	for ln := cur.Line; ln >= 0 && !foundOpen; ln-- {
		line := b.Line(ln)
		end := len(line) - 1
		if ln == cur.Line {
			end = min(cur.Col, len(line)-1)
		}
		for c := end; c >= 0; c-- {
			r := line[c]
			if r == close && !(ln == cur.Line && c == cur.Col && r == open) {
				if !(ln == cur.Line && c == cur.Col) {
					depth++
				}
			} else if r == open {
				if depth == 0 {
					openPos = buffer.Pos{Line: ln, Col: c}
					foundOpen = true
					break
				}
				depth--
			}
		}
	}
	if !foundOpen {
		return buffer.Pos{}, buffer.Pos{}, false
	}
	depth = 0
	for ln := openPos.Line; ln < b.LineCount(); ln++ {
		line := b.Line(ln)
		start := 0
		if ln == openPos.Line {
			start = openPos.Col + 1
		}
		for c := start; c < len(line); c++ {
			r := line[c]
			if r == open {
				depth++
			} else if r == close {
				if depth == 0 {
					return openPos, buffer.Pos{Line: ln, Col: c + 1}, true
				}
				depth--
			}
		}
	}
	return buffer.Pos{}, buffer.Pos{}, false
}

func (m *Model) meowRepeatFind(dir int) {
	q := m.lastFindQuery
	if q == "" {
		if s, e, ok := m.selection(); ok && s.Line == e.Line {
			q = string(m.buf.Line(s.Line)[s.Col:e.Col])
			m.lastFindQuery = q
		}
	}
	if q == "" {
		return
	}
	m.openFind(false)
	m.find.query = []rune(q)
	m.find.qCur = len(m.find.query)
	m.refreshFind(false)
	if len(m.find.matches) > 0 {
		m.findStep(dir)
	}
	m.find = nil
}
