package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestWhichKeyPopupShowsGroupsAndEscCancels(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "package a\n"})
	m = openFile(t, m, dir, "a.go")

	// Pressing Ctrl+K opens the live Which-Key panel.
	m = press(t, m, "ctrl+k")
	if !m.chordArmed {
		t.Fatalf("expected chordArmed=true")
	}
	v := viewText(m)
	for _, want := range []string{"Which-Key", "Files & Search", "Code / LSP", "Quick Open", "Go to Definition", "Rename Symbol"} {
		if !strings.Contains(v, want) {
			t.Fatalf("Which-Key view missing %q:\n%s", want, v)
		}
	}

	// Esc cancels the leader popup.
	m = press(t, m, "esc")
	if m.chordArmed {
		t.Fatalf("expected chordArmed=false after Esc")
	}
}

func TestWhichKeyWorksFromTree(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.txt": "hi\n"})
	if m.focus != focusTree {
		t.Fatalf("expected initial focus on tree")
	}
	// Ctrl+K p opens Quick Open even from the file tree.
	m = press(t, m, "ctrl+k")
	if !m.chordArmed {
		t.Fatalf("expected Ctrl+K to arm from tree")
	}
	m = press(t, m, "p")
	if m.quick == nil {
		t.Fatalf("expected Ctrl+K p to open Quick Open from tree")
	}
}

func TestWhichKeyHelpModal(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.txt": "hi\n"})
	m = press(t, m, "ctrl+k")
	next, _ := m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = next.(Model)
	if !m.helpOpen || m.helpTop != 0 {
		t.Fatalf("expected Ctrl+K ? to open help modal at top=0, got open=%v top=%d", m.helpOpen, m.helpTop)
	}
	v := viewText(m)
	if !strings.Contains(v, "Keyboard Shortcuts") || !strings.Contains(v, "Direct Shortcuts") {
		t.Fatalf("help modal missing expected content:\n%s", v)
	}

	// Scrolling stays focused in the help modal and advances helpTop.
	m = press(t, m, "down")
	m = press(t, m, "down")
	if !m.helpOpen || m.helpTop != 2 {
		t.Fatalf("expected Down to scroll help modal to top=2, got open=%v top=%d", m.helpOpen, m.helpTop)
	}
	m = press(t, m, "end")
	if !m.helpOpen || !strings.Contains(viewText(m), "Ctrl+K ?") {
		t.Fatalf("expected End to scroll to bottom of help modal:\n%s", viewText(m))
	}

	// Esc closes the help modal and resets scroll.
	m = press(t, m, "esc")
	if m.helpOpen || m.helpTop != 0 {
		t.Fatalf("expected Esc to close help modal and reset top, got open=%v top=%d", m.helpOpen, m.helpTop)
	}

	// Re-open and close with 'q'.
	m = press(t, m, "ctrl+k")
	next, _ = m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	m = next.(Model)
	if m.helpOpen {
		t.Fatalf("expected q to close help modal")
	}
}

func TestWhichKeyNarrowTerminalNoOverflow(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "package a\n"})
	m = openFile(t, m, dir, "a.go")
	m = press(t, m, "ctrl+k")
	for _, w := range []int{12, 20, 40, 80} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 14})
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
