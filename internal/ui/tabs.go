package ui

import (
	"vsgo/internal/buffer"
	"vsgo/internal/highlight"
	"vsgo/internal/lsp"
)

// tab is one open file and everything the editor keeps per file.
type tab struct {
	buf      *buffer.Buffer
	cur      buffer.Pos
	top, lft int // editor scroll: first visible line, first visible column
	spans    [][]highlight.Span

	spansVersion int // buffer version the spans were computed for

	anchor    buffer.Pos // selection anchor; the cursor is the other end
	selecting bool

	bufKey     string // lsp.Canonical(buf.Path)
	lspSynced  bool   // didOpen sent for buf
	lspVersion int    // last buffer version the server has
}

// activate makes tab i the active one. Out of range (or no tabs) leaves an
// empty editor.
func (m *Model) activate(i int) {
	if i < 0 || i >= len(m.tabs) {
		m.active, m.tab = -1, &tab{}
		return
	}
	m.active, m.tab = i, m.tabs[i]
}

// findTab returns the index of the tab showing path, or -1.
func (m Model) findTab(path string) int {
	for i, t := range m.tabs {
		if lsp.SamePath(t.buf.Path, path) {
			return i
		}
	}
	return -1
}

// rehighlight recomputes t's syntax spans.
func (t *tab) rehighlight() {
	t.spans = highlight.Highlight(t.buf.Path, t.buf.Text())
	t.spansVersion = t.buf.Version
}
