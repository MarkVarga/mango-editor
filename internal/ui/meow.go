package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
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
	meowHintStyle        = lipgloss.NewStyle().Background(lipgloss.Color("220")).Foreground(lipgloss.Color("234")).Bold(true)
)

// meowStepHint is one inline numeric expand indicator (1..9) shown in Meow
// NORMAL mode after w/e/b/x/f/t so the user sees exactly where pressing 1..9
// will expand the selection.
type meowStepHint struct {
	line   int
	col    int        // rune column on line where the badge renders
	digit  rune       // '1'..'9'
	target buffer.Pos // exact cursor position selected when pressing digit
}

func (m Model) meowEnabled() bool {
	return m.cfg.ModalMode == "meow"
}

func (m *Model) toggleMeowMode() {
	if m.cfg.ModalMode == "meow" {
		m.cfg.ModalMode = ""
		m.meowNormal = false
		m.meowPending = ""
		m.meowSelKind = ""
		m.meowHints = nil
		m.status = "Meow: off"
	} else {
		m.cfg.ModalMode = "meow"
		m.meowNormal = true
		m.meowPending = ""
		m.meowSelKind = ""
		m.meowHints = nil
		m.status = "Meow: on (Space=Ctrl+K · i=insert)"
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

	// NORMAL / BEACON mode: handle pending two-key sequences first (-/f/t/F/T/,/.).
	if m.meowPending != "" {
		pend := m.meowPending
		m.meowPending = ""
		m.status = ""
		if stroke == "esc" {
			return false, nil, true
		}
		if pend == "-" {
			k := stroke
			if len(text) == 1 && (stroke == text || stroke == "shift+"+string(unicode.ToLower(rune(text[0])))) {
				k = text
			}
			switch k {
			case "f":
				m.meowPending = "F"
				m.status = "find char back: …"
			case "t":
				m.meowPending = "T"
				m.status = "till char back: …"
			case "w", "e":
				m.meowApplyAllCursors(func() { m.meowBackWord(false) })
				m.refreshMeowHints()
				m.scrollToCursor()
			case "b":
				m.meowApplyAllCursors(func() { m.meowNextWord(false) })
				m.refreshMeowHints()
				m.scrollToCursor()
			}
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
				m.meowHints = nil
				found := false
				m.meowApplyAllCursors(func() {
					if m.meowFindChar(ch, false) {
						found = true
					}
				})
				if found {
					m.refreshMeowHints()
				}
			case "t":
				m.meowHints = nil
				found := false
				m.meowApplyAllCursors(func() {
					if m.meowFindChar(ch, true) {
						found = true
					}
				})
				if found {
					m.refreshMeowHints()
				}
			case "F":
				m.meowHints = nil
				found := false
				m.meowApplyAllCursors(func() {
					if m.meowFindCharBack(ch, false) {
						found = true
					}
				})
				if found {
					m.refreshMeowHints()
				}
			case "T":
				m.meowHints = nil
				found := false
				m.meowApplyAllCursors(func() {
					if m.meowFindCharBack(ch, true) {
						found = true
					}
				})
				if found {
					m.refreshMeowHints()
				}
			case ",":
				m.meowHints = nil
				m.meowApplyAllCursors(func() { m.meowSelectThing(ch, true) })
			case ".":
				m.meowHints = nil
				m.meowApplyAllCursors(func() { m.meowSelectThing(ch, false) })
			}
			m.scrollToCursor()
		}
		return false, nil, true
	}

	key := stroke
	if len(text) == 1 && (stroke == text || stroke == "shift+"+string(unicode.ToLower(rune(text[0])))) {
		key = text
	}

	// Numeric expand (1-9) jumps/extends directly to the visible numbered step
	// indicator (or expands the active selection by N units).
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
		m.meowHints = nil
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
		m.meowHints = nil
		edited := m.meowOpenLine(false)
		m.meowNormal = false
		m.meowSelKind = ""
		m.scrollToCursor()
		return edited, nil, true
	case "O":
		m.meowHints = nil
		edited := m.meowOpenLine(true)
		m.meowNormal = false
		m.meowSelKind = ""
		m.scrollToCursor()
		return edited, nil, true
	case "c":
		m.meowHints = nil
		edited := m.meowChange()
		m.meowNormal = false
		m.meowSelKind = ""
		m.scrollToCursor()
		return edited, nil, true

	// Selection-first basic movement (h/j/k/l move, H/J/K/L extend).
	case "h":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() {
			m.clearSelection()
			m.move("left")
		})
		m.scrollToCursor()
		return false, nil, true
	case "j":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() {
			m.clearSelection()
			m.move("down")
		})
		m.scrollToCursor()
		return false, nil, true
	case "k":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() {
			m.clearSelection()
			m.move("up")
		})
		m.scrollToCursor()
		return false, nil, true
	case "l":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() {
			m.clearSelection()
			m.move("right")
		})
		m.scrollToCursor()
		return false, nil, true
	case "H":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() { m.meowExtendMove("left") })
		m.scrollToCursor()
		return false, nil, true
	case "J":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() { m.meowExtendMove("down") })
		m.scrollToCursor()
		return false, nil, true
	case "K":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() { m.meowExtendMove("up") })
		m.scrollToCursor()
		return false, nil, true
	case "L":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() { m.meowExtendMove("right") })
		m.scrollToCursor()
		return false, nil, true
	case "0", "^":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() {
			m.clearSelection()
			m.move("home")
		})
		m.scrollToCursor()
		return false, nil, true
	case "$":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() {
			m.clearSelection()
			m.move("end")
		})
		m.scrollToCursor()
		return false, nil, true
	case "G":
		m.meowHints = nil
		m.clearExtraCursors()
		m.clearSelection()
		m.meowSelKind = ""
		last := b.LineCount() - 1
		m.cur = buffer.Pos{Line: last, Col: len(b.Line(last))}
		m.scrollToCursor()
		return false, nil, true

	// Selection-first word / line / find / thing motions (display 1..9 step hints).
	case "w", "e":
		m.meowApplyAllCursors(func() { m.meowNextWord(false) })
		m.refreshMeowHints()
		m.scrollToCursor()
		return false, nil, true
	case "b":
		m.meowApplyAllCursors(func() { m.meowBackWord(false) })
		m.refreshMeowHints()
		m.scrollToCursor()
		return false, nil, true
	case "x":
		m.meowApplyAllCursors(func() { m.meowSelectLine() })
		m.refreshMeowHints()
		m.scrollToCursor()
		return false, nil, true
	case "-", "f", "t", "F", "T", ",", ".":
		m.meowHints = nil
		m.meowPending = key
		switch key {
		case "-":
			m.status = "reverse (-): f / t / w / b"
		case "f":
			m.status = "find char: …"
		case "t":
			m.status = "till char: …"
		case "F":
			m.status = "find char back: …"
		case "T":
			m.status = "till char back: …"
		case ",":
			m.status = "inner thing: () [] {} \"\" '' w l d"
		case ".":
			m.status = "bounds thing: () [] {} \"\" '' w l d"
		}
		return false, nil, true
	case ";":
		m.meowApplyAllCursors(func() {
			if m.selecting && m.anchor != m.cur {
				m.anchor, m.cur = m.cur, m.anchor
			}
		})
		m.scrollToCursor()
		m.meowHints = nil
		return false, nil, true
	case "g", "esc":
		m.meowHints = nil
		m.clearExtraCursors()
		m.clearSelection()
		m.meowSelKind = ""
		if m.sig != nil {
			m.endSignature()
		}
		return false, nil, true

	// Operators (act on selection or char under cursor).
	case "d":
		m.meowHints = nil
		edited, cmd := m.meowDelete(true)
		m.meowSelKind = ""
		m.scrollToCursor()
		return edited, cmd, true
	case "D":
		m.meowHints = nil
		m.meowSelKind = ""
		if m.hasMultiCursor() {
			m.meowApplyAllCursors(func() {
				line := b.Line(m.cur.Line)
				if m.cur.Col < len(line) {
					m.anchor = m.cur
					m.cur = buffer.Pos{Line: m.cur.Line, Col: len(line)}
					m.selecting = true
				} else {
					m.clearSelection()
				}
			})
			cmd := m.copyMultiSelection()
			edited := m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
				s, e, hasSel := c.bounds()
				if !hasSel {
					return c.cur, c, false
				}
				p := b.DeleteRange(s, e)
				return e, cursorState{cur: p}, true
			})
			m.scrollToCursor()
			return edited, cmd, true
		}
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
		m.meowHints = nil
		var cmd tea.Cmd
		if m.hasMultiCursor() {
			cmd = m.copyMultiSelection()
			m.meowApplyAllCursors(func() { m.clearSelection() })
		} else {
			cmd = m.copySelection()
			m.clearSelection()
		}
		m.meowSelKind = ""
		return false, cmd, true
	case "p":
		m.meowHints = nil
		cmd := m.meowPaste()
		m.meowSelKind = ""
		m.scrollToCursor()
		return true, cmd, true
	case "u":
		m.meowHints = nil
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
		m.meowHints = nil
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
		m.meowHints = nil
		m.openFind(false)
		return false, nil, true
	case "n":
		m.meowHints = nil
		m.meowRepeatFind(1)
		return false, nil, true
	case "N":
		m.meowHints = nil
		m.meowRepeatFind(-1)
		return false, nil, true
	case "v":
		m.meowHints = nil
		return false, m.startSmartSelect(), true
	case "m":
		m.meowHints = nil
		m.selectAllOccurrences()
		m.meowSelKind = ""
		return false, nil, true
	// In NORMAL mode, never let non-operator editing keys (Ctrl+H, Backspace,
	// Delete, Enter, Tab, etc.) mutate the buffer.
	case "backspace":
		m.meowHints = nil
		m.meowSelKind = ""
		m.meowApplyAllCursors(func() {
			m.clearSelection()
			m.move("left")
		})
		m.scrollToCursor()
		return false, nil, true
	case "delete", "ctrl+backspace", "ctrl+h", "ctrl+delete", "enter", "ctrl+enter", "ctrl+j", "ctrl+shift+enter", "tab", "shift+tab":
		return false, nil, true
	}

	// Pass through navigation arrows, Ctrl/Alt shortcuts (Ctrl+D, Ctrl+], Alt+Z, etc.),
	// and swallow printable letters so stray keypresses never insert text in NORMAL mode.
	if len(text) > 0 {
		return false, nil, true
	}
	m.meowHints = nil
	return false, nil, false
}

// meowApplyAllCursors runs a single-cursor Meow motion across every active
// cursor independently, preserving each cursor's selection/sticky-column and
// keeping the primary cursor as primary while merging any overlaps.
func (m *Model) meowApplyAllCursors(fn func()) {
	if !m.hasMultiCursor() {
		fn()
		return
	}
	cs := m.allCursors()
	origSelKind := m.meowSelKind
	finalSelKind := origSelKind
	out := make([]cursorState, len(cs))
	for i, c := range cs {
		m.setPrimaryCursorState(c)
		m.meowSelKind = origSelKind
		fn()
		out[i] = m.primaryCursorState()
		if i == 0 {
			finalSelKind = m.meowSelKind
		}
	}
	m.meowSelKind = finalSelKind
	m.setAllCursors(out, 0)
}

func (m *Model) meowOpenLine(above bool) bool {
	if !m.hasMultiCursor() {
		m.clearSelection()
		if above {
			return m.insertLineAbove()
		}
		return m.insertLineBelow()
	}
	b := m.buf
	type lineTarget struct {
		ln      int
		primary bool
	}
	cs := m.allCursors()
	// Deduplicate by line, preserving primary marker.
	var targets []lineTarget
	for i, c := range cs {
		found := false
		for j := range targets {
			if targets[j].ln == c.cur.Line {
				if i == 0 {
					targets[j].primary = true
				}
				found = true
				break
			}
		}
		if !found {
			targets = append(targets, lineTarget{ln: c.cur.Line, primary: i == 0})
		}
	}
	// Sort ascending by line number so reverse iteration edits bottom-to-top.
	for i := 1; i < len(targets); i++ {
		for j := i; j > 0 && targets[j].ln < targets[j-1].ln; j-- {
			targets[j], targets[j-1] = targets[j-1], targets[j]
		}
	}
	out := make([]cursorState, len(targets))
	primaryIdx := 0
	b.Atomic(func() {
		for i := len(targets) - 1; i >= 0; i-- {
			ln := targets[i].ln
			line := b.Line(ln)
			indentStr := leadingIndent(line)
			var p buffer.Pos
			if above {
				b.InsertNewline(buffer.Pos{Line: ln, Col: 0})
				p = buffer.Pos{Line: ln, Col: 0}
				if indentStr != "" {
					p = insertRunes(b, p, []rune(indentStr))
				}
			} else {
				extra := ""
				end := trimmedEndCol(line)
				if end > 0 {
					last := line[end-1]
					if _, ok := matchingCloser(last); ok {
						extra = m.indentUnit()
					} else if last == ':' && isColonIndentExt(b.Path) {
						extra = m.indentUnit()
					}
				}
				p = b.InsertNewline(buffer.Pos{Line: ln, Col: len(line)})
				if ind := indentStr + extra; ind != "" {
					p = insertRunes(b, p, []rune(ind))
				}
			}
			out[i] = cursorState{cur: p}
			if targets[i].primary {
				primaryIdx = i
			}
			for j := i + 1; j < len(targets); j++ {
				out[j].cur.Line++
			}
		}
	})
	m.setAllCursors(out, primaryIdx)
	return true
}

func (m *Model) meowEnterInsert(appendMode bool) {
	m.meowNormal = false
	m.meowPending = ""
	m.meowSelKind = ""
	m.meowHints = nil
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
			cs := m.allCursors()
			slices.SortStableFunc(cs, func(a, b cursorState) int {
				as, _, _ := a.bounds()
				bs, _, _ := b.bounds()
				if as.Line != bs.Line {
					return cmp.Compare(as.Line, bs.Line)
				}
				return cmp.Compare(as.Col, bs.Col)
			})
			var parts []string
			for _, c := range cs {
				if s, e, ok := c.bounds(); ok {
					parts = append(parts, m.buf.TextRange(s, e))
				} else if next := bufNextPos(m.buf, c.cur); next != c.cur {
					parts = append(parts, m.buf.TextRange(c.cur, next))
				}
			}
			if len(parts) > 0 {
				cmd = m.copyText(strings.Join(parts, "\n"))
			}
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
	start := m.cur
	next := bufNextPos(m.buf, start)
	if next != start {
		if yank {
			cmd = m.copyText(m.buf.TextRange(start, next))
		}
		m.buf.Atomic(func() {
			m.cur = m.buf.DeleteRange(start, next)
		})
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

func (m *Model) meowBackWord(extend bool) {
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
	if !extend || !m.selecting {
		m.anchor = wordEnd
		m.selecting = true
	}
	m.cur = pos
	m.meowSelKind = "word-back"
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
	if !m.hasMultiCursor() {
		if idx := n - 1; idx >= 0 && idx < len(m.meowHints) {
			m.cur = m.meowHints[idx].target
			m.selecting = m.cur != m.anchor
			m.refreshMeowHints()
			return
		}
	}
	kind := m.meowSelKind
	m.meowApplyAllCursors(func() {
		if !m.selecting {
			return
		}
		switch kind {
		case "line":
			for i := 0; i < n; i++ {
				m.meowSelectLine()
			}
		case "word":
			for i := 0; i < n; i++ {
				m.meowNextWord(true)
			}
		case "word-back":
			for i := 0; i < n; i++ {
				m.meowBackWord(true)
			}
		case "find":
			m.meowExpandFind(n)
		case "find-back":
			m.meowExpandFindBack(n)
		default:
			for i := 0; i < n; i++ {
				m.move("right")
			}
		}
	})
	m.refreshMeowHints()
}

func (m *Model) meowExpandFind(n int) {
	b := m.buf
	maxLine := min(b.LineCount()-1, max(m.top, m.cur.Line)+max(20, m.editorHeight()+5))
	pos := m.cur
	found := 0
	for ln := pos.Line; ln <= maxLine && found < n; ln++ {
		line := b.Line(ln)
		searchFrom := 0
		if ln == pos.Line {
			searchFrom = pos.Col
			if m.meowFindTill {
				searchFrom = pos.Col + 1
			}
		}
		for i := searchFrom; i < len(line) && found < n; i++ {
			if line[i] == m.meowFindRune {
				endCol := i + 1
				if m.meowFindTill {
					endCol = i
				}
				pos = buffer.Pos{Line: ln, Col: endCol}
				found++
			}
		}
	}
	if found > 0 {
		m.cur = pos
		m.selecting = m.cur != m.anchor
	}
}

func (m *Model) meowExpandFindBack(n int) {
	b := m.buf
	minLine := max(0, min(m.top, m.cur.Line)-5)
	pos := m.cur
	found := 0
	for ln := pos.Line; ln >= minLine && found < n; ln-- {
		line := b.Line(ln)
		searchEnd := len(line) - 1
		if ln == pos.Line {
			searchEnd = min(pos.Col-1, len(line)-1)
			if m.meowFindTill {
				searchEnd = min(pos.Col-2, len(line)-1)
			}
		}
		for i := searchEnd; i >= 0 && found < n; i-- {
			if line[i] == m.meowFindRune {
				targetCol := i
				if m.meowFindTill {
					targetCol = i + 1
				}
				pos = buffer.Pos{Line: ln, Col: targetCol}
				found++
			}
		}
	}
	if found > 0 {
		m.cur = pos
		m.selecting = m.cur != m.anchor
	}
}

func (m *Model) meowFindChar(target rune, till bool) bool {
	b := m.buf
	maxLine := min(b.LineCount()-1, max(m.top, m.cur.Line)+max(20, m.editorHeight()+5))
	for ln := m.cur.Line; ln <= maxLine; ln++ {
		line := b.Line(ln)
		start := 0
		if ln == m.cur.Line {
			start = m.cur.Col + 1
		}
		for i := start; i < len(line); i++ {
			if line[i] == target {
				m.anchor = m.cur
				endCol := i + 1
				if till {
					endCol = i
				}
				m.cur = buffer.Pos{Line: ln, Col: endCol}
				m.selecting = m.cur != m.anchor
				m.meowSelKind = "find"
				m.meowFindRune = target
				m.meowFindTill = till
				return true
			}
		}
	}
	return false
}

func (m *Model) meowFindCharBack(target rune, till bool) bool {
	b := m.buf
	minLine := max(0, min(m.top, m.cur.Line)-5)
	for ln := m.cur.Line; ln >= minLine; ln-- {
		line := b.Line(ln)
		end := len(line) - 1
		if ln == m.cur.Line {
			end = min(m.cur.Col-1, len(line)-1)
		}
		for i := end; i >= 0; i-- {
			if line[i] == target {
				m.anchor = m.cur
				targetCol := i
				if till {
					targetCol = i + 1
				}
				m.cur = buffer.Pos{Line: ln, Col: targetCol}
				m.selecting = m.cur != m.anchor
				m.meowSelKind = "find-back"
				m.meowFindRune = target
				m.meowFindTill = till
				return true
			}
		}
	}
	return false
}

// refreshMeowHints computes up to 9 inline numeric step indicators (1..9)
// matching the active Meow selection motion (word, word-back, line, or find).
func (m *Model) refreshMeowHints() {
	m.meowHints = nil
	if !m.meowEnabled() || !m.meowNormal || m.buf == nil {
		return
	}
	b := m.buf
	switch m.meowSelKind {
	case "word":
		pos := m.cur
		maxLine := min(b.LineCount()-1, m.top+max(20, m.editorHeight()+5))
		for step := 0; step < 9; step++ {
			line := b.Line(pos.Line)
			found := false
			for {
				if pos.Col < len(line) && isMeowWordRune(line[pos.Col]) {
					found = true
					break
				}
				if pos.Col < len(line) {
					pos.Col++
				} else if pos.Line < maxLine {
					pos.Line++
					pos.Col = 0
					line = b.Line(pos.Line)
				} else {
					break
				}
			}
			if !found {
				break
			}
			for pos.Col < len(line) && isMeowWordRune(line[pos.Col]) {
				pos.Col++
			}
			m.meowHints = append(m.meowHints, meowStepHint{
				line:   pos.Line,
				col:    pos.Col,
				digit:  rune('1' + step),
				target: pos,
			})
		}
	case "word-back":
		pos := m.cur
		minLine := max(0, m.top-5)
		for step := 0; step < 9; step++ {
			found := false
			for {
				if pos.Col > 0 {
					pos.Col--
				} else if pos.Line > minLine {
					pos.Line--
					pos.Col = len(b.Line(pos.Line))
					continue
				} else {
					break
				}
				if isMeowWordRune(b.Line(pos.Line)[pos.Col]) {
					found = true
					break
				}
			}
			if !found {
				break
			}
			line := b.Line(pos.Line)
			for pos.Col > 0 && isMeowWordRune(line[pos.Col-1]) {
				pos.Col--
			}
			m.meowHints = append(m.meowHints, meowStepHint{
				line:   pos.Line,
				col:    pos.Col,
				digit:  rune('1' + step),
				target: pos,
			})
		}
	case "line":
		_, e := orderPos(m.anchor, m.cur)
		baseLine := e.Line
		if e.Col > 0 {
			baseLine++
		}
		for step := 0; step < 9; step++ {
			ln := baseLine + step
			if ln >= b.LineCount() {
				break
			}
			target := buffer.Pos{Line: ln, Col: len(b.Line(ln))}
			if ln+1 < b.LineCount() {
				target = buffer.Pos{Line: ln + 1, Col: 0}
			}
			m.meowHints = append(m.meowHints, meowStepHint{
				line:   ln,
				col:    len(b.Line(ln)),
				digit:  rune('1' + step),
				target: target,
			})
		}
	case "find":
		maxLine := min(b.LineCount()-1, m.top+max(20, m.editorHeight()+5))
		step := 0
		for ln := m.cur.Line; ln <= maxLine && step < 9; ln++ {
			line := b.Line(ln)
			searchFrom := 0
			if ln == m.cur.Line {
				searchFrom = m.cur.Col
				if m.meowFindTill {
					searchFrom = m.cur.Col + 1
				}
			}
			for i := searchFrom; i < len(line) && step < 9; i++ {
				if line[i] == m.meowFindRune {
					endCol := i + 1
					if m.meowFindTill {
						endCol = i
					}
					m.meowHints = append(m.meowHints, meowStepHint{
						line:   ln,
						col:    i + 1,
						digit:  rune('1' + step),
						target: buffer.Pos{Line: ln, Col: endCol},
					})
					step++
				}
			}
		}
	case "find-back":
		minLine := max(0, m.top-5)
		step := 0
		for ln := m.cur.Line; ln >= minLine && step < 9; ln-- {
			line := b.Line(ln)
			searchEnd := len(line) - 1
			if ln == m.cur.Line {
				searchEnd = min(m.cur.Col-1, len(line)-1)
				if m.meowFindTill {
					searchEnd = min(m.cur.Col-2, len(line)-1)
				}
			}
			for i := searchEnd; i >= 0 && step < 9; i-- {
				if line[i] == m.meowFindRune {
					targetCol := i
					if m.meowFindTill {
						targetCol = i + 1
					}
					m.meowHints = append(m.meowHints, meowStepHint{
						line:   ln,
						col:    i,
						digit:  rune('1' + step),
						target: buffer.Pos{Line: ln, Col: targetCol},
					})
					step++
				}
			}
		}
	}
}

// applyMeowHintCells splices virtual numeric step badges (1..9) into line ln's
// cells without shifting real buffer positions.
func (m Model) applyMeowHintCells(cells []cell, line []rune, ln int) []cell {
	if !m.meowEnabled() || !m.meowNormal || len(m.meowHints) == 0 {
		return cells
	}
	type ins struct {
		realVis int
		digit   rune
	}
	var inserts []ins
	for _, h := range m.meowHints {
		if h.line == ln {
			inserts = append(inserts, ins{realVis: visualCol(line, h.col), digit: h.digit})
		}
	}
	if len(inserts) == 0 {
		return cells
	}
	// Sort ascending by real visual column (word-back hints arrive in descending order).
	for i := 1; i < len(inserts); i++ {
		for j := i; j > 0 && inserts[j].realVis < inserts[j-1].realVis; j-- {
			inserts[j], inserts[j-1] = inserts[j-1], inserts[j]
		}
	}
	out := make([]cell, 0, len(cells)+len(inserts))
	realSeen := 0
	insIdx := 0
	for _, c := range cells {
		for insIdx < len(inserts) && inserts[insIdx].realVis <= realSeen {
			out = append(out, cell{r: inserts[insIdx].digit, span: -1, virtual: true, meowHint: true})
			insIdx++
		}
		out = append(out, c)
		if !c.virtual {
			realSeen++
		}
	}
	for insIdx < len(inserts) {
		out = append(out, cell{r: inserts[insIdx].digit, span: -1, virtual: true, meowHint: true})
		insIdx++
	}
	return out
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
		var qs []int
		for i, r := range line {
			if r == thing && (i == 0 || line[i-1] != '\\') {
				qs = append(qs, i)
			}
		}
		left, right := -1, -1
		for i := 0; i+1 < len(qs); i += 2 {
			if m.cur.Col >= qs[i] && m.cur.Col <= qs[i+1] {
				left, right = qs[i], qs[i+1]
				break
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
