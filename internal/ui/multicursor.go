package ui

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

// cursorState stores one cursor and its independent selection & sticky column.
type cursorState struct {
	cur           buffer.Pos
	anchor        buffer.Pos
	selecting     bool
	desiredCol    int
	hasDesiredCol bool
}

func (c cursorState) bounds() (start, end buffer.Pos, hasSel bool) {
	if !c.selecting || c.anchor == c.cur {
		return c.cur, c.cur, false
	}
	a, b := buffer.Ordered(c.anchor, c.cur)
	return a, b, true
}

// cursorSnapshot captures the full primary + secondary cursor state so Ctrl+U
// can undo the last multicursor addition / selection step cleanly.
type cursorSnapshot struct {
	primary cursorState
	extra   []cursorState
}

const maxCursorHistory = 64

func (m *Model) pushCursorHistory() {
	if m.tab == nil {
		return
	}
	snap := cursorSnapshot{
		primary: m.primaryCursorState(),
		extra:   append([]cursorState(nil), m.tab.extraCursors...),
	}
	m.tab.cursorHistory = append(m.tab.cursorHistory, snap)
	if len(m.tab.cursorHistory) > maxCursorHistory {
		m.tab.cursorHistory = m.tab.cursorHistory[len(m.tab.cursorHistory)-maxCursorHistory:]
	}
}

// undoCursorOp implements VS Code's Ctrl+U (cursorUndo), restoring the
// previous cursor/selection set before the last Ctrl+D / Alt+Click / Ctrl+Alt+↑↓.
func (m *Model) undoCursorOp() bool {
	if m.tab == nil || m.buf == nil || len(m.tab.cursorHistory) == 0 {
		return false
	}
	n := len(m.tab.cursorHistory)
	snap := m.tab.cursorHistory[n-1]
	m.tab.cursorHistory = m.tab.cursorHistory[:n-1]
	snap.primary.cur = m.buf.Clamp(snap.primary.cur)
	if snap.primary.selecting {
		snap.primary.anchor = m.buf.Clamp(snap.primary.anchor)
		if snap.primary.anchor == snap.primary.cur {
			snap.primary.selecting = false
		}
	}
	m.setPrimaryCursorState(snap.primary)
	if len(snap.extra) == 0 {
		m.tab.extraCursors = nil
	} else {
		extra := make([]cursorState, len(snap.extra))
		for i, c := range snap.extra {
			c.cur = m.buf.Clamp(c.cur)
			if c.selecting {
				c.anchor = m.buf.Clamp(c.anchor)
				if c.anchor == c.cur {
					c.selecting = false
				}
			}
			extra[i] = c
		}
		m.tab.extraCursors = extra
	}
	m.scrollToCursor()
	return true
}

func (m *Model) clearExtraCursors() {
	if m.tab != nil {
		m.tab.extraCursors = nil
		m.tab.cursorHistory = nil
	}
}

func (m Model) hasMultiCursor() bool {
	return m.tab != nil && len(m.tab.extraCursors) > 0
}

func (m Model) primaryCursorState() cursorState {
	return cursorState{
		cur:           m.cur,
		anchor:        m.anchor,
		selecting:     m.selecting,
		desiredCol:    m.desiredCol,
		hasDesiredCol: m.hasDesiredCol,
	}
}

func (m *Model) setPrimaryCursorState(c cursorState) {
	m.cur = c.cur
	m.anchor = c.anchor
	m.selecting = c.selecting
	m.desiredCol = c.desiredCol
	m.hasDesiredCol = c.hasDesiredCol
}

func (m Model) allCursors() []cursorState {
	out := make([]cursorState, 0, 1+len(m.tab.extraCursors))
	out = append(out, m.primaryCursorState())
	out = append(out, m.tab.extraCursors...)
	return out
}

// setAllCursors clamps, sorts, and merges overlapping cursors/selections,
// keeping the cursor that was at primaryIdx as the primary cursor.
func (m *Model) setAllCursors(cs []cursorState, primaryIdx int) {
	if m.buf == nil || len(cs) == 0 {
		return
	}
	type tagged struct {
		c       cursorState
		primary bool
	}
	items := make([]tagged, len(cs))
	for i, c := range cs {
		c.cur = m.buf.Clamp(c.cur)
		if c.selecting {
			c.anchor = m.buf.Clamp(c.anchor)
			if c.anchor == c.cur {
				c.selecting = false
			}
		}
		items[i] = tagged{c: c, primary: i == primaryIdx}
	}
	slices.SortStableFunc(items, func(a, b tagged) int {
		as, ae, _ := a.c.bounds()
		bs, be, _ := b.c.bounds()
		if as.Line != bs.Line {
			return cmp.Compare(as.Line, bs.Line)
		}
		if as.Col != bs.Col {
			return cmp.Compare(as.Col, bs.Col)
		}
		if ae.Line != be.Line {
			return cmp.Compare(ae.Line, be.Line)
		}
		return cmp.Compare(ae.Col, be.Col)
	})

	var merged []tagged
	for _, it := range items {
		if len(merged) == 0 {
			merged = append(merged, it)
			continue
		}
		last := &merged[len(merged)-1]
		ls, le, lSel := last.c.bounds()
		csStart, csEnd, cSel := it.c.bounds()
		overlap := false
		switch {
		case !lSel && !cSel:
			overlap = ls == csStart
		case lSel && !cSel:
			overlap = !buffer.Less(csStart, ls) && !buffer.Less(le, csStart)
		case !lSel && cSel:
			overlap = !buffer.Less(ls, csStart) && !buffer.Less(csEnd, ls)
		default:
			overlap = buffer.Less(csStart, le) || csStart == le
		}
		if overlap {
			if lSel || cSel {
				newStart := ls
				if buffer.Less(csStart, newStart) {
					newStart = csStart
				}
				newEnd := le
				if buffer.Less(newEnd, csEnd) {
					newEnd = csEnd
				}
				last.c.anchor = newStart
				last.c.cur = newEnd
				last.c.selecting = newStart != newEnd
			}
			if it.primary {
				last.primary = true
			}
		} else {
			merged = append(merged, it)
		}
	}

	pIdx := 0
	for i, it := range merged {
		if it.primary {
			pIdx = i
			break
		}
	}
	m.setPrimaryCursorState(merged[pIdx].c)
	extras := make([]cursorState, 0, len(merged)-1)
	for i, it := range merged {
		if i == pIdx {
			continue
		}
		extras = append(extras, it.c)
	}
	if len(extras) == 0 {
		m.tab.extraCursors = nil
	} else {
		m.tab.extraCursors = extras
	}
}

func wordBoundsAt(b *buffer.Buffer, pos buffer.Pos) (buffer.Pos, buffer.Pos, bool) {
	if b == nil || pos.Line < 0 || pos.Line >= b.LineCount() {
		return pos, pos, false
	}
	line := b.Line(pos.Line)
	if len(line) == 0 {
		return pos, pos, false
	}
	col := pos.Col
	if col >= len(line) {
		col = len(line) - 1
	}
	if !isSearchWordRune(line[col]) {
		if col > 0 && isSearchWordRune(line[col-1]) {
			col--
		} else {
			return pos, pos, false
		}
	}
	s, e := col, col+1
	for s > 0 && isSearchWordRune(line[s-1]) {
		s--
	}
	for e < len(line) && isSearchWordRune(line[e]) {
		e++
	}
	return buffer.Pos{Line: pos.Line, Col: s}, buffer.Pos{Line: pos.Line, Col: e}, true
}

// addNextOccurrence implements VS Code's Ctrl+D: selects the word under cursor
// if nothing is selected, or finds the next matching occurrence and adds a
// cursor/selection there.
func (m *Model) addNextOccurrence() {
	if m.buf == nil {
		return
	}
	m.endCompletion()
	m.endSignature()
	if !m.selecting && !m.hasMultiCursor() {
		s, e, ok := wordBoundsAt(m.buf, m.cur)
		if !ok {
			return
		}
		m.pushCursorHistory()
		m.anchor = s
		m.cur = e
		m.selecting = true
		m.scrollToCursor()
		return
	}
	needle := m.selectedText()
	if needle == "" || strings.ContainsRune(needle, '\n') {
		return
	}
	nRunes := []rune(needle)
	all := computeMatches(m.buf, nRunes, true)
	if len(all) == 0 {
		return
	}
	cs := m.allCursors()
	isTaken := func(mt findMatch) bool {
		ms := buffer.Pos{Line: mt.line, Col: mt.startCol}
		me := buffer.Pos{Line: mt.line, Col: mt.endCol}
		for _, c := range cs {
			s, e, _ := c.bounds()
			if s == ms && e == me {
				return true
			}
		}
		return false
	}

	_, primEnd, _ := m.primaryCursorState().bounds()
	startIdx := 0
	for i, mt := range all {
		p := buffer.Pos{Line: mt.line, Col: mt.startCol}
		if !buffer.Less(p, primEnd) {
			startIdx = i
			break
		}
	}
	for off := 0; off < len(all); off++ {
		mt := all[(startIdx+off)%len(all)]
		if isTaken(mt) {
			continue
		}
		nextCur := cursorState{
			anchor:    buffer.Pos{Line: mt.line, Col: mt.startCol},
			cur:       buffer.Pos{Line: mt.line, Col: mt.endCol},
			selecting: true,
		}
		m.pushCursorHistory()
		cs = append(cs, nextCur)
		m.setAllCursors(cs, len(cs)-1)
		m.scrollToCursor()
		return
	}
}

// selectAllOccurrences selects every occurrence of the current word/selection
// as multiple cursors (capped at 500).
func (m *Model) selectAllOccurrences() {
	if m.buf == nil {
		return
	}
	m.endCompletion()
	m.endSignature()
	if !m.selecting {
		s, e, ok := wordBoundsAt(m.buf, m.cur)
		if !ok {
			return
		}
		m.anchor, m.cur, m.selecting = s, e, true
	}
	needle := m.selectedText()
	if needle == "" || strings.ContainsRune(needle, '\n') {
		return
	}
	all := computeMatches(m.buf, []rune(needle), true)
	if len(all) == 0 {
		return
	}
	if len(all) > 500 {
		all = all[:500]
	}
	curStart, curEnd, _ := m.primaryCursorState().bounds()
	primaryIdx := 0
	cs := make([]cursorState, 0, len(all))
	for i, mt := range all {
		s := buffer.Pos{Line: mt.line, Col: mt.startCol}
		e := buffer.Pos{Line: mt.line, Col: mt.endCol}
		if s == curStart && e == curEnd {
			primaryIdx = i
		}
		cs = append(cs, cursorState{anchor: s, cur: e, selecting: true})
	}
	m.pushCursorHistory()
	m.setAllCursors(cs, primaryIdx)
	m.scrollToCursor()
}

// addCursorVertical adds a cursor one line above (delta < 0) or below (delta > 0)
// the topmost/bottommost existing cursor at the same visual column.
func (m *Model) addCursorVertical(delta int) {
	if m.buf == nil || delta == 0 {
		return
	}
	m.endCompletion()
	m.endSignature()
	cs := m.allCursors()
	ref := cs[0]
	for _, c := range cs[1:] {
		if (delta < 0 && c.cur.Line < ref.cur.Line) || (delta > 0 && c.cur.Line > ref.cur.Line) {
			ref = c
		}
	}
	targetLine := ref.cur.Line + delta
	if targetLine < 0 || targetLine >= m.buf.LineCount() {
		return
	}
	vc := visualCol(m.buf.Line(ref.cur.Line), ref.cur.Col)
	if ref.hasDesiredCol {
		vc = ref.desiredCol
	}
	col := runeColAtVisual(m.buf.Line(targetLine), vc)
	m.pushCursorHistory()
	cs = append(cs, cursorState{
		cur:           buffer.Pos{Line: targetLine, Col: col},
		desiredCol:    vc,
		hasDesiredCol: true,
	})
	m.setAllCursors(cs, len(cs)-1)
	m.scrollToCursor()
}

// toggleCursorAt adds a cursor at pos (or removes an existing cursor at pos)
// for Alt+Click multicursor support.
func (m *Model) toggleCursorAt(pos buffer.Pos) {
	if m.buf == nil {
		return
	}
	m.endCompletion()
	m.endSignature()
	pos = m.buf.Clamp(pos)
	cs := m.allCursors()
	if len(cs) > 1 {
		for i, c := range cs {
			if c.cur == pos {
				m.pushCursorHistory()
				cs = append(cs[:i], cs[i+1:]...)
				pIdx := 0
				if i == 0 {
					pIdx = 0
				}
				m.setAllCursors(cs, pIdx)
				return
			}
		}
	}
	m.pushCursorHistory()
	cs = append(cs, cursorState{cur: pos})
	m.setAllCursors(cs, len(cs)-1)
	m.scrollToCursor()
}

func moveCursorState(b *buffer.Buffer, c *cursorState, stroke string, pageH int) {
	switch stroke {
	case "up", "down", "pgup", "pgdown":
		if !c.hasDesiredCol {
			c.desiredCol = visualCol(b.Line(c.cur.Line), c.cur.Col)
			c.hasDesiredCol = true
		}
		targetLine := c.cur.Line
		switch stroke {
		case "up":
			targetLine--
		case "down":
			targetLine++
		case "pgup":
			targetLine -= pageH
		case "pgdown":
			targetLine += pageH
		}
		targetLine = max(0, min(targetLine, b.LineCount()-1))
		c.cur = buffer.Pos{
			Line: targetLine,
			Col:  runeColAtVisual(b.Line(targetLine), c.desiredCol),
		}
	case "left":
		c.hasDesiredCol = false
		if c.cur.Col > 0 {
			c.cur.Col--
		} else if c.cur.Line > 0 {
			c.cur = b.Clamp(buffer.Pos{Line: c.cur.Line - 1, Col: 1 << 30})
		}
	case "right":
		c.hasDesiredCol = false
		if c.cur.Col < len(b.Line(c.cur.Line)) {
			c.cur.Col++
		} else if c.cur.Line+1 < b.LineCount() {
			c.cur = buffer.Pos{Line: c.cur.Line + 1}
		}
	case "ctrl+left":
		c.hasDesiredCol = false
		c.cur = b.WordLeft(c.cur)
	case "ctrl+right":
		c.hasDesiredCol = false
		c.cur = b.WordRight(c.cur)
	case "home":
		c.hasDesiredCol = false
		c.cur.Col = 0
	case "end":
		c.hasDesiredCol = false
		c.cur.Col = len(b.Line(c.cur.Line))
	}
}

func shiftPosAfterEdit(p, oldEnd, newEnd buffer.Pos) buffer.Pos {
	if buffer.Less(p, oldEnd) {
		return p
	}
	if p.Line == oldEnd.Line {
		return buffer.Pos{Line: newEnd.Line, Col: newEnd.Col + (p.Col - oldEnd.Col)}
	}
	return buffer.Pos{Line: p.Line + (newEnd.Line - oldEnd.Line), Col: p.Col}
}

// editAllCursors executes fn for every cursor in reverse document order inside
// a single atomic undo step, shifting already-processed trailing cursors
// mathematically for any same-line or multi-line edits.
func (m *Model) editAllCursors(fn func(b *buffer.Buffer, c cursorState) (oldEnd buffer.Pos, next cursorState, edited bool)) bool {
	if m.buf == nil {
		return false
	}
	type entry struct {
		c       cursorState
		primary bool
	}
	raw := m.allCursors()
	entries := make([]entry, len(raw))
	for i, c := range raw {
		entries[i] = entry{c: c, primary: i == 0}
	}
	// Sort ascending by document position so iterating backwards is reverse document order.
	slices.SortStableFunc(entries, func(a, b entry) int {
		as, _, _ := a.c.bounds()
		bs, _, _ := b.c.bounds()
		if as.Line != bs.Line {
			return cmp.Compare(as.Line, bs.Line)
		}
		return cmp.Compare(as.Col, bs.Col)
	})

	anyEdited := false
	m.buf.Atomic(func() {
		for i := len(entries) - 1; i >= 0; i-- {
			oldEnd, next, edited := fn(m.buf, entries[i].c)
			entries[i].c = next
			if edited {
				anyEdited = true
				for j := i + 1; j < len(entries); j++ {
					entries[j].c.cur = shiftPosAfterEdit(entries[j].c.cur, oldEnd, next.cur)
					if entries[j].c.selecting {
						entries[j].c.anchor = shiftPosAfterEdit(entries[j].c.anchor, oldEnd, next.cur)
					}
				}
			}
		}
	})

	out := make([]cursorState, len(entries))
	primaryIdx := 0
	for i, e := range entries {
		out[i] = e.c
		if e.primary {
			primaryIdx = i
		}
	}
	m.setAllCursors(out, primaryIdx)
	m.scrollToCursor()
	return anyEdited
}

func (m *Model) multiCursorKey(stroke, text string) (edited bool, cmd tea.Cmd, handled bool) {
	if !m.hasMultiCursor() || m.buf == nil {
		return false, nil, false
	}
	b := m.buf

	if base, ok := shiftMovement(stroke); ok {
		cs := m.allCursors()
		for i := range cs {
			if !cs[i].selecting {
				cs[i].anchor, cs[i].selecting = cs[i].cur, true
			}
			moveCursorState(b, &cs[i], base, m.editorHeight())
		}
		m.setAllCursors(cs, 0)
		b.BreakUndoGroup()
		m.scrollToCursor()
		return false, nil, true
	}

	switch stroke {
	case "esc":
		m.clearExtraCursors()
		return false, nil, true
	case "ctrl+d":
		m.addNextOccurrence()
		return false, nil, true
	case "ctrl+u":
		m.undoCursorOp()
		return false, nil, true
	case "ctrl+alt+up":
		m.addCursorVertical(-1)
		return false, nil, true
	case "ctrl+alt+down":
		m.addCursorVertical(1)
		return false, nil, true
	case "left", "right":
		cs := m.allCursors()
		for i := range cs {
			if s, e, hasSel := cs[i].bounds(); hasSel {
				cs[i].selecting = false
				cs[i].hasDesiredCol = false
				cs[i].cur = s
				if stroke == "right" {
					cs[i].cur = e
				}
			} else {
				moveCursorState(b, &cs[i], stroke, m.editorHeight())
			}
		}
		m.setAllCursors(cs, 0)
		b.BreakUndoGroup()
		m.scrollToCursor()
		return false, nil, true
	case "up", "down", "home", "end", "pgup", "pgdown", "ctrl+left", "ctrl+right":
		cs := m.allCursors()
		for i := range cs {
			cs[i].selecting = false
			moveCursorState(b, &cs[i], stroke, m.editorHeight())
		}
		m.setAllCursors(cs, 0)
		b.BreakUndoGroup()
		m.scrollToCursor()
		return false, nil, true
	case "ctrl+c":
		return false, m.copyMultiSelection(), true
	case "ctrl+x":
		cmd = m.copyMultiSelection()
		edited = m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
			s, e, hasSel := c.bounds()
			if !hasSel {
				return c.cur, c, false
			}
			p := b.DeleteRange(s, e)
			return e, cursorState{cur: p}, true
		})
		return edited, cmd, true
	case "ctrl+v":
		s, err := m.clip.Read()
		if err != nil {
			if m.localClip != "" {
				return m.pasteMulti(m.localClip), nil, true
			}
			m.status = "clipboard: " + err.Error() + " (asking the terminal instead)"
			m.awaitingPaste = true
			return false, tea.ReadClipboard, true
		}
		return m.pasteMulti(s), nil, true
	case "ctrl+z":
		m.clearExtraCursors()
		m.clearSelection()
		if p, ok := b.Undo(); ok {
			m.cur, edited = b.Clamp(p), true
		}
		m.scrollToCursor()
		return edited, nil, true
	case "ctrl+y", "ctrl+shift+z":
		m.clearExtraCursors()
		m.clearSelection()
		if p, ok := b.Redo(); ok {
			m.cur, edited = b.Clamp(p), true
		}
		m.scrollToCursor()
		return edited, nil, true
	case "enter":
		edited = m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
			s, e, hasSel := c.bounds()
			p := c.cur
			oldEnd := c.cur
			if hasSel {
				p = b.DeleteRange(s, e)
				oldEnd = e
			}
			p = b.InsertNewline(p)
			return oldEnd, cursorState{cur: p}, true
		})
		return edited, nil, true
	case "tab":
		unit := m.indentUnit()
		edited = m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
			s, e, hasSel := c.bounds()
			p := c.cur
			oldEnd := c.cur
			if hasSel {
				p = b.DeleteRange(s, e)
				oldEnd = e
			}
			if unit == "\t" {
				p = b.Insert(p, '\t')
			} else {
				p = insertRunes(b, p, []rune(unit))
			}
			return oldEnd, cursorState{cur: p}, true
		})
		return edited, nil, true
	case "backspace":
		edited = m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
			s, e, hasSel := c.bounds()
			if hasSel {
				p := b.DeleteRange(s, e)
				return e, cursorState{cur: p}, true
			}
			if c.cur.Line == 0 && c.cur.Col == 0 {
				return c.cur, c, false
			}
			oldEnd := c.cur
			p := b.Backspace(c.cur)
			return oldEnd, cursorState{cur: p}, true
		})
		return edited, nil, true
	case "delete":
		edited = m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
			s, e, hasSel := c.bounds()
			if hasSel {
				p := b.DeleteRange(s, e)
				return e, cursorState{cur: p}, true
			}
			oldEnd := c.cur
			if c.cur.Col < len(b.Line(c.cur.Line)) {
				oldEnd = buffer.Pos{Line: c.cur.Line, Col: c.cur.Col + 1}
			} else if c.cur.Line+1 < b.LineCount() {
				oldEnd = buffer.Pos{Line: c.cur.Line + 1, Col: 0}
			} else {
				return c.cur, c, false
			}
			b.DeleteForward(c.cur)
			return oldEnd, cursorState{cur: c.cur}, true
		})
		return edited, nil, true
	case "ctrl+backspace", "ctrl+h":
		edited = m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
			s, e, hasSel := c.bounds()
			if hasSel {
				p := b.DeleteRange(s, e)
				return e, cursorState{cur: p}, true
			}
			target := b.WordLeft(c.cur)
			if target == c.cur {
				return c.cur, c, false
			}
			oldEnd := c.cur
			p := b.DeleteRange(target, c.cur)
			return oldEnd, cursorState{cur: p}, true
		})
		return edited, nil, true
	case "ctrl+delete":
		edited = m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
			s, e, hasSel := c.bounds()
			if hasSel {
				p := b.DeleteRange(s, e)
				return e, cursorState{cur: p}, true
			}
			target := b.WordRight(c.cur)
			if target == c.cur {
				return c.cur, c, false
			}
			p := b.DeleteRange(c.cur, target)
			return target, cursorState{cur: p}, true
		})
		return edited, nil, true
	default:
		if insertable(text) {
			rs := []rune(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"))
			edited = m.editAllCursors(func(b *buffer.Buffer, c cursorState) (buffer.Pos, cursorState, bool) {
				s, e, hasSel := c.bounds()
				p := c.cur
				oldEnd := c.cur
				if hasSel {
					p = b.DeleteRange(s, e)
					oldEnd = e
				}
				for _, r := range rs {
					if r == '\n' {
						p = b.InsertNewline(p)
					} else if r == '\t' || !unicode.IsControl(r) {
						p = b.Insert(p, r)
					}
				}
				return oldEnd, cursorState{cur: p}, true
			})
			return edited, nil, true
		}
	}
	return false, nil, false
}

func (m *Model) copyMultiSelection() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	cs := m.allCursors()
	slices.SortStableFunc(cs, func(a, b cursorState) int {
		as, _, _ := a.bounds()
		bs, _, _ := b.bounds()
		if as.Line != bs.Line {
			return cmp.Compare(as.Line, bs.Line)
		}
		return cmp.Compare(as.Col, bs.Col)
	})
	var parts []string
	for _, c := range cs {
		if s, e, ok := c.bounds(); ok {
			parts = append(parts, m.buf.TextRange(s, e))
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return m.copyText(strings.Join(parts, "\n"))
}

// pasteMulti distributes line i to cursor i when the pasted text has the exact
// same number of lines as active cursors; otherwise pastes the full text at
// every cursor.
func (m *Model) pasteMulti(text string) bool {
	if m.buf == nil || text == "" {
		return false
	}
	norm := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(norm, "\n")
	cs := m.allCursors()
	distribute := len(lines) == len(cs) && len(cs) > 1

	// Map each cursor's sorted document rank -> paste text.
	type entry struct {
		c       cursorState
		primary bool
	}
	entries := make([]entry, len(cs))
	for i, c := range cs {
		entries[i] = entry{c: c, primary: i == 0}
	}
	slices.SortStableFunc(entries, func(a, b entry) int {
		as, _, _ := a.c.bounds()
		bs, _, _ := b.c.bounds()
		if as.Line != bs.Line {
			return cmp.Compare(as.Line, bs.Line)
		}
		return cmp.Compare(as.Col, bs.Col)
	})

	edited := false
	m.buf.Atomic(func() {
		for i := len(entries) - 1; i >= 0; i-- {
			payload := norm
			if distribute {
				payload = lines[i]
			}
			c := entries[i].c
			s, e, hasSel := c.bounds()
			p := c.cur
			oldEnd := c.cur
			if hasSel {
				p = m.buf.DeleteRange(s, e)
				oldEnd = e
			}
			for _, r := range payload {
				if r == '\n' {
					p = m.buf.InsertNewline(p)
				} else if r == '\t' || !unicode.IsControl(r) {
					p = m.buf.Insert(p, r)
				}
			}
			entries[i].c = cursorState{cur: p}
			edited = true
			for j := i + 1; j < len(entries); j++ {
				entries[j].c.cur = shiftPosAfterEdit(entries[j].c.cur, oldEnd, p)
				if entries[j].c.selecting {
					entries[j].c.anchor = shiftPosAfterEdit(entries[j].c.anchor, oldEnd, p)
				}
			}
		}
	})
	out := make([]cursorState, len(entries))
	primaryIdx := 0
	for i, e := range entries {
		out[i] = e.c
		if e.primary {
			primaryIdx = i
		}
	}
	m.setAllCursors(out, primaryIdx)
	m.scrollToCursor()
	return edited
}

// applyExtraCursorCells marks all secondary cursors and selection ranges on
// line ln onto cells (in lockstep with lineCells).
func (m Model) applyExtraCursorCells(cells []cell, line []rune, ln int) []cell {
	if !m.hasMultiCursor() || m.focus != focusEditor {
		return cells
	}
	// Ensure trailing space cell exists if any secondary cursor sits at EOL or selects line break.
	needEnd := false
	for _, c := range m.tab.extraCursors {
		if c.cur.Line == ln && c.cur.Col >= len(line) {
			needEnd = true
		}
		if s, e, ok := c.bounds(); ok && ln >= s.Line && ln <= e.Line {
			if ln < e.Line {
				needEnd = true
			}
		}
	}
	lineCellCount := 0
	for _, r := range line {
		if r == '\t' {
			lineCellCount += tabWidth - lineCellCount%tabWidth
		} else {
			lineCellCount += runeCells(r)
		}
	}
	if needEnd && len(cells) <= lineCellCount {
		cells = append(cells, cell{r: ' ', span: -1})
	}

	// Build rune -> first cell index table.
	runeToCell := make([]int, len(line)+1)
	ci := 0
	for i, r := range line {
		runeToCell[i] = ci
		if r == '\t' {
			ci += tabWidth - ci%tabWidth
		} else {
			ci += runeCells(r)
		}
	}
	runeToCell[len(line)] = ci

	for _, c := range m.tab.extraCursors {
		if c.cur.Line == ln {
			col := max(0, min(c.cur.Col, len(line)))
			if idx := runeToCell[col]; idx < len(cells) {
				cells[idx].cursor = true
			}
		}
		if s, e, ok := c.bounds(); ok && ln >= s.Line && ln <= e.Line {
			from := 0
			if ln == s.Line {
				from = max(0, min(s.Col, len(line)))
			}
			to := len(line) + 1
			if ln == e.Line {
				to = max(0, min(e.Col, len(line)))
			}
			startCell := runeToCell[from]
			endCell := len(cells)
			if to <= len(line) {
				endCell = runeToCell[to]
			}
			for k := startCell; k < endCell && k < len(cells); k++ {
				cells[k].sel = true
			}
		}
	}
	return cells
}

// suppress unused import warning if utf8 isn't referenced directly.
var _ = utf8.RuneCountInString
