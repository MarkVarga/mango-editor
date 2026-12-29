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
	mentorPart := ""
	if mnb := m.mentorStatusBadge(); mnb != "" && m.width >= 44 {
		mentorPart = mnb
		badgeW += lipgloss.Width(mnb)
	}
	branchPart := ""
	if b := m.gitBranchLabel(); b != "" && m.width >= 40 {
		bw := lipgloss.Width(b)
		if bw <= max(0, m.width-badgeW-24) {
			branchPart = statusGitStyle.Render(b)
			badgeW += bw
		}
	}

	avail := max(0, m.width-badgeW)
	pillText, pillStyle, hasPill := m.lspStatusPill(max(0, avail-1))
	rightStyled := ""
	rw := 0
	if hasPill && avail >= 4 {
		rw = min(lipgloss.Width(pillText), avail)
		rightStyled = pillStyle.Render(truncate(pillText, rw))
	}

	leftBudget := max(0, avail-rw)
	filePart := " " + m.relPath(m.root)
	if m.buf != nil {
		filePart = " " + m.relPath(m.buf.Path)
		if m.buf.Dirty {
			filePart += " [+]"
		}
		filePart += fmt.Sprintf("  Ln %d, Col %d", m.cur.Line+1, m.cur.Col+1)
		if m.hasMultiCursor() {
			filePart += fmt.Sprintf(" (%d cursors)", 1+len(m.tab.extraCursors))
		}
	}
	left := filePart
	if m.status != "" && !confirmPopup {
		statusPart := " │ " + m.status
		if lipgloss.Width(filePart)+lipgloss.Width(statusPart)+1 > leftBudget && leftBudget > 16 {
			// Give transient status messages priority on narrow screens instead of truncating them into the LSP pill.
			shortFile := ""
			if m.buf != nil {
				shortFile = fmt.Sprintf(" Ln %d, Col %d", m.cur.Line+1, m.cur.Col+1)
			}
			if lipgloss.Width(shortFile)+lipgloss.Width(statusPart)+1 <= leftBudget {
				left = shortFile + statusPart
			} else {
				left = " " + m.status
			}
		} else {
			left = filePart + statusPart
		}
	}
	// Guarantee at least 1 cell of breathing room before the right-aligned LSP pill.
	if rw > 0 && leftBudget > 1 && lipgloss.Width(left) >= leftBudget {
		left = strings.TrimRight(truncate(left, leftBudget-1), " ") + " "
	}
	return badge + meowPart + mentorPart + branchPart + statusStyle.Render(truncate(left, leftBudget)) + rightStyled
}
