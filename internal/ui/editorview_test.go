package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestCursorVisualColumnWithTabs(t *testing.T) {
	if got := visualCol([]rune("\tab"), 2); got != 5 {
		t.Fatalf("visualCol = %d, want 5", got)
	}
}

func TestVisualColumnWideRunes(t *testing.T) {
	if got := visualCol([]rune("世x"), 1); got != 2 {
		t.Fatalf("visualCol = %d, want 2", got)
	}
}

func TestHorizontalScrollFollowsCursor(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 20; i++ {
		sb.WriteString("abcdefghi" + string(rune('A'+i)))
	}
	line := sb.String() // 200 chars
	m, dir := newTestModel(t, map[string]string{"long.txt": line})
	m = openFile(t, m, dir, "long.txt")
	m = update(t, m, key("end"))
	if v := viewText(m); !strings.Contains(v, line[190:]) {
		t.Fatalf("view lacks line end %q:\n%s", line[190:], v)
	}
	m = update(t, m, key("home"))
	if v := viewText(m); !strings.Contains(v, line[:10]) {
		t.Fatal("view lacks line start after Home")
	}
}

func TestVerticalScrollFollowsCursor(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 100; i++ {
		sb.WriteString("line\n")
	}
	sb.WriteString("LAST")
	m, dir := newTestModel(t, map[string]string{"a.txt": sb.String()})
	m = openFile(t, m, dir, "a.txt")
	for i := 0; i < 10; i++ {
		m = update(t, m, key("pgdown"))
	}
	if !strings.Contains(viewText(m), "LAST") {
		t.Fatal("last line not visible after paging down")
	}
}

func TestViewLinesExactWidthWithColor(t *testing.T) {
	src := "package main\n\n// ő😀 世界\nfunc main() {\n\tx := \"tab\there\"\n}\n" + strings.Repeat("y", 300)
	m, dir := newTestModel(t, map[string]string{"sub/": "", "main.go": src})
	m = openFile(t, m, dir, "main.go")
	for _, k := range []string{"down", "down", "end", "ctrl+k", "b"} {
		for i, line := range strings.Split(m.View().Content, "\n") { // with color codes
			if w := lipgloss.Width(line); w != 80 {
				t.Fatalf("after %v: line %d is %d cells wide: %q", k, i, w, line)
			}
		}
		m = update(t, m, key(k))
	}
}

func TestControlCharactersNotSentToTerminal(t *testing.T) {
	bom := string(rune(0xFEFF))
	m, dir := newTestModel(t, map[string]string{"a.log": bom + "ok\x1b[2Jboom\rX\x0c"})
	m = openFile(t, m, dir, "a.log")
	// The view always carries color codes now, so check that each control
	// character became the placeholder instead of looking for raw ESC bytes.
	if v := viewText(m); !strings.Contains(v, "·ok·[2Jboom·X·") {
		t.Fatalf("control characters not replaced by placeholders: %q", v)
	}
	if v := m.View().Content; strings.ContainsAny(v, string([]rune{0x0d, 0x0c, 0xFEFF})) || strings.Contains(v, "\x1b[2J") {
		t.Fatalf("raw control characters in view: %q", v)
	}
	for i, line := range strings.Split(m.View().Content, "\n") {
		if w := lipgloss.Width(line); w != 80 {
			t.Fatalf("line %d is %d cells wide", i, w)
		}
	}
}
