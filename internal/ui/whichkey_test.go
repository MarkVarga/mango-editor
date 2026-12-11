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
	if strings.Contains(v, "Next tab") || strings.Contains(v, "ARKAW keep-awake") {
		t.Fatalf("root Which-Key should omit hidden/sub-menu entries:\n%s", v)
	}

	// Pressing 'l' opens the +LSP & Tools sub-menu.
	m = press(t, m, "l")
	if !m.chordArmed || m.chordGroup != "l" {
		t.Fatalf("expected 'l' sub-menu armed: armed=%v group=%q", m.chordArmed, m.chordGroup)
	}
	lv := viewText(m)
	if !strings.Contains(lv, "Ctrl+K l — LSP & Tools") || !strings.Contains(lv, "Restart LSPs") || !strings.Contains(lv, "Select formatter") {
		t.Fatalf("LSP sub-menu missing expected entries:\n%s", lv)
	}

	// Backspace returns to the root Ctrl+K menu.
	m = press(t, m, "backspace")
	if !m.chordArmed || m.chordGroup != "" {
		t.Fatalf("expected backspace to return to root menu: armed=%v group=%q", m.chordArmed, m.chordGroup)
	}

	// Ctrl+K V m toggles Markdown preview via the +View & Splits sub-menu.
	m = press(t, m, "V")
	if !m.chordArmed || m.chordGroup != "V" {
		t.Fatalf("expected 'V' sub-menu armed: armed=%v group=%q", m.chordArmed, m.chordGroup)
	}
	m = press(t, m, "m")
	if m.chordArmed || !m.tab.mdPreview {
		t.Fatalf("expected Ctrl+K V m to activate markdown preview: armed=%v md=%v", m.chordArmed, m.tab.mdPreview)
	}
}
