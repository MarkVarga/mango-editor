package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

func TestSplitVerticalSwitchCloseAndTabClose(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "package a\nlineA2\n",
		"b.go": "package b\nlineB2\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 1, Col: 2}

	// Split vertically (Ctrl+K v v).
	m = press(t, m, "ctrl+k", "v", "v")
	if m.split != splitVertical || m.activePane != 1 {
		t.Fatalf("expected vertical split pane 1, got split=%v pane=%d", m.split, m.activePane)
	}
	// Open b.go in the right pane; left pane still holds a.go.
	m = openFile(t, m, dir, "b.go")
	v := viewText(m)
	if !strings.Contains(v, "package a") || !strings.Contains(v, "package b") {
		t.Fatalf("both split panes should render side-by-side:\n%s", v)
	}

	// Switch to left pane (Ctrl+K left) -> restores a.go and its cursor (1,2).
	m = press(t, m, "ctrl+k", "left")
	if m.activePane != 0 || !strings.HasSuffix(m.buf.Path, "a.go") || m.cur != (buffer.Pos{Line: 1, Col: 2}) {
		t.Fatalf("after switch: pane=%d path=%q cur=%+v", m.activePane, m.buf.Path, m.cur)
	}

	// Switch back to right pane (Ctrl+K right) -> b.go.
	m = press(t, m, "ctrl+k", "right")
	if m.activePane != 1 || !strings.HasSuffix(m.buf.Path, "b.go") {
		t.Fatalf("after 2nd switch: pane=%d path=%q", m.activePane, m.buf.Path)
	}

	// Close split (Ctrl+K v x) -> returns to single pane.
	m = press(t, m, "ctrl+k", "v", "x")
	if m.split != splitNone {
		t.Fatalf("expected split closed, got %v", m.split)
	}
}

func TestSplitHorizontalAndCloseTabCleansUpSplit(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "hello\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 90, Height: 24})
	m = openFile(t, m, dir, "a.go")

	// Split horizontally (Ctrl+K v -).
	m = press(t, m, "ctrl+k", "v", "-")
	if m.split != splitHorizontal {
		t.Fatalf("expected horizontal split, got %v", m.split)
	}
	v := viewText(m)
	if strings.Count(v, "a.go") < 2 {
		t.Fatalf("expected both horizontal pane headers to show a.go:\n%s", v)
	}

	// Closing the only tab closes the split cleanly without panicking.
	m = press(t, m, "ctrl+k", "w")
	if m.split != splitNone {
		t.Fatalf("expected split cleared after closing tab, got %v", m.split)
	}
}

func TestFileTreeQuestionMarkIndicatorAndWhichKey(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"main.go": "package main\n"})
	// Focus starts in tree -> bottom of tree shows "? shortcuts".
	v := viewText(m)
	if !strings.Contains(v, "? shortcuts") {
		t.Fatalf("file tree missing '? shortcuts' indicator:\n%s", v)
	}

	// Pressing '?' in tree opens the File Tree Shortcuts popup.
	m = press(t, m, "?")
	if !m.treeHelp {
		t.Fatal("expected treeHelp popup open")
	}
	v = viewText(m)
	if !strings.Contains(v, "File Tree Shortcuts") || !strings.Contains(v, "New file") || !strings.Contains(v, "Hide file tree") {
		t.Fatalf("treeHelp popup missing content:\n%s", v)
	}
	// Any key closes treeHelp.
	m = press(t, m, "esc")
	if m.treeHelp {
		t.Fatal("esc should close treeHelp")
	}

	// Ctrl+K while focused in tree also shows File Tree direct keys in Which-Key.
	m = press(t, m, "ctrl+k")
	v = viewText(m)
	if !strings.Contains(v, "File Tree (direct keys)") || !strings.Contains(v, "+View & Splits") {
		t.Fatalf("Which-Key in tree missing tree shortcuts or split commands:\n%s", v)
	}
}

func TestSplitDirectionalKeysAndLeaderTabSwitch(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "package a\n",
		"b.go": "package b\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	m = openFile(t, m, dir, "a.go")
	m = openFile(t, m, dir, "b.go")

	// Ctrl+PgUp and Ctrl+PgDown switch tabs.
	m = press(t, m, "ctrl+pgup")
	if !strings.HasSuffix(m.buf.Path, "a.go") {
		t.Fatalf("Ctrl+PgUp: got %q, want a.go", m.buf.Path)
	}
	m = press(t, m, "ctrl+pgdown")
	if !strings.HasSuffix(m.buf.Path, "b.go") {
		t.Fatalf("Ctrl+PgDown: got %q, want b.go", m.buf.Path)
	}

	// Vertical split: Ctrl+K left -> pane 0, Ctrl+K right -> pane 1.
	m = press(t, m, "ctrl+k", "v", "v")
	if m.activePane != 1 {
		t.Fatalf("expected pane 1 after split, got %d", m.activePane)
	}
	m = press(t, m, "ctrl+k", "left")
	if m.activePane != 0 {
		t.Fatalf("Ctrl+K left: pane=%d, want 0", m.activePane)
	}
	// Pressing Ctrl+K left again stays on pane 0.
	m = press(t, m, "ctrl+k", "left")
	if m.activePane != 0 {
		t.Fatalf("2nd Ctrl+K left: pane=%d, want 0", m.activePane)
	}
	m = press(t, m, "ctrl+k", "right")
	if m.activePane != 1 {
		t.Fatalf("Ctrl+K right: pane=%d, want 1", m.activePane)
	}
}

func TestCtrlKTabOpensTabPickerAndSwitches(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "package a\n",
		"b.go": "package b\n",
		"c.go": "package c\n",
	})
	m = openFile(t, m, dir, "a.go")
	m = openFile(t, m, dir, "b.go")
	m = openFile(t, m, dir, "c.go")

	// Ctrl+K Tab opens the Open Tabs modal, preselecting next tab (index 0 = a.go).
	m = press(t, m, "ctrl+k", "tab")
	if m.tabPick == nil {
		t.Fatal("expected tab picker modal open")
	}
	v := viewText(m)
	if !strings.Contains(v, "Open Tabs (3)") || !strings.Contains(v, "a.go") || !strings.Contains(v, "b.go") {
		t.Fatalf("tab picker view missing tabs:\n%s", v)
	}

	// Pressing '2' jumps directly to b.go.
	m = press(t, m, "2")
	if m.tabPick != nil || !strings.HasSuffix(m.buf.Path, "b.go") {
		t.Fatalf("hotkey '2': pick=%v path=%q, want b.go", m.tabPick, m.buf.Path)
	}

	// Open again, press Enter -> switches to preselected next tab (c.go).
	m = press(t, m, "ctrl+k", "tab", "enter")
	if !strings.HasSuffix(m.buf.Path, "c.go") {
		t.Fatalf("Ctrl+K Tab Enter: got %q, want c.go", m.buf.Path)
	}
}

func TestTabPickerFuzzyFilter(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"main.go":        "package main\n",
		"pkg/handler.go": "package pkg\n",
		"pkg/helper.go":  "package pkg\n",
		"docs/readme.md": "# readme\n",
	})
	m = openFile(t, m, dir, "main.go")
	m = openFile(t, m, dir, "pkg/handler.go")
	m = openFile(t, m, dir, "pkg/helper.go")
	m = openFile(t, m, dir, "docs/readme.md")

	// Open tab picker and type "hdl" -> fuzzy matches handler.go.
	m = press(t, m, "ctrl+k", "tab")
	m = typeText(t, m, "hdl")
	if m.tabPick == nil || len(m.tabPick.shown) != 1 {
		t.Fatalf("expected 1 match for 'hdl', got %+v", m.tabPick)
	}
	v := viewText(m)
	if !strings.Contains(v, "Open Tabs (1/4)") || !strings.Contains(v, "handler.go") {
		t.Fatalf("filtered view missing expected content:\n%s", v)
	}

	// Enter switches to handler.go.
	m = press(t, m, "enter")
	if m.tabPick != nil || !strings.HasSuffix(m.buf.Path, "handler.go") {
		t.Fatalf("after filtered Enter: pick=%v path=%q, want handler.go", m.tabPick, m.buf.Path)
	}

	// Open again, filter by path "pkg", cycle with Down, Enter -> picks second pkg file.
	m = press(t, m, "ctrl+k", "tab")
	m = typeText(t, m, "pkg")
	if len(m.tabPick.shown) != 2 {
		t.Fatalf("expected 2 matches for 'pkg', got %d", len(m.tabPick.shown))
	}
	m = press(t, m, "down", "enter")
	if !strings.HasSuffix(m.buf.Path, "helper.go") {
		t.Fatalf("after filtered down+enter: got %q, want helper.go", m.buf.Path)
	}

	// Non-matching query shows empty state; Ctrl+U clears filter back to all 4 tabs.
	m = press(t, m, "ctrl+k", "tab")
	m = typeText(t, m, "zzzzz")
	if len(m.tabPick.shown) != 0 {
		t.Fatalf("expected 0 matches for 'zzzzz', got %d", len(m.tabPick.shown))
	}
	if !strings.Contains(viewText(m), "No matching tabs") {
		t.Fatalf("expected 'No matching tabs' message:\n%s", viewText(m))
	}
	m = press(t, m, "ctrl+u")
	if len(m.tabPick.shown) != 4 {
		t.Fatalf("after ctrl+u: expected 4 tabs, got %d", len(m.tabPick.shown))
	}
	m = press(t, m, "esc")
	if m.tabPick != nil {
		t.Fatal("expected esc to close tab picker")
	}
}

func TestSplitRightPaneAnchorsPopups(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "package a\nfunc hello() {}\n",
		"b.go": "package b\nfunc world() {}\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 150, Height: 24})
	m = openFile(t, m, dir, "a.go")
	m = press(t, m, "ctrl+k", "v", "v")
	m = openFile(t, m, dir, "b.go")
	m.cur = buffer.Pos{Line: 1, Col: 5}

	leftW, _ := m.splitPaneWidths(m.totalEditorWidth())
	rightPaneStart := m.treeWidth() + 1 + leftW + 1
	wantCol := rightPaneStart + m.gutterWidth() + 5

	t.Run("hover box", func(t *testing.T) {
		mm := m
		mm.hover = &hoverBox{tab: mm.tab, version: mm.buf.Version, parts: []lsp.HoverPart{{Kind: "plaintext", Value: "func world()"}}}
		_, col, ok := lineWith(mm, "┌")
		if !ok || col != wantCol {
			t.Fatalf("hover box col = %d (ok=%v), want %d:\n%s", col, ok, wantCol, viewText(mm))
		}
	})

	t.Run("signature box", func(t *testing.T) {
		mm := m
		mm.sig = &signatureBox{
			tab:  mm.tab,
			line: 1,
			help: lsp.SignatureHelp{Signatures: []lsp.SignatureInfo{{Label: "world()"}}},
		}
		_, col, ok := lineWith(mm, "┌")
		if !ok || col != wantCol {
			t.Fatalf("signature box col = %d (ok=%v), want %d:\n%s", col, ok, wantCol, viewText(mm))
		}
	})

	t.Run("rename box", func(t *testing.T) {
		mm := m
		mm.rename = &renameBox{text: []rune("world"), cur: 5}
		_, col, ok := lineWith(mm, "┌")
		if !ok || col != wantCol {
			t.Fatalf("rename box col = %d (ok=%v), want %d:\n%s", col, ok, wantCol, viewText(mm))
		}
	})

	t.Run("pick list", func(t *testing.T) {
		mm := m
		mm.pick = &pickList{title: "Definitions", items: []pickItem{{label: "b.go:2", code: "func world()"}}}
		_, col, ok := lineWith(mm, "┌")
		if !ok || col != wantCol {
			t.Fatalf("pick list col = %d (ok=%v), want %d:\n%s", col, ok, wantCol, viewText(mm))
		}
	})

	t.Run("code actions", func(t *testing.T) {
		mm := m
		mm.actions = &actionMenu{items: []actionItem{{action: lsp.CodeAction{Title: "Quick fix"}}}}
		_, col, ok := lineWith(mm, "┌")
		if !ok || col != wantCol {
			t.Fatalf("code actions col = %d (ok=%v), want %d:\n%s", col, ok, wantCol, viewText(mm))
		}
	})
}
