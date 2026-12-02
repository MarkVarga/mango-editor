package ui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"vsgo/internal/buffer"
)

// Keys are matched on their keystroke name ("ctrl+s", "shift+tab", "pgdown"),
// which Bubble Tea v2 builds from the key code plus modifiers. Anything not
// bound below that carries Text is typed.
func (m Model) handleKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	stroke := k.Keystroke()
	if stroke != "ctrl+q" {
		m.quitArmed = false
	}
	switch stroke {
	case "ctrl+q":
		if m.buf != nil && m.buf.Dirty && !m.quitArmed {
			m.quitArmed = true
			m.status = "unsaved changes: Ctrl+Q again to quit, Ctrl+S to save"
			return m, nil
		}
		return m, m.quitCmd()
	case "ctrl+s":
		m.save()
		return m, nil
	case "ctrl+b":
		if m.focus == focusTree {
			m.focus = focusEditor
		} else {
			m.focus = focusTree
		}
		return m, nil
	}
	if m.focus == focusTree {
		m.treeKey(stroke)
		return m, nil
	}
	return m, m.editorKey(stroke, k.Text)
}

func (m *Model) treeKey(stroke string) {
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		return
	}
	m.treeSel = min(m.treeSel, len(nodes)-1)
	n := nodes[m.treeSel]
	switch stroke {
	case "up":
		m.treeSel = max(0, m.treeSel-1)
	case "down":
		m.treeSel = min(len(nodes)-1, m.treeSel+1)
	case "pgup":
		m.treeSel = max(0, m.treeSel-m.bodyHeight())
	case "pgdown":
		m.treeSel = min(len(nodes)-1, m.treeSel+m.bodyHeight())
	case "enter", "right":
		if !n.IsDir {
			m.OpenFile(n.Path)
		} else if !n.Expanded || stroke == "enter" {
			if err := m.tree.Toggle(n); err != nil {
				m.status = err.Error()
			}
		}
	case "left":
		if n.IsDir && n.Expanded {
			m.tree.Toggle(n)
			break
		}
		for i := m.treeSel - 1; i >= 0; i-- { // jump to parent
			if nodes[i].Depth < n.Depth {
				m.treeSel = i
				break
			}
		}
	}
	m.scrollTree()
}

func (m *Model) editorKey(stroke, text string) tea.Cmd {
	if m.buf == nil {
		return nil
	}
	b := m.buf
	edited := false
	before := m.cur
	switch stroke {
	case "ctrl+z":
		if p, ok := b.Undo(); ok {
			m.cur, edited = b.Clamp(p), true
		}
	case "ctrl+y", "ctrl+shift+z":
		if p, ok := b.Redo(); ok {
			m.cur, edited = b.Clamp(p), true
		}
	case "up":
		m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line - 1, Col: m.cur.Col})
	case "down":
		m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line + 1, Col: m.cur.Col})
	case "left":
		if m.cur.Col > 0 {
			m.cur.Col--
		} else if m.cur.Line > 0 {
			m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line - 1, Col: 1 << 30})
		}
	case "right":
		if m.cur.Col < len(b.Line(m.cur.Line)) {
			m.cur.Col++
		} else if m.cur.Line+1 < b.LineCount() {
			m.cur = buffer.Pos{Line: m.cur.Line + 1}
		}
	case "ctrl+left":
		m.cur = b.WordLeft(m.cur)
	case "ctrl+right":
		m.cur = b.WordRight(m.cur)
	case "home":
		m.cur.Col = 0
	case "end":
		m.cur.Col = len(b.Line(m.cur.Line))
	case "pgup":
		m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line - m.bodyHeight(), Col: m.cur.Col})
	case "pgdown":
		m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line + m.bodyHeight(), Col: m.cur.Col})
	case "enter":
		m.cur, edited = b.InsertNewline(m.cur), true
	case "backspace":
		m.cur, edited = b.Backspace(m.cur), true
	case "ctrl+backspace", "ctrl+h": // many Unix terminals send Ctrl+H for Ctrl+Backspace
		b.Atomic(func() { edited = m.deleteWordLeft() })
	case "delete":
		b.DeleteForward(m.cur)
		edited = true
	case "ctrl+delete":
		b.Atomic(func() { edited = m.deleteWordRight() })
	case "tab":
		m.cur, edited = b.Insert(m.cur, '\t'), true
	default:
		// Printable keys carry Text (AltGr symbols included); bare modifiers,
		// Alt+letter and other shortcuts don't.
		edited = m.insertText(text)
	}
	if !edited && m.cur != before {
		b.BreakUndoGroup() // typing after a cursor move is a new undo step
	}
	m.scrollToCursor()
	if edited {
		return scheduleHighlight(m.buf.Version)
	}
	return nil
}

// deleteWordLeft deletes from the cursor back to the previous word start
// (the Ctrl+Left position), joining lines at column 0.
func (m *Model) deleteWordLeft() bool {
	target := m.buf.WordLeft(m.cur)
	edited := false
	for m.cur != target {
		m.cur, edited = m.buf.Backspace(m.cur), true
	}
	return edited
}

// deleteWordRight deletes from the cursor to the Ctrl+Right position. At the
// end of a line that position is the next line's start, so the lines join.
func (m *Model) deleteWordRight() bool {
	target := m.buf.WordRight(m.cur)
	n := target.Col - m.cur.Col
	if target.Line != m.cur.Line {
		n = 1 // the line break
	}
	for i := 0; i < n; i++ {
		m.buf.DeleteForward(m.cur)
	}
	return n > 0
}

// insertText inserts typed or pasted text. Line breaks in any style become
// one newline; other control characters (NUL, ESC...) are dropped.
func (m *Model) insertText(s string) bool {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	edited := false
	for _, r := range s {
		switch {
		case r == '\n':
			m.cur, edited = m.buf.InsertNewline(m.cur), true
		case r == '\t' || !unicode.IsControl(r):
			m.cur, edited = m.buf.Insert(m.cur, r), true
		}
	}
	return edited
}

// quitCmd stops the language servers, then quits. The client list is taken
// here, in Update; the returned command only works on that copy.
func (m Model) quitCmd() tea.Cmd {
	lm := m.lsp
	clients := lm.close()
	return func() tea.Msg {
		lm.stop(clients)
		return tea.QuitMsg{}
	}
}
