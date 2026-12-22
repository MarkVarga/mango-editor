package ui

import (
	"unicode"

	"charm.land/lipgloss/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

var bracketMatchStyle = lipgloss.NewStyle().Underline(true).Bold(true)

// pairClose maps an opening delimiter to its auto-closed partner.
func pairClose(open rune) (rune, bool) {
	switch open {
	case '(':
		return ')', true
	case '{':
		return '}', true
	case '[':
		return ']', true
	case '"':
		return '"', true
	case '\'':
		return '\'', true
	default:
		return 0, false
	}
}

func isClosingDelim(r rune) bool {
	return r == ')' || r == '}' || r == ']'
}

func isQuoteDelim(r rune) bool {
	return r == '"' || r == '\''
}

func canAutoCloseBefore(next rune, hasNext bool) bool {
	if !hasNext {
		return true
	}
	if unicode.IsSpace(next) {
		return true
	}
	switch next {
	case ')', '}', ']', ',', ';', ':', '.':
		return true
	}
	return false
}

// tryAutoPair handles single-rune auto-closing and closing-delimiter skip-over.
// Returns (handled, edited).
func (m *Model) tryAutoPair(r rune) (handled, edited bool) {
	b := m.buf
	if b == nil {
		return false, false
	}
	line := b.Line(m.cur.Line)
	hasNext := m.cur.Col < len(line)
	var next rune
	if hasNext {
		next = line[m.cur.Col]
	}
	hasPrev := m.cur.Col > 0
	var prev rune
	if hasPrev {
		prev = line[m.cur.Col-1]
	}

	// Skip over an already-present closing bracket or quote.
	if (isClosingDelim(r) || isQuoteDelim(r)) && hasNext && next == r && prev != '\\' {
		m.cur.Col++
		return true, false
	}

	closeR, isOpen := pairClose(r)
	if !isOpen {
		return false, false
	}

	// Avoid closing quotes after word characters (e.g. "don't", "it's") or backslash escapes.
	if isQuoteDelim(r) && hasPrev && (prev == '\\' || unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_') {
		return false, false
	}
	if !canAutoCloseBefore(next, hasNext) {
		return false, false
	}

	b.Atomic(func() {
		afterOpen := b.Insert(m.cur, r)
		b.Insert(afterOpen, closeR)
		m.cur = afterOpen
	})
	return true, true
}

// tryPairBackspace deletes both delimiters when Backspace is pressed between an
// empty pair like (|), {|}, [|], "|", '|'.
func (m *Model) tryPairBackspace() bool {
	b := m.buf
	if b == nil || m.cur.Col <= 0 {
		return false
	}
	line := b.Line(m.cur.Line)
	if m.cur.Col >= len(line) {
		return false
	}
	closeR, ok := pairClose(line[m.cur.Col-1])
	if !ok || line[m.cur.Col] != closeR {
		return false
	}
	b.Atomic(func() {
		b.DeleteForward(m.cur)
		m.cur = b.Backspace(m.cur)
	})
	return true
}

// jumpToMatchingBracket moves the cursor to the matching opening/closing
// bracket of the delimiter under or immediately before the cursor.
func (m *Model) jumpToMatchingBracket() bool {
	if m.buf == nil {
		return false
	}
	a, b, ok := matchingBracket(m.buf, m.cur)
	if !ok {
		m.status = "no matching bracket"
		return false
	}
	target := b
	if m.cur == b {
		target = a
	}
	if target != m.cur {
		m.pushBack(place{path: m.buf.Path, pos: m.cur})
	}
	m.clearSelection()
	m.clearExtraCursors()
	m.cur = m.buf.Clamp(target)
	m.scrollToCursor()
	return true
}

const maxBracketScanLines = 500

// matchingBracket returns the positions of the bracket at or immediately before
// cur and its matching partner, if any.
func matchingBracket(b *buffer.Buffer, cur buffer.Pos) (buffer.Pos, buffer.Pos, bool) {
	if b == nil || cur.Line < 0 || cur.Line >= b.LineCount() {
		return buffer.Pos{}, buffer.Pos{}, false
	}
	line := b.Line(cur.Line)

	check := func(col int) (buffer.Pos, buffer.Pos, bool) {
		if col < 0 || col >= len(line) {
			return buffer.Pos{}, buffer.Pos{}, false
		}
		r := line[col]
		start := buffer.Pos{Line: cur.Line, Col: col}
		switch r {
		case '(', '{', '[':
			partner, _ := pairClose(r)
			if end, ok := scanBracketForward(b, start, r, partner); ok {
				return start, end, true
			}
		case ')', '}', ']':
			openR := bracketOpenFor(r)
			if end, ok := scanBracketBackward(b, start, openR, r); ok {
				return start, end, true
			}
		}
		return buffer.Pos{}, buffer.Pos{}, false
	}

	if a, bp, ok := check(cur.Col); ok {
		return a, bp, true
	}
	return check(cur.Col - 1)
}

func bracketOpenFor(closeR rune) rune {
	switch closeR {
	case ')':
		return '('
	case '}':
		return '{'
	case ']':
		return '['
	default:
		return 0
	}
}

func scanBracketForward(b *buffer.Buffer, start buffer.Pos, openR, closeR rune) (buffer.Pos, bool) {
	depth := 0
	maxLine := min(b.LineCount()-1, start.Line+maxBracketScanLines)
	for ln := start.Line; ln <= maxLine; ln++ {
		line := b.Line(ln)
		colStart := 0
		if ln == start.Line {
			colStart = start.Col
		}
		for col := colStart; col < len(line); col++ {
			switch line[col] {
			case openR:
				depth++
			case closeR:
				depth--
				if depth == 0 {
					return buffer.Pos{Line: ln, Col: col}, true
				}
			}
		}
	}
	return buffer.Pos{}, false
}

func scanBracketBackward(b *buffer.Buffer, start buffer.Pos, openR, closeR rune) (buffer.Pos, bool) {
	depth := 0
	minLine := max(0, start.Line-maxBracketScanLines)
	for ln := start.Line; ln >= minLine; ln-- {
		line := b.Line(ln)
		colStart := len(line) - 1
		if ln == start.Line {
			colStart = start.Col
		}
		for col := colStart; col >= 0; col-- {
			switch line[col] {
			case closeR:
				depth++
			case openR:
				depth--
				if depth == 0 {
					return buffer.Pos{Line: ln, Col: col}, true
				}
			}
		}
	}
	return buffer.Pos{}, false
}

// applyBracketMatchCells marks cells at bracketA / bracketB on ln.
func applyBracketMatchCells(cells []cell, line []rune, ln int, hasMatch bool, a, b buffer.Pos) {
	if !hasMatch {
		return
	}
	markRuneCol := func(pos buffer.Pos) {
		if pos.Line != ln || pos.Col < 0 || pos.Col >= len(line) {
			return
		}
		vc := visualCol(line, pos.Col)
		if vc >= 0 && vc < len(cells) {
			cells[vc].bracket = true
		}
	}
	markRuneCol(a)
	markRuneCol(b)
}
