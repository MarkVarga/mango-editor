package ui

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

func TestDiagTransientNavigationWrapsPopupAndHistory(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "line0\nline1\nline2\nline3\n",
	})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 0, Col: 0}

	// Add 3 diagnostics out of order to verify sorting.
	m.lsp.diags[m.bufKey] = []lsp.Diagnostic{
		{Range: lsp.Range{Start: lsp.Position{Line: 3, Character: 2}}, Severity: lsp.SeverityWarning, Message: "warn3"},
		{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 4}}, Severity: lsp.SeverityError, Message: "err1\nsecond line detail"},
		{Range: lsp.Range{Start: lsp.Position{Line: 2, Character: 1}}, Severity: lsp.SeverityInfo, Message: "info2"},
	}

	// Ctrl+K e enters transient mode, jumps to nearest diagnostic (1,4), shows floating popup + transient Which-Key bar.
	m = press(t, m, "ctrl+k", "e")
	if !m.diagMode || m.diagPop == nil {
		t.Fatalf("expected diagMode and diagPop, got mode=%v pop=%v", m.diagMode, m.diagPop)
	}
	if m.cur != (buffer.Pos{Line: 1, Col: 4}) {
		t.Fatalf("entry cur = %+v, want {1 4}", m.cur)
	}
	v := viewText(m)
	if !strings.Contains(v, "Next diagnostic") || !strings.Contains(v, "Previous diagnostic") {
		t.Fatalf("transient bar missing n/p options:\n%s", v)
	}
	if !strings.Contains(v, "err1") || !strings.Contains(v, "second line detail") {
		t.Fatalf("floating popup missing full multiline diagnostic:\n%s", v)
	}

	// 'n' -> (2,1) -> 'n' -> (3,2) -> 'n' wraps to (1,4).
	m = press(t, m, "n")
	if m.cur != (buffer.Pos{Line: 2, Col: 1}) {
		t.Fatalf("1st n: cur = %+v, want {2 1}", m.cur)
	}
	m = press(t, m, "n")
	if m.cur != (buffer.Pos{Line: 3, Col: 2}) {
		t.Fatalf("2nd n: cur = %+v, want {3 2}", m.cur)
	}
	m = press(t, m, "n")
	if m.cur != (buffer.Pos{Line: 1, Col: 4}) {
		t.Fatalf("wrap n: cur = %+v, want {1 4}", m.cur)
	}

	// 'p' wraps back to (3,2).
	m = press(t, m, "p")
	if m.cur != (buffer.Pos{Line: 3, Col: 2}) {
		t.Fatalf("wrap p: cur = %+v, want {3 2}", m.cur)
	}

	// Esc exits transient mode and closes popup.
	m = press(t, m, "esc")
	if m.diagMode || m.diagPop != nil {
		t.Fatalf("Esc should exit transient mode: mode=%v pop=%v", m.diagMode, m.diagPop)
	}

	// Alt+Left jumps back to (1,4) via navigation history.
	m = press(t, m, "alt+left")
	if m.cur != (buffer.Pos{Line: 1, Col: 4}) {
		t.Fatalf("alt+left: cur = %+v, want {1 4}", m.cur)
	}
}

func TestProjectDiagnosticsPalettePreviewAndJump(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "aa0\naa1\naa2\n",
		"b.go": "package b\nfunc bad() { return 1 }\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 26})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 1, Col: 2}

	bPath := filepath.Join(dir, "b.go")
	bKey := lsp.Canonical(bPath)
	m.lsp.diags[m.bufKey] = []lsp.Diagnostic{
		{Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}}, Severity: lsp.SeverityWarning, Message: "early"},
		{Range: lsp.Range{Start: lsp.Position{Line: 2, Character: 1}}, Severity: lsp.SeverityError, Message: "later\x1b[31m!"},
	}
	m.lsp.diags[bKey] = []lsp.Diagnostic{
		{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 13}, End: lsp.Position{Line: 1, Character: 21}}, Severity: lsp.SeverityError, Message: "too many return values"},
	}

	// Open Project Diagnostics via Ctrl+K l e.
	m = press(t, m, "ctrl+k", "l", "e")
	if m.diagList == nil || len(m.diagList.items) != 3 {
		t.Fatalf("expected 3 items in project diagnostics, got %+v", m.diagList)
	}
	if m.diagList.sel != 1 {
		t.Fatalf("sel = %d, want 1 (nearest at/after cursor)", m.diagList.sel)
	}
	if strings.Contains(m.diagList.items[1].msg, "\x1b") {
		t.Fatalf("control escape leaked into diagnostic msg: %q", m.diagList.items[1].msg)
	}

	// Move down to b.go's diagnostic (index 2) and verify live code preview is shown.
	m = press(t, m, "down")
	v := viewText(m)
	if !strings.Contains(v, "Project Diagnostics (3 in 2 files)") {
		t.Fatalf("missing project diagnostics title:\n%s", v)
	}
	if !strings.Contains(v, "func bad() { return 1 }") || !strings.Contains(v, "too many return values") {
		t.Fatalf("missing code preview or error detail:\n%s", v)
	}

	// Press Enter -> opens b.go at (1,13) and displays floating diagnostic popup.
	m = press(t, m, "enter")
	if m.diagList != nil {
		t.Fatal("palette should close on enter")
	}
	if !lsp.SamePath(m.buf.Path, bPath) || m.cur != (buffer.Pos{Line: 1, Col: 13}) {
		t.Fatalf("jumped to path=%q cur=%+v, want %q {1 13}", m.buf.Path, m.cur, bPath)
	}
	if m.diagPop == nil {
		t.Fatal("expected floating diagnostic popup after jumping from palette")
	}
}

func TestDiagPopupShowsRuffSourceCodeAndCachesLayout(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"app.py": "import os\nprint(1)\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	m = openFile(t, m, dir, "app.py")

	m.lsp.setDiagnostics("ruff", m.bufKey, []lsp.Diagnostic{
		{
			Range:    lsp.Range{Start: lsp.Position{Line: 0, Character: 7}, End: lsp.Position{Line: 0, Character: 9}},
			Severity: lsp.SeverityWarning,
			Source:   "Ruff",
			Code:     json.RawMessage(`"F401"`),
			Message:  "`os` imported but unused",
		},
	})

	// O(1) line index & tab worst severity should reflect Warning (2).
	if got := m.worstDiagSeverityAt(0); got != lsp.SeverityWarning {
		t.Fatalf("worstDiagSeverityAt(0) = %d, want %d", got, lsp.SeverityWarning)
	}
	if got := m.worstDiagSeverityForTab(m.tab); got != lsp.SeverityWarning {
		t.Fatalf("worstDiagSeverityForTab = %d, want %d", got, lsp.SeverityWarning)
	}

	m = press(t, m, "ctrl+k", "e")
	if m.diagPop == nil {
		t.Fatal("expected diagPop open")
	}
	lines := m.diagPop.lines(80, 15)
	plain := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(plain, "[Warning] Ruff (F401)") {
		t.Fatalf("expected Ruff source and code in diagnostic popup:\n%s", plain)
	}
	firstPtr := &m.diagPop.cacheContent[0]
	_ = m.diagPop.lines(80, 15)
	if &m.diagPop.cacheContent[0] != firstPtr {
		t.Fatal("expected diagPopup layout cache to be reused on identical width")
	}

	// Clearing ruff diagnostics clears the O(1) line index too.
	m.lsp.clearServerDiagnostics("ruff", m.bufKey)
	if got := m.worstDiagSeverityAt(0); got != 0 {
		t.Fatalf("worstDiagSeverityAt(0) after clear = %d, want 0", got)
	}
}
