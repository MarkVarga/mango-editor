package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
)

const refOtherSrc = "package a\n\n\nfunc other() { main() }\n"

// refModel opens a.go with the fake server answering references in mode
// (and definitions with "one", hovers with markdown). The returned cmd must be
// pumped (pumpScript) to start the server.
func refModel(t *testing.T, mode string) (Model, string, tea.Cmd) {
	t.Helper()
	t.Setenv(lsptest.RefEnvVar, mode)
	t.Setenv(lsptest.HoverEnvVar, "markdown")
	return defModel(t, "one", map[string]string{"a.go": defSrc, "other.go": refOtherSrc})
}

func hasPick(m Model) bool { return m.pick != nil }

// refReply presses Shift+F12 and returns the server's reply without
// delivering it.
func refReply(t *testing.T, m Model) (Model, referencesMsg) {
	t.Helper()
	next, c := chordUpdate(m, "ctrl+k", "r")
	m = next.(Model)
	if c == nil {
		t.Fatalf("no request sent; status=%q", m.status)
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- c() }()
	select {
	case msg := <-ch:
		return m, msg.(referencesMsg)
	case <-time.After(5 * time.Second):
		t.Fatal("no reply")
	}
	return m, referencesMsg{}
}

// pickRows lists the open pick list as "label|code" per entry.
func pickRows(m Model) []string {
	var out []string
	for _, it := range m.pick.items {
		out = append(out, it.label+"|"+it.code)
	}
	return out
}

func TestShiftF12OpensList(t *testing.T) {
	m, _, cmd := refModel(t, "many")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "r")},
		step{when: hasPick},
	)
	want := []string{"a.go:1|package a", "a.go:3|func main() {}", "other.go:4|func other() { main() }"}
	got := pickRows(m)
	if m.pick.title != "3 references" || strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("title=%q rows=%q", m.pick.title, got)
	}
	if m.cur != (buffer.Pos{}) || m.status != "" {
		t.Fatalf("cur=%v status=%q", m.cur, m.status)
	}
	if v := viewText(m); !strings.Contains(v, "3 references") || !strings.Contains(v, "other.go:4") {
		t.Fatalf("view lacks the list:\n%s", v)
	}
}

func TestShiftF12SingleStillLists(t *testing.T) {
	m, _, cmd := refModel(t, "one")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "r")},
		step{when: hasPick},
	)
	if m.pick.title != "1 reference" || len(m.pick.items) != 1 || m.cur != (buffer.Pos{}) || len(m.tabs) != 1 {
		t.Fatalf("pick=%+v cur=%v", m.pick, m.cur)
	}
}

func TestShiftF12EnterJumpsWithHistory(t *testing.T) {
	m, _, cmd := refModel(t, "many")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "r")},
		step{when: hasPick, act: pressAct("down", "down", "enter")},
		step{when: func(m Model) bool { return activeName(m) == "other.go" }},
	)
	if m.pick != nil || m.cur != (buffer.Pos{Line: 3, Col: 5}) || len(m.tabs) != 2 {
		t.Fatalf("pick=%v cur=%v tabs=%v", m.pick != nil, m.cur, tabNames(m))
	}
	m = press(t, m, "alt+left")
	if activeName(m) != "a.go" || m.cur != (buffer.Pos{}) {
		t.Fatalf("after alt+left: %s %v", activeName(m), m.cur)
	}
}

func TestShiftF12Preselect(t *testing.T) {
	m, _, cmd := refModel(t, "many")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("down", "down", "right", "right", "right", "right", "right", "right", "ctrl+k", "r")},
		step{when: hasPick},
	)
	if m.cur != (buffer.Pos{Line: 2, Col: 6}) {
		t.Fatalf("setup: cur = %v", m.cur)
	}
	if got := m.pick.items[m.pick.sel].label; got != "a.go:3" {
		t.Fatalf("selected %q, want a.go:3", got)
	}
}

func TestPreselectRules(t *testing.T) {
	m, _, cmd := refModel(t, "one")
	m = pumpScript(t, m, cmd, step{when: ready})
	dir := filepath.Dir(m.buf.Path)
	here, other := lsp.PathToURI(m.buf.Path), lsp.PathToURI(filepath.Join(dir, "other.go"))
	at := func(uri string, line, from, to int) lsp.Location {
		return lsp.Location{URI: uri, Range: lsp.Range{
			Start: lsp.Position{Line: line, Character: from}, End: lsp.Position{Line: line, Character: to}}}
	}
	locs := []lsp.Location{at(other, 0, 0, 1), at(here, 0, 0, 1), at(here, 2, 5, 9)}
	m.pick = nil
	for name, tc := range map[string]struct {
		cur  buffer.Pos
		want int
	}{
		"on the first":       {buffer.Pos{Line: 0, Col: 0}, 0},
		"inside":             {buffer.Pos{Line: 2, Col: 7}, 1},
		"range start":        {buffer.Pos{Line: 2, Col: 5}, 1},
		"just after the end": {buffer.Pos{Line: 2, Col: 9}, 1},
		"before, same line":  {buffer.Pos{Line: 2, Col: 1}, 1},
		"earlier line":       {buffer.Pos{Line: 1, Col: 0}, 1},
		"past all":           {buffer.Pos{Line: 2, Col: 12}, 0},
	} {
		m.cur = tc.cur
		if got := m.preselect(m.sortReferences(locs, newPathKeys())); got != tc.want {
			t.Errorf("%s: preselect = %d, want %d", name, got, tc.want)
		}
	}
	m.cur = buffer.Pos{Line: 2, Col: 7}
	others := []lsp.Location{at(other, 0, 0, 1), at(other, 4, 0, 1)}
	if got := m.preselect(m.sortReferences(others, newPathKeys())); got != 0 {
		t.Errorf("only other files: preselect = %d, want 0", got)
	}
}

func TestShiftF12UsesUnsavedText(t *testing.T) {
	m, dir, cmd := refModel(t, "many")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: func(m Model) (Model, tea.Cmd) {
			if err := m.OpenFile(filepath.Join(dir, "other.go")); err != nil {
				t.Fatal(err)
			}
			var cmds []tea.Cmd
			for _, msg := range []tea.Msg{key("down"), key("down"), key("down"), runes("X")} {
				next, c := m.Update(msg)
				m = next.(Model)
				cmds = append(cmds, c)
			}
			return m, tea.Batch(cmds...)
		}},
		step{when: func(m Model) bool { return ready(m) && activeName(m) == "other.go" }, act: pressAct("ctrl+pgup")},
		step{when: func(m Model) bool { return ready(m) && activeName(m) == "a.go" }, act: pressAct("ctrl+k", "r")},
		step{when: hasPick},
	)
	rows := pickRows(m)
	if len(rows) != 3 || rows[2] != "other.go:4|Xfunc other() { main() }" {
		t.Fatalf("rows = %q (disk text must not win over the buffer)", rows)
	}
}

func TestShiftF12FarAndMissing(t *testing.T) {
	t.Run("far", func(t *testing.T) {
		m, _, cmd := refModel(t, "far")
		m = pumpScript(t, m, cmd,
			step{when: ready, act: pressAct("ctrl+k", "r")},
			step{when: hasPick},
		)
		if rows := pickRows(m); len(rows) != 1 || rows[0] != "a.go:100|" {
			t.Fatalf("rows = %q", rows)
		}
	})
	t.Run("missing", func(t *testing.T) {
		m, _, cmd := refModel(t, "missing")
		m = pumpScript(t, m, cmd,
			step{when: ready, act: pressAct("ctrl+k", "r")},
			step{when: hasPick},
		)
		if rows := pickRows(m); len(rows) != 2 || rows[0] != "a.go:3|func main() {}" || rows[1] != "gone.go:1|" {
			t.Fatalf("rows = %q", rows)
		}
		_ = viewText(m) // drawing an entry without code must not panic
	})
}

func TestShiftF12Statuses(t *testing.T) {
	for name, tc := range map[string]struct {
		mode string
		ok   func(string) bool
	}{
		"no result": {"null", func(s string) bool { return s == "no references found" }},
		"error": {"error", func(s string) bool {
			return strings.HasPrefix(s, "references failed: ") && strings.Contains(s, "boom")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, cmd := refModel(t, tc.mode)
			m = pumpScript(t, m, cmd,
				step{when: ready, act: pressAct("ctrl+k", "r")},
				step{when: func(m Model) bool { return tc.ok(m.status) }},
			)
			if m.pick != nil {
				t.Fatal("a list opened")
			}
		})
	}
}

func TestShiftF12Timeout(t *testing.T) {
	m, _, cmd := refModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready})
	m.refTimeout = 50 * time.Millisecond
	pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: pressAct("ctrl+k", "r")},
		step{when: func(m Model) bool { return m.status == "references failed: timed out" }},
	)
}

func TestShiftF12WaitingStatus(t *testing.T) {
	m, _, cmd := refModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready})
	next, c := chordUpdate(m, "ctrl+k", "r")
	if c == nil || next.(Model).status != "finding references…" {
		t.Fatalf("cmd=%v status=%q", c != nil, next.(Model).status)
	}
}

func TestShiftF12NotReady(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": defSrc})
	t.Setenv(lsptest.RefEnvVar, "one")
	withFakeServer(t, m, "slowinit")
	m, _ = openViaTree(t, m, "a.go") // server still starting
	next, c := chordUpdate(m, "ctrl+k", "r")
	if got := next.(Model).status; got != "no references: gopls is not ready" || c != nil {
		t.Fatalf("status = %q cmd=%v", got, c != nil)
	}
}

func TestShiftF12NoServerForFile(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": "x"})
	m = openFile(t, m, dir, "a.txt")
	m = press(t, m, "ctrl+k", "r")
	if m.status != "no language server for this file" {
		t.Fatalf("status = %q", m.status)
	}
}

func TestShiftF12WithoutFileShowsStatus(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": defSrc})
	next, c := chordUpdate(m, "ctrl+k", "r")
	m = next.(Model)
	if c != nil || m.status != "no file open" || m.pick != nil {
		t.Fatalf("cmd=%v status=%q pick=%v", c != nil, m.status, m.pick != nil)
	}
}

func TestShiftF12StaleReplyIgnored(t *testing.T) {
	for name, moveOn := range map[string][]string{
		"typed":        {"x"},
		"deleted":      {"delete"},
		"cursor moved": {"right"},
		"second press": {"ctrl+k", "r"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, cmd := refModel(t, "many")
			m = pumpScript(t, m, cmd, step{when: ready})
			m, reply := refReply(t, m)
			for _, s := range moveOn {
				var next tea.Model
				if s == "x" {
					next, _ = m.Update(runes(s))
				} else {
					next, _ = m.Update(key(s)) // a second press sends a request we never deliver
				}
				m = next.(Model)
			}
			next, _ := m.Update(reply)
			if got := next.(Model); got.pick != nil {
				t.Fatalf("a stale reply opened the list; status=%q", got.status)
			}
		})
	}
}

func TestRefsReplyAfterStatusReplaced(t *testing.T) {
	m, _, cmd := refModel(t, "many")
	m = pumpScript(t, m, cmd, step{when: ready})
	m, reply := refReply(t, m)
	m.status = "something else" // the waiting status is gone, so no key-time cleanup applies
	next, _ := m.Update(runes("x"))
	next, _ = next.(Model).Update(reply)
	if next.(Model).pick != nil {
		t.Fatal("a stale reply opened the list")
	}
}

func TestRefsCancelledByF12AndHover(t *testing.T) {
	t.Run("leaving the tab and coming back", func(t *testing.T) {
		m, dir, cmd := refModel(t, "many")
		m = pumpScript(t, m, cmd, step{when: ready})
		if err := m.OpenFile(filepath.Join(dir, "other.go")); err != nil {
			t.Fatal(err)
		}
		m = press(t, m, "ctrl+pgup") // back to a.go, cursor (0,0)
		m, reply := refReply(t, m)
		m = press(t, m, "ctrl+pgdown", "ctrl+pgup")
		next, _ := m.Update(reply)
		if next.(Model).pick != nil {
			t.Fatal("a references reply opened a list after leaving the tab")
		}
	})
	t.Run("F12 after Shift+F12", func(t *testing.T) {
		m, _, cmd := refModel(t, "many")
		m = pumpScript(t, m, cmd, step{when: ready})
		m, reply := refReply(t, m)
		m = pressNoRun(m, "ctrl+k", "d") // the request cmd is never run
		next, _ := m.Update(reply)
		if next.(Model).pick != nil {
			t.Fatal("a references reply opened a list after F12")
		}
	})
	t.Run("hover after Shift+F12", func(t *testing.T) {
		m, _, cmd := refModel(t, "many")
		m = pumpScript(t, m, cmd, step{when: ready})
		m, reply := refReply(t, m)
		m = pressNoRun(m, "ctrl+k", "i")
		next, _ := m.Update(reply)
		if next.(Model).pick != nil {
			t.Fatal("a references reply opened a list after hover")
		}
	})
	t.Run("history move", func(t *testing.T) {
		m, _, cmd := refModel(t, "many")
		m = pumpScript(t, m, cmd, step{when: ready})
		m.back = []place{{path: m.buf.Path}} // a history entry at the very same spot
		m, reply := refReply(t, m)
		m = press(t, m, "alt+left")
		next, _ := m.Update(reply)
		if next.(Model).pick != nil {
			t.Fatal("a references reply opened a list after a history move")
		}
	})
	t.Run("Shift+F12 after F12", func(t *testing.T) {
		m, _, cmd := refModel(t, "many")
		m = pumpScript(t, m, cmd, step{when: ready})
		m, reply := f12Reply(t, m) // the server answers (2,5)
		m = pressNoRun(m, "ctrl+k", "r")
		next, _ := m.Update(reply)
		if got := next.(Model).cur; got != (buffer.Pos{}) {
			t.Fatalf("a definition reply jumped after Shift+F12: %v", got)
		}
	})
	t.Run("Shift+F12 after hover", func(t *testing.T) {
		m, _, cmd := refModel(t, "many")
		m = pumpScript(t, m, cmd, step{when: ready})
		m = pressNoRun(m, "ctrl+k")
		next, c := m.Update(key("i"))
		m = next.(Model)
		ch := make(chan tea.Msg, 1)
		go func() { ch <- c() }()
		var reply tea.Msg
		select {
		case reply = <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("no hover reply")
		}
		m = pressNoRun(m, "ctrl+k", "r")
		next, _ = m.Update(reply)
		if next.(Model).hover != nil {
			t.Fatal("a hover reply opened a box after Shift+F12")
		}
	})
}

func TestRefsWaitingClearedOnTyping(t *testing.T) {
	m, _, cmd := refModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready})
	m = pressNoRun(m, "ctrl+k", "r") // the request cmd is never run
	if m.status != refWaiting {
		t.Fatalf("setup: status = %q", m.status)
	}
	next, _ := m.Update(runes("x"))
	if got := next.(Model).status; got != "" {
		t.Fatalf("status after typing = %q, want empty", got)
	}
}

func TestShiftF12ClosesHoverBox(t *testing.T) {
	for name, more := range map[string][]string{
		"unfocused box": nil,
		"focused box":   {"ctrl+k", "i"}, // a second press focuses the box
		"chord armed":   {"ctrl+k"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, cmd := refModel(t, "many")
			m = pumpScript(t, m, cmd,
				step{when: ready, act: pressAct("ctrl+k", "i")},
				step{when: hovered, act: pressAct(more...)},
				step{when: func(Model) bool { return true }, act: pressAct("ctrl+k", "r")},
				step{when: hasPick},
			)
			if m.hover != nil || m.chordArmed {
				t.Fatalf("hover=%v chord=%v status=%q", m.hover != nil, m.chordArmed, m.status)
			}
		})
	}
}

func TestReadLines(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	crlf := write("crlf.go", "one\r\ntwo\r\n")
	big := write("big.txt", strings.Repeat("x", refMaxFileSize+1))
	ok := write("ok.go", "a\nb")
	loc := func(uri string) lsp.Location { return lsp.Location{URI: uri} }
	disk := readLines([]lsp.Location{
		loc(lsp.PathToURI(crlf)), loc(lsp.PathToURI(crlf)), loc(lsp.PathToURI(big)), loc(lsp.PathToURI(ok)),
		loc(lsp.PathToURI(filepath.Join(dir, "gone.go"))), loc("jdt://x/Y.class"), loc(lsp.PathToURI(dir)),
	})
	if got := strings.Join(disk[crlf], "|"); got != "one|two|" {
		t.Errorf("crlf lines = %q", got)
	}
	if got := strings.Join(disk[ok], "|"); got != "a|b" {
		t.Errorf("ok lines = %q", got)
	}
	if len(disk) != 2 {
		t.Errorf("only readable files belong in the map, got %d entries: %v", len(disk), disk)
	}
}

func TestSortReferencesOrder(t *testing.T) {
	m, _, cmd := refModel(t, "one")
	m = pumpScript(t, m, cmd, step{when: ready})
	dir := filepath.Dir(m.buf.Path)
	here := lsp.PathToURI(m.buf.Path)
	// both exist: Canonical expands 8.3 names only for files that do
	if err := os.WriteFile(filepath.Join(dir, "0.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, last := lsp.PathToURI(filepath.Join(dir, "0.go")), lsp.PathToURI(filepath.Join(dir, "other.go"))
	at := func(uri string, line, char int) lsp.Location {
		return lsp.Location{URI: uri, Range: lsp.Range{Start: lsp.Position{Line: line, Character: char}}}
	}
	in := []lsp.Location{at(last, 0, 0), at(here, 5, 0), at(first, 9, 9), at(here, 1, 3), at(first, 2, 0), at(here, 1, 1)}
	want := []lsp.Location{at(here, 1, 1), at(here, 1, 3), at(here, 5, 0), at(first, 2, 0), at(first, 9, 9), at(last, 0, 0)}
	got := m.sortReferences(in, newPathKeys()).locs()
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v\nwant     %v", got, want)
		}
	}
	if in[0] != at(last, 0, 0) {
		t.Fatal("the input slice was reordered")
	}
}

// countPathKeys replaces pathKey with a lower-casing counter for the test.
func countPathKeys(t *testing.T) map[string]int {
	t.Helper()
	counts := map[string]int{}
	orig := pathKey
	pathKey = func(p string) string { counts[p]++; return strings.ToLower(p) }
	t.Cleanup(func() { pathKey = orig })
	return counts
}

// A few hundred references must cost one canonicalization per distinct path
// (each is a file system round trip: 1000 references froze the editor).
func TestApplyReferencesCanonicalizesEachPathOnce(t *testing.T) {
	m, _, cmd := refModel(t, "one")
	m = pumpScript(t, m, cmd, step{when: ready})
	dir := filepath.Dir(m.buf.Path)
	other := filepath.Join(dir, "other.go")
	if err := m.OpenFile(other); err != nil { // a tab for a second file
		t.Fatal(err)
	}
	m.activate(0)
	files := []string{m.buf.Path, other, filepath.Join(dir, "x.go"), filepath.Join(dir, "y.go")}
	var locs []lsp.Location
	for i := 0; i < 400; i++ {
		locs = append(locs, lsp.Location{URI: lsp.PathToURI(files[i%len(files)]),
			Range: lsp.Range{Start: lsp.Position{Line: i % 7, Character: i % 5}}})
	}
	counts := countPathKeys(t)
	m.pick = nil
	m.refWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
	m.applyReferences(referencesMsg{seq: m.refSeq, locs: locs})
	if m.pick == nil || len(m.pick.items) != len(locs) {
		t.Fatalf("no list: status=%q", m.status)
	}
	for p, n := range counts {
		if n != 1 {
			t.Errorf("%q canonicalized %d times", p, n)
		}
	}
	if len(counts) > len(files) {
		t.Errorf("%d distinct paths canonicalized, only %d exist: %v", len(counts), len(files), counts)
	}
}

// The same file under two spellings is one file: it sorts together, ordered by
// line, wherever the file system folds case.
func TestSortReferencesUsesCanonicalKey(t *testing.T) {
	m, _, cmd := refModel(t, "one")
	m = pumpScript(t, m, cmd, step{when: ready})
	dir := filepath.Dir(m.buf.Path)
	at := func(name string, line int) lsp.Location {
		return lsp.Location{URI: lsp.PathToURI(filepath.Join(dir, name)), Range: lsp.Range{Start: lsp.Position{Line: line}}}
	}
	countPathKeys(t) // folds case, as Windows and macOS do
	in := []lsp.Location{at("B.go", 5), at("c.go", 0), at("b.go", 2)}
	want := []lsp.Location{at("b.go", 2), at("B.go", 5), at("c.go", 0)}
	got := m.sortReferences(in, newPathKeys()).locs()
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v\nwant     %v", got, want)
		}
	}
}
