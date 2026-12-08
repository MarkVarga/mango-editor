package ui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

// snippetStop is one tabstop in a parsed snippet, with rune offsets into text.
type snippetStop struct {
	index      int // 1, 2, ... in order; 0 is the final exit stop
	start, end int // rune offsets in parsedSnippet.text
}

// parsedSnippet is the expanded plain text and ordered tabstops of an LSP snippet.
type parsedSnippet struct {
	text  string
	stops []snippetStop
}

// parseSnippet parses LSP snippet syntax into plain text and tabstops:
// placeholders (${1:name}) record their span, choices (${1|a,b|}) keep the
// first option and record its span, bare tabstops ($1, ${1}, $0) record a
// zero-width stop, and \$ \} \\ are unescaped.
func parseSnippet(s string) parsedSnippet {
	r := []rune(s)
	var out []rune
	var stops []snippetStop
	parseSnippetRun(r, 0, false, &out, &stops)
	return parsedSnippet{text: string(out), stops: orderStops(stops)}
}

func parseSnippetRun(r []rune, i int, inBrace bool, out *[]rune, stops *[]snippetStop) int {
	for i < len(r) {
		c := r[i]
		switch {
		case c == '\\' && i+1 < len(r) && (r[i+1] == '$' || r[i+1] == '}' || r[i+1] == '\\'):
			*out = append(*out, r[i+1])
			i += 2
		case c == '}' && inBrace:
			return i + 1
		case c == '$' && i+1 < len(r) && r[i+1] >= '0' && r[i+1] <= '9':
			j := i + 1
			for j < len(r) && r[j] >= '0' && r[j] <= '9' {
				j++
			}
			idx, _ := strconv.Atoi(string(r[i+1 : j]))
			pos := len(*out)
			*stops = append(*stops, snippetStop{index: idx, start: pos, end: pos})
			i = j
		case c == '$' && i+1 < len(r) && r[i+1] == '{':
			j := i + 2
			for j < len(r) && r[j] >= '0' && r[j] <= '9' {
				j++
			}
			if j == i+2 {
				*out = append(*out, c)
				i++
				continue
			}
			idx, _ := strconv.Atoi(string(r[i+2 : j]))
			start := len(*out)
			switch {
			case j < len(r) && r[j] == ':':
				i = parseSnippetRun(r, j+1, true, out, stops)
				*stops = append(*stops, snippetStop{index: idx, start: start, end: len(*out)})
			case j < len(r) && r[j] == '|':
				k := j + 1
				for k < len(r) && r[k] != ',' && r[k] != '|' {
					if r[k] == '\\' && k+1 < len(r) {
						k++
					}
					*out = append(*out, r[k])
					k++
				}
				for k < len(r) && r[k] != '}' {
					k++
				}
				*stops = append(*stops, snippetStop{index: idx, start: start, end: len(*out)})
				i = min(k+1, len(r))
			default: // ${1} or ${0}
				for j < len(r) && r[j] != '}' {
					j++
				}
				*stops = append(*stops, snippetStop{index: idx, start: start, end: start})
				i = min(j+1, len(r))
			}
		default:
			*out = append(*out, c)
			i++
		}
	}
	return i
}

// orderStops sorts stops by ascending index with 0 last, keeping the first
// occurrence of each tabstop index.
func orderStops(stops []snippetStop) []snippetStop {
	if len(stops) == 0 {
		return nil
	}
	seen := map[int]bool{}
	var out []snippetStop
	for _, st := range stops {
		if seen[st.index] {
			continue
		}
		seen[st.index] = true
		out = append(out, st)
	}
	slices.SortStableFunc(out, func(a, b snippetStop) int {
		if a.index == b.index {
			return 0
		}
		if a.index == 0 {
			return 1
		}
		if b.index == 0 {
			return -1
		}
		return a.index - b.index
	})
	return out
}

// indentSnippet prepends indent after every '\n' in p.text and shifts tabstop
// rune offsets to match.
func indentSnippet(p parsedSnippet, indent string) parsedSnippet {
	if indent == "" || !strings.Contains(p.text, "\n") {
		return p
	}
	rs := []rune(p.text)
	ind := []rune(indent)
	// Map each original rune offset (0..len(rs)) to its new rune offset.
	offsetMap := make([]int, len(rs)+1)
	var out []rune
	for i, r := range rs {
		offsetMap[i] = len(out)
		out = append(out, r)
		if r == '\n' {
			out = append(out, ind...)
		}
	}
	offsetMap[len(rs)] = len(out)
	stops := make([]snippetStop, len(p.stops))
	for i, st := range p.stops {
		stops[i] = snippetStop{
			index: st.index,
			start: offsetMap[min(st.start, len(rs))],
			end:   offsetMap[min(st.end, len(rs))],
		}
	}
	return parsedSnippet{text: string(out), stops: stops}
}

// leadingIndent returns the leading spaces/tabs of line.
func leadingIndent(line []rune) string {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return string(line[:i])
}

// advancePos computes the buffer position reached by inserting rs[:runeOff] at origin.
func advancePos(origin buffer.Pos, rs []rune, runeOff int) buffer.Pos {
	p := origin
	n := min(max(0, runeOff), len(rs))
	for i := 0; i < n; i++ {
		if rs[i] == '\n' {
			p.Line++
			p.Col = 0
		} else {
			p.Col++
		}
	}
	return p
}

// tabstop is a live tabstop in buffer coordinates.
type tabstop struct {
	index      int
	start, end buffer.Pos
}

// snippetSession tracks an active snippet expansion in one tab.
type snippetSession struct {
	tab   *tab
	stops []tabstop
	cur   int
}

// buildSnippetSession converts parsed stops into buffer coordinates relative
// to origin. If there are no non-zero tabstops, sess is nil and initialCur is
// the $0 position (or end of inserted text).
func buildSnippetSession(t *tab, origin buffer.Pos, p parsedSnippet) (sess *snippetSession, initialCur buffer.Pos) {
	rs := cleanInsert(p.text)
	endPos := advancePos(origin, rs, len(rs))
	if len(p.stops) == 0 {
		return nil, endPos
	}
	// Only a $0 stop -> place cursor at $0 without keeping a session alive.
	if len(p.stops) == 1 && p.stops[0].index == 0 {
		return nil, advancePos(origin, rs, p.stops[0].start)
	}
	stops := make([]tabstop, 0, len(p.stops)+1)
	hasZero := false
	for _, st := range p.stops {
		if st.index == 0 {
			hasZero = true
		}
		stops = append(stops, tabstop{
			index: st.index,
			start: advancePos(origin, rs, st.start),
			end:   advancePos(origin, rs, st.end),
		})
	}
	if !hasZero {
		stops = append(stops, tabstop{index: 0, start: endPos, end: endPos})
	}
	return &snippetSession{tab: t, stops: stops, cur: 0}, stops[0].end
}

// selectStop places the cursor/selection on the current tabstop. Landing on
// the final $0 stop ends the snippet session.
func (m *Model) selectStop() {
	s := m.snip
	if s == nil || m.buf == nil || s.cur < 0 || s.cur >= len(s.stops) {
		m.snip = nil
		return
	}
	st := s.stops[s.cur]
	st.start = m.buf.Clamp(st.start)
	st.end = m.buf.Clamp(st.end)
	s.stops[s.cur] = st
	if st.start != st.end {
		m.anchor = st.start
		m.cur = st.end
		m.selecting = true
	} else {
		m.clearSelection()
		m.cur = st.start
	}
	m.scrollToCursor()
	if s.cur == len(s.stops)-1 && st.index == 0 {
		m.snip = nil
	}
}

func (m *Model) snippetNext() bool {
	if m.snip == nil || m.snip.tab != m.tab {
		return false
	}
	if m.snip.cur+1 >= len(m.snip.stops) {
		m.snip = nil
		return false
	}
	m.snip.cur++
	m.selectStop()
	return true
}

func (m *Model) snippetPrev() bool {
	if m.snip == nil || m.snip.tab != m.tab {
		return false
	}
	if m.snip.cur > 0 {
		m.snip.cur--
	}
	m.selectStop()
	return true
}

// snippetAdjust updates active and subsequent tabstop positions after an edit,
// or ends the session if the cursor left the active tabstop.
func (m *Model) snippetAdjust(oldLines, oldEndLineLen int, edited bool) {
	s := m.snip
	if s == nil {
		return
	}
	if s.tab != m.tab || m.buf == nil || m.focus != focusEditor {
		m.snip = nil
		return
	}
	st := &s.stops[s.cur]
	if edited {
		dLines := m.buf.LineCount() - oldLines
		oldEnd := st.end
		newEndLine := oldEnd.Line + dLines
		if newEndLine < 0 || newEndLine >= m.buf.LineCount() {
			m.snip = nil
			return
		}
		dCols := len(m.buf.Line(newEndLine)) - oldEndLineLen
		if dLines == 0 {
			st.end.Col = max(st.start.Col, st.end.Col+dCols)
		} else {
			st.end = m.cur
		}
		for i := range s.stops {
			if i == s.cur {
				continue
			}
			o := &s.stops[i]
			if dLines == 0 {
				if o.start.Line == oldEnd.Line && o.start.Col >= oldEnd.Col {
					o.start.Col = max(0, o.start.Col+dCols)
					if o.end.Line == oldEnd.Line {
						o.end.Col = max(o.start.Col, o.end.Col+dCols)
					}
				}
			} else {
				if o.start.Line > oldEnd.Line {
					o.start.Line += dLines
					o.end.Line += dLines
				} else if o.start.Line == oldEnd.Line && o.start.Col >= oldEnd.Col {
					o.start.Line += dLines
					o.start.Col = max(0, o.start.Col+dCols)
					o.end.Line += dLines
					if o.end.Line == newEndLine {
						o.end.Col = max(o.start.Col, o.end.Col+dCols)
					}
				}
			}
		}
	}
	// If the cursor moved completely outside the active stop, exit the session.
	if buffer.Less(m.cur, st.start) || buffer.Less(st.end, m.cur) {
		m.snip = nil
	}
}

func (s *snippetSession) shiftByEdits(b *buffer.Buffer, edits []lsp.TextEdit) {
	if s == nil {
		return
	}
	for i := range s.stops {
		s.stops[i].start = shiftCursor(b, edits, s.stops[i].start)
		s.stops[i].end = shiftCursor(b, edits, s.stops[i].end)
	}
}
