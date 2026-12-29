package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/mentor"
	"github.com/MarkVarga/mango-editor/internal/term"
)

// formatAIChatHandoffPrompt formats the ephemeral AI Chat transcript into a
// clean initial prompt for an interactive CLI agent session in Tab 3.
func formatAIChatHandoffPrompt(msgs []mentor.Message) string {
	if len(msgs) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("Continuing our conversation from Mango Editor's quick AI Chat:\n\n")
	for _, msg := range msgs {
		role := "User"
		if msg.Role == "assistant" {
			role = "Assistant"
		}
		sb.WriteString(role)
		sb.WriteString(": ")
		sb.WriteString(strings.TrimSpace(msg.Content))
		sb.WriteString("\n\n")
	}
	sb.WriteString("Please briefly acknowledge you have this context and continue helping interactively.")
	return sb.String()
}

// buildInteractiveAgentCommand builds the interactive PTY argv for handing off
// an AI Chat transcript into a live agent session in Tab 3.
func buildInteractiveAgentCommand(p term.Preset, prompt string) []string {
	base := p.Command()
	if len(base) == 0 || strings.TrimSpace(prompt) == "" {
		return base
	}
	switch p.ID {
	case "agy":
		return append(base, "-i", prompt)
	case "claude", "codex":
		return append(base, prompt)
	case "opencode":
		return append(base, "--prompt", prompt)
	default:
		return base
	}
}

func (m *Model) selectHandoffAgentPreset() (term.Preset, bool) {
	presets := term.DetectPresets()
	preferID := ""
	if b, err := m.resolveMentorBackend(); err == nil {
		preferID = b.ID()
	}
	if preferID != "" {
		for _, p := range presets {
			if p.Installed && p.IsAgent && p.ID == preferID {
				return p, true
			}
		}
	}
	for _, p := range presets {
		if p.Installed && p.IsAgent {
			return p, true
		}
	}
	return term.Preset{}, false
}

// promoteAIChatToAgentSession creates a new interactive session in Tab 3
// (3 Agents) pre-seeded with the ephemeral AI Chat transcript, switches to
// Tab 3, and discards the ephemeral AI Chat popup.
func (m *Model) promoteAIChatToAgentSession() tea.Cmd {
	mw := m.ensureMentorWorkspace()
	msgs := append([]mentor.Message(nil), mw.genericMsgs...)
	preset, ok := m.selectHandoffAgentPreset()
	if !ok {
		m.status = "AI Chat: no interactive agent CLI installed for Tab 3 (claude/codex/opencode/agy)"
		return nil
	}
	prompt := formatAIChatHandoffPrompt(msgs)
	cmdArgs := buildInteractiveAgentCommand(preset, prompt)
	name := preset.Name
	if len(msgs) > 0 {
		name = preset.Name + " (from chat)"
	}

	// Clear ephemeral AI Chat state before launching and switching to Tab 3.
	m.cancelMentorStream()
	mw.genericMsgs = nil
	m.mentorPop = nil

	launchCmd := m.launchAgentSession(name, preset.ID, cmdArgs, preset.IsAgent)
	wsCmd := m.switchWorkspace(wsAgents)
	if m.agentView != nil {
		m.agentView.focus = agentFocusTerminal
	}
	return tea.Batch(launchCmd, wsCmd)
}

func (m Model) findAgentSessionByID(id int) (*term.Session, int) {
	if m.agentView == nil {
		return nil, -1
	}
	for i, s := range m.agentView.sessions {
		if s.ID == id {
			return s, i
		}
	}
	return nil, -1
}

// openAgentSessionsPicker opens a fuzzy picker listing ephemeral AI Chat plus
// every live/existing session from the 3 Agents tab so the user can open any
// of them on-demand inside the floating Editor popup.
func (m *Model) openAgentSessionsPicker() {
	m.ensureMentorWorkspace()
	m.clearTransientPopupsForMentor()
	m.mentorPop = nil
	p := &mentorPicker{
		mode:  mentorPickSessions,
		input: newRenameBox(""),
	}
	m.refilterMentorPicker(p)
	m.mentorPick = p
}

func sessionLive(s *term.Session) bool {
	if s == nil {
		return false
	}
	st := s.Status(time.Now())
	return st == term.StatusRunning || st == term.StatusWaiting
}

// openAgentSessionPopup opens a running (or exited) Tab 3 PTY session inside
// the floating/pinnable Editor popup without leaving the Editor workspace.
func (m *Model) openAgentSessionPopup(sessionID int) {
	s, _ := m.findAgentSessionByID(sessionID)
	if s == nil {
		m.status = "Agent session no longer exists"
		return
	}
	m.clearTransientPopupsForMentor()
	m.mentorPick = nil
	m.mentorPop = &mentorPopup{
		markID:         mentorAgentPopupID,
		mode:           mentorModeAgent,
		focused:        true,
		typing:         sessionLive(s),
		agentSessionID: sessionID,
		input:          newRenameBox(""),
	}
}

func (m *Model) jumpFromAgentPopupToTab3() tea.Cmd {
	mp := m.mentorPop
	if mp == nil || mp.mode != mentorModeAgent {
		return nil
	}
	_, idx := m.findAgentSessionByID(mp.agentSessionID)
	m.mentorPop = nil
	if m.agentView != nil && idx >= 0 {
		m.agentView.sel = idx
		m.agentView.focus = agentFocusTerminal
	}
	return m.switchWorkspace(wsAgents)
}

func (m *Model) pasteIntoAgentPopup(s *term.Session) tea.Cmd {
	if s == nil {
		return nil
	}
	text, err := m.clip.Read()
	if err != nil {
		if m.localClip != "" {
			if m.mentorPop != nil {
				m.mentorPop.agentScroll = 0
			}
			_ = s.Paste(m.localClip)
			m.syncArkawWithAgents()
			return nil
		}
		m.status = "clipboard: " + err.Error() + " (asking the terminal instead)"
		m.awaitingPaste = true
		return tea.ReadClipboard
	}
	if m.mentorPop != nil {
		m.mentorPop.agentScroll = 0
	}
	_ = s.Paste(text)
	m.syncArkawWithAgents()
	return nil
}

func (m Model) agentPopupDimensions(editorW, editorH int) (boxW, innerW, maxBody int) {
	mp := m.mentorPop
	if mp != nil && mp.expanded && mp.focused {
		boxW = max(32, editorW-4)
		innerW = max(1, boxW-2)
		maxBody = max(4, editorH-5)
		return boxW, innerW, maxBody
	}
	boxW = min(max(32, editorW-4), mentorPopupMaxW+12)
	innerW = max(1, boxW-2)
	capBody := mentorPopupMaxBody
	if mp != nil && !mp.focused {
		capBody = mentorPopupPinnedMaxBody + 2
	}
	maxBody = min(capBody, max(4, editorH-5))
	return boxW, innerW, maxBody
}

func (m *Model) handleAgentPopupKey(k tea.KeyPressMsg) tea.Cmd {
	mp := m.mentorPop
	if mp == nil || mp.mode != mentorModeAgent || !mp.focused {
		return nil
	}
	s, _ := m.findAgentSessionByID(mp.agentSessionID)
	if s == nil {
		m.mentorPop = nil
		m.status = "Agent session closed"
		return nil
	}
	stroke := k.Keystroke()

	if mp.typing {
		if stroke == `ctrl+\` {
			mp.typing = false
			return nil
		}
		if stroke == "ctrl+v" || stroke == "ctrl+shift+v" {
			return m.pasteIntoAgentPopup(s)
		}
		// Forward keystroke directly to the live PTY.
		mp.agentScroll = 0
		if data := term.EncodeKey(k); len(data) > 0 {
			_ = s.WriteInput(data)
			m.syncArkawWithAgents()
		}
		return nil
	}

	maxScroll := s.ScrollbackLen()
	_, innerW, maxBody := m.agentPopupDimensions(m.totalEditorWidth(), m.bodyHeight())

	freezeAndEnter := func() {
		s.Resize(innerW, maxBody)
		mp.frozenLines = s.RenderAll()
		if len(mp.frozenLines) == 0 {
			return
		}
		top := max(0, len(mp.frozenLines)-maxBody-mp.agentScroll)
		mp.scroll = top
		plain := stripPopupLines(mp.frozenLines)
		mp.sel.enterCursor(plain, top)
	}

	// Frozen snapshot traverse & selection mode (works with arrows + Meow motions).
	if mp.sel.active {
		plain := stripPopupLines(mp.frozenLines)
		if handled, copied := mp.sel.handleKey(stroke, k.Text, plain, &mp.scroll, maxBody, m.meowEnabled()); handled {
			if copied != "" {
				return m.copyPopupText(copied)
			}
			return nil
		}
		switch {
		case stroke == "esc":
			mp.sel = popupSelection{}
			mp.frozenLines = nil
		case stroke == "q" || k.Text == "q":
			mp.sel = popupSelection{}
			mp.frozenLines = nil
			m.closeMentorPopup(false)
		}
		return nil
	}

	switch {
	case stroke == "esc" || stroke == "alt+g" || stroke == "alt+G" || stroke == "alt+shift+g":
		m.unfocusMentorPopup(false)
	case stroke == "q" || k.Text == "q":
		m.closeMentorPopup(false)
	case stroke == "f" || k.Text == "f" || stroke == "v" || k.Text == "v":
		freezeAndEnter()
	case stroke == "left" || stroke == "right":
		freezeAndEnter()
		if len(mp.frozenLines) > 0 {
			plain := stripPopupLines(mp.frozenLines)
			mp.sel.handleKey(stroke, k.Text, plain, &mp.scroll, maxBody, m.meowEnabled())
		}
	case stroke == "y" || k.Text == "y" || stroke == "ctrl+c":
		s.Resize(innerW, maxBody)
		plain := stripPopupLines(s.Render(mp.agentScroll))
		if len(plain) > 0 {
			return m.copyPopupText(plainPopupAllText(plain))
		}
	case stroke == "z" || k.Text == "z":
		mp.expanded = !mp.expanded
	case stroke == "i" || k.Text == "i" || stroke == "enter" || stroke == `ctrl+\`:
		if sessionLive(s) {
			mp.typing = true
			mp.agentScroll = 0
		}
	case stroke == "t" || k.Text == "t":
		return m.jumpFromAgentPopupToTab3()
	case stroke == "s" || k.Text == "s":
		m.openAgentSessionsPicker()
	case stroke == "up" || stroke == "k" || k.Text == "k" || stroke == "ctrl+p":
		mp.agentScroll = min(maxScroll, mp.agentScroll+1)
	case stroke == "down" || stroke == "j" || k.Text == "j" || stroke == "ctrl+n":
		mp.agentScroll = max(0, mp.agentScroll-1)
	case stroke == "pgup" || stroke == "ctrl+u":
		mp.agentScroll = min(maxScroll, mp.agentScroll+max(1, maxBody-2))
	case stroke == "pgdown" || stroke == "ctrl+d" || stroke == "space" || k.Text == " ":
		mp.agentScroll = max(0, mp.agentScroll-max(1, maxBody-2))
	case stroke == "home" || stroke == "g" || k.Text == "g":
		mp.agentScroll = maxScroll
	case stroke == "end" || stroke == "G" || stroke == "shift+g" || k.Text == "G":
		mp.agentScroll = 0
	default:
		if _, ok := shiftMovement(stroke); ok {
			freezeAndEnter()
			if len(mp.frozenLines) > 0 {
				plain := stripPopupLines(mp.frozenLines)
				mp.sel.handleKey(stroke, k.Text, plain, &mp.scroll, maxBody, m.meowEnabled())
			}
		}
	}
	return nil
}

func (m Model) overlayAgentSessionPopup(lines []string, w int) []string {
	mp := m.mentorPop
	if mp == nil || mp.mode != mentorModeAgent || w < 24 || len(lines) < 7 {
		return lines
	}
	s, _ := m.findAgentSessionByID(mp.agentSessionID)
	if s == nil {
		return lines
	}

	boxW, innerW, maxBody := m.agentPopupDimensions(w, len(lines))

	var termRows []string
	if mp.sel.active && len(mp.frozenLines) > 0 {
		plain := stripPopupLines(mp.frozenLines)
		mp.sel.cur = clampPopupPos(mp.sel.cur, plain)
		mp.sel.anchor = clampPopupPos(mp.sel.anchor, plain)
		maxTop := max(0, len(mp.frozenLines)-maxBody)
		top := max(0, min(mp.scroll, maxTop))
		end := min(len(mp.frozenLines), top+maxBody)
		for i := top; i < end; i++ {
			termRows = append(termRows, mp.sel.renderLine(i, mp.frozenLines[i], plain))
		}
	} else {
		// Fit the embedded PTY cleanly to the popup viewport while displayed in Editor.
		s.Resize(innerW, maxBody)
		termRows = s.Render(mp.agentScroll)
	}
	for len(termRows) < maxBody {
		termRows = append(termRows, "")
	}
	if len(termRows) > maxBody {
		termRows = termRows[:maxBody]
	}

	st := s.Status(time.Now())
	stIcon := "●"
	stLabel := "running"
	switch st {
	case term.StatusWaiting:
		stIcon = "◉"
		stLabel = "waiting"
	case term.StatusExited:
		stIcon = "○"
		stLabel = "exited"
	case term.StatusFailed:
		stIcon = "✗"
		stLabel = "failed"
	}

	var title string
	switch {
	case mp.sel.active && mp.sel.selecting:
		title = fmt.Sprintf(" %s %s (#%d · frozen · select) ", stIcon, s.Name(), s.ID)
	case mp.sel.active:
		title = fmt.Sprintf(" %s %s (#%d · frozen · browse) ", stIcon, s.Name(), s.ID)
	case mp.focused:
		title = fmt.Sprintf(" %s %s (#%d · %s) ", stIcon, s.Name(), s.ID, stLabel)
	default:
		title = fmt.Sprintf(" %s %s (#%d · pinned) ", stIcon, s.Name(), s.ID)
	}

	var foot string
	switch {
	case !mp.focused:
		foot = " pinned · Alt+J/K scroll · Alt+G focus · Ctrl+K m q close "
	case mp.typing:
		foot = ` PTY live · Ctrl+\ browse/pin `
	case mp.sel.active:
		if m.meowEnabled() {
			foot = " hjkl/arrows · w/e/b/x/v select · y copy · Esc unfreeze "
		} else {
			foot = " ←↑↓→ move · Shift+arrows/v select · y/Ctrl+C copy · Esc unfreeze "
		}
	default:
		scrollTag := ""
		if mp.agentScroll > 0 {
			scrollTag = fmt.Sprintf("+%d ", mp.agentScroll)
		}
		foot = fmt.Sprintf(" %si type · v select · z size · ↑/↓ scroll · t → Tab 3 · s sessions · Esc edit · q close ", scrollTag)
	}

	borderStyle := pickBoxStyle
	if !mp.focused {
		borderStyle = pickBoxStyle.Foreground(wkDimStyle.GetForeground())
	}

	tTrunc := ansi.Truncate(title, innerW, "")
	topBorder := borderStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, innerW-ansi.StringWidth(tTrunc))) + "╮")
	fTrunc := ansi.Truncate(foot, innerW, "")
	botBorder := borderStyle.Render("╰" + fTrunc + strings.Repeat("─", max(0, innerW-ansi.StringWidth(fTrunc))) + "╯")

	box := make([]string, 0, len(termRows)+2)
	box = append(box, topBorder)
	for _, r := range termRows {
		box = append(box, borderStyle.Render("│")+boxFill(r, innerW)+borderStyle.Render("│"))
	}
	box = append(box, botBorder)
	boxH := len(box)

	paneX, paneY, paneW, paneH := m.activePaneRect(w, len(lines))
	paneBot := paneY + paneH - 1
	minTop := paneY
	maxTop := max(paneY, paneY+paneH-boxH)
	boxLeft := paneX + max(0, (paneW-boxW)/2)
	boxTop := max(minTop, min(maxTop, paneY+(paneH-boxH)/2))
	if !mp.focused {
		if relCur, curVis := m.mentorCursorScreenRow(paneH); curVis {
			curY := paneY + relCur
			roomAbove := curY - paneY
			roomBelow := paneBot - curY
			if roomBelow >= boxH && (roomBelow >= roomAbove || curY < paneY+paneH/2) {
				boxTop = max(minTop, min(maxTop, paneBot-boxH+1))
			} else if roomAbove >= boxH {
				boxTop = minTop
			} else if roomBelow >= roomAbove {
				boxTop = maxTop
			} else {
				boxTop = minTop
			}
		}
	}

	mp.rectX, mp.rectY, mp.rectW, mp.rectH = boxLeft, boxTop, boxW, boxH

	out := append([]string(nil), lines...)
	for i, b := range box {
		r := boxTop + i
		if r < 0 || r >= len(out) {
			continue
		}
		out[r] = spliceOverlay(out[r], boxLeft, b, boxW, w)
	}
	return out
}
