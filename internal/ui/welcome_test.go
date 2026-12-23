package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
)

func setupWelcomeTest(t *testing.T) (Model, string, string, string) {
	t.Helper()
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	ws := t.TempDir()
	proj := filepath.Join(ws, "my-app")
	cwd := filepath.Join(ws, "current")
	file := filepath.Join(proj, "main.go")
	for _, d := range []string{proj, cwd} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(file, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := config.RecordProjectIn(cfgDir, proj); err != nil {
		t.Fatal(err)
	}
	if err := config.RecordFileIn(cfgDir, file); err != nil {
		t.Fatal(err)
	}

	m, err := NewWelcomeModel(cwd, "v0.3.0")
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m = update(t, m, tea.WindowSizeMsg{Width: 90, Height: 26})
	return m, proj, file, cwd
}

func TestWelcomeScreenRendersRecentsAndOpensProjectViaHotkey(t *testing.T) {
	m, proj, _, _ := setupWelcomeTest(t)
	v := viewText(m)
	if (!strings.Contains(v, "Mango Editor") && !strings.Contains(v, "E D I T O R")) || !strings.Contains(v, "v0.3.0") {
		t.Fatalf("missing header/version:\n%s", v)
	}
	if !strings.Contains(v, "Recent Projects") || !strings.Contains(v, "my-app") {
		t.Fatalf("missing recent project:\n%s", v)
	}
	if !strings.Contains(v, "Recent Files") || !strings.Contains(v, "main.go") {
		t.Fatalf("missing recent file:\n%s", v)
	}

	// Pressing '1' opens the first recent project.
	m = press(t, m, "1")
	if m.welcome != nil {
		t.Fatal("expected welcome screen to close after opening project")
	}
	if m.root != proj {
		t.Fatalf("root = %q, want %q", m.root, proj)
	}
}

func TestWelcomeScreenOpensRecentFileAndCwdAndHelp(t *testing.T) {
	// '2' opens the recent file (and sets its parent dir as workspace root).
	m, proj, file, _ := setupWelcomeTest(t)
	m = press(t, m, "2")
	if m.welcome != nil {
		t.Fatal("welcome should close")
	}
	if m.root != proj || m.buf == nil || m.buf.Path != file {
		t.Fatalf("got root=%q buf=%v, want root=%q file=%q", m.root, m.buf, proj, file)
	}

	// '.' opens current working directory.
	m2, _, _, cwd := setupWelcomeTest(t)
	m2 = press(t, m2, ".")
	if m2.welcome != nil || m2.root != cwd {
		t.Fatalf("'.' opened root=%q welcome=%v, want %q", m2.root, m2.welcome, cwd)
	}

	// '?' opens shortcuts help modal and any key closes it back to welcome.
	m3, _, _, _ := setupWelcomeTest(t)
	m3 = press(t, m3, "?")
	if !m3.helpOpen || !strings.Contains(viewText(m3), "Keyboard Shortcuts") {
		t.Fatalf("expected help modal on welcome screen")
	}
	m3 = press(t, m3, "esc")
	if m3.helpOpen || m3.welcome == nil {
		t.Fatalf("expected esc to return to welcome screen")
	}
}

func TestOpenFileAtLine(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "one\ntwo\nthree\n"})
	if err := m.OpenFileAtLine(filepath.Join(dir, "a.go"), 3); err != nil {
		t.Fatal(err)
	}
	if m.cur != (buffer.Pos{Line: 2, Col: 0}) {
		t.Fatalf("cur = %+v, want {2 0}", m.cur)
	}
}

func TestWelcomeScreenBannerAndThemeToggle(t *testing.T) {
	m, _, _, _ := setupWelcomeTest(t)
	v := viewText(m)
	// Typographic MANGO banner should render with crisp Unicode block/bevel art.
	if !strings.Contains(v, "███╗") || !strings.Contains(v, "E D I T O R") {
		t.Fatalf("expected typographic MANGO banner on welcome screen:\n%s", v)
	}

	// Pressing 't' opens the Theme Selector directly on the Welcome Screen.
	m = press(t, m, "t")
	if m.themePick == nil {
		t.Fatal("expected theme picker to open from welcome screen")
	}
	m = press(t, m, "down", "enter")
	if m.themePick != nil {
		t.Fatal("theme picker should close on enter")
	}
	if m.welcome == nil {
		t.Fatal("should remain on welcome screen after picking theme")
	}
	// Restore default theme for subsequent tests.
	m = press(t, m, "t", "up", "enter")
}

func TestWelcomeRowAlignment(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {90, 26}, {100, 30}, {120, 36}, {160, 40}} {
		m, _, _, _ := setupWelcomeTest(t)
		m = update(t, m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		raw := m.View().Content
		lines := strings.Split(raw, "\n")
		plainLines := strings.Split(viewText(m), "\n")
		if len(lines) != sz[1] {
			t.Errorf("%dx%d: got %d lines, want %d", sz[0], sz[1], len(lines), sz[1])
		}
		for i, plain := range plainLines {
			if strings.Contains(plain, "[38;") || strings.Contains(plain, "[48;") || strings.Contains(plain, "[0m") || strings.Contains(plain, "[m") {
				t.Errorf("%dx%d row %d leaked raw ANSI text: %q", sz[0], sz[1], i, plain)
			}
			if w := len([]rune(plain)); w != sz[0] {
				t.Errorf("%dx%d row %d rune-width=%d want %d: %q", sz[0], sz[1], i, w, sz[0], plain)
			}
		}
	}
}
