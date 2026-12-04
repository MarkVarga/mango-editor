package ui

import (
	"strings"
	"testing"

	"mango-editor/internal/config"
	"mango-editor/internal/highlight"
	"mango-editor/internal/theme"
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
