package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"mango-editor/internal/buffer"
	"mango-editor/internal/lsp"
)

func TestJumpNextAndPrevDiagnosticWrapsAndRecordsHistory(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "line0\nline1\nline2\nline3\n",
	})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 0, Col: 0}

	// Empty diagnostics.
	m = press(t, m, "ctrl+k", "]")
	if !strings.Contains(m.status, "no diagnostics") {
		t.Fatalf("expected no diagnostics status, got %q", m.status)
	}

	// Add 3 diagnostics out of order to verify sorting.
	m.lsp.diags[m.bufKey] = []lsp.Diagnostic{
		{Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 2}}, Severity: lsp.SeverityWarning, Message: "warn3"},
		{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 4}}, Severity: lsp.SeverityError, Message: "err1\nsecond line"},
		{Range: lsp.Range{Start: lsp.Position{Line: 2, Character: 1}}, Severity: lsp.SeverityInfo, Message: "info2"},
	}

	// Next from (0,0) -> (1,4).
	m = press(t, m, "ctrl+k", "]")
	if m.cur != (buffer.Pos{Line: 1, Col: 4}) {
		t.Fatalf("1st next: cur = %+v, want {1 4}", m.cur)
	}
	if !strings.Contains(m.status, "[1/3] [E] err1") {
		t.Fatalf("status = %q", m.status)
	}

	// Next -> (2,1) -> (3,2) -> wraps to (1,4).
	m = press(t, m, "ctrl+k", "]")
	if m.cur != (buffer.Pos{Line: 2, Col: 1}) {
		t.Fatalf("2nd next: cur = %+v, want {2 1}", m.cur)
	}
	m = press(t, m, "ctrl+k", "]")
	if m.cur != (buffer.Pos{Line: 3, Col: 2}) {
		t.Fatalf("3rd next: cur = %+v, want {3 2}", m.cur)
	}
	m = press(t, m, "ctrl+k", "]")
	if m.cur != (buffer.Pos{Line: 1, Col: 4}) {
		t.Fatalf("wrap next: cur = %+v, want {1 4}", m.cur)
	}

	// Prev from (1,4) wraps to (3,2).
	m = press(t, m, "ctrl+k", "[")
	if m.cur != (buffer.Pos{Line: 3, Col: 2}) {
		t.Fatalf("wrap prev: cur = %+v, want {3 2}", m.cur)
	}

	// Alt+Left jumps back to (1,4) via navigation history.
	m = press(t, m, "alt+left")
	if m.cur != (buffer.Pos{Line: 1, Col: 4}) {
		t.Fatalf("alt+left: cur = %+v, want {1 4}", m.cur)
	}
}

func TestDiagnosticsListCrossFilePreselectAndJump(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "aa0\naa1\naa2\n",
		"b.go": "bb0\nbb1\n",
	})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 1, Col: 2}

	bPath := filepath.Join(dir, "b.go")
	bKey := lsp.Canonical(bPath)
	m.lsp.diags[m.bufKey] = []lsp.Diagnostic{
		{Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}}, Severity: lsp.SeverityWarning, Message: "early"},
		{Range: lsp.Range{Start: lsp.Position{Line: 2, Character: 1}}, Severity: lsp.SeverityError, Message: "later\x1b[31m!"},
	}
	m.lsp.diags[bKey] = []lsp.Diagnostic{
		{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 2}}, Severity: lsp.SeverityError, Message: "in b"},
	}

	// Open diagnostics list (Ctrl+K e): active file a.go first, preselect index 1 (line 2 >= cursor line 1).
	m = press(t, m, "ctrl+k", "e")
	if m.pick == nil || len(m.pick.items) != 3 {
		t.Fatalf("expected 3 items in diagnostics list, got %+v", m.pick)
	}
	if m.pick.sel != 1 {
		t.Fatalf("sel = %d, want 1 (nearest at/after cursor)", m.pick.sel)
	}
	if strings.Contains(m.pick.items[1].code, "\x1b") {
		t.Fatalf("control escape leaked into diagnostic label: %q", m.pick.items[1].code)
	}

	// Move down to b.go's diagnostic (index 2) and press Enter -> opens b.go at (1,2).
	m = press(t, m, "down", "enter")
	if m.pick != nil {
		t.Fatal("pick list should close on enter")
	}
	if !lsp.SamePath(m.buf.Path, bPath) || m.cur != (buffer.Pos{Line: 1, Col: 2}) {
		t.Fatalf("jumped to path=%q cur=%+v, want %q {1 2}", m.buf.Path, m.cur, bPath)
	}
}
