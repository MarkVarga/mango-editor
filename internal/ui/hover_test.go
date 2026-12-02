package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"vsgo/internal/buffer"
	"vsgo/internal/lsp"
	"vsgo/internal/lsp/lsptest"
)

// hoverModel opens a.go with the fake server answering hovers in mode.
// The returned cmd must be pumped (pumpScript) to start the server.
func hoverModel(t *testing.T, mode string) (Model, string, tea.Cmd) {
	t.Helper()
	m, dir := newTestModel(t, map[string]string{"a.go": defSrc, "other.go": otherSrc})
	t.Setenv(lsptest.HoverEnvVar, mode)
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	return m, dir, cmd
}

func hovered(m Model) bool { return m.hover != nil }

// pressNoRun presses keys without running the commands they return.
func pressNoRun(m Model, strokes ...string) Model {
	for _, s := range strokes {
		next, _ := m.Update(key(s))
		m = next.(Model)
	}
	return m
}

func TestChordShowsHover(t *testing.T) {
	m, _, cmd := hoverModel(t, "markdown")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "ctrl+i")},
		step{when: hovered},
	)
	want := lsp.HoverPart{Kind: "markdown", Value: lsptest.HoverMarkdown}
	if len(m.hover.parts) != 1 || m.hover.parts[0] != want || m.hover.tab != m.tab || m.hover.version != m.buf.Version || m.hover.focused || m.status != "" {
		t.Fatalf("hover = %+v status=%q", m.hover, m.status)
	}
}

func TestChordTabShowsHover(t *testing.T) {
	m, _, cmd := hoverModel(t, "markdown")
	pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "tab")},
		step{when: hovered},
	)
}

func TestChordTabDoesNotInsert(t *testing.T) {
	for name, pre := range map[string][]string{"no selection": nil, "selection": {"shift+right", "shift+right"}} {
		t.Run(name, func(t *testing.T) {
			m, _, cmd := hoverModel(t, "slow")
			m = pumpScript(t, m, cmd, step{when: ready})
			before := m.buf.Text()
			m = pressNoRun(m, pre...)
			m = pressNoRun(m, "ctrl+k", "tab") // the request cmd is never run
			if m.buf.Text() != before || m.buf.Version != 0 {
				t.Fatalf("text changed: %q", m.buf.Text())
			}
			if m.status != hoverWaiting {
				t.Fatalf("no request sent: status %q", m.status)
			}
		})
	}
}

func TestChordStatus(t *testing.T) {
	m, _, cmd := hoverModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready})
	next, c := m.Update(key("ctrl+k"))
	m = next.(Model)
	if c != nil || m.status != "Ctrl+K pressed, waiting for the second key…" || !m.chordArmed {
		t.Fatalf("status=%q armed=%v", m.status, m.chordArmed)
	}
}

func TestChordUnknownKeySwallowed(t *testing.T) {
	m, _, cmd := hoverModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready})
	m = pressNoRun(m, "ctrl+k", "x")
	if m.status != "Ctrl+K x is not a command" || m.buf.Text() != defSrc || m.chordArmed {
		t.Fatalf("status=%q text=%q armed=%v", m.status, m.buf.Text(), m.chordArmed)
	}
	next, _ := m.Update(runes("y"))
	if !strings.HasPrefix(next.(Model).buf.Text(), "y") {
		t.Fatalf("chord not disarmed: %q", next.(Model).buf.Text())
	}
}

func TestChordEscCancels(t *testing.T) {
	m, _, cmd := hoverModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready})
	m = pressNoRun(m, "ctrl+k", "esc")
	if m.status != "" || m.chordArmed || m.buf.Text() != defSrc {
		t.Fatalf("status=%q armed=%v", m.status, m.chordArmed)
	}
}

func TestChordGlobalKeyDisarmsAndRuns(t *testing.T) {
	m, _, cmd := hoverModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready})
	m = pressNoRun(m, "ctrl+k", "ctrl+b")
	if m.chordArmed || m.focus != focusTree || m.status != "" {
		t.Fatalf("armed=%v focus=%v status=%q", m.chordArmed, m.focus, m.status)
	}
}

func TestIsGlobalKey(t *testing.T) {
	for _, k := range []string{"ctrl+q", "ctrl+s", "ctrl+w", "ctrl+b", "ctrl+tab", "ctrl+shift+tab", "ctrl+pgdown", "ctrl+pgup", "alt+left", "alt+right", "alt+b", "alt+f", "f12"} {
		if !isGlobalKey(k) {
			t.Errorf("%s should be global", k)
		}
	}
	for _, k := range []string{"x", "tab", "ctrl+i", "esc", "ctrl+k", "up"} {
		if isGlobalKey(k) {
			t.Errorf("%s should not be global", k)
		}
	}
}

func TestCtrlKInTreeDoesNothing(t *testing.T) {
	m, _, cmd := hoverModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready, act: pressAct("ctrl+b")})
	next, c := m.Update(key("ctrl+k"))
	m = next.(Model)
	if c != nil || m.chordArmed || m.status != "" {
		t.Fatalf("armed=%v status=%q", m.chordArmed, m.status)
	}
}

func TestHoverNoInformation(t *testing.T) {
	for _, mode := range []string{"null", "blank"} {
		t.Run(mode, func(t *testing.T) {
			m, _, cmd := hoverModel(t, mode)
			m = pumpScript(t, m, cmd,
				step{when: ready, act: pressAct("ctrl+k", "ctrl+i")},
				step{when: func(m Model) bool { return m.status == "no hover information" }},
			)
			if m.hover != nil {
				t.Fatal("box opened")
			}
		})
	}
}

func TestHoverServerError(t *testing.T) {
	m, _, cmd := hoverModel(t, "error")
	pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "ctrl+i")},
		step{when: func(m Model) bool {
			return strings.HasPrefix(m.status, "hover failed: ") && strings.Contains(m.status, "boom")
		}},
	)
}

func TestHoverTimeout(t *testing.T) {
	m, _, cmd := hoverModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready})
	m.hoverTimeout = 300 * time.Millisecond
	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: pressAct("ctrl+k", "ctrl+i")},
		step{when: func(m Model) bool { return m.status == "hover failed: timed out" }},
	)
	if m.hover != nil {
		t.Fatal("box opened")
	}
}

func TestHoverTypingNotBlockedWhileWaiting(t *testing.T) {
	m, _, cmd := hoverModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready})
	start := time.Now()
	m = pressNoRun(m, "ctrl+k", "ctrl+i") // the request cmd is never run: it would block
	next, _ := m.Update(runes("z"))
	m = next.(Model)
	if !strings.HasPrefix(m.buf.Text(), "z") || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("typing blocked or lost: %q after %v", m.buf.Text(), time.Since(start))
	}
}

func TestHoverNoServer(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": "x"})
	m = openFile(t, m, dir, "a.txt")
	m = press(t, m, "ctrl+k", "ctrl+i")
	if m.status != "no language server for this file" {
		t.Fatalf("status = %q", m.status)
	}
}

func TestHoverNotReady(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": defSrc})
	t.Setenv(lsptest.HoverEnvVar, "markdown")
	withFakeServer(t, m, "slowinit")
	m, _ = openViaTree(t, m, "a.go") // server still starting
	m = pressNoRun(m, "ctrl+k", "ctrl+i")
	if m.status != "no hover: gopls is not ready" {
		t.Fatalf("status = %q", m.status)
	}
}

func TestHoverUnsyncedTabNotReady(t *testing.T) {
	m, dir, cmd := hoverModel(t, "markdown")
	m = pumpScript(t, m, cmd, step{when: ready})
	if err := m.OpenFile(filepath.Join(dir, "other.go")); err != nil { // server has not seen this tab yet
		t.Fatal(err)
	}
	m = pressNoRun(m, "ctrl+k") // the sync after this key sends didOpen
	m.lspSynced = false         // so pretend it has not happened yet
	m = pressNoRun(m, "ctrl+i")
	if m.status != "no hover: gopls is not ready" {
		t.Fatalf("status = %q", m.status)
	}
}

// chordReply sends the hover request and returns its reply without delivering it.
func chordReply(t *testing.T, m Model) (Model, hoverMsg) {
	t.Helper()
	next, _ := m.Update(key("ctrl+k"))
	next, c := next.(Model).Update(key("ctrl+i"))
	m = next.(Model)
	ch := make(chan tea.Msg, 1)
	go func() { ch <- c() }()
	select {
	case msg := <-ch:
		return m, msg.(hoverMsg)
	case <-time.After(5 * time.Second):
		t.Fatal("no reply")
	}
	return m, hoverMsg{}
}

func TestStaleHoverReplyIgnored(t *testing.T) {
	for name, moveOn := range map[string][]string{
		"typed":        {"x"},
		"deleted":      {"delete"}, // text changes, cursor stays
		"cursor moved": {"right"},
		"tab switch":   {"ctrl+pgdown", "ctrl+pgup"},
		"to the tree":  {"ctrl+b", "ctrl+b"},
		"F12 after":    {"f12"},
	} {
		t.Run(name, func(t *testing.T) {
			m, dir, cmd := hoverModel(t, "markdown")
			m = pumpScript(t, m, cmd, step{when: ready})
			if err := m.OpenFile(filepath.Join(dir, "other.go")); err != nil {
				t.Fatal(err)
			}
			m = press(t, m, "ctrl+pgup", "down") // back to a.go, cursor off the origin
			m, reply := chordReply(t, m)
			for _, s := range moveOn {
				if s == "x" {
					next, _ := m.Update(runes(s))
					m = next.(Model)
				} else {
					m = pressNoRun(m, s) // a second F12 sends a request we never deliver
				}
			}
			next, _ := m.Update(reply)
			m = next.(Model)
			if m.hover != nil {
				t.Fatal("stale reply opened the box")
			}
			if m.status == hoverWaiting {
				t.Fatal("waiting status left behind")
			}
		})
	}
}

func TestStaleF12ReplyAfterHoverIgnored(t *testing.T) {
	m, _, cmd := defModel(t, "one", nil)
	m = pumpScript(t, m, cmd, step{when: ready})
	m, reply := f12Reply(t, m)
	m = pressNoRun(m, "ctrl+k", "ctrl+i") // newer hover request; its cmd is never run
	next, _ := m.Update(reply)
	if got := next.(Model).cur; got != (buffer.Pos{}) {
		t.Fatalf("F12 reply jumped after a newer hover request: %v", got)
	}
}

func TestLoadingStatusClearedOnEdit(t *testing.T) {
	requests := map[string]struct {
		keys    []string
		waiting string
	}{
		"f12":   {[]string{"f12"}, defWaiting},
		"hover": {[]string{"ctrl+k", "ctrl+i"}, hoverWaiting},
	}
	moves := map[string][]string{
		"typing":      {"x"},
		"deleting":    {"delete"}, // text changes, cursor stays
		"cursor move": {"right"},
		"to the tree": {"ctrl+b"},
		"other tab":   {"ctrl+pgdown"},
	}
	for rname, req := range requests {
		for mname, keys := range moves {
			t.Run(rname+"/"+mname, func(t *testing.T) {
				m, dir, cmd := hoverModel(t, "slow")
				m = pumpScript(t, m, cmd, step{when: ready})
				if err := m.OpenFile(filepath.Join(dir, "other.go")); err != nil {
					t.Fatal(err)
				}
				m = press(t, m, "ctrl+pgup", "down")
				m = pressNoRun(m, req.keys...)
				if m.status != req.waiting {
					t.Fatalf("setup: status = %q", m.status)
				}
				for _, s := range keys {
					if s == "x" {
						next, _ := m.Update(runes(s))
						m = next.(Model)
					} else {
						m = pressNoRun(m, s)
					}
				}
				if m.status != "" {
					t.Fatalf("status = %q, want empty", m.status)
				}
			})
		}
	}
}
