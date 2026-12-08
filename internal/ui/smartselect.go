package ui

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const defaultSmartSelectTimeout = 2 * time.Second

// selSpan is a half-open rune selection range [start, end) in a buffer.
type selSpan struct {
	start buffer.Pos
	end   buffer.Pos
}

// smartSelectState holds the transient state for Ctrl+K S (Smart Expand / Shrink
// Selection), backed by LSP textDocument/selectionRange when available and a
// pure-Go structural fallback otherwise.
type smartSelectState struct {
	origCur       buffer.Pos
	origAnchor    buffer.Pos
	origSelecting bool

	ranges []selSpan // strictly nested innermost -> outermost
	level  int       // current index in ranges (-1 = restored to original)
	source string    // "AST" or "structural"
	seq    int
}

// smartSelectMsg carries an async LSP textDocument/selectionRange response.
type smartSelectMsg struct {
	seq    int
	ranges []lsp.Range
	err    error
}

// startSmartSelect enters Smart Select transient mode, immediately expanding
// by 1 structural level (0ms latency) and asynchronously upgrading to the
// language server's AST chain when a ready server supports selectionRange.
func (m *Model) startSmartSelect() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	m.focus = focusEditor
	m.diagMode = false
	m.diagPop = nil
	m.hover = nil
	m.endCompletion()
	m.endSignature()

	m.smartSelSeq++
	seq := m.smartSelSeq

	var initSpan *selSpan
	if m.selecting && m.anchor != m.cur {
		s, e := orderPos(m.anchor, m.cur)
		initSpan = &selSpan{start: s, end: e}
	}

	ranges := computeStructuralRanges(m.buf, m.cur, initSpan)
	if len(ranges) == 0 {
		m.status = "nothing to select"
		return nil
	}

	st := &smartSelectState{
		origCur:       m.cur,
		origAnchor:    m.anchor,
		origSelecting: m.selecting,
		ranges:        ranges,
		level:         -1,
		source:        "structural",
		seq:           seq,
	}
	m.smartSel = st
	m.smartSelectExpand()

	return m.requestSmartSelectLSP(seq, m.smartSel.origCur)
}

func (m *Model) requestSmartSelectLSP(seq int, pos buffer.Pos) tea.Cmd {
	if m.buf == nil || m.lsp == nil {
		return nil
	}
	specs := lsp.ServersForFile(m.buf.Path)
	var client *lsp.Client
	for _, spec := range specs {
		c := m.lsp.clients[spec.Name]
		if c != nil && c.SelectionRangeProvider() {
			client = c
			break
		}
	}
	if client == nil {
		return nil
	}
	path := m.buf.Path
	lspPos := lsp.Position{
		Line:      pos.Line,
		Character: lsp.RuneColToUTF16(m.buf.Line(pos.Line), pos.Col),
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), defaultSmartSelectTimeout)
		defer cancel()
		ranges, err := client.SelectionRanges(ctx, path, lspPos)
		return smartSelectMsg{seq: seq, ranges: ranges, err: err}
	}
}

func (m *Model) handleSmartSelectMsg(msg smartSelectMsg) {
	st := m.smartSel
	if st == nil || st.seq != msg.seq || msg.err != nil || len(msg.ranges) == 0 || m.buf == nil {
		return
	}
	astSpans := convertLSPRanges(m.buf, msg.ranges)
	if len(astSpans) == 0 {
		return
	}
	// Preserve any initial selection boundary if the user started from a non-empty selection.
	var initSpan *selSpan
	if st.origSelecting && st.origAnchor != st.origCur {
		s, e := orderPos(st.origAnchor, st.origCur)
		initSpan = &selSpan{start: s, end: e}
	}
	astSpans = normalizeNestedSpans(astSpans, st.origCur, initSpan, m.buf)
	if len(astSpans) == 0 {
		return
	}

	// Keep the user's current visual expansion depth cleanly mapped onto the AST chain.
	prevLevel := st.level
	st.ranges = astSpans
	st.source = "AST"
	if prevLevel >= 0 {
		if prevLevel >= len(st.ranges) {
			prevLevel = len(st.ranges) - 1
		}
		st.level = prevLevel
		m.applySmartSelectSpan(st.ranges[st.level])
	}
}

// handleSmartSelectKey processes keystrokes while Smart Select transient mode
// is active. Returning handled=false exits transient mode while keeping the
// current selection so commands like Ctrl+C / Ctrl+X act on it immediately.
func (m *Model) handleSmartSelectKey(stroke, text string) bool {
	st := m.smartSel
	if st == nil {
		return false
	}
	switch stroke {
	case "right", "l", "+", "=", "space", "S", "shift+s", "alt+shift+right":
		m.smartSelectExpand()
		return true
	case "left", "h", "-", "backspace", "alt+shift+left":
		m.smartSelectShrink()
		return true
	case "enter":
		// Keep current selection and exit transient mode.
		m.smartSel = nil
		m.status = ""
		return true
	case "esc":
		// Cancel: restore original cursor/selection and exit transient mode.
		m.cur = st.origCur
		m.anchor = st.origAnchor
		m.selecting = st.origSelecting
		m.smartSel = nil
		m.status = ""
		m.scrollToCursor()
		return true
	}
	// Also accept text "+" / "=" / "-" / "l" / "h" / "S" when terminals send
	// shifted runes via Text rather than stroke.
	switch text {
	case "+", "=", "l", "S", " ":
		m.smartSelectExpand()
		return true
	case "-", "h":
		m.smartSelectShrink()
		return true
	}
	// Any other key (Ctrl+C, Ctrl+X, Ctrl+K, typing, etc.) keeps the selection
	// and falls through to normal editor key handling.
	m.smartSel = nil
	m.status = ""
	return false
}

func (m *Model) smartSelectExpand() {
	st := m.smartSel
	if st == nil || len(st.ranges) == 0 {
		return
	}
	if st.level+1 < len(st.ranges) {
		st.level++
		m.applySmartSelectSpan(st.ranges[st.level])
	}
}

func (m *Model) smartSelectShrink() {
	st := m.smartSel
	if st == nil {
		return
	}
	if st.level > 0 {
		st.level--
		m.applySmartSelectSpan(st.ranges[st.level])
		return
	}
	if st.level == 0 {
		st.level = -1
		m.cur = st.origCur
		m.anchor = st.origAnchor
		m.selecting = st.origSelecting
		m.scrollToCursor()
	}
}

func (m *Model) applySmartSelectSpan(sp selSpan) {
	m.anchor = sp.start
	m.cur = sp.end
	m.selecting = sp.start != sp.end
	m.scrollToCursor()
}

// --- Range Helpers & Pure-Go Structural Fallback ---

func orderPos(a, b buffer.Pos) (buffer.Pos, buffer.Pos) {
	if posLess(b, a) {
		return b, a
	}
	return a, b
}

func posLess(a, b buffer.Pos) bool {
	if a.Line != b.Line {
		return a.Line < b.Line
	}
	return a.Col < b.Col
}

func posLessEq(a, b buffer.Pos) bool {
	return a == b || posLess(a, b)
}

func spanContainsPos(sp selSpan, p buffer.Pos) bool {
	return posLessEq(sp.start, p) && posLessEq(p, sp.end)
}

func spanContainsSpan(outer, inner selSpan) bool {
	return posLessEq(outer.start, inner.start) && posLessEq(inner.end, outer.end)
}

func clampPos(buf *buffer.Buffer, p buffer.Pos) buffer.Pos {
	if buf == nil || buf.LineCount() == 0 {
		return buffer.Pos{}
	}
	if p.Line < 0 {
		return buffer.Pos{Line: 0, Col: 0}
	}
	if p.Line >= buf.LineCount() {
		last := buf.LineCount() - 1
		return buffer.Pos{Line: last, Col: len(buf.Line(last))}
	}
	n := len(buf.Line(p.Line))
	if p.Col < 0 {
		p.Col = 0
	}
	if p.Col > n {
		p.Col = n
	}
	return p
}

func convertLSPRanges(buf *buffer.Buffer, ranges []lsp.Range) []selSpan {
	out := make([]selSpan, 0, len(ranges))
	for _, r := range ranges {
		sLine := max(0, min(r.Start.Line, buf.LineCount()-1))
		eLine := max(0, min(r.End.Line, buf.LineCount()-1))
		sCol := lsp.UTF16ToRuneCol(buf.Line(sLine), r.Start.Character)
		eCol := lsp.UTF16ToRuneCol(buf.Line(eLine), r.End.Character)
		s := clampPos(buf, buffer.Pos{Line: sLine, Col: sCol})
		e := clampPos(buf, buffer.Pos{Line: eLine, Col: eCol})
		if posLess(s, e) {
			out = append(out, selSpan{start: s, end: e})
		}
	}
	return out
}

func spanSizeScore(buf *buffer.Buffer, sp selSpan) int {
	if sp.start.Line == sp.end.Line {
		return sp.end.Col - sp.start.Col
	}
	total := len(buf.Line(sp.start.Line)) - sp.start.Col + 1
	for l := sp.start.Line + 1; l < sp.end.Line; l++ {
		total += len(buf.Line(l)) + 1
	}
	total += sp.end.Col
	return total
}

func normalizeNestedSpans(candidates []selSpan, cur buffer.Pos, initSpan *selSpan, buf *buffer.Buffer) []selSpan {
	if buf == nil || buf.LineCount() == 0 {
		return nil
	}
	filtered := make([]selSpan, 0, len(candidates))
	seen := make(map[selSpan]struct{}, len(candidates))
	for _, c := range candidates {
		c.start = clampPos(buf, c.start)
		c.end = clampPos(buf, c.end)
		if !posLess(c.start, c.end) {
			continue
		}
		if initSpan != nil {
			if !spanContainsSpan(c, *initSpan) || c == *initSpan {
				continue
			}
		} else if !spanContainsPos(c, cur) {
			continue
		}
		if _, dup := seen[c]; dup {
			continue
		}
		seen[c] = struct{}{}
		filtered = append(filtered, c)
	}
	sort.Slice(filtered, func(i, j int) bool {
		si := spanSizeScore(buf, filtered[i])
		sj := spanSizeScore(buf, filtered[j])
		if si != sj {
			return si < sj
		}
		if filtered[i].start != filtered[j].start {
			return posLess(filtered[i].start, filtered[j].start)
		}
		return posLess(filtered[i].end, filtered[j].end)
	})
	var chain []selSpan
	for _, c := range filtered {
		if len(chain) == 0 {
			chain = append(chain, c)
			continue
		}
		prev := chain[len(chain)-1]
		if spanContainsSpan(c, prev) && c != prev {
			chain = append(chain, c)
		}
	}
	return chain
}

func isChainRune(r rune) bool {
	return isIdentRune(r) || r == '.'
}

// computeStructuralRanges builds a nested syntax-like expansion chain in pure
// Go: word -> dotted chain -> string inner/outer -> nested brackets/braces
// inner/outer & block headers -> trimmed/full line -> document.
func computeStructuralRanges(buf *buffer.Buffer, cur buffer.Pos, initSpan *selSpan) []selSpan {
	if buf == nil || buf.LineCount() == 0 {
		return nil
	}
	cur = clampPos(buf, cur)
	var cands []selSpan

	line := buf.Line(cur.Line)
	// 1. Word / identifier under cursor.
	if wStart, wEnd, ok := wordSpanAt(line, cur.Col, isIdentRune); ok {
		cands = append(cands, selSpan{
			start: buffer.Pos{Line: cur.Line, Col: wStart},
			end:   buffer.Pos{Line: cur.Line, Col: wEnd},
		})
	}
	// 2. Dotted / member chain (e.g. foo.bar.baz).
	if cStart, cEnd, ok := wordSpanAt(line, cur.Col, isChainRune); ok {
		for cStart < cEnd && line[cStart] == '.' {
			cStart++
		}
		for cEnd > cStart && line[cEnd-1] == '.' {
			cEnd--
		}
		if cStart < cEnd {
			cands = append(cands, selSpan{
				start: buffer.Pos{Line: cur.Line, Col: cStart},
				end:   buffer.Pos{Line: cur.Line, Col: cEnd},
			})
		}
	}
	// 3. Quoted string on the current line (inner, then outer).
	if inner, outer, ok := enclosingQuoteOnLine(line, cur.Line, cur.Col); ok {
		if posLess(inner.start, inner.end) {
			cands = append(cands, inner)
		}
		cands = append(cands, outer)
	}
	// 4. Current trimmed line and full line.
	if len(line) > 0 {
		trimL, trimR := 0, len(line)
		for trimL < trimR && unicode.IsSpace(line[trimL]) {
			trimL++
		}
		for trimR > trimL && unicode.IsSpace(line[trimR-1]) {
			trimR--
		}
		if trimL < trimR {
			cands = append(cands, selSpan{
				start: buffer.Pos{Line: cur.Line, Col: trimL},
				end:   buffer.Pos{Line: cur.Line, Col: trimR},
			})
		}
		cands = append(cands, selSpan{
			start: buffer.Pos{Line: cur.Line, Col: 0},
			end:   buffer.Pos{Line: cur.Line, Col: len(line)},
		})
	}
	// 5. Enclosing delimiter pairs (), [], {} across lines (inner, outer, and
	//    for multi-line {}, the header line + block).
	cands = append(cands, enclosingDelimiterSpans(buf, cur)...)

	// 6. Full document.
	lastLine := buf.LineCount() - 1
	cands = append(cands, selSpan{
		start: buffer.Pos{Line: 0, Col: 0},
		end:   buffer.Pos{Line: lastLine, Col: len(buf.Line(lastLine))},
	})

	return normalizeNestedSpans(cands, cur, initSpan, buf)
}

func wordSpanAt(line []rune, col int, match func(rune) bool) (int, int, bool) {
	if len(line) == 0 {
		return 0, 0, false
	}
	idx := col
	if idx >= len(line) || !match(line[idx]) {
		if idx > 0 && match(line[idx-1]) {
			idx--
		} else {
			return 0, 0, false
		}
	}
	start := idx
	for start > 0 && match(line[start-1]) {
		start--
	}
	end := idx + 1
	for end < len(line) && match(line[end]) {
		end++
	}
	return start, end, start < end
}

func enclosingQuoteOnLine(line []rune, lineNum, col int) (inner, outer selSpan, ok bool) {
	type qpair struct{ l, r int }
	var pairs []qpair
	var openQuote rune
	openIdx := -1
	for i := 0; i < len(line); i++ {
		r := line[i]
		if openQuote != 0 {
			if r == '\\' && openQuote != '`' && i+1 < len(line) {
				i++
				continue
			}
			if r == openQuote {
				pairs = append(pairs, qpair{l: openIdx, r: i})
				openQuote = 0
				openIdx = -1
			}
		} else if r == '"' || r == '\'' || r == '`' {
			openQuote = r
			openIdx = i
		}
	}
	for _, p := range pairs {
		if col >= p.l && col <= p.r+1 {
			inner = selSpan{
				start: buffer.Pos{Line: lineNum, Col: p.l + 1},
				end:   buffer.Pos{Line: lineNum, Col: p.r},
			}
			outer = selSpan{
				start: buffer.Pos{Line: lineNum, Col: p.l},
				end:   buffer.Pos{Line: lineNum, Col: p.r + 1},
			}
			return inner, outer, true
		}
	}
	return selSpan{}, selSpan{}, false
}

func matchingClose(open rune) rune {
	switch open {
	case '(':
		return ')'
	case '[':
		return ']'
	case '{':
		return '}'
	default:
		return 0
	}
}

func enclosingDelimiterSpans(buf *buffer.Buffer, cur buffer.Pos) []selSpan {
	type openEntry struct {
		ch  rune
		pos buffer.Pos
	}
	// Scan a generous window around cur (up to 400 lines each way) so even huge
	// files stay instantaneous while finding enclosing functions/structs/blocks.
	startLine := max(0, cur.Line-400)
	endLine := min(buf.LineCount()-1, cur.Line+400)

	var stack []openEntry
	var out []selSpan

	for l := startLine; l <= endLine; l++ {
		runes := buf.Line(l)
		var inQuote rune
		for c := 0; c < len(runes); c++ {
			r := runes[c]
			if inQuote != 0 {
				if r == '\\' && inQuote != '`' && c+1 < len(runes) {
					c++
					continue
				}
				if r == inQuote {
					inQuote = 0
				}
				continue
			}
			if r == '"' || r == '\'' || r == '`' {
				inQuote = r
				continue
			}
			// Skip line comments //
			if r == '/' && c+1 < len(runes) && runes[c+1] == '/' {
				break
			}
			switch r {
			case '(', '[', '{':
				stack = append(stack, openEntry{ch: r, pos: buffer.Pos{Line: l, Col: c}})
			case ')', ']', '}':
				for k := len(stack) - 1; k >= 0; k-- {
					if matchingClose(stack[k].ch) == r {
						open := stack[k]
						stack = stack[:k]
						outer := selSpan{
							start: open.pos,
							end:   buffer.Pos{Line: l, Col: c + 1},
						}
						if spanContainsPos(outer, cur) {
							innerStart := buffer.Pos{Line: open.pos.Line, Col: open.pos.Col + 1}
							innerEnd := buffer.Pos{Line: l, Col: c}
							if posLess(innerStart, innerEnd) {
								out = append(out, selSpan{start: innerStart, end: innerEnd})
							}
							out = append(out, outer)
							// For brace blocks (e.g. func/if/for), also include the opening header line.
							if open.ch == '{' && open.pos.Line < l {
								hdrLine := buf.Line(open.pos.Line)
								indent := 0
								for indent < len(hdrLine) && unicode.IsSpace(hdrLine[indent]) {
									indent++
								}
								if indent < open.pos.Col {
									out = append(out, selSpan{
										start: buffer.Pos{Line: open.pos.Line, Col: indent},
										end:   outer.end,
									})
								}
								if strings.TrimSpace(string(hdrLine)) != "" && indent > 0 {
									out = append(out, selSpan{
										start: buffer.Pos{Line: open.pos.Line, Col: 0},
										end:   outer.end,
									})
								}
							}
						}
						break
					}
				}
			}
		}
	}
	return out
}
