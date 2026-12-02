package ui

import (
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"vsgo/internal/buffer"
)

func (m Model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.Type != tea.KeyCtrlQ {
		m.quitArmed = false
	}
	switch k.Type {
	case tea.KeyCtrlQ:
		if m.buf != nil && m.buf.Dirty && !m.quitArmed {
			m.quitArmed = true
			m.status = "unsaved changes: Ctrl+Q again to quit, Ctrl+S to save"
			return m, nil
		}
		return m, m.quitCmd()
	case tea.KeyCtrlS:
		m.save()
		return m, nil
	case tea.KeyCtrlB:
		if m.focus == focusTree {
			m.focus = focusEditor
		} else {
			m.focus = focusTree
		}
		return m, nil
	}
	if m.focus == focusTree {
		m.treeKey(k)
		return m, nil
	}
	return m, m.editorKey(k)
}

func (m *Model) treeKey(k tea.KeyMsg) {
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		return
	}
	m.treeSel = min(m.treeSel, len(nodes)-1)
	n := nodes[m.treeSel]
	switch k.Type {
	case tea.KeyUp:
		m.treeSel = max(0, m.treeSel-1)
	case tea.KeyDown:
		m.treeSel = min(len(nodes)-1, m.treeSel+1)
	case tea.KeyPgUp:
		m.treeSel = max(0, m.treeSel-m.bodyHeight())
	case tea.KeyPgDown:
		m.treeSel = min(len(nodes)-1, m.treeSel+m.bodyHeight())
	case tea.KeyEnter, tea.KeyRight:
		if !n.IsDir {
			m.OpenFile(n.Path)
		} else if !n.Expanded || k.Type == tea.KeyEnter {
			if err := m.tree.Toggle(n); err != nil {
				m.status = err.Error()
			}
		}
	case tea.KeyLeft:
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

func (m *Model) editorKey(k tea.KeyMsg) tea.Cmd {
	if m.buf == nil {
		return nil
	}
	b := m.buf
	edited := false
	switch k.Type {
	case tea.KeyUp:
		m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line - 1, Col: m.cur.Col})
	case tea.KeyDown:
		m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line + 1, Col: m.cur.Col})
	case tea.KeyLeft:
		if m.cur.Col > 0 {
			m.cur.Col--
		} else if m.cur.Line > 0 {
			m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line - 1, Col: 1 << 30})
		}
	case tea.KeyRight:
		if m.cur.Col < len(b.Line(m.cur.Line)) {
			m.cur.Col++
		} else if m.cur.Line+1 < b.LineCount() {
			m.cur = buffer.Pos{Line: m.cur.Line + 1}
		}
	case tea.KeyCtrlLeft:
		m.cur = b.WordLeft(m.cur)
	case tea.KeyCtrlRight:
		m.cur = b.WordRight(m.cur)
	case tea.KeyHome:
		m.cur.Col = 0
	case tea.KeyEnd:
		m.cur.Col = len(b.Line(m.cur.Line))
	case tea.KeyPgUp:
		m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line - m.bodyHeight(), Col: m.cur.Col})
	case tea.KeyPgDown:
		m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line + m.bodyHeight(), Col: m.cur.Col})
	case tea.KeyEnter:
		m.cur, edited = b.InsertNewline(m.cur), true
	case tea.KeyBackspace:
		m.cur, edited = b.Backspace(m.cur), true
	case tea.KeyDelete:
		b.DeleteForward(m.cur)
		edited = true
	case tea.KeyTab:
		m.cur, edited = b.Insert(m.cur, '\t'), true
	case tea.KeySpace:
		m.cur, edited = b.Insert(m.cur, ' '), true
	case tea.KeyRunes:
		if k.Alt && asciiAlnum(k.Runes) {
			return nil // Alt+letter is a shortcut, not text. AltGr symbols ({, @, ő...) also arrive with Alt set on Windows.
		}
		for _, r := range k.Runes { // pasted text arrives as one KeyRunes
			switch {
			case r == '\n':
				m.cur, edited = b.InsertNewline(m.cur), true
			case r == '\t' || !unicode.IsControl(r):
				m.cur, edited = b.Insert(m.cur, r), true
			default:
				// \r, and the NUL that Windows sends while a bare Ctrl, Alt or
				// CapsLock is held down: not text.
			}
		}
	}
	m.scrollToCursor()
	if edited {
		return scheduleHighlight(m.buf.Version)
	}
	return nil
}

// quitCmd stops the language servers, then quits.
func (m Model) quitCmd() tea.Cmd {
	lm := m.lsp
	return func() tea.Msg {
		lm.shutdownAll()
		return tea.QuitMsg{}
	}
}

func asciiAlnum(rs []rune) bool {
	for _, r := range rs {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return len(rs) > 0
}
