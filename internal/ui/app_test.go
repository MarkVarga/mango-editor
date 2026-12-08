package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/lsp"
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
	t.Setenv("MANGO_CONFIG_DIR", t.TempDir())
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.cfg = config.Default()
	m.recordState = false
	m.clip = &fakeClipboard{} // never touch the real clipboard in tests
	m.lsp.installer = nil     // never install anything for real in tests
	// Hermetic by default: never start a real language server in tests.
	m.lsp.resolve = func(s lsp.ServerSpec) (string, error) {
		return "", fmt.Errorf("%w: %s (install: %s)", lsp.ErrNotInstalled, s.Name, s.InstallHint)
	}
	m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, dir
}

// chordUpdate sends strokes in sequence and returns (tea.Model, tea.Cmd) like Model.Update.
func chordUpdate(m Model, strokes ...string) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	for _, s := range strokes {
		next, c := m.Update(key(s))
		m = next.(Model)
		if c != nil {
			cmds = append(cmds, c)
		}
	}
	if len(cmds) == 1 {
		return m, cmds[0]
	}
	return m, tea.Batch(cmds...)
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

var namedKeys = map[string]rune{
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
	"enter": tea.KeyEnter, "tab": tea.KeyTab, "backspace": tea.KeyBackspace,
	"delete": tea.KeyDelete, "space": tea.KeySpace, "esc": tea.KeyEscape, "f2": tea.KeyF2, "f12": tea.KeyF12,
}

// key builds a key press from a keystroke such as "ctrl+s", "down" or "a",
// the way Bubble Tea v2 reports it: Text only for printable, unmodified keys.
func key(stroke string) tea.KeyPressMsg {
	var k tea.KeyPressMsg
	for {
		switch {
		case strings.HasPrefix(stroke, "ctrl+"):
			k.Mod |= tea.ModCtrl
			stroke = strings.TrimPrefix(stroke, "ctrl+")
			continue
		case strings.HasPrefix(stroke, "alt+"):
			k.Mod |= tea.ModAlt
			stroke = strings.TrimPrefix(stroke, "alt+")
			continue
		case strings.HasPrefix(stroke, "shift+"):
			k.Mod |= tea.ModShift
			stroke = strings.TrimPrefix(stroke, "shift+")
			continue
		}
		break
	}
	if code, ok := namedKeys[stroke]; ok {
		k.Code = code
	} else {
		k.Code = []rune(stroke)[0]
	}
	if k.Mod == 0 && (k.Code == tea.KeySpace || len([]rune(stroke)) == 1) {
		k.Text = string(k.Code)
	}
	return k
}

// runes types one character, or pastes several.
func runes(s string) tea.Msg {
	if len([]rune(s)) == 1 {
		return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
	}
	return tea.PasteMsg{Content: s}
}

func openFile(t *testing.T, m Model, dir, name string) Model {
	t.Helper()
	if err := m.OpenFile(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestOpenFileFromTree(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"z/": "", "a.go": "package a\n"})
	m = update(t, m, key("down"))
	m = update(t, m, key("enter"))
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
	m = update(t, m, key("ctrl+s"))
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
	next, cmd := m.Update(key("ctrl+q"))
	m = next.(Model)
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("quit on first press with unsaved changes")
		}
	}
	if !strings.Contains(m.status, "unsaved") {
		t.Fatalf("status = %q", m.status)
	}
	_, cmd = m.Update(key("ctrl+q"))
	if cmd == nil {
		t.Fatal("no quit on second press")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Fatal("second press should quit")
	}
}

func TestQuitImmediatelyWhenClean(t *testing.T) {
	m, _ := newTestModel(t, nil)
	_, cmd := m.Update(key("ctrl+q"))
	if cmd == nil {
		t.Fatal("no cmd")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Fatal("should quit")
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
	m = press(t, m, "ctrl+k", "b")
	if m.focus != focusEditor {
		t.Fatal("ctrl+k b -> editor")
	}
	m = press(t, m, "ctrl+k", "b")
	if m.focus != focusTree {
		t.Fatal("ctrl+b -> tree")
	}
}

func TestEditingKeys(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": "ab"})
	m = openFile(t, m, dir, "a.txt")
	m = update(t, m, key("end"))
	m = update(t, m, key("enter"))
	m = update(t, m, key("tab"))
	m = update(t, m, key("space"))
	m = update(t, m, runes("c"))
	m = update(t, m, key("backspace"))
	m = update(t, m, key("home"))
	m = update(t, m, key("up"))
	m = update(t, m, key("delete"))
	if got := m.buf.Text(); got != "b\n\t " {
		t.Fatalf("text = %q", got)
	}
}

func TestViewFitsWindow(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": strings.Repeat("x := 1\n", 100)})
	m = openFile(t, m, dir, "a.go")
	lines := strings.Split(viewText(m), "\n")
	if len(lines) != 24 {
		t.Fatalf("view has %d lines, want 24", len(lines))
	}
}

func TestAltGrCharactersAreTyped(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": ""})
	m = openFile(t, m, dir, "a.go")
	for _, r := range `{}[]\@#;$<>&` { // AltGr = Ctrl+Alt on Windows; v2 fills in Text
		m = update(t, m, tea.KeyPressMsg{Code: r, Text: string(r), Mod: tea.ModCtrl | tea.ModAlt})
	}
	if got := m.buf.Text(); got != `{}[]\@#;$<>&` {
		t.Fatalf("text = %q", got)
	}
}

func TestAltLetterIsNotTyped(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": ""})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, key("alt+x"))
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
	next, _ = m.Update(highlightMsg{buf: m.buf, version: m.buf.Version - 1})
	if next.(Model).spansVersion == m.buf.Version {
		t.Fatal("stale tick re-highlighted")
	}
	next, _ = m.Update(highlightMsg{buf: m.buf, version: m.buf.Version})
	if next.(Model).spansVersion != m.buf.Version {
		t.Fatal("current tick did not re-highlight")
	}
}

func TestCtrlArrowsJumpWords(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "func main() {"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, key("ctrl+right"))
	m = update(t, m, key("ctrl+right"))
	if m.cur.Col != 9 {
		t.Fatalf("after 2x Ctrl+Right col = %d, want 9", m.cur.Col)
	}
	m = update(t, m, key("ctrl+left"))
	if m.cur.Col != 5 {
		t.Fatalf("after Ctrl+Left col = %d, want 5", m.cur.Col)
	}
}

// On Windows, holding a bare modifier repeats key events for the modifier
// itself (no Text). They must not insert anything.
func TestBareModifierKeysInsertNothing(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "ab"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, tea.KeyPressMsg{Code: tea.KeyLeftCtrl, Mod: tea.ModCtrl})
	m = update(t, m, tea.KeyPressMsg{Code: tea.KeyLeftAlt, Mod: tea.ModAlt})
	m = update(t, m, tea.KeyPressMsg{Code: tea.KeyCapsLock})
	m = update(t, m, tea.KeyPressMsg{Code: 0, Text: string(rune(0))}) // a NUL in Text is still not text
	if got := m.buf.Text(); got != "ab" || m.buf.Dirty {
		t.Fatalf("text = %q dirty = %v, want unchanged", got, m.buf.Dirty)
	}
}

func TestPastedTabsAndNewlinesStillInserted(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": ""})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, tea.PasteMsg{Content: string([]rune{'a', 9, 'b', 10, 'c'})})
	if got := m.buf.Text(); got != string([]rune{'a', 9, 'b', 10, 'c'}) {
		t.Fatalf("text = %q", got)
	}
}

// Windows terminals paste line breaks as CR LF, some as a lone CR.
func TestPastedCRLFBecomesOneNewline(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": ""})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, tea.PasteMsg{Content: string([]rune{'a', 13, 10, 'b', 13, 'c'})})
	if got := m.buf.Text(); got != string([]rune{'a', 10, 'b', 10, 'c'}) {
		t.Fatalf("text = %q", got)
	}
}

func TestCtrlBackspaceDeletesWord(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "foo.bar baz"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, key("end"))
	m = update(t, m, key("ctrl+backspace"))
	if got := m.buf.Text(); got != "foo.bar " {
		t.Fatalf("after 1st: %q", got)
	}
	m = update(t, m, key("ctrl+backspace")) // space then "bar"
	if got := m.buf.Text(); got != "foo." {
		t.Fatalf("after 2nd: %q", got)
	}
	m = update(t, m, key("backspace")) // plain backspace still deletes one character
	if got := m.buf.Text(); got != "foo" {
		t.Fatalf("after backspace: %q", got)
	}
}

func TestCtrlBackspaceJoinsLineAtColumnZero(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "ab\ncd"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, key("down"))
	m = update(t, m, key("ctrl+backspace"))
	if got := m.buf.Text(); got != "abcd" || m.cur != (buffer.Pos{Line: 0, Col: 2}) {
		t.Fatalf("text = %q cur = %v", got, m.cur)
	}
}

// viewText is the rendered screen without color codes.
func viewText(m Model) string { return ansi.Strip(m.View().Content) }

func TestCtrlDeleteDeletesWord(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "foo.bar baz"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, key("ctrl+delete"))
	if got := m.buf.Text(); got != ".bar baz" {
		t.Fatalf("after 1st: %q", got)
	}
	m = update(t, m, key("ctrl+delete"))
	m = update(t, m, key("ctrl+delete")) // "bar"
	if got := m.buf.Text(); got != " baz" || m.cur.Col != 0 {
		t.Fatalf("after 3rd: %q col %d", got, m.cur.Col)
	}
	m = update(t, m, key("delete")) // plain delete still removes one character
	if got := m.buf.Text(); got != "baz" {
		t.Fatalf("after delete: %q", got)
	}
}

func TestCtrlDeleteJoinsNextLineAtEnd(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "ab\ncd"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, key("end"))
	m = update(t, m, key("ctrl+delete"))
	if got := m.buf.Text(); got != "abcd" || m.cur != (buffer.Pos{Line: 0, Col: 2}) {
		t.Fatalf("text = %q cur = %v", got, m.cur)
	}
}

func TestUndoRedoKeys(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": ""})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, runes("a"))
	m = update(t, m, runes("b"))
	m = update(t, m, key("ctrl+z"))
	if m.buf.Text() != "" || m.cur != (buffer.Pos{}) {
		t.Fatalf("after undo: %q %v", m.buf.Text(), m.cur)
	}
	m = update(t, m, key("ctrl+y"))
	if m.buf.Text() != "ab" || m.cur != (buffer.Pos{Line: 0, Col: 2}) {
		t.Fatalf("after ctrl+y: %q %v", m.buf.Text(), m.cur)
	}
	m = update(t, m, key("ctrl+z"))
	m = update(t, m, key("ctrl+shift+z"))
	if m.buf.Text() != "ab" {
		t.Fatalf("after ctrl+shift+z: %q", m.buf.Text())
	}
}

func TestCursorMoveSplitsUndoStep(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": ""})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, runes("a"))
	m = update(t, m, runes("b"))
	m = update(t, m, key("left"))
	m = update(t, m, key("right"))
	m = update(t, m, runes("c"))
	m = update(t, m, key("ctrl+z"))
	if m.buf.Text() != "ab" {
		t.Fatalf("undo after a cursor move removed too much: %q", m.buf.Text())
	}
}

func TestWordDeleteAndPasteAreOneUndoStep(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "foo bar"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, key("end"))
	m = update(t, m, key("ctrl+backspace"))
	m = update(t, m, key("ctrl+z"))
	if m.buf.Text() != "foo bar" {
		t.Fatalf("ctrl+backspace undo: %q", m.buf.Text())
	}
	m = update(t, m, key("home"))
	m = update(t, m, key("ctrl+delete"))
	m = update(t, m, key("ctrl+z"))
	if m.buf.Text() != "foo bar" {
		t.Fatalf("ctrl+delete undo: %q", m.buf.Text())
	}
	m = update(t, m, tea.PasteMsg{Content: "one two\nthree "})
	m = update(t, m, key("ctrl+z"))
	if m.buf.Text() != "foo bar" {
		t.Fatalf("paste undo: %q", m.buf.Text())
	}
}

func TestUndoToSavedStateClearsMarker(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	m = openFile(t, m, dir, "a.go")
	m = update(t, m, runes("a"))
	m = update(t, m, key("ctrl+s"))
	m = update(t, m, runes("b"))
	m = update(t, m, key("ctrl+z"))
	if m.buf.Dirty || strings.Contains(viewText(m), "[+]") {
		t.Fatalf("back at the saved state but still marked unsaved: %q", m.buf.Text())
	}
}

func windowSize(width int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: width, Height: 24} }
