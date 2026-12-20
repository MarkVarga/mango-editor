package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

// clipboard is the system clipboard; tests use a fake.
type clipboard interface {
	Write(string) error
	Read() (string, error)
}

// systemClipboard uses the OS clipboard directly (Win32 API on Windows,
// pbcopy/pbpaste on macOS, clip.exe/powershell.exe on WSL, wl-copy/wl-paste on
// Wayland, termux-clipboard on Termux, or xclip/xsel on X11).
type systemClipboard struct{}

func (systemClipboard) Write(s string) error  { return writeSystemClipboard(s) }
func (systemClipboard) Read() (string, error) { return readSystemClipboard() }

// selection returns the selected range in document order.
func (m Model) selection() (buffer.Pos, buffer.Pos, bool) {
	if !m.selecting || m.buf == nil || m.anchor == m.cur {
		return buffer.Pos{}, buffer.Pos{}, false
	}
	a, e := buffer.Ordered(m.anchor, m.cur)
	return a, e, true
}

func (m Model) selectedText() string {
	a, e, ok := m.selection()
	if !ok {
		return ""
	}
	return m.buf.TextRange(a, e)
}

func (m *Model) clearSelection() { m.selecting = false }

// deleteSelection removes the selected text (a recorded edit) and puts the
// cursor at its start. It reports whether anything was deleted.
func (m *Model) deleteSelection() bool {
	a, e, ok := m.selection()
	m.clearSelection()
	if !ok {
		return false
	}
	m.cur = m.buf.DeleteRange(a, e)
	return true
}

// shiftMovement maps "shift+left" -> "left", "ctrl+shift+right" -> "ctrl+right".
func shiftMovement(stroke string) (string, bool) {
	base := strings.Replace(stroke, "shift+", "", 1)
	if base == stroke {
		return "", false
	}
	switch base {
	case "left", "right", "up", "down", "home", "end", "pgup", "pgdown", "ctrl+left", "ctrl+right":
		return base, true
	}
	return "", false
}

// copySelection puts the selection on the clipboard. When the OS clipboard
// fails it falls back to the terminal's (OSC 52), which also works over SSH.
func (m *Model) copySelection() tea.Cmd {
	return m.copyText(m.selectedText())
}

func (m *Model) copyText(text string) tea.Cmd {
	if text == "" {
		return nil
	}
	m.localClip = text
	if err := m.clip.Write(text); err != nil {
		m.status = "clipboard: " + err.Error() + " (sent to the terminal instead)"
		return tea.SetClipboard(text)
	}
	return nil
}
