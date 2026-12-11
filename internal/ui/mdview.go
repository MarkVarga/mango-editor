package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/mdlite"
)

const mdPreviewMaxWidth = 100

func isMarkdownFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".mdown", ".mkd", ".mdx":
		return true
	default:
		return false
	}
}

// toggleMarkdownPreview toggles rendered Markdown view mode on the active tab (Ctrl+K M).
func (m *Model) toggleMarkdownPreview() {
	if m.buf == nil || m.tab == nil {
		m.status = "no file open"
		return
	}
	m.focus = focusEditor
	m.hover = nil
	m.diagPop = nil
	m.hunkPop = nil
	m.endCompletion()
	m.endSignature()
	m.clearSelection()

	m.tab.mdPreview = !m.tab.mdPreview
	if m.tab.mdPreview {
		m.tab.mdTop = 0
		m.tab.mdCacheWidth = 0 // force fresh layout
		m.status = "markdown preview (e/Esc to edit)"
	} else {
		m.status = "editor mode"
	}
}

func (m *Model) markdownRenderedLines(contentW int) []string {
	if m.tab == nil || m.buf == nil {
		return nil
	}
	contentW = max(10, contentW)
	if m.tab.mdCacheWidth == contentW && m.tab.mdCacheVersion == m.buf.Version && m.tab.mdCache != nil {
		return m.tab.mdCache
	}
	rendered := mdlite.RenderDocument(m.buf.Text(), contentW)
	m.tab.mdCache = rendered
	m.tab.mdCacheVersion = m.buf.Version
	m.tab.mdCacheWidth = contentW
	return rendered
}

func (m *Model) markdownContentWidth(paneW int) int {
	pad := 2
	if paneW < 24 {
		pad = 1
	}
	return max(10, min(mdPreviewMaxWidth, paneW-2*pad))
}

func (m *Model) scrollMarkdownPreview(delta int) {
	if m.tab == nil || !m.tab.mdPreview || m.buf == nil {
		return
	}
	contentW := m.markdownContentWidth(m.editorWidth())
	rendered := m.markdownRenderedLines(contentW)
	bodyH := max(1, m.editorHeight()-1) // -1 for preview header bar
	maxTop := max(0, len(rendered)-bodyH)
	m.tab.mdTop = max(0, min(maxTop, m.tab.mdTop+delta))
}

func (m *Model) handleMarkdownPreviewKey(stroke, text string) {
	if m.tab == nil || !m.tab.mdPreview {
		return
	}
	page := max(1, m.editorHeight()-2)
	contentW := m.markdownContentWidth(m.editorWidth())
	rendered := m.markdownRenderedLines(contentW)
	bodyH := max(1, m.editorHeight()-1)
	maxTop := max(0, len(rendered)-bodyH)

	switch {
	case stroke == "esc" || stroke == "e" || text == "e" || stroke == "i" || text == "i" || stroke == "enter" || stroke == "q" || text == "q":
		m.tab.mdPreview = false
		m.status = "editor mode"
	case stroke == "down" || stroke == "j" || text == "j" || stroke == "ctrl+n":
		m.tab.mdTop = min(maxTop, m.tab.mdTop+1)
	case stroke == "up" || stroke == "k" || text == "k" || stroke == "ctrl+p":
		m.tab.mdTop = max(0, m.tab.mdTop-1)
	case stroke == "pgdown" || stroke == "ctrl+d" || stroke == "space" || text == " ":
		m.tab.mdTop = min(maxTop, m.tab.mdTop+page)
	case stroke == "pgup" || stroke == "ctrl+u":
		m.tab.mdTop = max(0, m.tab.mdTop-page)
	case stroke == "home" || stroke == "g" || text == "g":
		m.tab.mdTop = 0
	case stroke == "end" || stroke == "G" || stroke == "shift+g" || text == "G":
		m.tab.mdTop = maxTop
	}
}

func (m Model) renderMarkdownPreview(h, w int) []string {
	out := make([]string, 0, h)
	if h <= 0 || w <= 0 {
		return out
	}

	contentW := m.markdownContentWidth(w)
	rendered := m.markdownRenderedLines(contentW)
	bodyH := max(1, h-1)
	maxTop := max(0, len(rendered)-bodyH)
	top := max(0, min(m.tab.mdTop, maxTop))

	// Top header banner inside the preview pane.
	pct := 100
	if maxTop > 0 {
		pct = (top * 100) / maxTop
	}
	badge := statusBadgeStyle.Render(" MD PREVIEW ")
	info := fmt.Sprintf(" %s  %d%%  · ↑/↓/j/k scroll · e/Esc edit", filepath.Base(m.buf.Path), pct)
	header := badge + statusStyle.Render(info)
	out = append(out, padRightBg(ansi.Truncate(header, w, ""), w, statusStyle))

	leftPad := max(1, (w-contentW)/2)
	padStr := strings.Repeat(" ", leftPad)

	if len(rendered) == 0 {
		empty := padStr + hintStyle.Render("(empty markdown document)")
		out = append(out, padRightBg(ansi.Truncate(empty, w, ""), w, editorBgStyle))
	} else {
		for i := 0; i < bodyH && len(out) < h; i++ {
			idx := top + i
			if idx >= len(rendered) {
				out = append(out, editorBgStyle.Render(strings.Repeat(" ", w)))
				continue
			}
			line := padStr + rendered[idx]
			out = append(out, padRightBg(ansi.Truncate(line, w, ""), w, editorBgStyle))
		}
	}
	for len(out) < h {
		out = append(out, editorBgStyle.Render(strings.Repeat(" ", w)))
	}
	return out
}
