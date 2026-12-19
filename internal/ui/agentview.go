package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/term"
)

// agentFocus tracks whether keystrokes in the Agents & Terminals tab go into
// the active embedded terminal or control the right-hand session sidebar.
type agentFocus int

const (
	agentFocusTerminal agentFocus = iota
	agentFocusSidebar
)

// agentEventMsg notifies Bubble Tea that one or more embedded PTY sessions
// produced output or exited.
type agentEventMsg struct{}

// agentTickMsg runs every second while at least one session exists so elapsed
// timers, Running->Waiting transitions, and ARKAW auto-mode stay up to date.
type agentTickMsg struct{}

type agentLauncherModal struct {
	presets     []term.Preset
	sel         int
	customInput *renameBox // non-nil when entering a custom command
}

type agentConfirmModal struct {
	kind      string // "stop" or "quit"
	sessionID int
	name      string
	count     int
}

type termPos struct {
	Row int // 0-based row inside terminal viewport
	Col int // 0-based column inside terminal viewport
}

type agentWorkspace struct {
	sessions       []*term.Session
	sel            int
	scrollOffsets  map[int]int // sessionID -> scrollback offset
	focus          agentFocus
	sidebarVisible bool
	nextID         int

	// Mouse drag selection inside the active terminal viewport.
	selSessionID int
	selScrollOff int
	selActive    bool
	selDragging  bool
	selAnchor    termPos
	selCur       termPos

	notifyCh  chan struct{}
	listening bool
	ticking   bool

	presets  []term.Preset
	launcher *agentLauncherModal
	confirm  *agentConfirmModal
	rename   *renameBox
	picker   *tabPicker // Ctrl+K Tab session switcher popup (matches Editor's tabPicker)
}

func (a *agentWorkspace) clearTermSel() {
	if a == nil {
		return
	}
	a.selActive = false
	a.selDragging = false
}

func (a *agentWorkspace) hasTermSel(s *term.Session) bool {
	if a == nil || !a.selActive || s == nil {
		return false
	}
	return a.selSessionID == s.ID && a.selScrollOff == a.scrollOffsets[s.ID] && a.selAnchor != a.selCur
}

func (a *agentWorkspace) termSelBounds() (start, end termPos) {
	start, end = a.selAnchor, a.selCur
	if start.Row > end.Row || (start.Row == end.Row && start.Col > end.Col) {
		start, end = end, start
	}
	return start, end
}

var (
	agentRunningStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("114")).Bold(true)
	agentWaitingStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true)
	agentExitedStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	agentFailedStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true)
	agentHdrBarStyle  = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("250"))
	agentFocusBadge   = lipgloss.NewStyle().Background(lipgloss.Color("215")).Foreground(lipgloss.Color("234")).Bold(true)
	agentNavBadge     = lipgloss.NewStyle().Background(lipgloss.Color("238")).Foreground(lipgloss.Color("252")).Bold(true)
	wsWaitingStyle    = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("214")).Bold(true)
)

func newAgentWorkspace() *agentWorkspace {
	return &agentWorkspace{
		scrollOffsets:  make(map[int]int),
		focus:          agentFocusSidebar,
		sidebarVisible: true,
		nextID:         1,
		notifyCh:       make(chan struct{}, 1),
		presets:        term.DetectPresets(),
	}
}

func waitAgentEvent(ch <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		<-ch
		// Coalesce bursty PTY output to ~30fps so Bubble Tea stays responsive.
		time.Sleep(33 * time.Millisecond)
		select {
		case <-ch:
		default:
		}
		return agentEventMsg{}
	}
}

func scheduleAgentTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return agentTickMsg{}
	})
}

func (a *agentWorkspace) activeSession() *term.Session {
	if a == nil || len(a.sessions) == 0 {
		return nil
	}
	if a.sel < 0 {
		a.sel = 0
	}
	if a.sel >= len(a.sessions) {
		a.sel = len(a.sessions) - 1
	}
	return a.sessions[a.sel]
}

// counts returns (totalLive, runningAgents, waitingCount).
func (a *agentWorkspace) counts(now time.Time) (live int, runningAgents int, waiting int) {
	if a == nil {
		return 0, 0, 0
	}
	for _, s := range a.sessions {
		st := s.Status(now)
		switch st {
		case term.StatusRunning:
			live++
			if s.IsAgent {
				runningAgents++
			}
		case term.StatusWaiting:
			live++
			waiting++
		}
	}
	return live, runningAgents, waiting
}

func (a *agentWorkspace) stopAll() {
	if a == nil {
		return
	}
	for _, s := range a.sessions {
		s.Stop()
	}
	a.sessions = nil
	a.sel = 0
}

func (m *Model) ensureAgentWorkspace() *agentWorkspace {
	if m.agentView == nil {
		m.agentView = newAgentWorkspace()
	}
	return m.agentView
}

func (m Model) agentSidebarWidth(totalW int) int {
	if m.agentView == nil || !m.agentView.sidebarVisible || totalW < 52 {
		return 0
	}
	w := m.cfg.FileTreeWidth
	if w < 22 {
		w = 24
	}
	if w > 30 {
		w = 30
	}
	if maxW := totalW / 3; w > maxW {
		w = max(20, maxW)
	}
	return w
}

func (m Model) agentTermDims() (w, h int) {
	totalW := max(10, m.width)
	bodyH := max(5, m.bodyHeight())
	sbW := m.agentSidebarWidth(totalW)
	termW := totalW
	if sbW > 0 {
		termW = max(10, totalW-sbW-1)
	}
	termH := max(4, bodyH-1) // 1 line for terminal pane header
	return termW, termH
}

func (m *Model) resizeAgentSessions() {
	if m.agentView == nil {
		return
	}
	w, h := m.agentTermDims()
	for _, s := range m.agentView.sessions {
		s.Resize(w, h)
	}
}

func (m *Model) syncArkawWithAgents() {
	if m.arkaw == nil {
		return
	}
	_, runningAgents, _ := m.agentView.counts(time.Now())
	_ = m.arkaw.SetActiveAgents(runningAgents, time.Now())
}

func (m *Model) launchAgentSession(name, presetID string, cmd []string, isAgent bool) tea.Cmd {
	av := m.ensureAgentWorkspace()
	w, h := m.agentTermDims()
	id := av.nextID
	av.nextID++
	if strings.TrimSpace(name) == "" && len(cmd) > 0 {
		name = cmd[0]
	}

	s, err := term.StartSession(term.SessionConfig{
		ID:       id,
		Name:     name,
		PresetID: presetID,
		Command:  cmd,
		WorkDir:  m.root,
		IsAgent:  isAgent,
		Width:    w,
		Height:   h,
		Theme:    termThemeFromPalette(activeTheme),
		OnUpdate: func() {
			select {
			case av.notifyCh <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		m.status = fmt.Sprintf("launch failed: %v", err)
		return nil
	}

	av.sessions = append(av.sessions, s)
	av.sel = len(av.sessions) - 1
	av.focus = agentFocusTerminal
	av.launcher = nil
	m.status = fmt.Sprintf("started %s", name)
	m.syncArkawWithAgents()

	var cmds []tea.Cmd
	if !av.listening {
		av.listening = true
		cmds = append(cmds, waitAgentEvent(av.notifyCh))
	}
	if !av.ticking {
		av.ticking = true
		cmds = append(cmds, scheduleAgentTick())
	}
	return tea.Batch(cmds...)
}

func (m *Model) openAgentLauncher() {
	av := m.ensureAgentWorkspace()
	av.presets = term.DetectPresets()
	av.launcher = &agentLauncherModal{
		presets: av.presets,
		sel:     0,
	}
}

func (m *Model) handleAgentKey(k tea.KeyPressMsg) tea.Cmd {
	av := m.ensureAgentWorkspace()
	stroke := k.Keystroke()

	// Active modal overlays take priority.
	if av.confirm != nil {
		return m.handleAgentConfirmKey(stroke)
	}
	if av.rename != nil {
		submit, cancel := av.rename.key(stroke, k.Text)
		if cancel {
			av.rename = nil
			return nil
		}
		if submit {
			if s := av.activeSession(); s != nil {
				if name := strings.TrimSpace(string(av.rename.text)); name != "" {
					s.SetName(name)
					m.status = "renamed session to " + name
				}
			}
			av.rename = nil
		}
		return nil
	}
	if av.launcher != nil {
		return m.handleAgentLauncherKey(stroke, k.Text)
	}
	if av.picker != nil {
		m.handleAgentPickerKey(stroke, k.Text)
		return nil
	}

	// If Ctrl+K Which-Key is armed in Agents workspace, dispatch the chord key.
	if m.chordArmed {
		return m.handleAgentChordKey(stroke, k.Text)
	}

	// Global workspace switching, Ctrl+K Which-Key, and Ctrl+\ focus toggle
	// work in BOTH Terminal Focus and Sidebar/Nav modes.
	switch stroke {
	case "alt+1":
		return m.switchWorkspace(wsEditor)
	case "alt+2":
		return m.switchWorkspace(wsGit)
	case "alt+3":
		return m.switchWorkspace(wsAgents)
	case "ctrl+k":
		m.chordArmed = true
		m.status = chordWaiting
		return nil
	case "ctrl+\\":
		av.clearTermSel()
		if len(av.sessions) == 0 {
			av.focus = agentFocusSidebar
			return nil
		}
		if av.focus == agentFocusTerminal {
			av.focus = agentFocusSidebar
		} else {
			av.focus = agentFocusTerminal
		}
		return nil
	case "ctrl+shift+c":
		if av.hasTermSel(av.activeSession()) {
			return m.copyAgentSelection()
		}
		return nil
	case "ctrl+shift+v":
		if len(av.sessions) > 0 {
			return m.pasteIntoAgent()
		}
		return nil
	}

	// Empty state quick-launch hotkeys when no sessions exist yet.
	if len(av.sessions) == 0 {
		switch stroke {
		case "n":
			m.openAgentLauncher()
			return nil
		case "c":
			m.openAgentLauncher()
			av.launcher.customInput = newRenameBox("")
			return nil
		case "w":
			m.cycleArkawMode()
			return nil
		case "ctrl+q":
			return m.requestQuit()
		}
		if len(k.Text) == 1 && k.Text[0] >= '1' && k.Text[0] <= '9' {
			idx := int(k.Text[0] - '1')
			installed := installedPresets(av.presets)
			if idx >= 0 && idx < len(installed) {
				p := installed[idx]
				return m.launchAgentSession(p.Name, p.ID, p.Command(), p.IsAgent)
			}
		}
		return nil
	}

	// Terminal Focus mode: copy active mouse selection on Ctrl+C / clear on Esc;
	// forward every other key directly to the active PTY.
	if av.focus == agentFocusTerminal {
		s := av.activeSession()
		if s == nil {
			av.focus = agentFocusSidebar
			return nil
		}
		if stroke == "ctrl+c" && av.hasTermSel(s) {
			return m.copyAgentSelection()
		}
		if stroke == "esc" && av.hasTermSel(s) {
			av.clearTermSel()
			return nil
		}
		av.clearTermSel()
		// Snap back to live bottom on any input.
		av.scrollOffsets[s.ID] = 0
		if data := term.EncodeKey(k); len(data) > 0 {
			_ = s.WriteInput(data)
			m.syncArkawWithAgents()
		}
		return nil
	}

	// Sidebar / Nav mode shortcuts.
	switch stroke {
	case "ctrl+c", "y":
		if av.hasTermSel(av.activeSession()) {
			return m.copyAgentSelection()
		}
		return nil
	case "esc":
		if av.hasTermSel(av.activeSession()) {
			av.clearTermSel()
		}
		return nil
	case "ctrl+q":
		return m.requestQuit()
	case "up", "k":
		if av.sel > 0 {
			av.sel--
		}
		return nil
	case "down", "j":
		if av.sel < len(av.sessions)-1 {
			av.sel++
		}
		return nil
	case "enter":
		if av.activeSession() != nil {
			av.focus = agentFocusTerminal
		}
		return nil
	case "n":
		m.openAgentLauncher()
		return nil
	case "tab":
		m.openAgentPicker()
		return nil
	case "b":
		av.sidebarVisible = !av.sidebarVisible
		m.resizeAgentSessions()
		return nil
	case "w":
		m.cycleArkawMode()
		return nil
	case "R":
		if s := av.activeSession(); s != nil {
			av.rename = newRenameBox(s.Name())
		}
		return nil
	case "r":
		if s := av.activeSession(); s != nil {
			st := s.Status(time.Now())
			if st == term.StatusExited || st == term.StatusFailed {
				name, pid, cmd, isAgent := s.Name(), s.PresetID, s.Command, s.IsAgent
				m.removeAgentSession(av.sel)
				return m.launchAgentSession(name, pid, cmd, isAgent)
			}
			m.status = "session is still running (stop with x first)"
		}
		return nil
	case "x":
		if s := av.activeSession(); s != nil {
			st := s.Status(time.Now())
			if st == term.StatusExited || st == term.StatusFailed {
				m.removeAgentSession(av.sel)
				m.status = "removed " + s.Name()
				return nil
			}
			av.confirm = &agentConfirmModal{
				kind:      "stop",
				sessionID: s.ID,
				name:      s.Name(),
			}
		}
		return nil
	case "pgup":
		if s := av.activeSession(); s != nil {
			maxOff := s.ScrollbackLen()
			off := av.scrollOffsets[s.ID] + 10
			if off > maxOff {
				off = maxOff
			}
			av.scrollOffsets[s.ID] = off
		}
		return nil
	case "pgdown":
		if s := av.activeSession(); s != nil {
			off := av.scrollOffsets[s.ID] - 10
			if off < 0 {
				off = 0
			}
			av.scrollOffsets[s.ID] = off
		}
		return nil
	case "end":
		if s := av.activeSession(); s != nil {
			av.scrollOffsets[s.ID] = 0
		}
		return nil
	case "s":
		// Escape hatch: send literal Ctrl+\ (0x1c) to active PTY.
		if s := av.activeSession(); s != nil {
			_ = s.WriteInput([]byte{0x1c})
			m.status = "sent Ctrl+\\ to " + s.Name()
		}
		return nil
	}
	return nil
}

func (m *Model) removeAgentSession(idx int) {
	av := m.agentView
	if av == nil || idx < 0 || idx >= len(av.sessions) {
		return
	}
	s := av.sessions[idx]
	s.Stop()
	delete(av.scrollOffsets, s.ID)
	av.sessions = append(av.sessions[:idx], av.sessions[idx+1:]...)
	if av.sel >= len(av.sessions) {
		av.sel = max(0, len(av.sessions)-1)
	}
	if len(av.sessions) == 0 {
		av.focus = agentFocusSidebar
	}
	m.syncArkawWithAgents()
}

func (m *Model) handleAgentConfirmKey(stroke string) tea.Cmd {
	av := m.agentView
	if av == nil || av.confirm == nil {
		return nil
	}
	c := av.confirm
	switch stroke {
	case "y", "Y", "enter":
		av.confirm = nil
		if c.kind == "quit" {
			m.Close()
			return m.quitCmd()
		}
		for i, s := range av.sessions {
			if s.ID == c.sessionID {
				m.removeAgentSession(i)
				m.status = "stopped " + c.name
				break
			}
		}
		return nil
	case "n", "N", "esc":
		av.confirm = nil
		return nil
	}
	return nil
}

func (m *Model) handleAgentLauncherKey(stroke, text string) tea.Cmd {
	av := m.agentView
	if av == nil || av.launcher == nil {
		return nil
	}
	l := av.launcher
	if l.customInput != nil {
		submit, cancel := l.customInput.key(stroke, text)
		if cancel {
			l.customInput = nil
			return nil
		}
		if submit {
			argv := term.ParseCustomCommand(string(l.customInput.text))
			if len(argv) == 0 {
				m.status = "empty command"
				return nil
			}
			l.customInput = nil
			return m.launchAgentSession(argv[0], "custom", argv, true)
		}
		return nil
	}

	total := len(l.presets) + 1 // +1 for "Custom command…"
	switch stroke {
	case "esc", "q":
		av.launcher = nil
		return nil
	case "up", "k":
		if l.sel > 0 {
			l.sel--
		}
		return nil
	case "down", "j":
		if l.sel < total-1 {
			l.sel++
		}
		return nil
	case "c":
		l.customInput = newRenameBox("")
		return nil
	case "enter":
		if l.sel == len(l.presets) {
			l.customInput = newRenameBox("")
			return nil
		}
		p := l.presets[l.sel]
		if !p.Installed {
			m.status = fmt.Sprintf("%s (%s) not found on PATH", p.Name, p.Binary)
			return nil
		}
		return m.launchAgentSession(p.Name, p.ID, p.Command(), p.IsAgent)
	}
	return nil
}

// requestQuit guards against unsaved editor tabs and running agent sessions.
func (m *Model) requestQuit() tea.Cmd {
	if m.dirtyCount() > 0 && !m.quitArmed {
		m.quitArmed = true
		m.status = fmt.Sprintf("%d unsaved files: Ctrl+Q again to quit, Ctrl+S to save", m.dirtyCount())
		return nil
	}
	live, _, _ := m.agentView.counts(time.Now())
	if live > 0 {
		av := m.ensureAgentWorkspace()
		av.confirm = &agentConfirmModal{
			kind:  "quit",
			count: live,
		}
		m.workspace = wsAgents
		return nil
	}
	m.Close()
	return m.quitCmd()
}

func installedPresets(all []term.Preset) []term.Preset {
	var out []term.Preset
	for _, p := range all {
		if p.Installed {
			out = append(out, p)
		}
	}
	return out
}

func formatElapsed(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm%02d", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh%02d", int(d.Hours()), int(d.Minutes())%60)
}

// renderAgentWorkspace renders the full-bleed Agents & Terminals tab:
// Terminal Pane on the LEFT, Session Sidebar (filetree-style) on the RIGHT.
func (m Model) renderAgentWorkspace(h, w int) []string {
	av := m.agentView
	if av == nil {
		av = newAgentWorkspace()
	}
	now := time.Now()
	sbW := m.agentSidebarWidth(w)
	termW := w
	if sbW > 0 {
		termW = max(10, w-sbW-1)
	}

	var leftLines []string
	if len(av.sessions) == 0 {
		leftLines = m.renderAgentEmpty(av, h, termW)
	} else {
		leftLines = m.renderAgentTerminalPane(av, h, termW, now)
	}

	var out []string
	if sbW > 0 {
		rightLines := m.renderAgentSidebar(av, h, sbW, now)
		sep := separatorStyle.Render("│")
		out = make([]string, h)
		for i := 0; i < h; i++ {
			l := leftLines[i]
			if lipgloss.Width(l) != termW {
				l = padRightBg(l, termW, editorBgStyle)
			}
			r := rightLines[i]
			if lipgloss.Width(r) != sbW {
				r = padRightBg(r, sbW, treeItemStyle)
			}
			out[i] = l + sep + r
		}
	} else {
		out = make([]string, h)
		for i := 0; i < h; i++ {
			l := leftLines[i]
			if lipgloss.Width(l) != w {
				l = padRightBg(l, w, editorBgStyle)
			}
			out[i] = l
		}
	}

	// Modal overlays on top of the full workspace area.
	if av.launcher != nil {
		out = m.overlayAgentLauncher(out, w, av.launcher)
	}
	if av.rename != nil {
		out = m.overlayAgentRename(out, w, "Rename Session", av.rename)
	}
	if av.confirm != nil {
		out = m.overlayAgentConfirm(out, w, av.confirm)
	}
	if av.picker != nil {
		out = m.overlayAgentPicker(out, w, now)
	}
	if m.chordArmed {
		out = m.overlayAgentWhichKey(out, w)
	}
	return out
}

// agentCursor returns the hardware terminal cursor for the active embedded PTY
// session when the Agents & Terminals workspace is focused on the terminal pane
// and no modal or scrollback offset obscures the live cursor.
func (m Model) agentCursor() *tea.Cursor {
	if m.workspace != wsAgents || m.agentView == nil {
		return nil
	}
	av := m.agentView
	if av.focus != agentFocusTerminal {
		return nil
	}
	if av.launcher != nil || av.rename != nil || av.confirm != nil || av.picker != nil ||
		m.chordArmed || m.helpOpen || m.themePick != nil || m.quitArmed ||
		av.selDragging || av.hasTermSel(av.activeSession()) {
		return nil
	}
	s := av.activeSession()
	if s == nil {
		return nil
	}
	if av.scrollOffsets[s.ID] > 0 {
		return nil
	}
	cur := s.Cursor()
	if !cur.Visible {
		return nil
	}

	w := max(1, m.width)
	sbW := m.agentSidebarWidth(w)
	termW := w
	if sbW > 0 {
		termW = max(10, w-sbW-1)
	}
	termH := max(1, m.bodyHeight()-1)
	if cur.Y < 0 || cur.Y >= termH {
		return nil
	}
	x := max(0, min(cur.X, min(termW, w)-1))
	y := m.workspaceBarHeight() + 1 + cur.Y

	c := tea.NewCursor(x, y)
	c.Shape = cur.Shape
	c.Blink = cur.Blink
	c.Color = cur.Color
	return c
}

func (m *Model) openAgentPicker() {
	av := m.ensureAgentWorkspace()
	if len(av.sessions) == 0 {
		m.status = "no open sessions (press n to launch)"
		return
	}
	// Preselect the next session so Ctrl+K Tab -> Enter quickly flips sessions.
	sel := 0
	if len(av.sessions) > 1 {
		sel = (av.sel + 1) % len(av.sessions)
	}
	top := 0
	if sel >= tabPickerMaxRows {
		top = sel - tabPickerMaxRows + 1
	}
	av.picker = &tabPicker{sel: sel, top: top}
}

func (m *Model) handleAgentPickerKey(stroke, text string) {
	av := m.agentView
	if av == nil || av.picker == nil {
		return
	}
	tp := av.picker
	n := len(av.sessions)
	if n == 0 {
		av.picker = nil
		return
	}
	switch {
	case stroke == "esc":
		av.picker = nil
		return
	case stroke == "enter":
		idx := tp.sel
		av.picker = nil
		if idx >= 0 && idx < len(av.sessions) {
			av.sel = idx
			av.focus = agentFocusTerminal
		}
		return
	case stroke == "down" || stroke == "j" || stroke == "tab" || stroke == "ctrl+n":
		tp.sel = (tp.sel + 1) % n
	case stroke == "up" || stroke == "k" || stroke == "shift+tab" || stroke == "ctrl+p":
		tp.sel = (tp.sel - 1 + n) % n
	case stroke == "home":
		tp.sel = 0
	case stroke == "end":
		tp.sel = n - 1
	default:
		hk := stroke
		if len(text) == 1 {
			hk = text
		}
		if len(hk) == 1 && hk[0] >= '1' && hk[0] <= '9' {
			idx := int(hk[0] - '1')
			if idx < n {
				av.picker = nil
				av.sel = idx
				av.focus = agentFocusTerminal
				return
			}
		}
	}
	if tp.sel < tp.top {
		tp.top = tp.sel
	}
	if tp.sel >= tp.top+tabPickerMaxRows {
		tp.top = tp.sel - tabPickerMaxRows + 1
	}
}

func (m Model) overlayAgentPicker(lines []string, w int, now time.Time) []string {
	av := m.agentView
	if av == nil || av.picker == nil || len(av.sessions) == 0 || w < 20 || len(lines) < 5 {
		return lines
	}
	tp := av.picker
	boxW := min(max(36, w-10), 66)
	inner := boxW - 2
	title := fmt.Sprintf(" Sessions (%d) ", len(av.sessions))
	foot := " ↑/↓ · Tab · 1-9 · Enter switch · Esc cancel "

	rowsCount := min(len(av.sessions), min(tabPickerMaxRows, max(1, len(lines)-2)))
	top := max(0, min(tp.top, len(av.sessions)-rowsCount))

	body := make([]string, 0, rowsCount)
	for i := 0; i < rowsCount; i++ {
		idx := top + i
		s := av.sessions[idx]
		st := s.Status(now)

		hk := "  "
		if idx < 9 {
			hk = fmt.Sprintf("%d ", idx+1)
		}
		var icon, tag string
		var iconStyle lipgloss.Style
		switch st {
		case term.StatusRunning:
			icon = "●"
			iconStyle = agentRunningStyle
			tag = "running " + formatElapsed(s.Elapsed(now))
		case term.StatusWaiting:
			icon = "◉"
			iconStyle = agentWaitingStyle
			tag = "waiting!"
		case term.StatusExited:
			icon = "✓"
			iconStyle = agentExitedStyle
			tag = "exited"
		case term.StatusFailed:
			icon = "✗"
			iconStyle = agentFailedStyle
			tag = fmt.Sprintf("failed (%d)", s.ExitCode())
		}
		activeMark := " "
		if idx == av.sel {
			activeMark = "*"
		}

		nameMax := max(6, inner-len(tag)-9)
		name := ansi.Truncate(s.Name(), nameMax, "…")
		pad := max(1, inner-len(hk)-len(activeMark)-lipgloss.Width(name)-len(tag)-5)

		if idx == tp.sel {
			row := fmt.Sprintf(" %s%s %s %s%s%s ", hk, activeMark, icon, name, strings.Repeat(" ", pad), tag)
			body = append(body, pickSelStyle.Render(padRight(ansi.Truncate(row, inner, ""), inner)))
		} else {
			tagStr := gitContextStyle.Render(tag)
			if st == term.StatusWaiting {
				tagStr = agentWaitingStyle.Render(tag)
			}
			row := " " + wkKeyStyle.Render(hk) + gitContextStyle.Render(activeMark+" ") +
				iconStyle.Render(icon) + " " + name + strings.Repeat(" ", pad) + tagStr + " "
			body = append(body, boxFill(ansi.Truncate(row, inner, ""), inner))
		}
	}
	return overlayCenteredModal(lines, w, title, foot, body, boxW)
}

func (m *Model) handleAgentChordKey(stroke, text string) tea.Cmd {
	av := m.ensureAgentWorkspace()
	m.chordArmed = false
	m.status = ""

	key := stroke
	if len(text) == 1 && stroke == "shift+"+strings.ToLower(text) {
		key = text
	}

	switch key {
	case "esc":
		return nil
	case "ctrl+k":
		// Send literal Ctrl+K (0x0b) to the active PTY.
		if s := av.activeSession(); s != nil {
			_ = s.WriteInput([]byte{0x0b})
			av.focus = agentFocusTerminal
		}
		return nil
	case "tab":
		m.openAgentPicker()
		return nil
	case "b":
		if !av.sidebarVisible {
			av.sidebarVisible = true
			m.resizeAgentSessions()
			av.focus = agentFocusSidebar
		} else if av.focus == agentFocusSidebar && len(av.sessions) > 0 {
			av.focus = agentFocusTerminal
		} else {
			av.focus = agentFocusSidebar
		}
		return nil
	case "B":
		av.sidebarVisible = !av.sidebarVisible
		if !av.sidebarVisible && len(av.sessions) > 0 {
			av.focus = agentFocusTerminal
		}
		m.resizeAgentSessions()
		return nil
	case "n":
		m.openAgentLauncher()
		return nil
	case "x":
		if s := av.activeSession(); s != nil {
			st := s.Status(time.Now())
			if st == term.StatusExited || st == term.StatusFailed {
				m.removeAgentSession(av.sel)
				m.status = "removed " + s.Name()
				return nil
			}
			av.confirm = &agentConfirmModal{
				kind:      "stop",
				sessionID: s.ID,
				name:      s.Name(),
			}
		}
		return nil
	case "r":
		if s := av.activeSession(); s != nil {
			st := s.Status(time.Now())
			if st == term.StatusExited || st == term.StatusFailed {
				name, pid, cmd, isAgent := s.Name(), s.PresetID, s.Command, s.IsAgent
				m.removeAgentSession(av.sel)
				return m.launchAgentSession(name, pid, cmd, isAgent)
			}
			m.status = "session is still running (stop with Ctrl+K x first)"
		}
		return nil
	case "R":
		if s := av.activeSession(); s != nil {
			av.rename = newRenameBox(s.Name())
		}
		return nil
	case "[":
		if len(av.sessions) > 1 {
			av.sel = (av.sel - 1 + len(av.sessions)) % len(av.sessions)
		}
		return nil
	case "]":
		if len(av.sessions) > 1 {
			av.sel = (av.sel + 1) % len(av.sessions)
		}
		return nil
	case "w", "W":
		m.cycleArkawMode()
		return nil
	case "P":
		m.workspace = wsEditor
		m.openProjectPicker()
		return nil
	case "t":
		m.openThemePicker()
		return nil
	case "?":
		m.helpOpen = true
		m.helpTop = 0
		return nil
	case "ctrl+q":
		return m.requestQuit()
	default:
		m.status = fmt.Sprintf("Ctrl+K %s is not an Agents command", key)
		return nil
	}
}

func (m Model) overlayAgentWhichKey(lines []string, w int) []string {
	if w < 24 || len(lines) < 5 {
		return lines
	}
	inner := max(1, w-2)
	title := " Ctrl+K — Agents & Terminals Which-Key "
	foot := " Press a key · Ctrl+K again sends literal Ctrl+K to terminal · Esc cancel "

	items := [][2]string{
		{"Tab", "Switch session (popup)"},
		{"b", "Focus sidebar / terminal"},
		{"B", "Show/Hide sidebar"},
		{"n", "New session"},
		{"x", "Stop / close session"},
		{"[", "Previous session"},
		{"]", "Next session"},
		{"r", "Restart exited session"},
		{"R", "Rename session"},
		{"w", "Cycle ARKAW keep-awake"},
		{"Ctrl+K", "Send Ctrl+K to terminal"},
	}

	numCols := 1
	if inner >= 78 {
		numCols = 3
	} else if inner >= 48 {
		numCols = 2
	}
	colW := max(16, inner/numCols)

	var body []string
	body = append(body, " "+wkGroupStyle.Render("Sessions & Terminal"))
	for i := 0; i < len(items); i += numCols {
		var row strings.Builder
		for c := 0; c < numCols && i+c < len(items); c++ {
			it := items[i+c]
			entry := " " + wkKeyStyle.Render(fmt.Sprintf("%-6s", it[0])) + " " + it[1]
			entry = ansi.Truncate(entry, max(1, colW-1), "")
			pad := max(0, colW-ansi.StringWidth(entry))
			row.WriteString(entry + strings.Repeat(" ", pad))
		}
		body = append(body, row.String())
	}

	tTrunc := ansi.Truncate(title, inner, "")
	fTrunc := ansi.Truncate(foot, inner, "")
	box := make([]string, 0, len(body)+2)
	box = append(box, pickBoxStyle.Render("╭"+tTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc)))+"╮"))
	for _, b := range body {
		box = append(box, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
	}
	box = append(box, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))

	out := append([]string(nil), lines...)
	startRow := max(0, len(out)-len(box))
	for i, b := range box {
		r := startRow + i
		if r >= 0 && r < len(out) {
			out[r] = padRight(ansi.Truncate(b, w, ""), w)
		}
	}
	return out
}

func (m Model) renderAgentTerminalPane(av *agentWorkspace, h, w int, now time.Time) []string {
	s := av.activeSession()
	lines := make([]string, h)
	if s == nil {
		for i := range lines {
			lines[i] = editorBgStyle.Render(strings.Repeat(" ", w))
		}
		return lines
	}

	// Row 0: compact terminal header bar with focus badge + live status.
	var modeBadge string
	if av.focus == agentFocusTerminal {
		modeBadge = agentFocusBadge.Render(" ● FOCUS ")
	} else {
		modeBadge = agentNavBadge.Render(" NAV ")
	}
	st := s.Status(now)
	var stText string
	switch st {
	case term.StatusRunning:
		stText = agentRunningStyle.Render("● running")
	case term.StatusWaiting:
		stText = agentWaitingStyle.Render("◉ waiting for input")
	case term.StatusExited:
		stText = agentExitedStyle.Render("✓ exited")
	case term.StatusFailed:
		stText = agentFailedStyle.Render(fmt.Sprintf("✗ failed (%d)", s.ExitCode()))
	}

	off := av.scrollOffsets[s.ID]
	scrollHint := ""
	if off > 0 {
		scrollHint = " " + agentWaitingStyle.Render(fmt.Sprintf("↑%d", off))
	}

	leftHdr := modeBadge + agentHdrBarStyle.Render(" "+s.Name()+"  ") + stText + scrollHint
	rightHdr := ""
	if av.hasTermSel(s) {
		rightHdr = agentWaitingStyle.Render("selected · Ctrl+C / Right-click copy ")
	} else if av.focus == agentFocusTerminal {
		rightHdr = gitContextStyle.Render(fmt.Sprintf("%s · Ctrl+K menu ", formatElapsed(s.Elapsed(now))))
	} else {
		rightHdr = gitContextStyle.Render(fmt.Sprintf("%s · Enter focus · Ctrl+K ", formatElapsed(s.Elapsed(now))))
	}
	lw := lipgloss.Width(leftHdr)
	rw := lipgloss.Width(rightHdr)
	if lw+rw+2 > w {
		rightHdr = ""
		rw = 0
	}
	gap := max(0, w-lw-rw)
	lines[0] = padRightBg(leftHdr+agentHdrBarStyle.Render(strings.Repeat(" ", gap))+rightHdr, w, agentHdrBarStyle)

	// Rows 1..h-1: live or scrollback VT content.
	termH := max(1, h-1)
	rendered := s.Render(off)
	hasTheme := s.HasTheme()
	hasSel := av.hasTermSel(s)
	var selStart, selEnd termPos
	if hasSel {
		selStart, selEnd = av.termSelBounds()
	}
	for i := 0; i < termH; i++ {
		var row string
		if i < len(rendered) {
			row = ansi.Truncate(rendered[i], w, "")
		}
		if hasTheme {
			if rw := lipgloss.Width(row); rw < w {
				row += editorBgStyle.Render(strings.Repeat(" ", w-rw))
			}
		} else {
			row = padRightBg(row, w, editorBgStyle)
		}
		if hasSel && i >= selStart.Row && i <= selEnd.Row {
			c0, c1 := 0, w-1
			if i == selStart.Row {
				c0 = selStart.Col
			}
			if i == selEnd.Row {
				c1 = min(w-1, selEnd.Col)
			}
			row = highlightTermRow(row, c0, c1, w)
		}
		lines[i+1] = row
	}
	return lines
}

func highlightTermRow(row string, startCol, endCol, width int) string {
	if startCol < 0 {
		startCol = 0
	}
	if endCol >= width {
		endCol = width - 1
	}
	if startCol > endCol || width <= 0 {
		return row
	}
	prefix := ansi.Truncate(row, startCol, "")
	if pw := ansi.StringWidth(prefix); pw < startCol {
		prefix += editorBgStyle.Render(strings.Repeat(" ", startCol-pw))
	}
	mid := ansi.Strip(ansi.Cut(row, startCol, endCol+1))
	wantMid := endCol - startCol + 1
	if mw := ansi.StringWidth(mid); mw < wantMid {
		mid += strings.Repeat(" ", wantMid-mw)
	}
	suffix := ansi.TruncateLeft(row, endCol+1, "")
	selStyle := lipgloss.NewStyle().Background(selectionBg).Foreground(pickBoxStyle.GetForeground())
	return prefix + selStyle.Render(mid) + suffix
}

func (m *Model) copyAgentSelection() tea.Cmd {
	av := m.agentView
	if av == nil {
		return nil
	}
	s := av.activeSession()
	if !av.hasTermSel(s) {
		return nil
	}
	start, end := av.termSelBounds()
	text := s.ExtractText(av.scrollOffsets[s.ID], start.Row, start.Col, end.Row, end.Col)
	av.clearTermSel()
	if text == "" {
		return nil
	}
	cmd := m.copyText(text)
	if !strings.HasPrefix(m.status, "clipboard:") {
		m.status = fmt.Sprintf("copied %d chars from terminal", len([]rune(text)))
	}
	return cmd
}

func (m *Model) pasteIntoAgent() tea.Cmd {
	av := m.agentView
	if av == nil || av.activeSession() == nil {
		return nil
	}
	s, err := m.clip.Read()
	if err != nil {
		if m.localClip != "" {
			m.writeAgentPaste(m.localClip)
			return nil
		}
		m.status = "clipboard: " + err.Error() + " (asking the terminal instead)"
		m.awaitingPaste = true
		return tea.ReadClipboard
	}
	m.writeAgentPaste(s)
	return nil
}

func (m *Model) writeAgentPaste(text string) {
	if m.agentView == nil || text == "" {
		return
	}
	s := m.agentView.activeSession()
	if s == nil {
		return
	}
	m.agentView.clearTermSel()
	m.agentView.scrollOffsets[s.ID] = 0
	m.agentView.focus = agentFocusTerminal
	_ = s.Paste(text)
	m.syncArkawWithAgents()
}

func (m Model) renderAgentSidebar(av *agentWorkspace, h, w int, now time.Time) []string {
	lines := make([]string, h)
	if h == 0 {
		return lines
	}

	// Row 0: sidebar title header (matches filetree feel).
	title := " SESSIONS"
	if av.focus == agentFocusSidebar {
		lines[0] = padRightBg(wkGroupStyle.Render(title)+gitContextStyle.Render("  n new"), w, agentHdrBarStyle)
	} else {
		lines[0] = padRightBg(gitContextStyle.Render(title+"  n new"), w, agentHdrBarStyle)
	}

	// Reserve last row for keybind hint.
	listH := max(0, h-2)
	for i := 0; i < listH; i++ {
		if i >= len(av.sessions) {
			lines[i+1] = treeItemStyle.Render(strings.Repeat(" ", w))
			continue
		}
		s := av.sessions[i]
		st := s.Status(now)
		selected := i == av.sel

		var icon, tag string
		var iconStyle lipgloss.Style
		switch st {
		case term.StatusRunning:
			icon = "●"
			iconStyle = agentRunningStyle
			tag = formatElapsed(s.Elapsed(now))
		case term.StatusWaiting:
			icon = "◉"
			iconStyle = agentWaitingStyle
			tag = "wait!"
		case term.StatusExited:
			icon = "✓"
			iconStyle = agentExitedStyle
			tag = "done"
		case term.StatusFailed:
			icon = "✗"
			iconStyle = agentFailedStyle
			tag = "fail"
		}

		nameMax := max(4, w-len(tag)-5)
		name := ansi.Truncate(s.Name(), nameMax, "…")
		pad := max(1, w-lipgloss.Width(name)-len(tag)-4)

		if selected {
			stStyle := treeSelBlurred
			if av.focus == agentFocusSidebar {
				stStyle = treeSelFocused
			}
			row := fmt.Sprintf(" %s %s%s%s ", icon, name, strings.Repeat(" ", pad), tag)
			lines[i+1] = padRightBg(stStyle.Render(ansi.Truncate(row, w, "")), w, stStyle)
		} else {
			tagRendered := gitContextStyle.Render(tag)
			if st == term.StatusWaiting {
				tagRendered = agentWaitingStyle.Render(tag)
			}
			row := treeItemStyle.Render(" ") + iconStyle.Render(icon) + treeItemStyle.Render(" "+name+strings.Repeat(" ", pad)) + tagRendered + treeItemStyle.Render(" ")
			lines[i+1] = padRightBg(row, w, treeItemStyle)
		}
	}

	if h >= 2 {
		hint := " Ctrl+K · n new · x stop"
		lines[h-1] = padRightBg(gitContextStyle.Render(ansi.Truncate(hint, w, "")), w, treeItemStyle)
	}
	return lines
}

func (m Model) renderAgentEmpty(av *agentWorkspace, h, w int) []string {
	lines := make([]string, h)
	for i := range lines {
		lines[i] = editorBgStyle.Render(strings.Repeat(" ", w))
	}

	installed := installedPresets(av.presets)
	var body []string
	body = append(body, wkGroupStyle.Render("Launch an Agent or Terminal"))
	body = append(body, gitContextStyle.Render("Working directory: "+ansi.Truncate(m.root, max(10, w-24), "…")))
	body = append(body, "")
	for i, p := range installed {
		if i >= 9 {
			break
		}
		kind := "shell"
		if p.IsAgent {
			kind = "agent"
		}
		body = append(body, fmt.Sprintf("  %s  %-22s %s",
			wkKeyStyle.Render(fmt.Sprintf("%d", i+1)),
			p.Name,
			gitContextStyle.Render("("+kind+")"),
		))
	}
	body = append(body, "")
	body = append(body, fmt.Sprintf("  %s  Custom command…", wkKeyStyle.Render("c")))
	body = append(body, fmt.Sprintf("  %s  All presets / launcher", wkKeyStyle.Render("n")))
	body = append(body, fmt.Sprintf("  %s  Cycle ARKAW keep-awake (%s)", wkKeyStyle.Render("w"), m.arkawLabel()))

	startY := max(1, (h-len(body))/2)
	for i, b := range body {
		row := startY + i
		if row >= 0 && row < h {
			padL := max(2, (w-52)/2)
			lines[row] = padRightBg(editorBgStyle.Render(strings.Repeat(" ", padL))+b, w, editorBgStyle)
		}
	}
	return lines
}

func (m Model) arkawLabel() string {
	if m.arkaw == nil {
		return "OFF"
	}
	return m.arkaw.Mode().Label()
}

func (m Model) overlayAgentLauncher(lines []string, w int, l *agentLauncherModal) []string {
	if l.customInput != nil {
		return m.overlayAgentRename(lines, w, "Custom Command", l.customInput)
	}
	boxW := min(max(36, w-10), 60)
	inner := boxW - 2
	title := " New Agent / Terminal Session "
	foot := " Enter launch · c custom · Esc cancel "

	var rows []string
	for i, p := range l.presets {
		status := "ready"
		if !p.Installed {
			status = "not on PATH"
		}
		label := fmt.Sprintf(" %-22s %s", p.Name, status)
		if i == l.sel {
			rows = append(rows, pickSelStyle.Render(padRight(ansi.Truncate(label, inner, "…"), inner)))
		} else if !p.Installed {
			rows = append(rows, boxFill(wkDimStyle.Render(ansi.Truncate(label, inner, "…")), inner))
		} else {
			rows = append(rows, boxFill(ansi.Truncate(label, inner, "…"), inner))
		}
	}
	customLabel := " Custom command…"
	if l.sel == len(l.presets) {
		rows = append(rows, pickSelStyle.Render(padRight(customLabel, inner)))
	} else {
		rows = append(rows, boxFill(customLabel, inner))
	}

	return overlayCenteredModal(lines, w, title, foot, rows, boxW)
}

func (m Model) overlayAgentRename(lines []string, w int, heading string, rb *renameBox) []string {
	boxW := min(max(36, w-10), 60)
	inner := boxW - 2
	title := " " + heading + " "
	foot := " Enter confirm · Esc cancel "
	rows := []string{
		boxFill(" "+renderRenameInputField(rb, max(10, inner-2)), inner),
	}
	return overlayCenteredModal(lines, w, title, foot, rows, boxW)
}

func renderRenameInputField(r *renameBox, fieldW int) string {
	if r.allSel && len(r.text) > 0 {
		return renameSelStyle.Render(ansi.Truncate(string(r.text), fieldW, ""))
	}
	start := 0
	for start < r.cur && ansi.StringWidth(string(r.text[start:r.cur])) >= fieldW {
		start++
	}
	var sb strings.Builder
	used := 0
	for i := start; i < len(r.text); i++ {
		ch := string(r.text[i])
		cw := ansi.StringWidth(ch)
		if used+cw > fieldW {
			break
		}
		if i == r.cur {
			sb.WriteString(renameCurStyle.Render(ch))
		} else {
			sb.WriteString(ch)
		}
		used += cw
	}
	if r.cur >= len(r.text) && used < fieldW {
		sb.WriteString(renameCurStyle.Render(" "))
	}
	return sb.String()
}

func (m Model) overlayAgentConfirm(lines []string, w int, c *agentConfirmModal) []string {
	if w < 22 || len(lines) < 7 {
		return lines
	}
	boxW := min(max(22, w-2), 58)
	inner := max(1, boxW-2)
	var title, foot string
	var msgLines []string
	if c.kind == "quit" {
		title = " Active Agents Running "
		foot = " y / Enter confirm · n / Esc cancel "
		msgLines = []string{
			fmt.Sprintf(" %d active session(s) still running.", c.count),
			" " + wkDimStyle.Render("Running processes will be terminated cleanly."),
			"",
			" " + wkKeyStyle.Render("y / Enter") + "  Stop all sessions and quit",
			" " + wkKeyStyle.Render("n / Esc  ") + "  Cancel and stay in editor",
		}
	} else {
		title = " Stop Session "
		foot = " y / Enter confirm · n / Esc cancel "
		msgLines = []string{
			fmt.Sprintf(" Stop running session %q?", c.name),
			" " + wkDimStyle.Render("Process will be terminated cleanly."),
			"",
			" " + wkKeyStyle.Render("y / Enter") + "  Stop session",
			" " + wkKeyStyle.Render("n / Esc  ") + "  Cancel",
		}
	}
	rows := make([]string, 0, len(msgLines))
	for _, ml := range msgLines {
		rows = append(rows, boxFill(ansi.Truncate(ml, inner, "…"), inner))
	}
	return overlayCenteredModal(lines, w, title, foot, rows, boxW)
}

func overlayCenteredModal(lines []string, w int, title, foot string, body []string, boxW int) []string {
	inner := max(1, boxW-2)
	tTrunc := ansi.Truncate(title, inner, "")
	fTrunc := ansi.Truncate(foot, inner, "")
	box := make([]string, 0, len(body)+2)
	box = append(box, pickBoxStyle.Render("╭"+tTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc)))+"╮"))
	for _, b := range body {
		box = append(box, pickBoxStyle.Render("│")+b+pickBoxStyle.Render("│"))
	}
	box = append(box, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))

	out := append([]string(nil), lines...)
	startY := max(0, (len(out)-len(box))/2)
	startX := max(0, (w-boxW)/2)
	for i, b := range box {
		r := startY + i
		if r < 0 || r >= len(out) {
			continue
		}
		left := ansi.Truncate(out[r], startX, "")
		if lw := lipgloss.Width(left); lw < startX {
			left += editorBgStyle.Render(strings.Repeat(" ", startX-lw))
		}
		right := ansi.TruncateLeft(out[r], startX+boxW, "")
		row := ansi.Truncate(left+b+right, w, "")
		if rw := lipgloss.Width(row); rw < w {
			row += editorBgStyle.Render(strings.Repeat(" ", w-rw))
		}
		out[r] = row
	}
	return out
}
