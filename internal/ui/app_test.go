package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"vsgo/internal/lsp"
)

// newTestModel creates files (name -> content; a trailing "/" makes a dir)
// in a temp dir and returns a model sized 80x24.
func newTestModel(t *testing.T, files map[string]string) (Model, string) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			os.MkdirAll(p, 0o755)
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Hermetic by default: never start a real language server in tests.
	m.lsp.resolve = func(s lsp.ServerSpec) (string, error) {
		return "", fmt.Errorf("%w: %s (install: %s)", lsp.ErrNotInstalled, s.Name, s.InstallHint)
	}
	m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, dir
}

// update applies msg and runs any returned commands that finish quickly,
// feeding their messages back in (so async work completes in tests).
func update(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, cmd := m.Update(msg)
	m = next.(Model)
	return runCmds(t, m, cmd, 0)
}

func runCmds(t *testing.T, m Model, cmd tea.Cmd, depth int) Model {
	t.Helper()
	if cmd == nil || depth > 20 {
		return m
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case msg := <-ch:
		switch msg := msg.(type) {
		case nil, tea.QuitMsg:
			return m
		case tea.BatchMsg:
			for _, c := range msg {
				m = runCmds(t, m, c, depth+1)
			}
			return m
		default:
			next, c := m.Update(msg)
			return runCmds(t, next.(Model), c, depth+1)
		}
	case <-time.After(200 * time.Millisecond):
		return m // long-running (e.g. waiting for server output); not needed here
	}
}

func key(k tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: k} }
func runes(s string) tea.KeyMsg    { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func openFile(t *testing.T, m Model, dir, name string) Model {
	t.Helper()
	if err := m.OpenFile(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestOpenFileFromTree(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"z/": "", "a.go": "package a\n"})
	m = update(t, m, key(tea.KeyDown))
	m = update(t, m, key(tea.KeyEnter))
	if m.buf == nil || filepath.Base(m.buf.Path) != "a.go" {
		t.Fatalf("buffer = %+v", m.buf)
	}
	if m.focus != focusEditor {
		t.Fatal("focus should move to the editor")
	}
}

func TestTypeAndSave(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, runes("y"))
	m = update(t, m, key(tea.KeyCtrlS))
	got, _ := os.ReadFile(filepath.Join(dir, "a.go"))
	if string(got) != "yx" {
		t.Fatalf("disk = %q", got)
	}
	if !strings.Contains(m.status, "saved") {
		t.Fatalf("status = %q", m.status)
	}
}

func TestQuitNeedsSecondPressWhenDirty(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, runes("y"))
	next, cmd := m.Update(key(tea.KeyCtrlQ))
	m = next.(Model)
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("quit on first press with unsaved changes")
		}
	}
	if !strings.Contains(m.status, "unsaved") {
		t.Fatalf("status = %q", m.status)
	}
	_, cmd = m.Update(key(tea.KeyCtrlQ))
	if cmd == nil {
		t.Fatal("no quit on second press")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Fatal("second press should quit")
	}
}

func TestQuitImmediatelyWhenClean(t *testing.T) {
	m, _ := newTestModel(t, nil)
	_, cmd := m.Update(key(tea.KeyCtrlQ))
	if cmd == nil {
		t.Fatal("no cmd")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Fatal("should quit")
	}
}

func TestOpenRefusedWhenDirty(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x", "b.go": "y"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, runes("z"))
	if err := m.OpenFile(filepath.Join(dir, "b.go")); err == nil {
		t.Fatal("expected refusal")
	}
	if filepath.Base(m.buf.Path) != "a.go" || !strings.Contains(m.status, "save first") {
		t.Fatalf("path=%s status=%q", m.buf.Path, m.status)
	}
}

func TestBinaryFileNotOpened(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"bin.dat": "\x00\x01"})
	m.OpenFile(filepath.Join(dir, "bin.dat"))
	if m.buf != nil || !strings.Contains(m.status, "binary file") {
		t.Fatalf("buf=%v status=%q", m.buf, m.status)
	}
}

func TestCtrlBTogglesFocus(t *testing.T) {
	m, _ := newTestModel(t, nil)
	if m.focus != focusTree {
		t.Fatal("starts on tree")
	}
	m = update(t, m, key(tea.KeyCtrlB))
	if m.focus != focusEditor {
		t.Fatal("ctrl+b -> editor")
	}
	m = update(t, m, key(tea.KeyCtrlB))
	if m.focus != focusTree {
		t.Fatal("ctrl+b -> tree")
	}
}

func TestEditingKeys(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": "ab"})
	m = openFile(t, m, dir, "a.txt")
	m = update(t, m, key(tea.KeyEnd))
	m = update(t, m, key(tea.KeyEnter))
	m = update(t, m, key(tea.KeyTab))
	m = update(t, m, key(tea.KeySpace))
	m = update(t, m, runes("c"))
	m = update(t, m, key(tea.KeyBackspace))
	m = update(t, m, key(tea.KeyHome))
	m = update(t, m, key(tea.KeyUp))
	m = update(t, m, key(tea.KeyDelete))
	if got := m.buf.Text(); got != "b\n\t " {
		t.Fatalf("text = %q", got)
	}
}

func TestViewFitsWindow(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": strings.Repeat("x := 1\n", 100)})
	m = openFile(t, m, dir, "a.go")
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 24 {
		t.Fatalf("view has %d lines, want 24", len(lines))
	}
}

func TestAltGrCharactersAreTyped(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": ""})
	m = openFile(t, m, dir, "a.go")
	for _, r := range `{}[]\@#;$<>&` { // AltGr on a Hungarian keyboard reports Alt=true on Windows
		m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: true})
	}
	if got := m.buf.Text(); got != `{}[]\@#;$<>&` {
		t.Fatalf("text = %q", got)
	}
}

func TestAltLetterIsNotTyped(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": ""})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x"), Alt: true})
	if got := m.buf.Text(); got != "" {
		t.Fatalf("Alt+x typed %q", got)
	}
}

func TestNotUTF8FileNotOpened(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"legacy.txt": "\xf5r\xfclt\n"})
	m.OpenFile(filepath.Join(dir, "legacy.txt"))
	if m.buf != nil || !strings.Contains(m.status, "legacy.txt: not UTF-8") {
		t.Fatalf("buf=%v status=%q", m.buf, m.status)
	}
}

func TestHighlightIsDebounced(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "package a\n"})
	m = openFile(t, m, dir, "a.go")
	next, _ := m.Update(runes("x")) // don't run the tick
	m = next.(Model)
	if m.spansVersion == m.buf.Version {
		t.Fatal("highlighted synchronously on a keystroke")
	}
	next, _ = m.Update(highlightMsg{version: m.buf.Version - 1})
	if next.(Model).spansVersion == m.buf.Version {
		t.Fatal("stale tick re-highlighted")
	}
	next, _ = m.Update(highlightMsg{version: m.buf.Version})
	if next.(Model).spansVersion != m.buf.Version {
		t.Fatal("current tick did not re-highlight")
	}
}

func TestCtrlArrowsJumpWords(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "func main() {"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, key(tea.KeyCtrlRight))
	m = update(t, m, key(tea.KeyCtrlRight))
	if m.cur.Col != 9 {
		t.Fatalf("after 2x Ctrl+Right col = %d, want 9", m.cur.Col)
	}
	m = update(t, m, key(tea.KeyCtrlLeft))
	if m.cur.Col != 5 {
		t.Fatalf("after Ctrl+Left col = %d, want 5", m.cur.Col)
	}
}

// On Windows, holding a bare modifier (Ctrl, Alt, CapsLock) repeats a key
// event that Bubble Tea reports as KeyRunes with a NUL rune.
func TestBareModifierKeysInsertNothing(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "ab"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{0}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{0}, Alt: true})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{0x1b}})
	if got := m.buf.Text(); got != "ab" || m.buf.Dirty {
		t.Fatalf("text = %q dirty = %v, want unchanged", got, m.buf.Dirty)
	}
}

func TestPastedTabsAndNewlinesStillInserted(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": ""})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a', 9, 'b', 10, 'c'}})
	if got := m.buf.Text(); got != string([]rune{'a', 9, 'b', 10, 'c'}) {
		t.Fatalf("text = %q", got)
	}
}
