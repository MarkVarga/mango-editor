package ui

import (
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/arkaw"
	"github.com/MarkVarga/mango-editor/internal/term"
	"github.com/MarkVarga/mango-editor/internal/theme"
)

func testSleepCommand() []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd.exe", "/k", "echo ready"}
	}
	return []string{"sh", "-c", "echo MANGO_AGENT_READY; sleep 5"}
}

func TestAgentWorkspaceSwitchLayoutAndFocusToggle(t *testing.T) {
	dir := t.TempDir()
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.width, m.height = 110, 30
	inh := &stubArkawInhibitor{}
	m.arkaw = arkaw.NewWithInhibitor(arkaw.ModeAuto, inh)
	defer func() { m.Close() }()

	// Switch to Agents tab via Alt+3.
	next, _ := m.Update(tea.KeyPressMsg{Code: '3', Mod: tea.ModAlt})
	m = next.(Model)
	if m.workspace != wsAgents {
		t.Fatalf("workspace = %v, want wsAgents", m.workspace)
	}

	// Empty state renders launcher on the left and SESSIONS sidebar on the right.
	view := ansi.Strip(m.render())
	if !strings.Contains(view, "Launch an Agent or Terminal") {
		t.Fatalf("expected empty launcher text in view:\n%s", view)
	}
	if !strings.Contains(view, "SESSIONS") {
		t.Fatalf("expected right-hand SESSIONS sidebar in view:\n%s", view)
	}

	// Launch a running agent session directly -> should focus terminal and acquire ARKAW.
	m.launchAgentSession("Test Agent", "custom", testSleepCommand(), true)
	if m.agentView.focus != agentFocusTerminal {
		t.Fatalf("expected focus = agentFocusTerminal after launch")
	}
	if !m.arkaw.Holding() {
		t.Fatalf("expected ARKAW auto-mode to acquire wake lock when agent is running")
	}

	// Top bar should show 3 Agents (1) and ARKAW pill.
	bar := ansi.Strip(m.renderWorkspaceBar())
	if !strings.Contains(bar, "3 Agents (1)") {
		t.Fatalf("expected '3 Agents (1)' in workspace bar, got: %q", bar)
	}
	if !strings.Contains(bar, "ARKAW") {
		t.Fatalf("expected 'ARKAW' badge in workspace bar, got: %q", bar)
	}

	// Ctrl+K b toggles between Terminal Focus and Sidebar/Nav mode.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'b', Text: "b"})
	m = next.(Model)
	if m.agentView.focus != agentFocusSidebar {
		t.Fatalf("expected Ctrl+K b to switch to agentFocusSidebar")
	}

	// Pressing x on a running session opens the centered Stop Session confirmation modal.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = next.(Model)
	if m.agentView.confirm == nil || m.agentView.confirm.kind != "stop" {
		t.Fatalf("expected stop confirmation modal")
	}
	if !strings.Contains(ansi.Strip(m.render()), "Stop Session") {
		t.Fatalf("expected Stop Session modal in rendered view")
	}

	// Confirm with y -> stops and removes the session.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = next.(Model)
	if len(m.agentView.sessions) != 0 {
		t.Fatalf("expected 0 sessions after confirm stop, got %d", len(m.agentView.sessions))
	}
}

func TestAgentWhichKeyChordInTerminalFocus(t *testing.T) {
	dir := t.TempDir()
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.width, m.height = 110, 30
	m.arkaw = arkaw.NewWithInhibitor(arkaw.ModeOff, &stubArkawInhibitor{})
	defer func() { m.Close() }()

	m.workspace = wsAgents
	m.launchAgentSession("Shell", "shell", testSleepCommand(), false)
	if m.agentView.focus != agentFocusTerminal {
		t.Fatalf("expected terminal focus after launch")
	}

	// Pressing Ctrl+K while focused in terminal opens Agents Which-Key.
	next, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = next.(Model)
	if !m.chordArmed {
		t.Fatal("expected chordArmed=true on Ctrl+K in terminal focus")
	}
	view := ansi.Strip(m.render())
	if !strings.Contains(view, "Agents & Terminals Which-Key") || !strings.Contains(view, "Focus sidebar") {
		t.Fatalf("expected Agents Which-Key overlay in view:\n%s", view)
	}

	// Pressing 'b' toggles focus to sidebar (matching Editor's Ctrl+K b).
	next, _ = m.Update(tea.KeyPressMsg{Code: 'b', Text: "b"})
	m = next.(Model)
	if m.chordArmed || m.agentView.focus != agentFocusSidebar {
		t.Fatalf("expected Ctrl+K b to focus sidebar, chordArmed=%v focus=%v", m.chordArmed, m.agentView.focus)
	}

	// Pressing Ctrl+K B hides the sidebar and returns focus to terminal.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'B', Text: "B"})
	m = next.(Model)
	if m.agentView.sidebarVisible || m.agentView.focus != agentFocusTerminal {
		t.Fatalf("expected Ctrl+K B to hide sidebar and focus terminal")
	}

	// Pressing Ctrl+K Ctrl+K sends literal Ctrl+K and disarms chord.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.chordArmed {
		t.Fatal("expected Ctrl+K Ctrl+K to disarm chord")
	}

	// Launch a second session and test Ctrl+K Tab session switcher popup.
	m.launchAgentSession("Agent 2", "custom", testSleepCommand(), true)
	if m.agentView.sel != 1 {
		t.Fatalf("expected sel=1 on second session, got %d", m.agentView.sel)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = next.(Model)
	if m.agentView.picker == nil || m.agentView.picker.sel != 0 {
		t.Fatalf("expected Ctrl+K Tab picker preselecting next session (0), got %+v", m.agentView.picker)
	}
	if !strings.Contains(ansi.Strip(m.render()), "Sessions (2)") {
		t.Fatalf("expected Sessions (2) popup in rendered view")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.agentView.picker != nil || m.agentView.sel != 0 || m.agentView.focus != agentFocusTerminal {
		t.Fatalf("expected Enter to switch to session 0 and focus terminal")
	}
}

func TestAgentWaitingIndicatorInWorkspaceBarAndQuitGuard(t *testing.T) {
	dir := t.TempDir()
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.width, m.height = 110, 30
	m.arkaw = arkaw.NewWithInhibitor(arkaw.ModeOff, &stubArkawInhibitor{})
	defer func() { m.Close() }()

	av := m.ensureAgentWorkspace()
	s, err := term.StartSession(term.SessionConfig{
		ID:            1,
		Name:          "Claude Code",
		Command:       testSleepCommand(),
		WorkDir:       dir,
		IsAgent:       true,
		Width:         80,
		Height:        20,
		IdleThreshold: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	av.sessions = []*term.Session{s}

	// Wait past IdleThreshold so the session becomes StatusWaiting.
	time.Sleep(180 * time.Millisecond)

	// Even while in Editor tab (wsEditor), the top workspace bar shows the waiting indicator!
	m.workspace = wsEditor
	bar := ansi.Strip(m.renderWorkspaceBar())
	if !strings.Contains(bar, "3 Agents (1 · 1!)") {
		t.Fatalf("expected waiting indicator '3 Agents (1 · 1!)' in workspace bar, got: %q", bar)
	}

	// Pressing Ctrl+Q while an agent is alive opens the Active Agents Running confirm modal.
	next, _ := m.Update(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.agentView.confirm == nil || m.agentView.confirm.kind != "quit" {
		t.Fatalf("expected quit confirmation modal when active agent is running")
	}
	if !strings.Contains(ansi.Strip(m.render()), "Active Agents Running") {
		t.Fatalf("expected 'Active Agents Running' modal in rendered view")
	}
}

func TestTwoStageQuitOrderUnsavedThenRunningAgents(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sleep test runs on Unix")
	}
	m, dir := newTestModel(t, map[string]string{"dirty.go": "package main\n"})
	defer m.Close()
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 26})
	m = openFile(t, m, dir, "dirty.go")

	// Make buffer dirty AND start a running background agent session.
	m = typeText(t, m, "// unsaved edit\n")
	m.launchAgentSession("Sleeper", "shell", []string{"/bin/sh", "-c", "sleep 30"}, true)
	m.workspace = wsEditor

	// 1) First Ctrl+Q shows ONLY Stage 1 (Unsaved Changes), not Active Agents Running.
	m = press(t, m, "ctrl+q")
	if !m.quitArmed || m.quitAgentsConfirmOpen() {
		t.Fatalf("expected stage 1 only: quitArmed=%v agentsConfirm=%v", m.quitArmed, m.quitAgentsConfirmOpen())
	}
	v1 := viewText(m)
	if !strings.Contains(v1, "Unsaved Changes") || strings.Contains(v1, "Active Agents Running") {
		t.Fatalf("expected only Unsaved Changes modal in stage 1:\n%s", v1)
	}

	// 2) Choosing Ctrl+Q (discard & quit) clears Stage 1 and advances cleanly to Stage 2 (Active Agents Running).
	m = press(t, m, "ctrl+q")
	if m.quitArmed || !m.quitAgentsConfirmOpen() {
		t.Fatalf("expected stage 2 only: quitArmed=%v agentsConfirm=%v", m.quitArmed, m.quitAgentsConfirmOpen())
	}
	if m.workspace != wsEditor {
		t.Fatalf("expected to stay in wsEditor during stage 2 confirmation, got %v", m.workspace)
	}
	v2 := viewText(m)
	if !strings.Contains(v2, "Active Agents Running") || strings.Contains(v2, "Unsaved Changes") {
		t.Fatalf("expected only Active Agents Running modal in stage 2:\n%s", v2)
	}

	// 3) Pressing Esc in Stage 2 stays in editor and resets the cycle completely.
	m = press(t, m, "esc")
	if m.quitArmed || m.quitAgentsConfirmOpen() {
		t.Fatalf("expected both quit modals cleared on Esc: quitArmed=%v agentsConfirm=%v", m.quitArmed, m.quitAgentsConfirmOpen())
	}

	// 4) Next Ctrl+Q restarts cleanly from Stage 1 (Unsaved Changes first!).
	m = press(t, m, "ctrl+q")
	if !m.quitArmed || m.quitAgentsConfirmOpen() {
		t.Fatalf("expected cycle to restart at stage 1: quitArmed=%v agentsConfirm=%v", m.quitArmed, m.quitAgentsConfirmOpen())
	}

	// 5) Ctrl+Q -> Stage 2 -> y stops running processes and exits (tea.QuitMsg).
	m = press(t, m, "ctrl+q")
	if !m.quitAgentsConfirmOpen() {
		t.Fatal("expected stage 2 before confirming stop & quit")
	}
	next, cmd := m.Update(key("y"))
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected quit cmd after confirming stop of running processes")
	}
	if _, isQuit := cmd().(tea.QuitMsg); !isQuit {
		t.Fatalf("expected tea.QuitMsg after confirming stage 2 quit")
	}
}

func TestLightThemeNoUnstyledResetGapsInAgentsAndGit(t *testing.T) {
	dir := t.TempDir()
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.width, m.height = 100, 26
	m.arkaw = arkaw.NewWithInhibitor(arkaw.ModeOff, &stubArkawInhibitor{})
	defer func() {
		m.Close()
		applyTheme(theme.Default())
	}()

	m.setTheme(theme.MangoSunlitParchment)

	// Agents empty view + right sidebar ("SESSIONS  n new" header + bottom hint).
	m.workspace = wsAgents
	av := m.ensureAgentWorkspace()
	sbLines := m.renderAgentSidebar(av, 20, 26, time.Now())
	if !strings.HasPrefix(sbLines[0], "\x1b[") {
		t.Fatalf("expected Light theme ANSI background on sidebar header, got %q", sbLines[0])
	}
	// After any reset inside sidebar header, the next bytes must re-open ANSI styling, not bare text.
	if idx := strings.Index(sbLines[0], "n new"); idx < 0 {
		t.Fatalf("expected 'n new' in sidebar header, got %q", ansi.Strip(sbLines[0]))
	} else if !strings.Contains(sbLines[0][:idx], "48;") {
		t.Fatalf("expected explicit 48; background before 'n new' in Light theme, got %q", sbLines[0])
	}

	// Git workspace footer must also carry explicit theme background across all segments.
	m.gitRoot = dir
	m.gitStatus.Branch = "main"
	gitLines := m.renderGitWorkspace(20, 100)
	footer := gitLines[len(gitLines)-1]
	if !strings.Contains(footer, "48;") {
		t.Fatalf("expected explicit 48; background in Git footer, got %q", footer)
	}
	if strings.Contains(footer, "\x1b[m ") || strings.Contains(footer, "\x1b[0m ") {
		t.Fatalf("found un-backgrounded space after ANSI reset in Git footer: %q", footer)
	}
}

func TestAgentTerminalViewCursor(t *testing.T) {
	dir := t.TempDir()
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.width, m.height = 110, 30
	m.arkaw = arkaw.NewWithInhibitor(arkaw.ModeOff, &stubArkawInhibitor{})
	defer func() { m.Close() }()

	m.workspace = wsAgents
	m.launchAgentSession("Shell", "shell", testSleepCommand(), false)

	// Wait briefly for the shell command to emit output so the cursor advances.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(ansi.Strip(strings.Join(m.agentView.activeSession().Render(0), "\n")), "ready") ||
			strings.Contains(ansi.Strip(strings.Join(m.agentView.activeSession().Render(0), "\n")), "MANGO_AGENT_READY") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Focused on live terminal: View().Cursor must be positioned inside the terminal pane.
	cur := m.View().Cursor
	if cur == nil {
		t.Fatal("expected non-nil View().Cursor when focused on live terminal session")
	}
	wantY := m.workspaceBarHeight() + 1 + m.agentView.activeSession().Cursor().Y
	if cur.Y != wantY {
		t.Fatalf("View().Cursor.Y = %d, want %d", cur.Y, wantY)
	}

	// Scrolled up into scrollback: cursor must be hidden.
	s := m.agentView.activeSession()
	m.agentView.scrollOffsets[s.ID] = 3
	if m.View().Cursor != nil {
		t.Fatal("expected nil View().Cursor while scrolled up in scrollback")
	}
	m.agentView.scrollOffsets[s.ID] = 0

	// Modal overlay open (Ctrl+K which-key): cursor must be hidden.
	m.chordArmed = true
	if m.View().Cursor != nil {
		t.Fatal("expected nil View().Cursor while Ctrl+K which-key is open")
	}
	m.chordArmed = false

	// Focus in sidebar: cursor must be hidden.
	m.agentView.focus = agentFocusSidebar
	if m.View().Cursor != nil {
		t.Fatal("expected nil View().Cursor when focus is on sidebar")
	}
	m.agentView.focus = agentFocusTerminal

	// Switched back to Editor workspace: cursor must be hidden.
	m.workspace = wsEditor
	if m.View().Cursor != nil {
		t.Fatal("expected nil View().Cursor in Editor workspace")
	}
}

func TestAgentMouseSelectCopyAndPaste(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"main.go": "original\n"})
	m = openFile(t, m, dir, "main.go")
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	m.clip = &fakeClipboard{}
	m.workspace = wsAgents
	defer m.Close()

	// Launch a command that echoes output and stays alive briefly to accept input.
	var cmd []string
	if runtime.GOOS == "windows" {
		cmd = []string{"cmd.exe", "/k", "echo SELECT_ME_NOW"}
	} else {
		cmd = []string{"sh", "-c", "printf 'SELECT_ME_NOW\\n'; cat"}
	}
	m.launchAgentSession("test-term", "custom", cmd, false)
	s := m.agentView.activeSession()
	defer func() {
		m.Close()
		if s != nil {
			select {
			case <-s.Done():
			case <-time.After(3 * time.Second):
			}
		}
	}()

	// Wait for SELECT_ME_NOW to appear and locate its actual (row, col) in the
	// terminal viewport (Windows ConPTY does not always start output at row 0, col 0).
	foundRow, foundCol := -1, -1
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		for r, line := range s.Render(0) {
			plain := ansi.Strip(line)
			if c := strings.Index(plain, "SELECT_ME_NOW"); c >= 0 {
				foundRow, foundCol = r, c
				break
			}
		}
		if foundRow >= 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if foundRow < 0 {
		t.Fatalf("terminal never displayed SELECT_ME_NOW:\n%s", viewText(m))
	}

	termRowY := m.workspaceBarHeight() + 1 + foundRow
	// Drag-select "SELECT_ME_NOW".
	m = update(t, m, tea.MouseClickMsg{X: foundCol, Y: termRowY, Button: tea.MouseLeft})
	m = update(t, m, tea.MouseMotionMsg{X: foundCol + len("SELECT_ME_NOW") - 1, Y: termRowY, Button: tea.MouseLeft})
	m = update(t, m, tea.MouseReleaseMsg{X: foundCol + len("SELECT_ME_NOW") - 1, Y: termRowY, Button: tea.MouseLeft})

	if !m.agentView.hasTermSel(m.agentView.activeSession()) {
		t.Fatal("expected active terminal selection after mouse drag")
	}
	if !strings.Contains(viewText(m), "selected · Ctrl+C / Right-click copy") {
		t.Fatalf("expected selection hint in terminal header:\n%s", viewText(m))
	}

	// Ctrl+C copies the selection and clears it without terminating the session.
	m = press(t, m, "ctrl+c")
	if m.localClip != "SELECT_ME_NOW" {
		t.Fatalf("localClip = %q, want %q", m.localClip, "SELECT_ME_NOW")
	}
	if m.agentView.hasTermSel(m.agentView.activeSession()) {
		t.Fatal("expected selection cleared after Ctrl+C copy")
	}

	// Drag-select again and right-click to copy.
	m = update(t, m, tea.MouseClickMsg{X: foundCol, Y: termRowY, Button: tea.MouseLeft})
	m = update(t, m, tea.MouseMotionMsg{X: foundCol + len("SELECT") - 1, Y: termRowY, Button: tea.MouseLeft})
	m = update(t, m, tea.MouseReleaseMsg{X: foundCol + len("SELECT") - 1, Y: termRowY, Button: tea.MouseLeft})
	m = update(t, m, tea.MouseClickMsg{X: foundCol + 2, Y: termRowY, Button: tea.MouseRight})
	if m.localClip != "SELECT" {
		t.Fatalf("right-click copy = %q, want %q", m.localClip, "SELECT")
	}

	// Bracketed paste (tea.PasteMsg) in Agents workspace must NOT leak into hidden editor buffer,
	// and must deliver pasted text into the terminal PTY.
	m = update(t, m, tea.PasteMsg{Content: "PASTED_IN_TERM\r"})
	if m.buf.Text() != "original\n" {
		t.Fatalf("PasteMsg in Agents leaked into hidden editor buffer: %q", m.buf.Text())
	}
	if runtime.GOOS != "windows" {
		deadline = time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if strings.Contains(viewText(m), "PASTED_IN_TERM") {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !strings.Contains(viewText(m), "PASTED_IN_TERM") {
			t.Fatalf("expected pasted text echoed in terminal:\n%s", viewText(m))
		}
	}
}
