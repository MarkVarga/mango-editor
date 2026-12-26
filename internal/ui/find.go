package ui

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

// findMatch is one half-open rune-column match on a single line.
type findMatch struct {
	line     int
	startCol int
	endCol   int
}

// findBar is the modal in-file Find & Replace overlay (Ctrl+F / Ctrl+H).
type findBar struct {
	query         []rune
	qCur          int
	qAllSel       bool
	replace       []rune
	rCur          int
	rAllSel       bool
	showReplace   bool
	focusReplace  bool
	caseSensitive bool
	useRegex      bool
	wholeWord     bool
	regexErr      string
	matches       []findMatch
	cur           int // index into matches; -1 when none
	origin        buffer.Pos
}

var (
	findMatchBg    = lipgloss.Color("#613214") // warm amber for other matches
	findCurMatchBg = lipgloss.Color("#9E6A03") // brighter gold for active match
	findLabelStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
)

func isSearchWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func checkWholeWord(line []rune, startCol, endCol int) bool {
	if startCol > 0 && isSearchWordRune(line[startCol-1]) {
		return false
	}
	if endCol < len(line) && isSearchWordRune(line[endCol]) {
		return false
	}
	return true
}

func compileSearchRegex(pattern string, caseSensitive bool) (*regexp.Regexp, error) {
	if !caseSensitive {
		pattern = "(?i)" + pattern
	}
	return regexp.Compile(pattern)
}

func byteOffsetsToRuneCols(s string, bStart, bEnd int) (int, int) {
	rStart := utf8.RuneCountInString(s[:bStart])
	rEnd := rStart + utf8.RuneCountInString(s[bStart:bEnd])
	return rStart, rEnd
}

// findLineMatches finds all non-overlapping matches on a single line using
// literal or regex mode, with optional case sensitivity and whole-word checks.
func findLineMatches(line []rune, query []rune, caseSensitive, wholeWord bool, re *regexp.Regexp) [][2]int {
	if re != nil {
		s := string(line)
		locs := re.FindAllStringIndex(s, -1)
		if len(locs) == 0 {
			return nil
		}
		var out [][2]int
		for _, loc := range locs {
			if loc[0] == loc[1] {
				continue // skip zero-width regex matches to avoid infinite loops
			}
			sc, ec := byteOffsetsToRuneCols(s, loc[0], loc[1])
			if wholeWord && !checkWholeWord(line, sc, ec) {
				continue
			}
			out = append(out, [2]int{sc, ec})
		}
		return out
	}
	if len(query) == 0 || len(line) < len(query) {
		return nil
	}
	needle := query
	if !caseSensitive {
		needle = make([]rune, len(query))
		for i, r := range query {
			needle[i] = unicode.ToLower(r)
		}
	}
	n := len(needle)
	var out [][2]int
	for col := 0; col <= len(line)-n; {
		matched := true
		for j := 0; j < n; j++ {
			r := line[col+j]
			if !caseSensitive {
				r = unicode.ToLower(r)
			}
			if r != needle[j] {
				matched = false
				break
			}
		}
		if matched {
			if !wholeWord || checkWholeWord(line, col, col+n) {
				out = append(out, [2]int{col, col + n})
				col += n
				continue
			}
		}
		col++
	}
	return out
}

// computeMatches finds all non-overlapping occurrences of query in b.
func computeMatches(b *buffer.Buffer, query []rune, caseSensitive bool) []findMatch {
	ms, _ := computeMatchesExt(b, query, caseSensitive, false, false)
	return ms
}

func computeMatchesExt(b *buffer.Buffer, query []rune, caseSensitive, useRegex, wholeWord bool) ([]findMatch, error) {
	if b == nil || len(query) == 0 {
		return nil, nil
	}
	var re *regexp.Regexp
	if useRegex {
		var err error
		re, err = compileSearchRegex(string(query), caseSensitive)
		if err != nil {
			return nil, err
		}
	}
	var out []findMatch
	for ln := 0; ln < b.LineCount(); ln++ {
		line := b.Line(ln)
		for _, span := range findLineMatches(line, query, caseSensitive, wholeWord, re) {
			out = append(out, findMatch{line: ln, startCol: span[0], endCol: span[1]})
		}
	}
	return out, nil
}

// openFind opens (or re-focuses) the Find / Replace bar.
func (m *Model) openFind(withReplace bool) {
	if m.buf == nil {
		return
	}
	m.hover = nil
	m.pick = nil
	m.actions = nil
	m.rename = nil
	m.endCompletion()
	m.endSignature()
	m.snip = nil

	// Pre-fill from single-line selection if present, else reuse lastFindQuery.
	initial := m.lastFindQuery
	if start, end, ok := m.selection(); ok && start.Line == end.Line && end.Col > start.Col {
		initial = string(m.buf.Line(start.Line)[start.Col:end.Col])
	}
	rs := cleanRenameText(initial)

	if m.find != nil {
		if withReplace {
			m.find.showReplace = true
			m.find.focusReplace = true
		} else {
			m.find.focusReplace = false
			m.find.qAllSel = len(m.find.query) > 0
			m.find.qCur = len(m.find.query)
		}
		return
	}

	f := &findBar{
		query:         rs,
		qCur:          len(rs),
		qAllSel:       len(rs) > 0,
		showReplace:   withReplace,
		focusReplace:  false,
		caseSensitive: m.lastFindCase,
		cur:           -1,
		origin:        m.cur,
	}
	m.find = f
	m.refreshFind(true)
}

// refreshFind recomputes matches and, when jumpFromOrigin is true, selects the
// first match at or after f.origin (wrapping to 0).
func (m *Model) refreshFind(jumpFromOrigin bool) {
	f := m.find
	if f == nil || m.buf == nil {
		return
	}
	m.lastFindQuery = string(f.query)
	m.lastFindCase = f.caseSensitive
	var err error
	f.matches, err = computeMatchesExt(m.buf, f.query, f.caseSensitive, f.useRegex, f.wholeWord)
	if err != nil {
		f.regexErr = err.Error()
		f.cur = -1
		return
	}
	f.regexErr = ""
	if len(f.matches) == 0 {
		f.cur = -1
		return
	}
	if jumpFromOrigin {
		idx := 0
		for i, mt := range f.matches {
			if mt.line > f.origin.Line || (mt.line == f.origin.Line && mt.startCol >= f.origin.Col) {
				idx = i
				break
			}
		}
		f.cur = idx
	} else {
		f.cur = max(0, min(f.cur, len(f.matches)-1))
	}
	m.jumpToMatch(f.cur)
}

func (m *Model) jumpToMatch(idx int) {
	f := m.find
	if f == nil || idx < 0 || idx >= len(f.matches) {
		return
	}
	f.cur = idx
	mt := f.matches[idx]
	m.clearSelection()
	m.cur = m.buf.Clamp(buffer.Pos{Line: mt.line, Col: mt.startCol})
	m.scrollToCursor()
}

func (m *Model) findStep(delta int) {
	f := m.find
	if f == nil || len(f.matches) == 0 {
		return
	}
	n := len(f.matches)
	next := ((f.cur+delta)%n + n) % n
	m.jumpToMatch(next)
}

func (m *Model) findReplaceCurrent() bool {
	f := m.find
	if f == nil || m.buf == nil || f.cur < 0 || f.cur >= len(f.matches) {
		return false
	}
	mt := f.matches[f.cur]
	start := buffer.Pos{Line: mt.line, Col: mt.startCol}
	end := buffer.Pos{Line: mt.line, Col: mt.endCol}
	rep := f.replace
	m.buf.Atomic(func() {
		replaceRange(m.buf, start, end, rep)
	})
	f.origin = buffer.Pos{Line: mt.line, Col: mt.startCol + len(rep)}
	m.refreshFind(true)
	return true
}

func (m *Model) findReplaceAll() int {
	f := m.find
	if f == nil || m.buf == nil || len(f.matches) == 0 {
		return 0
	}
	count := len(f.matches)
	rep := f.replace
	m.buf.Atomic(func() {
		for i := len(f.matches) - 1; i >= 0; i-- {
			mt := f.matches[i]
			replaceRange(m.buf, buffer.Pos{Line: mt.line, Col: mt.startCol}, buffer.Pos{Line: mt.line, Col: mt.endCol}, rep)
		}
	})
	m.cur = m.buf.Clamp(m.cur)
	m.scrollToCursor()
	m.refreshFind(true)
	if count == 1 {
		m.status = "replaced 1 occurrence"
	} else {
		m.status = fmt.Sprintf("replaced %d occurrences", count)
	}
	return count
}

func (f *findBar) activeField() (buf *[]rune, cur *int, allSel *bool) {
	if f.showReplace && f.focusReplace {
		return &f.replace, &f.rCur, &f.rAllSel
	}
	return &f.query, &f.qCur, &f.qAllSel
}

func (f *findBar) insert(s string) bool {
	rs := cleanRenameText(s)
	if len(rs) == 0 {
		return false
	}
	buf, cur, allSel := f.activeField()
	if *allSel {
		*buf = rs
		*cur = len(rs)
		*allSel = false
		return true
	}
	head := append([]rune(nil), (*buf)[:*cur]...)
	tail := (*buf)[*cur:]
	*buf = append(append(head, rs...), tail...)
	*cur += len(rs)
	return true
}

// handleFindKey processes a keystroke while the Find/Replace bar is open.
func (m *Model) handleFindKey(stroke, text string) (editedBuf bool) {
	f := m.find
	if f == nil {
		return false
	}
	switch stroke {
	case "esc":
		m.find = nil
		return false
	case "ctrl+f":
		f.focusReplace = false
		f.qAllSel = len(f.query) > 0
		f.qCur = len(f.query)
		return false
	case "ctrl+h":
		f.showReplace = true
		f.focusReplace = true
		f.rAllSel = len(f.replace) > 0
		f.rCur = len(f.replace)
		return false
	case "tab", "shift+tab":
		if !f.showReplace {
			f.showReplace = true
			f.focusReplace = true
			f.rAllSel = len(f.replace) > 0
			f.rCur = len(f.replace)
			return false
		}
		f.focusReplace = !f.focusReplace
		if f.focusReplace {
			f.rAllSel = len(f.replace) > 0
			f.rCur = len(f.replace)
		} else {
			f.qAllSel = len(f.query) > 0
			f.qCur = len(f.query)
		}
		return false
	case "alt+c":
		f.caseSensitive = !f.caseSensitive
		m.refreshFind(true)
		return false
	case "alt+r":
		f.useRegex = !f.useRegex
		m.refreshFind(true)
		return false
	case "alt+w":
		f.wholeWord = !f.wholeWord
		m.refreshFind(true)
		return false
	case "enter":
		if f.showReplace && f.focusReplace {
			return m.findReplaceCurrent()
		}
		m.findStep(1)
		return false
	case "shift+enter", "up", "alt+p", "ctrl+p":
		m.findStep(-1)
		return false
	case "down", "alt+n", "ctrl+n":
		m.findStep(1)
		return false
	case "alt+enter", "ctrl+r":
		if f.showReplace {
			return m.findReplaceAll() > 0
		}
		return false
	}

	buf, cur, allSel := f.activeField()
	changed := false
	switch stroke {
	case "left":
		if *allSel {
			*cur, *allSel = 0, false
		} else if *cur > 0 {
			*cur--
		}
	case "right":
		if *allSel {
			*cur, *allSel = len(*buf), false
		} else if *cur < len(*buf) {
			*cur++
		}
	case "home":
		*cur, *allSel = 0, false
	case "end":
		*cur, *allSel = len(*buf), false
	case "ctrl+a":
		*allSel = len(*buf) > 0
		*cur = len(*buf)
	case "ctrl+u":
		if len(*buf) > 0 {
			*buf, *cur, *allSel = nil, 0, false
			changed = true
		}
	case "backspace":
		if *allSel {
			*buf, *cur, *allSel = nil, 0, false
			changed = true
		} else if *cur > 0 {
			*buf = append((*buf)[:*cur-1], (*buf)[*cur:]...)
			*cur--
			changed = true
		}
	case "delete":
		if *allSel {
			*buf, *cur, *allSel = nil, 0, false
			changed = true
		} else if *cur < len(*buf) {
			*buf = append((*buf)[:*cur], (*buf)[*cur+1:]...)
			changed = true
		}
	default:
		if text != "" {
			changed = f.insert(text)
		}
	}
	if changed && !(f.showReplace && f.focusReplace) {
		m.refreshFind(true)
	}
	return false
}

// renderFindField renders one single-line input field of width fieldW.
func renderFindField(text []rune, cur int, allSel, focused bool, fieldW int) string {
	if fieldW <= 0 {
		return ""
	}
	if !focused {
		return ansi.Truncate(string(text), fieldW, "")
	}
	if allSel && len(text) > 0 {
		return renameSelStyle.Render(ansi.Truncate(string(text), fieldW, ""))
	}
	start := 0
	for start < cur && ansi.StringWidth(string(text[start:cur])) >= fieldW {
		start++
	}
	var sb strings.Builder
	used := 0
	for i := start; i < len(text); i++ {
		ch := string(text[i])
		cw := ansi.StringWidth(ch)
		if used+cw > fieldW {
			break
		}
		if i == cur {
			sb.WriteString(renameCurStyle.Render(ch))
		} else {
			sb.WriteString(ch)
		}
		used += cw
	}
	if cur == len(text) && used < fieldW {
		sb.WriteString(renameCurStyle.Render(" "))
	}
	return sb.String()
}

func renderSearchToggleStrip(caseSens, wholeWord, useRegex bool) string {
	item := func(on bool, key, label string) string {
		if on {
			return wkKeyStyle.Render("[✓] " + key + " " + label)
		}
		return hintStyle.Render("[ ] " + key + " " + label)
	}
	return " " + item(caseSens, "Alt+C", "Case") + "  " + item(wholeWord, "Alt+W", "Word") + "  " + item(useRegex, "Alt+R", "Regex")
}

func (f *findBar) lines(editorW int) []string {
	if editorW < 10 {
		return nil
	}
	inner := min(56, editorW-2)
	inner = max(1, inner)

	countStr := ""
	if len(f.query) > 0 {
		if len(f.matches) == 0 {
			countStr = " (0)"
		} else {
			countStr = fmt.Sprintf(" (%d/%d)", f.cur+1, len(f.matches))
		}
	}
	title := " Find" + countStr + " "
	tTrunc := ansi.Truncate(title, inner, "")
	top := pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")

	labelW := 8 // "Find    " or "Replace "
	fieldW := max(1, inner-labelW-1)
	findRow := findLabelStyle.Render("Find    ") + renderFindField(f.query, f.qCur, f.qAllSel, !f.focusReplace, fieldW)
	out := []string{
		top,
		pickBoxStyle.Render("│") + boxFill(" "+findRow, inner) + pickBoxStyle.Render("│"),
	}
	foot := " Enter/↑↓ next · Ctrl+H replace · Esc "
	if f.showReplace {
		replRow := findLabelStyle.Render("Replace ") + renderFindField(f.replace, f.rCur, f.rAllSel, f.focusReplace, fieldW)
		out = append(out, pickBoxStyle.Render("│")+boxFill(" "+replRow, inner)+pickBoxStyle.Render("│"))
		foot = " Tab field · Enter replace · Ctrl+R all · Esc "
	}
	out = append(out, pickBoxStyle.Render("│")+boxFill(renderSearchToggleStrip(f.caseSensitive, f.wholeWord, f.useRegex), inner)+pickBoxStyle.Render("│"))
	if f.regexErr != "" {
		out = append(out, pickBoxStyle.Render("│")+boxFill(" "+treeOpWarnStyle.Render("regex error"), inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	bot := pickBoxStyle.Render("└" + fTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc))) + "┘")
	out = append(out, bot)
	return out
}

// overlayFind pins the Find/Replace bar to the top-right of the editor area.
func (m Model) overlayFind(lines []string, w int) []string {
	if m.find == nil || m.buf == nil {
		return lines
	}
	bar := 0
	if len(m.tabs) > 0 {
		bar = 1
	}
	box := m.find.lines(w)
	if len(box) == 0 {
		return lines
	}
	bw := 0
	for _, b := range box {
		bw = max(bw, ansi.StringWidth(b))
	}
	col := max(0, w-bw)
	out := append([]string(nil), lines...)
	for i, b := range box {
		r := bar + i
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

// applyFindMatchCells marks cells on line ln that overlap active find matches.
func (m Model) applyFindMatchCells(cells []cell, line []rune, ln int) {
	if m.find == nil || len(m.find.matches) == 0 {
		return
	}
	// Binary-search the sorted matches slice for the first match on ln.
	startIdx := sort.Search(len(m.find.matches), func(i int) bool {
		return m.find.matches[i].line >= ln
	})
	var marks []uint8
	for i := startIdx; i < len(m.find.matches); i++ {
		mt := m.find.matches[i]
		if mt.line > ln {
			break
		}
		if marks == nil {
			marks = make([]uint8, len(line))
		}
		lvl := uint8(1)
		if i == m.find.cur {
			lvl = 2
		}
		for c := mt.startCol; c < mt.endCol && c < len(marks); c++ {
			if lvl > marks[c] {
				marks[c] = lvl
			}
		}
	}
	if marks == nil {
		return
	}
	// Walk rune -> cell mapping in lockstep with lineCells.
	ci := 0
	for i, r := range line {
		lvl := marks[i]
		if r == '\t' {
			n := tabWidth - ci%tabWidth
			for j := 0; j < n && ci < len(cells); j++ {
				cells[ci].match = lvl
				ci++
			}
			continue
		}
		w := runeCells(r)
		for j := 0; j < w && ci < len(cells); j++ {
			cells[ci].match = lvl
			ci++
		}
	}
}
