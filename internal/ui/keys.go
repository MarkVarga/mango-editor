package ui

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"vsgo/internal/buffer"
	"vsgo/internal/lsp"
)

// Keys are matched on their keystroke name ("ctrl+s", "shift+tab", "pgdown"),
// which Bubble Tea v2 builds from the key code plus modifiers. Anything not
// bound below that carries Text is typed.
func (m Model) handleKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	next, cmd := m.handleKeyPress(k)
	nm := next.(Model)
	nm.dropStaleRequests()
	return nm, cmd
}

func (m Model) handleKeyPress(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	stroke := k.Keystroke()
	if stroke != "ctrl+q" {
		m.quitArmed = false
	}
	if m.quick != nil { // Quick Open is modal: it takes every key
		m.handleQuickOpenKey(stroke, k.Text)
		return m, nil
	}
	if m.find != nil { // the find/replace bar is modal: it takes every key
		if m.handleFindKey(stroke, k.Text) && m.buf != nil {
			return m, scheduleHighlight(m.buf, m.buf.Version)
		}
		return m, nil
	}
	if m.rename != nil { // the rename input box is modal: it takes every key
		submit, cancel := m.rename.key(stroke, k.Text)
		if cancel {
			m.rename = nil
			m.status = ""
			return m, nil
		}
		if submit {
			return m, m.submitRename()
		}
		return m, nil
	}
	if m.actions != nil { // the code actions menu is modal: it takes every key
		chosen, closed := m.actions.key(stroke)
		if closed {
			m.actions = nil
		}
		if chosen != nil {
			return m, m.runCodeAction(*chosen)
		}
		return m, nil
	}
	if m.pick != nil { // the pick list is modal: it takes every key
		chosen, closed := m.pick.key(stroke)
		if closed {
			m.pick = nil
		}
		if chosen != nil {
			m.jumpToLocation(chosen.loc)
		}
		return m, nil
	}
	if m.hover != nil && m.hover.focused && !isGlobalKey(stroke) { // modal, like the pick list
		m.focusedHoverKey(stroke)
		return m, nil
	}
	if m.hover != nil && !m.chordArmed { // unfocused: Ctrl+K keeps it, Esc closes only, any other key closes and then acts
		switch stroke {
		case "ctrl+k":
		case "esc":
			m.hover = nil
			return m, nil
		default:
			m.hover = nil
		}
	}
	if !m.chordArmed && m.focus == focusEditor {
		if handled, cmd := m.completionKey(stroke, k.Text); handled {
			return m, cmd
		}
	}
	if m.chordArmed {
		if cmd, handled := m.chordKey(stroke); handled {
			return m, cmd
		}
	}
	if m.closeArmed { // answer to the close prompt; any other key cancels it and is handled normally
		m.closeArmed = false
		m.status = ""
		switch stroke {
		case "ctrl+s":
			m.save()
			if !m.buf.Dirty {
				return m, m.closeTab(m.active)
			}
			return m, nil
		case "ctrl+w":
			return m, m.closeTab(m.active)
		case "esc":
			return m, nil
		}
	}
	switch stroke { // the global keys here must match globalKeys (hover.go); add to both
	case "ctrl+q":
		if n := m.dirtyCount(); n > 0 && !m.quitArmed {
			m.quitArmed = true
			m.status = fmt.Sprintf("%d unsaved files: Ctrl+Q again to quit, Ctrl+S to save", n)
			return m, nil
		}
		return m, m.quitCmd()
	case "alt+left", "alt+b": // alt+b: macOS Terminal.app sends ESC b for Option+Left
		m.goBack()
		return m, nil
	case "alt+right", "alt+f":
		m.goForward()
		return m, nil
	case "ctrl+pgdown", "ctrl+tab":
		m.nextTab(1)
		return m, nil
	case "ctrl+pgup", "ctrl+shift+tab":
		m.nextTab(-1)
		return m, nil
	case "ctrl+w":
		if m.buf == nil {
			return m, nil
		}
		if m.buf.Dirty {
			m.closeArmed = true
			m.status = closePrompt
			return m, nil
		}
		return m, m.closeTab(m.active)
	case "ctrl+s":
		m.save()
		return m, nil
	case "ctrl+r", "esc": // answers to the install prompt (keys that work in every terminal)
		if spec, ok := m.pendingInstall(); ok {
			if stroke == "esc" {
				m.lsp.state[spec.Name] = "not installed: " + spec.InstallHint
				return m, nil
			}
			if exe, err := m.lsp.find(spec); err == nil { // installed meanwhile (another window)
				m.lsp.state[spec.Name] = "starting"
				return m, m.lsp.startServer(spec, exe)
			}
			return m, m.lsp.installServer(spec)
		}
		if stroke == "ctrl+r" {
			return m, nil
		}
	case "ctrl+k": // chord start; only in the editor
		if m.focus == focusEditor && m.buf != nil {
			m.chordArmed = true
			m.status = chordWaiting
		}
		return m, nil
	case "ctrl+b":
		if m.focus == focusTree {
			m.focus = focusEditor
		} else {
			m.focus = focusTree
		}
		return m, nil
	case "ctrl+p":
		return m, m.openQuickOpen()
	case "ctrl+g": // Go to Line in active file
		m.openGoToLine()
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
	if stroke == "f12" {
		return m.gotoDefinition()
	}
	if stroke == "shift+f12" { // find references
		return m.findReferences()
	}
	if stroke == "f2" { // rename symbol
		return m.startRename()
	}
	if stroke == "ctrl+." { // code actions / quick fixes
		return m.requestCodeActions()
	}
	if stroke == "ctrl+f" { // in-file find
		m.openFind(false)
		return nil
	}
	if stroke == "alt+h" { // in-file find & replace
		m.openFind(true)
		return nil
	}
	if m.snip != nil && m.snip.tab == m.tab {
		switch stroke {
		case "tab":
			if m.snippetNext() {
				return nil
			}
		case "shift+tab":
			if m.snippetPrev() {
				return nil
			}
		case "esc":
			m.snip = nil
			m.clearSelection()
			return nil
		}
	}
	b := m.buf
	oldLines, oldEndLen := 0, 0
	if m.snip != nil && m.snip.tab == m.tab {
		oldLines = b.LineCount()
		oldEndLen = len(b.Line(m.snip.stops[m.snip.cur].end.Line))
	}
	if base, ok := shiftMovement(stroke); ok { // Shift+movement extends the selection
		if !m.selecting {
			m.anchor, m.selecting = m.cur, true
		}
		m.move(base)
		b.BreakUndoGroup()
		m.scrollToCursor()
		return nil
	}
	start, end, hasSel := m.selection()
	// replace runs edit as one undo step that first removes the selection.
	replace := func(edit func() bool) bool {
		if !hasSel {
			return edit()
		}
		done := false
		b.Atomic(func() {
			m.deleteSelection()
			edit()
			done = true
		})
		return done
	}
	edited := false
	var cmd tea.Cmd
	before := m.cur
	typed := "" // the one character typed, for completion
	switch stroke {
	case "ctrl+space", "ctrl+@": // NUL; terminals differ in the name they report
		cmd = m.requestCompletion(true, lsp.CompletionTrigger{Kind: lsp.TriggerInvoked})
	case "ctrl+shift+space":
		cmd = m.requestSignatureHelp(true, lsp.SignatureHelpContext{TriggerKind: lsp.SigTriggerInvoked, IsRetrigger: m.sig != nil})
	case "alt+up":
		m.cycleSignature(-1)
	case "alt+down":
		m.cycleSignature(1)
	case "ctrl+a":
		last := b.LineCount() - 1
		m.anchor, m.selecting = buffer.Pos{}, true
		m.cur = buffer.Pos{Line: last, Col: len(b.Line(last))}
	case "esc":
		if m.sig != nil {
			m.endSignature()
		}
		m.clearSelection()
	case "ctrl+c":
		cmd = m.copySelection()
	case "ctrl+x":
		if hasSel {
			cmd = m.copySelection()
			b.Atomic(func() { edited = m.deleteSelection() })
		}
	case "ctrl+v":
		s, err := m.clip.Read()
		if err != nil { // e.g. Linux without xclip/xsel/wl-clipboard
			m.status = "clipboard: " + err.Error() + " (asking the terminal instead)"
			m.awaitingPaste = true
			cmd = tea.ReadClipboard // OSC 52; the answer arrives as tea.ClipboardMsg
			break
		}
		edited = replace(func() bool { return m.insertText(s) })
	case "ctrl+z":
		m.clearSelection()
		if p, ok := b.Undo(); ok {
			m.cur, edited = b.Clamp(p), true
		}
	case "ctrl+y", "ctrl+shift+z":
		m.clearSelection()
		if p, ok := b.Redo(); ok {
			m.cur, edited = b.Clamp(p), true
		}
	case "left", "right":
		if hasSel { // collapse to the selection's edge, like VS Code
			m.clearSelection()
			m.cur = start
			if stroke == "right" {
				m.cur = end
			}
			break
		}
		m.move(stroke)
	case "up", "down", "home", "end", "pgup", "pgdown", "ctrl+left", "ctrl+right":
		m.clearSelection()
		m.move(stroke)
	case "enter":
		edited = replace(func() bool { m.cur = b.InsertNewline(m.cur); return true })
	case "tab":
		edited = replace(func() bool { m.cur = b.Insert(m.cur, '\t'); return true })
	case "backspace", "delete", "ctrl+backspace", "ctrl+h", "ctrl+delete":
		if hasSel {
			b.Atomic(func() { edited = m.deleteSelection() })
			break
		}
		switch stroke {
		case "backspace":
			m.cur, edited = b.Backspace(m.cur), true
		case "delete":
			b.DeleteForward(m.cur)
			edited = true
		case "ctrl+backspace", "ctrl+h": // many Unix terminals send Ctrl+H for Ctrl+Backspace
			b.Atomic(func() { edited = m.deleteWordLeft() })
		case "ctrl+delete":
			b.Atomic(func() { edited = m.deleteWordRight() })
		}
	default:
		// Printable keys carry Text (AltGr symbols included); bare modifiers,
		// Alt+letter and other shortcuts don't, and leave a selection alone.
		if insertable(text) {
			edited = replace(func() bool { return m.insertText(text) })
			if edited && utf8.RuneCountInString(text) == 1 {
				typed = text
			}
		}
	}
	if !edited && m.cur != before {
		b.BreakUndoGroup() // typing after a cursor move is a new undo step
	}
	m.snippetAdjust(oldLines, oldEndLen, edited)
	m.scrollToCursor()
	cmd = tea.Batch(cmd, m.completionAfterKey(typed, stroke == "backspace", hasSel, edited))
	cmd = tea.Batch(cmd, m.signatureAfterKey(typed, edited))
	if edited {
		return tea.Batch(cmd, scheduleHighlight(m.buf, m.buf.Version))
	}
	return cmd
}

// move applies a cursor movement key.
func (m *Model) move(stroke string) {
	b := m.buf
	switch stroke {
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
		m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line - m.editorHeight(), Col: m.cur.Col})
	case "pgdown":
		m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line + m.editorHeight(), Col: m.cur.Col})
	}
}

// insertable reports whether insertText would insert anything from s.
func insertable(s string) bool {
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' || !unicode.IsControl(r) {
			return true
		}
	}
	return false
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
