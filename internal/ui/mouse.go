package ui

import (
	"fmt"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

const mouseWheelLines = 3

func (m Model) handleMouseClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if m.notesModal != nil || m.updateModal != nil {
		return m, nil
	}
	if m.themePick != nil {
		m.handleThemePickerClick(msg.X, msg.Y, msg.Button)
		return m, nil
	}
	if m.welcome != nil {
		return m, nil
	}
	if m.helpOpen || m.treeHelp {
		m.helpOpen = false
		m.helpTop = 0
		m.treeHelp = false
		return m, nil
	}

	// Status bar click (bottom row): hit-test clickable LSP status pill.
	if msg.Y == m.height-1 {
		if msg.Button == tea.MouseLeft {
			if sx, ex, ok := m.lspStatusPillBounds(); ok && msg.X >= sx && msg.X < ex {
				m.lspPopOpen = !m.lspPopOpen
				return m, nil
			}
		}
		m.lspPopOpen = false
		return m, nil
	}
	if m.lspPopOpen {
		m.lspPopOpen = false
		return m, nil
	}

	wsH := m.workspaceBarHeight()
	if wsH > 0 && msg.Y == 0 {
		if msg.Button == tea.MouseLeft {
			return m, m.handleWorkspaceBarClick(msg.X)
		}
		return m, nil
	}

	bodyY := msg.Y - wsH
	bodyH := m.bodyHeight()
	if bodyY < 0 || bodyY >= bodyH {
		return m, nil
	}

	switch m.workspace {
	case wsGit:
		return m, m.handleGitMouseClick(msg.X, bodyY, msg.Button)
	case wsAgents:
		return m, m.handleAgentMouseClick(msg.X, bodyY, msg.Button)
	default:
		return m.handleEditorMouseClick(msg.X, bodyY, msg.Button, msg.Mod)
	}
}

func (m Model) handleMouseMotion(msg tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	if m.workspace == wsAgents && m.agentView != nil && m.agentView.selDragging {
		av := m.agentView
		bodyY := msg.Y - m.workspaceBarHeight()
		termW, termH := m.agentTermDims()
		col := max(0, min(msg.X, termW-1))
		row := max(0, min(bodyY-1, termH-1))
		av.selCur = termPos{Row: row, Col: col}
		return m, nil
	}
	if !m.mouseDragging || m.workspace != wsEditor || m.buf == nil {
		return m, nil
	}
	bodyY := msg.Y - m.workspaceBarHeight()
	if bodyY < 0 || bodyY >= m.bodyHeight() {
		return m, nil
	}
	if pos, ok := m.editorPosAt(msg.X, bodyY); ok {
		m.cur = pos
		m.selecting = m.cur != m.anchor
		m.scrollToCursor()
	}
	return m, nil
}

func (m Model) handleMouseWheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	delta := 0
	switch msg.Button {
	case tea.MouseWheelUp:
		delta = -mouseWheelLines
	case tea.MouseWheelDown:
		delta = mouseWheelLines
	default:
		return m, nil
	}
	if m.notesModal != nil || m.updateModal != nil {
		return m, nil
	}
	if m.themePick != nil {
		m.handleThemePickerWheel(delta)
		return m, nil
	}
	if m.notesModal != nil {
		if delta > 0 {
			m.handleReleaseNotesKey("down", "")
		} else {
			m.handleReleaseNotesKey("up", "")
		}
		return m, nil
	}
	if m.updateModal != nil {
		return m, nil
	}
	if m.helpOpen {
		m.scrollHelp(delta)
		return m, nil
	}
	if m.welcome != nil {
		return m, nil
	}

	switch m.workspace {
	case wsGit:
		m.handleGitMouseWheel(delta)
		return m, nil
	case wsAgents:
		m.handleAgentMouseWheel(msg.X, delta)
		return m, nil
	default:
		m.handleEditorMouseWheel(msg.X, msg.Y-m.workspaceBarHeight(), delta)
		return m, nil
	}
}

// handleWorkspaceBarClick hit-tests the top workspace bar tabs and ARKAW pill.
func (m *Model) handleWorkspaceBarClick(x int) tea.Cmd {
	edW := lipgloss.Width(" 1 Editor ")
	gitText := " 2 Git "
	if n := len(m.gitStatus.Files); n > 0 {
		gitText = fmt.Sprintf(" 2 Git (%d) ", n)
	}
	gitStart := edW + 1
	gitEnd := gitStart + lipgloss.Width(gitText)

	live, _, waiting := m.agentView.counts(time.Now())
	agText := " 3 Agents "
	switch {
	case waiting > 0:
		agText = fmt.Sprintf(" 3 Agents (%d · %d!) ", live, waiting)
	case live > 0:
		agText = fmt.Sprintf(" 3 Agents (%d) ", live)
	}
	agStart := gitEnd + 1
	agEnd := agStart + lipgloss.Width(agText)

	switch {
	case x >= 0 && x < edW:
		return m.switchWorkspace(wsEditor)
	case x >= gitStart && x < gitEnd:
		return m.switchWorkspace(wsGit)
	case x >= agStart && x < agEnd:
		return m.switchWorkspace(wsAgents)
	}

	// Hit-test the right-aligned ⚡ ARKAW pill when holding.
	if m.arkaw != nil && m.arkaw.Holding() {
		hintW := 0
		if m.width >= 54 {
			hintW = lipgloss.Width("Alt+1/2/3 · Ctrl+K ")
		}
		pillW := lipgloss.Width(" ⚡ ARKAW ")
		pillEnd := m.width - hintW - 1
		pillStart := pillEnd - pillW
		if x >= pillStart && x < pillEnd {
			m.cycleArkawMode()
		}
	}
	return nil
}

func (m Model) handleEditorMouseClick(x, bodyY int, btn tea.MouseButton, mod tea.KeyMod) (tea.Model, tea.Cmd) {
	// Ignore clicks while a blocking modal is open.
	if m.treeOp != nil || m.tabPick != nil || m.lspCfg != nil || m.fmtPick != nil || m.lintPick != nil || m.projectPick != nil || m.diagList != nil ||
		m.search != nil || m.quick != nil || m.rename != nil || m.themePick != nil || m.mentorPick != nil {
		return m, nil
	}
	m.chordArmed = false
	m.meowHints = nil
	m.hover = nil
	m.hunkPop = nil
	m.comp = nil
	m.actions = nil
	m.pick = nil

	if m.mentorPop != nil && !m.mentorPopupYielded() {
		editorX := x
		inEditorCol := true
		if m.treeVisible {
			tw := m.treeWidth()
			if x <= tw {
				inEditorCol = false
			} else {
				editorX = x - tw - 1
			}
		}
		if inEditorCol && m.mentorPop.contains(editorX, bodyY) {
			if btn == tea.MouseLeft {
				m.mentorPop.focused = true
			}
			return m, nil
		}
		if m.mentorPop.focused {
			m.unfocusMentorPopup(false)
		}
	}

	// File tree column.
	if m.treeVisible {
		tw := m.treeWidth()
		if x < tw {
			if btn != tea.MouseLeft {
				return m, nil
			}
			m.focus = focusTree
			nodes := m.tree.Visible()
			row := m.treeTop + bodyY
			if row >= 0 && row < len(nodes) {
				m.treeSel = row
				m.scrollTree()
				n := nodes[row]
				if n.IsDir {
					_ = m.tree.Toggle(n)
				} else {
					if err := m.OpenFile(n.Path); err != nil {
						m.status = err.Error()
					} else {
						m.focus = focusEditor
					}
				}
			}
			return m, nil
		}
		if x == tw {
			return m, nil
		}
		x -= tw + 1
	}

	// Editor area (x is now 0-based relative to editor column).
	// Check tab bar on row 0 when tabs exist.
	hasGlobalTabBar := len(m.tabs) > 0 && (m.split == splitNone || (len(m.tabs) > 1 && m.bodyHeight() >= 4))
	if hasGlobalTabBar && bodyY == 0 {
		if idx, ok := m.tabIndexAtX(x); ok {
			if btn == tea.MouseMiddle {
				m.activate(idx)
				if m.buf != nil && m.buf.Dirty {
					m.closeArmed = true
					m.status = closePrompt
					return m, nil
				}
				return m, m.closeTab(idx)
			}
			if btn == tea.MouseLeft {
				m.activate(idx)
				m.focus = focusEditor
			}
		}
		return m, nil
	}

	if btn != tea.MouseLeft {
		return m, nil
	}

	// Focus split pane if clicked in the inactive pane.
	m.focus = focusEditor
	totalW := m.totalEditorWidth()
	paneY := bodyY
	if hasGlobalTabBar {
		paneY--
	}
	if m.split == splitVertical {
		lw, rw := m.splitPaneWidths(totalW)
		if rw > 0 {
			if x < lw && m.activePane != 0 {
				m.focusSplitPane(0)
			} else if x > lw && m.activePane != 1 {
				m.focusSplitPane(1)
			}
		}
	} else if m.split == splitHorizontal {
		paneH := m.bodyHeight()
		if hasGlobalTabBar {
			paneH--
		}
		th, bh := m.splitPaneHeights(paneH)
		if bh > 0 {
			if paneY < th && m.activePane != 0 {
				m.focusSplitPane(0)
			} else if paneY > th && m.activePane != 1 {
				m.focusSplitPane(1)
			}
		}
	}

	if m.buf == nil {
		return m, nil
	}
	absX := x
	if m.treeVisible {
		absX += m.treeWidth() + 1
	}
	if pos, ok := m.editorPosAt(absX, bodyY); ok {
		if mod.Contains(tea.ModAlt) {
			m.toggleCursorAt(pos)
			return m, nil
		}
		m.clearExtraCursors()
		m.cur = pos
		m.anchor = pos
		m.selecting = false
		m.mouseDragging = true
		m.scrollToCursor()
	}
	return m, nil
}

// tabIndexAtX maps an X column inside the editor tab bar to a tab index.
func (m Model) tabIndexAtX(x int) (int, bool) {
	col := 0
	for i, t := range m.tabs {
		name := "untitled"
		if t.buf != nil && t.buf.Path != "" {
			name = filepath.Base(t.buf.Path)
		}
		label := " " + name
		if t.buf != nil && t.buf.Dirty {
			label += " ●"
		}
		label += " "
		w := lipgloss.Width(label)
		if x >= col && x < col+w {
			return i, true
		}
		col += w + 1 // 1 cell separator between tabs
	}
	return -1, false
}

// editorPosAt maps terminal coordinates (x, bodyY) in the active editor pane
// to a valid buffer.Pos, accounting for tree, split offsets, tab bar, gutter,
// scroll offsets, and tab stops.
func (m Model) editorPosAt(x, bodyY int) (buffer.Pos, bool) {
	if m.buf == nil {
		return buffer.Pos{}, false
	}
	ex := x
	if m.treeVisible {
		ex -= m.treeWidth() + 1
	}
	ey := bodyY

	hasGlobalTabBar := len(m.tabs) > 0 && (m.split == splitNone || (len(m.tabs) > 1 && m.bodyHeight() >= 4))
	if hasGlobalTabBar {
		ey--
	}

	totalW := m.totalEditorWidth()
	if m.split == splitVertical {
		lw, rw := m.splitPaneWidths(totalW)
		if rw > 0 && m.activePane == 1 {
			ex -= lw + 1
		}
		ey-- // split pane header bar
	} else if m.split == splitHorizontal {
		paneH := m.bodyHeight()
		if hasGlobalTabBar {
			paneH--
		}
		th, bh := m.splitPaneHeights(paneH)
		if bh > 0 && m.activePane == 1 {
			ey -= th + 1
		}
		ey-- // split pane header bar
	}

	if ey < 0 {
		ey = 0
	}
	textX := ex - m.gutterWidth()
	if textX < 0 {
		textX = 0
	}
	if m.cfg.WordWrap {
		tw := m.textWidth()
		row := 0
		lineIdx := m.buf.LineCount() - 1
		var hitChunks [][]cell
		chunkIdx := 0
		found := false
		for ln := m.top; ln < m.buf.LineCount(); ln++ {
			chunks := wrapCellChunks(m.lineWrappedCells(ln), tw)
			if ey < row+len(chunks) {
				lineIdx = ln
				hitChunks = chunks
				chunkIdx = ey - row
				found = true
				break
			}
			row += len(chunks)
		}
		line := m.buf.Line(lineIdx)
		var targetVis int
		if found {
			targetVis = realVisualColAtChunkOffset(hitChunks, chunkIdx, textX)
		} else {
			targetVis = visualCol(line, len(line))
		}
		col := runeColAtVisual(line, targetVis)
		m.hasDesiredCol = false
		return buffer.Pos{Line: lineIdx, Col: col}, true
	}
	lineIdx := m.top + ey
	if lineIdx < 0 {
		lineIdx = 0
	}
	if lineIdx >= m.buf.LineCount() {
		lineIdx = m.buf.LineCount() - 1
	}

	targetVis := m.lft + textX
	line := m.buf.Line(lineIdx)
	if m.cfg.InlayHints && m.tab != nil && len(m.tab.inlayHints[lineIdx]) > 0 {
		cells := m.lineWrappedCells(lineIdx)
		realVis := 0
		limit := min(targetVis, len(cells))
		for i := 0; i < limit; i++ {
			if !cells[i].virtual {
				realVis++
			}
		}
		if targetVis > len(cells) {
			realVis += targetVis - len(cells)
		}
		targetVis = realVis
	}
	col := runeColAtVisual(line, targetVis)
	m.hasDesiredCol = false
	return buffer.Pos{Line: lineIdx, Col: col}, true
}

// runeColAtVisual converts a visual screen column (with tab stops every
// tabWidth) back to the nearest rune index on line.
func runeColAtVisual(line []rune, targetVis int) int {
	if targetVis <= 0 {
		return 0
	}
	v := 0
	for i, r := range line {
		w := runeCells(r)
		if r == '\t' {
			w = tabWidth - v%tabWidth
		}
		if v+w > targetVis {
			return i
		}
		v += w
	}
	return len(line)
}

func (m *Model) handleEditorMouseWheel(x, bodyY, delta int) {
	if m.mentorPop != nil && !m.mentorPopupYielded() {
		if m.mentorPop.focused {
			m.scrollMentorPopup(delta)
			return
		}
		editorX := x
		inEditorCol := true
		if m.treeVisible {
			tw := m.treeWidth()
			if x <= tw {
				inEditorCol = false
			} else {
				editorX = x - tw - 1
			}
		}
		if inEditorCol && m.mentorPop.contains(editorX, bodyY) {
			m.scrollMentorPopup(delta)
			return
		}
	}
	if m.treeVisible && x < m.treeWidth() {
		m.treeTop += delta
		maxTop := max(0, len(m.tree.Visible())-m.bodyHeight())
		if m.treeTop < 0 {
			m.treeTop = 0
		}
		if m.treeTop > maxTop {
			m.treeTop = maxTop
		}
		return
	}
	if m.buf == nil {
		return
	}
	if m.tab != nil && m.tab.mdPreview {
		m.scrollMarkdownPreview(delta)
		return
	}
	m.top += delta
	maxTop := max(0, m.buf.LineCount()-1)
	if m.top < 0 {
		m.top = 0
	}
	if m.top > maxTop {
		m.top = maxTop
	}
}

func (m *Model) handleGitMouseClick(x, bodyY int, btn tea.MouseButton) tea.Cmd {
	if m.gitView == nil || btn != tea.MouseLeft {
		return nil
	}
	if m.gitView.commit != nil || m.gitView.branch != nil || m.gitView.viewer != nil || m.gitView.discard != nil {
		return nil
	}
	// Git workspace has a 2-line Head/Upstream header at rows 0..1.
	rows := m.gitRows()
	row := m.gitView.top + (bodyY - 2)
	if row < 0 || row >= len(rows) {
		return nil
	}
	if m.gitView.sel == row {
		// Second click on the same row toggles expand/collapse.
		return m.handleGitKey("tab", "")
	}
	m.gitView.sel = row
	return nil
}

func (m *Model) handleGitMouseWheel(delta int) {
	if m.gitView == nil {
		return
	}
	if m.gitView.viewer != nil {
		m.gitView.viewer.top += delta
		if m.gitView.viewer.top < 0 {
			m.gitView.viewer.top = 0
		}
		return
	}
	rows := m.gitRows()
	m.gitView.top += delta
	maxScroll := max(0, len(rows)-1)
	if m.gitView.top < 0 {
		m.gitView.top = 0
	}
	if m.gitView.top > maxScroll {
		m.gitView.top = maxScroll
	}
}

func (m *Model) handleAgentMouseClick(x, bodyY int, btn tea.MouseButton) tea.Cmd {
	av := m.ensureAgentWorkspace()
	if av.launcher != nil || av.confirm != nil || av.rename != nil || av.picker != nil {
		return nil
	}
	sbW := m.agentSidebarWidth(m.width)
	termW := m.width
	if sbW > 0 {
		termW = max(10, m.width-sbW-1)
	}

	// Click in left terminal pane -> focus terminal & handle selection / copy / paste.
	if x < termW {
		s := av.activeSession()
		if s == nil {
			return nil
		}
		av.focus = agentFocusTerminal
		if btn == tea.MouseRight {
			if av.hasTermSel(s) {
				return m.copyAgentSelection()
			}
			return m.pasteIntoAgent()
		}
		if btn != tea.MouseLeft {
			return nil
		}
		if bodyY >= 1 {
			_, termH := m.agentTermDims()
			row := max(0, min(bodyY-1, termH-1))
			col := max(0, min(x, termW-1))
			pos := termPos{Row: row, Col: col}
			av.selSessionID = s.ID
			av.selScrollOff = av.scrollOffsets[s.ID]
			av.selAnchor = pos
			av.selCur = pos
			av.selActive = true
			av.selDragging = true
		} else {
			av.clearTermSel()
		}
		return nil
	}

	if btn != tea.MouseLeft {
		return nil
	}
	av.clearTermSel()

	// Click in right session sidebar.
	if sbW > 0 && x > termW {
		if bodyY == 0 {
			m.openAgentLauncher()
			return nil
		}
		idx := bodyY - 1
		if idx >= 0 && idx < len(av.sessions) {
			if av.sel == idx {
				av.focus = agentFocusTerminal
			} else {
				av.sel = idx
				av.focus = agentFocusSidebar
			}
		}
	}
	return nil
}

func (m *Model) handleAgentMouseWheel(x, delta int) {
	av := m.agentView
	if av == nil || len(av.sessions) == 0 {
		return
	}
	sbW := m.agentSidebarWidth(m.width)
	termW := m.width
	if sbW > 0 {
		termW = max(10, m.width-sbW-1)
	}
	if x >= termW {
		return
	}
	s := av.activeSession()
	if s == nil {
		return
	}
	av.clearTermSel()
	// Wheel up (delta < 0) increases scrollback offset; wheel down decreases it.
	off := av.scrollOffsets[s.ID] - delta
	maxOff := s.ScrollbackLen()
	if off < 0 {
		off = 0
	}
	if off > maxOff {
		off = maxOff
	}
	av.scrollOffsets[s.ID] = off
}
