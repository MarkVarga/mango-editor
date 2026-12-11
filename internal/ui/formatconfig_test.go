package ui

import (
	"os/exec"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/config"
)

func TestFormatPickerRecommendedAndCustomPersistence(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"app.py": "x=1\n"})
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m = openFile(t, m, dir, "app.py")

	// Open formatter picker via Ctrl+K F.
	m = press(t, m, "ctrl+k", "l", "f")
	if m.fmtPick == nil {
		t.Fatal("expected Ctrl+K F to open formatter picker")
	}
	if m.fmtPick.ext != ".py" {
		t.Fatalf("ext = %q, want .py", m.fmtPick.ext)
	}
	if len(m.fmtPick.shown) < 2 || !m.fmtPick.shown[0].recommended || m.fmtPick.shown[0].cfg.Name != "ruff" {
		t.Fatalf("expected ruff recommended first for .py, got %+v", m.fmtPick.shown[0])
	}
	v := viewText(m)
	if !strings.Contains(v, "Select Formatter for .py") || !strings.Contains(v, "ruff") {
		t.Fatalf("picker view missing expected content:\n%s", v)
	}

	// Esc closes cleanly.
	m = press(t, m, "esc")
	if m.fmtPick != nil {
		t.Fatal("expected esc to close formatter picker")
	}
}

func TestExternalFormatterRunsPersistsAndUndoes(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not on PATH")
	}
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\nfunc main(){println(1)}\n"})
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m = openFile(t, m, dir, "main.go")

	// Select gofmt via Ctrl+K F -> Enter (gofmt is recommended first for .go).
	m = press(t, m, "ctrl+k", "l", "f")
	if m.fmtPick == nil || m.fmtPick.shown[0].cfg.Command != "gofmt" {
		t.Fatalf("expected gofmt first for .go, got %+v", m.fmtPick)
	}
	next, cmd := m.Update(key("enter"))
	m = next.(Model)
	if m.fmtPick != nil {
		t.Fatal("expected picker closed after Enter")
	}

	// Persisted to config.json.
	saved, err := config.LoadFrom(cfgDir)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if fc, ok := saved.CustomFormatters[".go"]; !ok || fc.Command != "gofmt" {
		t.Fatalf("persisted CustomFormatters = %+v", saved.CustomFormatters)
	}

	// Pump async gofmt execution and verify buffer is formatted.
	m = pumpUntil(t, m, cmd, func(m Model) bool {
		return m.status == "formatted"
	})
	want := "package main\n\nfunc main() { println(1) }\n"
	if got := m.buf.Text(); got != want {
		t.Fatalf("formatted buffer = %q, want %q", got, want)
	}

	// Single Ctrl+Z undoes the external formatting cleanly.
	m = press(t, m, "ctrl+z")
	if got := m.buf.Text(); got != "package main\nfunc main(){println(1)}\n" {
		t.Fatalf("after undo = %q", got)
	}

	// Selecting "LSP (default)" clears the custom formatter from config.json.
	m = press(t, m, "ctrl+k", "l", "f")
	m = typeText(t, m, "LSP")
	m = press(t, m, "enter")
	saved, err = config.LoadFrom(cfgDir)
	if err != nil {
		t.Fatalf("LoadFrom after reset: %v", err)
	}
	if _, exists := saved.CustomFormatters[".go"]; exists {
		t.Fatalf("expected .go formatter cleared, got %+v", saved.CustomFormatters)
	}
}

func TestFormatterAutoInstallsViaMasonAndFormats(t *testing.T) {
	gofmtPath, err := exec.LookPath("gofmt")
	if err != nil {
		t.Skip("gofmt not on PATH")
	}
	m, dir := newTestModel(t, map[string]string{"app.py": "package main\nfunc main(){println(1)}\n"})
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)
	f := &fakeServerInstaller{exe: gofmtPath}
	withInstaller(t, m, f, "")
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m = openFile(t, m, dir, "app.py")

	// Open Ctrl+K F on .py: ruff should show [install] badge when not on PATH.
	m = press(t, m, "ctrl+k", "l", "f")
	if m.fmtPick == nil || m.fmtPick.shown[0].cfg.Mason != "ruff" {
		t.Fatalf("expected ruff with Mason recipe first, got %+v", m.fmtPick)
	}
	// Clear ruff's Args so fake gofmt binary formats stdin directly.
	m.fmtPick.shown[0].cfg.Args = nil
	// Force Command to a non-existent binary name so PATH lookup misses and Mason installs it.
	m.fmtPick.shown[0].cfg.Command = "nonexistent-ruff-for-test"

	next, cmd := m.Update(key("enter"))
	m = next.(Model)
	if !strings.Contains(m.status, "installing ruff") {
		t.Fatalf("status = %q, want installing ruff", m.status)
	}

	// Pump install -> auto-format -> formatted.
	m = pumpUntil(t, m, cmd, func(m Model) bool {
		return m.status == "formatted"
	})
	if len(f.calls) != 1 || f.calls[0] != "ruff" {
		t.Fatalf("installer calls = %v, want [ruff]", f.calls)
	}
	if want := "package main\n\nfunc main() { println(1) }\n"; m.buf.Text() != want {
		t.Fatalf("formatted = %q, want %q", m.buf.Text(), want)
	}
}
