package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/git"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

var (
	treeSelFocused  = lipgloss.NewStyle().Reverse(true)
	treeSelBlurred  = lipgloss.NewStyle().Bold(true)
	treeDirStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("75"))
	treeMarkedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true)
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

// refreshTree reloads the file tree from disk while preserving expanded
// directories and the currently selected node, then triggers a git status refresh.
func (m *Model) refreshTree() tea.Cmd {
	return m.refreshTreeWithStatus(true)
}

// pollTreeRefresh quietly reloads the file tree whenever any expanded directory
// changed on disk (e.g. files created, renamed, or deleted by an AI agent or
// external tool).
func (m *Model) pollTreeRefresh() tea.Cmd {
	if m.tree == nil || !m.tree.NeedsRefresh() {
		return nil
	}
	return m.refreshTreeWithStatus(false)
}

func (m *Model) refreshTreeWithStatus(announce bool) tea.Cmd {
	if m.tree == nil {
		return nil
	}
	var selectedPath string
	if nodes := m.tree.Visible(); len(nodes) > 0 {
		idx := min(max(0, m.treeSel), len(nodes)-1)
		selectedPath = nodes[idx].Path
	}
	if err := m.tree.Refresh(); err != nil {
		if announce {
			m.status = "refresh failed: " + err.Error()
		}
		return nil
	}
	nodes := m.tree.Visible()
	if len(nodes) == 0 {
		m.treeSel = 0
		m.treeTop = 0
	} else {
		found := false
		if selectedPath != "" {
			for i, n := range nodes {
				if lsp.SamePath(n.Path, selectedPath) {
					m.treeSel = i
					found = true
					break
				}
			}
		}
		if !found {
			m.treeSel = min(max(0, m.treeSel), len(nodes)-1)
		}
		m.scrollTree()
	}
	m.searchGlobCache = nil
	if announce {
		m.status = "file tree refreshed"
	}
	return m.refreshGitStatusCmd()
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
		marked := m.isTreeMarked(n.Path)
		icon := "  "
		if n.IsDir {
			icon = "▸ "
			if n.Expanded {
				icon = "▾ "
			}
			if marked {
				icon = "»▸"
				if n.Expanded {
					icon = "»▾"
				}
			}
		} else if marked {
			icon = "» "
		}
		var badge string
		var badgeState git.FileState
		ignored := false
		if m.gitRoot != "" {
			if rel, ok := m.gitRelPath(n.Path); ok {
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
		case marked:
			rowStyle = treeMarkedStyle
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
		var hint string
		if n := len(m.treeMarked); n > 0 {
			suffix := "marked · p place"
			if w >= 26 {
				suffix = "marked · p place · Esc"
			}
			hint = " " + wkKeyStyle.Render(fmt.Sprintf("%d", n)) + " " + wkDimStyle.Render(suffix)
		} else {
			hint = " " + wkKeyStyle.Render("?") + " " + wkDimStyle.Render("shortcuts")
		}
		out[h-1] = padRightBg(ansi.Truncate(hint, w, ""), w, treeItemStyle)
	}
	return out
}
