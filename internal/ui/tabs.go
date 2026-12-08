package ui

import (
	tea "charm.land/bubbletea/v2"

	"mango-editor/internal/buffer"
	"mango-editor/internal/git"
	"mango-editor/internal/highlight"
	"mango-editor/internal/lsp"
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

	bufKey     string         // lsp.Canonical(buf.Path)
	lspSynced  bool           // didOpen sent to primary server for buf
	lspVersion int            // last buffer version the primary server has
	auxSynced  map[string]int // auxiliary server name -> last synced buffer version
	diskWarned bool           // already warned about external modification/deletion

	gitHeadLoaded    bool                   // HEAD content fetch completed for buf
	gitHeadPending   bool                   // HEAD content fetch in flight
	gitTracked       bool                   // file exists in HEAD
	gitHeadLines     []string               // committed lines from HEAD
	gitGutter        map[int]git.LineChange // 0-based line -> gutter diff sign
	gitGutterVersion int                    // buffer version gitGutter was computed for
}

// activate makes tab i the active one. Out of range (or no tabs) leaves an
// empty editor.
func (m *Model) activate(i int) {
	if i < 0 || i >= len(m.tabs) {
		m.active, m.tab = -1, &tab{}
		return
	}
	if m.tab != m.tabs[i] { // a message, pending paste or F12 answer about one file must not reach another
		m.status = ""
		m.awaitingPaste = false
		m.overwriteArmed = false
		m.chordArmed = false // a Ctrl+K started in the old tab must not finish in this one
		m.defSeq++
		m.hoverSeq++
		m.refSeq++
		m.renameSeq++
		m.rename = nil
		m.actionSeq++
		m.actions = nil
		m.formatSeq++
		m.snip = nil
		m.find = nil
		m.diagMode = false
		m.diagPop = nil
		m.diagList = nil
		m.jump = nil
		m.smartSel = nil
		m.smartSelSeq++
		m.endSignature()
	}
	m.active, m.tab = i, m.tabs[i]
	m.scrollToCursor()                            // the window may have been resized while the tab was in the background
	if sel, ok := m.tree.Reveal(m.buf.Path); ok { // the tree follows the active tab
		m.treeSel = sel
		m.scrollTree()
	}
	m.checkActiveDisk()
}

const closePrompt = "unsaved changes: Ctrl+S save and close · Ctrl+W discard · Esc cancel" // fits 80 columns

// nextTab moves delta tabs to the right (negative: left), wrapping around.
func (m *Model) nextTab(delta int) {
	n := len(m.tabs)
	if n < 2 {
		return
	}
	m.activate(((m.active+delta)%n + n) % n)
}

// closeTab closes tab i without asking; the tab to its left (or the new
// first tab) becomes active. The returned command, if any, tells the
// language server.
func (m *Model) closeTab(i int) tea.Cmd {
	m.closeArmed = false
	if i < 0 || i >= len(m.tabs) {
		return nil
	}
	m.closeLSP(m.tabs[i])
	m.tabs = append(m.tabs[:i], m.tabs[i+1:]...)
	m.onTabClosedSplit(i)
	if len(m.tabs) == 0 {
		m.activate(-1)
	} else {
		m.activate(max(i-1, 0))
	}
	return nil
}

// dirtyCount is the number of tabs with unsaved changes.
func (m Model) dirtyCount() int {
	n := 0
	for _, t := range m.tabs {
		if t.buf.Dirty {
			n++
		}
	}
	return n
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
