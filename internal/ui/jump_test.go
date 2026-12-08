package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func findJumpLabel(t *testing.T, m Model, line, col int) (string, string) {
	t.Helper()
	if m.jump == nil {
		t.Fatal("jump mode not active")
	}
	for _, tgt := range m.jump.targets {
		if tgt.line == line && tgt.col == col {
			return string(tgt.label[0]), string(tgt.label[1])
		}
	}
	t.Fatalf("no jump target at (%d, %d); targets=%+v", line, col, m.jump.targets)
	return "", ""
}

func TestJumpModeJumpAndHistory(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "alpha beta gamma\ndelta epsilon zeta\n",
	})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 0, Col: 0}

	m = press(t, m, "ctrl+k", "j")
	if m.jump == nil || len(m.jump.targets) != 6 {
		t.Fatalf("expected 6 jump targets, got %+v", m.jump)
	}
	if m.status != "" {
		t.Fatalf("expected empty status during jump mode, got %q", m.status)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Jump Mode — Which-Key") || !strings.Contains(view, "Jump to word") || !strings.Contains(view, "Select through word") {
		t.Fatalf("expected Jump Mode Which-Key panel in view, got:\n%s", view)
	}
	// Closest word ("alpha" at 0,0) gets the very first home-row label "aa".
	if m.jump.targets[0].line != 0 || m.jump.targets[0].col != 0 || m.jump.targets[0].label != [2]byte{'a', 'a'} {
		t.Fatalf("nearest target = %+v", m.jump.targets[0])
	}

	// Jump to "epsilon" (line 1, col 6) with <c1><c2>j.
	c1, c2 := findJumpLabel(t, m, 1, 6)
	m = press(t, m, c1, c2)
	if m.jump == nil || m.jump.matched == nil {
		t.Fatal("expected target locked after 2nd letter")
	}
	if m.status != "" {
		t.Fatalf("expected empty status when target locked, got %q", m.status)
	}
	lockedView := ansi.Strip(m.View().Content)
	if !strings.Contains(lockedView, "j / Enter") || !strings.Contains(lockedView, "Select through word") {
		t.Fatalf("expected locked Jump Mode Which-Key options in view, got:\n%s", lockedView)
	}
	m = press(t, m, "j")
	if m.jump != nil {
		t.Fatal("jump mode should exit after j")
	}
	if m.cur != (buffer.Pos{Line: 1, Col: 6}) {
		t.Fatalf("cur = %+v, want {1 6}", m.cur)
	}
	if m.selecting {
		t.Fatal("jump should not leave selection active")
	}

	// Alt+Left jumps back to (0,0) via navigation history.
	m = press(t, m, "alt+left")
	if m.cur != (buffer.Pos{Line: 0, Col: 0}) {
		t.Fatalf("alt+left cur = %+v, want {0 0}", m.cur)
	}
}

func TestJumpModeSelectInclusiveForwardAndBackward(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "alpha beta gamma\ndelta epsilon zeta\n",
	})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 0, Col: 6} // start of "beta"

	// Forward select to "gamma" (line 0, col 11..16) -> selects "beta gamma" inclusively!
	m = press(t, m, "ctrl+k", "j")
	c1, c2 := findJumpLabel(t, m, 0, 11)
	m = press(t, m, c1, c2, "s")
	if m.jump != nil {
		t.Fatal("jump mode should exit after s")
	}
	if got, want := m.selectedText(), "beta gamma"; got != want {
		t.Fatalf("forward select = %q, want %q", got, want)
	}

	// Backward select from end of "gamma" (0,16) back to "alpha" (0,0) -> selects "alpha beta gamma".
	m = press(t, m, "ctrl+k", "j")
	c1, c2 = findJumpLabel(t, m, 0, 0)
	m = press(t, m, c1, c2, "s")
	if got, want := m.selectedText(), "alpha beta gamma"; got != want {
		t.Fatalf("backward select = %q, want %q", got, want)
	}
}

func TestJumpModeBackspaceStepBackEscAndWideRuneWidths(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "foo 世界 bar baz\n",
	})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 0, Col: 0}

	m = press(t, m, "ctrl+k", "j")
	// Verify every rendered row keeps exact terminal width (no wide-rune shift).
	for i, row := range strings.Split(m.View().Content, "\n") {
		if w := ansi.StringWidth(row); w != m.width {
			t.Fatalf("row %d width = %d, want %d", i, w, m.width)
		}
	}

	c1, c2 := findJumpLabel(t, m, 0, 7) // "bar"
	m = press(t, m, c1, c2)
	if m.jump.matched == nil {
		t.Fatal("expected matched target")
	}
	// Backspace unlocks target back to 1st char filter.
	m = press(t, m, "backspace")
	if m.jump == nil || m.jump.matched != nil || m.jump.first != c1[0] {
		t.Fatalf("after 1st backspace: %+v", m.jump)
	}
	// Second backspace clears 1st char filter.
	m = press(t, m, "backspace")
	if m.jump == nil || m.jump.first != 0 {
		t.Fatalf("after 2nd backspace: %+v", m.jump)
	}
	// Esc cancels without moving cursor.
	m = press(t, m, "esc")
	if m.jump != nil || m.cur != (buffer.Pos{Line: 0, Col: 0}) {
		t.Fatalf("after esc: jump=%v cur=%+v", m.jump, m.cur)
	}
}
