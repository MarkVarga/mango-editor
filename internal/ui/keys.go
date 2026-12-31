package ui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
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
	// Stage 2 quit confirmation (Active Agents Running) works across all workspaces.
	if m.agentView != nil && m.agentView.confirm != nil && m.agentView.confirm.kind == "quit" {
		return m, m.handleAgentConfirmKey(stroke)
	}
	// Stage 1 quit confirmation (Unsaved Changes) works across all workspaces.
	if m.quitArmed {
		switch stroke {
		case "esc":
			m.quitArmed = false
			m.status = ""
			return m, nil
		case "ctrl+q":
			return m, m.requestQuit()
		case "ctrl+s":
			m.quitArmed = false
			m.status = ""
			return m, m.saveCmd()
		default:
			m.quitArmed = false
			m.status = ""
		}
	}
	if m.notesModal != nil { // Post-update "What's New" release notes modal
		m.handleReleaseNotesKey(stroke, k.Text)
		return m, nil
	}
	if m.updateModal != nil { // Startup / manual update prompt modal
		return m, m.handleUpdateModalKey(stroke, k.Text)
	}
	if m.helpOpen { // full shortcuts modal: focused & scrollable; Esc/q closes
		m.handleHelpKey(stroke, k.Text)
		return m, nil
	}
	if m.treeHelp { // file tree shortcuts popup: any key closes it
		m.treeHelp = false
		return m, nil
	}
	if m.themePick != nil { // Theme selector modal: works on Welcome Screen and in editor
		m.handleThemePickerKey(stroke)
		return m, nil
	}
	if m.welcome != nil { // Welcome Screen takes all keys until a workspace is opened
		return m, m.handleWelcomeKey(stroke, k.Text)
	}
	if m.workspace == wsAgents {
		return m, m.handleAgentKey(k)
	}
	if m.workspace == wsGit {
		gitModalOpen := m.gitView != nil && (m.gitView.commit != nil || m.gitView.branch != nil || m.gitView.stash != nil || m.gitView.viewer != nil || m.gitView.discard != nil)
		if !gitModalOpen {
			switch stroke {
			case "alt+1":
				return m, m.switchWorkspace(wsEditor)
			case "alt+2":
				return m, m.switchWorkspace(wsGit)
			case "alt+3":
				return m, m.switchWorkspace(wsAgents)
			case "ctrl+q":
				return m, m.requestQuit()
			}
		}
		return m, m.handleGitKey(stroke, k.Text)
	}
	if m.treeOp != nil { // File tree create/rename/delete modal: takes every key
		return m, m.handleTreeOpKey(stroke, k.Text)
	}
	if m.tabPick != nil { // Open tabs switcher modal: takes every key
		m.handleTabPickerKey(stroke, k.Text)
		return m, nil
	}
	if m.lspCfg != nil { // Configure / install LSP modal: takes every key
		return m, m.handleLSPConfigKey(stroke, k.Text)
	}
	if m.fmtPick != nil { // Select formatter modal: takes every key
		return m, m.handleFormatPickerKey(stroke, k.Text)
	}
	if m.lintPick != nil { // Select linter modal: takes every key
		return m, m.handleLinterPickerKey(stroke, k.Text)
	}
	if m.hunkPop != nil && !m.chordArmed && !isGlobalKey(stroke) && stroke != "ctrl+k" {
		return m, m.handleHunkPopupKey(stroke, k.Text)
	}
	if m.projectPick != nil { // Project switcher modal: takes every key
		return m, m.handleProjectPickerKey(stroke, k.Text)
	}
	if m.cmdPal != nil { // Command Palette modal: takes every key
		return m, m.handleCommandPaletteKey(stroke, k.Text)
	}
	if m.mentorPick != nil { // Mentor Marks / Guides picker modal: takes every key
		return m, m.handleMentorPickerKey(stroke, k.Text)
	}
	if m.mentorPop != nil && m.mentorPop.focused && !m.mentorPopupYielded() && !m.chordArmed && !isGlobalKey(stroke) && stroke != "ctrl+k" {
		return m, m.handleMentorPopupKey(k)
	}
	if m.symPick != nil { // Symbol picker modal: takes every key
		return m, m.handleSymbolPickerKey(stroke, k.Text)
	}
	if m.jump != nil { // Jump Mode (Ctrl+K j): takes every key
		m.handleJumpKey(stroke, k.Text)
		return m, nil
	}
	if m.diagList != nil { // Project diagnostics palette is modal: takes every key
		m.handleDiagPaletteKey(stroke)
		return m, nil
	}
	if m.search != nil { // Project Search is modal: it takes every key
		return m, m.handleProjectSearchKey(stroke, k.Text)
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
	if m.lspPopOpen && !m.chordArmed && !isGlobalKey(stroke) && stroke != "ctrl+k" {
		return m, m.handleLSPStatusKey(stroke, k.Text)
	}
	if m.hover != nil && m.hover.focused && !m.chordArmed && !isGlobalKey(stroke) && stroke != "ctrl+k" { // modal, like the pick list
		return m, m.focusedHoverKey(stroke, k.Text)
	}
	if m.hover != nil && !m.chordArmed { // unfocused: Ctrl+K (or Meow Space) keeps it, Enter focuses, e expands/collapses, Esc closes only, any other key closes and then acts
		switch {
		case stroke == "ctrl+k":
		case m.meowEnabled() && m.meowNormal && (stroke == "space" || k.Text == " "):
		case stroke == "enter":
			m.focusHover()
			return m, nil
		case stroke == "e" || k.Text == "e":
			if m.hover.expanded {
				m.collapseHover()
				return m, nil
			}
			return m, m.requestHoverExpand()
		case stroke == "esc":
			m.hover = nil
			return m, nil
		default:
			m.hover = nil
		}
	}
	if m.smartSel != nil && !m.chordArmed {
		if m.handleSmartSelectKey(stroke, k.Text) {
			return m, nil
		}
	}
	if m.diagMode && !m.chordArmed {
		if handled, cmd := m.handleDiagTransientKey(stroke, k.Text); handled {
			return m, cmd
		}
	}
	if m.diagPop != nil && !m.diagMode && !m.chordArmed {
		if stroke == "esc" {
			m.diagPop = nil
			return m, nil
		}
		m.diagPop = nil
	}
	if !m.chordArmed && m.focus == focusEditor {
		if handled, cmd := m.completionKey(stroke, k.Text); handled {
			return m, cmd
		}
	}
	if m.chordArmed {
		if cmd, handled := m.chordKey(stroke, k.Text); handled {
			return m, cmd
		}
	}
	if m.overwriteArmed { // answer to the external-modification prompt
		m.overwriteArmed = false
		m.status = ""
		switch stroke {
		case "ctrl+s":
			m.saveForce()
			return m, nil
		case "ctrl+r":
			m.reloadActive()
			return m, nil
		case "esc":
			return m, nil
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
		return m, m.requestQuit()
	case "alt+1":
		return m, m.switchWorkspace(wsEditor)
	case "alt+2":
		return m, m.switchWorkspace(wsGit)
	case "alt+3":
		return m, m.switchWorkspace(wsAgents)
	case "alt+left", "alt+b": // alt+b: macOS Terminal.app sends ESC b for Option+Left
		m.goBack()
		return m, nil
	case "alt+right", "alt+f":
		m.goForward()
		return m, nil
	case "alt+shift+right":
		if m.focus == focusEditor && m.buf != nil {
			return m, m.startSmartSelect()
		}
		return m, nil
	case "alt+m":
		m.toggleMentorAtCursor()
		return m, nil
	case "alt+M", "alt+shift+m":
		m.reopenLastMentorMark()
		return m, nil
	case "alt+c":
		m.openMentorFreeformChat()
		return m, nil
	case "alt+g":
		m.openMentorGenericChat()
		return m, nil
	case "alt+G", "alt+shift+g":
		m.openAgentSessionsPicker()
		return m, nil
	case "alt+j":
		if m.mentorPop != nil && !m.mentorPop.focused {
			m.scrollMentorPopup(3)
			return m, nil
		}
	case "alt+k":
		if m.mentorPop != nil && !m.mentorPop.focused {
			m.scrollMentorPopup(-3)
			return m, nil
		}
	case "alt+pgdown":
		if m.mentorPop != nil && !m.mentorPop.focused {
			_, _, maxBody := m.mentorPopupDimensions(m.totalEditorWidth(), m.bodyHeight())
			m.scrollMentorPopup(max(1, maxBody-2))
			return m, nil
		}
	case "alt+pgup":
		if m.mentorPop != nil && !m.mentorPop.focused {
			_, _, maxBody := m.mentorPopupDimensions(m.totalEditorWidth(), m.bodyHeight())
			m.scrollMentorPopup(-max(1, maxBody-2))
			return m, nil
		}
	case "ctrl+pgdown", "ctrl+tab":
		m.nextTab(1)
		return m, nil
	case "ctrl+pgup", "ctrl+shift+tab":
		m.nextTab(-1)
		return m, nil
	case "ctrl+s":
		return m, m.saveCmd()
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
			if m.focus == focusTree {
				return m, m.refreshTree()
			}
			if m.buf != nil {
				m.reloadActive()
			}
			return m, nil
		}
	case "ctrl+k": // Which-Key leader: works globally (tree and editor)
		m.chordArmed = true
		m.status = chordWaiting
		return m, nil
	}
	if m.focus == focusTree {
		return m, m.treeKey(stroke, k.Text)
	}
	return m, m.editorKey(stroke, k.Text)
}

func (m *Model) treeKey(stroke, text string) tea.Cmd {
	switch {
	case stroke == "?" || text == "?":
		m.treeHelp = true
		return nil
	case stroke == "a" || text == "a":
		m.openTreeNew(false)
		return nil
	case stroke == "A" || stroke == "shift+a" || text == "A":
		m.openTreeNew(true)
		return nil
	case stroke == "R" || stroke == "shift+r" || text == "R":
		return m.refreshTree()
	case stroke == "P" || stroke == "shift+p" || stroke == "shift+P" || text == "P":
		m.placeMarkedInTree(m.tree.Root.Path)
		return nil
	}
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		return nil
	}
	m.treeSel = min(m.treeSel, len(nodes)-1)
	n := nodes[m.treeSel]
	switch stroke {
	case "r", "f2":
		m.openTreeRename()
		return nil
	case "m":
		m.openTreeMove()
		return nil
	case "space":
		m.toggleTreeMark(true)
		return nil
	case "p":
		m.placeMarkedInTree(m.treeTargetDir())
		return nil
	case "esc":
		if len(m.treeMarked) > 0 {
			m.clearTreeMarks()
		}
		return nil
	case "d", "delete":
		m.openTreeDelete()
		return nil
	case "G", "shift+g", "shift+G":
		m.treeSel = len(nodes) - 1
	case "home", "g":
		m.treeSel = 0
	case "end":
		m.treeSel = len(nodes) - 1
	case "up", "ctrl+p", "k":
		m.treeSel = max(0, m.treeSel-1)
	case "down", "ctrl+n", "j":
		m.treeSel = min(len(nodes)-1, m.treeSel+1)
	case "pgup":
		m.treeSel = max(0, m.treeSel-m.bodyHeight())
	case "pgdown":
		m.treeSel = min(len(nodes)-1, m.treeSel+m.bodyHeight())
	case "enter", "right", "l", "ctrl+f":
		if !n.IsDir {
			m.OpenFile(n.Path)
		} else if !n.Expanded || stroke == "enter" {
			if err := m.tree.Toggle(n); err != nil {
				m.status = err.Error()
			}
		} else if m.treeSel+1 < len(nodes) && nodes[m.treeSel+1].Depth > n.Depth {
			m.treeSel++
		}
	case "left", "h", "ctrl+b":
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
	case "tab":
		if n.IsDir {
			if err := m.tree.Toggle(n); err != nil {
				m.status = err.Error()
			}
		} else {
			for i := m.treeSel - 1; i >= 0; i-- {
				if nodes[i].Depth < n.Depth {
					m.treeSel = i
					if err := m.tree.Toggle(nodes[i]); err != nil {
						m.status = err.Error()
					}
					break
				}
			}
		}
	default:
		if text == "G" {
			m.treeSel = len(nodes) - 1
		}
	}
	m.scrollTree()
	return nil
}

func (m *Model) editorKey(stroke, text string) tea.Cmd {
	if m.buf == nil {
		return nil
	}
	if m.tab != nil && m.tab.mdPreview {
		m.handleMarkdownPreviewKey(stroke, text)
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
	if m.meowEnabled() {
		if edited, cmd, handled := m.handleMeowKey(stroke, text); handled {
			if edited {
				return tea.Batch(cmd, scheduleHighlight(m.buf, m.buf.Version))
			}
			return cmd
		}
	}
	if m.hasMultiCursor() {
		if edited, cmd, handled := m.multiCursorKey(stroke, text); handled {
			if edited {
				return tea.Batch(cmd, scheduleHighlight(m.buf, m.buf.Version))
			}
			return cmd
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
	case "ctrl+space", "ctrl+@", "alt+space": // NUL / Termux fallback; terminals differ in the name they report
		cmd = m.requestCompletion(true, lsp.CompletionTrigger{Kind: lsp.TriggerInvoked})
	case "ctrl+p": // JetBrains-style parameter hints (also Ctrl+K l s)
		cmd = m.requestSignatureHelp(true, lsp.SignatureHelpContext{
			TriggerKind: lsp.SigTriggerInvoked,
			IsRetrigger: m.sig != nil,
		})
	case "alt+up":
		if !m.cycleSignature(-1) {
			edited = m.moveLines(-1)
		}
	case "alt+down":
		if !m.cycleSignature(1) {
			edited = m.moveLines(1)
		}
	case "alt+shift+down":
		edited = m.duplicateLineOrSelection()
	case "alt+z":
		m.toggleWordWrap()
	case "ctrl+]":
		m.jumpToMatchingBracket()
	case "ctrl+d":
		m.addNextOccurrence()
	case "ctrl+u":
		m.undoCursorOp()
	case "ctrl+alt+up":
		m.addCursorVertical(-1)
	case "ctrl+alt+down":
		m.addCursorVertical(1)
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
		} else {
			edited = m.deleteLine()
		}
	case "ctrl+v":
		s, err := m.clip.Read()
		if err != nil { // e.g. Linux/Termux without xclip/xsel/wl-clipboard
			if m.localClip != "" {
				edited = replace(func() bool { return m.insertText(m.localClip) })
				break
			}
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
			m.hasDesiredCol = false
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
		edited = replace(func() bool { return m.insertAutoIndentNewline() })
	case "ctrl+enter", "ctrl+j": // ctrl+j is LF (0x0a), sent by legacy terminals without CSI-u
		edited = m.insertLineBelow()
	case "ctrl+shift+enter":
		edited = m.insertLineAbove()
	case "tab":
		if hasSel && start.Line != end.Line {
			first, last := m.selectedLineRange()
			edited = m.indentLines(first, last)
		} else {
			edited = replace(func() bool { return m.insertTab() })
		}
	case "shift+tab":
		first, last := m.selectedLineRange()
		edited = m.dedentLines(first, last)
	case "backspace", "delete", "ctrl+backspace", "ctrl+h", "ctrl+delete":
		if hasSel {
			b.Atomic(func() { edited = m.deleteSelection() })
			break
		}
		switch stroke {
		case "backspace":
			if !m.tryPairBackspace() {
				m.cur, edited = b.Backspace(m.cur), true
			} else {
				edited = true
			}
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
			if !hasSel && utf8.RuneCountInString(text) == 1 {
				r, _ := utf8.DecodeRuneInString(text)
				if handled, didEdit := m.tryAutoPair(r); handled {
					edited = didEdit
					if edited {
						typed = text
					} else if r == ')' && m.sig != nil && !insideOpenCall(m.buf, m.cur) {
						m.endSignature()
					}
					break
				}
			}
			edited = replace(func() bool { return m.insertText(text) })
			if edited && utf8.RuneCountInString(text) == 1 {
				typed = text
			}
		}
	}
	if edited {
		m.hasDesiredCol = false
	}
	if !edited && m.cur != before {
		b.BreakUndoGroup() // typing after a cursor move is a new undo step
	}
	m.snippetAdjust(oldLines, oldEndLen, edited)
	m.scrollToCursor()
	cmd = tea.Batch(cmd, m.completionAfterKey(typed, stroke == "backspace", hasSel, edited))
	cmd = tea.Batch(cmd, m.signatureAfterKey(typed, edited, m.cur != before))
	if edited {
		return tea.Batch(cmd, scheduleHighlight(m.buf, m.buf.Version))
	}
	return cmd
}

// move applies a cursor movement key, preserving a sticky visual column across
// consecutive vertical moves (Up/Down/PgUp/PgDn) over shorter lines, tabs, and
// wide runes.
func (m *Model) move(stroke string) {
	b := m.buf
	switch stroke {
	case "up", "down", "pgup", "pgdown":
		if !m.hasDesiredCol {
			m.desiredCol = visualCol(b.Line(m.cur.Line), m.cur.Col)
			m.hasDesiredCol = true
		}
		targetLine := m.cur.Line
		switch stroke {
		case "up":
			targetLine--
		case "down":
			targetLine++
		case "pgup":
			targetLine -= m.editorHeight()
		case "pgdown":
			targetLine += m.editorHeight()
		}
		targetLine = max(0, min(targetLine, b.LineCount()-1))
		m.cur = buffer.Pos{
			Line: targetLine,
			Col:  runeColAtVisual(b.Line(targetLine), m.desiredCol),
		}
	case "left":
		m.hasDesiredCol = false
		if m.cur.Col > 0 {
			m.cur.Col--
		} else if m.cur.Line > 0 {
			m.cur = b.Clamp(buffer.Pos{Line: m.cur.Line - 1, Col: 1 << 30})
		}
	case "right":
		m.hasDesiredCol = false
		if m.cur.Col < len(b.Line(m.cur.Line)) {
			m.cur.Col++
		} else if m.cur.Line+1 < b.LineCount() {
			m.cur = buffer.Pos{Line: m.cur.Line + 1}
		}
	case "ctrl+left":
		m.hasDesiredCol = false
		m.cur = b.WordLeft(m.cur)
	case "ctrl+right":
		m.hasDesiredCol = false
		m.cur = b.WordRight(m.cur)
	case "home":
		m.hasDesiredCol = false
		m.cur.Col = 0
	case "end":
		m.hasDesiredCol = false
		m.cur.Col = len(b.Line(m.cur.Line))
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
	m.cancelBlame()
	lm := m.lsp
	clients := lm.close()
	return func() tea.Msg {
		lm.stop(clients)
		return tea.QuitMsg{}
	}
}
