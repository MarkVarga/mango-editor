package ui

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"vsgo/internal/buffer"
	"vsgo/internal/lsp"
	"vsgo/internal/lsp/lsptest"
)

const compSrc = "package a\nx = \nq = \n"

// compFixture opens a.go (src) with the fake server answering completions in
// mode and logging requests. The cmd must be pumped (pumpScript).
func compFixture(t *testing.T, mode, src string) (Model, tea.Cmd, string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "comp.log")
	t.Setenv(lsptest.CompletionEnvVar, mode)
	t.Setenv(lsptest.CompletionCountFile, logPath)
	m, _ := newTestModel(t, map[string]string{"a.go": src, "b.go": src})
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	return m, cmd, logPath
}

func always(Model) bool { return true }

func applied(m Model) bool { return m.comp != nil && m.comp.applied }

// at puts the cursor on line:col, then presses the keys.
func at(line, col int, strokes ...string) func(Model) (Model, tea.Cmd) {
	return func(m Model) (Model, tea.Cmd) {
		m.cur = buffer.Pos{Line: line, Col: col}
		return pressAct(strokes...)(m)
	}
}

// readLog returns the fake server's request log, one entry per line.
func readLog(path string) []string {
	b, _ := os.ReadFile(path)
	s := strings.TrimSpace(string(b))
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// waitLog waits until the log has n lines starting with prefix and returns the
// whole log.
func waitLog(t *testing.T, path, prefix string, n int) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		lines := readLog(path)
		count := 0
		for _, l := range lines {
			if strings.HasPrefix(l, prefix) {
				count++
			}
		}
		if count >= n {
			return lines
		}
		if time.Now().After(deadline) {
			t.Fatalf("log has %d %q lines, want %d: %q", count, prefix, n, lines)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func shownLabels(m Model) []string {
	var out []string
	for _, i := range m.comp.shown {
		out = append(out, m.comp.list.Items[i].Label)
	}
	return out
}

// controlOpens proves the server was ready: typing a word start on the last
// line opens a session (negative tests would otherwise pass vacuously).
func controlOpens(t *testing.T, m Model) {
	t.Helper()
	if m.comp == nil {
		t.Fatal("control: a word start on a plain line did not open a session")
	}
}

func TestAutoOpenAtWordStart(t *testing.T) {
	m, cmd, logPath := compFixture(t, "items", compSrc)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "P")},
		step{when: applied},
	)
	if m.comp.manual || m.comp.anchor != (buffer.Pos{Line: 1, Col: 4}) || m.comp.line != 1 || m.status != "" {
		t.Fatalf("comp = %+v status=%q", m.comp, m.status)
	}
	if got := strings.Join(shownLabels(m), ","); got != "Print,Printf,Println,Sprint,apply" {
		t.Fatalf("shown = %s", got)
	}
	if lines := waitLog(t, logPath, "completion", 1); lines[len(lines)-1] != "completion 1:5 1" {
		t.Fatalf("log = %q", lines)
	}
}

func TestAutoOpenOnTriggerChar(t *testing.T) {
	m, cmd, logPath := compFixture(t, "items", "package a\nfunc f() {\n\tfmt\n}\n")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(2, 4, ".")},
		step{when: applied},
	)
	if m.comp.anchor != (buffer.Pos{Line: 2, Col: 5}) || len(m.comp.shown) != 5 {
		t.Fatalf("anchor = %v shown = %v", m.comp.anchor, m.comp.shown)
	}
	if lines := waitLog(t, logPath, "completion", 1); lines[len(lines)-1] != "completion 2:5 2" {
		t.Fatalf("log = %q", lines)
	}
}

func TestNoAutoOpenMidWord(t *testing.T) {
	m, cmd, _ := compFixture(t, "items", "package a\nx = ax\nq = \n")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "P")},
	)
	if m.comp != nil {
		t.Fatalf("session opened mid-word: %+v", m.comp)
	}
	m = pumpScript(t, m, nil, step{when: always, act: at(2, 4, "Z")})
	controlOpens(t, m)
}

func TestNoAutoOpenOnDigitsOnly(t *testing.T) {
	m, cmd, _ := compFixture(t, "items", compSrc)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "1", "2")},
	)
	if m.comp != nil {
		t.Fatalf("session opened on digits: %+v", m.comp)
	}
	m = pumpScript(t, m, nil, step{when: always, act: at(2, 4, "Z")})
	controlOpens(t, m)
}

func TestNoAutoOpenOnBackspaceOrPaste(t *testing.T) {
	m, cmd, _ := compFixture(t, "items", "package a\nx = Pa\nq = \n")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: func(m Model) (Model, tea.Cmd) {
			m.cur = buffer.Pos{Line: 1, Col: 6}
			var cmds []tea.Cmd
			for _, msg := range []tea.Msg{key("backspace"), key("ctrl+z"), runes("Pr")} {
				next, c := m.Update(msg)
				m = next.(Model)
				cmds = append(cmds, c)
				if m.comp != nil {
					t.Fatalf("session opened by %T %v: %+v", msg, msg, m.comp)
				}
			}
			return m, tea.Batch(cmds...)
		}},
	)
	m = pumpScript(t, m, nil, step{when: always, act: at(2, 4, "Z")})
	controlOpens(t, m)
}

func TestNoAutoOpenInCommentOrString(t *testing.T) {
	for name, src := range map[string]string{
		"comment": "package a\n// \nq = \n",
		"string":  "package a\nvar s = \"abc \nq = \n",
	} {
		t.Run(name, func(t *testing.T) {
			m, cmd, _ := compFixture(t, "items", src)
			col := map[string]int{"comment": 3, "string": 13}[name]
			m = pumpScript(t, m, cmd,
				step{when: ready, act: at(1, col, "P")},
			)
			if m.comp != nil {
				t.Fatalf("session opened in %s: %+v", name, m.comp)
			}
			m = pumpScript(t, m, nil, step{when: always, act: at(2, 4, "Z")})
			controlOpens(t, m)
		})
	}
}

func TestCtrlSpaceOpensAnywhere(t *testing.T) {
	cases := []struct {
		name, src string
		line, col int
		anchor    int
		logged    string
	}{
		{"empty spot", compSrc, 1, 4, 4, "completion 1:4 1"},
		{"mid word", "package a\nx = Prx\n", 1, 6, 4, "completion 1:6 1"},
		{"comment", "package a\n// \n", 1, 3, 3, "completion 1:3 1"},
	}
	for _, c := range cases {
		for _, k := range []string{"ctrl+space", "ctrl+@"} {
			t.Run(c.name+" "+k, func(t *testing.T) {
				m, cmd, logPath := compFixture(t, "items", c.src)
				m = pumpScript(t, m, cmd,
					step{when: ready, act: at(c.line, c.col, k)},
					step{when: applied},
				)
				if !m.comp.manual || m.comp.anchor != (buffer.Pos{Line: c.line, Col: c.anchor}) || len(m.comp.list.Items) != 5 {
					t.Fatalf("comp = %+v", m.comp)
				}
				if lines := waitLog(t, logPath, "completion", 1); lines[len(lines)-1] != c.logged {
					t.Fatalf("log = %q, want last %q", lines, c.logged)
				}
			})
		}
	}
}

func TestCtrlSpaceStatus(t *testing.T) {
	t.Run("no server", func(t *testing.T) {
		m, dir := newTestModel(t, map[string]string{"a.xyz": "x"})
		m = openFile(t, m, dir, "a.xyz")
		m = update(t, m, key("ctrl+space"))
		if m.status != "no language server for this file" {
			t.Fatalf("status = %q", m.status)
		}
	})
	t.Run("not ready", func(t *testing.T) {
		m, _, _ := compFixture(t, "items", compSrc) // server not started: cmd not pumped
		next, _ := m.Update(key("ctrl+space"))
		if got := next.(Model).status; got != "no completion: gopls is not ready" {
			t.Fatalf("status = %q", got)
		}
	})
	t.Run("does not offer", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "none", compSrc)
		m = pumpScript(t, m, cmd,
			step{when: ready, act: at(1, 4, "ctrl+space")},
		)
		if m.status != "no completion: gopls does not offer it" || m.comp != nil {
			t.Fatalf("status = %q comp = %+v", m.status, m.comp)
		}
	})
}

func TestCtrlSpaceNoSuggestions(t *testing.T) {
	m, cmd, _ := compFixture(t, "null", compSrc)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "ctrl+space")},
		step{when: func(m Model) bool { return m.status == "no suggestions" }},
	)
	if m.comp != nil {
		t.Fatalf("session kept after an empty manual reply: %+v", m.comp)
	}
}

func TestAutoEmptyReplyIsSilent(t *testing.T) {
	m, cmd, _ := compFixture(t, "null", compSrc)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "P")},
		step{when: applied},
	)
	if m.status != "" || m.comp.visible() {
		t.Fatalf("status = %q visible = %v", m.status, m.comp.visible())
	}
}

func TestCompletionFailedStatus(t *testing.T) {
	t.Run("manual error", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "error", compSrc)
		m = pumpScript(t, m, cmd,
			step{when: ready, act: at(1, 4, "ctrl+space")},
			step{when: func(m Model) bool { return m.comp == nil }},
		)
		if !strings.HasPrefix(m.status, "completion failed: ") || !strings.Contains(m.status, "boom") {
			t.Fatalf("status = %q", m.status)
		}
	})
	t.Run("manual timeout", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "slow", compSrc)
		m.compTimeout = 50 * time.Millisecond
		m = pumpScript(t, m, cmd,
			step{when: ready, act: at(1, 4, "ctrl+space")},
			step{when: func(m Model) bool { return m.comp == nil }},
		)
		if m.status != "completion failed: timed out" {
			t.Fatalf("status = %q", m.status)
		}
	})
	t.Run("auto error is silent", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "error", compSrc)
		m = pumpScript(t, m, cmd,
			step{when: ready, act: at(1, 4, "P")},
			step{when: func(m Model) bool { return m.comp == nil }},
		)
		if m.status != "" {
			t.Fatalf("status = %q", m.status)
		}
	})
	t.Run("auto timeout is silent", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "slow", compSrc)
		m.compTimeout = 50 * time.Millisecond
		m = pumpScript(t, m, cmd,
			step{when: ready, act: at(1, 4, "P")},
			step{when: func(m Model) bool { return m.comp == nil }},
		)
		if m.status != "" {
			t.Fatalf("status = %q", m.status)
		}
	})
}

func TestOneRequestPerWord(t *testing.T) {
	m, cmd, logPath := compFixture(t, "items", compSrc)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "P", "r", "i", "n")},
		step{when: applied, act: pressAct("t")},
	)
	if m.compSeq != 1 {
		t.Fatalf("compSeq = %d, want 1 request", m.compSeq)
	}
	waitLog(t, logPath, "completion", 1)
	time.Sleep(100 * time.Millisecond) // a wrongly sent second request would be logged by now
	n := 0
	for _, l := range readLog(logPath) {
		if strings.HasPrefix(l, "completion") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("log has %d completion requests", n)
	}
}

func TestIncompleteReasks(t *testing.T) {
	m, cmd, logPath := compFixture(t, "incomplete", compSrc)
	settled := func(m Model) bool { return applied(m) && !m.comp.pending }
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "P")},
		step{when: settled, act: pressAct("r")},
		step{when: func(m Model) bool { return settled(m) && m.compSeq == 2 }, act: pressAct("i")},
		step{when: func(m Model) bool { return settled(m) && m.compSeq == 3 }},
	)
	lines := waitLog(t, logPath, "completion", 3)
	var got []string
	for _, l := range lines {
		if strings.HasPrefix(l, "completion") {
			got = append(got, l)
		}
	}
	want := []string{"completion 1:5 1", "completion 1:6 3", "completion 1:7 3"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("requests = %q, want %q", got, want)
	}
	if g := strings.Join(shownLabels(m), ","); g != "Print,Printf,Println" {
		t.Fatalf("shown = %s", g)
	}
}

func TestReplyFilteredWithCurrentWord(t *testing.T) {
	m, cmd, _ := compFixture(t, "delay", compSrc)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "P", "r", "i")},
		step{when: applied},
	)
	if got := strings.Join(shownLabels(m), ","); got != "Print,Printf,Println,Sprint" {
		t.Fatalf("shown = %s", got)
	}
}

func TestReplyAfterWordEndedDropped(t *testing.T) {
	m, cmd, _ := compFixture(t, "slow", compSrc)
	var seq int
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "P")},
		step{when: always, act: func(m Model) (Model, tea.Cmd) {
			seq = m.compSeq
			return pressAct("space")(m)
		}},
	)
	if m.comp != nil {
		t.Fatalf("session survived leaving the word: %+v", m.comp)
	}
	next, _ := m.Update(completionMsg{seq: seq, list: lsp.CompletionList{Items: []lsp.CompletionItem{{Label: "Print"}}}})
	m = next.(Model)
	if m.comp != nil || m.status != "" {
		t.Fatalf("late reply revived the session: %+v status=%q", m.comp, m.status)
	}
}

func TestOlderReplyIgnored(t *testing.T) {
	m, cmd, _ := compFixture(t, "slow", compSrc)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "P")},
	)
	items := lsp.CompletionList{Items: []lsp.CompletionItem{{Label: "Print"}}}
	next, _ := m.Update(completionMsg{seq: m.compSeq - 1, list: items})
	m = next.(Model)
	if m.comp == nil || m.comp.applied {
		t.Fatalf("older reply applied: %+v", m.comp)
	}
	next, _ = m.Update(completionMsg{seq: m.compSeq, list: items})
	m = next.(Model)
	if !m.comp.applied || len(m.comp.shown) != 1 {
		t.Fatalf("newest reply not applied: %+v", m.comp)
	}
}

func TestCompletionAfterDidChange(t *testing.T) {
	m, cmd, logPath := compFixture(t, "items", compSrc)
	var version int
	m = pumpScript(t, m, cmd,
		step{when: ready, act: func(m Model) (Model, tea.Cmd) {
			m, c := at(1, 4, "P")(m)
			version = m.buf.Version
			return m, c
		}},
		step{when: applied},
	)
	lines := waitLog(t, logPath, "completion", 1)
	change, comp := -1, -1
	for i, l := range lines {
		if l == "change "+strconv.Itoa(version) && change < 0 {
			change = i
		}
		if strings.HasPrefix(l, "completion") && comp < 0 {
			comp = i
		}
	}
	if change < 0 || comp < 0 || change > comp {
		t.Fatalf("change %d must come before completion %d: %q", version, comp, lines)
	}
}

// sessionFixture returns a model with an applied auto session on a.go line 1.
func sessionFixture(t *testing.T) Model {
	t.Helper()
	m, cmd, _ := compFixture(t, "items", "package a\nx = \nq = \n")
	return pumpScript(t, m, cmd,
		step{when: ready, act: func(m Model) (Model, tea.Cmd) {
			if err := m.OpenFile(filepath.Join(m.root, "b.go")); err != nil {
				t.Fatal(err)
			}
			m.cur = buffer.Pos{Line: 1, Col: 4} // where the session's word would be in this tab too
			if err := m.OpenFile(filepath.Join(m.root, "a.go")); err != nil {
				t.Fatal(err)
			}
			return at(1, 4, "P")(m)
		}},
		step{when: applied},
	)
}

func TestSessionEndsOnTabSwitchTreeFocusUndo(t *testing.T) {
	cases := map[string]func(m Model) Model{
		"tab switch": func(m Model) Model { return update(t, m, key("ctrl+pgdown")) },
		"tree focus": func(m Model) Model { return update(t, m, key("ctrl+b")) },
		"undo":       func(m Model) Model { return update(t, m, key("ctrl+z")) },
		"paste":      func(m Model) Model { return update(t, m, runes("ab")) },
		"other line": func(m Model) Model { return update(t, m, key("down")) },
		"space":      func(m Model) Model { return update(t, m, key(" ")) },
		"left of the word": func(m Model) Model {
			m = update(t, m, key("left"))
			return update(t, m, key("left"))
		},
		"server exit": func(m Model) Model {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			m.lsp.clients["gopls"].Shutdown(ctx)
			return update(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
		},
	}
	for name, act := range cases {
		t.Run(name, func(t *testing.T) {
			m := sessionFixture(t)
			seq := m.compSeq
			m = act(m)
			if m.comp != nil {
				t.Fatalf("session survived %s: %+v", name, m.comp)
			}
			if m.compSeq == seq {
				t.Fatalf("a reply for the ended session would still be accepted")
			}
		})
	}
	t.Run("typing in the word keeps it", func(t *testing.T) {
		m := sessionFixture(t)
		m = update(t, m, key("r"))
		m = update(t, m, key("backspace"))
		if m.comp == nil || !m.comp.applied {
			t.Fatalf("session lost: %+v", m.comp)
		}
	})
}

func TestCtrlSpaceWithSessionOpenNoNewRequest(t *testing.T) {
	m := sessionFixture(t)
	seq := m.compSeq
	next, cmd := m.Update(key("ctrl+space"))
	m = next.(Model)
	if cmd != nil || m.compSeq != seq || m.comp == nil || m.comp.manual {
		t.Fatalf("cmd=%v seq %d->%d comp=%+v", cmd != nil, seq, m.compSeq, m.comp)
	}
}
