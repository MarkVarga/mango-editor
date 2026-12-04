package ui

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func tabNames(m Model) []string {
	var out []string
	for _, t := range m.tabs {
		out = append(out, filepath.Base(t.buf.Path))
	}
	return out
}

func TestOpenSecondFileKeepsFirst(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x", "b.go": "y"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, runes("z"))
	m = openFile(t, m, dir, "b.go")
	if len(m.tabs) != 2 || filepath.Base(m.buf.Path) != "b.go" {
		t.Fatalf("tabs=%v active=%s", tabNames(m), m.buf.Path)
	}
	m.activate(0)
	if m.buf.Text() != "zx" || !m.buf.Dirty {
		t.Fatalf("a.go text=%q dirty=%v", m.buf.Text(), m.buf.Dirty)
	}
}

func TestReopenSwitchesToExistingTab(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x", "b.go": "y"})
	m = openFile(t, m, dir, "a.go")
	m = openFile(t, m, dir, "b.go")
	m = openFile(t, m, dir, "a.go")
	if len(m.tabs) != 2 || m.active != 0 {
		t.Fatalf("tabs=%v active=%d", tabNames(m), m.active)
	}
	if runtime.GOOS == "windows" {
		m.activate(1)
		if err := m.OpenFile(filepath.Join(dir, "A.GO")); err != nil {
			t.Fatal(err)
		}
		if len(m.tabs) != 2 || m.active != 0 {
			t.Fatalf("case-different path: tabs=%v active=%d", tabNames(m), m.active)
		}
	}
}

func TestNewTabOpensAfterActive(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a": "", "b": "", "c": "", "d": ""})
	for _, n := range []string{"a", "b", "c"} {
		m = openFile(t, m, dir, n)
	}
	m.activate(0)
	m = openFile(t, m, dir, "d")
	if got := strings.Join(tabNames(m), ","); got != "a,d,b,c" {
		t.Fatalf("order = %s", got)
	}
	if m.active != 1 {
		t.Fatalf("active = %d", m.active)
	}
}

func TestTabKeepsCursorScrollSelectionUndo(t *testing.T) {
	long := strings.Repeat("line\n", 100)
	m, dir := newTestModel(t, map[string]string{"a.go": "abc\ndef\n" + long, "b.go": "y"})
	m = openFile(t, m, dir, "a.go")
	m = press(t, m, "down", "right", "right")
	m = update(t, m, runes("Q"))
	m = press(t, m, "pgdown", "pgdown", "shift+right")
	cur, top, anchor, sel := m.cur, m.top, m.anchor, m.selecting
	if top == 0 || !sel {
		t.Fatalf("setup: top=%d selecting=%v", top, sel)
	}
	m = openFile(t, m, dir, "b.go")
	m = update(t, m, runes("w"))
	m.activate(0)
	if m.cur != cur || m.top != top || m.anchor != anchor || m.selecting != sel {
		t.Fatalf("state lost: cur=%v/%v top=%d/%d anchor=%v/%v sel=%v", m.cur, cur, m.top, top, m.anchor, anchor, m.selecting)
	}
	m = press(t, m, "esc", "ctrl+z")
	if !strings.HasPrefix(m.buf.Text(), "abc\ndef\n") {
		t.Fatalf("undo did not undo a.go's edit: %q", m.buf.Text()[:10])
	}
}

func TestFailedOpenAddsNoTab(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x", "bin": "a\x00b"})
	m = openFile(t, m, dir, "a.go")
	if err := m.OpenFile(filepath.Join(dir, "bin")); err == nil {
		t.Fatal("binary opened")
	}
	if len(m.tabs) != 1 || filepath.Base(m.buf.Path) != "a.go" || m.status == "" {
		t.Fatalf("tabs=%v status=%q", tabNames(m), m.status)
	}
}

func TestHighlightMsgTargetsItsOwnTab(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "package a", "b.go": "package b"})
	m = openFile(t, m, dir, "a.go")
	a := m.buf
	typeNoTick := func(m Model, s string) Model { // keep the highlight tick pending
		next, _ := m.Update(runes(s))
		return next.(Model)
	}
	m = typeNoTick(m, "x")
	m = openFile(t, m, dir, "b.go")
	m = typeNoTick(m, "y")
	if a.Version != m.buf.Version || m.spansVersion == m.buf.Version {
		t.Fatalf("setup: versions %d/%d, b spans %d", a.Version, m.buf.Version, m.spansVersion)
	}
	before := m.spansVersion
	next, _ := m.Update(highlightMsg{buf: a, version: a.Version})
	m = next.(Model)
	if m.spansVersion != before {
		t.Fatalf("b was rehighlighted by a's message: %d -> %d", before, m.spansVersion)
	}
	m.activate(0)
	if m.spansVersion != a.Version {
		t.Fatalf("a not rehighlighted: spansVersion=%d version=%d", m.spansVersion, a.Version)
	}
}

// threeTabs opens a, b, c (c active).
func threeTabs(t *testing.T) (Model, string) {
	t.Helper()
	m, dir := newTestModel(t, map[string]string{"a": "1", "b": "2", "c": "3"})
	for _, n := range []string{"a", "b", "c"} {
		m = openFile(t, m, dir, n)
	}
	return m, dir
}

func activeName(m Model) string {
	if m.buf == nil {
		return ""
	}
	return filepath.Base(m.buf.Path)
}

func TestCtrlPgDnPgUpWrap(t *testing.T) {
	m, _ := threeTabs(t)
	m = press(t, m, "ctrl+pgdown")
	if activeName(m) != "a" {
		t.Fatalf("pgdown from last: %s", activeName(m))
	}
	m = press(t, m, "ctrl+pgup")
	if activeName(m) != "c" {
		t.Fatalf("pgup from first: %s", activeName(m))
	}
	m = press(t, m, "ctrl+pgup")
	if activeName(m) != "b" {
		t.Fatalf("pgup: %s", activeName(m))
	}
}

func TestCtrlTabSwitches(t *testing.T) {
	m, _ := threeTabs(t)
	m = press(t, m, "ctrl+tab")
	if activeName(m) != "a" {
		t.Fatalf("ctrl+tab: %s", activeName(m))
	}
	m = press(t, m, "ctrl+shift+tab")
	if activeName(m) != "c" {
		t.Fatalf("ctrl+shift+tab: %s", activeName(m))
	}
}

func TestCtrlWClosesCleanTabActivatesLeft(t *testing.T) {
	m, _ := threeTabs(t)
	m = press(t, m, "ctrl+pgup") // b
	m = press(t, m, "ctrl+k", "w")
	if got := strings.Join(tabNames(m), ","); got != "a,c" || activeName(m) != "a" {
		t.Fatalf("tabs=%s active=%s", got, activeName(m))
	}
	m = press(t, m, "ctrl+k", "w") // closing the first: the new first becomes active
	if activeName(m) != "c" || len(m.tabs) != 1 {
		t.Fatalf("tabs=%v active=%s", tabNames(m), activeName(m))
	}
}

func TestCloseLastTabShowsEmptyEditor(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a": "1"})
	m = openFile(t, m, dir, "a")
	m = press(t, m, "ctrl+k", "w")
	if len(m.tabs) != 0 || m.buf != nil {
		t.Fatalf("tabs=%v", tabNames(m))
	}
	if !strings.Contains(viewText(m), "Open a file from the tree") {
		t.Fatalf("view:\n%s", viewText(m))
	}
}

func TestCtrlWDirtyArmsPrompt(t *testing.T) {
	m, _ := threeTabs(t)
	m = update(t, m, runes("x"))
	m = press(t, m, "ctrl+k", "w")
	want := "unsaved changes: Ctrl+S save and close · Ctrl+W discard · Esc cancel" // spec copy, shortened to fit 80 columns
	if m.status != want || len(m.tabs) != 3 || !m.closeArmed {
		t.Fatalf("status=%q tabs=%v", m.status, tabNames(m))
	}
}

func TestCtrlWTwiceDiscards(t *testing.T) {
	m, dir := threeTabs(t)
	m = update(t, m, runes("x"))
	m = press(t, m, "ctrl+k", "w", "ctrl+w")
	if len(m.tabs) != 2 || activeName(m) != "b" {
		t.Fatalf("tabs=%v active=%s", tabNames(m), activeName(m))
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "c")); string(got) != "3" {
		t.Fatalf("disk = %q", got)
	}
}

func TestCtrlSInPromptSavesAndCloses(t *testing.T) {
	m, dir := threeTabs(t)
	m = update(t, m, runes("x"))
	m = press(t, m, "ctrl+k", "w", "ctrl+s")
	if len(m.tabs) != 2 || m.closeArmed {
		t.Fatalf("tabs=%v armed=%v", tabNames(m), m.closeArmed)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "c")); string(got) != "x3" {
		t.Fatalf("disk = %q", got)
	}
}

func TestCtrlSInPromptKeepsTabWhenSaveFails(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"s/a": "1"})
	m = openFile(t, m, dir, "s/a")
	m = update(t, m, runes("x"))
	if err := os.RemoveAll(filepath.Join(dir, "s")); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "ctrl+k", "w", "ctrl+s")
	if len(m.tabs) != 1 || !strings.HasPrefix(m.status, "save failed") {
		t.Fatalf("tabs=%v status=%q", tabNames(m), m.status)
	}
	if m.buf.Text() != "x1" {
		t.Fatalf("text = %q", m.buf.Text())
	}
}

func TestEscCancelsClosePrompt(t *testing.T) {
	m, _ := threeTabs(t)
	m = update(t, m, runes("x"))
	m = press(t, m, "ctrl+k", "w", "esc")
	if len(m.tabs) != 3 || m.closeArmed || m.status == closePrompt {
		t.Fatalf("tabs=%v armed=%v status=%q", tabNames(m), m.closeArmed, m.status)
	}
	m = press(t, m, "ctrl+k", "w")
	if !m.closeArmed || len(m.tabs) != 3 {
		t.Fatal("ctrl+w after esc should arm again, not close")
	}
}

func TestOtherKeyCancelsClosePrompt(t *testing.T) {
	m, _ := threeTabs(t)
	m = update(t, m, runes("x"))
	m = press(t, m, "ctrl+k", "w")
	m = update(t, m, runes("q"))
	if len(m.tabs) != 3 || m.closeArmed || m.buf.Text() != "xq3" {
		t.Fatalf("tabs=%v armed=%v text=%q", tabNames(m), m.closeArmed, m.buf.Text())
	}
}

func TestQuitCountsDirtyTabs(t *testing.T) {
	m, _ := threeTabs(t)
	m = update(t, m, runes("x"))
	m = press(t, m, "ctrl+pgup")
	m = update(t, m, runes("y"))
	m = press(t, m, "ctrl+pgup") // a: clean, but others are dirty
	next, cmd := m.Update(key("ctrl+q"))
	m = next.(Model)
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("quit on first press")
		}
	}
	if m.status != "2 unsaved files: Ctrl+Q again to quit, Ctrl+S to save" {
		t.Fatalf("status = %q", m.status)
	}
	_, cmd = m.Update(key("ctrl+q"))
	if cmd == nil {
		t.Fatal("no quit on second press")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Fatal("second press should quit")
	}
}

func TestTabKeysWorkFromTree(t *testing.T) {
	m, _ := threeTabs(t)
	m = press(t, m, "ctrl+k", "b")
	if m.focus != focusTree {
		t.Fatal("setup: focus")
	}
	m = press(t, m, "ctrl+pgdown")
	if activeName(m) != "a" {
		t.Fatalf("pgdown from tree: %s", activeName(m))
	}
	m = press(t, m, "ctrl+k", "w")
	if len(m.tabs) != 2 {
		t.Fatalf("ctrl+w from tree: %v", tabNames(m))
	}
}

func TestSwitchingTabSelectsTreeNode(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"x/a.go": "1", "y/b.go": "2"})
	m = openFile(t, m, dir, "x/a.go")
	m = openFile(t, m, dir, "y/b.go")
	m = press(t, m, "ctrl+pgup")
	if got := m.tree.Visible()[m.treeSel].Path; got != filepath.Join(dir, "x", "a.go") {
		t.Fatalf("tree selection = %s", got)
	}
	m = press(t, m, "ctrl+pgdown")
	if got := m.tree.Visible()[m.treeSel].Path; got != filepath.Join(dir, "y", "b.go") {
		t.Fatalf("tree selection = %s", got)
	}
}

func TestSwitchClearsStatus(t *testing.T) {
	m, _ := threeTabs(t)
	m = update(t, m, runes("x"))
	m = press(t, m, "ctrl+s")
	if !strings.HasPrefix(m.status, "saved") {
		t.Fatalf("setup: status = %q", m.status)
	}
	m = press(t, m, "ctrl+pgdown")
	if m.status != "" {
		t.Fatalf("status after switch = %q", m.status)
	}
}

func TestSwitchCancelsPendingPaste(t *testing.T) {
	m, _ := threeTabs(t)
	clip := &fakeClipboard{err: errors.New("no clipboard utilities available")}
	m.clip = clip
	m = press(t, m, "ctrl+v")
	if !m.awaitingPaste {
		t.Fatal("setup: no terminal clipboard request")
	}
	m = press(t, m, "ctrl+pgdown")
	m = update(t, m, tea.ClipboardMsg{Content: "zz", Selection: 'c'})
	for _, tb := range m.tabs {
		if strings.Contains(tb.buf.Text(), "zz") {
			t.Fatalf("clipboard pasted into %s after a tab switch", tb.buf.Path)
		}
	}
}
