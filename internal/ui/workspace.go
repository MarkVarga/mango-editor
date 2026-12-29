package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/MarkVarga/mango-editor/internal/config"
)

// workspaceKind identifies the active full-bleed top-level workspace tab.
type workspaceKind int

const (
	wsEditor workspaceKind = iota
	wsGit
	wsAgents
)

var (
	wsBarStyle      = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("245"))
	wsTabActive     = lipgloss.NewStyle().Background(lipgloss.Color("215")).Foreground(lipgloss.Color("234")).Bold(true)
	wsTabInactive   = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("250"))
	wsTabBadgeStyle = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("215")).Bold(true)
	wsArkawStyle    = lipgloss.NewStyle().Background(lipgloss.Color("215")).Foreground(lipgloss.Color("234")).Bold(true)
	wsHintStyle     = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("242"))
)

// workspaceBarHeight returns 1 when the terminal is tall enough for the top
// workspace tab bar, or 0 on ultra-short terminals.
func (m Model) workspaceBarHeight() int {
	if m.height < 4 {
		return 0
	}
	return 1
}

// switchWorkspace changes the active top-level workspace tab.
func (m *Model) switchWorkspace(ws workspaceKind) tea.Cmd {
	if m.workspace == ws {
		if ws == wsGit {
			return m.refreshGitWorkspace()
		}
		return nil
	}
	prev := m.workspace
	m.chordArmed = false
	m.workspace = ws
	if ws == wsGit {
		if m.gitView == nil {
			m.gitView = newGitWorkspace()
		}
		return m.refreshGitWorkspace()
	}
	if ws == wsAgents {
		m.ensureAgentWorkspace()
		m.resizeAgentSessions()
		return nil
	}
	// Returning to Editor: reload any clean buffers modified by git ops or agents.
	m.checkActiveDisk()
	if prev == wsAgents {
		m.gitDirty = true
	}
	m.scrollToCursor()
	return nil
}

// renderWorkspaceBar draws the 1-line top bar:
// [ 1 Editor ] [ 2 Git (N) ] [ 3 Agents (M · K!) ] ... [⚡ ARKAW] hint.
func (m Model) renderWorkspaceBar() string {
	w := max(1, m.width)

	edLabel := " 1 Editor "
	gitLabel := " 2 Git "
	changedCount := len(m.gitStatus.Files)
	liveAgents, _, waitingAgents := m.agentView.counts(time.Now())

	var left strings.Builder
	if m.workspace == wsEditor {
		left.WriteString(wsTabActive.Render(edLabel))
	} else {
		left.WriteString(wsTabInactive.Render(edLabel))
	}
	left.WriteString(wsBarStyle.Render(" "))
	if m.workspace == wsGit {
		if changedCount > 0 {
			left.WriteString(wsTabActive.Render(fmt.Sprintf(" 2 Git (%d) ", changedCount)))
		} else {
			left.WriteString(wsTabActive.Render(gitLabel))
		}
	} else {
		left.WriteString(wsTabInactive.Render(" 2 Git"))
		if changedCount > 0 {
			left.WriteString(wsTabBadgeStyle.Render(fmt.Sprintf(" (%d) ", changedCount)))
		} else {
			left.WriteString(wsTabInactive.Render(" "))
		}
	}
	left.WriteString(wsBarStyle.Render(" "))
	if m.workspace == wsAgents {
		switch {
		case waitingAgents > 0:
			left.WriteString(wsTabActive.Render(fmt.Sprintf(" 3 Agents (%d · %d!) ", liveAgents, waitingAgents)))
		case liveAgents > 0:
			left.WriteString(wsTabActive.Render(fmt.Sprintf(" 3 Agents (%d) ", liveAgents)))
		default:
			left.WriteString(wsTabActive.Render(" 3 Agents "))
		}
	} else {
		left.WriteString(wsTabInactive.Render(" 3 Agents"))
		switch {
		case waitingAgents > 0:
			left.WriteString(wsWaitingStyle.Render(fmt.Sprintf(" (%d · %d!) ", liveAgents, waitingAgents)))
		case liveAgents > 0:
			left.WriteString(wsTabBadgeStyle.Render(fmt.Sprintf(" (%d) ", liveAgents)))
		default:
			left.WriteString(wsTabInactive.Render(" "))
		}
	}

	leftStr := left.String()
	leftW := lipgloss.Width(leftStr)

	arkawPill := ""
	if m.arkaw != nil && m.arkaw.Holding() {
		arkawPill = wsArkawStyle.Render(" ⚡ ARKAW ") + wsBarStyle.Render(" ")
	}
	arkawW := lipgloss.Width(arkawPill)

	hint := ""
	if m.width >= 54 {
		hint = "Alt+1/2/3 · Ctrl+K "
	}
	hintW := lipgloss.Width(hint)
	if leftW+arkawW+hintW+2 > w {
		hint = ""
		hintW = 0
	}
	if leftW+arkawW+2 > w {
		arkawPill = ""
		arkawW = 0
	}

	gap := max(0, w-leftW-arkawW-hintW)
	out := leftStr + wsBarStyle.Render(strings.Repeat(" ", gap)) + arkawPill
	if hint != "" {
		out += wsHintStyle.Render(hint)
	}
	return padRightBg(out, w, wsBarStyle)
}

// Close releases background OS resources (child PTYs, ARKAW wake locks) on exit.
func (m Model) Close() {
	m.saveWorkspaceSession()
	m.cancelMentorStream()
	m.flushMentorState()
	if m.agentView != nil {
		m.agentView.stopAll()
	}
	if m.arkaw != nil {
		_ = m.arkaw.Close()
	}
}

// cycleArkawMode cycles ARKAW Mode (auto -> on -> off -> auto) and updates status.
func (m *Model) cycleArkawMode() {
	if m.arkaw == nil {
		return
	}
	mode, err := m.arkaw.CycleMode()
	m.cfg.ArkawMode = mode.String()
	if m.recordState {
		_ = config.Save(m.cfg)
	}
	if err != nil {
		m.status = fmt.Sprintf("ARKAW: %s (%v)", mode.Label(), err)
		return
	}
	state := "idle"
	if m.arkaw.Holding() {
		state = "awake via " + m.arkaw.Backend()
	} else if mode == "off" {
		state = "disabled"
	}
	m.status = fmt.Sprintf("ARKAW: %s (%s)", mode.Label(), state)
}
