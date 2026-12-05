package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

var (
	treeSelFocused = lipgloss.NewStyle().Reverse(true)
	treeSelBlurred = lipgloss.NewStyle().Bold(true)
	treeDirStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("75"))
)

func (m Model) treeListHeight() int {
	h := m.bodyHeight()
	if m.focus == focusTree && h >= 3 {
		return h - 1 // reserve bottom row for "? shortcuts" hint
	}
	return h
}

func (m *Model) scrollTree() {
	h := m.treeListHeight()
	if m.treeSel < m.treeTop {
		m.treeTop = m.treeSel
	}
	if m.treeSel >= m.treeTop+h {
		m.treeTop = m.treeSel - h + 1
	}
}

// renderTree returns exactly h lines, each treeWidth() cells wide.
func (m Model) renderTree(h int) []string {
	w := m.treeWidth()
	nodes := m.tree.Visible()
	out := make([]string, h)
	blank := treeItemStyle.Render(strings.Repeat(" ", w))
	listH := h
	showHint := m.focus == focusTree && h >= 3
	if showHint {
		listH = h - 1
	}
	for i := 0; i < listH; i++ {
		idx := m.treeTop + i
		if idx >= len(nodes) {
			out[i] = blank
			continue
		}
		n := nodes[idx]
		icon := "  "
		if n.IsDir {
			icon = "▸ "
			if n.Expanded {
				icon = "▾ "
			}
		}
		text := truncate(strings.Repeat("  ", n.Depth)+icon+n.Name, w)
		switch {
		case idx == m.treeSel && m.focus == focusTree:
			text = treeSelFocused.Render(text)
		case idx == m.treeSel:
			text = treeSelBlurred.Render(text)
		case n.IsDir:
			text = treeDirStyle.Render(text)
		default:
			text = treeItemStyle.Render(text)
		}
		out[i] = text
	}
	if showHint {
		hint := " " + wkKeyStyle.Render("?") + " " + wkDimStyle.Render("shortcuts")
		out[h-1] = padRightBg(hint, w, treeItemStyle)
	}
	return out
}
