package ui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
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
		m.noLSPForFile()
		return nil
	}
	c := m.lsp.clients[spec.Name]
	if c == nil || c.Exited() || !m.lspSynced {
		m.status = "no definition: " + spec.Name + " is not ready"
		return nil
	}
	m.defSeq++
	m.hoverSeq++  // a pending hover answer must not land after this
	m.refSeq++    // nor a references answer
	m.renameSeq++ // nor a rename answer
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
	if m.editorMovedFrom(m.defWant) {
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
		m.endCompletion() // a pick list and a completion session never coexist
		m.pick = newPickList("definition", msg.locs, nil, 0)
		m.awaitingPaste = false // a late clipboard answer must not land behind the list
		m.fitPick()
	default:
		m.status = ""
		m.jumpToLocation(msg.locs[0])
	}
}

// editorMovedFrom reports whether the editor is no longer exactly where a
// request was sent from (tab, text version, cursor, focus). The one stale rule
// for F12 and hover replies.
func (m *Model) editorMovedFrom(w defRequest) bool {
	return w.tab != m.tab || m.buf == nil || w.version != m.buf.Version || w.cur != m.cur || m.focus != focusEditor
}

// dropStaleRequests runs after every key: a pending request whose editor state
// no longer matches is abandoned now, so the waiting status does not outlive
// the reason for it.
func (m *Model) dropStaleRequests() {
	switch {
	case m.status == defWaiting && m.editorMovedFrom(m.defWant):
		m.defSeq++
		m.status = ""
	case m.status == hoverWaiting && m.editorMovedFrom(m.hoverWant):
		m.hoverSeq++
		m.status = ""
		if m.lsp != nil {
			m.lsp.cancelReq("hover")
		}
	case m.status == sigWaiting && m.editorMovedFrom(m.sigWant):
		m.sigSeq++
		m.status = ""
		if m.lsp != nil {
			m.lsp.cancelReq("signature")
		}
	case m.status == refWaiting && m.editorMovedFrom(m.refWant):
		m.refSeq++
		m.status = ""
	case (m.status == renamePreparing || m.status == renameWaiting) && m.editorMovedFrom(m.renameWant):
		m.renameSeq++
		m.status = ""
	case m.status == actionWaiting && m.editorMovedFrom(m.actionWant):
		m.actionSeq++
		m.status = ""
		if m.lsp != nil {
			m.lsp.cancelReq("codeaction")
		}
	}
	if h := m.hover; h != nil && (h.tab != m.tab || m.buf == nil || h.version != m.buf.Version || m.focus != focusEditor) {
		m.hover = nil // the box describes text that is no longer in view
	}
}

// jumpToLocation opens loc's file (or switches to its tab) and puts the
// cursor on the start of loc's range. A target that is not a file is
// reported, and a jump onto the current position leaves no history entry.
func (m *Model) jumpToLocation(loc lsp.Location) bool {
	if !strings.HasPrefix(loc.URI, "file:") {
		scheme, _, _ := strings.Cut(loc.URI, ":")
		m.status = "target is in " + scheme + ": (not a file)"
		return false
	}
	path := lsp.URIToPath(loc.URI)
	return m.openAt(path, func(b *buffer.Buffer) buffer.Pos { return locToPos(b, loc.Range) }, true)
}

// openAt is the one jump primitive: it opens path and places the cursor at
// where(buffer), clamped; with record, the place left is added to history.
// False if path cannot be opened (OpenFile put the reason in the status bar).
func (m *Model) openAt(path string, where func(*buffer.Buffer) buffer.Pos, record bool) bool {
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
	if had && record && (from.path != m.buf.Path || from.pos != m.cur) {
		m.pushBack(from)
	}
	return true
}

// locToPos converts an LSP range start to a buffer position, clamped.
func locToPos(b *buffer.Buffer, r lsp.Range) buffer.Pos {
	line := min(max(r.Start.Line, 0), b.LineCount()-1)
	return buffer.Pos{Line: line, Col: lsp.UTF16ToRuneCol(b.Line(line), r.Start.Character)}
}
