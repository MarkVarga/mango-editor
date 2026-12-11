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

func openTestBuffer(t *testing.T, name, src string) Model {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.width, m.height = 100, 28
	m.OpenFile(p)
	m.focus = focusEditor
	return m
}

func TestSmartSelectStructuralExpandShrinkAndEscRestore(t *testing.T) {
	src := "package main\n\nfunc main() {\n\tfmt.Println(\"hello world\")\n}\n"
	m := openTestBuffer(t, "main.go", src)
	defer func() { m.Close() }()

	// Place cursor inside "world" on line 3.
	col := strings.Index(string(m.buf.Line(3)), "world") + 2
	m.cur = buffer.Pos{Line: 3, Col: col}

	// Trigger Ctrl+K l S -> enters transient mode and selects "world".
	next, _ := m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'l', Text: "l"})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'S', Text: "S"})
	m = next.(Model)

	if m.smartSel == nil {
		t.Fatal("expected smartSel transient state after Ctrl+K S")
	}
	if !m.selecting {
		t.Fatal("expected active selection on entering smart select")
	}
	if got := m.selectedText(); got != "world" {
		t.Fatalf("level 0 selection = %q, want %q", got, "world")
	}

	// Status bar shows SELECT transient badge.
	status := ansi.Strip(m.renderStatus())
	if !strings.Contains(status, "SELECT") || !strings.Contains(status, "expand") {
		t.Fatalf("expected SELECT transient bar, got %q", status)
	}

	// Expand step-by-step and verify every step strictly grows.
	prev := m.selectedText()
	sawQuoteOuter := false
	sawBlock := false
	for i := 0; i < 12; i++ {
		next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		m = next.(Model)
		cur := m.selectedText()
		if len(cur) < len(prev) {
			t.Fatalf("expand shrank selection from %q to %q", prev, cur)
		}
		if cur == `"hello world"` {
			sawQuoteOuter = true
		}
		if strings.HasPrefix(cur, "func main() {") && strings.HasSuffix(cur, "}") {
			sawBlock = true
		}
		prev = cur
	}
	if !sawQuoteOuter {
		t.Fatal("expected expansion chain to include quoted string \"hello world\"")
	}
	if !sawBlock {
		t.Fatal("expected expansion chain to include func main() { ... } block")
	}
	if prev != src {
		t.Fatalf("expected outermost expansion to select full document, got %q", prev)
	}

	// Shrink back one step -> strictly smaller.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = next.(Model)
	if len(m.selectedText()) >= len(prev) {
		t.Fatalf("expected shrink to reduce selection size")
	}

	// Esc cancels and restores original cursor without selection.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if m.smartSel != nil {
		t.Fatal("expected Esc to exit smartSel transient mode")
	}
	if m.selecting {
		t.Fatal("expected Esc to restore non-selecting state")
	}
	if m.cur != (buffer.Pos{Line: 3, Col: col}) {
		t.Fatalf("expected cursor restored to (%d,%d), got %+v", 3, col, m.cur)
	}
}

func TestSmartSelectEnterKeepsAndCtrlCPassesThrough(t *testing.T) {
	src := "const x = foo.bar.baz(42)\n"
	m := openTestBuffer(t, "a.ts", src)
	defer func() { m.Close() }()

	col := strings.Index(src, "bar") + 1
	m.cur = buffer.Pos{Line: 0, Col: col}

	// Enter via Alt+Shift+Right directly.
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt | tea.ModShift})
	m = next.(Model)
	if m.smartSel == nil || m.selectedText() != "bar" {
		t.Fatalf("expected 'bar' selected via Alt+Shift+Right, got %q", m.selectedText())
	}

	// Expand once -> dotted chain "foo.bar.baz".
	next, _ = m.Update(tea.KeyPressMsg{Code: '+', Text: "+"})
	m = next.(Model)
	if got := m.selectedText(); got != "foo.bar.baz" {
		t.Fatalf("expected 'foo.bar.baz', got %q", got)
	}

	// Pressing Ctrl+C keeps selection, exits transient mode, and copies immediately.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.smartSel != nil {
		t.Fatal("expected Ctrl+C to exit transient mode")
	}
	if m.localClip != "foo.bar.baz" {
		t.Fatalf("expected localClip = 'foo.bar.baz', got %q", m.localClip)
	}

	// Re-enter and press Enter -> keeps selection and exits transient mode.
	m.selecting = false
	m.cur = buffer.Pos{Line: 0, Col: col}
	m.startSmartSelect()
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.smartSel != nil {
		t.Fatal("expected Enter to exit transient mode")
	}
	if !m.selecting || m.selectedText() != "bar" {
		t.Fatalf("expected Enter to keep selection 'bar', got selecting=%v text=%q", m.selecting, m.selectedText())
	}
}

func TestSmartSelectUpgradesToLSPASTChain(t *testing.T) {
	src := "func add(a, b int) int {\n\treturn a + b\n}\n"
	m := openTestBuffer(t, "math.go", src)
	defer func() { m.Close() }()

	m.cur = buffer.Pos{Line: 1, Col: 8} // 'a' in "return a + b"
	m.startSmartSelect()
	seq := m.smartSel.seq

	// Deliver simulated LSP textDocument/selectionRange AST chain.
	next, _ := m.Update(smartSelectMsg{
		seq: seq,
		ranges: []lsp.Range{
			{Start: lsp.Position{Line: 1, Character: 8}, End: lsp.Position{Line: 1, Character: 9}},  // a
			{Start: lsp.Position{Line: 1, Character: 8}, End: lsp.Position{Line: 1, Character: 13}}, // a + b
			{Start: lsp.Position{Line: 1, Character: 1}, End: lsp.Position{Line: 1, Character: 13}}, // return a + b
			{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 2, Character: 1}},  // func add...
		},
	})
	m = next.(Model)

	if m.smartSel.source != "AST" {
		t.Fatalf("expected source = AST, got %q", m.smartSel.source)
	}
	if got := m.selectedText(); got != "a" {
		t.Fatalf("AST level 0 = %q, want 'a'", got)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = next.(Model)
	if got := m.selectedText(); got != "a + b" {
		t.Fatalf("AST level 1 = %q, want 'a + b'", got)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = next.(Model)
	if got := m.selectedText(); got != "return a + b" {
		t.Fatalf("AST level 2 = %q, want 'return a + b'", got)
	}
}
