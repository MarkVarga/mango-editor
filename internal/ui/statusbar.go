package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

var (
	statusStyle         = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("252"))
	statusBadgeStyle    = lipgloss.NewStyle().Background(lipgloss.Color("215")).Foreground(lipgloss.Color("234")).Bold(true)
	statusLspReadyStyle = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("108"))
)

// renderStatus draws the one-line status bar: mg badge, file, position, messages, LSP state.
func (m Model) renderStatus() string {
	confirmPopup := m.confirmPopupVisible()
	if (m.closeArmed || m.quitArmed || m.overwriteArmed) && !confirmPopup { // tiny-screen fallback when centered modal cannot render
		return statusStyle.Render(truncate(" "+m.status, max(0, m.width)))
	}
	if m.smartSel != nil {
		badge := statusBadgeStyle.Render(" SELECT ")
		lvl := max(0, m.smartSel.level+1)
		msg := fmt.Sprintf(" →/+ expand · ←/- shrink · Enter keep · Esc cancel  (%d/%d · %s)",
			lvl, len(m.smartSel.ranges), m.smartSel.source)
		return padRightBg(badge+statusStyle.Render(msg), max(0, m.width), statusStyle)
	}
	badge := ""
	badgeW := 0
	if m.width >= 24 {
		badge = statusBadgeStyle.Render(" mg ")
		badgeW = 4
	}
	meowPart := ""
	if mb := m.meowStatusBadge(); mb != "" && m.width >= 32 {
		meowPart = mb
		badgeW += lipgloss.Width(mb)
	}
	branchPart := ""
	if b := m.gitBranchLabel(); b != "" && m.width >= 36 {
		bw := lipgloss.Width(b)
		if bw <= max(0, m.width-badgeW-16) {
			branchPart = statusGitStyle.Render(b)
			badgeW += bw
		}
	}
	left := " " + m.relPath(m.root)
	if m.buf != nil {
		left = " " + m.relPath(m.buf.Path)
		if m.buf.Dirty {
			left += " [+]"
		}
		left += fmt.Sprintf("  Ln %d, Col %d", m.cur.Line+1, m.cur.Col+1)
		if m.hasMultiCursor() {
			left += fmt.Sprintf(" (%d cursors)", 1+len(m.tab.extraCursors))
		}
	}
	if m.status != "" && !confirmPopup {
		left += "  │ " + m.status
	}
	avail := max(0, m.width-badgeW)
	right := m.serverStatus(max(0, avail-1))
	if right != "" {
		right += " "
	}
	rw := min(lipgloss.Width(right), avail)
	rightStyled := statusStyle.Render(truncate(right, rw))
	if strings.Contains(right, "ready") &&
		!strings.Contains(right, "stopping") &&
		!strings.Contains(right, "stopped") &&
		!strings.Contains(right, "starting") {
		rightStyled = statusLspReadyStyle.Render(truncate(right, rw))
	}
	return badge + meowPart + branchPart + statusStyle.Render(truncate(left, max(0, avail-rw))) + rightStyled
}
