package ui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
)

func TestLinterPickerRecommendedActiveAndEsc(t *testing.T) {
	t.Cleanup(func() { lsp.SetCustomLinters(nil) })
	m, dir := newTestModel(t, map[string]string{
		"app.py":   "x = 1\n",
		"index.ts": "const x = 1;\n",
	})
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m = openFile(t, m, dir, "app.py")

	// Open linter picker via Ctrl+K l l on .py -> ruff should be recommended first.
	m = press(t, m, "ctrl+k", "l", "l")
	if m.lintPick == nil {
		t.Fatal("expected Ctrl+K l l to open linter picker")
	}
	if m.lintPick.ext != ".py" {
		t.Fatalf("ext = %q, want .py", m.lintPick.ext)
	}
	if len(m.lintPick.shown) < 2 || !m.lintPick.shown[0].recommended || m.lintPick.shown[0].spec.Name != "ruff" {
		t.Fatalf("expected ruff recommended first for .py, got %+v", m.lintPick.shown[0])
	}
	v := viewText(m)
	if !strings.Contains(v, "Select Linter for .py") || !strings.Contains(v, "ruff") {
		t.Fatalf("picker view missing expected content:\n%s", v)
	}

	// Esc closes cleanly.
	m = press(t, m, "esc")
	if m.lintPick != nil {
		t.Fatal("expected esc to close linter picker")
	}

	// Open on .ts -> built-in eslint should be recommended and active first.
	m = openFile(t, m, dir, "index.ts")
	m = press(t, m, "ctrl+k", "l", "l")
	if m.lintPick == nil || len(m.lintPick.shown) == 0 {
		t.Fatal("expected linter picker open for .ts")
	}
	first := m.lintPick.shown[0]
	if first.spec.Name != "vscode-eslint-language-server" || !first.recommended || !first.active {
		t.Fatalf("expected eslint recommended+active first for .ts, got %+v", first)
	}
}

func TestLinterPickerSelectDisableAndClearOldDiagnostics(t *testing.T) {
	t.Cleanup(func() { lsp.SetCustomLinters(nil) })
	m, dir := newTestModel(t, map[string]string{"index.ts": "const x = 1;\n"})
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	t.Setenv(lsptest.EnvVar, "ok")
	m.lsp.resolve = func(lsp.ServerSpec) (string, error) { return os.Args[0], nil }
	t.Cleanup(m.lsp.shutdownAll)

	m = openFile(t, m, dir, "index.ts")

	// Seed a diagnostic from the default eslint linter and verify it's present.
	m.lsp.setDiagnostics("vscode-eslint-language-server", m.bufKey, []lsp.Diagnostic{
		{Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}}, Severity: lsp.SeverityWarning, Message: "eslint warning"},
	})
	if len(m.diagnosticsAt(0)) != 1 {
		t.Fatalf("expected seeded eslint diagnostic, got %+v", m.diagnosticsAt(0))
	}

	// Switch .ts linter to biome via Ctrl+K l l -> type "biome" -> Enter.
	m = press(t, m, "ctrl+k", "l", "l")
	m = typeText(t, m, "biome")
	next, cmd := m.Update(key("enter"))
	m = next.(Model)
	if m.lintPick != nil {
		t.Fatal("expected picker closed after Enter")
	}

	// Old eslint diagnostics were cleared immediately.
	if bySrv := m.lsp.diagsByServer[m.bufKey]; bySrv["vscode-eslint-language-server"] != nil {
		t.Fatalf("expected old eslint diagnostics cleared, got %+v", bySrv)
	}

	// Persisted to config.json and registered in lsp registry.
	saved, err := config.LoadFrom(cfgDir)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if lc, ok := saved.CustomLinters[".ts"]; !ok || lc.Command != "biome" {
		t.Fatalf("persisted CustomLinters = %+v", saved.CustomLinters)
	}
	specs := lsp.ServersForFile("index.ts")
	if len(specs) != 2 || specs[1].Name != "biome" {
		t.Fatalf("ServersForFile(index.ts) = %+v", specs)
	}

	// New biome linter starts and delivers diagnostics.
	m = pumpUntil(t, m, cmd, func(m Model) bool {
		return m.lsp.clients["biome"] != nil && len(m.diagnosticsAt(0)) > 0
	})

	// Selecting "None (disable)" disables the linter for .ts and clears biome diagnostics.
	m = press(t, m, "ctrl+k", "l", "l")
	m = typeText(t, m, "None")
	m = press(t, m, "enter")
	if _, ok := lsp.LinterForExt(".ts"); ok {
		t.Fatal("expected .ts linter disabled after selecting None")
	}
	if bySrv := m.lsp.diagsByServer[m.bufKey]; bySrv["biome"] != nil {
		t.Fatalf("expected biome diagnostics cleared after disabling, got %+v", bySrv)
	}
	saved, err = config.LoadFrom(cfgDir)
	if err != nil {
		t.Fatalf("LoadFrom after disable: %v", err)
	}
	if lc, ok := saved.CustomLinters[".ts"]; !ok || lc.Command != "none" {
		t.Fatalf("expected Command=none persisted for .ts, got %+v", saved.CustomLinters)
	}
}

func TestLinterPickerCustomCommandAndMasonInstall(t *testing.T) {
	t.Cleanup(func() { lsp.SetCustomLinters(nil) })
	m, dir := newTestModel(t, map[string]string{"app.py": "x = 1\n"})
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	t.Setenv(lsptest.EnvVar, "ok")
	f := &fakeServerInstaller{exe: os.Args[0]}
	withInstaller(t, m, f, "")
	t.Cleanup(m.lsp.shutdownAll)
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m = openFile(t, m, dir, "app.py")

	// Open Ctrl+K l l on .py -> ruff is recommended first and has Mason recipe.
	m = press(t, m, "ctrl+k", "l", "l")
	if m.lintPick == nil || m.lintPick.shown[0].spec.Mason != "ruff" {
		t.Fatalf("expected ruff with Mason recipe first, got %+v", m.lintPick)
	}
	// Force Command to miss PATH so Mason installs it.
	m.lintPick.shown[0].spec.Command = "nonexistent-ruff-for-test"

	next, cmd := m.Update(key("enter"))
	m = next.(Model)
	if !strings.Contains(m.status, "installing ruff") {
		t.Fatalf("status = %q, want installing ruff", m.status)
	}

	// Pump install -> server start -> diagnostics.
	m = pumpUntil(t, m, cmd, func(m Model) bool {
		return m.lsp.clients["ruff"] != nil && len(m.diagnosticsAt(0)) > 0
	})
	if len(f.calls) != 1 || f.calls[0] != "ruff" {
		t.Fatalf("installer calls = %v, want [ruff]", f.calls)
	}

	// Custom command entry via typing.
	m.lsp.resolve = func(lsp.ServerSpec) (string, error) { return os.Args[0], nil }
	m = press(t, m, "ctrl+k", "l", "l")
	m = typeText(t, m, "my-custom-linter --stdio")
	next, cmd = m.Update(key("enter"))
	m = next.(Model)
	spec, ok := lsp.LinterForExt(".py")
	if !ok || spec.Command != "my-custom-linter" || len(spec.Args) != 1 || spec.Args[0] != "--stdio" {
		t.Fatalf("custom linter = %+v (ok=%v)", spec, ok)
	}
	m = pumpUntil(t, m, cmd, func(m Model) bool {
		return m.lsp.clients["my-custom-linter"] != nil
	})
}

func TestPickersRelatedExtensionsScopeAndToggle(t *testing.T) {
	t.Cleanup(func() {
		lsp.SetCustomServers(nil)
		lsp.SetCustomLinters(nil)
	})

	m, dir := newTestModel(t, map[string]string{"index.ts": "const x = 1;\n"})
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m = openFile(t, m, dir, "index.ts")

	// Linter picker defaults to all related JS/TS extensions.
	m = press(t, m, "ctrl+k", "l", "l")
	if m.lintPick == nil || !m.lintPick.applyAll || len(m.lintPick.related) != 6 {
		t.Fatalf("expected applyAll=true with 6 related exts, got %+v", m.lintPick)
	}
	v := viewText(m)
	if !strings.Contains(v, ".tsx") || !strings.Contains(v, "Ctrl+A") {
		t.Fatalf("expected scope hint in modal view:\n%s", v)
	}
	m = typeText(t, m, "biome")
	m = press(t, m, "enter")

	saved, err := config.LoadFrom(cfgDir)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	for _, ext := range []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"} {
		if lc := saved.CustomLinters[ext]; lc.Command != "biome" {
			t.Fatalf("CustomLinters[%s] = %+v, want biome", ext, lc)
		}
	}

	// Toggle scope with Ctrl+A to ".ts only" and switch .ts back to eslint.
	m = press(t, m, "ctrl+k", "l", "l")
	m = press(t, m, "ctrl+a")
	if m.lintPick.applyAll {
		t.Fatal("expected Ctrl+A to toggle applyAll=false")
	}
	m = typeText(t, m, "eslint")
	m = press(t, m, "enter")

	saved, err = config.LoadFrom(cfgDir)
	if err != nil {
		t.Fatalf("LoadFrom after single-ext toggle: %v", err)
	}
	if saved.CustomLinters[".ts"].Name != "vscode-eslint-language-server" {
		t.Fatalf("CustomLinters[.ts] = %+v, want eslint", saved.CustomLinters[".ts"])
	}
	if saved.CustomLinters[".tsx"].Command != "biome" {
		t.Fatalf("CustomLinters[.tsx] = %+v, want biome untouched", saved.CustomLinters[".tsx"])
	}

	// Formatter picker applies to all related JS/TS extensions too.
	m = press(t, m, "ctrl+k", "l", "f")
	m = typeText(t, m, "biome")
	m = press(t, m, "enter")
	saved, err = config.LoadFrom(cfgDir)
	if err != nil {
		t.Fatalf("LoadFrom after formatter: %v", err)
	}
	for _, ext := range []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"} {
		if fc := saved.CustomFormatters[ext]; fc.Command != "biome" {
			t.Fatalf("CustomFormatters[%s] = %+v, want biome", ext, fc)
		}
	}

	// LSP picker applies to all related JS/TS extensions with per-ext languageId.
	m = press(t, m, "ctrl+k", "l", "c")
	m = typeText(t, m, "vtsls --stdio")
	m = press(t, m, "enter")
	saved, err = config.LoadFrom(cfgDir)
	if err != nil {
		t.Fatalf("LoadFrom after LSP: %v", err)
	}
	if saved.CustomLSPs[".ts"].LanguageID != "typescript" ||
		saved.CustomLSPs[".tsx"].LanguageID != "typescriptreact" ||
		saved.CustomLSPs[".js"].LanguageID != "javascript" ||
		saved.CustomLSPs[".jsx"].LanguageID != "javascriptreact" {
		t.Fatalf("CustomLSPs languageIds = %+v", saved.CustomLSPs)
	}
}
