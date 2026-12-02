package ui

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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
