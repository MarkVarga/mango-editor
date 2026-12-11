package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

func TestHoverPopupHighlightAndCopy(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\nfunc Hello() {}\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	m = openFile(t, m, dir, "main.go")
	m.hover = &hoverBox{
		tab:     m.tab,
		version: m.buf.Version,
		parts:   []lsp.HoverPart{{Kind: "plaintext", Value: "func Hello() string\nReturns a greeting."}},
		focused: true,
	}

	// Shift+Right selects the first 4 characters ("func") on line 0.
	m = press(t, m, "shift+right", "shift+right", "shift+right", "shift+right")
	if !m.hover.sel.active || !m.hover.sel.selecting {
		t.Fatalf("expected hover selection active: %+v", m.hover.sel)
	}
	// Ctrl+C copies the selected text.
	m = press(t, m, "ctrl+c")
	if m.localClip != "func" {
		t.Fatalf("copied = %q, want %q", m.localClip, "func")
	}

	// Esc exits selection mode without closing the hover popup.
	m = press(t, m, "esc")
	if m.hover == nil || m.hover.sel.active {
		t.Fatalf("first esc should exit selection mode only: hover=%v sel=%+v", m.hover != nil, m.hover)
	}

	// Ctrl+A + y copies the full popup text.
	m = press(t, m, "ctrl+a", "y")
	if !strings.Contains(m.localClip, "func Hello() string") || !strings.Contains(m.localClip, "Returns a greeting.") {
		t.Fatalf("full copy = %q", m.localClip)
	}

	// Esc exits selection mode, second Esc closes hover.
	m = press(t, m, "esc", "esc")
	if m.hover != nil {
		t.Fatal("expected hover closed after second esc")
	}
}

func TestDiagPopupHighlightAndCopy(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\nvar x = undefinedVar\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	m = openFile(t, m, dir, "main.go")
	m.lsp.setDiagnostics("gopls", m.bufKey, []lsp.Diagnostic{
		{
			Range:    lsp.Range{Start: lsp.Position{Line: 1, Character: 8}, End: lsp.Position{Line: 1, Character: 20}},
			Severity: lsp.SeverityError,
			Message:  "undefined: undefinedVar",
		},
	})

	// Enter File Errors transient mode (Ctrl+K e).
	m = press(t, m, "ctrl+k", "e")
	if !m.diagMode || m.diagPop == nil {
		t.Fatalf("expected diag popup open: mode=%v pop=%v", m.diagMode, m.diagPop)
	}

	// Pressing 'y' without active selection copies the full diagnostic popup text.
	m = press(t, m, "y")
	if !strings.Contains(m.localClip, "undefined: undefinedVar") {
		t.Fatalf("quick copy = %q, want diagnostic message", m.localClip)
	}

	// Press 'v' to enter visual selection mode, move down to message line, select 9 chars, copy with Ctrl+C.
	m = press(t, m, "v", "down", "home")
	// Re-anchor at start of "undefined: undefinedVar" (skip leading space).
	m = press(t, m, "v", "right", "v") // toggle off, move past leading space, toggle on
	for i := 0; i < 9; i++ {
		m = press(t, m, "right")
	}
	m = press(t, m, "ctrl+c")
	if m.localClip != "undefined" {
		t.Fatalf("selected diag copy = %q, want %q", m.localClip, "undefined")
	}

	// First Esc exits selection mode (stays in diagMode), second Esc closes diag popup.
	m = press(t, m, "esc")
	if !m.diagMode || m.diagPop == nil || m.diagPop.sel.active {
		t.Fatalf("first esc should exit diag selection only: mode=%v pop=%+v", m.diagMode, m.diagPop)
	}
	m = press(t, m, "esc")
	if m.diagMode || m.diagPop != nil {
		t.Fatalf("second esc should close diag popup: mode=%v pop=%v", m.diagMode, m.diagPop)
	}
}
