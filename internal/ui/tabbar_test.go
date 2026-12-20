package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

func TestTabLabelsDisambiguate(t *testing.T) {
	cases := []struct{ in, want []string }{
		{[]string{"/r/ui/app.go", "/r/cmd/app.go", "/r/x/main.go"}, []string{"ui/app.go", "cmd/app.go", "main.go"}},
		{[]string{"/r/a/x/app.go", "/r/b/x/app.go"}, []string{"a/x/app.go", "b/x/app.go"}},
		{[]string{`C:\r\ui\app.go`, `C:\r\cmd\app.go`}, []string{"ui/app.go", "cmd/app.go"}},
		{[]string{"/r/only.go"}, []string{"only.go"}},
	}
	for _, c := range cases {
		got := tabLabels(c.in)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("tabLabels(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

// manyTabs opens n files named f00, f01, ...; the last one is active.
func manyTabs(t *testing.T, n int) Model {
	t.Helper()
	files := map[string]string{}
	for i := 0; i < n; i++ {
		files[fmt.Sprintf("f%02d", i)] = ""
	}
	m, dir := newTestModel(t, files)
	for i := 0; i < n; i++ {
		m = openFile(t, m, dir, fmt.Sprintf("f%02d", i))
	}
	return m
}

func TestTabBarShowsDirtyMarker(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x", "b.go": "y"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, runes("z"))
	m = openFile(t, m, dir, "b.go")
	bar := ansi.Strip(m.renderTabBar(60))
	if !strings.Contains(bar, "a.go ●") || strings.Contains(bar, "b.go ●") {
		t.Fatalf("bar = %q", bar)
	}
}

func TestTabBarHiddenWithoutTabs(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "x"})
	first := strings.Split(viewText(m), "\n")[m.workspaceBarHeight()]
	if !strings.Contains(first, "Open a file from the tree") {
		t.Fatalf("first editor line = %q", first)
	}
}

func TestTabBarIsFirstEditorLine(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "package a"})
	m = openFile(t, m, dir, "a.go")
	lines := strings.Split(viewText(m), "\n")
	top := m.workspaceBarHeight()
	if !strings.Contains(lines[top], "a.go") || !strings.Contains(lines[top+1], "package a") {
		t.Fatalf("lines:\n%s\n%s", lines[top], lines[top+1])
	}
}

func TestTabBarKeepsActiveVisible(t *testing.T) {
	m := manyTabs(t, 20)
	bar := ansi.Strip(m.renderTabBar(40))
	if !strings.Contains(bar, "f19") || !strings.HasPrefix(bar, "‹") || strings.Contains(bar, "›") {
		t.Fatalf("last active: %q", bar)
	}
	m.activate(10)
	bar = ansi.Strip(m.renderTabBar(40))
	if !strings.Contains(bar, "f10") || !strings.HasPrefix(bar, "‹") || !strings.HasSuffix(strings.TrimRight(bar, " "), "›") {
		t.Fatalf("middle active: %q", bar)
	}
	m.activate(0)
	bar = ansi.Strip(m.renderTabBar(40))
	if !strings.Contains(bar, "f00") || strings.HasPrefix(bar, "‹") || !strings.Contains(bar, "›") {
		t.Fatalf("first active: %q", bar)
	}
}

func TestTabBarExactWidth(t *testing.T) {
	for _, n := range []int{1, 20} {
		m := manyTabs(t, n)
		for _, w := range []int{3, 10, 40, 80} {
			if got := ansi.StringWidth(m.renderTabBar(w)); got != w {
				t.Errorf("%d tabs, width %d: bar is %d cells", n, w, got)
			}
		}
	}
}

func TestTabBarDiagnosticColor(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x", "b.go": "y", "c.go": "z"})
	for _, n := range []string{"a.go", "b.go", "c.go"} {
		m = openFile(t, m, dir, n)
	}
	m.lsp.diags[m.tabs[0].bufKey] = []lsp.Diagnostic{{Severity: lsp.SeverityError}}
	m.lsp.diags[m.tabs[1].bufKey] = []lsp.Diagnostic{{Severity: lsp.SeverityWarning}}
	bar := m.renderTabBar(60)
	parts := strings.Split(bar, "│")
	if len(parts) != 3 {
		t.Fatalf("bar = %q", bar)
	}
	wantErr := tabStyle.Foreground(tabErrorFg).Render(" a.go ")
	wantWarn := tabStyle.Foreground(tabWarnFg).Render(" b.go ")
	if !strings.Contains(parts[0], wantErr) {
		t.Errorf("error tab not styled with error color: got %q, want substring %q", parts[0], wantErr)
	}
	if !strings.Contains(parts[1], wantWarn) {
		t.Errorf("warning tab not styled with warning color: got %q, want substring %q", parts[1], wantWarn)
	}
	if strings.Contains(parts[2], "242;100;90") {
		t.Errorf("clean tab colored with error color: %q", parts[2])
	}
}

func TestCursorStaysVisibleBelowTabBar(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": strings.Repeat("x\n", 100)})
	m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 10})
	m = openFile(t, m, dir, "a.go")
	m = press(t, m, "pgdown", "pgdown", "pgdown")
	if m.cur.Line < m.top || m.cur.Line >= m.top+m.editorHeight() {
		t.Fatalf("cursor line %d outside rows %d..%d", m.cur.Line, m.top, m.top+m.editorHeight()-1)
	}
	if m.editorHeight() != 7 {
		t.Fatalf("editorHeight = %d, want 7 (10 - workspace bar - tab bar - status)", m.editorHeight())
	}
}

func TestViewFitsWindowWithTabs(t *testing.T) {
	m := manyTabs(t, 12)
	lines := strings.Split(viewText(m), "\n")
	if len(lines) != 24 {
		t.Fatalf("view has %d lines, want 24", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 80 {
			t.Fatalf("line %d is %d cells: %q", i, w, l)
		}
	}
}

func TestClosePromptFullyVisibleOverServerStatus(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, runes("y"))
	m.lsp.state["gopls"] = stateMissing // long "not installed. Ctrl+R install · Esc not now" on the right
	m = press(t, m, "ctrl+k", "w")
	v := viewText(m)
	if !strings.Contains(v, "Close Unsaved File") || !strings.Contains(v, "Discard changes and close") {
		t.Fatalf("expected centered close confirmation modal:\n%s", v)
	}
	lines := strings.Split(v, "\n")
	last := lines[len(lines)-1]
	if strings.Contains(last, m.status) {
		t.Fatalf("status line should not duplicate confirmation modal prompt: %q", last)
	}
	if w := ansi.StringWidth(last); w != 80 {
		t.Fatalf("status line is %d cells", w)
	}
	// On a tiny screen where the centered modal cannot fit, fall back to the full status-bar prompt.
	m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 6})
	tinyLines := strings.Split(viewText(m), "\n")
	if tinyLast := tinyLines[len(tinyLines)-1]; !strings.Contains(tinyLast, m.status) || m.status == "" {
		t.Fatalf("prompt %q not visible in tiny-screen fallback %q", m.status, tinyLast)
	}
}

func TestQuitWarningFullyVisibleOverServerStatus(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, runes("y"))
	m.lsp.state["gopls"] = stateMissing
	next, _ := m.Update(key("ctrl+q"))
	m = next.(Model)
	v := viewText(m)
	if !strings.Contains(v, "Unsaved Changes") || !strings.Contains(v, "Quit without saving") {
		t.Fatalf("expected centered quit confirmation modal:\n%s", v)
	}
	lines := strings.Split(v, "\n")
	if last := lines[len(lines)-1]; strings.Contains(last, m.status) {
		t.Fatalf("status line should not duplicate quit confirmation modal prompt: %q", last)
	}
	// Tiny-screen fallback still shows the full warning over server status.
	m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 6})
	tinyLines := strings.Split(viewText(m), "\n")
	if tinyLast := tinyLines[len(tinyLines)-1]; !strings.Contains(tinyLast, m.status) || m.status == "" {
		t.Fatalf("warning %q not visible in tiny-screen fallback %q", m.status, tinyLast)
	}
}

func TestSwitchBackAfterResizeKeepsCursorVisible(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": strings.Repeat("x\n", 100), "b.go": "y"})
	m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 50})
	m = openFile(t, m, dir, "a.go")
	for i := 0; i < 40; i++ {
		m = press(t, m, "down")
	}
	m = openFile(t, m, dir, "b.go")
	m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})
	m = press(t, m, "ctrl+pgup")
	if activeName(m) != "a.go" {
		t.Fatalf("active = %s", activeName(m))
	}
	if m.cur.Line < m.top || m.cur.Line >= m.top+m.editorHeight() {
		t.Fatalf("cursor line %d outside rows %d..%d", m.cur.Line, m.top, m.top+m.editorHeight()-1)
	}
}
