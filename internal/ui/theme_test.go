package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/highlight"
	"github.com/MarkVarga/mango-editor/internal/theme"
)

func TestThemePickerLivePreviewApplyPersistAndCancel(t *testing.T) {
	cfgDir := t.TempDir()
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\nfunc main() {}\n"})
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m.recordState = true
	m = openFile(t, m, dir, "main.go")

	// Starts on default dark theme.
	if activeTheme.Name != theme.MangoMidnightDusk.Name {
		t.Fatalf("initial theme = %q, want %q", activeTheme.Name, theme.MangoMidnightDusk.Name)
	}

	// Ctrl+K t opens the Theme Selector modal.
	m = press(t, m, "ctrl+k", "t")
	if m.themePick == nil {
		t.Fatal("expected theme picker modal open")
	}
	v := viewText(m)
	if !strings.Contains(v, "Select Theme") || !strings.Contains(v, "Mango Midnight Dusk") || !strings.Contains(v, "Mango Sunlit Parchment") {
		t.Fatalf("theme picker view missing entries:\n%s", v)
	}

	// Pressing Down live-previews Sunlit Parchment (Light) in both UI and Chroma.
	m = press(t, m, "down")
	if activeTheme.Name != theme.MangoSunlitParchment.Name || highlight.StyleName() != theme.MangoSunlitParchment.Name {
		t.Fatalf("live preview failed: theme=%q chroma=%q", activeTheme.Name, highlight.StyleName())
	}

	// Pressing Esc reverts to Midnight Dusk without saving.
	m = press(t, m, "esc")
	if m.themePick != nil {
		t.Fatal("esc should close theme picker")
	}
	if activeTheme.Name != theme.MangoMidnightDusk.Name {
		t.Fatalf("esc did not revert theme: got %q", activeTheme.Name)
	}

	// Open again, move to Sunlit Parchment, press Enter -> applies and persists to config.json.
	m = press(t, m, "ctrl+k", "t", "down", "enter")
	if m.themePick != nil {
		t.Fatal("enter should close theme picker")
	}
	if activeTheme.Name != theme.MangoSunlitParchment.Name || m.cfg.Theme != theme.MangoSunlitParchment.Name {
		t.Fatalf("theme not applied: active=%q cfg=%q", activeTheme.Name, m.cfg.Theme)
	}
	saved, err := config.LoadFrom(cfgDir)
	if err != nil || saved.Theme != theme.MangoSunlitParchment.Name {
		t.Fatalf("saved config = %+v err=%v", saved, err)
	}

	// Restore default theme so subsequent tests start cleanly.
	applyTheme(theme.Default())
}

func TestWhichKeyListsSelectTheme(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"main.go": "package main\n"})
	m = press(t, m, "ctrl+k")
	if !strings.Contains(viewText(m), "Select theme") {
		t.Fatalf("Which-Key popup missing Select theme:\n%s", viewText(m))
	}
}

func TestToggleFileTreeVisibilityAndConfigOptions(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n"})
	m = openFile(t, m, dir, "main.go")
	if !m.treeVisible || m.treeWidth() == 0 {
		t.Fatalf("expected file tree visible initially")
	}

	// Ctrl+K v b hides the file tree so editor gets full terminal width.
	m = press(t, m, "ctrl+k", "v", "b")
	if m.treeVisible || m.treeWidth() != 0 || m.editorWidth() != m.width {
		t.Fatalf("expected tree hidden: visible=%v treeW=%d editorW=%d width=%d", m.treeVisible, m.treeWidth(), m.editorWidth(), m.width)
	}

	// Ctrl+K b while hidden automatically reveals and focuses the tree.
	m = press(t, m, "ctrl+k", "b")
	if !m.treeVisible || m.focus != focusTree {
		t.Fatalf("expected Ctrl+K b to reveal & focus tree: visible=%v focus=%v", m.treeVisible, m.focus)
	}

	// Ctrl+K v b while focused on tree hides it and moves focus to editor.
	m = press(t, m, "ctrl+k", "v", "b")
	if m.treeVisible || m.focus != focusEditor {
		t.Fatalf("expected hide to move focus to editor: visible=%v focus=%v", m.treeVisible, m.focus)
	}

	// ShowLineNumbers=false shrinks gutter to 2 cells.
	m.cfg.ShowLineNumbers = false
	if m.gutterWidth() != 2 {
		t.Fatalf("gutterWidth = %d, want 2 when ShowLineNumbers=false", m.gutterWidth())
	}
}

func TestThemePickerScrollsAndAppliesScientificThemes(t *testing.T) {
	cfgDir := t.TempDir()
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\nfunc main() {}\n"})
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m.recordState = true
	m = openFile(t, m, dir, "main.go")
	m.width = 90
	m.height = 14 // shorter than 12 themes + chrome -> exercises viewport scrolling

	m = press(t, m, "ctrl+k", "t")
	if m.themePick == nil {
		t.Fatal("expected theme picker open")
	}
	// Jump to the bottom (Mango Optic Daylight) with 'end' and verify description + scrolling.
	m = press(t, m, "end")
	if activeTheme.Name != theme.MangoOpticDaylight.Name || highlight.StyleName() != theme.MangoOpticDaylight.Name {
		t.Fatalf("after end: theme=%q chroma=%q, want %q", activeTheme.Name, highlight.StyleName(), theme.MangoOpticDaylight.Name)
	}
	v := viewText(m)
	if !strings.Contains(v, "Mango Optic Daylight") || !strings.Contains(v, "Hybrid: OKLCH iso-luminant") {
		t.Fatalf("theme picker missing scrolled item or description:\n%s", v)
	}

	// Apply and verify persistence to config.json.
	m = press(t, m, "enter")
	saved, err := config.LoadFrom(cfgDir)
	if err != nil || saved.Theme != theme.MangoOpticDaylight.Name {
		t.Fatalf("saved config = %+v err=%v", saved, err)
	}

	// Restore default theme so subsequent tests start cleanly.
	applyTheme(theme.Default())
}

func TestThemePickerMouseWheelClickAndMarkdownCacheInvalidation(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"README.md": "# Title\n\n```go\nfunc main() {}\n```\n",
	})
	m = openFile(t, m, dir, "README.md")
	m.width = 90
	m.height = 14

	// Enable Markdown preview and populate mdCache under the default dark theme.
	m = press(t, m, "ctrl+k", "v", "m")
	_ = m.View()
	if m.tab.mdCache == nil {
		t.Fatal("expected mdCache populated in markdown preview")
	}
	darkRendered := strings.Join(m.tab.mdCache, "\n")

	// Open theme picker on short screen -> should show downward overflow indicator ▼.
	m = press(t, m, "ctrl+k", "t")
	if v := viewText(m); !strings.Contains(v, "▼") {
		t.Fatalf("expected scroll overflow indicator ▼ in short theme picker:\n%s", v)
	}

	// Mouse wheel down advances selection and live-previews Sunlit Parchment (light),
	// invalidating mdCache so fenced code blocks re-render with the new theme!
	m = update(t, m, tea.MouseWheelMsg{X: 45, Y: 7, Button: tea.MouseWheelDown})
	if activeTheme.Name != theme.MangoSunlitParchment.Name {
		t.Fatalf("after wheel down: theme=%q, want %q", activeTheme.Name, theme.MangoSunlitParchment.Name)
	}
	if m.tab.mdCache != nil {
		t.Fatal("expected mdCache invalidated on theme switch")
	}
	_ = m.View()
	lightRendered := strings.Join(m.tab.mdCache, "\n")
	if lightRendered == darkRendered {
		t.Fatal("expected markdown preview fenced code block ANSI colors to update on theme switch")
	}

	// Click on the currently selected row applies and closes the picker.
	lay, ok := m.themePickerLayout(m.bodyHeight(), m.width)
	if !ok {
		t.Fatal("expected valid theme picker layout")
	}
	clickY := m.workspaceBarHeight() + lay.startRow + 1 + (m.themePick.sel - lay.top)
	m = update(t, m, tea.MouseClickMsg{X: lay.col + 4, Y: clickY, Button: tea.MouseLeft})
	if m.themePick != nil {
		t.Fatal("expected clicking already-selected theme row to apply and close picker")
	}
	if activeTheme.Name != theme.MangoSunlitParchment.Name {
		t.Fatalf("after click apply: theme=%q", activeTheme.Name)
	}

	// Reopen, wheel down to preview another theme, then click outside modal -> reverts.
	m = press(t, m, "ctrl+k", "t")
	m = update(t, m, tea.MouseWheelMsg{X: 45, Y: 7, Button: tea.MouseWheelDown})
	if activeTheme.Name == theme.MangoSunlitParchment.Name {
		t.Fatal("expected wheel down to preview next theme")
	}
	m = update(t, m, tea.MouseClickMsg{X: 0, Y: 1, Button: tea.MouseLeft})
	if m.themePick != nil || activeTheme.Name != theme.MangoSunlitParchment.Name {
		t.Fatalf("click outside should cancel and revert: open=%v theme=%q", m.themePick != nil, activeTheme.Name)
	}

	// Restore default theme so subsequent tests start cleanly.
	applyTheme(theme.Default())
}
