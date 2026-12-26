package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
)

const compSrc = "package a\nx = \nq = \n"

// compFixture opens a.go (src) with the fake server answering completions in
// mode and logging requests. The cmd must be pumped (pumpScript).
func compFixture(t *testing.T, mode, src string) (Model, tea.Cmd, string) {
	t.Helper()
	return compFixtureFile(t, mode, "a.go", src)
}

// compFixtureFile is compFixture for a file called name.
func compFixtureFile(t *testing.T, mode, name, src string) (Model, tea.Cmd, string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "comp.log")
	t.Setenv(lsptest.CompletionEnvVar, mode)
	t.Setenv(lsptest.CompletionCountFile, logPath)
	m, _ := newTestModel(t, map[string]string{name: src, "b.go": src})
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, name)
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
	if lines := waitLog(t, logPath, "completion", 1); lines[len(lines)-1] != "completion 2:5 2 ." {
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

func TestCompletionFallbackBindings(t *testing.T) {
	t.Run("alt+space triggers completion", func(t *testing.T) {
		m, dir := newTestModel(t, map[string]string{"a.go": "package a\nfunc f() {\n\tiferr\n}\n"})
		m = openFile(t, m, dir, "a.go")
		m.cur = buffer.Pos{Line: 2, Col: 6}
		m = update(t, m, key("alt+space"))
		if m.comp == nil || !m.comp.manual {
			t.Fatalf("expected manual completion via alt+space, got comp=%+v status=%q", m.comp, m.status)
		}
		// Pressing alt+space again while open does not dismiss the popup.
		m = update(t, m, key("alt+space"))
		if m.comp == nil {
			t.Fatalf("expected alt+space to keep completion open")
		}
	})
	t.Run("ctrl+k l space triggers completion", func(t *testing.T) {
		m, dir := newTestModel(t, map[string]string{"a.go": "package a\nfunc f() {\n\tiferr\n}\n"})
		m = openFile(t, m, dir, "a.go")
		m.cur = buffer.Pos{Line: 2, Col: 6}
		m = update(t, m, key("ctrl+k"))
		m = update(t, m, runes("l"))
		m = update(t, m, key("space"))
		if m.comp == nil || !m.comp.manual {
			t.Fatalf("expected manual completion via Ctrl+K l Space, got comp=%+v status=%q", m.comp, m.status)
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
	m, _ := sessionFixtureLog(t)
	return m
}

// sessionFixtureLog is sessionFixture plus the fake server's request log path.
func sessionFixtureLog(t *testing.T) (Model, string) {
	t.Helper()
	m, cmd, logPath := compFixture(t, "items", "package a\nx = \nq = \n")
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
	), logPath
}

func TestSessionEndsOnTabSwitchTreeFocusUndo(t *testing.T) {
	cases := map[string]func(m Model) Model{
		"tab switch": func(m Model) Model { return update(t, m, key("ctrl+pgdown")) },
		"tree focus": func(m Model) Model { return press(t, m, "ctrl+k", "b") },
		"undo":       func(m Model) Model { return update(t, m, key("ctrl+z")) },
		"paste":      func(m Model) Model { return update(t, m, runes("ab")) },
		"other line": func(m Model) Model { // Down is the list's own key now: move the cursor directly
			m.cur = buffer.Pos{Line: 2}
			return update(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
		},
		"space": func(m Model) Model { return update(t, m, key(" ")) },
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

// manualFixture opens an applied manual session at an empty spot (line 1, col
// 4) in mode with src as the file.
func manualFixture(t *testing.T, mode, src string) Model {
	t.Helper()
	m, cmd, _ := compFixture(t, mode, src)
	return pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "ctrl+space")},
		step{when: applied},
	)
}

func assertWidths(t *testing.T, m Model, w int) {
	t.Helper()
	for i, l := range strings.Split(m.View().Content, "\n") {
		if got := ansi.StringWidth(l); got != w {
			t.Fatalf("width %d: line %d is %d cells: %q", w, i, got, ansi.Strip(l))
		}
	}
}

// boxDetail is the selected row's detail in the "items" mode (Print).
const boxDetail = "(n int, err error)"

func TestCompletionBoxDrawn(t *testing.T) {
	m := sessionFixture(t)
	v := viewText(m)
	for _, want := range []string{"fn", "Println", "Sprint", "apply", "1 of 5"} {
		if !strings.Contains(v, want) {
			t.Fatalf("box lacks %q:\n%s", want, v)
		}
	}
	// The detail is on the selected row only: Print's, not Sprint's or Printf's.
	if strings.Count(v, boxDetail) != 1 || strings.Contains(v, "format string") || strings.Contains(v, "...any) string") {
		t.Fatalf("detail not on the selected row only:\n%s", v)
	}
	row, _, _ := lineWith(m, boxDetail)
	if lr, _, _ := lineWith(m, "Print "); lr != row {
		t.Fatalf("detail on row %d, selected label on row %d", row, lr)
	}
	m = pressNoRun(m, "down")
	v = viewText(m)
	if !strings.Contains(v, "func(format string") || strings.Contains(v, "func(a ...any)") || !strings.Contains(v, "2 of 5") {
		t.Fatalf("detail did not follow the selection:\n%s", v)
	}
}

func TestCompletionBoxWidths(t *testing.T) {
	for _, w := range []int{80, 30, 19} {
		m := sessionFixture(t)
		m = update(t, m, tea.WindowSizeMsg{Width: w, Height: 24})
		if !m.comp.visible() {
			t.Fatalf("width %d: resize closed the list", w)
		}
		assertWidths(t, m, w)
		m = pressNoRun(m, "down", "down")
		assertWidths(t, m, w)
	}
}

func TestCompletionBoxHostileText(t *testing.T) {
	m := manualFixture(t, "hostile", compSrc)
	for _, w := range []int{80, 30, 19} {
		m = update(t, m, tea.WindowSizeMsg{Width: w, Height: 24})
		for i := 0; i < 5; i++ { // every item gets to be the selected one
			raw := m.View().Content
			assertWidths(t, m, w)
			for _, bad := range []string{"\x1b]", "\x07", "title", "\x1b[31m", "\t"} {
				if strings.Contains(raw, bad) {
					t.Fatalf("width %d: server text leaked %q: %q", w, bad, raw)
				}
			}
			m = pressNoRun(m, "down")
		}
	}
	m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if v := viewText(m); !strings.Contains(v, "escred") || !strings.Contains(v, "line break") {
		t.Fatalf("sanitized labels missing:\n%s", v)
	}
}

func TestCompletionBoxPlacement(t *testing.T) {
	boxRow := func(m Model) (cursorRow, topRow, col int) {
		cursorRow, _, ok := lineWith(m, "x = P")
		if !ok {
			t.Fatal("cursor row not found")
		}
		topRow, col, ok = lineWith(m, "┌")
		if !ok {
			t.Fatalf("box not drawn:\n%s", viewText(m))
		}
		return
	}
	t.Run("below, at the anchor column", func(t *testing.T) {
		m := sessionFixture(t)
		cursorRow, topRow, col := boxRow(m)
		// tree + separator, gutter, then the anchor's column.
		if want := m.treeWidth() + 1 + m.gutterWidth() + 4; topRow != cursorRow+1 || col != want {
			t.Fatalf("box at row %d col %d, want row %d col %d", topRow, col, cursorRow+1, want)
		}
	})
	t.Run("above on the last row", func(t *testing.T) {
		src := "package a\n" + strings.Repeat("x = \n", 40)
		m, cmd, _ := compFixture(t, "items", src)
		m = pumpScript(t, m, cmd,
			step{when: ready, act: at(40, 4, "P")},
			step{when: applied},
		)
		cursorRow, _, _ := boxRow(m)
		footerRow, _, _ := lineWith(m, "1 of 5")
		if footerRow != cursorRow-1 {
			t.Fatalf("box footer row %d is not directly above the cursor row %d:\n%s", footerRow, cursorRow, viewText(m))
		}
	})
	t.Run("shifted inside at the right edge", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "items", "package a\n"+strings.Repeat(" ", 45)+"\nq = \n")
		m = pumpScript(t, m, cmd,
			step{when: ready, act: at(1, 45, "P")},
			step{when: applied},
		)
		_, col, ok := lineWith(m, "┌")
		if !ok {
			t.Fatalf("box not drawn:\n%s", viewText(m))
		}
		anchorCol := m.treeWidth() + 1 + m.gutterWidth() + 45
		if col >= anchorCol {
			t.Fatalf("box left edge %d was not shifted left of the anchor column %d", col, anchorCol)
		}
		if !strings.Contains(viewText(m), boxDetail+" ") && !strings.Contains(viewText(m), boxDetail+"│") {
			t.Fatalf("detail cut off at the edge:\n%s", viewText(m))
		}
		assertWidths(t, m, m.width)
	})
}

func TestCompletionBoxPlacementInSplits(t *testing.T) {
	t.Run("vertical split right pane (single tab, wide)", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "items", compSrc)
		m = update(t, m, tea.WindowSizeMsg{Width: 180, Height: 24})
		m = pumpScript(t, m, cmd, step{when: ready})
		// Open vertical split -> activePane == 1 (right split).
		m = press(t, m, "ctrl+k", "v", "v")
		if m.split != splitVertical || m.activePane != 1 {
			t.Fatalf("expected vertical split right pane, got split=%v pane=%d", m.split, m.activePane)
		}
		m.cur = buffer.Pos{Line: 1, Col: 4}
		m, ccmd := pressAct("P")(m)
		m = pumpScript(t, m, ccmd, step{when: applied})

		leftW, _ := m.splitPaneWidths(m.totalEditorWidth())
		rightPaneStart := m.treeWidth() + 1 + leftW + 1
		topRow, col, ok := lineWith(m, "┌")
		if !ok {
			t.Fatalf("completion box not drawn:\n%s", viewText(m))
		}
		wantCol := rightPaneStart + m.gutterWidth() + 4
		// workspaceBar + pane header + line 0 + line 1 (cursor) -> box top is next row.
		wantRow := m.workspaceBarHeight() + 1 + 1 + 1
		if col != wantCol || topRow != wantRow {
			t.Fatalf("box at row %d col %d, want row %d col %d (rightPaneStart=%d):\n%s",
				topRow, col, wantRow, wantCol, rightPaneStart, viewText(m))
		}
		assertWidths(t, m, m.width)
	})

	t.Run("vertical split right pane (narrow clamps inside right pane)", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "items", compSrc)
		m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})
		m = pumpScript(t, m, cmd, step{when: ready})
		m = press(t, m, "ctrl+k", "v", "v")
		m.cur = buffer.Pos{Line: 1, Col: 4}
		m, ccmd := pressAct("P")(m)
		m = pumpScript(t, m, ccmd, step{when: applied})

		leftW, _ := m.splitPaneWidths(m.totalEditorWidth())
		rightPaneStart := m.treeWidth() + 1 + leftW + 1
		topRow, col, ok := lineWith(m, "┌")
		if !ok {
			t.Fatalf("completion box not drawn:\n%s", viewText(m))
		}
		wantRow := m.workspaceBarHeight() + 1 + 1 + 1
		if topRow != wantRow || col < rightPaneStart {
			t.Fatalf("box at row %d col %d, want row %d col >= %d:\n%s",
				topRow, col, wantRow, rightPaneStart, viewText(m))
		}
		assertWidths(t, m, m.width)
	})

	t.Run("vertical split right pane (two tabs with global tab bar)", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "items", compSrc)
		m = update(t, m, tea.WindowSizeMsg{Width: 180, Height: 24})
		m = pumpScript(t, m, cmd, step{when: ready})
		// Open vertical split, then open b.go in the right pane so len(m.tabs) == 2 (global tab bar visible).
		m = press(t, m, "ctrl+k", "v", "v")
		m.focus = focusTree
		var openCmd tea.Cmd
		m, openCmd = openViaTree(t, m, "b.go")
		m = pumpScript(t, m, openCmd, step{when: ready})
		if m.split != splitVertical || m.activePane != 1 || len(m.tabs) != 2 {
			t.Fatalf("setup: split=%v pane=%d tabs=%d", m.split, m.activePane, len(m.tabs))
		}
		m.cur = buffer.Pos{Line: 1, Col: 4}
		m, ccmd := pressAct("P")(m)
		m = pumpScript(t, m, ccmd, step{when: applied})

		leftW, _ := m.splitPaneWidths(m.totalEditorWidth())
		rightPaneStart := m.treeWidth() + 1 + leftW + 1
		topRow, col, ok := lineWith(m, "┌")
		if !ok {
			t.Fatalf("completion box not drawn:\n%s", viewText(m))
		}
		wantCol := rightPaneStart + m.gutterWidth() + 4
		// workspaceBar + global tab bar + pane header + line 0 + line 1 (cursor) -> box top is next row.
		wantRow := m.workspaceBarHeight() + 2 + 1 + 1
		if col != wantCol || topRow != wantRow {
			t.Fatalf("box at row %d col %d, want row %d col %d (rightPaneStart=%d):\n%s",
				topRow, col, wantRow, wantCol, rightPaneStart, viewText(m))
		}
		// Switching to left pane must close the completion popup.
		m = press(t, m, "ctrl+k", "left")
		if m.comp != nil {
			t.Fatalf("expected completion closed after switching split pane, got %+v", m.comp)
		}
		assertWidths(t, m, m.width)
	})

	t.Run("vertical split left pane stays inside left pane", func(t *testing.T) {
		src := "package a\n" + strings.Repeat(" ", 25) + "\nq = \n"
		m, cmd, _ := compFixture(t, "items", src)
		m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
		m = pumpScript(t, m, cmd, step{when: ready})
		m = press(t, m, "ctrl+k", "v", "v")
		m = press(t, m, "ctrl+k", "left") // focus left pane (pane 0)
		m.cur = buffer.Pos{Line: 1, Col: 25}
		m, ccmd := pressAct("P")(m)
		m = pumpScript(t, m, ccmd, step{when: applied})

		leftW, _ := m.splitPaneWidths(m.totalEditorWidth())
		dividerCol := m.treeWidth() + 1 + leftW
		topRow, col, ok := lineWith(m, "┌")
		if !ok {
			t.Fatalf("completion box not drawn:\n%s", viewText(m))
		}
		_, endCol, ok := lineWith(m, "┐")
		if !ok {
			t.Fatalf("box right corner not found:\n%s", viewText(m))
		}
		if col < m.treeWidth()+1 || endCol >= dividerCol {
			t.Fatalf("left-pane box [%d..%d] crossed left pane bounds [%d..%d) at row %d:\n%s",
				col, endCol, m.treeWidth()+1, dividerCol, topRow, viewText(m))
		}
		assertWidths(t, m, m.width)
	})

	t.Run("horizontal split bottom pane draws in bottom pane", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "items", compSrc)
		m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
		m = pumpScript(t, m, cmd, step{when: ready})
		// Open horizontal split -> activePane == 1 (bottom split).
		m = press(t, m, "ctrl+k", "v", "-")
		if m.split != splitHorizontal || m.activePane != 1 {
			t.Fatalf("expected horizontal split bottom pane, got split=%v pane=%d", m.split, m.activePane)
		}
		m.cur = buffer.Pos{Line: 1, Col: 4}
		m, ccmd := pressAct("P")(m)
		m = pumpScript(t, m, ccmd, step{when: applied})

		topH, _ := m.splitPaneHeights(m.bodyHeight())
		// workspaceBar + topH (top pane) + 1 (divider) + 1 (bottom header) + line 0 + line 1 -> box top is next row.
		wantRow := m.workspaceBarHeight() + topH + 2 + 2
		topRow, col, ok := lineWith(m, "┌")
		if !ok {
			t.Fatalf("completion box not drawn:\n%s", viewText(m))
		}
		wantCol := m.treeWidth() + 1 + m.gutterWidth() + 4
		if topRow != wantRow || col != wantCol {
			t.Fatalf("box at row %d col %d, want row %d col %d:\n%s",
				topRow, col, wantRow, wantCol, viewText(m))
		}
		assertWidths(t, m, m.width)
	})
}

// compSel is the selected row; the session must be alive.
func compSel(t *testing.T, m Model) int {
	t.Helper()
	if m.comp == nil {
		t.Fatal("no session")
	}
	return m.comp.sel
}

func TestCompletionUpDownWrap(t *testing.T) {
	m := sessionFixture(t)
	m = pressNoRun(m, "up")
	if compSel(t, m) != 4 {
		t.Fatalf("up from the first row: sel = %d, want 4", compSel(t, m))
	}
	m = pressNoRun(m, "down")
	if compSel(t, m) != 0 {
		t.Fatalf("down from the last row: sel = %d, want 0", compSel(t, m))
	}
	m = pressNoRun(m, "down", "down", "up")
	if compSel(t, m) != 1 || m.buf.Line(1)[0] != 'x' || string(m.buf.Line(1)) != "x = P" || m.cur.Line != 1 {
		t.Fatalf("sel = %d, line = %q cur = %v", compSel(t, m), string(m.buf.Line(1)), m.cur)
	}
	m = pressNoRun(m, "pgdown")
	if compSel(t, m) != 4 {
		t.Fatalf("pgdown clamps to the last row: sel = %d", compSel(t, m))
	}
	m = pressNoRun(m, "pgup")
	if compSel(t, m) != 0 {
		t.Fatalf("pgup clamps to the first row: sel = %d", compSel(t, m))
	}
}

func TestCompletionScrollKeepsSelection(t *testing.T) {
	m := manualFixture(t, "many", compSrc)
	m = pressNoRun(m, "down", "down", "down", "down", "down", "down", "down", "down", "down", "down", "down", "down")
	v := viewText(m)
	if !strings.Contains(v, "Item13") || !strings.Contains(v, "13 of 15") || strings.Contains(v, "Item01") || strings.Contains(v, "Item03 ") {
		t.Fatalf("selected row not scrolled into view:\n%s", v)
	}
	if n := strings.Count(v, "Item"); n != 10 {
		t.Fatalf("box shows %d rows, want 10:\n%s", n, v)
	}
	m = pressNoRun(m, "pgdown")
	if compSel(t, m) != 14 || !strings.Contains(viewText(m), "15 of 15") {
		t.Fatalf("sel = %d", compSel(t, m))
	}
	m = pressNoRun(m, "down") // wraps to the first row: the window follows
	if v = viewText(m); !strings.Contains(v, "Item01") || !strings.Contains(v, "1 of 15") {
		t.Fatalf("window did not follow the wrap:\n%s", v)
	}
	m = pressNoRun(m, "up", "pgup")
	if v = viewText(m); !strings.Contains(v, "5 of 15") || !strings.Contains(v, "Item05") {
		t.Fatalf("pgup moves one box height:\n%s", v)
	}
}

func TestEscEndsSession(t *testing.T) {
	m := sessionFixture(t)
	seq := m.compSeq
	m.anchor, m.selecting = buffer.Pos{Line: 1, Col: 0}, true // Esc must not also clear this
	m = pressNoRun(m, "esc")
	if !m.selecting {
		t.Fatal("esc also cleared the selection")
	}
	if m.comp != nil || m.compSeq == seq || string(m.buf.Line(1)) != "x = P" {
		t.Fatalf("comp = %+v seq %d->%d line = %q", m.comp, seq, m.compSeq, string(m.buf.Line(1)))
	}
	if strings.Contains(viewText(m), "1 of 5") {
		t.Fatal("box still drawn")
	}
}

func TestEnterTabInsertWhenListNotDrawn(t *testing.T) {
	lines := func(m Model) int { return m.buf.LineCount() }
	t.Run("request pending", func(t *testing.T) {
		for _, k := range []string{"enter", "tab"} {
			m, cmd, _ := compFixture(t, "slow", compSrc)
			m = pumpScript(t, m, cmd, step{when: ready, act: at(1, 4, "P")})
			if m.comp == nil || m.comp.visible() || !m.comp.pending {
				t.Fatalf("setup: comp = %+v", m.comp)
			}
			n := lines(m)
			m = pressNoRun(m, k)
			if k == "enter" && lines(m) != n+1 {
				t.Fatalf("enter did not insert a newline: %d -> %d lines", n, lines(m))
			}
			if k == "tab" && string(m.buf.Line(1)) != "x = P\t" {
				t.Fatalf("tab did not insert a tab: %q", string(m.buf.Line(1)))
			}
		}
	})
	t.Run("nothing matches", func(t *testing.T) {
		for _, k := range []string{"enter", "tab"} {
			m, cmd, _ := compFixture(t, "items", compSrc)
			m = pumpScript(t, m, cmd,
				step{when: ready, act: at(1, 4, "P")},
				step{when: applied},
			)
			m = pressNoRun(m, "r", "i", "x")
			if m.comp == nil || m.comp.visible() || !m.comp.applied {
				t.Fatalf("setup: comp = %+v", m.comp)
			}
			n := lines(m)
			m = pressNoRun(m, k)
			if k == "enter" && lines(m) != n+1 {
				t.Fatalf("enter did not insert a newline: %d -> %d lines", n, lines(m))
			}
			if k == "tab" && string(m.buf.Line(1)) != "x = Prix\t" {
				t.Fatalf("tab did not insert a tab: %q", string(m.buf.Line(1)))
			}
		}
	})
}

func TestNonWordKeyClosesAndActs(t *testing.T) {
	t.Run("space", func(t *testing.T) {
		m := pressNoRun(sessionFixture(t), "space")
		if m.comp != nil || string(m.buf.Line(1)) != "x = P " {
			t.Fatalf("comp = %+v line = %q", m.comp, string(m.buf.Line(1)))
		}
	})
	for name, want := range map[string]int{"left": 4, "right": 6, "home": 0, "end": 6} {
		t.Run(name, func(t *testing.T) {
			m := pressNoRun(sessionFixture(t), "r") // "x = Pr", cursor after the r
			m.cur.Col = 5                           // inside the word, list still drawn
			if !m.comp.visible() {
				t.Fatal("setup: list not drawn")
			}
			m = pressNoRun(m, name)
			if m.comp != nil || m.cur.Col != want {
				t.Fatalf("comp = %+v cur = %v, want closed and col %d", m.comp, m.cur, want)
			}
		})
	}
	t.Run("not drawn keeps the session", func(t *testing.T) {
		m := pressNoRun(sessionFixture(t), "r", "i", "x") // "Prix": nothing matches
		if m.comp == nil || m.comp.visible() {
			t.Fatalf("setup: comp = %+v", m.comp)
		}
		m = pressNoRun(m, "left")
		if m.comp == nil || m.cur.Col != 7 {
			t.Fatalf("comp = %+v cur = %v", m.comp, m.cur)
		}
	})
	t.Run("trigger character", func(t *testing.T) {
		m, logPath := sessionFixtureLog(t)
		old := m.comp
		m = pumpScript(t, m, nil,
			step{when: always, act: pressAct(".")},
			step{when: func(m Model) bool { return applied(m) && m.comp != old }},
		)
		if string(m.buf.Line(1)) != "x = P." || m.comp.anchor != (buffer.Pos{Line: 1, Col: 6}) {
			t.Fatalf("line = %q comp = %+v", string(m.buf.Line(1)), m.comp)
		}
		lines := waitLog(t, logPath, "completion", 2)
		if got := lines[len(lines)-1]; got != "completion 1:6 2 ." {
			t.Fatalf("log = %q", lines)
		}
	})
}

func TestGlobalKeysEndCompletion(t *testing.T) {
	cases := map[string]func(t *testing.T, m Model){
		"ctrl+s": func(t *testing.T, m Model) {
			if !strings.Contains(m.status, "saved") {
				t.Fatalf("status = %q", m.status)
			}
		},
		"ctrl+k": func(t *testing.T, m Model) {
			if !m.chordArmed {
				t.Fatalf("expected chordArmed")
			}
		},
		"ctrl+pgdown": func(t *testing.T, m Model) {
			if m.tabs[m.active].buf.Path != filepath.Join(m.root, "b.go") {
				t.Fatalf("active tab = %s", m.tabs[m.active].buf.Path)
			}
		},
	}
	for k, check := range cases {
		t.Run(k, func(t *testing.T) {
			m := pressNoRun(sessionFixture(t), k)
			if m.comp != nil {
				t.Fatalf("session survived %s: %+v", k, m.comp)
			}
			check(t, m)
		})
	}
}

func TestTypingRefilters(t *testing.T) {
	m := sessionFixture(t) // "P"
	if got := strings.Join(shownLabels(m), ","); got != "Print,Printf,Println,Sprint,apply" {
		t.Fatalf("P: shown = %s", got)
	}
	m = pressNoRun(m, "r", "i")
	if got := strings.Join(shownLabels(m), ","); got != "Print,Printf,Println,Sprint" {
		t.Fatalf("Pri: shown = %s", got)
	}
	if v := viewText(m); !strings.Contains(v, "1 of 4") {
		t.Fatalf("box not refiltered:\n%s", v)
	}
	m = pressNoRun(m, "backspace") // while the list is drawn
	if m.comp == nil || !m.comp.visible() || len(m.comp.shown) != 4 || string(m.buf.Line(1)) != "x = Pr" {
		t.Fatalf("backspace in the word: comp = %+v line = %q", m.comp, string(m.buf.Line(1)))
	}
	m = pressNoRun(m, "i", "x")
	if len(m.comp.shown) != 0 || m.comp.visible() || strings.Contains(viewText(m), "Println") {
		t.Fatalf("Prix: shown = %v", m.comp.shown)
	}
	m = pressNoRun(m, "backspace")
	if got := strings.Join(shownLabels(m), ","); got != "Print,Printf,Println,Sprint" || !m.comp.visible() || !strings.Contains(viewText(m), "1 of 4") {
		t.Fatalf("after backspace: shown = %s", got)
	}
}

func TestHoverOrPickEndsCompletion(t *testing.T) {
	t.Run("hover", func(t *testing.T) {
		m := sessionFixture(t)
		m.hoverWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
		next, _ := m.Update(hoverMsg{seq: m.hoverSeq, parts: []lsp.HoverPart{{Kind: "markdown", Value: "doc"}}})
		m = next.(Model)
		if m.hover == nil || m.comp != nil {
			t.Fatalf("hover = %v comp = %+v", m.hover, m.comp)
		}
	})
	t.Run("pick list", func(t *testing.T) {
		m := sessionFixture(t)
		m.defWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
		loc := lsp.Location{URI: lsp.PathToURI(filepath.Join(m.root, "a.go"))}
		next, _ := m.Update(definitionMsg{seq: m.defSeq, locs: []lsp.Location{loc, loc}})
		m = next.(Model)
		if m.pick == nil || m.comp != nil {
			t.Fatalf("pick = %v comp = %+v", m.pick, m.comp)
		}
	})
}

// A box taller than the room on either side of the cursor row shrinks instead
// of covering the cursor row, and the selection stays drawn while scrolling.
func TestCompletionBoxShrinksToRoom(t *testing.T) {
	for _, c := range []struct{ height, line int }{{10, 3}, {24, 10}, {24, 11}, {12, 5}} {
		src := "package a\n" + strings.Repeat("x = \n", c.line-1) + "y = \n" + strings.Repeat("x = \n", 30)
		m, cmd, _ := compFixture(t, "many", src)
		m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: c.height})
		m = pumpScript(t, m, cmd,
			step{when: ready, act: at(c.line, 4, "ctrl+space")},
			step{when: applied},
		)
		for i := 0; i < 15; i++ {
			v := viewText(m)
			cur, _, ok1 := lineWith(m, "y = ")
			top, _, ok2 := lineWith(m, "┌")
			foot, _, ok3 := lineWith(m, fmt.Sprintf("%d of 15", i%15+1))
			if !ok1 || !ok2 || !ok3 || (cur >= top && cur <= foot) {
				t.Fatalf("height %d line %d step %d: cursor row %d, box rows %d-%d (found %v %v %v):\n%s", c.height, c.line, i, cur, top, foot, ok1, ok2, ok3, v)
			}
			if !strings.Contains(v, fmt.Sprintf("Item%02d", i%15+1)) {
				t.Fatalf("height %d step %d: selected row not drawn:\n%s", c.height, i, v)
			}
			m = pressNoRun(m, "down")
		}
		rows := strings.Count(viewText(m), "Item") // sel is back on row 1; PgDn moves one box height
		m = pressNoRun(m, "pgdown")
		if want := fmt.Sprintf("%d of 15", rows+1); !strings.Contains(viewText(m), want) {
			t.Fatalf("height %d: pgdown from a %d-row box, want %q:\n%s", c.height, rows, want, viewText(m))
		}
	}
}

// pickedLabel is true when the list is drawn with the label selected.
func pickedLabel(label string) func(Model) bool {
	return func(m Model) bool {
		return m.comp.visible() && m.comp.list.Items[m.comp.shown[m.comp.sel]].Label == label
	}
}

// acceptFixture types word at (1,4) in a fake-server file of the given mode
// and waits until label is the selected row.
func acceptFixture(t *testing.T, mode, src, label string, word ...string) Model {
	t.Helper()
	m, cmd, _ := compFixture(t, mode, src)
	return pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, word...)},
		step{when: pickedLabel(label)},
	)
}

var printlnKeys = []string{"P", "r", "i", "n", "t", "l"}

func TestAcceptTabAndEnter(t *testing.T) {
	for _, k := range []string{"tab", "enter"} {
		m := acceptFixture(t, "items", compSrc, "Println", printlnKeys...)
		m = pressNoRun(m, k)
		if got := string(m.buf.Line(1)); got != "x = Println" {
			t.Fatalf("%s: line = %q", k, got)
		}
		if m.buf.LineCount() != 4 || m.comp != nil {
			t.Fatalf("%s: lines = %d, comp = %+v", k, m.buf.LineCount(), m.comp)
		}
		if m.cur != (buffer.Pos{Line: 1, Col: 11}) {
			t.Fatalf("%s: cursor = %+v", k, m.cur)
		}
	}
}

func TestAcceptAppliesImportEdit(t *testing.T) {
	m := acceptFixture(t, "import", compSrc, "Join", "J")
	m = pressNoRun(m, "enter")
	want := []string{"package a", `import "strings"`, "x = Join", "q = ", ""}
	if got := strings.Join(want, "\n"); m.buf.Text() != got {
		t.Fatalf("text = %q, want %q", m.buf.Text(), got)
	}
	if m.cur != (buffer.Pos{Line: 2, Col: 8}) {
		t.Fatalf("cursor = %+v, want line 2 col 8", m.cur)
	}
}

func TestAcceptIsOneUndoStep(t *testing.T) {
	m := acceptFixture(t, "import", compSrc, "Join", "J")
	m = pressNoRun(m, "enter")
	if !strings.Contains(m.buf.Text(), "import") || !strings.Contains(m.buf.Text(), "Join") {
		t.Fatalf("accept did not insert both: %q", m.buf.Text())
	}
	m = pressNoRun(m, "ctrl+z")
	if strings.Contains(m.buf.Text(), "import") || strings.Contains(m.buf.Text(), "Join") {
		t.Fatalf("one undo left %q", m.buf.Text())
	}
}

func TestAcceptSnippetPlain(t *testing.T) {
	m := acceptFixture(t, "snippet", compSrc, "Println", printlnKeys...)
	m = pressNoRun(m, "enter")
	if got := string(m.buf.Line(1)); got != "x = Println(a)" {
		t.Fatalf("line = %q", got)
	}
	// Placeholder ${1:a} is selected on accept; Tab jumps to $0 at end.
	if !m.selecting || m.anchor != (buffer.Pos{Line: 1, Col: 12}) || m.cur != (buffer.Pos{Line: 1, Col: 13}) {
		t.Fatalf("after accept: sel=%v anchor=%+v cur=%+v", m.selecting, m.anchor, m.cur)
	}
	m = pressNoRun(m, "tab")
	if m.snip != nil || m.cur != (buffer.Pos{Line: 1, Col: 14}) {
		t.Fatalf("after tab: snip=%v cursor=%+v", m.snip, m.cur)
	}
}

func TestAcceptTextEditMode(t *testing.T) {
	m, cmd, _ := compFixture(t, "textedit", "package a\nx = Prin\nq = \n")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 8, "ctrl+space")},
		step{when: pickedLabel("Println")},
	)
	// The server's range starts before the word (on "= "): only the textEdit
	// can explain a result that eats them.
	m.comp.list.Items[m.comp.shown[m.comp.sel]].Edit.Range.Start.Character = 2
	m = pressNoRun(m, "tab")
	if got := string(m.buf.Line(1)); got != "x Println" {
		t.Fatalf("line = %q", got)
	}
}

// A range that ends at the request cursor must end at the current cursor
// after a backspace: the ")" after the cursor stays.
func TestAcceptAfterBackspaceKeepsTextAfterCursor(t *testing.T) {
	m, cmd, _ := compFixture(t, "textedit", "package a\nx = (Prin)\nq = \n")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 9, "ctrl+space")},
		step{when: pickedLabel("Println")},
	)
	m = pressNoRun(m, "backspace")
	if !m.comp.visible() {
		t.Fatalf("list closed by the backspace: %+v", m.comp)
	}
	m = pressNoRun(m, "tab")
	if got := string(m.buf.Line(1)); got != "x = (Println)" {
		t.Fatalf("line = %q", got)
	}
	if m.cur != (buffer.Pos{Line: 1, Col: 12}) {
		t.Fatalf("cursor = %+v", m.cur)
	}
}

func TestAcceptDoesNotReopenOnTriggerChar(t *testing.T) {
	m := acceptFixture(t, "items", compSrc, "Println", printlnKeys...)
	m.comp.list.Items[m.comp.shown[m.comp.sel]].InsertText = "Println." // the "." is a trigger character
	next, cmd := m.Update(key("enter"))
	m = next.(Model)
	if got := string(m.buf.Line(1)); got != "x = Println." {
		t.Fatalf("line = %q", got)
	}
	if m.comp != nil {
		t.Fatalf("session reopened: %+v", m.comp)
	}
	m = runCmds(t, m, cmd, 0)
	if m.comp != nil {
		t.Fatalf("session reopened after the commands ran: %+v", m.comp)
	}
}

func TestResolveAddsImport(t *testing.T) {
	m := acceptFixture(t, "resolve", compSrc, "Join", "J")
	m = pumpScript(t, m, nil,
		step{when: always, act: pressAct("enter")},
		step{when: func(m Model) bool { return string(m.buf.Line(1)) == `import "strings"` }},
	)
	if got := string(m.buf.Line(2)); got != "x = Join" {
		t.Fatalf("line 2 = %q", got)
	}
	if m.cur != (buffer.Pos{Line: 2, Col: 8}) {
		t.Fatalf("cursor = %+v, want line 2 col 8", m.cur)
	}
	m = pressNoRun(m, "ctrl+z") // the resolve edit is its own undo step
	if string(m.buf.Line(1)) != "x = Join" {
		t.Fatalf("after one undo: %q", m.buf.Text())
	}
}

func TestResolveDroppedAfterTyping(t *testing.T) {
	m := acceptFixture(t, "resolve", compSrc, "Join", "J")
	m = pumpScript(t, m, nil,
		step{when: always, act: func(m Model) (Model, tea.Cmd) {
			m, c1 := pressAct("enter")(m)
			m, c2 := pressAct("x")(m) // typed before the resolve reply is delivered
			return m, tea.Batch(c1, c2)
		}},
		step{when: func(m Model) bool { return m.status == "import not added: file changed" }},
	)
	if strings.Contains(m.buf.Text(), "import") {
		t.Fatalf("import applied to a changed buffer: %q", m.buf.Text())
	}
}

// typedFast types the strokes in one batch: no message (the 150 ms highlight)
// is delivered between them.
func typedFast(t *testing.T, name, src string, line int, strokes ...string) Model {
	t.Helper()
	m, cmd, _ := compFixtureFile(t, "items", name, src)
	return pumpScript(t, m, cmd, step{when: ready, act: at(line, 0, strokes...)})
}

func TestNoAutoOpenWhenCommentOrStringTypedFast(t *testing.T) {
	cases := map[string][]string{
		"comment": {"/", "/", " ", "P"},
		"string":  {"\"", "P"},
	}
	for name, strokes := range cases {
		t.Run(name, func(t *testing.T) {
			m := typedFast(t, "a.go", "package a\n\nq = \n", 1, strokes...)
			if m.spansVersion == m.buf.Version {
				t.Fatal("setup: the spans are current, nothing is stale")
			}
			if m.comp != nil {
				t.Fatalf("session opened by fast typing into a %s: %+v", name, m.comp)
			}
			controlOpens(t, pumpScript(t, m, nil, step{when: always, act: at(2, 4, "Z")}))
		})
	}
	t.Run("code control", func(t *testing.T) {
		m := typedFast(t, "a.go", "package a\n\nq = \n", 1, "=", " ", "P")
		if m.spansVersion == m.buf.Version {
			t.Fatal("setup: the spans are current")
		}
		controlOpens(t, m)
	})
}

func TestAutoOpenAfterClosedString(t *testing.T) {
	serverUp := func(server string) func(Model) bool {
		return func(m Model) bool { return m.lspSynced && m.lsp.clients[server] != nil }
	}
	cases := []struct {
		name, file, server string
		strokes            []string
		open               bool
	}{
		{"python join", "a.py", "pyright", []string{"\"", ",", " ", "\"", "."}, true},
		{"go length", "a.go", "gopls", []string{"\"", "a", "b", "c", "\"", "."}, true},
		{"dot inside open string", "a.go", "gopls", []string{"\"", "a", "b", "c", "."}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, cmd, logPath := compFixtureFile(t, "items", c.file, "x\n\nq = \n")
			if c.open {
				pumpScript(t, m, cmd,
					step{when: serverUp(c.server), act: at(1, 0, c.strokes...)},
					step{when: applied},
				)
				want := fmt.Sprintf("completion 1:%d 2 .", len(c.strokes))
				if lines := waitLog(t, logPath, "completion", 1); lines[len(lines)-1] != want {
					t.Fatalf("log = %q, want %q", lines, want)
				}
				return
			}
			m = pumpScript(t, m, cmd, step{when: serverUp(c.server), act: at(1, 0, c.strokes...)})
			{
				if m.comp != nil {
					t.Fatalf("session opened inside an open string: %+v", m.comp)
				}
				controlOpens(t, pumpScript(t, m, nil, step{when: always, act: at(2, 4, "Z")}))
			}
		})
	}
}

func TestCtrlSpaceOnUndrawnAutoSession(t *testing.T) {
	t.Run("answered with nothing", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "null", compSrc)
		m = pumpScript(t, m, cmd,
			step{when: ready, act: at(1, 4, "P")},
			step{when: applied},
			step{when: always, act: pressAct("ctrl+space")},
			step{when: func(m Model) bool { return m.status == "no suggestions" }},
		)
		if m.comp != nil {
			t.Fatalf("session kept: %+v", m.comp)
		}
	})
	t.Run("still pending", func(t *testing.T) {
		m, cmd, _ := compFixture(t, "error", compSrc)
		m = pumpScript(t, m, cmd,
			step{when: ready, act: at(1, 4, "P", "ctrl+space")},
			step{when: func(m Model) bool { return strings.HasPrefix(m.status, "completion failed") }},
		)
	})
}

func TestIncompleteCompletionBurstDebouncedToSingleReissue(t *testing.T) {
	m, cmd, logPath := compFixture(t, "incomplete", compSrc)
	settled := func(m Model) bool { return applied(m) && !m.comp.pending }
	m = pumpScript(t, m, cmd,
		step{when: ready, act: at(1, 4, "P")},
		step{when: settled, act: func(m Model) (Model, tea.Cmd) {
			// Rapidly type "ri" in one burst before the debounce fires.
			var cmds []tea.Cmd
			for _, k := range []string{"r", "i"} {
				next, c := m.Update(key(k))
				m = next.(Model)
				cmds = append(cmds, c)
			}
			return m, tea.Batch(cmds...)
		}},
		step{when: settled},
	)
	lines := waitLog(t, logPath, "completion", 2)
	var comps []string
	for _, l := range lines {
		if strings.HasPrefix(l, "completion") {
			comps = append(comps, l)
		}
	}
	want := []string{"completion 1:5 1", "completion 1:7 3"}
	if strings.Join(comps, "|") != strings.Join(want, "|") {
		t.Fatalf("burst completion requests = %q, want %q (only 1 debounced reissue)", comps, want)
	}
}

func TestCancelRequestSentWhenCompletionDismissed(t *testing.T) {
	cancelLog := filepath.Join(t.TempDir(), "cancel.log")
	t.Setenv(lsptest.CancelLogFile, cancelLog)
	m, cmd, logPath := compFixture(t, "slow", compSrc)
	m = pumpScript(t, m, cmd, step{when: ready})
	m, c := at(1, 4, "P")(m)
	// Launch the returned batch commands so the slow completion request reaches the server.
	var launch func(tea.Cmd)
	launch = func(cc tea.Cmd) {
		if cc == nil {
			return
		}
		go func() {
			msg := cc()
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, sub := range batch {
					launch(sub)
				}
			}
		}()
	}
	launch(c)
	waitLog(t, logPath, "completion", 1)

	// Leaving the word cancels the in-flight completion and sends $/cancelRequest.
	m = pressNoRun(m, "space")
	lines := waitLog(t, cancelLog, "cancel ", 1)
	foundCancel := false
	for _, l := range lines {
		if strings.HasPrefix(l, "cancel ") {
			foundCancel = true
			break
		}
	}
	if !foundCancel {
		t.Fatalf("expected $/cancelRequest in cancel log, got %q", lines)
	}
}
