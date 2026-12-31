package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/git"
	"github.com/MarkVarga/mango-editor/internal/highlight"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

// tab is one open file and everything the editor keeps per file.
type tab struct {
	buf           *buffer.Buffer
	ec            config.EditorConfigProps // resolved .editorconfig rules for buf.Path
	cur           buffer.Pos
	desiredCol    int  // sticky visual column for consecutive Up/Down/PgUp/PgDn moves
	hasDesiredCol bool // true while desiredCol is active
	top, lft      int  // editor scroll: first visible line, first visible column
	spans         [][]highlight.Span
	spansStart    int  // 0-based buffer line corresponding to spans[0] when windowed
	spansWindowed bool // true when spans cover only a viewport window (large files)

	spansVersion int // buffer version the spans were computed for

	anchor        buffer.Pos // selection anchor; the cursor is the other end
	selecting     bool
	extraCursors  []cursorState    // secondary cursors for multicursor editing
	cursorHistory []cursorSnapshot // Ctrl+U undo stack for multicursor operations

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

	mdPreview      bool     // Ctrl+K M rendered Markdown preview mode
	mdTop          int      // scroll offset in rendered Markdown lines
	mdCache        []string // cached mdlite.RenderDocument output
	mdCacheVersion int      // buffer version mdCache was rendered for
	mdCacheWidth   int      // wrap width mdCache was rendered for

	inlayHints         map[int][]lsp.InlayHint // 0-based line -> LSP inlay hints
	inlayVersion       int                     // buffer version inlayHints was fetched for
	inlayFrom          int                     // fetched range start (0-based line)
	inlayTo            int                     // fetched range end (0-based line, exclusive)
	inlaySeq           int                     // sequence for stale reply filtering
	inlayPending       bool
	sigCache           sigCacheEntry // last signature help reply for instant Ctrl+P re-trigger
	mentorVersion      int           // last buffer version synced to Mentor line-drift tracker
	reloadFlashLines   map[int]bool  // 0-based lines modified by the most recent external auto-reload
	reloadFlashUntil   time.Time     // when the brief reload highlight expires
	reloadFlashVersion int           // buffer version reloadFlashLines applies to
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
		if m.lsp != nil {
			m.lsp.cancelReq("hover")
		}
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
		m.symPick = nil
		m.symSeq++
		m.cmdPal = nil
		m.mentorPick = nil
		m.lspPopOpen = false
		m.meowHints = nil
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

// lineSpans returns the cached syntax spans for 0-based buffer line ln.
func (t *tab) lineSpans(ln int) []highlight.Span {
	if t == nil || ln < 0 {
		return nil
	}
	idx := ln
	if t.spansWindowed {
		idx = ln - t.spansStart
	}
	if idx < 0 || idx >= len(t.spans) {
		return nil
	}
	return t.spans[idx]
}

// ensureViewportSpans slides the highlighted window for large files when the
// visible viewport approaches the edge of the cached window.
func (t *tab) ensureViewportSpans(viewTop, viewHeight int) {
	if t == nil || t.buf == nil || !t.spansWindowed {
		return
	}
	n := t.buf.LineCount()
	if n == 0 {
		return
	}
	viewHeight = max(1, viewHeight)
	winEnd := t.spansStart + len(t.spans)
	margin := 20
	needBefore := viewTop < t.spansStart+margin && t.spansStart > 0
	needAfter := viewTop+viewHeight > winEnd-margin && winEnd < n
	if needBefore || needAfter || len(t.spans) == 0 {
		t.spansStart, t.spans = highlight.HighlightWindow(
			t.buf.Path, t.buf.Line, n, viewTop, viewTop+viewHeight, highlight.WindowContextLines,
		)
	}
}

// rehighlight recomputes t's syntax spans (full-file for normal files,
// viewport-scoped for large files above highlight.LargeFileLines).
func (t *tab) rehighlight() {
	if t == nil || t.buf == nil {
		return
	}
	n := t.buf.LineCount()
	if n > highlight.LargeFileLines {
		t.spansStart, t.spans = highlight.HighlightWindow(
			t.buf.Path, t.buf.Line, n, t.top, t.top+80, highlight.WindowContextLines,
		)
		t.spansWindowed = true
	} else {
		t.spans = highlight.Highlight(t.buf.Path, t.buf.Text())
		t.spansStart = 0
		t.spansWindowed = false
	}
	t.spansVersion = t.buf.Version
}
