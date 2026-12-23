package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func TestMultiCursorCtrlDAndSameLineEditsAndUndo(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "foo + foo\nbar + foo\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 24})
	m.lsp.state["gopls"] = "ready"
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 0, Col: 1}

	// First Ctrl+D selects "foo", second and third add next two occurrences (including same-line!).
	m = press(t, m, "ctrl+d", "ctrl+d", "ctrl+d")
	if !m.hasMultiCursor() || len(m.tab.extraCursors) != 2 {
		t.Fatalf("expected 3 cursors (2 extra), got %d extra", len(m.tab.extraCursors))
	}
	if !strings.Contains(viewText(m), "(3 cursors)") {
		t.Fatalf("expected '(3 cursors)' in status bar:\n%s", viewText(m))
	}

	// Typing "baz" replaces all 3 occurrences simultaneously (including two on line 0!).
	m = typeText(t, m, "baz")
	if got := m.buf.Text(); got != "baz + baz\nbar + baz\n" {
		t.Fatalf("after multicursor replace = %q, want %q", got, "baz + baz\nbar + baz\n")
	}

	// Single Ctrl+Z reverts the last atomic multicursor edit cleanly.
	m = press(t, m, "ctrl+z")
	if m.hasMultiCursor() {
		t.Fatal("expected undo to collapse to single cursor")
	}
}

func TestMultiCursorVerticalAltClickCopyPasteAndEsc(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.txt": "alpha\nbeta\ngamma\n",
	})
	m = openFile(t, m, dir, "a.txt")
	m.clip = &fakeClipboard{}
	m.cur = buffer.Pos{Line: 0, Col: 0}

	// Add 2 cursors below with Ctrl+Alt+Down.
	m = press(t, m, "ctrl+alt+down", "ctrl+alt+down")
	if len(m.tab.extraCursors) != 2 {
		t.Fatalf("expected 3 cursors, got %d", 1+len(m.tab.extraCursors))
	}

	// Type "- " at start of all 3 lines.
	m = typeText(t, m, "- ")
	if got := m.buf.Text(); got != "- alpha\n- beta\n- gamma\n" {
		t.Fatalf("after vertical multicursor type = %q", got)
	}

	// Select each word with Shift+End, copy (joins with \n), move right, type " = ", paste N-to-N!
	m = press(t, m, "shift+end", "ctrl+c")
	if m.localClip != "alpha\nbeta\ngamma" {
		t.Fatalf("multi copy = %q, want %q", m.localClip, "alpha\nbeta\ngamma")
	}
	m = press(t, m, "right")
	m = typeText(t, m, "=")
	m = press(t, m, "ctrl+v")
	if got := m.buf.Text(); got != "- alpha=alpha\n- beta=beta\n- gamma=gamma\n" {
		t.Fatalf("after N-to-N multi paste = %q", got)
	}

	// Esc collapses back to 1 cursor.
	m = press(t, m, "esc")
	if m.hasMultiCursor() {
		t.Fatal("expected Esc to clear extra cursors")
	}

	// Alt+Click adds a second cursor on line 1.
	posY := m.workspaceBarHeight() + 1 + 1 // tabbar (1) + line 1
	posX := m.treeWidth() + 1 + m.gutterWidth() + 2
	m = update(t, m, tea.MouseClickMsg{X: posX, Y: posY, Button: tea.MouseLeft, Mod: tea.ModAlt})
	if !m.hasMultiCursor() {
		t.Fatal("expected Alt+Click to add a secondary cursor")
	}
}
