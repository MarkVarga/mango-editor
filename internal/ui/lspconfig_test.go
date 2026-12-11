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

func TestNoLSPPromptsConfigureModal(t *testing.T) {
	t.Setenv("MANGO_CONFIG_DIR", t.TempDir())
	t.Cleanup(func() { lsp.SetCustomServers(nil) })

	m, dir := newTestModel(t, map[string]string{"Cargo.toml": "[package]\nname = \"x\"\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m = openFile(t, m, dir, "Cargo.toml")

	// Triggering Go to Definition on an unconfigured extension sets status and opens the popup.
	m = press(t, m, "ctrl+k", "d")
	if m.status != "no language server for this file" {
		t.Fatalf("status = %q", m.status)
	}
	if m.lspCfg == nil {
		t.Fatal("expected LSP configure modal to open")
	}
	if m.lspCfg.ext != ".toml" {
		t.Fatalf("ext = %q, want .toml", m.lspCfg.ext)
	}
	// Recommended server (taplo) should be sorted first for .toml.
	if len(m.lspCfg.shown) == 0 || m.lspCfg.shown[0].spec.Name != "taplo" || !m.lspCfg.shown[0].recommended {
		t.Fatalf("expected taplo recommended first, got %+v", m.lspCfg.shown[0])
	}
	v := viewText(m)
	if !strings.Contains(v, "Configure LSP for .toml") || !strings.Contains(v, "taplo") {
		t.Fatalf("modal view missing expected text:\n%s", v)
	}

	// Esc closes cleanly.
	m = press(t, m, "esc")
	if m.lspCfg != nil {
		t.Fatal("expected esc to close LSP config modal")
	}
}

func TestLSPConfigPersistsAndStartsCustomServer(t *testing.T) {
	t.Cleanup(func() { lsp.SetCustomServers(nil) })

	m, dir := newTestModel(t, map[string]string{"hello.custom": "hello world\n"})
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	t.Setenv(lsptest.EnvVar, "ok")
	m.lsp.resolve = func(lsp.ServerSpec) (string, error) { return os.Args[0], nil }
	t.Cleanup(m.lsp.shutdownAll)

	m = openFile(t, m, dir, "hello.custom")
	// Open via Ctrl+K l c.
	m = press(t, m, "ctrl+k", "l", "c")
	if m.lspCfg == nil {
		t.Fatal("expected Ctrl+K L to open LSP config modal")
	}

	// Type a custom command and press Enter.
	m = typeText(t, m, "my-custom-lsp --stdio")
	next, cmd := m.Update(key("enter"))
	m = next.(Model)
	if m.lspCfg != nil {
		t.Fatal("expected modal closed after Enter")
	}

	// Mapping is registered in lsp registry.
	spec, ok := lsp.ForFile("hello.custom")
	if !ok || spec.Command != "my-custom-lsp" || len(spec.Args) != 1 || spec.Args[0] != "--stdio" {
		t.Fatalf("registered spec = %+v (ok=%v)", spec, ok)
	}

	// Mapping is persisted in config.json.
	saved, err := config.LoadFrom(cfgDir)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	persisted, ok := saved.CustomLSPs[".custom"]
	if !ok || persisted.Command != "my-custom-lsp" {
		t.Fatalf("persisted CustomLSPs = %+v", saved.CustomLSPs)
	}

	// Server starts and delivers diagnostics for the open tab.
	m = pumpUntil(t, m, cmd, func(m Model) bool {
		return m.lsp.clients["my-custom-lsp"] != nil && len(m.diagnosticsAt(0)) > 0
	})
}

func TestMissingServerShowsInstallPopupOnNarrowScreen(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"app.py": "x = 1\n"})
	withInstaller(t, m, &fakeServerInstaller{}, "")
	m, cmd := openViaTree(t, m, "app.py")
	m = runCmds(t, m, cmd, 0)
	// Narrow tablet-width terminal (64 cols).
	m = update(t, m, tea.WindowSizeMsg{Width: 64, Height: 24})
	v := viewText(m)
	if !strings.Contains(v, "Language Server Not Installed") || !strings.Contains(v, "pyright") || !strings.Contains(v, "Ctrl+K l c") {
		t.Fatalf("narrow-screen install popup missing expected content:\n%s", v)
	}
}
