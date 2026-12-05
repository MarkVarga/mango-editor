package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"

	"mango-editor/internal/buffer"
)

// jumpAlphabet orders 26 lowercase letters home-row first so nearby targets
// get the easiest 2-letter combinations (26*26 = 676 unique labels).
const jumpAlphabet = "asdfghjklqwertyuiopzxcvbnm"

type jumpTarget struct {
	line   int
	col    int // start rune col of word
	endCol int // end rune col of word (exclusive)
	vcol   int // visual screen column of word start
	label  [2]byte
}

type jumpSession struct {
	tab     *tab
	targets []jumpTarget
	byLine  map[int][]int // line -> indices into targets
	first   byte          // 0 = awaiting 1st char; otherwise matched 1st char
	matched *jumpTarget   // non-nil = awaiting 'j'/'enter' (jump) or 's' (select)
}

var (
	jumpDimStyle          = lipgloss.NewStyle().Foreground(lipgloss.Color("239"))
	jumpLabelStyle        = lipgloss.NewStyle().Background(lipgloss.Color("215")).Foreground(lipgloss.Color("234")).Bold(true)
	jumpMatchedFirstStyle = lipgloss.NewStyle().Background(lipgloss.Color("235")).Foreground(lipgloss.Color("239"))
	jumpSecondStyle       = lipgloss.NewStyle().Background(lipgloss.Color("203")).Foreground(lipgloss.Color("234")).Bold(true)
)

func isJumpWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// startJumpMode scans the visible viewport of the active editor pane for word
// starts, assigns distance-ordered 2-letter home-row labels, and enters Jump Mode.
func (m *Model) startJumpMode() {
	if m.buf == nil {
		return
	}
	m.focus = focusEditor
	m.hover = nil
	m.pick = nil
	m.diagMode = false
	m.diagPop = nil
	m.endCompletion()
	m.endSignature()
	m.awaitingPaste = false

	b := m.buf
	startLine := max(0, m.top)
	endLine := min(b.LineCount(), startLine+m.editorHeight())
	minV := m.lft
	maxV := m.lft + m.textWidth()

	var targets []jumpTarget
	for ln := startLine; ln < endLine; ln++ {
		line := b.Line(ln)
		lastVCol := -10
		for i := 0; i < len(line); i++ {
			if !isJumpWordRune(line[i]) {
				continue
			}
			if i > 0 && isJumpWordRune(line[i-1]) {
				continue
			}
			end := i + 1
			for end < len(line) && isJumpWordRune(line[end]) {
				end++
			}
			vc := visualCol(line, i)
			if vc < minV || vc+1 >= maxV {
				continue // need 2 visible screen cells for the 2-letter label
			}
			if vc-lastVCol < 2 {
				continue // avoid overlapping a previous label on the same line
			}
			lastVCol = vc
			targets = append(targets, jumpTarget{
				line:   ln,
				col:    i,
				endCol: end,
				vcol:   vc,
			})
		}
	}

	if len(targets) == 0 {
		m.status = "jump: no words in view"
		return
	}

	// Sort closest-to-cursor first so nearby words get the fastest home-row labels.
	cur := m.cur
	dist := func(t jumpTarget) int {
		dl := t.line - cur.Line
		if dl < 0 {
			dl = -dl
		}
		dc := t.col - cur.Col
		if dc < 0 {
			dc = -dc
		}
		return dl*100 + dc
	}
	slices.SortStableFunc(targets, func(a, b jumpTarget) int {
		return cmp.Compare(dist(a), dist(b))
	})

	maxLabels := len(jumpAlphabet) * len(jumpAlphabet)
	if len(targets) > maxLabels {
		targets = targets[:maxLabels]
	}

	byLine := map[int][]int{}
	for i := range targets {
		a := jumpAlphabet[i/len(jumpAlphabet)]
		c := jumpAlphabet[i%len(jumpAlphabet)]
		targets[i].label = [2]byte{a, c}
		byLine[targets[i].line] = append(byLine[targets[i].line], i)
	}

	m.jump = &jumpSession{
		tab:     m.tab,
		targets: targets,
		byLine:  byLine,
	}
	m.status = "Jump Mode: type 2-letter label, then j (jump) or s (select) · Esc cancel"
}

func (m *Model) handleJumpKey(stroke, text string) {
	js := m.jump
	if js == nil {
		return
	}
	switch stroke {
	case "esc":
		m.jump = nil
		m.status = ""
		return
	case "backspace":
		if js.matched != nil {
			js.matched = nil
			m.status = fmt.Sprintf("Jump [%c_] · Backspace back · Esc cancel", js.first)
		} else if js.first != 0 {
			js.first = 0
			m.status = "Jump Mode: type 2-letter label, then j (jump) or s (select) · Esc cancel"
		} else {
			m.jump = nil
			m.status = ""
		}
		return
	}

	// Stage 2: target locked -> await 'j'/'enter' (jump) or 's' (select inclusive).
	if js.matched != nil {
		ch := strings.ToLower(stroke)
		if len(text) == 1 {
			ch = strings.ToLower(text)
		}
		switch {
		case stroke == "enter" || ch == "j":
			tgt := *js.matched
			m.jump = nil
			m.status = ""
			if m.buf != nil {
				m.pushBack(place{path: m.buf.Path, pos: m.cur})
				m.clearSelection()
				m.cur = m.buf.Clamp(buffer.Pos{Line: tgt.line, Col: tgt.col})
				m.buf.BreakUndoGroup()
				m.scrollToCursor()
			}
		case ch == "s":
			tgt := *js.matched
			m.jump = nil
			m.status = ""
			if m.buf != nil {
				targetStart := buffer.Pos{Line: tgt.line, Col: tgt.col}
				m.anchor = m.cur
				m.selecting = true
				if buffer.Less(targetStart, m.cur) {
					// Backward selection: include the full target word from its start.
					m.cur = m.buf.Clamp(targetStart)
				} else {
					// Forward selection: inclusive through the end of the target word.
					m.cur = m.buf.Clamp(buffer.Pos{Line: tgt.line, Col: tgt.endCol})
				}
				m.buf.BreakUndoGroup()
				m.scrollToCursor()
			}
		}
		return
	}

	// Stage 1: collect 1st or 2nd lowercase letter of the label.
	ch := stroke
	if len(text) == 1 {
		ch = text
	}
	ch = strings.ToLower(ch)
	if len(ch) != 1 || ch[0] < 'a' || ch[0] > 'z' {
		return
	}
	b := ch[0]

	if js.first == 0 {
		for _, t := range js.targets {
			if t.label[0] == b {
				js.first = b
				m.status = fmt.Sprintf("Jump [%c_] · Backspace back · Esc cancel", b)
				return
			}
		}
		return
	}

	for i := range js.targets {
		if js.targets[i].label[0] == js.first && js.targets[i].label[1] == b {
			js.matched = &js.targets[i]
			m.status = fmt.Sprintf("Jump [%c%c] Ln %d: j jump · s select · Backspace back · Esc cancel",
				js.first, b, js.matched.line+1)
			return
		}
	}
}

// jumpPreviewSelection returns the inclusive preview selection range on line ln
// once a 2-letter target is locked and awaiting j/s.
func (m Model) jumpPreviewSelection(ln int) (int, int) {
	if m.jump == nil || m.jump.tab != m.tab || m.jump.matched == nil || m.buf == nil {
		return -1, -1
	}
	tgt := m.jump.matched
	targetStart := buffer.Pos{Line: tgt.line, Col: tgt.col}
	var end buffer.Pos
	if buffer.Less(targetStart, m.cur) {
		end = targetStart
	} else {
		end = buffer.Pos{Line: tgt.line, Col: tgt.endCol}
	}
	a, e := buffer.Ordered(m.cur, end)
	if ln < a.Line || ln > e.Line {
		return -1, -1
	}
	from, to := 0, len(m.buf.Line(ln))+1
	if ln == a.Line {
		from = a.Col
	}
	if ln == e.Line {
		to = e.Col
	}
	return from, to
}

// jumpLabelAt reports whether screen column x on buffer line ln should display
// a Jump Mode label character and which style to use.
func (m Model) jumpLabelAt(ln, x int) (r rune, st lipgloss.Style, ok bool) {
	js := m.jump
	if js == nil || js.tab != m.tab {
		return 0, lipgloss.Style{}, false
	}
	if js.matched != nil {
		if js.matched.line == ln {
			if x == js.matched.vcol {
				return rune(js.matched.label[0]), jumpSecondStyle, true
			}
			if x == js.matched.vcol+1 {
				return rune(js.matched.label[1]), jumpSecondStyle, true
			}
		}
		return 0, lipgloss.Style{}, false
	}
	for _, idx := range js.byLine[ln] {
		t := js.targets[idx]
		if js.first != 0 && t.label[0] != js.first {
			continue
		}
		if x == t.vcol {
			if js.first != 0 {
				return rune(t.label[0]), jumpMatchedFirstStyle, true
			}
			return rune(t.label[0]), jumpLabelStyle, true
		}
		if x == t.vcol+1 {
			if js.first != 0 {
				return rune(t.label[1]), jumpSecondStyle, true
			}
			return rune(t.label[1]), jumpLabelStyle, true
		}
	}
	return 0, lipgloss.Style{}, false
}
