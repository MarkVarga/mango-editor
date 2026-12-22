package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func TestFindAndProjectSearchLabelsAndGlobSuggestions(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"alpha.go":       "package a\nvar target = 1\n",
		"beta_helper.go": "package a\nvar target = 2\n",
		"notes.txt":      "target line\n",
	})
	m = openFile(t, m, dir, "alpha.go")

	// In-file Find & Replace: explicit Replace label + self-explanatory toggle strip.
	m = press(t, m, "ctrl+k", "h")
	m = press(t, m, "alt+c", "alt+w", "alt+r")
	v := viewText(m)
	if !strings.Contains(v, "Replace ") {
		t.Fatalf("expected 'Replace ' label in find bar:\n%s", v)
	}
	if !strings.Contains(v, "[✓] Alt+C Case") || !strings.Contains(v, "[✓] Alt+W Word") || !strings.Contains(v, "[✓] Alt+R Regex") {
		t.Fatalf("expected checked Alt+C/W/R toggle strip in find bar:\n%s", v)
	}
	m = press(t, m, "esc")

	// Project Search: Replace label, explicit toggle strip, and Files glob suggestions.
	m = press(t, m, "ctrl+k", "/")
	m = typeText(t, m, "target")
	m = press(t, m, "ctrl+h")
	v = viewText(m)
	if !strings.Contains(v, "Replace ") {
		t.Fatalf("expected 'Replace ' label in project search:\n%s", v)
	}
	if !strings.Contains(v, "Alt+C Case") || !strings.Contains(v, "Alt+W Word") || !strings.Contains(v, "Alt+R Regex") {
		t.Fatalf("expected explicit Alt+C/W/R toggle strip in project search:\n%s", v)
	}

	// Switch to Files field (from Replace: Tab wraps to Find, Tab -> Files).
	m = press(t, m, "tab", "tab")
	if m.search.focusField != 1 {
		t.Fatalf("expected Files field focused, got %d", m.search.focusField)
	}
	m = typeText(t, m, "beta")
	if len(m.search.globSugg) == 0 || m.search.globSugg[0] != "beta_helper.go" {
		t.Fatalf("expected 'beta_helper.go' glob suggestion, got %v", m.search.globSugg)
	}
	if !strings.Contains(viewText(m), "beta_helper.go") {
		t.Fatalf("expected suggestion bar in project search view:\n%s", viewText(m))
	}
	// Right arrow at end of Files input accepts the suggestion.
	m = press(t, m, "right")
	if got := string(m.search.glob); got != "beta_helper.go" {
		t.Fatalf("glob after accepting suggestion = %q, want %q", got, "beta_helper.go")
	}
}

func TestMultiCursorUndoCtrlU(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.txt": "foo 1\nfoo 2\nfoo 3\n",
	})
	m = openFile(t, m, dir, "a.txt")
	m.cur = buffer.Pos{Line: 0, Col: 0}

	// Ctrl+D x3 -> 3 cursors selecting all 3 "foo".
	m = press(t, m, "ctrl+d", "ctrl+d", "ctrl+d")
	if got := len(m.allCursors()); got != 3 {
		t.Fatalf("after 3x Ctrl+D: cursors = %d, want 3", got)
	}

	// Ctrl+U deselects the 3rd occurrence -> 2 cursors left!
	m = press(t, m, "ctrl+u")
	if got := len(m.allCursors()); got != 2 {
		t.Fatalf("after 1st Ctrl+U: cursors = %d, want 2", got)
	}

	// Second Ctrl+U -> back to 1 cursor with selection on line 0.
	m = press(t, m, "ctrl+u")
	if got := len(m.allCursors()); got != 1 || !m.selecting {
		t.Fatalf("after 2nd Ctrl+U: cursors = %d, selecting = %v, want 1 & true", got, m.selecting)
	}

	// Third Ctrl+U -> restores original unselected cursor at (0,0).
	m = press(t, m, "ctrl+u")
	if m.selecting || m.cur != (buffer.Pos{Line: 0, Col: 0}) {
		t.Fatalf("after 3rd Ctrl+U: cur=%+v selecting=%v", m.cur, m.selecting)
	}

	// Ctrl+Alt+Down twice (3 cursors) -> Ctrl+U removes only the 3rd cursor.
	m = press(t, m, "ctrl+alt+down", "ctrl+alt+down")
	if got := len(m.allCursors()); got != 3 {
		t.Fatalf("after 2x Ctrl+Alt+Down: cursors = %d, want 3", got)
	}
	m = press(t, m, "ctrl+u")
	if got := len(m.allCursors()); got != 2 {
		t.Fatalf("after Ctrl+U on vertical cursors: cursors = %d, want 2", got)
	}
}

func TestMeowStepIndicatorHintsAndNumericJump(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.txt": "one two three four five\nline2\nline3\nline4\n",
	})
	m = openFile(t, m, dir, "a.txt")
	m.toggleMeowMode()

	// Press 'e' -> selects "one" and displays step hints 1..4 on "two".."five".
	m = press(t, m, "e")
	if len(m.meowHints) < 4 {
		t.Fatalf("expected at least 4 Meow step hints after 'e', got %+v", m.meowHints)
	}
	v := ansi.Strip(m.View().Content)
	if !strings.Contains(v, "two1") || !strings.Contains(v, "three2") || !strings.Contains(v, "four3") {
		t.Fatalf("expected inline numeric step indicators 1/2/3 on words:\n%s", v)
	}

	// Press '3' -> jumps/extends selection straight through "four"!
	m = press(t, m, "3")
	s, e, ok := m.selection()
	if !ok {
		t.Fatal("expected active selection after e + 3")
	}
	got := string(m.buf.Line(0)[s.Col:e.Col])
	if got != "one two three four" {
		t.Fatalf("after e + 3: selected %q, want %q", got, "one two three four")
	}

	// Line mode: 'g' cancels, 'x' selects line 0 with line step hints 1/2/3, '2' extends across 2 more lines.
	m = press(t, m, "g", "x")
	if len(m.meowHints) < 3 {
		t.Fatalf("expected line step hints after x, got %+v", m.meowHints)
	}
	m = press(t, m, "2")
	s, e, ok = m.selection()
	if !ok || s.Line != 0 || e.Line != 3 {
		t.Fatalf("after x + 2: sel = (%+v, %+v, %v), want lines 0..3", s, e, ok)
	}
}

func TestCompactLSPStatusPillAndClickablePopover(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n"})
	m = openFile(t, m, dir, "main.go")
	m.width = 80
	m.height = 20
	m.lsp.state["gopls"] = "ready"
	m.toggleMeowMode()

	// Compact pill ("● gopls") leaves room for both NORMAL badge and Meow status text on an 80-col screen.
	statusLine := ansi.Strip(m.renderStatus())
	if !strings.Contains(statusLine, "NORMAL") || !strings.Contains(statusLine, "Meow: on") || !strings.Contains(statusLine, "● gopls") {
		t.Fatalf("status bar cramped or missing pill: %q", statusLine)
	}
	if w := ansi.StringWidth(statusLine); w != 80 {
		t.Fatalf("status line width = %d, want 80", w)
	}

	// Clicking on the LSP pill at the bottom-right toggles the floating Language Servers popover.
	sx, _, ok := m.lspStatusPillBounds()
	if !ok {
		t.Fatal("expected clickable LSP status pill bounds")
	}
	next, _ := m.Update(tea.MouseClickMsg{X: sx + 1, Y: m.height - 1, Button: tea.MouseLeft})
	m = next.(Model)
	if !m.lspPopOpen {
		t.Fatal("expected LSP status popover to open on pill click")
	}
	v := viewText(m)
	if !strings.Contains(v, "Language Servers") || !strings.Contains(v, "gopls") || !strings.Contains(v, "r restart") {
		t.Fatalf("expected Language Servers popover details:\n%s", v)
	}

	// Esc closes popover; Ctrl+K l ? toggles it via keyboard too.
	m = press(t, m, "esc")
	if m.lspPopOpen {
		t.Fatal("expected Esc to close LSP popover")
	}
	m = press(t, m, "ctrl+k", "l", "?")
	if !m.lspPopOpen {
		t.Fatal("expected Ctrl+K l ? to open LSP popover")
	}

	// Start failures ("failed: ...") show a warning indicator in the popover.
	m.lsp.state["gopls"] = "failed: gopls initialize: context deadline exceeded"
	if pv := viewText(m); !strings.Contains(pv, "⚠") || !strings.Contains(pv, "context deadline exceeded") {
		t.Fatalf("expected warning dot and failure reason in LSP popover:\n%s", pv)
	}
}
