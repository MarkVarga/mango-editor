package ui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"vsgo/internal/buffer"
	"vsgo/internal/lsp"
)

const (
	defaultDefTimeout = 10 * time.Second
	defWaiting        = "looking up definition…"
)

// defRequest is what F12 was pressed on; a reply is applied only while
// the editor is still exactly there.
type defRequest struct {
	tab     *tab
	version int
	cur     buffer.Pos
}

// definitionMsg is a server's answer to the F12 request numbered seq.
type definitionMsg struct {
	seq  int
	locs []lsp.Location
	err  error
}

// gotoDefinition asks the active file's server for the definition at the
// cursor. The request runs in the returned command; the editor stays live.
func (m *Model) gotoDefinition() tea.Cmd {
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
		m.status = "no definition: " + spec.Name + " is not ready"
		return nil
	}
	m.defSeq++
	m.defWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
	m.status = defWaiting
	seq, path, timeout, parent := m.defSeq, m.buf.Path, m.defTimeout, m.lsp.ctx
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		locs, err := c.Definition(ctx, path, pos)
		return definitionMsg{seq: seq, locs: locs, err: err}
	}
}

// applyDefinition handles a reply. Replies to an older F12, or arriving
// after the user typed, moved or switched tabs, are dropped.
func (m *Model) applyDefinition(msg definitionMsg) {
	if msg.seq != m.defSeq || m.pick != nil {
		return
	}
	m.defSeq++ // answered: nothing else may use this request
	if w := m.defWant; w.tab != m.tab || m.buf == nil || w.version != m.buf.Version || w.cur != m.cur {
		if m.status == defWaiting {
			m.status = ""
		}
		return
	}
	switch {
	case errors.Is(msg.err, context.DeadlineExceeded):
		m.status = "definition failed: timed out"
	case msg.err != nil:
		m.status = "definition failed: " + msg.err.Error()
	case len(msg.locs) == 0:
		m.status = "no definition found"
	case len(msg.locs) > 1:
		m.status = ""
		m.pick = newPickList(msg.locs)
	default:
		m.status = ""
		m.jumpToLocation(msg.locs[0])
	}
}

// jumpToLocation opens loc's file (or switches to its tab) and puts the
// cursor on the start of loc's range.
func (m *Model) jumpToLocation(loc lsp.Location) bool {
	return m.openAt(lsp.URIToPath(loc.URI), func(b *buffer.Buffer) buffer.Pos { return locToPos(b, loc.Range) })
}

// jumpTo opens path and puts the cursor at pos (clamped).
func (m *Model) jumpTo(path string, pos buffer.Pos) bool {
	return m.openAt(path, func(*buffer.Buffer) buffer.Pos { return pos })
}

// openAt is the one jump primitive: it records where the user was, opens
// path, and places the cursor at where(buffer). False if path cannot be
// opened (OpenFile put the reason in the status bar).
func (m *Model) openAt(path string, where func(*buffer.Buffer) buffer.Pos) bool {
	var from place
	had := m.buf != nil
	if had {
		from = place{path: m.buf.Path, pos: m.cur}
	}
	if err := m.OpenFile(path); err != nil {
		return false
	}
	m.cur = m.buf.Clamp(where(m.buf))
	m.clearSelection()
	m.scrollToCursor()
	m.focus = focusEditor
	if had {
		m.pushBack(from)
	}
	return true
}

// locToPos converts an LSP range start to a buffer position, clamped.
func locToPos(b *buffer.Buffer, r lsp.Range) buffer.Pos {
	line := min(max(r.Start.Line, 0), b.LineCount()-1)
	return buffer.Pos{Line: line, Col: lsp.UTF16ToRuneCol(b.Line(line), r.Start.Character)}
}

// place is a position in a file, for navigation history.
type place struct {
	path string
	pos  buffer.Pos
}

// pushBack records a place to come back to (history arrives in a later task).
func (m *Model) pushBack(place) {}
