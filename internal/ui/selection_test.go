package ui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

type fakeClipboard struct {
	text string
	err  error
}

func (c *fakeClipboard) Write(s string) error  { c.text = s; return c.err }
func (c *fakeClipboard) Read() (string, error) { return c.text, c.err }

func newSelModel(t *testing.T, content string) (Model, *fakeClipboard) {
	t.Helper()
	m, dir := newTestModel(t, map[string]string{"a.txt": content})
	clip := &fakeClipboard{}
	m.clip = clip
	return openFile(t, m, dir, "a.txt"), clip
}

func press(t *testing.T, m Model, strokes ...string) Model {
	t.Helper()
	for _, s := range strokes {
		m = update(t, m, key(s))
	}
	return m
}

func TestShiftArrowsSelect(t *testing.T) {
	m, _ := newSelModel(t, "foo bar\nbaz")
	m = press(t, m, "shift+right", "shift+right", "shift+right")
	if got := m.selectedText(); got != "foo" {
		t.Fatalf("selected %q", got)
	}
	m = press(t, m, "ctrl+shift+right", "shift+down")
	if got := m.selectedText(); got != "foo bar\nbaz" {
		t.Fatalf("selected %q", got)
	}
	m = press(t, m, "shift+home")
	if got := m.selectedText(); got != "foo bar\n" {
		t.Fatalf("after shift+home %q", got)
	}
}

func TestSelectAllAndEscape(t *testing.T) {
	m, _ := newSelModel(t, "ab\ncd")
	m = press(t, m, "ctrl+a")
	if got := m.selectedText(); got != "ab\ncd" {
		t.Fatalf("ctrl+a selected %q", got)
	}
	m = press(t, m, "esc")
	if m.selectedText() != "" {
		t.Fatal("esc did not clear the selection")
	}
}

func TestArrowCollapsesSelection(t *testing.T) {
	m, _ := newSelModel(t, "hello")
	m = press(t, m, "shift+right", "shift+right", "shift+right", "left")
	if m.selectedText() != "" || m.cur.Col != 0 {
		t.Fatalf("left: sel=%q col=%d", m.selectedText(), m.cur.Col)
	}
	m = press(t, m, "shift+right", "shift+right", "right")
	if m.selectedText() != "" || m.cur.Col != 2 {
		t.Fatalf("right: sel=%q col=%d", m.selectedText(), m.cur.Col)
	}
}

func TestTypingReplacesSelectionInOneUndoStep(t *testing.T) {
	m, _ := newSelModel(t, "foo bar")
	m = press(t, m, "ctrl+shift+right")
	m = update(t, m, runes("X"))
	if m.buf.Text() != "X bar" || m.selectedText() != "" {
		t.Fatalf("text %q sel %q", m.buf.Text(), m.selectedText())
	}
	m = press(t, m, "ctrl+z")
	if m.buf.Text() != "foo bar" {
		t.Fatalf("undo: %q", m.buf.Text())
	}
}

func TestBackspaceAndDeleteRemoveSelection(t *testing.T) {
	m, _ := newSelModel(t, "ab\ncd\nef")
	m = press(t, m, "right", "shift+down", "backspace")
	if m.buf.Text() != "ad\nef" || m.cur != (buffer.Pos{Line: 0, Col: 1}) || m.selectedText() != "" {
		t.Fatalf("backspace: %q %v sel=%q", m.buf.Text(), m.cur, m.selectedText())
	}
	m = press(t, m, "shift+end", "delete")
	if m.buf.Text() != "a\nef" {
		t.Fatalf("delete: %q", m.buf.Text())
	}
}

func TestEnterAndPasteReplaceSelection(t *testing.T) {
	m, _ := newSelModel(t, "abc")
	m = press(t, m, "shift+right", "enter")
	if m.buf.Text() != "\nbc" {
		t.Fatalf("enter: %q", m.buf.Text())
	}
	m = press(t, m, "shift+right")
	m = update(t, m, tea.PasteMsg{Content: "XY"})
	if m.buf.Text() != "\nXYc" {
		t.Fatalf("paste: %q", m.buf.Text())
	}
}

func TestCopyCutPaste(t *testing.T) {
	m, clip := newSelModel(t, "one two")
	m = press(t, m, "ctrl+shift+right", "ctrl+c")
	if clip.text != "one" || m.buf.Text() != "one two" {
		t.Fatalf("copy: clip=%q text=%q", clip.text, m.buf.Text())
	}
	m = press(t, m, "end", "ctrl+v")
	if m.buf.Text() != "one twoone" {
		t.Fatalf("paste: %q", m.buf.Text())
	}
	m = press(t, m, "home", "ctrl+shift+right", "ctrl+x")
	if clip.text != "one" || m.buf.Text() != " twoone" {
		t.Fatalf("cut: clip=%q text=%q", clip.text, m.buf.Text())
	}
	m = press(t, m, "ctrl+z")
	if m.buf.Text() != "one twoone" {
		t.Fatalf("undo cut: %q", m.buf.Text())
	}
}

func TestCopyWithoutSelectionDoesNothing(t *testing.T) {
	m, clip := newSelModel(t, "abc")
	clip.text = "keep"
	m = press(t, m, "ctrl+c")
	if clip.text != "keep" || m.buf.Text() != "abc" {
		t.Fatalf("clip=%q text=%q", clip.text, m.buf.Text())
	}
}

func TestClipboardErrorShownInStatus(t *testing.T) {
	m, clip := newSelModel(t, "abc")
	clip.err = errors.New("locked")
	m = press(t, m, "ctrl+v")
	if !strings.Contains(m.status, "clipboard") || m.buf.Text() != "abc" {
		t.Fatalf("status=%q text=%q", m.status, m.buf.Text())
	}
}

func TestSelectionIsDrawnAndKeepsWidth(t *testing.T) {
	m, _ := newSelModel(t, "hello world")
	plain := press(t, m, "ctrl+right").View().Content // same cursor position, no selection
	m = press(t, m, "ctrl+shift+right")
	selected := m.View().Content
	if selected == plain {
		t.Fatal("selection not visible")
	}
	for i, line := range strings.Split(selected, "\n") {
		if w := lipgloss.Width(line); w != 80 {
			t.Fatalf("line %d is %d cells wide", i, w)
		}
	}
	if !strings.Contains(viewText(m), "hello world") {
		t.Fatal("selected text missing from view")
	}
}

func TestOpeningAnotherFileClearsSelection(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": "abc", "b.txt": "xyz"})
	m = openFile(t, m, dir, "a.txt")
	m = press(t, m, "end", "shift+left") // anchor at column 3, away from where b.txt's cursor starts
	m = openFile(t, m, dir, "b.txt")
	if m.selectedText() != "" {
		t.Fatalf("selection survived: %q", m.selectedText())
	}
}

// A selection made backwards has its anchor at the far end; after deleting it
// no stale selection may remain, or the next key would delete more.
func TestDeletingBackwardSelectionLeavesNoSelection(t *testing.T) {
	m, _ := newSelModel(t, "abcdef")
	m = press(t, m, "end", "shift+left", "shift+left", "backspace")
	if m.buf.Text() != "abcd" || m.selectedText() != "" {
		t.Fatalf("text=%q sel=%q", m.buf.Text(), m.selectedText())
	}
	m = press(t, m, "backspace")
	if m.buf.Text() != "abc" {
		t.Fatalf("next backspace: %q", m.buf.Text())
	}
}

// Linux without xclip/xsel/wl-clipboard: the terminal's clipboard (OSC 52)
// is asked instead, and its answer is pasted like any paste.
func TestPasteFallsBackToTerminalClipboard(t *testing.T) {
	m, clip := newSelModel(t, "abc")
	clip.err = errors.New("no clipboard utilities available")
	m = press(t, m, "shift+right")
	next, cmd := m.Update(key("ctrl+v"))
	m = next.(Model)
	if cmd == nil || !strings.Contains(m.status, "terminal") {
		t.Fatalf("no terminal fallback: cmd=%v status=%q", cmd != nil, m.status)
	}
	m = update(t, m, tea.ClipboardMsg{Content: "XY", Selection: 'c'})
	if m.buf.Text() != "XYbc" {
		t.Fatalf("text = %q", m.buf.Text())
	}
}

func TestUnrequestedClipboardMessageIsIgnored(t *testing.T) {
	m, _ := newSelModel(t, "abc")
	m = update(t, m, tea.ClipboardMsg{Content: "surprise", Selection: 'c'})
	if m.buf.Text() != "abc" {
		t.Fatalf("text = %q", m.buf.Text())
	}
}

func TestCopyPasteFallsBackToLocalClipboard(t *testing.T) {
	m, clip := newSelModel(t, "one two")
	clip.err = errors.New("no clipboard utilities available")

	// Copy "one" when OS clipboard fails -> stored in localClip.
	m = press(t, m, "ctrl+shift+right", "ctrl+c")
	if m.localClip != "one" {
		t.Fatalf("localClip = %q, want %q", m.localClip, "one")
	}

	// Paste at end of line -> uses localClip immediately without waiting on OSC 52.
	m = press(t, m, "end", "ctrl+v")
	if m.awaitingPaste {
		t.Fatal("should not wait for OSC 52 when localClip is populated")
	}
	if got, want := m.buf.Text(), "one twoone"; got != want {
		t.Fatalf("paste = %q, want %q", got, want)
	}

	// Cut selection -> updates localClip and pastes back cleanly.
	m = press(t, m, "home", "ctrl+shift+right", "ctrl+x")
	if got, want := m.buf.Text(), " twoone"; got != want {
		t.Fatalf("cut = %q, want %q", got, want)
	}
	m = press(t, m, "ctrl+v")
	if got, want := m.buf.Text(), "one twoone"; got != want {
		t.Fatalf("paste after cut = %q, want %q", got, want)
	}
}
