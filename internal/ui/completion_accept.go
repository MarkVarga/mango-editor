package ui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const resolveTimeout = 2 * time.Second

// resolveMsg is the server's answer to completionItem/resolve for an accept
// that left the buffer of tab at version.
type resolveMsg struct {
	tab     *tab
	version int
	edits   []lsp.TextEdit
}

// acceptCompletion applies the selected item, ends the session (no reopen,
// even when the text ends with a trigger character: this path never reaches
// completionAfterKey) and schedules the highlight. An item without extra edits
// from a server that resolves gets a completionItem/resolve; its edits are
// applied only while the buffer is still as the accept left it.
func (m *Model) acceptCompletion() tea.Cmd {
	c := m.comp
	it := c.list.Items[c.shown[c.sel]]
	cl, _ := m.completionServer()
	m.endCompletion()
	m.clearSelection()
	origin, end, parsed := applyCompletionResult(m.buf, it, c.anchor, m.cur, c.reqCol)
	m.snip = nil
	if it.Snippet && len(parsed.stops) > 0 {
		sess, initialCur := buildSnippetSession(m.tab, origin, parsed)
		if sess != nil {
			m.snip = sess
			m.selectStop()
		} else {
			m.cur = m.buf.Clamp(initialCur)
			m.scrollToCursor()
		}
	} else {
		m.cur = end
		m.scrollToCursor()
	}
	// Version is bumped per op: read it after the whole accept.
	version := m.buf.Version
	cmd := scheduleHighlight(m.buf, version)
	if cl == nil || len(it.AdditionalEdits) > 0 {
		return cmd
	}
	if _, resolve, _ := cl.CompletionProvider(); !resolve {
		return cmd
	}
	tb, parent := m.tab, m.lsp.ctx
	return tea.Batch(cmd, func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, resolveTimeout)
		defer cancel()
		edits, err := cl.ResolveCompletion(ctx, it)
		if err != nil {
			return nil
		}
		return resolveMsg{tab: tb, version: version, edits: edits}
	})
}

// applyResolve applies a resolve reply's edits as their own undo step when the
// buffer is still the one the accept produced.
func (m *Model) applyResolve(msg resolveMsg) tea.Cmd {
	if len(msg.edits) == 0 {
		return nil
	}
	if msg.tab != m.tab || m.buf == nil || m.buf.Version != msg.version {
		m.status = "import not added: file changed"
		return nil
	}
	m.cur = shiftCursor(m.buf, msg.edits, m.cur)
	if m.snip != nil && m.snip.tab == m.tab {
		m.snip.shiftByEdits(m.buf, msg.edits)
	}
	applyEdits(m.buf, msg.edits)
	m.scrollToCursor()
	return scheduleHighlight(m.buf, m.buf.Version)
}

// shiftCursor moves cur for the edits that end at or before it (ranges in the
// text as it is now).
func shiftCursor(b *buffer.Buffer, edits []lsp.TextEdit, cur buffer.Pos) buffer.Pos {
	out := cur
	for _, e := range edits {
		r := toRedit(b, e)
		if buffer.Less(cur, r.end) {
			continue
		}
		text := cleanInsert(r.text)
		nl, last := 0, len(text) // last: runes after the final newline
		for i, ch := range text {
			if ch == '\n' {
				nl, last = nl+1, len(text)-i-1
			}
		}
		out.Line += nl - (r.end.Line - r.start.Line)
		if r.end.Line == cur.Line {
			first := 0
			if nl == 0 {
				first = r.start.Col
			}
			out.Col = first + last + cur.Col - r.end.Col
		}
	}
	return out
}
