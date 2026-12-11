package ui

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/fuzzy"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

type tabMatch struct {
	tabIdx  int
	score   int
	matched []int // rune indices into basename (when inName) or rel path
	inName  bool
}

type tabPicker struct {
	query []rune
	cur   int
	shown []tabMatch
	sel   int
	top   int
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
	tp := &tabPicker{sel: sel, top: top}
	m.refilterTabPicker(tp, false)
	m.tabPick = tp
}

func (m *Model) refilterTabPicker(tp *tabPicker, resetSel bool) {
	q := strings.TrimSpace(string(tp.query))
	if q == "" {
		tp.shown = make([]tabMatch, len(m.tabs))
		for i := range m.tabs {
			tp.shown[i] = tabMatch{tabIdx: i}
		}
		if resetSel {
			tp.sel = 0
			tp.top = 0
		}
		return
	}

	var matches []tabMatch
	for i, t := range m.tabs {
		base := filepath.Base(t.buf.Path)
		rel := filepath.ToSlash(m.relPath(t.buf.Path))
		bScore, bIdx, bOK := fuzzy.Match(q, base)
		rScore, rIdx, rOK := fuzzy.Match(q, rel)
		if !bOK && !rOK {
			continue
		}
		// Prefer direct filename matches over path-spanning matches.
		if bOK && (!rOK || bScore+12 >= rScore) {
			matches = append(matches, tabMatch{
				tabIdx:  i,
				score:   bScore + 12,
				matched: bIdx,
				inName:  true,
			})
		} else {
			matches = append(matches, tabMatch{
				tabIdx:  i,
				score:   rScore,
				matched: rIdx,
				inName:  false,
			})
		}
	}
	slices.SortFunc(matches, func(a, b tabMatch) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		return cmp.Compare(a.tabIdx, b.tabIdx)
	})
	tp.shown = matches
	tp.sel = 0
	tp.top = 0
}

func (m *Model) handleTabPickerKey(stroke, text string) {
	tp := m.tabPick
	if tp == nil {
		return
	}
	if len(m.tabs) == 0 {
		m.tabPick = nil
		return
	}
	n := len(tp.shown)
	switch stroke {
	case "esc":
		m.tabPick = nil
		return
	case "enter":
		if n > 0 && tp.sel >= 0 && tp.sel < n {
			idx := tp.shown[tp.sel].tabIdx
			m.tabPick = nil
			if idx >= 0 && idx < len(m.tabs) {
				m.activate(idx)
				m.focus = focusEditor
			}
		} else {
			m.tabPick = nil
		}
		return
	case "down", "tab", "ctrl+n":
		if n > 0 {
			tp.sel = (tp.sel + 1) % n
		}
	case "up", "shift+tab", "ctrl+p":
		if n > 0 {
			tp.sel = (tp.sel - 1 + n) % n
		}
	case "pgdown":
		if n > 0 {
			tp.sel = min(n-1, tp.sel+tabPickerMaxRows)
		}
	case "pgup":
		if n > 0 {
			tp.sel = max(0, tp.sel-tabPickerMaxRows)
		}
	case "left":
		if tp.cur > 0 {
			tp.cur--
		}
	case "right":
		if tp.cur < len(tp.query) {
			tp.cur++
		}
	case "home":
		tp.cur = 0
	case "end":
		tp.cur = len(tp.query)
	case "ctrl+u":
		if len(tp.query) > 0 {
			tp.query = nil
			tp.cur = 0
			m.refilterTabPicker(tp, true)
		}
	case "backspace":
		if tp.cur > 0 {
			tp.query = append(tp.query[:tp.cur-1], tp.query[tp.cur:]...)
			tp.cur--
			m.refilterTabPicker(tp, true)
		}
	case "delete":
		if tp.cur < len(tp.query) {
			tp.query = append(tp.query[:tp.cur], tp.query[tp.cur+1:]...)
			m.refilterTabPicker(tp, true)
		}
	default:
		// Preserve 1-9 direct tab hotkeys when the filter query is empty.
		if len(tp.query) == 0 {
			hk := stroke
			if len(text) == 1 {
				hk = text
			}
			if len(hk) == 1 && hk[0] >= '1' && hk[0] <= '9' {
				idx := int(hk[0] - '1')
				if idx < len(m.tabs) {
					m.tabPick = nil
					m.activate(idx)
					m.focus = focusEditor
					return
				}
			}
		}
		if insertable(text) {
			rs := []rune(text)
			out := make([]rune, 0, len(tp.query)+len(rs))
			out = append(out, tp.query[:tp.cur]...)
			out = append(out, rs...)
			out = append(out, tp.query[tp.cur:]...)
			tp.query = out
			tp.cur += len(rs)
			m.refilterTabPicker(tp, true)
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
	if tp == nil || len(m.tabs) == 0 || w < 16 || len(lines) < 6 {
		return lines
	}
	inner := max(14, min(64, w-2))
	filtered := strings.TrimSpace(string(tp.query)) != ""
	title := fmt.Sprintf(" Open Tabs (%d) ", len(m.tabs))
	if filtered {
		title = fmt.Sprintf(" Open Tabs (%d/%d) ", len(tp.shown), len(m.tabs))
	}
	foot := " ↑/↓ · Tab · Type to filter · Enter switch · Esc "

	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}

	// Filter input row + separator.
	fieldW := max(1, inner-3)
	inputRow := findLabelStyle.Render("> ") + renderFindField(tp.query, tp.cur, false, true, fieldW)
	box = append(box,
		pickBoxStyle.Render("│")+boxFill(" "+inputRow, inner)+pickBoxStyle.Render("│"),
		pickBoxStyle.Render("├"+strings.Repeat("─", inner)+"┤"),
	)

	maxListRows := min(tabPickerMaxRows, max(1, len(lines)-4))
	if len(tp.shown) == 0 {
		empty := wkDimStyle.Render("  No matching tabs")
		box = append(box, pickBoxStyle.Render("│")+boxFill(empty, inner)+pickBoxStyle.Render("│"))
	} else {
		rows := min(len(tp.shown), maxListRows)
		top := max(0, min(tp.top, len(tp.shown)-rows))
		for i := 0; i < rows; i++ {
			rowIdx := top + i
			tm := tp.shown[rowIdx]
			idx := tm.tabIdx
			if idx < 0 || idx >= len(m.tabs) {
				continue
			}
			t := m.tabs[idx]
			sel := rowIdx == tp.sel

			prefix := "  "
			if sel {
				prefix = "▶ "
			}
			hk := ""
			if !filtered {
				if idx < 9 {
					if sel {
						hk = fmt.Sprintf("[%d] ", idx+1)
					} else {
						hk = wkKeyStyle.Render(fmt.Sprintf("[%d]", idx+1)) + " "
					}
				} else {
					hk = "    "
				}
			}

			baseName := filepath.Base(t.buf.Path)
			displayName := baseName
			if tm.inName && len(tm.matched) > 0 {
				displayName = renderMatchedPath(baseName, tm.matched, sel)
			}
			suffix := ""
			if t.buf.Dirty {
				suffix += " [+]"
			}
			if idx == m.active {
				suffix += " (active)"
			}
			rel := m.relPath(t.buf.Path)
			dirHint := ""
			if rel != baseName && filepath.Dir(rel) != "." {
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

			left := prefix + hk + displayName + suffix + diagDot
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
