package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

func TestProjectPickerSwitchAndDirtyGuard(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	fileA := filepath.Join(dirA, "a.go")
	fileB := filepath.Join(dirB, "b.go")
	if err := os.WriteFile(fileA, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, []byte("package b\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := NewModel(dirA)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.width, m.height = 100, 24

	// Clean switch via project picker preselects dirB when dirA is first.
	m.openProjectPickerWith([]string{dirA, dirB})
	if m.projectPick == nil || m.projectPick.sel != 1 {
		t.Fatalf("expected sel=1 for non-current project, got %+v", m.projectPick)
	}
	if !strings.Contains(ansi.Strip(m.render()), "Switch Project") {
		t.Fatalf("expected Switch Project modal in view")
	}

	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if !lsp.SamePath(m.root, dirB) {
		t.Fatalf("root = %q, want %q", m.root, dirB)
	}

	// Open fileB, dirty it, then try switching back to dirA -> must show unsaved modal.
	if err := m.OpenFile(fileB); err != nil {
		t.Fatal(err)
	}
	m.focus = focusEditor
	next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = next.(Model)
	if m.dirtyCount() != 1 {
		t.Fatalf("expected 1 dirty tab")
	}

	m.openProjectPickerWith([]string{dirB, dirA})
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.projectPick == nil || m.projectPick.confirmPath == "" {
		t.Fatalf("expected unsaved confirmation prompt before switching")
	}
	if !strings.Contains(ansi.Strip(m.render()), "Unsaved Changes") {
		t.Fatalf("expected Unsaved Changes popup in view")
	}

	// Confirm with 'y' -> switches to dirA and clears tabs.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = next.(Model)
	if !lsp.SamePath(m.root, dirA) || len(m.tabs) != 0 {
		t.Fatalf("expected switch to dirA with 0 tabs, got root=%q tabs=%d", m.root, len(m.tabs))
	}
}
