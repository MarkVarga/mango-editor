package ui

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
)

const defSrc = "package a\n// doc\nfunc main() {}\n"
const otherSrc = "package a\n\n\nfunc other() {}\n"

// defModel opens a.go with the fake server answering definitions in mode.
// The returned cmd must be pumped (pumpScript) to start the server.
func defModel(t *testing.T, mode string, files map[string]string) (Model, string, tea.Cmd) {
	t.Helper()
	if files == nil {
		files = map[string]string{"a.go": defSrc, "other.go": otherSrc}
	}
	m, dir := newTestModel(t, files)
	t.Setenv(lsptest.DefEnvVar, mode)
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	return m, dir, cmd
}

func ready(m Model) bool { return m.lspSynced && m.lsp.clients["gopls"] != nil }

func pressAct(strokes ...string) func(Model) (Model, tea.Cmd) {
	return func(m Model) (Model, tea.Cmd) {
		var cmds []tea.Cmd
		for _, s := range strokes {
			next, c := m.Update(key(s))
			m = next.(Model)
			cmds = append(cmds, c)
		}
		return m, tea.Batch(cmds...)
	}
}

func notWaiting(m Model) bool { return m.status != "looking up definition…" }

func TestF12JumpsInSameFile(t *testing.T) {
	m, _, cmd := defModel(t, "one", nil)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "d")},
		step{when: func(m Model) bool { return m.cur == buffer.Pos{Line: 2, Col: 5} }},
	)
	if len(m.tabs) != 1 || m.status != "" {
		t.Fatalf("tabs=%v status=%q", tabNames(m), m.status)
	}
}

func TestF12OpensOtherFileTab(t *testing.T) {
	m, _, cmd := defModel(t, "other", nil)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "d")},
		step{when: func(m Model) bool { return activeName(m) == "other.go" }},
	)
	if m.cur != (buffer.Pos{Line: 3, Col: 1}) || len(m.tabs) != 2 || m.focus != focusEditor {
		t.Fatalf("cur=%v tabs=%v", m.cur, tabNames(m))
	}
}

func TestF12LinkUsesSelectionRange(t *testing.T) {
	m, _, cmd := defModel(t, "link", nil)
	pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "d")},
		step{when: func(m Model) bool { return m.cur == buffer.Pos{Line: 1, Col: 2} }},
	)
}

func TestF12NoResult(t *testing.T) {
	m, _, cmd := defModel(t, "null", nil)
	pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "d")},
		step{when: func(m Model) bool { return m.status == "no definition found" }},
	)
}

func TestF12ServerError(t *testing.T) {
	m, _, cmd := defModel(t, "error", nil)
	pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "d")},
		step{when: func(m Model) bool {
			return strings.HasPrefix(m.status, "definition failed: ") && strings.Contains(m.status, "boom")
		}},
	)
}

func TestF12NoServerForFile(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": "x"})
	m = openFile(t, m, dir, "a.txt")
	m = press(t, m, "ctrl+k", "d")
	if m.status != "no language server for this file" {
		t.Fatalf("status = %q", m.status)
	}
}

func TestF12ServerNotReady(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": defSrc})
	t.Setenv(lsptest.DefEnvVar, "one")
	withFakeServer(t, m, "slowinit")
	m, _ = openViaTree(t, m, "a.go") // server still starting
	next, _ := chordUpdate(m, "ctrl+k", "d")
	if got := next.(Model).status; got != "no definition: gopls is not ready" {
		t.Fatalf("status = %q", got)
	}
}

func TestCtrlKDWithoutFileShowsStatus(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": defSrc})
	next, c := chordUpdate(m, "ctrl+k", "d")
	m = next.(Model)
	if c != nil || m.status != "no file open" {
		t.Fatalf("cmd=%v status=%q", c != nil, m.status)
	}
}

func TestWaitingStatusShown(t *testing.T) {
	m, _, cmd := defModel(t, "slow", nil)
	m = pumpScript(t, m, cmd, step{when: ready})
	next, c := chordUpdate(m, "ctrl+k", "d")
	if c == nil || next.(Model).status != "looking up definition…" {
		t.Fatalf("cmd=%v status=%q", c != nil, next.(Model).status)
	}
}

func TestWaitingStatusClearedOnTyping(t *testing.T) {
	m, _, cmd := defModel(t, "slow", nil)
	m = pumpScript(t, m, cmd, step{when: ready})
	next, _ := chordUpdate(m, "ctrl+k", "d") // the request cmd is never run
	m = next.(Model)
	if m.status != defWaiting {
		t.Fatalf("setup: status = %q", m.status)
	}
	next, _ = m.Update(runes("x"))
	if got := next.(Model).status; got != "" {
		t.Fatalf("status after typing = %q, want empty", got)
	}
}

func TestSelfPointingF12NoHistory(t *testing.T) {
	m, _, cmd := defModel(t, "one", nil) // the server answers (2,5)
	m = pumpScript(t, m, cmd, step{when: ready, act: pressAct("down", "down", "right", "right", "right", "right", "right", "f12")},
		step{when: notWaiting})
	if m.cur != (buffer.Pos{Line: 2, Col: 5}) || len(m.back) != 0 {
		t.Fatalf("cur=%v back=%v", m.cur, m.back)
	}
	m = press(t, m, "alt+left")
	if m.cur != (buffer.Pos{Line: 2, Col: 5}) || m.status != "" {
		t.Fatalf("alt+left moved: cur=%v status=%q", m.cur, m.status)
	}
}

func TestNonFileURIStatus(t *testing.T) {
	m, _, cmd := defModel(t, "nonfile", nil)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "d")},
		step{when: func(m Model) bool { return m.status == "target is in jdt: (not a file)" }},
	)
	if len(m.tabs) != 1 || activeName(m) != "a.go" || m.cur != (buffer.Pos{}) {
		t.Fatalf("tabs=%v cur=%v", tabNames(m), m.cur)
	}
}

func TestStaleDefinitionReplyIgnored(t *testing.T) {
	for name, moveOn := range map[string][]string{
		"typed":        {"x"},
		"deleted":      {"delete"}, // text changes, cursor stays
		"cursor moved": {"right"},
		"second F12":   {"ctrl+k", "d"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, cmd := defModel(t, "one", nil)
			var (
				reply definitionMsg
				got   bool
			)
			m = pumpScript(t, m, cmd, step{when: ready})
			next, c := chordUpdate(m, "ctrl+k", "d")
			m = next.(Model)
			ch := make(chan tea.Msg, 1)
			go func() { ch <- c() }()
			select {
			case msg := <-ch:
				reply, got = msg.(definitionMsg)
			case <-time.After(5 * time.Second):
				t.Fatal("no reply")
			}
			if !got {
				t.Fatal("cmd did not return a definitionMsg")
			}
			for _, s := range moveOn {
				if s == "x" {
					next, _ = m.Update(runes(s))
				} else {
					next, _ = m.Update(key(s)) // a second F12 sends a new request we never deliver
				}
				m = next.(Model)
			}
			before := m.cur
			next, _ = m.Update(reply)
			m = next.(Model)
			if m.cur != before {
				t.Fatalf("stale reply moved the cursor %v -> %v", before, m.cur)
			}
		})
	}
}

func TestJumpReusesTabForDifferentSpelling(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("case-insensitive file systems only")
	}
	m, _, cmd := defModel(t, "upper", nil)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "d")},
		step{when: func(m Model) bool { return m.cur.Line == 1 }},
	)
	if len(m.tabs) != 1 {
		t.Fatalf("tabs = %v", tabNames(m))
	}
}

func TestJumpClampsPosition(t *testing.T) {
	m, _, cmd := defModel(t, "far", nil)
	pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "d")},
		step{when: func(m Model) bool { return notWaiting(m) && m.cur.Line == m.buf.LineCount()-1 }},
	)
}

func TestTypingNotBlockedWhileWaiting(t *testing.T) {
	m, _, cmd := defModel(t, "slow", nil)
	m = pumpScript(t, m, cmd, step{when: ready})
	m.defTimeout = 300 * time.Millisecond
	next, _ := chordUpdate(m, "ctrl+k", "d") // the request cmd is never run: it would block
	m = next.(Model)
	start := time.Now()
	next, _ = m.Update(runes("z"))
	m = next.(Model)
	if !strings.HasPrefix(m.buf.Text(), "z") || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("typing blocked or lost: %q after %v", m.buf.Text(), time.Since(start))
	}
}

func TestDefinitionTimeout(t *testing.T) {
	m, _, cmd := defModel(t, "slow", nil)
	m = pumpScript(t, m, cmd, step{when: ready})
	m.defTimeout = 300 * time.Millisecond
	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: pressAct("ctrl+k", "d")},
		step{when: func(m Model) bool { return m.status == "definition failed: timed out" }},
	)
}

// f12Reply presses F12 and returns the server's reply without delivering it.
func f12Reply(t *testing.T, m Model) (Model, definitionMsg) {
	t.Helper()
	next, c := chordUpdate(m, "ctrl+k", "d")
	m = next.(Model)
	ch := make(chan tea.Msg, 1)
	go func() { ch <- c() }()
	select {
	case msg := <-ch:
		return m, msg.(definitionMsg)
	case <-time.After(5 * time.Second):
		t.Fatal("no reply")
	}
	return m, definitionMsg{}
}

func TestReplyAfterLeavingAndReturningIgnored(t *testing.T) {
	m, dir, cmd := defModel(t, "one", nil)
	m = pumpScript(t, m, cmd, step{when: ready})
	if err := m.OpenFile(filepath.Join(dir, "other.go")); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "ctrl+pgup") // back to a.go, cursor (0,0)
	m, reply := f12Reply(t, m)
	m = press(t, m, "ctrl+pgdown", "ctrl+pgup")
	next, _ := m.Update(reply)
	if got := next.(Model).cur; got != (buffer.Pos{}) {
		t.Fatalf("jumped after leaving the tab: %v", got)
	}
}

func TestReplyWhileInTreeIgnored(t *testing.T) {
	m, _, cmd := defModel(t, "one", nil)
	m = pumpScript(t, m, cmd, step{when: ready})
	m, reply := f12Reply(t, m)
	m = press(t, m, "ctrl+k", "b")
	next, _ := m.Update(reply)
	m = next.(Model)
	if m.focus != focusTree || m.cur != (buffer.Pos{}) {
		t.Fatalf("focus=%v cur=%v", m.focus, m.cur)
	}
}

func TestReplyAfterHistoryMoveIgnored(t *testing.T) {
	m, _, cmd := defModel(t, "one", nil)
	m = pumpScript(t, m, cmd, step{when: ready})
	m.back = []place{{path: m.buf.Path}} // a history entry at the very same spot
	m, reply := f12Reply(t, m)
	m = press(t, m, "alt+left")
	next, _ := m.Update(reply)
	if got := next.(Model).cur; got != (buffer.Pos{}) {
		t.Fatalf("jumped after a history move: %v", got)
	}
}
