package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestWhichKeySubmenusAndDeclutteredRoot(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"README.md": "# Hello\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 28})
	m = openFile(t, m, dir, "README.md")

	// Root Ctrl+K shows daily drivers + sub-menus, without cluttering with hidden entries.
	m = press(t, m, "ctrl+k")
	if !m.chordArmed || m.chordGroup != "" {
		t.Fatalf("expected root chord armed: armed=%v group=%q", m.chordArmed, m.chordGroup)
	}
	v := viewText(m)
	if !strings.Contains(v, "+LSP & Tools") || !strings.Contains(v, "+View & Splits") || !strings.Contains(v, "Go to Definition") {
		t.Fatalf("root Which-Key missing expected entries:\n%s", v)
	}
	if strings.Contains(v, "Next tab") || strings.Contains(v, "ARKAW keep-awake") ||
		strings.Contains(v, "Git workspace") || strings.Contains(v, "Agents & Terminals") {
		t.Fatalf("root Which-Key should omit hidden/sub-menu and workspace-switch entries:\n%s", v)
	}

	// Pressing 'l' opens the +LSP & Tools sub-menu.
	m = press(t, m, "l")
	if !m.chordArmed || m.chordGroup != "l" {
		t.Fatalf("expected 'l' sub-menu armed: armed=%v group=%q", m.chordArmed, m.chordGroup)
	}
	lv := viewText(m)
	if !strings.Contains(lv, "Ctrl+K l — LSP & Tools") || !strings.Contains(lv, "Restart LSPs") || !strings.Contains(lv, "Select formatter") || !strings.Contains(lv, "Select linter") {
		t.Fatalf("LSP sub-menu missing expected entries:\n%s", lv)
	}

	// Backspace returns to the root Ctrl+K menu.
	m = press(t, m, "backspace")
	if !m.chordArmed || m.chordGroup != "" {
		t.Fatalf("expected backspace to return to root menu: armed=%v group=%q", m.chordArmed, m.chordGroup)
	}

	// Ctrl+K v m toggles Markdown preview via the +View & Splits sub-menu.
	m = press(t, m, "v")
	if !m.chordArmed || m.chordGroup != "v" {
		t.Fatalf("expected 'v' sub-menu armed: armed=%v group=%q", m.chordArmed, m.chordGroup)
	}
	m = press(t, m, "m")
	if m.chordArmed || !m.tab.mdPreview {
		t.Fatalf("expected Ctrl+K v m to activate markdown preview: armed=%v md=%v", m.chordArmed, m.tab.mdPreview)
	}
}

func TestQuitWithUnsavedChangesShowsPopup(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "package a\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 64, Height: 24})
	m = openFile(t, m, dir, "a.go")
	m = typeText(t, m, "// edit\n")

	m = press(t, m, "ctrl+q")
	if !m.quitArmed {
		t.Fatal("expected quitArmed on Ctrl+Q with dirty buffer")
	}
	v := viewText(m)
	if !strings.Contains(v, "Unsaved Changes") || !strings.Contains(v, "Quit without saving") {
		t.Fatalf("expected centered quit confirmation popup:\n%s", v)
	}
	// Confirmation commands must not be duplicated in the modal footer or bottom status bar.
	if strings.Contains(v, "Ctrl+Q quit · Ctrl+S save") || strings.Contains(v, "Ctrl+Q again to quit") {
		t.Fatalf("confirmation popup should not repeat commands in footer or status bar:\n%s", v)
	}

	// Esc cancels cleanly.
	m = press(t, m, "esc")
	if m.quitArmed {
		t.Fatal("expected Esc to clear quitArmed")
	}

	// Also renders consistently in Git and Agents workspaces and Esc stays in workspace.
	m = press(t, m, "alt+2", "ctrl+q")
	if !m.quitArmed || m.workspace != wsGit {
		t.Fatalf("expected quitArmed in wsGit: armed=%v ws=%v", m.quitArmed, m.workspace)
	}
	if gv := viewText(m); !strings.Contains(gv, "Unsaved Changes") || !strings.Contains(gv, "Quit without saving") {
		t.Fatalf("expected quit confirmation popup in Git workspace:\n%s", gv)
	}
	m = press(t, m, "esc")
	if m.quitArmed || m.workspace != wsGit {
		t.Fatalf("expected Esc to clear quitArmed and remain in wsGit: armed=%v ws=%v", m.quitArmed, m.workspace)
	}

	m = press(t, m, "alt+3", "ctrl+q")
	if !m.quitArmed || m.workspace != wsAgents {
		t.Fatalf("expected quitArmed in wsAgents: armed=%v ws=%v", m.quitArmed, m.workspace)
	}
	if av := viewText(m); !strings.Contains(av, "Unsaved Changes") || !strings.Contains(av, "Quit without saving") {
		t.Fatalf("expected quit confirmation popup in Agents workspace:\n%s", av)
	}
	m = press(t, m, "esc")
	if m.quitArmed || m.workspace != wsAgents {
		t.Fatalf("expected Esc to clear quitArmed and remain in wsAgents: armed=%v ws=%v", m.quitArmed, m.workspace)
	}
}
