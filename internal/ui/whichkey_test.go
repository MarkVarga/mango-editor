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
	if !m.helpOpen {
		t.Fatalf("expected Ctrl+K ? to open help modal")
	}
	v := viewText(m)
	if !strings.Contains(v, "Keyboard Shortcuts") || !strings.Contains(v, "Direct Shortcuts") || !strings.Contains(v, "Ctrl+K p") {
		t.Fatalf("help modal missing expected content:\n%s", v)
	}
	// Any key closes the help modal.
	m = press(t, m, "esc")
	if m.helpOpen {
		t.Fatalf("expected Esc to close help modal")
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
