package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

const findSrc = "foo bar\nFoo baz\nqux foo\n"

func typeStr(m Model, s string) Model {
	for _, r := range s {
		next, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = next.(Model)
	}
	return m
}

func TestFindIncrementalNavigateAndWrap(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": findSrc})
	m = openFile(t, m, dir, "a.txt")
	m = press(t, m, "ctrl+k", "f")
	if m.find == nil {
		t.Fatalf("expected find bar open")
	}
	m = typeStr(m, "foo")
	if len(m.find.matches) != 3 || m.find.cur != 0 {
		t.Fatalf("matches=%d cur=%d, want 3 / 0", len(m.find.matches), m.find.cur)
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 0}) {
		t.Fatalf("cur = %v, want {0 0}", m.cur)
	}
	if v := viewText(m); !strings.Contains(v, "Find (1/3)") {
		t.Fatalf("view missing Find (1/3):\n%s", v)
	}

	// Next match -> line 1 ("Foo").
	m = press(t, m, "enter")
	if m.find.cur != 1 || m.cur != (buffer.Pos{Line: 1, Col: 0}) {
		t.Fatalf("after enter: cur=%d pos=%v", m.find.cur, m.cur)
	}
	// Next -> line 2, col 4.
	m = press(t, m, "down")
	if m.find.cur != 2 || m.cur != (buffer.Pos{Line: 2, Col: 4}) {
		t.Fatalf("after down: cur=%d pos=%v", m.find.cur, m.cur)
	}
	// Wrap around to 0.
	m = press(t, m, "enter")
	if m.find.cur != 0 || m.cur != (buffer.Pos{Line: 0, Col: 0}) {
		t.Fatalf("after wrap: cur=%d pos=%v", m.find.cur, m.cur)
	}
	// Previous wraps to 2.
	m = press(t, m, "up")
	if m.find.cur != 2 || m.cur != (buffer.Pos{Line: 2, Col: 4}) {
		t.Fatalf("after up wrap: cur=%d pos=%v", m.find.cur, m.cur)
	}
	// Esc closes bar and keeps cursor on match.
	m = press(t, m, "esc")
	if m.find != nil || m.cur != (buffer.Pos{Line: 2, Col: 4}) {
		t.Fatalf("after esc: find=%v pos=%v", m.find, m.cur)
	}
}

func TestFindCaseSensitiveToggle(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": findSrc})
	m = openFile(t, m, dir, "a.txt")
	m = press(t, m, "ctrl+k", "f")
	m = typeStr(m, "foo")
	if len(m.find.matches) != 3 {
		t.Fatalf("case-insensitive matches = %d, want 3", len(m.find.matches))
	}
	m = press(t, m, "alt+c")
	if !m.find.caseSensitive || len(m.find.matches) != 2 {
		t.Fatalf("case-sensitive=%v matches=%d, want true / 2", m.find.caseSensitive, len(m.find.matches))
	}
	if v := viewText(m); !strings.Contains(v, "[✓] Alt+C Case") {
		t.Fatalf("view missing active Case indicator:\n%s", v)
	}
}

func TestFindPrefillsFromSelection(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": findSrc})
	m = openFile(t, m, dir, "a.txt")
	m.anchor = buffer.Pos{Line: 0, Col: 4}
	m.cur = buffer.Pos{Line: 0, Col: 7}
	m.selecting = true
	m = press(t, m, "ctrl+k", "f")
	if string(m.find.query) != "bar" || !m.find.qAllSel || len(m.find.matches) != 1 {
		t.Fatalf("query=%q allSel=%v matches=%d", string(m.find.query), m.find.qAllSel, len(m.find.matches))
	}
}

func TestFindReplaceSingleAndAllWithUndo(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": findSrc})
	m = openFile(t, m, dir, "a.txt")
	m = press(t, m, "ctrl+k", "f")
	m = typeStr(m, "foo")
	// Tab opens and focuses the Replace input.
	m = press(t, m, "tab")
	if !m.find.showReplace || !m.find.focusReplace {
		t.Fatalf("showReplace=%v focusReplace=%v", m.find.showReplace, m.find.focusReplace)
	}
	m = typeStr(m, "X")
	// Enter replaces current match (line 0 "foo" -> "X").
	m = press(t, m, "enter")
	if got := m.buf.Text(); got != "X bar\nFoo baz\nqux foo\n" {
		t.Fatalf("after single replace: %q", got)
	}
	if len(m.find.matches) != 2 {
		t.Fatalf("remaining matches = %d, want 2", len(m.find.matches))
	}
	// Ctrl+R replaces all remaining occurrences atomically.
	m = press(t, m, "ctrl+r")
	if got := m.buf.Text(); got != "X bar\nX baz\nqux X\n" {
		t.Fatalf("after replace all: %q", got)
	}
	if !strings.Contains(m.status, "replaced 2 occurrences") {
		t.Fatalf("status = %q", m.status)
	}
	// Close find and undo replace-all in one Ctrl+Z.
	m = press(t, m, "esc")
	m = press(t, m, "ctrl+z")
	if got := m.buf.Text(); got != "X bar\nFoo baz\nqux foo\n" {
		t.Fatalf("after undo replace all: %q", got)
	}
}

func TestFindPasteInsertsIntoQuery(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": findSrc})
	m = openFile(t, m, dir, "a.txt")
	m = press(t, m, "ctrl+k", "f")
	next, _ := m.Update(tea.PasteMsg{Content: "baz\n"})
	m = next.(Model)
	if string(m.find.query) != "baz" || len(m.find.matches) != 1 || m.buf.Text() != findSrc {
		t.Fatalf("query=%q matches=%d buf=%q", string(m.find.query), len(m.find.matches), m.buf.Text())
	}
}

func TestFindNarrowTerminalNoOverflow(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": findSrc})
	m = openFile(t, m, dir, "a.txt")
	m = press(t, m, "ctrl+k")
	m = press(t, m, "h")
	m = typeStr(m, "foo")
	for _, w := range []int{10, 20, 40, 80} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 10})
		m = next.(Model)
		out := m.render()
		wantW := m.treeWidth() + 1 + m.editorWidth()
		for _, line := range strings.Split(out, "\n") {
			if ansi.StringWidth(line) > wantW {
				t.Fatalf("width=%d: line overflowed (%d > %d cells): %q", w, ansi.StringWidth(line), wantW, line)
			}
		}
	}
}
