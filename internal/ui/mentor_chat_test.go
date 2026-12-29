package ui

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/mentor"
)

type fakeMentorBackend struct {
	mu   sync.Mutex
	reqs []mentor.ChatRequest
	fn   func(req mentor.ChatRequest, onDelta func(string))
}

func (f *fakeMentorBackend) ID() string   { return "fake" }
func (f *fakeMentorBackend) Name() string { return "FakeMentor" }
func (f *fakeMentorBackend) Stream(_ context.Context, req mentor.ChatRequest, onDelta func(string)) (string, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	f.mu.Unlock()
	if f.fn != nil {
		f.fn(req, onDelta)
	}
	return "", nil
}

func drainMentorStream(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	for i := 0; i < 20 && cmd != nil; i++ {
		msg := cmd()
		if msg == nil {
			break
		}
		var next tea.Model
		next, cmd = m.Update(msg)
		m = next.(Model)
		if m.mentor == nil || m.mentor.activeStream == nil {
			break
		}
	}
	return m
}

func TestMentorPopupStreamingChatReviewAndIsolation(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	m, dir := newTestModel(t, map[string]string{
		"a.go": "package main\n\nfunc first() int {\n\treturn 0\n}\n\nfunc second() int {\n\treturn 0\n}\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 30})

	guideDir, err := mentor.GuidesDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := mentor.Guide{
		Version: 1,
		ID:      "chat-demo",
		Title:   "Chat Demo",
		Marks: []mentor.Mark{
			{ID: "m1", Order: 1, File: "a.go", Line: 3, EndLine: 5, Title: "Implement first()", Instructions: "Return 42."},
			{ID: "m2", Order: 2, File: "a.go", Line: 7, EndLine: 9, Title: "Implement second()", Instructions: "Call first()."},
		},
	}
	if err := mentor.SaveGuide(filepath.Join(guideDir, "chat-demo.json"), g); err != nil {
		t.Fatal(err)
	}
	m.reloadMentorGuides(false)

	fb := &fakeMentorBackend{
		fn: func(req mentor.ChatRequest, onDelta func(string)) {
			onDelta("Reply for ")
			onDelta(req.Mark.ID + ": ")
			onDelta("looks good!")
		},
	}
	m.mentor.backendFactory = func(config.MentorConfig) (mentor.ChatBackend, error) {
		return fb, nil
	}

	// Open a.go, make an UNSAVED edit on line 4, and add a live LSP diagnostic on line 4.
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 3, Col: len(m.buf.Line(3))}
	m = typeText(t, m, " // unsaved-edit")
	m.lsp.diags[m.bufKey] = []lsp.Diagnostic{
		{
			Range:    lsp.Range{Start: lsp.Position{Line: 3, Character: 1}, End: lsp.Position{Line: 3, Character: 8}},
			Severity: lsp.SeverityWarning,
			Message:  "unused magic zero",
		},
	}

	// Open popup on mark m1 and press 'r' (Review My Code).
	m.cur = buffer.Pos{Line: 2, Col: 0}
	m = press(t, m, "alt+m")
	if m.mentorPop == nil || m.mentorPop.markID != "m1" {
		t.Fatalf("expected m1 popup open, got %+v", m.mentorPop)
	}
	var cmd tea.Cmd
	next, cmd := m.Update(key("r"))
	m = next.(Model)
	m = drainMentorStream(t, m, cmd)

	// Verify live unsaved buffer + LSP diagnostic were injected into the review request.
	fb.mu.Lock()
	if len(fb.reqs) != 1 {
		fb.mu.Unlock()
		t.Fatalf("expected 1 review request, got %d", len(fb.reqs))
	}
	req1 := fb.reqs[0]
	fb.mu.Unlock()
	if !strings.Contains(req1.CodeSnippet, "unsaved-edit") {
		t.Fatalf("expected unsaved buffer content in review snippet:\n%s", req1.CodeSnippet)
	}
	if len(req1.Diagnostics) != 1 || !strings.Contains(req1.Diagnostics[0], "unused magic zero") {
		t.Fatalf("expected live LSP diagnostic attached, got %+v", req1.Diagnostics)
	}

	// Popup displays the streamed reply and saved state has 2 messages (user + assistant) for m1.
	v := viewText(m)
	if !strings.Contains(v, "Reply for m1: looks good!") {
		t.Fatalf("expected streamed reply in popup:\n%s", v)
	}
	if got := len(m.mentorMarkMessages("m1")); got != 2 {
		t.Fatalf("expected 2 persisted messages for m1, got %d", got)
	}

	// Press 'i' to type a follow-up question on m1 and press Enter.
	m = press(t, m, "i")
	m = typeText(t, m, "Should I add a helper?")
	next, cmd = m.Update(key("enter"))
	m = next.(Model)
	m = drainMentorStream(t, m, cmd)

	fb.mu.Lock()
	if len(fb.reqs) != 2 {
		fb.mu.Unlock()
		t.Fatalf("expected 2 requests, got %d", len(fb.reqs))
	}
	req2 := fb.reqs[1]
	fb.mu.Unlock()
	if len(req2.History) != 2 {
		t.Fatalf("expected m1 follow-up to include 2 prior messages, got %d", len(req2.History))
	}

	// Step to mark m2 ('n') -> verify strict per-mark isolation (m2 has 0 messages, does not see m1's chat!).
	m = press(t, m, "n")
	if m.mentorPop == nil || m.mentorPop.markID != "m2" {
		t.Fatalf("expected popup on m2, got %+v", m.mentorPop)
	}
	if got := len(m.mentorMarkMessages("m2")); got != 0 {
		t.Fatalf("expected m2 isolated with 0 messages, got %d", got)
	}
	m = press(t, m, "i")
	m = typeText(t, m, "Question on m2")
	next, cmd = m.Update(key("enter"))
	m = next.(Model)
	m = drainMentorStream(t, m, cmd)

	fb.mu.Lock()
	req3 := fb.reqs[2]
	fb.mu.Unlock()
	if len(req3.History) != 0 {
		t.Fatalf("expected m2 request history to be empty (isolated from m1), got %+v", req3.History)
	}

	// Step back to m1 ('p'), press 'x' to clear m1 chat, verify m2 chat remains untouched!
	m = press(t, m, "p", "x")
	if len(m.mentorMarkMessages("m1")) != 0 {
		t.Fatalf("expected m1 messages cleared after 'x', got %d", len(m.mentorMarkMessages("m1")))
	}
	if len(m.mentorMarkMessages("m2")) != 2 {
		t.Fatalf("expected m2 messages untouched after clearing m1, got %d", len(m.mentorMarkMessages("m2")))
	}

	// Mark m1 done and give m1 a fresh chat message, while m2 stays todo with 2 messages.
	m = press(t, m, "d", "i")
	m = typeText(t, m, "Final check on m1")
	next, cmd = m.Update(key("enter"))
	m = next.(Model)
	m = drainMentorStream(t, m, cmd)
	m = press(t, m, "esc")
	if m.mentor.marks[0].Status != mentor.StatusDone || len(m.mentorMarkMessages("m1")) != 2 || len(m.mentorMarkMessages("m2")) != 2 {
		t.Fatalf("unexpected pre-cleanup state: status=%v m1=%d m2=%d", m.mentor.marks[0].Status, len(m.mentorMarkMessages("m1")), len(m.mentorMarkMessages("m2")))
	}

	// Ctrl+K m c clears ONLY done marks' chat history (m1 cleared, m2 untouched, m1 stays done!).
	m = press(t, m, "ctrl+k", "m", "c")
	if len(m.mentorMarkMessages("m1")) != 0 || len(m.mentorMarkMessages("m2")) != 2 {
		t.Fatalf("after Ctrl+K m c: m1=%d (want 0), m2=%d (want 2)", len(m.mentorMarkMessages("m1")), len(m.mentorMarkMessages("m2")))
	}
	if m.mentor.marks[0].Status != mentor.StatusDone {
		t.Fatal("expected Ctrl+K m c to preserve m1 done status")
	}

	// Ctrl+K m x clears ALL marks' chat history (m2 now cleared too, m1 STILL stays done!).
	m = press(t, m, "ctrl+k", "m", "x")
	if len(m.mentorMarkMessages("m1")) != 0 || len(m.mentorMarkMessages("m2")) != 0 {
		t.Fatalf("after Ctrl+K m x: m1=%d m2=%d, want 0/0", len(m.mentorMarkMessages("m1")), len(m.mentorMarkMessages("m2")))
	}
	if m.mentor.marks[0].Status != mentor.StatusDone {
		t.Fatal("expected Ctrl+K m x to preserve m1 done status")
	}

	// Ctrl+K m R resets done marks back to todo separately!
	m = press(t, m, "ctrl+k", "m", "R")
	if m.mentor.marks[0].Status != mentor.StatusTodo || m.mentor.marks[1].Status != mentor.StatusTodo {
		t.Fatalf("after Ctrl+K m R: statuses=%v/%v, want todo/todo", m.mentor.marks[0].Status, m.mentor.marks[1].Status)
	}
}

func TestMentorBackendPickerSelectsOllama(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	m, _ := newTestModel(t, map[string]string{"a.go": "package main\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})

	// Ctrl+K m b opens backend picker; filter "ollama" and press Enter.
	m = press(t, m, "ctrl+k", "m", "b")
	if m.mentorPick == nil || m.mentorPick.mode != mentorPickBackends {
		t.Fatalf("expected backend picker open after Ctrl+K m b, got %+v", m.mentorPick)
	}
	m = typeText(t, m, "ollama")
	m = press(t, m, "enter")
	if m.mentorPick != nil {
		t.Fatal("expected backend picker closed after Enter")
	}
	if m.cfg.Mentor.Backend != "ollama" || m.cfg.Mentor.BaseURL != "http://localhost:11434/v1" {
		t.Fatalf("unexpected Mentor config after selecting Ollama: %+v", m.cfg.Mentor)
	}
}

func TestMentorPopupCachesBackendLookupAndAvoidsDuplicateHints(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	m, dir := newTestModel(t, map[string]string{"a.go": "package main\n\nfunc main() {}\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	guideDir, err := mentor.GuidesDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := mentor.Guide{
		Version: 1,
		ID:      "perf-check",
		Title:   "Perf Check",
		Marks:   []mentor.Mark{{ID: "m1", Order: 1, File: "a.go", Line: 3, Title: "Main", Instructions: "Write main."}},
	}
	if err := mentor.SaveGuide(filepath.Join(guideDir, "perf-check.json"), g); err != nil {
		t.Fatal(err)
	}
	m.reloadMentorGuides(false)

	lookups := 0
	m.mentor.backendFactory = func(config.MentorConfig) (mentor.ChatBackend, error) {
		lookups++
		return &fakeMentorBackend{}, nil
	}

	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 2, Col: 0}
	m = press(t, m, "alt+m")

	// All keybind hints live consistently in the bottom border, while the chat row stays a clean Ask > box.
	v := viewText(m)
	if !strings.Contains(v, "i chat · r review") || !strings.Contains(v, "Ask > Ask Mentor about this mark") {
		t.Fatalf("expected unified footer hints and clean Ask > input row:\n%s", v)
	}
	if strings.Contains(v, "i Ask Mentor") {
		t.Fatalf("keybind hints should not be duplicated in the chat input row:\n%s", v)
	}

	// Render multiple times while typing into chat input: backend lookup must stay cached at 1!
	m = press(t, m, "i")
	for _, ch := range "can you give me an example?" {
		m = typeText(t, m, string(ch))
		_ = viewText(m)
	}
	if lookups != 1 {
		t.Fatalf("expected backend lookup cached at 1 call across typing/renders, got %d", lookups)
	}
}

func TestMentorFreeformChatAndPinnedEditing(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	// No Mentor guide exists at all — standalone Alt+C chat works anywhere!
	m, dir := newTestModel(t, map[string]string{
		"util.go": "package main\n\nfunc sum(xs []int) int {\n\treturn 0\n}\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	m = openFile(t, m, dir, "util.go")
	m.cur = buffer.Pos{Line: 3, Col: 0}

	fb := &fakeMentorBackend{
		fn: func(req mentor.ChatRequest, onDelta func(string)) {
			onDelta("Use a simple for-range loop over `xs`.")
		},
	}
	m.ensureMentorWorkspace().backendFactory = func(config.MentorConfig) (mentor.ChatBackend, error) {
		return fb, nil
	}

	// Alt+C opens standalone Mentor Chat directly in typing mode!
	m = press(t, m, "alt+c")
	if m.mentorPop == nil || m.mentorPop.mode != mentorModeFreeform || !m.mentorPop.focused || !m.mentorPop.typing {
		t.Fatalf("expected Alt+C to open focused typing freeform chat, got %+v", m.mentorPop)
	}

	m = typeText(t, m, "How should I implement sum?")
	next, cmd := m.Update(key("enter"))
	m = next.(Model)
	m = drainMentorStream(t, m, cmd)

	if !strings.Contains(viewText(m), "Use a simple for-range loop") {
		t.Fatalf("expected freeform reply rendered in popup:\n%s", viewText(m))
	}
	fb.mu.Lock()
	if len(fb.reqs) != 1 || !strings.Contains(fb.reqs[0].CodeSnippet, "func sum(xs []int)") {
		fb.mu.Unlock()
		t.Fatalf("expected live buffer context injected into freeform chat, got %+v", fb.reqs)
	}
	fb.mu.Unlock()

	// Esc unfocuses chat popup so we can edit code while keeping the answer visible!
	m = press(t, m, "esc")
	if m.mentorPop == nil || m.mentorPop.focused {
		t.Fatalf("expected Esc to pin/unfocus freeform chat, got %+v", m.mentorPop)
	}
	if !strings.Contains(viewText(m), "Mentor Chat (pinned)") {
		t.Fatalf("expected pinned chat title while editing:\n%s", viewText(m))
	}

	// Type directly into the editor while chat stays pinned on screen!
	m = typeText(t, m, "// hi ")
	if !strings.Contains(m.buf.Text(), "// hi ") {
		t.Fatalf("expected editor typing to work while chat popup is pinned, buf=%q", m.buf.Text())
	}
	if m.mentorPop == nil {
		t.Fatal("expected pinned chat popup to remain visible after editing")
	}

	// Alt+C re-focuses chat; Esc exits typing; q explicitly closes it!
	m = press(t, m, "alt+c")
	if !m.mentorPop.focused || !m.mentorPop.typing {
		t.Fatalf("expected Alt+C to re-focus pinned chat in typing mode, got %+v", m.mentorPop)
	}
	m = press(t, m, "esc", "q")
	if m.mentorPop != nil {
		t.Fatal("expected 'q' to explicitly close freeform chat popup")
	}

	// Alt+G opens Generic AI Chat (no Mentor persona, no code snippet, isolated history from Alt+C).
	m = press(t, m, "alt+g")
	if m.mentorPop == nil || m.mentorPop.mode != mentorModeGeneric || !m.mentorPop.focused || !m.mentorPop.typing {
		t.Fatalf("expected Alt+G to open focused typing generic chat, got %+v", m.mentorPop)
	}
	m = typeText(t, m, "What is an HTTP 429?")
	next, cmd = m.Update(key("enter"))
	m = next.(Model)
	m = drainMentorStream(t, m, cmd)

	fb.mu.Lock()
	if len(fb.reqs) != 2 {
		fb.mu.Unlock()
		t.Fatalf("expected 2 total requests (freeform + generic), got %d", len(fb.reqs))
	}
	greq := fb.reqs[1]
	fb.mu.Unlock()
	if !greq.Generic || greq.CodeSnippet != "" || len(greq.History) != 0 {
		t.Fatalf("expected generic request with no code snippet and empty isolated history, got %+v", greq)
	}
	if !strings.Contains(mentor.BuildSystemPrompt(greq), "helpful AI assistant") || strings.Contains(mentor.BuildSystemPrompt(greq), "Mentor") {
		t.Fatalf("expected neutral system prompt for generic chat, got:\n%s", mentor.BuildSystemPrompt(greq))
	}
	if !strings.Contains(viewText(m), "AI Chat") {
		t.Fatalf("expected AI Chat title in generic popup:\n%s", viewText(m))
	}
	// Closing AI Chat with 'q' discards ephemeral history.
	m = press(t, m, "q")
	if m.mentorPop != nil {
		t.Fatal("expected q to close AI Chat")
	}
	if len(m.mentorMarkMessages(mentorGenericMarkID)) != 0 {
		t.Fatalf("expected ephemeral AI Chat history wiped on close, got %d messages", len(m.mentorMarkMessages(mentorGenericMarkID)))
	}
}
