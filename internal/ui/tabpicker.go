package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

type tabPicker struct {
	sel int
	top int
}

const tabPickerMaxRows = 10

func (m *Model) openTabPicker() {
	if len(m.tabs) == 0 {
		m.status = "no open tabs"
		return
	}
	m.hover = nil
	m.pick = nil
	m.actions = nil
	m.rename = nil
	m.find = nil
	m.quick = nil
	m.search = nil
	m.diagMode = false
	m.diagPop = nil
	m.diagList = nil
	m.themePick = nil
	m.endCompletion()
	m.endSignature()
	m.awaitingPaste = false

	// Preselect the next tab so Ctrl+K Tab -> Enter quickly flips tabs.
	sel := 0
	if len(m.tabs) > 1 && m.active >= 0 {
		sel = (m.active + 1) % len(m.tabs)
	}
	top := 0
	if sel >= tabPickerMaxRows {
		top = sel - tabPickerMaxRows + 1
	}
	m.tabPick = &tabPicker{sel: sel, top: top}
}

func (m *Model) handleTabPickerKey(stroke, text string) {
	tp := m.tabPick
	if tp == nil {
		return
	}
	n := len(m.tabs)
	if n == 0 {
		m.tabPick = nil
		return
	}
	switch {
	case stroke == "esc":
		m.tabPick = nil
		return
	case stroke == "enter":
		idx := tp.sel
		m.tabPick = nil
		if idx >= 0 && idx < len(m.tabs) {
			m.activate(idx)
			m.focus = focusEditor
		}
		return
	case stroke == "down" || stroke == "j" || stroke == "tab" || stroke == "ctrl+n":
		tp.sel = (tp.sel + 1) % n
	case stroke == "up" || stroke == "k" || stroke == "shift+tab" || stroke == "ctrl+p":
		tp.sel = (tp.sel - 1 + n) % n
	case stroke == "home":
		tp.sel = 0
	case stroke == "end":
		tp.sel = n - 1
	default:
		hk := stroke
		if len(text) == 1 {
			hk = text
		}
		if len(hk) == 1 && hk[0] >= '1' && hk[0] <= '9' {
			idx := int(hk[0] - '1')
			if idx < n {
				m.tabPick = nil
				m.activate(idx)
				m.focus = focusEditor
				return
			}
		}
	}
	if tp.sel < tp.top {
		tp.top = tp.sel
	}
	if tp.sel >= tp.top+tabPickerMaxRows {
		tp.top = tp.sel - tabPickerMaxRows + 1
	}
}

func (m Model) overlayTabPicker(lines []string, w int) []string {
	tp := m.tabPick
	if tp == nil || len(m.tabs) == 0 || w < 16 || len(lines) < 5 {
		return lines
	}
	inner := max(14, min(64, w-2))
	title := fmt.Sprintf(" Open Tabs (%d) ", len(m.tabs))
	foot := " ↑/↓ · Tab · 1-9 · Enter switch · Esc cancel "

	rows := min(len(m.tabs), min(tabPickerMaxRows, max(1, len(lines)-2)))
	top := max(0, min(tp.top, len(m.tabs)-rows))

	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}

	for i := 0; i < rows; i++ {
		idx := top + i
		t := m.tabs[idx]
		sel := idx == tp.sel

		prefix := "  "
		if sel {
			prefix = "▶ "
		}
		hk := "   "
		if idx < 9 {
			if sel {
				hk = fmt.Sprintf("[%d]", idx+1)
			} else {
				hk = wkKeyStyle.Render(fmt.Sprintf("[%d]", idx+1))
			}
		}

		name := filepath.Base(t.buf.Path)
		if t.buf.Dirty {
			name += " [+]"
		}
		if idx == m.active {
			name += " (active)"
		}
		rel := m.relPath(t.buf.Path)
		dirHint := ""
		if rel != name && filepath.Dir(rel) != "." {
			dirHint = filepath.Dir(rel)
		}

		// Diagnostic dot if any.
		diagDot := ""
		worst := 0
		for _, d := range m.lsp.diags[t.bufKey] {
			if d.Severity > 0 && (worst == 0 || d.Severity < worst) {
				worst = d.Severity
			}
		}
		if worst == lsp.SeverityError {
			if sel {
				diagDot = " ●"
			} else {
				diagDot = " " + diagErrBadge.Render("●")
			}
		} else if worst == lsp.SeverityWarning {
			if sel {
				diagDot = " ●"
			} else {
				diagDot = " " + diagWarnBadge.Render("●")
			}
		}

		left := prefix + hk + " " + name + diagDot
		right := ""
		if dirHint != "" {
			if sel {
				right = dirHint
			} else {
				right = wkDimStyle.Render(dirHint)
			}
		}
		gap := max(2, inner-ansi.StringWidth(left)-ansi.StringWidth(dirHint)-1)
		row := ansi.Truncate(left+strings.Repeat(" ", gap)+right+" ", inner, "…")
		row += strings.Repeat(" ", max(0, inner-ansi.StringWidth(row)))
		if sel {
			row = pickSelStyle.Render(row)
		} else {
			row = boxFill(row, inner)
		}
		box = append(box, pickBoxStyle.Render("│")+row+pickBoxStyle.Render("│"))
	}

	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))

	bw := ansi.StringWidth(box[0])
	col := max(0, (w-bw)/2)
	startRow := max(0, (len(lines)-len(box))/2)
	out := append([]string(nil), lines...)
	for i, b := range box {
		r := startRow + i
		if r < 0 || r >= len(out) {
			continue
		}
		left := ansi.Truncate(out[r], col, "")
		left += strings.Repeat(" ", col-ansi.StringWidth(left))
		right := ansi.TruncateLeft(out[r], col+bw, "")
		out[r] = padRight(ansi.Truncate(left+b+right, w, ""), w)
	}
	return out
}
