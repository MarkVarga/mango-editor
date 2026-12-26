package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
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
		step{when: ready, act: pressAct("ctrl+k", "i")},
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
		step{when: ready, act: pressAct("ctrl+k", "i")},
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
			m = pressNoRun(m, "ctrl+k", "i") // the request cmd is never run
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
	m = pressNoRun(m, "ctrl+k", "z")
	if m.status != "Ctrl+K z is not a command" || m.buf.Text() != defSrc || m.chordArmed {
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
	m = pressNoRun(m, "ctrl+k", "ctrl+s")
	if m.chordArmed || !strings.Contains(m.status, "saved") {
		t.Fatalf("armed=%v status=%q", m.chordArmed, m.status)
	}
}

func TestIsGlobalKey(t *testing.T) {
	for _, k := range []string{"ctrl+q", "ctrl+s", "ctrl+tab", "ctrl+shift+tab", "ctrl+pgdown", "ctrl+pgup", "alt+left", "alt+right", "alt+b", "alt+f"} {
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

func TestCtrlKInTreeArmsLeader(t *testing.T) {
	m, _, cmd := hoverModel(t, "slow")
	m = pumpScript(t, m, cmd, step{when: ready, act: pressAct("ctrl+k", "b")})
	next, c := m.Update(key("ctrl+k"))
	m = next.(Model)
	if c != nil || !m.chordArmed || m.status != chordWaiting {
		t.Fatalf("armed=%v status=%q", m.chordArmed, m.status)
	}
}

func TestHoverNoInformation(t *testing.T) {
	for _, mode := range []string{"null", "blank"} {
		t.Run(mode, func(t *testing.T) {
			m, _, cmd := hoverModel(t, mode)
			m = pumpScript(t, m, cmd,
				step{when: ready, act: pressAct("ctrl+k", "i")},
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
		step{when: ready, act: pressAct("ctrl+k", "i")},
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
		step{when: func(Model) bool { return true }, act: pressAct("ctrl+k", "i")},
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
	m = pressNoRun(m, "ctrl+k", "i") // the request cmd is never run: it would block
	next, _ := m.Update(runes("z"))
	m = next.(Model)
	if !strings.HasPrefix(m.buf.Text(), "z") || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("typing blocked or lost: %q after %v", m.buf.Text(), time.Since(start))
	}
}

func TestHoverNoServer(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": "x"})
	m = openFile(t, m, dir, "a.txt")
	m = press(t, m, "ctrl+k", "i")
	if m.status != "no language server for this file" {
		t.Fatalf("status = %q", m.status)
	}
}

func TestHoverNotReady(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": defSrc})
	t.Setenv(lsptest.HoverEnvVar, "markdown")
	withFakeServer(t, m, "slowinit")
	m, _ = openViaTree(t, m, "a.go") // server still starting
	m = pressNoRun(m, "ctrl+k", "i")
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
	m = pressNoRun(m, "i")
	if m.status != "no hover: gopls is not ready" {
		t.Fatalf("status = %q", m.status)
	}
}

// chordReply sends the hover request and returns its reply without delivering it.
func chordReply(t *testing.T, m Model) (Model, hoverMsg) {
	t.Helper()
	next, _ := m.Update(key("ctrl+k"))
	next, c := next.(Model).Update(key("i"))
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
		"to the tree":  {"ctrl+k", "b", "ctrl+k", "b"},
		"F12 after":    {"ctrl+k", "d"},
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
	m = pressNoRun(m, "ctrl+k", "i") // newer hover request; its cmd is never run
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
		"f12":   {[]string{"ctrl+k", "d"}, defWaiting},
		"hover": {[]string{"ctrl+k", "i"}, hoverWaiting},
	}
	moves := map[string][]string{
		"typing":      {"x"},
		"deleting":    {"delete"}, // text changes, cursor stays
		"cursor move": {"right"},
		"to the tree": {"ctrl+k", "b"},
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

// ---- Task 5: the box, focus and closing ----

// boxSrc is a 31-line file whose last line is long, so 30 times down then end puts
// the cursor on the bottom row at the right edge.
func boxSrc() string {
	var sb strings.Builder
	sb.WriteString("package a\n")
	for i := 1; i <= 29; i++ {
		fmt.Fprintf(&sb, "var v%02d = %d\n", i, i)
	}
	sb.WriteString("var last = \"" + strings.Repeat("x", 70) + "\"\n")
	return sb.String()
}

func toLastLine() []string { return strings.Split(strings.Repeat("down,", 30)+"down", ",")[:30] }

// boxModel opens a.go (src) with the fake server answering hovers in mode,
// presses pre (cursor moves), and opens the box with Ctrl+K Ctrl+I.
func boxModel(t *testing.T, mode, src string, pre ...string) (Model, string) {
	t.Helper()
	count := filepath.Join(t.TempDir(), "hovers")
	t.Setenv(lsptest.HoverCountFile, count)
	m, _ := newTestModel(t, map[string]string{"a.go": src, "other.go": otherSrc})
	t.Setenv(lsptest.HoverEnvVar, mode)
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct(append(append([]string{}, pre...), "ctrl+k", "i")...)},
		step{when: hovered},
	)
	return m, count
}

func countHovers(t *testing.T, file string) int {
	t.Helper()
	b, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

func viewLines(m Model) []string { return strings.Split(viewText(m), "\n") }

func lineWith(m Model, sub string) (row, col int, ok bool) {
	for i, l := range viewLines(m) {
		if at := strings.Index(l, sub); at >= 0 {
			return i, utf8.RuneCountInString(l[:at]), true
		}
	}
	return 0, 0, false
}

func TestHoverBoxDrawn(t *testing.T) {
	m, _ := boxModel(t, "markdown", defSrc)
	v := viewText(m)
	if !strings.Contains(v, "func F(a int) string") || !strings.Contains(v, "F does things") {
		t.Fatalf("box not drawn:\n%s", v)
	}
}

func TestHoverBoxKeepsLineWidths(t *testing.T) {
	for _, w := range []int{80, 30, 19} {
		m, _ := boxModel(t, "markdown", defSrc)
		m = update(t, m, tea.WindowSizeMsg{Width: w, Height: 24})
		if m.hover == nil {
			t.Fatalf("width %d: resize closed the box", w)
		}
		for i, l := range strings.Split(m.View().Content, "\n") {
			if got := ansi.StringWidth(l); got != w {
				t.Fatalf("width %d: line %d is %d cells: %q", w, i, got, ansi.Strip(l))
			}
		}
		if w == 30 && !strings.Contains(viewText(m), "things.") { // reflowed to the 12-cell content width, not cut
			t.Fatalf("content not reflowed at width 30:\n%s", viewText(m))
		}
		if w == 19 && !strings.Contains(viewText(m), "\u250c\u2500\u2510") { // the 3-cell column holds a whole (tiny) box
			t.Fatalf("box cut off at width 19:\n%s", viewText(m))
		}
	}
}

func TestHoverBoxPlacement(t *testing.T) {
	t.Run("below", func(t *testing.T) {
		m, _ := boxModel(t, "markdown", boxSrc())
		row, _, ok := lineWith(m, "func F(a int) string")
		if !ok || row <= 1+m.cur.Line-m.top {
			t.Fatalf("box row %d (ok=%v), cursor row %d", row, ok, 1+m.cur.Line-m.top)
		}
	})
	t.Run("above on the last row", func(t *testing.T) {
		m, _ := boxModel(t, "markdown", boxSrc(), toLastLine()...)
		cursorRow := 1 + m.cur.Line - m.top
		row, _, ok := lineWith(m, "func F(a int) string")
		if m.cur.Line != 30 || !ok || row >= cursorRow {
			t.Fatalf("cursor line %d row %d, box row %d (ok=%v)", m.cur.Line, cursorRow, row, ok)
		}
	})
	t.Run("shifted left at the right edge", func(t *testing.T) {
		m, _ := boxModel(t, "markdown", boxSrc(), append(toLastLine(), "end")...)
		row, _, ok := lineWith(m, "func F(a int) string")
		if !ok {
			t.Fatal("box not drawn")
		}
		l := viewLines(m)[row]
		if !strings.HasSuffix(l, "func F(a int) string│") || ansi.StringWidth(l) != 80 {
			t.Fatalf("box not kept inside the editor: %q", l)
		}
	})
	t.Run("fewer rows when short", func(t *testing.T) {
		m, _ := boxModel(t, "long", defSrc)
		m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 9})
		v := viewText(m)
		if !strings.Contains(v, "item 03") || strings.Contains(v, "item 04") || !strings.Contains(v, "1-3 of 40") {
			t.Fatalf("expected 3 rows and a footer:\n%s", v)
		}
	})
	t.Run("no room draws nothing", func(t *testing.T) {
		m, _ := boxModel(t, "markdown", defSrc)
		m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 5})
		if strings.Contains(viewText(m), "func F(a int)") {
			t.Fatal("box drawn over the cursor row")
		}
	})
}

func TestHoverFooterOnlyWhenLong(t *testing.T) {
	m, _ := boxModel(t, "markdown", defSrc)
	if v := viewText(m); strings.Contains(v, "Enter focus · e expand") || regexp.MustCompile(`\d+-\d+ of \d+`).MatchString(v) {
		t.Fatalf("long footer on a short box:\n%s", v)
	}
	m, _ = boxModel(t, "long", defSrc)
	v := viewText(m)
	if !strings.Contains(v, "1-12 of 40 · Enter focus · e expand") || !strings.Contains(v, "item 12") || strings.Contains(v, "item 13") {
		t.Fatalf("long box:\n%s", v)
	}
}

func TestAnyKeyClosesAndActs(t *testing.T) {
	m, _ := boxModel(t, "markdown", defSrc)
	m = pressNoRun(m, "right")
	if m.hover != nil || m.cur.Col != 1 {
		t.Fatalf("arrow: hover=%v col=%d", m.hover != nil, m.cur.Col)
	}
	m, _ = boxModel(t, "markdown", defSrc)
	next, _ := m.Update(runes("x"))
	m = next.(Model)
	if m.hover != nil || !strings.HasPrefix(m.buf.Text(), "x") {
		t.Fatalf("typing: hover=%v text=%q", m.hover != nil, m.buf.Text())
	}
}

func TestEscClosesOnly(t *testing.T) {
	m, _ := boxModel(t, "markdown", defSrc, "shift+right")
	if !m.selecting {
		t.Fatal("setup: no selection")
	}
	m = pressNoRun(m, "esc") // as an editor key it would clear the selection
	if m.hover != nil || m.status != "" || m.buf.Text() != defSrc || m.cur.Col != 1 || !m.selecting || m.chordArmed {
		t.Fatalf("hover=%v status=%q cur=%v", m.hover != nil, m.status, m.cur)
	}
}

func TestChordAgainFocusesAndScrolls(t *testing.T) {
	m, count := boxModel(t, "long", defSrc)
	if n := countHovers(t, count); n != 1 {
		t.Fatalf("setup: %d requests", n)
	}
	next, _ := m.Update(key("ctrl+k"))
	next, c := next.(Model).Update(key("i"))
	m = next.(Model)
	if c != nil || m.hover == nil || !m.hover.focused || m.status != "" {
		t.Fatalf("focus: cmd=%v hover=%+v status=%q", c != nil, m.hover, m.status)
	}
	if n := countHovers(t, count); n != 1 {
		t.Fatalf("a second request was sent: %d", n)
	}
	if v := viewText(m); strings.Contains(v, "Enter focus") || !strings.Contains(v, "1-12 of 40") {
		t.Fatalf("hint should be gone:\n%s", v)
	}
	if !m.hover.sel.active || m.hover.sel.selecting {
		t.Fatalf("focus should enter cursor mode without selection: %+v", m.hover.sel)
	}
	// Moving down moves the cursor inside the box, scrolling when passing row 11.
	m = pressNoRun(m, "down")
	if m.hover == nil || m.hover.sel.cur.Line != 1 || m.hover.top != 0 {
		t.Fatalf("down: %+v", m.hover)
	}
	for _, c := range []struct {
		keys []string
		top  int
	}{
		{[]string{"up"}, 0}, {[]string{"up"}, 0},
		{[]string{"pgdown"}, 1}, {[]string{"pgdown"}, 13}, {[]string{"pgdown"}, 25}, {[]string{"pgdown"}, 28},
		{[]string{"pgup"}, 27},
	} {
		m = pressNoRun(m, c.keys...)
		if m.hover == nil || m.hover.top != c.top {
			t.Fatalf("after %v: top = %+v, want %d", c.keys, m.hover, c.top)
		}
	}
	if m.cur != (buffer.Pos{}) {
		t.Fatalf("cursor keys inside hover moved the editor cursor: %v", m.cur)
	}
	m = pressNoRun(m, "esc")
	if m.hover != nil || m.cur != (buffer.Pos{}) || m.buf.Text() != defSrc {
		t.Fatalf("esc: hover=%v", m.hover != nil)
	}
}

func TestFocusedOtherKeySwallowed(t *testing.T) {
	for _, k := range []string{"x", "tab"} {
		m, _ := boxModel(t, "long", defSrc, "right")
		m = pressNoRun(m, "ctrl+k", "i", k)
		if m.hover != nil || m.buf.Text() != defSrc || m.cur != (buffer.Pos{Col: 1}) {
			t.Fatalf("%s: hover=%v text=%q cur=%v", k, m.hover != nil, m.buf.Text(), m.cur)
		}
	}
}

func TestHoverEnterFocusesAndStaysFocused(t *testing.T) {
	m, _ := boxModel(t, "long", defSrc)
	m = pressNoRun(m, "enter")
	if m.hover == nil || !m.hover.focused || !m.hover.sel.active || m.hover.sel.selecting {
		t.Fatalf("Enter should focus hover in cursor-only mode: %+v", m.hover)
	}
	if m.buf.Text() != defSrc {
		t.Fatalf("Enter should not insert a newline into buffer: %q", m.buf.Text())
	}
	// A second Enter while focused stays focused (matching error popup).
	m = pressNoRun(m, "enter")
	if m.hover == nil || !m.hover.focused {
		t.Fatalf("second Enter should keep hover focused: %+v", m.hover)
	}
}

func TestGlobalKeysWinOverHover(t *testing.T) {
	otherPath := func(m Model) string { return filepath.Join(filepath.Dir(m.buf.Path), "other.go") }
	cases := []struct {
		name  string
		focus bool
		armed bool
		key   string
		done  func(m Model) bool
	}{
		{"ctrl+s", false, false, "ctrl+s", func(m Model) bool { return strings.HasPrefix(m.status, "saved ") }},
		{"ctrl+pgdown", false, false, "ctrl+pgdown", func(m Model) bool { return activeName(m) == "other.go" }},
		{"alt+left", false, false, "alt+left", func(m Model) bool { return activeName(m) == "other.go" }},
		{"ctrl+s focused", true, false, "ctrl+s", func(m Model) bool { return strings.HasPrefix(m.status, "saved ") }},
		{"alt+left focused", true, false, "alt+left", func(m Model) bool { return activeName(m) == "other.go" }},
		{"ctrl+s chord armed", false, true, "ctrl+s", func(m Model) bool { return strings.HasPrefix(m.status, "saved ") && !m.chordArmed }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, _ := boxModel(t, "long", defSrc)
			if err := m.OpenFile(otherPath(m)); err != nil {
				t.Fatal(err)
			}
			m = press(t, m, "ctrl+pgup") // back to a.go
			m = pumpScript(t, m, nil,
				step{when: ready, act: pressAct("ctrl+k", "i")},
				step{when: hovered},
			)
			m.back = []place{{path: otherPath(m)}}
			if c.focus {
				m = pressNoRun(m, "ctrl+k", "i")
				if !m.hover.focused {
					t.Fatal("setup: not focused")
				}
			}
			if c.armed {
				m = pressNoRun(m, "ctrl+k")
				if m.hover == nil || !m.chordArmed {
					t.Fatal("setup: chord not armed over the open box")
				}
			}
			m = pressNoRun(m, c.key)
			if m.hover != nil || !c.done(m) {
				t.Fatalf("hover=%v status=%q active=%s", m.hover != nil, m.status, activeName(m))
			}
		})
	}
}

func TestChordEndedLeavesBoxOpen(t *testing.T) {
	for _, k := range []string{"z", "esc"} {
		m, _ := boxModel(t, "markdown", defSrc)
		m = pressNoRun(m, "ctrl+k", k)
		if m.hover == nil || m.chordArmed || m.hover.focused || m.buf.Text() != defSrc {
			t.Fatalf("%s: hover=%v armed=%v", k, m.hover != nil, m.chordArmed)
		}
	}
	m, _ := boxModel(t, "markdown", defSrc)
	m = pressNoRun(m, "ctrl+k")
	if m.hover == nil || !m.chordArmed {
		t.Fatal("ctrl+k must keep the box and arm the chord")
	}
}

func TestBoxClosesOnTabSwitchAndTreeFocus(t *testing.T) {
	for name, change := range map[string]func(m *Model){
		"tab":     func(m *Model) { m.tab = &tab{buf: m.buf} },
		"version": func(m *Model) { m.hover.version-- },
		"tree":    func(m *Model) { m.focus = focusTree },
		"no tab":  func(m *Model) { m.buf = nil },
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := boxModel(t, "markdown", defSrc)
			m.dropStaleRequests()
			if m.hover == nil {
				t.Fatal("closed with nothing changed")
			}
			change(&m)
			m.dropStaleRequests()
			if m.hover != nil {
				t.Fatal("box stayed open")
			}
		})
	}
	m, _ := boxModel(t, "markdown", defSrc)
	m = pressNoRun(m, "ctrl+k", "b")
	if m.hover != nil {
		t.Fatal("ctrl+b left the box open")
	}
}

func TestResizeKeepsBox(t *testing.T) {
	m, _ := boxModel(t, "markdown", defSrc)
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.hover == nil || !strings.Contains(viewText(m), "func F(a int) string") {
		t.Fatalf("hover=%v", m.hover != nil)
	}
}

func TestNewHoverReplacesBox(t *testing.T) {
	m, _ := boxModel(t, "long", defSrc)
	m.hover = &hoverBox{tab: m.tab, version: m.buf.Version, parts: []lsp.HoverPart{{Kind: "markdown", Value: "old"}}, focused: true, top: 3}
	m.hoverSeq++
	m.hoverWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
	m.applyHover(hoverMsg{seq: m.hoverSeq, parts: []lsp.HoverPart{{Kind: "markdown", Value: "fresh"}}})
	if m.hover == nil || m.hover.parts[0].Value != "fresh" || m.hover.focused || m.hover.top != 0 {
		t.Fatalf("hover = %+v", m.hover)
	}
	if v := viewText(m); !strings.Contains(v, "fresh") || strings.Contains(v, "old") {
		t.Fatalf("view:\n%s", v)
	}
}

func TestHoverReplyAfterLastTabClosed(t *testing.T) {
	m, _, cmd := hoverModel(t, "markdown")
	m = pumpScript(t, m, cmd, step{when: ready})
	m, reply := chordReply(t, m)
	m = pressNoRun(m, "ctrl+k", "w") // the only tab closes
	if m.buf != nil {
		t.Fatal("setup: tab still open")
	}
	next, _ := m.Update(reply)
	m = next.(Model)
	if m.hover != nil {
		t.Fatal("reply opened a box with no tab")
	}
	_ = m.View()
}

func TestBoxFillKeepsBackground(t *testing.T) {
	if boxOpen == "" {
		t.Fatal("pickBoxStyle renders no escape codes")
	}
	got := boxFill("a\x1b[31mb\x1b[mc\x1b[0md", 6)
	if n := strings.Count(got, boxOpen); n != 3 || ansi.StringWidth(got) != 6 || !strings.HasPrefix(got, boxOpen) {
		t.Fatalf("background not restored after resets (%d opens, width %d): %q", n, ansi.StringWidth(got), got)
	}
}

func TestPasteWithFocusedBoxClosesItOnly(t *testing.T) {
	m, _ := boxModel(t, "long", defSrc)
	m = pressNoRun(m, "ctrl+k", "i")
	if m.hover == nil || !m.hover.focused {
		t.Fatal("setup: box not focused")
	}
	next, _ := m.Update(tea.PasteMsg{Content: "ZZZ"})
	m = next.(Model)
	if m.hover != nil || m.buf.Text() != defSrc {
		t.Fatalf("paste into a focused box: hover=%v text changed=%v", m.hover != nil, m.buf.Text() != defSrc)
	}
	m, _ = boxModel(t, "long", defSrc)
	m = pressNoRun(m, "ctrl+k", "i")
	m.awaitingPaste = true
	next, _ = m.Update(tea.ClipboardMsg{Content: "ZZZ", Selection: 'c'})
	m = next.(Model)
	if m.hover != nil || m.buf.Text() != defSrc {
		t.Fatalf("clipboard into a focused box: hover=%v text changed=%v", m.hover != nil, m.buf.Text() != defSrc)
	}
}

func TestPasteWithUnfocusedBoxInsertsAndClosesIt(t *testing.T) {
	m, _ := boxModel(t, "markdown", defSrc)
	next, _ := m.Update(tea.PasteMsg{Content: "ZZZ"})
	m = next.(Model)
	if m.hover != nil || !strings.HasPrefix(m.buf.Text(), "ZZZ") {
		t.Fatalf("paste: hover=%v text=%.10q", m.hover != nil, m.buf.Text())
	}
	m, _ = boxModel(t, "markdown", defSrc)
	m.awaitingPaste = true
	next, _ = m.Update(tea.ClipboardMsg{Content: "ZZZ", Selection: 'c'})
	m = next.(Model)
	if m.hover != nil || !strings.HasPrefix(m.buf.Text(), "ZZZ") {
		t.Fatalf("clipboard: hover=%v text=%.10q", m.hover != nil, m.buf.Text())
	}
}

func TestPasteDisarmsChordAndClearsLoading(t *testing.T) {
	m, _, cmd := hoverModel(t, "markdown")
	m = pumpScript(t, m, cmd, step{when: ready})
	m = pressNoRun(m, "ctrl+k")
	next, _ := m.Update(tea.PasteMsg{Content: "ZZZ"})
	m = next.(Model)
	if m.chordArmed {
		t.Fatal("paste left the chord armed")
	}
	m, reply := chordReply(t, m)
	if m.status != hoverWaiting {
		t.Fatalf("setup: status = %q", m.status)
	}
	next, _ = m.Update(tea.PasteMsg{Content: "YYY"})
	m = next.(Model)
	if m.status == hoverWaiting {
		t.Fatal("loading status left behind after paste")
	}
	next, _ = m.Update(reply)
	if next.(Model).hover != nil {
		t.Fatal("reply for pre-paste text opened a box")
	}
}

func TestAsyncTabChangeDisarmsChord(t *testing.T) {
	m, dir, cmd := hoverModel(t, "markdown")
	m = pumpScript(t, m, cmd, step{when: ready})
	m = pressNoRun(m, "ctrl+k")
	if !m.chordArmed {
		t.Fatal("setup: chord not armed")
	}
	if err := m.OpenFile(filepath.Join(dir, "other.go")); err != nil { // what an F12 reply that jumps to another file does
		t.Fatal(err)
	}
	if m.chordArmed {
		t.Fatal("chord still armed after the active tab changed")
	}
}

func TestHoverWithNoRoomSaysSoAndOpensNothing(t *testing.T) {
	m, _, cmd := hoverModel(t, "markdown")
	m = pumpScript(t, m, cmd, step{when: ready})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 4})
	m = next.(Model)
	m = pumpScript(t, m, nil, step{when: func(Model) bool { return true }, act: pressAct("ctrl+k", "i")},
		step{when: func(m Model) bool { return m.status != hoverWaiting }})
	if m.hover != nil || m.status != "no room for hover" {
		t.Fatalf("hover=%v status=%q", m.hover != nil, m.status)
	}
	m = pressNoRun(m, "ctrl+k", "i") // no invisible focused box may swallow keys
	m = pressNoRun(m, "x")
	if !strings.HasPrefix(m.buf.Text(), "x") {
		t.Fatalf("an invisible box swallowed a key: %.10q", m.buf.Text())
	}
}

func TestExtractDeclarationBlock(t *testing.T) {
	tsLines := strings.Split(`// comment
export interface User {
  id: string;
  meta: { role: string }; // brace inside comment }
  label: "a } b";
}
export type Other = number;`, "\n")
	gotTS := extractDeclarationBlock(tsLines, 1, 60)
	if !strings.Contains(gotTS, "export interface User {") || !strings.Contains(gotTS, `label: "a } b";`) || strings.Contains(gotTS, "Other") {
		t.Fatalf("TS interface extraction:\n%s", gotTS)
	}

	pyLines := strings.Split(`class Config:
    host: str
    port: int

def next_fn():
    pass`, "\n")
	gotPy := extractDeclarationBlock(pyLines, 0, 60)
	if !strings.Contains(gotPy, "host: str") || !strings.Contains(gotPy, "port: int") || strings.Contains(gotPy, "next_fn") {
		t.Fatalf("Python class extraction:\n%s", gotPy)
	}

	unionLines := strings.Split(`export type Status =
  | "pending"
  | "active"
  | "done";
const after = 1;`, "\n")
	gotUnion := extractDeclarationBlock(unionLines, 0, 60)
	if !strings.Contains(gotUnion, `"pending"`) || !strings.Contains(gotUnion, `"done";`) || strings.Contains(gotUnion, "after") {
		t.Fatalf("TS union extraction:\n%s", gotUnion)
	}
}

func TestHoverExpandAndCollapseTypeInternals(t *testing.T) {
	t.Setenv(lsptest.HoverEnvVar, "markdown")
	files := map[string]string{
		"a.go": "package a\n\nvar u User\n",
		"other.go": `package a


type User struct {
	ID    string
	Email string
}
`,
	}
	m, _, cmd := defModel(t, "other", files)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "i")},
		step{when: func(m Model) bool { return m.hover != nil }},
	)
	// Focus hover (2nd Ctrl+K i), then press 'e' to expand type definition internals.
	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: pressAct("ctrl+k", "i", "e")},
		step{when: func(m Model) bool { return m.hover != nil && m.hover.expanded }},
	)
	v := viewText(m)
	if !strings.Contains(v, "type User struct") || !strings.Contains(v, "ID    string") || !strings.Contains(v, "Email string") {
		t.Fatalf("expanded hover missing struct fields:\n%s", v)
	}
	if !strings.Contains(v, "e collapse") {
		t.Fatalf("expanded hover footer missing collapse hint:\n%s", v)
	}

	// Press 'e' again to collapse back to original hover parts.
	m = pressNoRun(m, "e")
	if m.hover == nil || m.hover.expanded {
		t.Fatalf("expected hover collapsed: %+v", m.hover)
	}
	if v2 := viewText(m); strings.Contains(v2, "Email string") {
		t.Fatalf("collapsed hover still contains expanded fields:\n%s", v2)
	}
}

func TestHoverDirectExpandUnfocusedAndFocusedWithE(t *testing.T) {
	t.Setenv(lsptest.HoverEnvVar, "markdown")
	files := map[string]string{
		"a.go": "package a\n\nvar u User\n",
		"other.go": `package a


type User struct {
	ID    string
	Email string
}
`,
	}
	m, _, cmd := defModel(t, "other", files)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "i")},
		step{when: func(m Model) bool { return m.hover != nil }},
	)
	// Press 'e' directly while unfocused to expand without focusing first.
	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: pressAct("e")},
		step{when: func(m Model) bool { return m.hover != nil && m.hover.expanded }},
	)
	if m.hover.focused || m.hover.sel.active {
		t.Fatalf("unfocused 'e' expand should not focus popup: %+v", m.hover)
	}
	if v := viewText(m); !strings.Contains(v, "Email string") || !strings.Contains(v, "e collapse") {
		t.Fatalf("unfocused expanded hover missing fields/hint:\n%s", v)
	}

	// Pressing 'e' again while unfocused collapses without activating cursor mode.
	m = pressNoRun(m, "e")
	if m.hover == nil || m.hover.expanded || m.hover.focused || m.hover.sel.active {
		t.Fatalf("unfocused 'e' collapse unexpected state: %+v", m.hover)
	}

	// Focus via Enter, then press 'e' inside focused popup to expand and collapse.
	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: pressAct("enter", "e")},
		step{when: func(m Model) bool { return m.hover != nil && m.hover.focused && m.hover.expanded }},
	)
	m = pressNoRun(m, "e")
	if m.hover == nil || !m.hover.focused || m.hover.expanded {
		t.Fatalf("focused 'e' collapse unexpected state: %+v", m.hover)
	}
}

func TestHoverBoxLayoutCacheReusedOnNavigationAndInvalidatedOnExpandCollapse(t *testing.T) {
	var code strings.Builder
	code.WriteString("type BigStruct struct {\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&code, "\tField%02d string\n", i)
	}
	code.WriteString("}\n")

	m, _ := newTestModel(t, map[string]string{"a.go": "package a\nvar x BigStruct\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = openViaTree(t, m, "a.go")
	m.hover = &hoverBox{
		tab:       m.tab,
		version:   m.buf.Version,
		cur:       m.cur,
		baseParts: []lsp.HoverPart{{Kind: "code", Lang: "go", Value: "var x BigStruct"}},
		parts: []lsp.HoverPart{
			{Kind: "code", Lang: "go", Value: "var x BigStruct"},
			{Kind: "code", Lang: "go", Value: code.String()},
		},
		expanded: true,
	}

	m.focusHover()
	if len(m.hover.cacheContent) == 0 || len(m.hover.cachePlain) != len(m.hover.cacheContent) {
		t.Fatalf("expected hover cache populated after focusHover")
	}
	firstPtr := &m.hover.cacheContent[0]

	// Navigate down several times and render full view each time: cache slice must be reused (no re-lexing).
	for i := 0; i < 10; i++ {
		m = pressNoRun(m, "down")
		_ = m.render()
		if &m.hover.cacheContent[0] != firstPtr {
			t.Fatalf("step %d: hover cache was unexpectedly reallocated during cursor navigation", i)
		}
	}

	// Collapsing invalidates cache and shrinks content.
	prevLen := len(m.hover.cacheContent)
	m.collapseHover()
	if len(m.hover.cacheContent) >= prevLen {
		t.Fatalf("expected smaller cached content after collapse: %d >= %d", len(m.hover.cacheContent), prevLen)
	}
	collapsedPtr := &m.hover.cacheContent[0]

	// Resizing to a narrower width invalidates cache for the new wrap width.
	m = update(t, m, tea.WindowSizeMsg{Width: 40, Height: 40})
	_ = m.render()
	if &m.hover.cacheContent[0] == collapsedPtr && m.hover.cacheKey.wrapW != max(1, min(hoverMaxWidth, m.editorWidth()-2)) {
		t.Fatalf("expected cache wrapW to update on narrow resize, got %+v", m.hover.cacheKey)
	}
}
