package ui

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/mentor"
	"github.com/MarkVarga/mango-editor/internal/term"
)

func TestAIChatMovedOutOfMentorSubmenuAndHandoffFormat(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	m = openFile(t, m, dir, "main.go")

	// Root Ctrl+K exposes AI Chat (A) and Agent sessions (S).
	m = press(t, m, "ctrl+k")
	rootView := viewText(m)
	if !strings.Contains(rootView, "AI Chat (Alt+G)") || !strings.Contains(rootView, "Agent sessions") {
		t.Fatalf("expected AI Chat and Agent sessions in root Ctrl+K:\n%s", rootView)
	}

	// Mentor submenu (Ctrl+K m) keeps Ask Mentor chat, but does NOT contain Generic AI chat.
	m = press(t, m, "m")
	mentorView := viewText(m)
	if !strings.Contains(mentorView, "Ask Mentor chat") {
		t.Fatalf("expected Ask Mentor chat in Mentor submenu:\n%s", mentorView)
	}
	if strings.Contains(mentorView, "Generic AI chat") || strings.Contains(mentorView, "AI Chat (Alt+G)") {
		t.Fatalf("AI Chat should live outside Mentor submenu:\n%s", mentorView)
	}
	m = press(t, m, "esc")

	// Ctrl+K A opens ephemeral AI Chat directly.
	m = press(t, m, "ctrl+k", "A")
	if m.mentorPop == nil || m.mentorPop.mode != mentorModeGeneric || !m.mentorPop.typing {
		t.Fatalf("expected Ctrl+K A to open ephemeral AI Chat, got %+v", m.mentorPop)
	}
	m = press(t, m, "esc", "q")
	if m.mentorPop != nil {
		t.Fatal("expected q to close AI Chat")
	}

	// Verify handoff prompt & per-CLI interactive command builders.
	prompt := formatAIChatHandoffPrompt([]mentor.Message{
		{Role: "user", Content: "How does RRF work?"},
		{Role: "assistant", Content: "It sums 1/(k + rank) across result lists."},
	})
	if !strings.Contains(prompt, "How does RRF work?") || !strings.Contains(prompt, "1/(k + rank)") {
		t.Fatalf("unexpected handoff prompt:\n%s", prompt)
	}

	agyArgs := buildInteractiveAgentCommand(term.Preset{ID: "agy", Binary: "/usr/bin/agy"}, "hello")
	if strings.Join(agyArgs, "|") != "/usr/bin/agy|-i|hello" {
		t.Fatalf("agy interactive handoff args = %q", agyArgs)
	}
	claudeArgs := buildInteractiveAgentCommand(term.Preset{ID: "claude", Binary: "/usr/bin/claude"}, "hello")
	if strings.Join(claudeArgs, "|") != "/usr/bin/claude|hello" {
		t.Fatalf("claude interactive handoff args = %q", claudeArgs)
	}
	openArgs := buildInteractiveAgentCommand(term.Preset{ID: "opencode", Binary: "/usr/bin/opencode"}, "hello")
	if strings.Join(openArgs, "|") != "/usr/bin/opencode|--prompt|hello" {
		t.Fatalf("opencode interactive handoff args = %q", openArgs)
	}
}

func TestAgentSessionsPickerAndLivePopupInEditor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY shell smoke test runs on Unix")
	}
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n\nfunc main() {}\n"})
	defer m.Close()
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	m = openFile(t, m, dir, "main.go")

	// Start a lightweight background shell session in 3 Agents.
	bin, args := term.DefaultShell()
	cmd := append([]string{bin}, args...)
	m.launchAgentSession("Test Agent", "shell", cmd, true)
	if m.agentView == nil || len(m.agentView.sessions) != 1 {
		t.Fatalf("expected 1 running agent session, got %+v", m.agentView)
	}
	sess := m.agentView.sessions[0]

	// Stay in Editor workspace; open Agent Sessions picker via Ctrl+K S.
	m = press(t, m, "ctrl+k", "S")
	if m.mentorPick == nil || m.mentorPick.mode != mentorPickSessions {
		t.Fatalf("expected sessions picker open after Ctrl+K S, got %+v", m.mentorPick)
	}
	pv := viewText(m)
	if !strings.Contains(pv, "+ New AI Chat (ephemeral)") || !strings.Contains(pv, "Test Agent") {
		t.Fatalf("sessions picker missing AI Chat or running agent:\n%s", pv)
	}

	// Select the running agent (second entry) and open it inside the Editor popup!
	m = press(t, m, "down", "enter")
	if m.mentorPop == nil || m.mentorPop.mode != mentorModeAgent || m.mentorPop.agentSessionID != sess.ID {
		t.Fatalf("expected live agent popup open for session #%d, got %+v", sess.ID, m.mentorPop)
	}
	if m.workspace != wsEditor {
		t.Fatalf("expected to remain in Editor workspace, got %v", m.workspace)
	}
	av := viewText(m)
	if !strings.Contains(av, "Test Agent") || !strings.Contains(av, "PTY live") {
		t.Fatalf("expected live PTY popup rendered over editor:\n%s", av)
	}

	// Ctrl+\ switches from PTY typing to popup browse mode; Esc pins it while coding!
	m = press(t, m, `ctrl+\`, "esc")
	if m.mentorPop == nil || m.mentorPop.focused {
		t.Fatalf("expected agent popup pinned after Ctrl+\\ Esc, got %+v", m.mentorPop)
	}

	// Type in editor while agent popup stays pinned.
	m = typeText(t, m, "// note ")
	if !strings.Contains(m.buf.Text(), "// note ") {
		t.Fatalf("expected editor typing while agent popup pinned, buf=%q", m.buf.Text())
	}

	// Re-focus with Alt+G, jump to full Tab 3 with 't'!
	m = press(t, m, "alt+g", "t")
	if m.workspace != wsAgents || m.mentorPop != nil {
		t.Fatalf("expected 't' to switch to wsAgents and close overlay: ws=%v pop=%v", m.workspace, m.mentorPop)
	}

	// Switch back to Editor, reopen via Alt+Shift+G, close popup with q -> session MUST still exist!
	m = press(t, m, "alt+1", "alt+shift+g", "down", "enter", `ctrl+\`, "q")
	if m.mentorPop != nil {
		t.Fatal("expected q to close agent popup")
	}
	if len(m.agentView.sessions) != 1 {
		t.Fatalf("closing agent popup must not kill the running session, got %d sessions", len(m.agentView.sessions))
	}
}

func TestPinnedPopupScrollWhileEditingViaKeysAndMouse(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	var code strings.Builder
	for i := 1; i <= 40; i++ {
		code.WriteString("line\n")
	}
	m, dir := newTestModel(t, map[string]string{"main.go": code.String()})
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	m = openFile(t, m, dir, "main.go")

	// Open AI Chat, populate a long multi-paragraph reply, then pin it with Esc.
	m = press(t, m, "alt+g")
	var longReply strings.Builder
	for i := 1; i <= 25; i++ {
		longReply.WriteString("Paragraph line item for scrolling test.\n\n")
	}
	m.ensureMentorWorkspace().genericMsgs = []mentor.Message{
		{Role: "user", Content: "Give me a long list"},
		{Role: "assistant", Content: longReply.String()},
	}
	m = press(t, m, "esc", "esc") // exit typing, then pin
	if m.mentorPop == nil || m.mentorPop.focused {
		t.Fatalf("expected pinned AI Chat popup, got %+v", m.mentorPop)
	}
	m.mentorPop.scroll = 0
	// Render once so rectX/Y/W/H are populated.
	_ = viewText(m)

	// Alt+J scrolls the pinned popup down WITHOUT focusing it or moving editor cursor!
	m = press(t, m, "alt+j")
	if m.mentorPop.focused {
		t.Fatal("Alt+J must not steal focus from editor")
	}
	if m.mentorPop.scroll <= 0 {
		t.Fatalf("expected Alt+J to scroll pinned popup down, got scroll=%d", m.mentorPop.scroll)
	}
	scrolled := m.mentorPop.scroll

	// Alt+K scrolls back up without stealing focus.
	m = press(t, m, "alt+k")
	if m.mentorPop.scroll >= scrolled {
		t.Fatalf("expected Alt+K to scroll pinned popup up, got scroll=%d (was %d)", m.mentorPop.scroll, scrolled)
	}

	// Mouse wheel hovering INSIDE the pinned popup scrolls the popup (not the editor)!
	popScreenX := m.mentorPop.rectX + 2
	if m.treeVisible {
		popScreenX += m.treeWidth() + 1
	}
	popScreenY := m.mentorPop.rectY + m.workspaceBarHeight() + 2
	m = update(t, m, tea.MouseWheelMsg{X: popScreenX, Y: popScreenY, Button: tea.MouseWheelDown})
	if m.mentorPop.scroll == 0 || m.top != 0 {
		t.Fatalf("expected wheel inside pinned popup to scroll popup only: popScroll=%d editorTop=%d", m.mentorPop.scroll, m.top)
	}

	// Mouse wheel hovering OUTSIDE the pinned popup scrolls the editor (not the popup)!
	prevPopScroll := m.mentorPop.scroll
	outsideY := m.workspaceBarHeight() + 1
	if m.mentorPop.rectY <= 2 {
		outsideY = m.height - 2
	}
	m = update(t, m, tea.MouseWheelMsg{X: popScreenX, Y: outsideY, Button: tea.MouseWheelDown})
	if m.mentorPop.scroll != prevPopScroll || m.top == 0 {
		t.Fatalf("expected wheel outside pinned popup to scroll editor only: popScroll=%d (want %d) editorTop=%d", m.mentorPop.scroll, prevPopScroll, m.top)
	}

	// Clicking inside the pinned popup focuses it!
	m = update(t, m, tea.MouseClickMsg{X: popScreenX, Y: popScreenY, Button: tea.MouseLeft})
	if !m.mentorPop.focused {
		t.Fatal("expected left-click inside pinned popup to focus it")
	}
}

func TestAIChatMultiLinePasteAndInputHistory(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	src := "func add(a, b int) int {\n\treturn a + b\n}\n"
	m, dir := newTestModel(t, map[string]string{"math.go": src})
	m.clip = &fakeClipboard{}
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	m = openFile(t, m, dir, "math.go")

	fb := &fakeMentorBackend{
		fn: func(req mentor.ChatRequest, onDelta func(string)) {
			onDelta("Echo: " + req.UserPrompt)
		},
	}
	m.ensureMentorWorkspace().backendFactory = func(config.MentorConfig) (mentor.ChatBackend, error) {
		return fb, nil
	}

	// Select all 3 lines in editor and copy with Ctrl+C.
	m.anchor = buffer.Pos{Line: 0, Col: 0}
	m.cur = buffer.Pos{Line: 2, Col: 1}
	m.selecting = true
	m = press(t, m, "ctrl+c")

	// Open AI Chat (Alt+G) and paste with Ctrl+V.
	m = press(t, m, "alt+g")
	m = press(t, m, "ctrl+v")

	// First line must NOT be sent prematurely — all lines stay in the input!
	fb.mu.Lock()
	sentBeforeEnter := len(fb.reqs)
	fb.mu.Unlock()
	if sentBeforeEnter != 0 {
		t.Fatalf("Ctrl+V must not submit any line prematurely, got %d requests", sentBeforeEnter)
	}
	gotInput := string(m.mentorPop.input.text)
	if !strings.Contains(gotInput, "func add(a, b int) int {\n") || !strings.Contains(gotInput, "return a + b\n}") {
		t.Fatalf("expected full multi-line paste preserved in chat input, got %q", gotInput)
	}
	if !strings.Contains(viewText(m), "↵") {
		t.Fatalf("expected newline marker ↵ rendered in single-line chat input:\n%s", viewText(m))
	}

	// Submitting with Enter sends the entire multi-line prompt as one turn.
	next, cmd := m.Update(key("enter"))
	m = next.(Model)
	m = drainMentorStream(t, m, cmd)
	fb.mu.Lock()
	if len(fb.reqs) != 1 || fb.reqs[0].UserPrompt != gotInput {
		fb.mu.Unlock()
		t.Fatalf("expected 1 multi-line request %q, got %+v", gotInput, fb.reqs)
	}
	fb.mu.Unlock()

	// Send a second prompt via terminal bracketed paste (tea.PasteMsg) + Enter.
	m = press(t, m, "i")
	m = update(t, m, tea.PasteMsg{Content: "second line1\nsecond line2"})
	fb.mu.Lock()
	if len(fb.reqs) != 1 {
		fb.mu.Unlock()
		t.Fatalf("tea.PasteMsg must not send prematurely, got %d requests", len(fb.reqs))
	}
	fb.mu.Unlock()
	next, cmd = m.Update(key("enter"))
	m = next.(Model)
	m = drainMentorStream(t, m, cmd)

	// Re-enter typing mode, type a draft, and browse Up/Down through input history!
	m = press(t, m, "i")
	m = typeText(t, m, "draft question")
	m = press(t, m, "up")
	if got := string(m.mentorPop.input.text); got != "second line1\nsecond line2" {
		t.Fatalf("Up #1 = %q, want %q", got, "second line1\nsecond line2")
	}
	m = press(t, m, "up")
	if got := string(m.mentorPop.input.text); got != gotInput {
		t.Fatalf("Up #2 = %q, want %q", got, gotInput)
	}
	// Extra Up stays clamped on oldest entry.
	m = press(t, m, "up")
	if got := string(m.mentorPop.input.text); got != gotInput {
		t.Fatalf("Up #3 (clamped) = %q, want %q", got, gotInput)
	}
	// Down steps forward, then restores the live draft!
	m = press(t, m, "down")
	if got := string(m.mentorPop.input.text); got != "second line1\nsecond line2" {
		t.Fatalf("Down #1 = %q, want %q", got, "second line1\nsecond line2")
	}
	m = press(t, m, "down")
	if got := string(m.mentorPop.input.text); got != "draft question" {
		t.Fatalf("Down #2 (restore draft) = %q, want %q", got, "draft question")
	}
}

func TestAgentPopupPasteWrapsBracketedPaste(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY test runs on Unix")
	}
	m, dir := newTestModel(t, map[string]string{"main.go": "line1\nline2\n"})
	defer m.Close()
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	m = openFile(t, m, dir, "main.go")

	// Start a PTY script that enables bracketed paste (?2004h) and echoes raw bytes as hex/repr via cat -v.
	m.launchAgentSession("BracketTest", "shell", []string{
		"/bin/sh", "-c", `printf '\033[?2004h'; stty -echo raw; cat -v`,
	}, true)
	sess := m.agentView.sessions[0]
	// Wait briefly for the child to enable ?2004h and raw mode.
	time.Sleep(150 * time.Millisecond)

	m.openAgentSessionPopup(sess.ID)
	m.localClip = "alpha\nbeta"
	m.clip = &fakeClipboard{err: errors.New("no system clipboard")} // force fallback to localClip on Ctrl+V

	// Ctrl+V in live agent popup must wrap in ESC[200~ ... ESC[201~ (shown as ^[[200~ by cat -v).
	m = press(t, m, "ctrl+v")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		v := viewText(m)
		if strings.Contains(v, "^[[200~") && strings.Contains(v, "^[[201~") {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("expected bracketed paste markers (^[[200~ ... ^[[201~) in agent popup PTY:\n%s", viewText(m))
}

func TestAIChatOutputTraverseSelectAndMeowMode(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n"})
	m.clip = &fakeClipboard{}
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	m = openFile(t, m, dir, "main.go")

	// Open AI Chat and populate output lines.
	m = press(t, m, "alt+g")
	m.ensureMentorWorkspace().genericMsgs = []mentor.Message{
		{Role: "user", Content: "Show a command"},
		{Role: "assistant", Content: "Run alpha beta gamma\nSecond line here"},
	}
	m = press(t, m, "esc") // enter nav mode

	// 1) Entering with 'v' enters cursor-only browse mode (NOT selecting), matching hover popups.
	m = press(t, m, "v")
	if !m.mentorPop.sel.active || m.mentorPop.sel.selecting {
		t.Fatalf("expected 'v' to enter cursor-only browse mode without selecting: %+v", m.mentorPop.sel)
	}
	if !strings.Contains(viewText(m), "(browse)") {
		t.Fatalf("expected (browse) indicator in popup title:\n%s", viewText(m))
	}
	m = press(t, m, "down", "down", "home")
	m = press(t, m, "shift+right", "shift+right", "shift+right")
	if !m.mentorPop.sel.selecting {
		t.Fatal("expected Shift+Right to start selection")
	}
	m = press(t, m, "y")
	if m.localClip == "" {
		t.Fatal("expected y to copy selected text from AI chat output")
	}

	// Second 'v' inside browse mode toggles visual selection, just like hover popups.
	m = press(t, m, "v")
	if !m.mentorPop.sel.selecting || !m.mentorPop.sel.visual {
		t.Fatalf("expected second 'v' to toggle visual selection: %+v", m.mentorPop.sel)
	}
	m = press(t, m, "esc", "esc")
	if m.mentorPop.sel.active {
		t.Fatal("expected Esc twice to clear selection then exit browse mode")
	}

	// 2) Meow mode enabled: 'v' enters visual select, 'w' / 'x' select words/lines, 'y' copies!
	m.cfg.ModalMode = "meow"
	m.meowNormal = true
	m = press(t, m, "f")
	m = press(t, m, "down", "down", "0", "w")
	if !m.mentorPop.sel.selecting {
		t.Fatalf("expected Meow 'w' inside AI chat output to select a word: %+v", m.mentorPop.sel)
	}
	m = press(t, m, "y")
	if strings.TrimSpace(m.localClip) == "" {
		t.Fatalf("expected Meow word copy from AI chat, got %q", m.localClip)
	}
	// 'x' selects whole line in Meow mode; Esc clears selection first, second Esc exits browse mode.
	m = press(t, m, "x")
	if !m.mentorPop.sel.selecting {
		t.Fatal("expected Meow 'x' to select line in AI chat output")
	}
	m = press(t, m, "esc")
	if !m.mentorPop.sel.active || m.mentorPop.sel.selecting {
		t.Fatalf("first Esc should clear selection and keep browse mode: %+v", m.mentorPop.sel)
	}
	m = press(t, m, "esc")
	if m.mentorPop.sel.active {
		t.Fatal("second Esc should exit browse mode")
	}
}

func TestAgentPopupFreezeSelectAndCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY test runs on Unix")
	}
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n"})
	defer m.Close()
	m.clip = &fakeClipboard{}
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	m = openFile(t, m, dir, "main.go")

	m.launchAgentSession("OutputAgent", "shell", []string{
		"/bin/sh", "-c", `printf 'TOKEN_ONE TOKEN_TWO\n'; sleep 30`,
	}, true)
	sess := m.agentView.sessions[0]
	m.openAgentSessionPopup(sess.ID)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(viewText(m), "TOKEN_ONE") {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	// Exit PTY typing with Ctrl+\, freeze with 'f', select word with 'w' in Meow mode, copy with 'y'!
	m.cfg.ModalMode = "meow"
	m.meowNormal = true
	m = press(t, m, `ctrl+\`, "f")
	if !m.mentorPop.sel.active || len(m.mentorPop.frozenLines) == 0 {
		t.Fatalf("expected frozen snapshot active: sel=%+v frozen=%d", m.mentorPop.sel, len(m.mentorPop.frozenLines))
	}
	if !strings.Contains(viewText(m), "frozen") {
		t.Fatalf("expected frozen indicator in agent popup title:\n%s", viewText(m))
	}
	m = press(t, m, "0", "w", "y")
	if !strings.Contains(m.localClip, "TOKEN_ONE") {
		t.Fatalf("expected copied token from frozen agent output, got %q", m.localClip)
	}
	// Esc unfreezes cleanly.
	m = press(t, m, "esc")
	if m.mentorPop.sel.active || len(m.mentorPop.frozenLines) != 0 {
		t.Fatalf("expected Esc to unfreeze agent popup: sel=%+v frozen=%d", m.mentorPop.sel, len(m.mentorPop.frozenLines))
	}
}

func TestEditorCursorBarVsMeowNormalBlock(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"main.go": "hello world\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	m = openFile(t, m, dir, "main.go")
	m.cur = buffer.Pos{Line: 0, Col: 2}

	// 1) Non-Meow mode: bar (line) hardware cursor, NOT block cursor.
	if m.editorUsesBlockCursor() {
		t.Fatal("non-Meow mode must use bar cursor, not block")
	}
	c := m.View().Cursor
	if c == nil || c.Shape != tea.CursorBar {
		t.Fatalf("non-Meow View().Cursor = %+v, want CursorBar", c)
	}

	// 2) Meow NORMAL mode: block cursor (hardware cursor hidden).
	m.cfg.ModalMode = "meow"
	m.meowNormal = true
	if !m.editorUsesBlockCursor() {
		t.Fatal("Meow NORMAL mode must use block cursor")
	}
	if c := m.View().Cursor; c != nil {
		t.Fatalf("Meow NORMAL View().Cursor = %+v, want nil (block cell rendered)", c)
	}

	// 3) Meow INSERT mode ('i'): bar (line) hardware cursor, NOT block cursor.
	m = press(t, m, "i")
	if m.meowNormal || m.editorUsesBlockCursor() {
		t.Fatal("Meow INSERT mode must use bar cursor, not block")
	}
	c = m.View().Cursor
	if c == nil || c.Shape != tea.CursorBar {
		t.Fatalf("Meow INSERT View().Cursor = %+v, want CursorBar", c)
	}

	// 4) Back to Meow NORMAL ('esc'): block cursor returns.
	m = press(t, m, "esc")
	if !m.meowNormal || !m.editorUsesBlockCursor() {
		t.Fatal("expected Meow NORMAL block cursor after Esc")
	}
	if c := m.View().Cursor; c != nil {
		t.Fatalf("Meow NORMAL after Esc View().Cursor = %+v, want nil", c)
	}
}

func TestAIChatSmartCopyAndPopupExpandToggle(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n"})
	m.clip = &fakeClipboard{}
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 34})
	m = openFile(t, m, dir, "main.go")

	m = press(t, m, "alt+g")
	reply := "Here is the helper:\n\n```go\nfunc double(x int) int {\n\treturn x * 2\n}\n```\n\nHope that helps!"
	m.ensureMentorWorkspace().genericMsgs = []mentor.Message{
		{Role: "user", Content: "Write double(x)"},
		{Role: "assistant", Content: reply},
	}
	m = press(t, m, "esc") // nav mode

	// 'y' copies the last assistant reply directly.
	m = press(t, m, "y")
	if m.localClip != reply {
		t.Fatalf("'y' copied %q, want last reply %q", m.localClip, reply)
	}

	// 'Y' copies ONLY the last fenced code block!
	m = press(t, m, "Y")
	wantCode := "func double(x int) int {\n\treturn x * 2\n}"
	if m.localClip != wantCode {
		t.Fatalf("'Y' copied %q, want code block %q", m.localClip, wantCode)
	}

	// 'z' toggles popup between compact and expanded dimensions; unfocusing back
	// to editor automatically collapses back to compact pinned size!
	compW, _, compH := m.mentorPopupDimensions(m.totalEditorWidth(), m.bodyHeight())
	m = press(t, m, "z")
	if !m.mentorPop.expanded {
		t.Fatal("expected 'z' to expand AI Chat popup")
	}
	expW, _, expH := m.mentorPopupDimensions(m.totalEditorWidth(), m.bodyHeight())
	if expW <= compW || expH <= compH {
		t.Fatalf("expected expanded dims (%dx%d) > compact (%dx%d)", expW, expH, compW, compH)
	}
	m = press(t, m, "esc") // return focus to editor
	if m.mentorPop.focused || m.mentorPop.expanded {
		t.Fatalf("expected unfocusing back to editor to collapse expanded popup: focused=%v expanded=%v", m.mentorPop.focused, m.mentorPop.expanded)
	}
	pinW, _, pinH := m.mentorPopupDimensions(m.totalEditorWidth(), m.bodyHeight())
	if pinW > compW || pinH > compH {
		t.Fatalf("expected pinned popup to be compact (%dx%d <= %dx%d)", pinW, pinH, compW, compH)
	}
}

func TestAIChatUnfocusesWhileStreamingAndCompletesInBackground(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	m = openFile(t, m, dir, "main.go")

	release := make(chan struct{})
	fb := &fakeMentorBackend{
		fn: func(_ mentor.ChatRequest, onDelta func(string)) {
			onDelta("Starting...")
			<-release
			onDelta(" finished in background!")
		},
	}
	m.ensureMentorWorkspace().backendFactory = func(config.MentorConfig) (mentor.ChatBackend, error) {
		return fb, nil
	}

	// Ask a question in AI Chat.
	m = press(t, m, "alt+g")
	m = typeText(t, m, "Explain goroutines")
	next, streamCmd := m.Update(key("enter"))
	m = next.(Model)

	// While still streaming, press Esc to return focus to the editor WITHOUT cancelling!
	if m.mentor.activeStream == nil {
		t.Fatal("expected active stream after Enter")
	}
	m = press(t, m, "esc")
	if m.mentorPop == nil || m.mentorPop.focused {
		t.Fatalf("expected popup pinned/unfocused after Esc while streaming: %+v", m.mentorPop)
	}
	if m.mentor.activeStream == nil {
		t.Fatal("Esc must NOT cancel in-flight AI stream when returning to editor")
	}

	// User can edit code freely while AI is still generating!
	m = typeText(t, m, "// coding while waiting\n")
	if !strings.Contains(m.buf.Text(), "// coding while waiting") {
		t.Fatalf("expected editor typing while AI streams in background, buf=%q", m.buf.Text())
	}

	// Let the stream finish while popup remains unfocused, and verify reply completes!
	close(release)
	m = drainMentorStream(t, m, streamCmd)
	if m.mentor.activeStream != nil {
		t.Fatal("expected stream finished")
	}
	msgs := m.mentorMarkMessages(mentorGenericMarkID)
	if len(msgs) != 2 || !strings.Contains(msgs[1].Content, "finished in background!") {
		t.Fatalf("expected completed background reply, got %+v", msgs)
	}
	if !strings.Contains(viewText(m), "finished in background!") {
		t.Fatalf("expected completed reply visible in pinned popup:\n%s", viewText(m))
	}
}

func TestMentorPopupAutoHidesForOtherPopupsAndRestores(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	m, dir := newTestModel(t, map[string]string{
		"main.go":  "package main\n\nfunc main() {}\n",
		"other.go": "package main\n\nfunc helper() {}\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	m = openFile(t, m, dir, "main.go")

	// Open AI Chat and populate a message so we can verify state survives yielding.
	m = press(t, m, "alt+g")
	m.ensureMentorWorkspace().genericMsgs = []mentor.Message{
		{Role: "user", Content: "Keep this chat"},
		{Role: "assistant", Content: "UNIQUE_CHAT_PAYLOAD"},
	}
	if !strings.Contains(viewText(m), "UNIQUE_CHAT_PAYLOAD") {
		t.Fatalf("expected AI Chat visible before invoking another popup:\n%s", viewText(m))
	}

	// 1) Pressing Ctrl+K (Which-Key) hides AI Chat cleanly so Which-Key renders alone.
	m = press(t, m, "ctrl+k")
	if !m.mentorPopupYielded() {
		t.Fatal("expected mentorPopupYielded() true while Ctrl+K Which-Key is open")
	}
	wkView := viewText(m)
	if strings.Contains(wkView, "UNIQUE_CHAT_PAYLOAD") {
		t.Fatalf("AI Chat must auto-hide while Which-Key is open:\n%s", wkView)
	}

	// 2) Invoking Quick Open (Ctrl+K p) keeps AI Chat hidden AND routes typing straight to Quick Open!
	m = press(t, m, "p")
	if m.quick == nil || !m.mentorPopupYielded() {
		t.Fatalf("expected Quick Open active and AI Chat yielded: quick=%v yielded=%v", m.quick != nil, m.mentorPopupYielded())
	}
	m = typeText(t, m, "other")
	qoView := viewText(m)
	if strings.Contains(qoView, "UNIQUE_CHAT_PAYLOAD") || !strings.Contains(qoView, "other.go") {
		t.Fatalf("expected Quick Open cleanly visible without AI Chat blocking it:\n%s", qoView)
	}
	if !strings.Contains(qoView, "◆ AI") {
		t.Fatalf("expected subtle ◆ AI status badge while yielded:\n%s", qoView)
	}

	// 3) Closing Quick Open with Esc automatically restores AI Chat with its full state intact!
	m = press(t, m, "esc")
	if m.quick != nil || m.mentorPopupYielded() {
		t.Fatalf("expected Quick Open closed and AI Chat restored: quick=%v yielded=%v", m.quick != nil, m.mentorPopupYielded())
	}
	restored := viewText(m)
	if !strings.Contains(restored, "UNIQUE_CHAT_PAYLOAD") {
		t.Fatalf("expected AI Chat automatically restored after closing Quick Open:\n%s", restored)
	}

	// 4) Same for Find (Ctrl+K f) while AI Chat is pinned: Find takes keys, AI Chat hides, Esc restores!
	m = press(t, m, "esc", "esc") // unfocus/pin AI Chat
	m = press(t, m, "ctrl+k", "f")
	if m.find == nil || !m.mentorPopupYielded() {
		t.Fatalf("expected Find active and pinned AI Chat yielded: find=%v yielded=%v", m.find != nil, m.mentorPopupYielded())
	}
	if strings.Contains(viewText(m), "UNIQUE_CHAT_PAYLOAD") {
		t.Fatalf("pinned AI Chat must auto-hide while Find bar is open:\n%s", viewText(m))
	}
	m = press(t, m, "esc")
	if !strings.Contains(viewText(m), "UNIQUE_CHAT_PAYLOAD") {
		t.Fatalf("pinned AI Chat must restore automatically when Find closes:\n%s", viewText(m))
	}
}
