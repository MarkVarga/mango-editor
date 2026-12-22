package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

func TestWordWrapRenderScrollAndClick(t *testing.T) {
	dir := t.TempDir()
	longLine := strings.Repeat("abcdefghij", 4) // 40 chars
	path := filepath.Join(dir, "wrap.txt")
	if err := os.WriteFile(path, []byte(longLine+"\nsecond\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.treeVisible = false
	m.width = 24
	m.height = 10
	if err := m.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	m.focus = focusEditor

	// Toggle word wrap via Alt+Z.
	next, _ := m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModAlt})
	m = next.(Model)
	if !m.cfg.WordWrap {
		t.Fatal("expected wordWrap enabled after Alt+Z")
	}

	tw := m.textWidth()
	if tw >= len(longLine) {
		t.Fatalf("expected textWidth (%d) < line length (%d)", tw, len(longLine))
	}

	rows := m.renderEditor(6)
	stripped := make([]string, len(rows))
	for i, r := range rows {
		stripped[i] = ansi.Strip(r)
	}
	// Row 0 has line number 1; Row 1 is a continuation row (blank gutter) with remaining chars of line 0.
	if !strings.Contains(stripped[0], "1") {
		t.Fatalf("row 0 missing line number 1: %q", stripped[0])
	}
	if strings.Contains(stripped[1][:m.gutterWidth()], "2") {
		t.Fatalf("row 1 should be a continuation of line 1, got gutter %q", stripped[1][:m.gutterWidth()])
	}
	// Line 2 ("second") should appear after the wrapped chunks of line 1.
	foundSecond := false
	for i := 2; i < len(stripped); i++ {
		if strings.Contains(stripped[i], "second") {
			foundSecond = true
			break
		}
	}
	if !foundSecond {
		t.Fatalf("expected 'second' on a later wrapped row, got:\n%s", strings.Join(stripped, "\n"))
	}

	// Clicking on row 1 (second wrapped chunk of line 0) at textX=2 should hit line 0, col = tw + 2.
	bodyY := 1 + 1 // global tab bar (row 0) + visual row 1
	pos, ok := m.editorPosAt(m.gutterWidth()+2, bodyY)
	if !ok {
		t.Fatal("editorPosAt returned false")
	}
	wantCol := tw + 2
	if pos.Line != 0 || pos.Col != wantCol {
		t.Fatalf("click on wrapped chunk 1: got %+v, want Line:0 Col:%d", pos, wantCol)
	}

	// Moving cursor to end of a tall file with wrapped lines keeps it scrolled into view.
	m.cur = buffer.Pos{Line: 1, Col: 3}
	m.scrollToCursor()
	if m.lft != 0 {
		t.Fatalf("expected m.lft=0 in wrap mode, got %d", m.lft)
	}
}

func TestInlayHintsRenderAndToggle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte("package main\nfunc main() {\n\tx := 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.treeVisible = false
	m.width = 80
	m.height = 12
	if err := m.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	m.focus = focusEditor

	// Inject inlay hints as if returned by LSP.
	m.tab.inlayVersion = m.buf.Version
	m.tab.inlayHints = map[int][]lsp.InlayHint{
		2: {{Line: 2, Character: 2, Label: ": int", Kind: lsp.InlayHintType}},
	}

	rows := m.renderEditor(6)
	line2 := ansi.Strip(rows[2])
	if !strings.Contains(line2, "x: int := 1") {
		t.Fatalf("expected inline type hint in rendered line 2, got %q", line2)
	}

	// Clicking after the virtual inlay hint should map back to the real buffer column,
	// not shifted by the hint width.
	// Line 2 is "\tx := 1" -> visual cols: tab(4) + 'x'(1) = 5, then virtual ": int" (5 cells) at [5..10),
	// then ' '(1) at cell 10 -> real col 2 (' ').
	pos, ok := m.editorPosAt(m.gutterWidth()+10, 1+2) // +1 for tab bar, +2 for line 2
	if !ok {
		t.Fatal("editorPosAt returned false")
	}
	if pos.Line != 2 || pos.Col != 2 {
		t.Fatalf("click past inlay hint: got %+v, want Line:2 Col:2", pos)
	}

	// Toggle off via Ctrl+K l i.
	m.toggleInlayHints()
	if m.cfg.InlayHints {
		t.Fatal("expected inlay hints toggled off")
	}
	rowsOff := m.renderEditor(6)
	if strings.Contains(ansi.Strip(rowsOff[2]), ": int") {
		t.Fatalf("expected inlay hint hidden after toggle off, got %q", ansi.Strip(rowsOff[2]))
	}
}

func TestInlayHintsWithFakeLSP(t *testing.T) {
	m, _, cmd := defModel(t, "one", map[string]string{
		"a.go": "package main\nfunc main() {}\n",
	})
	m = pumpScript(t, m, cmd,
		step{when: func(m Model) bool {
			return ready(m) && m.tab != nil && len(m.tab.inlayHints[0]) > 0
		}},
	)
	if got := m.tab.inlayHints[0][0].Label; got != ": string" {
		t.Fatalf("expected fake LSP hint ': string', got %q", got)
	}
	if !strings.Contains(viewText(m), ": string") {
		t.Fatalf("expected ': string' inlay hint in View:\n%s", viewText(m))
	}
}
