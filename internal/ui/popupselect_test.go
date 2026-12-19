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
	}

	// Second Ctrl+K i enters the hover popup in cursor-only mode (NOT selecting).
	m = press(t, m, "ctrl+k", "i")
	if m.hover == nil || !m.hover.focused || !m.hover.sel.active || m.hover.sel.selecting {
		t.Fatalf("expected hover cursor mode without selection: hover=%+v", m.hover)
	}

	// Moving cursor does not select anything until v or Shift+arrows is pressed.
	m = press(t, m, "right", "right")
	if m.hover.sel.selecting || m.hover.sel.cur.Col != 2 {
		t.Fatalf("expected cursor move without selection: sel=%+v", m.hover.sel)
	}
	m = press(t, m, "home")

	// Shift+Right selects the first 4 characters ("func") on line 0.
	m = press(t, m, "shift+right", "shift+right", "shift+right", "shift+right")
	if !m.hover.sel.active || !m.hover.sel.selecting {
		t.Fatalf("expected hover selection active: %+v", m.hover.sel)
	}
	// Ctrl+C copies the selected text and clears selecting (stays in cursor mode).
	m = press(t, m, "ctrl+c")
	if m.localClip != "func" || !m.hover.sel.active || m.hover.sel.selecting {
		t.Fatalf("copied=%q sel=%+v", m.localClip, m.hover.sel)
	}

	// v starts selection at current cursor, Esc clears selection only (keeps cursor mode).
	m = press(t, m, "v", "right")
	if !m.hover.sel.selecting {
		t.Fatalf("expected v to start selection: %+v", m.hover.sel)
	}
	m = press(t, m, "esc")
	if m.hover == nil || !m.hover.sel.active || m.hover.sel.selecting {
		t.Fatalf("esc while selecting should clear selection and keep cursor mode: hover=%v sel=%+v", m.hover != nil, m.hover)
	}

	// Ctrl+A + y copies the full popup text.
	m = press(t, m, "ctrl+a", "y")
	if !strings.Contains(m.localClip, "func Hello() string") || !strings.Contains(m.localClip, "Returns a greeting.") {
		t.Fatalf("full copy = %q", m.localClip)
	}

	// Esc while in cursor mode (not selecting) closes the hover popup.
	m = press(t, m, "esc")
	if m.hover != nil {
		t.Fatal("expected hover closed after esc in cursor mode")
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

	// Enter focuses the error popup with cursor ONLY (NOT selecting by default).
	m = press(t, m, "enter")
	if !m.diagPop.sel.active || m.diagPop.sel.selecting {
		t.Fatalf("expected cursor mode without selection on Enter: %+v", m.diagPop.sel)
	}

	// Move cursor freely to start of "undefined: undefinedVar" without selecting.
	m = press(t, m, "down", "home", "right")
	if m.diagPop.sel.selecting {
		t.Fatalf("cursor movement should not auto-select: %+v", m.diagPop.sel)
	}

	// Press 'v' to begin selecting, select 9 chars ("undefined"), copy with Ctrl+C.
	m = press(t, m, "v")
	for i := 0; i < 9; i++ {
		m = press(t, m, "right")
	}
	m = press(t, m, "ctrl+c")
	if m.localClip != "undefined" {
		t.Fatalf("selected diag copy = %q, want %q", m.localClip, "undefined")
	}

	// Esc exits cursor mode (stays in diagMode), second Esc closes diag popup.
	m = press(t, m, "esc")
	if !m.diagMode || m.diagPop == nil || m.diagPop.sel.active {
		t.Fatalf("first esc should exit diag cursor mode only: mode=%v pop=%+v", m.diagMode, m.diagPop)
	}
	m = press(t, m, "esc")
	if m.diagMode || m.diagPop != nil {
		t.Fatalf("second esc should close diag popup: mode=%v pop=%v", m.diagMode, m.diagPop)
	}
}
