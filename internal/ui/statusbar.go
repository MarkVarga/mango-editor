package ui

import (
	"fmt"

	"charm.land/lipgloss/v2"
)

var statusStyle = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("252"))

// renderStatus draws the one-line status bar: file, position, then messages.
func (m Model) renderStatus() string {
	if m.closeArmed || m.quitArmed || m.overwriteArmed { // a question about unsaved text: never crowd it out
		return statusStyle.Render(truncate(" "+m.status, max(0, m.width)))
	}
	left := " " + m.relPath(m.root)
	if m.buf != nil {
		left = " " + m.relPath(m.buf.Path)
		if m.buf.Dirty {
			left += " [+]"
		}
		left += fmt.Sprintf("  Ln %d, Col %d", m.cur.Line+1, m.cur.Col+1)
	}
	if m.status != "" {
		left += "  │ " + m.status
	}
	right := m.serverStatus(max(0, m.width-1))
	if right != "" {
		right += " "
	}
	rw := min(lipgloss.Width(right), max(0, m.width))
	return statusStyle.Render(truncate(left, max(0, m.width)-rw) + truncate(right, rw))
}
