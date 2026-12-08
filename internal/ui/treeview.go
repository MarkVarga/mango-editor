package ui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/MarkVarga/mango-editor/internal/git"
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
		var badge string
		var badgeState git.FileState
		ignored := false
		if m.gitRoot != "" {
			if rel, ok := git.RelPath(m.gitRoot, n.Path); ok {
				if n.IsDir {
					if ds := m.gitStatus.DirState[rel]; ds != git.StateNone {
						badge = "•"
						badgeState = ds
					}
				} else if fs, ok := m.gitStatus.Files[rel]; ok {
					badge, badgeState = fs.Badge()
				}
				if badge == "" && m.gitStatus.IsIgnored(rel) {
					ignored = true
				}
			}
		}

		isSelFocused := idx == m.treeSel && m.focus == focusTree
		isSelBlurred := idx == m.treeSel && !isSelFocused
		rowStyle := treeItemStyle
		switch {
		case isSelFocused:
			rowStyle = treeSelFocused
		case isSelBlurred:
			rowStyle = treeSelBlurred
		case ignored:
			rowStyle = gitIgnoredStyle
		case n.IsDir:
			rowStyle = treeDirStyle
		}

		label := strings.Repeat("  ", n.Depth) + icon + n.Name
		if badge != "" && w >= 4 {
			text := truncate(label, w-2)
			if isSelFocused {
				out[i] = rowStyle.Render(text + badge + " ")
			} else {
				bStyle := gitStateStyle(badgeState, rowStyle)
				out[i] = rowStyle.Render(text) + bStyle.Render(badge) + rowStyle.Render(" ")
			}
		} else {
			out[i] = rowStyle.Render(truncate(label, w))
		}
	}
	if showHint {
		hint := " " + wkKeyStyle.Render("?") + " " + wkDimStyle.Render("shortcuts")
		out[h-1] = padRightBg(hint, w, treeItemStyle)
	}
	return out
}
