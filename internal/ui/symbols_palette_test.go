package ui

import (
	"strings"
	"testing"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func TestCommandPaletteFuzzyFilterAndRun(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"README.md": "# Title\nhello\n"})
	m = openFile(t, m, dir, "README.md")

	m = press(t, m, "ctrl+k", "space")
	if m.cmdPal == nil {
		t.Fatal("expected Command Palette to open on Ctrl+K Space")
	}
	if !strings.Contains(viewText(m), "Command Palette") {
		t.Fatalf("missing Command Palette UI:\n%s", viewText(m))
	}
	m = typeText(t, m, "markdown")
	m = press(t, m, "enter")
	if m.cmdPal != nil {
		t.Fatal("expected Command Palette to close after Enter")
	}
	if !m.tab.mdPreview {
		t.Fatal("expected Command Palette 'markdown' to toggle Markdown Preview")
	}
}

func TestFileSymbolsFallbackAndJump(t *testing.T) {
	src := "package a\n\ntype Config struct {\n\tPort int\n}\n\nfunc RunServer() {}\n"
	m, dir := newTestModel(t, map[string]string{"server.go": src})
	m = openFile(t, m, dir, "server.go")

	m = press(t, m, "ctrl+k", "o")
	if m.symPick == nil || len(m.symPick.items) < 2 {
		t.Fatalf("expected fallback symbols for Go file, got %+v", m.symPick)
	}
	m = typeText(t, m, "run")
	m = press(t, m, "enter")
	if m.symPick != nil {
		t.Fatal("expected symbol picker to close")
	}
	if m.cur.Line != 6 {
		t.Fatalf("cur.Line = %d, want 6 (RunServer)", m.cur.Line)
	}
}

func TestLSPSymbolsDocumentAndWorkspace(t *testing.T) {
	m, _, cmd := defModel(t, "one", map[string]string{
		"a.go": "package a\n\nfunc MainFunc() {\n}\n",
	})
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "o")},
		step{when: func(m Model) bool {
			return m.symPick != nil && !m.symPick.loading && len(m.symPick.items) > 0
		}},
	)
	if !strings.Contains(viewText(m), "MainFunc") {
		t.Fatalf("expected LSP documentSymbol MainFunc:\n%s", viewText(m))
	}
	m = press(t, m, "enter")
	if m.cur.Line != 2 {
		t.Fatalf("after documentSymbol jump: cur.Line=%d, want 2", m.cur.Line)
	}

	// Workspace symbols (Ctrl+K l o).
	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: pressAct("ctrl+k", "l", "o")},
		step{when: func(m Model) bool {
			return m.symPick != nil && !m.symPick.loading && len(m.symPick.items) > 0
		}},
	)
	if !strings.Contains(viewText(m), "WorkspaceTarget") {
		t.Fatalf("expected workspace symbol WorkspaceTarget:\n%s", viewText(m))
	}
	m = press(t, m, "enter")
	if m.cur.Line != 1 {
		t.Fatalf("after workspace symbol jump: cur.Line=%d, want 1", m.cur.Line)
	}
}

func TestDuplicateLineSelectionAndJumpMatchingBracket(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "func f(a int) {\n\tx := (1 + 2)\n}\n"})
	m = openFile(t, m, dir, "a.go")

	// Jump to matching '{' on line 0 col 14 -> '}' on line 2 col 0 and back.
	m.cur = buffer.Pos{Line: 0, Col: 14}
	m = press(t, m, "ctrl+]")
	if m.cur != (buffer.Pos{Line: 2, Col: 0}) {
		t.Fatalf("jump to closing brace: cur=%+v, want {2,0}", m.cur)
	}
	m = press(t, m, "ctrl+]")
	if m.cur != (buffer.Pos{Line: 0, Col: 14}) {
		t.Fatalf("jump back to opening brace: cur=%+v, want {0,14}", m.cur)
	}

	// Duplicate line 1.
	m.cur = buffer.Pos{Line: 1, Col: 2}
	m = press(t, m, "alt+shift+down")
	if m.buf.LineCount() != 5 || string(m.buf.Line(2)) != "\tx := (1 + 2)" || m.cur.Line != 2 {
		t.Fatalf("duplicate line failed: lines=%d line2=%q cur=%+v", m.buf.LineCount(), string(m.buf.Line(2)), m.cur)
	}
	// Single undo restores original.
	m = press(t, m, "ctrl+z")
	if m.buf.LineCount() != 4 {
		t.Fatalf("undo duplicate line failed: lines=%d", m.buf.LineCount())
	}

	// Duplicate inline selection ("1 + 2").
	m.cur = buffer.Pos{Line: 1, Col: 7}
	m.anchor = buffer.Pos{Line: 1, Col: 12}
	m.selecting = true
	m = press(t, m, "alt+shift+down")
	if got := string(m.buf.Line(1)); got != "\tx := (1 + 21 + 2)" {
		t.Fatalf("duplicate selection = %q", got)
	}
}
