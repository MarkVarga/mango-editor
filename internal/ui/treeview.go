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

func (m *Model) scrollTree() {
	h := m.bodyHeight()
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
	for i := range out {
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
	return out
}
