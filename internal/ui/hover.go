package ui

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"vsgo/internal/lsp"
)

const (
	defaultHoverTimeout = 10 * time.Second
	hoverWaiting        = "loading hover…"
	chordWaiting        = "Ctrl+K pressed, waiting for the second key…"
)

// hoverMsg is a server's answer to the hover request numbered seq.
type hoverMsg struct {
	seq   int
	parts []lsp.HoverPart
	err   error
}

// hoverBox is the open hover. tab and version say what text it describes.
type hoverBox struct {
	tab     *tab
	version int
	parts   []lsp.HoverPart
	focused bool
	top     int // first visible content row
}

// globalKeys win over an armed chord and an open hover box.
var globalKeys = map[string]bool{
	"ctrl+q": true, "ctrl+s": true, "ctrl+w": true, "ctrl+b": true,
	"ctrl+tab": true, "ctrl+shift+tab": true, "ctrl+pgdown": true, "ctrl+pgup": true,
	"alt+left": true, "alt+right": true, "alt+b": true, "alt+f": true, "f12": true,
}

func isGlobalKey(stroke string) bool { return globalKeys[stroke] }

// chordKey handles the key that follows Ctrl+K. handled is false when the key
// is a global shortcut that must run as usual (the chord is already disarmed).
func (m *Model) chordKey(stroke string) (cmd tea.Cmd, handled bool) {
	m.chordArmed = false
	switch {
	case isGlobalKey(stroke):
		if m.status == chordWaiting {
			m.status = ""
		}
		return nil, false
	case stroke == "ctrl+i" || stroke == "tab":
		return m.requestHover(), true
	case stroke == "esc":
		m.status = ""
	default:
		m.status = fmt.Sprintf("Ctrl+K %s is not a command", stroke)
	}
	return nil, true
}

// requestHover asks the active file's server for hover information at the
// cursor. The request runs in the returned command; the editor stays live.
func (m *Model) requestHover() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		m.status = "no language server for this file"
		return nil
	}
	c := m.lsp.clients[spec.Name]
	if c == nil || c.Exited() || !m.lspSynced {
		m.status = "no hover: " + spec.Name + " is not ready"
		return nil
	}
	m.hoverSeq++
	m.defSeq++ // a pending F12 answer must not land after this
	m.hoverWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
	m.status = hoverWaiting
	seq, path, timeout, parent := m.hoverSeq, m.buf.Path, m.hoverTimeout, m.lsp.ctx
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		parts, err := c.Hover(ctx, path, pos)
		return hoverMsg{seq: seq, parts: parts, err: err}
	}
}

// applyHover handles a reply, dropping it under the same rule as F12.
func (m *Model) applyHover(msg hoverMsg) {
	if msg.seq != m.hoverSeq || m.pick != nil {
		return
	}
	m.hoverSeq++ // answered: nothing else may use this request
	if m.editorMovedFrom(m.hoverWant) {
		if m.status == hoverWaiting {
			m.status = ""
		}
		return
	}
	switch {
	case errors.Is(msg.err, context.DeadlineExceeded):
		m.status = "hover failed: timed out"
	case msg.err != nil:
		m.status = "hover failed: " + msg.err.Error()
	case len(msg.parts) == 0:
		m.status = "no hover information"
	default:
		m.status = ""
		m.hover = &hoverBox{tab: m.tab, version: m.buf.Version, parts: msg.parts}
	}
}
