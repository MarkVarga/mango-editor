package ui

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/arkaw"
)

func TestMouseWorkspaceBarAndEditorClickDragScroll(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "main.go")
	content := "package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n"
	if err := os.WriteFile(f, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.width, m.height = 100, 24
	m.arkaw = arkaw.NewWithInhibitor(arkaw.ModeOff, &stubArkawInhibitor{})
	defer func() { m.Close() }()

	// Verify View() enables MouseModeCellMotion when MouseEnabled is true.
	if v := m.View(); v.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("expected MouseModeCellMotion, got %v", v.MouseMode)
	}

	// Click "2 Git" on top workspace bar (row 0, x=12).
	next, _ := m.Update(tea.MouseClickMsg{X: 12, Y: 0, Button: tea.MouseLeft})
	m = next.(Model)
	if m.workspace != wsGit {
		t.Fatalf("expected wsGit after clicking 2 Git, got %v", m.workspace)
	}

	// Click "3 Agents" on top workspace bar (row 0, x=20).
	next, _ = m.Update(tea.MouseClickMsg{X: 20, Y: 0, Button: tea.MouseLeft})
	m = next.(Model)
	if m.workspace != wsAgents {
		t.Fatalf("expected wsAgents after clicking 3 Agents, got %v", m.workspace)
	}

	// Click "1 Editor" on top workspace bar (row 0, x=2).
	next, _ = m.Update(tea.MouseClickMsg{X: 2, Y: 0, Button: tea.MouseLeft})
	m = next.(Model)
	if m.workspace != wsEditor {
		t.Fatalf("expected wsEditor after clicking 1 Editor, got %v", m.workspace)
	}

	// Click file entry in the left file tree (bodyY=0 -> Y=1, x=2) to open main.go.
	next, _ = m.Update(tea.MouseClickMsg{X: 2, Y: 1, Button: tea.MouseLeft})
	m = next.(Model)
	if m.buf == nil || filepath.Base(m.buf.Path) != "main.go" {
		t.Fatalf("expected main.go open after clicking tree row 0")
	}

	// Click inside editor at line 2 ("func main() {"), col 5.
	// Y = 1 (wsBar) + 1 (tabBar) + 2 (line 2) = 4.
	// X = treeWidth + 1 (sep) + gutterWidth + 5.
	clickX := m.treeWidth() + 1 + m.gutterWidth() + 5
	next, _ = m.Update(tea.MouseClickMsg{X: clickX, Y: 4, Button: tea.MouseLeft})
	m = next.(Model)
	if m.cur.Line != 2 || m.cur.Col != 5 {
		t.Fatalf("cursor = %+v, want Line=2 Col=5", m.cur)
	}

	// Drag to col 9 ("main") -> selects text.
	next, _ = m.Update(tea.MouseMotionMsg{X: clickX + 4, Y: 4, Button: tea.MouseLeft})
	m = next.(Model)
	if !m.selecting || m.cur.Col != 9 || m.anchor.Col != 5 {
		t.Fatalf("expected selection 5..9, got selecting=%v anchor=%+v cur=%+v", m.selecting, m.anchor, m.cur)
	}
	next, _ = m.Update(tea.MouseReleaseMsg{X: clickX + 4, Y: 4, Button: tea.MouseLeft})
	m = next.(Model)
	if m.mouseDragging {
		t.Fatal("expected mouseDragging=false after release")
	}

	// Wheel down in editor scrolls m.top.
	next, _ = m.Update(tea.MouseWheelMsg{X: clickX, Y: 4, Button: tea.MouseWheelDown})
	m = next.(Model)
	if m.top != 3 {
		t.Fatalf("expected top=3 after wheel down, got %d", m.top)
	}
}
