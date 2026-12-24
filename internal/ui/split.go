package ui

import (
	"fmt"
	"strings"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

type splitKind int

const (
	splitNone splitKind = iota
	splitVertical
	splitHorizontal
)

// splitPane holds the view state (tab index, cursor, scroll) of the inactive
// split pane while the active pane lives directly in Model's embedded *tab.
type splitPane struct {
	tabIdx   int
	cur      buffer.Pos
	top, lft int
}

func (m *Model) splitOpen(kind splitKind) {
	if m.buf == nil || m.active < 0 {
		m.status = "no file open"
		return
	}
	m.endCompletion()
	m.endSignature()
	m.hover = nil
	m.otherPane = splitPane{
		tabIdx: m.active,
		cur:    m.cur,
		top:    m.top,
		lft:    m.lft,
	}
	m.split = kind
	m.activePane = 1
	m.focus = focusEditor
	m.scrollToCursor()
}

func (m *Model) switchSplitPane() {
	if m.split == splitNone {
		m.status = "no split open"
		return
	}
	m.endCompletion()
	m.endSignature()
	m.hover = nil
	curPane := splitPane{
		tabIdx: m.active,
		cur:    m.cur,
		top:    m.top,
		lft:    m.lft,
	}
	next := m.otherPane
	m.otherPane = curPane
	m.activePane = 1 - m.activePane
	if next.tabIdx >= 0 && next.tabIdx < len(m.tabs) {
		m.activate(next.tabIdx)
		m.cur = m.buf.Clamp(next.cur)
		m.top = max(0, next.top)
		m.lft = max(0, next.lft)
		m.scrollToCursor()
	}
	m.focus = focusEditor
}

// focusSplitPane switches focus to pane target (0 = left/top, 1 = right/bottom)
// if a split is active and target differs from activePane.
func (m *Model) focusSplitPane(target int) {
	if m.split == splitNone {
		m.status = "no split open"
		return
	}
	if target != m.activePane {
		m.switchSplitPane()
	}
}

func (m *Model) closeSplitPane() {
	if m.split == splitNone {
		m.status = "no split open"
		return
	}
	m.endCompletion()
	m.endSignature()
	m.hover = nil
	next := m.otherPane
	m.split = splitNone
	m.activePane = 0
	m.otherPane = splitPane{tabIdx: -1}
	if next.tabIdx >= 0 && next.tabIdx < len(m.tabs) && next.tabIdx != m.active {
		m.activate(next.tabIdx)
		m.cur = m.buf.Clamp(next.cur)
		m.top = max(0, next.top)
		m.lft = max(0, next.lft)
	}
	m.scrollToCursor()
}

func (m *Model) onTabClosedSplit(closedIdx int) {
	if m.split == splitNone {
		return
	}
	if len(m.tabs) == 0 || m.otherPane.tabIdx == closedIdx {
		m.split = splitNone
		m.activePane = 0
		m.otherPane = splitPane{tabIdx: -1}
		return
	}
	if m.otherPane.tabIdx > closedIdx {
		m.otherPane.tabIdx--
	}
}

func (m Model) splitPaneWidths(totalW int) (leftW, rightW int) {
	if m.split != splitVertical || totalW < 5 {
		return totalW, 0
	}
	leftW = max(1, (totalW-1)/2)
	rightW = max(1, totalW-1-leftW)
	return leftW, rightW
}

func (m Model) splitPaneHeights(totalH int) (topH, botH int) {
	if m.split != splitHorizontal || totalH < 5 {
		return totalH, 0
	}
	topH = max(1, (totalH-1)/2)
	botH = max(1, totalH-1-topH)
	return topH, botH
}

// activePaneRect returns the active editor pane's content rectangle
// (x, y, w, h) within the editor area of size (totalW x totalH), excluding the
// tab bar and split pane header bar.
func (m Model) activePaneRect(totalW, totalH int) (x, y, w, h int) {
	showTabs := len(m.tabs) > 1 && totalH >= 4
	switch m.split {
	case splitVertical:
		leftW, rightW := m.splitPaneWidths(totalW)
		if rightW > 0 {
			tabBar := 0
			if showTabs {
				tabBar = 1
			}
			paneX, paneW := 0, leftW
			if m.activePane == 1 {
				paneX, paneW = leftW+1, rightW
			}
			return paneX, tabBar + 1, paneW, max(0, totalH-tabBar-1)
		}
	case splitHorizontal:
		tabBar := 0
		if showTabs {
			tabBar = 1
		}
		paneTotalH := totalH - tabBar
		topH, botH := m.splitPaneHeights(paneTotalH)
		if botH > 0 {
			if m.activePane == 0 {
				return 0, tabBar + 1, totalW, max(0, topH-1)
			}
			return 0, tabBar + topH + 2, totalW, max(0, botH-1)
		}
	}
	bar := 0
	if len(m.tabs) > 0 {
		bar = 1
	}
	return 0, bar, totalW, max(0, totalH-bar)
}

// renderPaneHeader renders a 1-line header bar for a split pane.
func (m Model) renderPaneHeader(t *tab, w int, active bool) string {
	label := " (empty)"
	if t != nil && t.buf != nil {
		prefix := "  "
		if active {
			prefix = "▶ "
		}
		label = prefix + m.relPath(t.buf.Path)
		if t.buf.Dirty {
			label += " [+]"
		}
	}
	label = truncate(label, w)
	if active {
		return tabActiveStyle.Render(label)
	}
	return tabStyle.Render(label)
}

// renderInactivePane renders the secondary split pane at (w x h) without a
// blinking cursor, using its own scroll offsets and full syntax highlighting.
func (m Model) renderInactivePane(w, h int) []string {
	if h <= 0 {
		return nil
	}
	var t *tab
	if m.otherPane.tabIdx >= 0 && m.otherPane.tabIdx < len(m.tabs) {
		t = m.tabs[m.otherPane.tabIdx]
	}
	out := make([]string, h)
	out[0] = m.renderPaneHeader(t, w, false)
	if h == 1 {
		return out
	}
	blank := editorBgStyle.Render(strings.Repeat(" ", w))
	if t == nil || t.buf == nil {
		for i := 1; i < h; i++ {
			out[i] = blank
		}
		return out
	}
	t.ensureViewportSpans(m.otherPane.top, h-1)

	b := t.buf
	numW := len(fmt.Sprint(b.LineCount()))
	gutterW := 1 + numW + 1
	if !m.cfg.ShowLineNumbers {
		gutterW = 2
	}
	tw := max(1, w-gutterW)

	// Build a lightweight Model view snapshot for rendering cells with inactive scroll.
	snap := m
	snap.tab = t
	snap.top = m.otherPane.top
	snap.lft = m.otherPane.lft

	for i := 1; i < h; i++ {
		ln := snap.top + (i - 1)
		if ln >= b.LineCount() {
			out[i] = blank
			continue
		}
		var gutter string
		if m.cfg.ShowLineNumbers {
			gutter = snap.lineMarker(ln, false) + gutterStyle.Render(fmt.Sprintf("%*d", numW, ln+1)) + snap.gitGutterMark(ln, false)
		} else {
			gutter = snap.lineMarker(ln, false) + snap.gitGutterMark(ln, false)
		}
		spans := t.lineSpans(ln)
		cells := lineCells(b.Line(ln), spans, -1, -1, -1)
		out[i] = gutter + snap.renderCells(cells, spans, tw, editorBgStyle)
	}
	return out
}

// renderActivePane renders the active split pane at (w x h).
func (m Model) renderActivePane(w, h int) []string {
	if h <= 0 {
		return nil
	}
	// Temporarily render with the active pane's exact dimensions.
	bodyH := max(1, h-1)
	lines := m.renderEditorWithWidth(bodyH, w)
	header := m.renderPaneHeader(m.tab, w, true)
	return append([]string{header}, lines...)
}

// renderEditorArea renders either a single pane (with tab bar) or a vertical /
// horizontal 2-pane split, always returning h lines each totalW cells wide.
func (m Model) renderEditorArea(h, totalW int) []string {
	showTabs := len(m.tabs) > 1 && h >= 4
	switch m.split {
	case splitVertical:
		leftW, rightW := m.splitPaneWidths(totalW)
		if rightW == 0 {
			break
		}
		paneH := h
		var out []string
		if showTabs {
			out = append(out, m.renderTabBar(totalW))
			paneH = h - 1
		}
		var leftLines, rightLines []string
		if m.activePane == 0 {
			leftLines = m.renderActivePane(leftW, paneH)
			rightLines = m.renderInactivePane(rightW, paneH)
		} else {
			leftLines = m.renderInactivePane(leftW, paneH)
			rightLines = m.renderActivePane(rightW, paneH)
		}
		sep := separatorStyle.Render("│")
		for i := 0; i < paneH; i++ {
			out = append(out, padRightBg(leftLines[i], leftW, editorBgStyle)+sep+padRightBg(rightLines[i], rightW, editorBgStyle))
		}
		return out

	case splitHorizontal:
		paneH := h
		var out []string
		if showTabs {
			out = append(out, m.renderTabBar(totalW))
			paneH = h - 1
		}
		topH, botH := m.splitPaneHeights(paneH)
		if botH == 0 {
			break
		}
		var topLines, botLines []string
		if m.activePane == 0 {
			topLines = m.renderActivePane(totalW, topH)
			botLines = m.renderInactivePane(totalW, botH)
		} else {
			topLines = m.renderInactivePane(totalW, topH)
			botLines = m.renderActivePane(totalW, botH)
		}
		div := separatorStyle.Render(strings.Repeat("─", totalW))
		out = append(out, topLines...)
		out = append(out, div)
		out = append(out, botLines...)
		return out
	}

	// Single pane (default).
	editorLines := m.renderEditor(m.editorHeight())
	if len(m.tabs) > 0 {
		editorLines = append([]string{m.renderTabBar(totalW)}, editorLines...)
	}
	return editorLines
}
