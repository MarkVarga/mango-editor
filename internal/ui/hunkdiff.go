package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/git"
)

const (
	hunkPopupMaxWidth = 76
	hunkPopupMaxBody  = 14
)

type hunkPopup struct {
	tab    *tab
	hunks  []git.LineHunk
	idx    int
	scroll int
}

// bufferLinesForDiff returns buffer lines normalized to match git.SplitLines
// (stripping a single trailing empty line produced by a final newline).
func bufferLinesForDiff(b *buffer.Buffer) []string {
	if b == nil {
		return nil
	}
	n := b.LineCount()
	lines := make([]string, n)
	for i := 0; i < n; i++ {
		lines[i] = string(b.Line(i))
	}
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func (m *Model) computeTabHunks() []git.LineHunk {
	if m.tab == nil || m.buf == nil || !m.tab.gitTracked {
		return nil
	}
	return git.ComputeLineHunks(m.tab.gitHeadLines, bufferLinesForDiff(m.buf))
}

// openHunkDiff opens the anchored hunk diff & revert popup for the hunk at or
// nearest the cursor (Ctrl+K H).
func (m *Model) openHunkDiff() {
	if m.buf == nil || m.tab == nil {
		m.status = "no file open"
		return
	}
	if !m.tab.gitTracked {
		m.status = "no git diff for this file"
		return
	}
	hunks := m.computeTabHunks()
	if len(hunks) == 0 {
		m.status = "no changes from HEAD"
		return
	}

	m.focus = focusEditor
	m.hover = nil
	m.diagPop = nil
	m.diagMode = false
	m.endCompletion()
	m.endSignature()

	// Pick hunk containing cursor, else the nearest hunk.
	lineCount := m.buf.LineCount()
	chosen := -1
	for i, h := range hunks {
		if h.ContainsLine(m.cur.Line, lineCount) {
			chosen = i
			break
		}
	}
	if chosen < 0 {
		bestDist := 1 << 30
		for i, h := range hunks {
			d := m.cur.Line - h.AnchorLine(lineCount)
			if d < 0 {
				d = -d
			}
			if d < bestDist {
				bestDist = d
				chosen = i
			}
		}
	}
	m.hunkPop = &hunkPopup{
		tab:   m.tab,
		hunks: hunks,
		idx:   chosen,
	}
	m.jumpToHunk(chosen)
}

func (m *Model) jumpToHunk(idx int) {
	hp := m.hunkPop
	if hp == nil || len(hp.hunks) == 0 || m.buf == nil {
		return
	}
	idx = ((idx % len(hp.hunks)) + len(hp.hunks)) % len(hp.hunks)
	hp.idx = idx
	hp.scroll = 0
	anchor := hp.hunks[idx].AnchorLine(m.buf.LineCount())
	m.clearSelection()
	m.cur = m.buf.Clamp(buffer.Pos{Line: anchor, Col: 0})
	m.scrollToCursor()
}

func (m *Model) handleHunkPopupKey(stroke, text string) tea.Cmd {
	hp := m.hunkPop
	if hp == nil || hp.tab != m.tab || m.buf == nil {
		m.hunkPop = nil
		return nil
	}
	switch {
	case stroke == "esc" || stroke == "q" || text == "q":
		m.hunkPop = nil
		return nil
	case stroke == "n" || text == "n" || stroke == "tab":
		m.jumpToHunk(hp.idx + 1)
		return nil
	case stroke == "p" || text == "p" || stroke == "shift+tab":
		m.jumpToHunk(hp.idx - 1)
		return nil
	case stroke == "u" || text == "u" || stroke == "r" || text == "r":
		return m.revertCurrentHunk()
	case stroke == "down" || stroke == "j" || text == "j":
		hp.scroll++
		return nil
	case stroke == "up" || stroke == "k" || text == "k":
		hp.scroll = max(0, hp.scroll-1)
		return nil
	case stroke == "pgdown":
		hp.scroll += max(1, hunkPopupMaxBody/2)
		return nil
	case stroke == "pgup":
		hp.scroll = max(0, hp.scroll-max(1, hunkPopupMaxBody/2))
		return nil
	}
	return nil
}

// revertCurrentHunk reverts the active hunk back to HEAD inside a single
// buffer.Atomic undo step.
func (m *Model) revertCurrentHunk() tea.Cmd {
	hp := m.hunkPop
	if hp == nil || len(hp.hunks) == 0 || m.buf == nil {
		return nil
	}
	h := hp.hunks[hp.idx]
	b := m.buf
	m.clearSelection()

	b.Atomic(func() {
		switch {
		case len(h.NewLines) > 0 && len(h.OldLines) > 0:
			// Modified block: replace [NewStart..endLine] with OldLines.
			startLine := min(h.NewStart, b.LineCount()-1)
			endLine := min(h.NewStart+len(h.NewLines)-1, b.LineCount()-1)
			b.DeleteRange(
				buffer.Pos{Line: startLine, Col: 0},
				buffer.Pos{Line: endLine, Col: len(b.Line(endLine))},
			)
			insertTextAt(b, buffer.Pos{Line: startLine, Col: 0}, strings.Join(h.OldLines, "\n"))
			m.cur = b.Clamp(buffer.Pos{Line: startLine, Col: 0})

		case len(h.NewLines) > 0 && len(h.OldLines) == 0:
			// Pure addition: delete the added lines.
			startLine := min(h.NewStart, b.LineCount()-1)
			endLine := min(h.NewStart+len(h.NewLines)-1, b.LineCount()-1)
			switch {
			case endLine+1 < b.LineCount():
				b.DeleteRange(
					buffer.Pos{Line: startLine, Col: 0},
					buffer.Pos{Line: endLine + 1, Col: 0},
				)
			case startLine > 0:
				b.DeleteRange(
					buffer.Pos{Line: startLine - 1, Col: len(b.Line(startLine - 1))},
					buffer.Pos{Line: endLine, Col: len(b.Line(endLine))},
				)
			default:
				b.DeleteRange(
					buffer.Pos{Line: 0, Col: 0},
					buffer.Pos{Line: endLine, Col: len(b.Line(endLine))},
				)
			}
			m.cur = b.Clamp(buffer.Pos{Line: startLine, Col: 0})

		case len(h.NewLines) == 0 && len(h.OldLines) > 0:
			// Pure deletion: re-insert OldLines at NewStart.
			ins := strings.Join(h.OldLines, "\n")
			if h.NewStart < b.LineCount() {
				insertTextAt(b, buffer.Pos{Line: h.NewStart, Col: 0}, ins+"\n")
				m.cur = b.Clamp(buffer.Pos{Line: h.NewStart, Col: 0})
			} else {
				last := b.LineCount() - 1
				insertTextAt(b, buffer.Pos{Line: last, Col: len(b.Line(last))}, "\n"+ins)
				m.cur = b.Clamp(buffer.Pos{Line: last + 1, Col: 0})
			}
		}
	})

	m.tab.recomputeGitGutter()
	remaining := m.computeTabHunks()
	if len(remaining) == 0 {
		m.hunkPop = nil
		m.status = "hunk reverted (no remaining changes)"
	} else {
		nextIdx := min(hp.idx, len(remaining)-1)
		hp.hunks = remaining
		m.jumpToHunk(nextIdx)
		m.status = fmt.Sprintf("hunk reverted (%d remaining)", len(remaining))
	}
	m.scrollToCursor()
	return scheduleHighlight(m.buf, m.buf.Version)
}

func insertTextAt(b *buffer.Buffer, p buffer.Pos, s string) buffer.Pos {
	for _, r := range s {
		if r == '\n' {
			p = b.InsertNewline(p)
		} else {
			p = b.Insert(p, r)
		}
	}
	return p
}

func (m Model) overlayHunkPopup(lines []string, w int) []string {
	hp := m.hunkPop
	if hp == nil || hp.tab != m.tab || m.buf == nil || len(hp.hunks) == 0 || w < 20 || len(lines) < 5 {
		return lines
	}
	paneX, paneY, paneW, paneH := m.activePaneRect(w, len(lines))
	if paneW < 20 || paneH < 4 {
		return lines
	}
	h := hp.hunks[hp.idx]
	inner := max(18, min(hunkPopupMaxWidth, paneW-2))

	anchorLine := h.AnchorLine(m.buf.LineCount())
	title := fmt.Sprintf(" Git Hunk %d/%d (Ln %d) ", hp.idx+1, len(hp.hunks), anchorLine+1)
	foot := " n/p next/prev · u revert · ↑/↓ scroll · Esc "

	var body []string
	for _, ol := range h.OldLines {
		body = append(body, gitDeletedStyle.Render("- "+ol))
	}
	for _, nl := range h.NewLines {
		body = append(body, gitAddedStyle.Render("+ "+nl))
	}
	if len(body) == 0 {
		body = append(body, wkDimStyle.Render(" (empty hunk)"))
	}

	maxBody := min(hunkPopupMaxBody, max(1, paneH-3))
	scroll := hp.scroll
	maxScroll := max(0, len(body)-maxBody)
	if scroll > maxScroll {
		scroll = maxScroll
	}
	visible := body
	if len(body) > maxBody {
		visible = body[scroll:min(len(body), scroll+maxBody)]
	}

	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}
	for _, bLine := range visible {
		box = append(box, pickBoxStyle.Render("│")+boxFill(ansi.Truncate(bLine, inner, "…"), inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))

	// Anchor below cursor's screen row if it fits, else above, else centered in pane.
	minRow := max(0, paneY)
	maxRow := min(len(lines), paneY+paneH)
	cursorRow := paneY + m.cur.Line - m.top
	startRow := cursorRow + 1
	if startRow+len(box) > maxRow {
		above := cursorRow - len(box)
		if above >= minRow {
			startRow = above
		} else {
			startRow = minRow + max(0, (maxRow-minRow-len(box))/2)
		}
	}

	bw := ansi.StringWidth(box[0])
	col := paneX + max(0, (paneW-bw)/2)
	out := append([]string(nil), lines...)
	for i, bRow := range box {
		r := startRow + i
		if r < minRow || r >= maxRow {
			continue
		}
		left := ansi.Truncate(out[r], col, "")
		left += strings.Repeat(" ", max(0, col-ansi.StringWidth(left)))
		right := ansi.TruncateLeft(out[r], col+bw, "")
		out[r] = padRight(ansi.Truncate(left+bRow+right, w, ""), w)
	}
	return out
}
