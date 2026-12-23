package ui

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

// isBlankLine reports whether line contains only spaces and tabs.
func isBlankLine(line []rune) bool {
	return len(leadingIndent(line)) == len(line)
}

// detectIndentUnit infers the indentation unit ("\t", "  ", or "    ") from
// existing indented lines in b, falling back to a convention based on b.Path.
func detectIndentUnit(b *buffer.Buffer) string {
	tabs, spaces := 0, 0
	twoSpace := false
	limit := min(b.LineCount(), 200)
	for i := 0; i < limit; i++ {
		ind := leadingIndent(b.Line(i))
		if len(ind) == 0 || len(ind) == len(b.Line(i)) {
			continue
		}
		if ind[0] == '\t' {
			tabs++
			continue
		}
		spaces++
		if len(ind)%4 != 0 && len(ind)%2 == 0 {
			twoSpace = true
		}
	}
	if tabs > spaces {
		return "\t"
	}
	if spaces > 0 {
		if twoSpace {
			return "  "
		}
		return "    "
	}
	base := strings.ToLower(filepath.Base(b.Path))
	switch base {
	case "makefile", "gnumakefile":
		return "\t"
	}
	switch strings.ToLower(filepath.Ext(b.Path)) {
	case ".go":
		return "\t"
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts",
		".json", ".jsonc", ".yaml", ".yml", ".html", ".htm", ".xml", ".svg",
		".css", ".scss", ".less", ".vue", ".svelte", ".md", ".markdown":
		return "  "
	case ".py", ".pyw", ".rs", ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".java", ".cs", ".kt":
		return "    "
	default:
		return "\t"
	}
}

// indentUnit returns the effective indentation unit for the active buffer,
// honoring .editorconfig -> explicit config.InsertSpaces/TabWidth -> detectIndentUnit.
func (m Model) indentUnit() string {
	if m.buf == nil {
		return "\t"
	}
	if m.tab != nil {
		ec := m.tab.ec
		if ec.IndentStyle == "tab" {
			return "\t"
		}
		if ec.IndentStyle == "space" {
			n := ec.IndentSize
			if n <= 0 {
				n = m.cfg.TabWidth
			}
			if n <= 0 {
				n = 4
			}
			return strings.Repeat(" ", n)
		}
	}
	if m.cfg.InsertSpaces != nil {
		if !*m.cfg.InsertSpaces {
			return "\t"
		}
		n := m.cfg.TabWidth
		if n <= 0 {
			n = 4
		}
		return strings.Repeat(" ", n)
	}
	return detectIndentUnit(m.buf)
}

// insertTab inserts a tab character or the number of spaces needed to reach
// the next tab stop according to m.indentUnit().
func (m *Model) insertTab() bool {
	unit := m.indentUnit()
	if unit == "\t" {
		m.cur = m.buf.Insert(m.cur, '\t')
		return true
	}
	step := max(1, len(unit))
	vc := visualCol(m.buf.Line(m.cur.Line), m.cur.Col)
	n := step - (vc % step)
	if n <= 0 {
		n = step
	}
	m.cur = insertRunes(m.buf, m.cur, []rune(strings.Repeat(" ", n)))
	return true
}

func isColonIndentExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".py", ".pyw", ".yaml", ".yml":
		return true
	}
	return false
}

func matchingCloser(open rune) (rune, bool) {
	switch open {
	case '{':
		return '}', true
	case '(':
		return ')', true
	case '[':
		return ']', true
	}
	return 0, false
}

// insertAutoIndentNewline splits the line at m.cur, carrying the current
// line's indentation forward, increasing indentation after an opening
// delimiter ({, (, [, or : in Python/YAML), and splitting matching pairs
// ({|}, (|), [|]) across three lines with the cursor on the indented middle
// line. Callers wrap this inside b.Atomic when a selection is also replaced.
func (m *Model) insertAutoIndentNewline() bool {
	b := m.buf
	line := b.Line(m.cur.Line)
	col := m.cur.Col

	// Never duplicate leading whitespace that stays to the right of the cursor.
	indentStr := leadingIndent(line)
	if col < len(indentStr) {
		indentStr = indentStr[:col]
	}

	// Inspect the last non-whitespace rune before the cursor and the first
	// non-whitespace rune after the cursor.
	beforeEnd := col
	for beforeEnd > 0 && (line[beforeEnd-1] == ' ' || line[beforeEnd-1] == '\t') {
		beforeEnd--
	}
	var lastBefore rune
	if beforeEnd > 0 {
		lastBefore = line[beforeEnd-1]
	}

	afterStart := col
	for afterStart < len(line) && (line[afterStart] == ' ' || line[afterStart] == '\t') {
		afterStart++
	}
	var firstAfter rune
	if afterStart < len(line) {
		firstAfter = line[afterStart]
	}

	extra := ""
	splitPair := false
	if closer, ok := matchingCloser(lastBefore); ok {
		extra = m.indentUnit()
		if firstAfter == closer {
			splitPair = true
		}
	} else if lastBefore == ':' && isColonIndentExt(b.Path) {
		extra = m.indentUnit()
	}

	if indentStr == "" && extra == "" {
		m.cur = b.InsertNewline(m.cur)
		return true
	}

	b.Atomic(func() {
		p := b.InsertNewline(m.cur)
		innerIndent := []rune(indentStr + extra)
		p = insertRunes(b, p, innerIndent)
		if splitPair {
			// Put the closing delimiter on its own line aligned with the opener.
			end := b.InsertNewline(p)
			insertRunes(b, end, []rune(indentStr))
		}
		m.cur = p
	})
	return true
}

// insertLineBelow inserts a new indented line immediately below m.cur.Line
// without splitting the current line (Ctrl+Enter), wrapped in a single undo step.
func (m *Model) insertLineBelow() bool {
	b := m.buf
	m.clearSelection()
	line := b.Line(m.cur.Line)
	indentStr := leadingIndent(line)

	extra := ""
	end := trimmedEndCol(line)
	if end > 0 {
		last := line[end-1]
		if _, ok := matchingCloser(last); ok {
			extra = m.indentUnit()
		} else if last == ':' && isColonIndentExt(b.Path) {
			extra = m.indentUnit()
		}
	}

	b.Atomic(func() {
		p := b.InsertNewline(buffer.Pos{Line: m.cur.Line, Col: len(line)})
		if ind := indentStr + extra; ind != "" {
			p = insertRunes(b, p, []rune(ind))
		}
		m.cur = p
	})
	return true
}

// insertLineAbove inserts a new indented line immediately above m.cur.Line
// without splitting the current line (Ctrl+Shift+Enter), wrapped in a single undo step.
func (m *Model) insertLineAbove() bool {
	b := m.buf
	m.clearSelection()
	l := m.cur.Line
	indentStr := leadingIndent(b.Line(l))

	b.Atomic(func() {
		b.InsertNewline(buffer.Pos{Line: l, Col: 0})
		p := buffer.Pos{Line: l, Col: 0}
		if indentStr != "" {
			p = insertRunes(b, p, []rune(indentStr))
		}
		m.cur = p
	})
	return true
}

// duplicateLineOrSelection duplicates the active selection inline (selecting
// the duplicated copy) or duplicates the current line directly below when
// nothing is selected, wrapped in a single atomic undo step.
func (m *Model) duplicateLineOrSelection() bool {
	b := m.buf
	if b == nil {
		return false
	}
	if start, end, hasSel := m.selection(); hasSel {
		sel := b.TextRange(start, end)
		if sel == "" {
			return false
		}
		var newEnd buffer.Pos
		b.Atomic(func() {
			newEnd = insertTextAt(b, end, sel)
		})
		m.anchor = end
		m.cur = newEnd
		m.selecting = true
		m.scrollToCursor()
		return true
	}
	l := m.cur.Line
	lineCopy := append([]rune(nil), b.Line(l)...)
	col := m.cur.Col
	b.Atomic(func() {
		p := b.InsertNewline(buffer.Pos{Line: l, Col: len(b.Line(l))})
		insertRunes(b, p, lineCopy)
	})
	m.cur = b.Clamp(buffer.Pos{Line: l + 1, Col: col})
	m.scrollToCursor()
	return true
}

// moveLines moves the current line (or all lines covered by the selection) up
// (delta < 0) or down (delta > 0) by one line inside a single undo step,
// preserving cursor and selection offsets and clamping at buffer bounds.
func (m *Model) moveLines(delta int) bool {
	if delta == 0 {
		return false
	}
	b := m.buf
	first, last := m.selectedLineRange()
	if delta < 0 && first == 0 {
		return false
	}
	if delta > 0 && last >= b.LineCount()-1 {
		return false
	}

	if delta < 0 {
		above := first - 1
		aboveRunes := append([]rune(nil), b.Line(above)...)
		b.Atomic(func() {
			b.DeleteRange(buffer.Pos{Line: above, Col: 0}, buffer.Pos{Line: first, Col: 0})
			p := b.InsertNewline(buffer.Pos{Line: last - 1, Col: len(b.Line(last - 1))})
			insertRunes(b, p, aboveRunes)
		})
		m.cur.Line--
		if m.selecting {
			m.anchor.Line--
		}
	} else {
		below := last + 1
		belowRunes := append([]rune(nil), b.Line(below)...)
		b.Atomic(func() {
			b.DeleteRange(
				buffer.Pos{Line: last, Col: len(b.Line(last))},
				buffer.Pos{Line: below, Col: len(b.Line(below))},
			)
			b.InsertNewline(buffer.Pos{Line: first, Col: 0})
			insertRunes(b, buffer.Pos{Line: first, Col: 0}, belowRunes)
		})
		shiftDown := func(p buffer.Pos) buffer.Pos {
			p.Line++
			if p.Line >= b.LineCount() {
				lastLine := b.LineCount() - 1
				return buffer.Pos{Line: lastLine, Col: len(b.Line(lastLine))}
			}
			return b.Clamp(p)
		}
		m.cur = shiftDown(m.cur)
		if m.selecting {
			m.anchor = shiftDown(m.anchor)
		}
	}
	m.cur = b.Clamp(m.cur)
	if m.selecting {
		m.anchor = b.Clamp(m.anchor)
	}
	return true
}

// selectedLineRange returns the inclusive [first, last] line range covered by
// the current selection (or the cursor's line when nothing is selected). A
// multi-line selection ending at column 0 of a line excludes that trailing
// line, matching VS Code.
func (m Model) selectedLineRange() (first, last int) {
	start, end, hasSel := m.selection()
	if !hasSel {
		return m.cur.Line, m.cur.Line
	}
	first, last = start.Line, end.Line
	if end.Line > start.Line && end.Col == 0 {
		last--
	}
	return first, last
}

// indentLines indents every non-empty line in [first, last] by one indent unit
// inside a single undo step, keeping the selection and cursor aligned.
func (m *Model) indentLines(first, last int) bool {
	b := m.buf
	unit := m.indentUnit()
	rs := []rune(unit)
	delta := len(rs)

	any := false
	for l := first; l <= last; l++ {
		if len(b.Line(l)) > 0 {
			any = true
			break
		}
	}
	if !any {
		return false
	}

	b.Atomic(func() {
		for l := first; l <= last; l++ {
			if len(b.Line(l)) == 0 {
				continue
			}
			insertRunes(b, buffer.Pos{Line: l, Col: 0}, rs)
			if m.cur.Line == l && m.cur.Col > 0 {
				m.cur.Col += delta
			}
			if m.selecting && m.anchor.Line == l && m.anchor.Col > 0 {
				m.anchor.Col += delta
			}
		}
	})
	return true
}

// dedentLines removes one level of leading indentation from each line in
// [first, last] inside a single undo step, keeping the selection and cursor
// aligned.
func (m *Model) dedentLines(first, last int) bool {
	b := m.buf
	unit := m.indentUnit()
	spaceStep := 4
	if unit != "\t" {
		spaceStep = len([]rune(unit))
	}

	removals := make([]int, last-first+1)
	any := false
	for l := first; l <= last; l++ {
		line := b.Line(l)
		if len(line) == 0 {
			continue
		}
		n := 0
		if line[0] == '\t' {
			n = 1
		} else if line[0] == ' ' {
			for n < len(line) && n < spaceStep && line[n] == ' ' {
				n++
			}
		}
		if n > 0 {
			removals[l-first] = n
			any = true
		}
	}
	if !any {
		return false
	}

	b.Atomic(func() {
		for l := first; l <= last; l++ {
			n := removals[l-first]
			if n == 0 {
				continue
			}
			b.DeleteRange(buffer.Pos{Line: l, Col: 0}, buffer.Pos{Line: l, Col: n})
			if m.cur.Line == l {
				m.cur.Col = max(0, m.cur.Col-n)
			}
			if m.selecting && m.anchor.Line == l {
				m.anchor.Col = max(0, m.anchor.Col-n)
			}
		}
	})
	return true
}

// commentStyle returns the line comment prefix (and optional block suffix) for
// a buffer based on its file name, extension, or shebang line.
func commentStyle(b *buffer.Buffer) (prefix, suffix string) {
	base := strings.ToLower(filepath.Base(b.Path))
	switch base {
	case "makefile", "gnumakefile", "dockerfile", "containerfile",
		"rakefile", "gemfile", "justfile",
		".gitignore", ".gitattributes", ".editorconfig", ".bashrc", ".zshrc", ".profile", ".env":
		return "#", ""
	}
	ext := strings.ToLower(filepath.Ext(b.Path))
	switch ext {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts",
		".rs", ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh",
		".java", ".kt", ".kts", ".swift", ".cs", ".dart", ".scala",
		".zig", ".v", ".proto", ".jsonc", ".scss", ".less", ".php", ".groovy":
		return "//", ""
	case ".py", ".pyw", ".sh", ".bash", ".zsh", ".fish", ".rb", ".pl", ".pm",
		".r", ".yaml", ".yml", ".toml", ".ini", ".cfg", ".conf", ".env",
		".mk", ".tf", ".tfvars", ".ps1", ".dockerfile":
		return "#", ""
	case ".sql", ".lua", ".hs", ".elm", ".ada", ".vhd", ".vhdl":
		return "--", ""
	case ".asm", ".s", ".lisp", ".lsp", ".cl", ".clj", ".cljs", ".edn", ".scm", ".el":
		return ";", ""
	case ".tex", ".sty", ".erl", ".hrl", ".m":
		return "%", ""
	case ".html", ".htm", ".xml", ".svg", ".xhtml", ".vue", ".svelte", ".md", ".markdown":
		return "<!--", "-->"
	case ".css":
		return "/*", "*/"
	}
	// Extensionless scripts with a shebang (e.g. #!/usr/bin/env bash).
	if ext == "" && b.LineCount() > 0 && strings.HasPrefix(string(b.Line(0)), "#!") {
		return "#", ""
	}
	return "", ""
}

func trimmedEndCol(line []rune) int {
	end := len(line)
	for end > 0 && (line[end-1] == ' ' || line[end-1] == '\t') {
		end--
	}
	return end
}

func hasPrefixRunes(line []rune, start int, prefix []rune) bool {
	if start+len(prefix) > len(line) {
		return false
	}
	for i, r := range prefix {
		if line[start+i] != r {
			return false
		}
	}
	return true
}

func hasSuffixRunes(line []rune, end int, suffix []rune) bool {
	if end-len(suffix) < 0 {
		return false
	}
	base := end - len(suffix)
	for i, r := range suffix {
		if line[base+i] != r {
			return false
		}
	}
	return true
}

// toggleLineComment comments or uncomments the current line or all lines in
// the selection (Ctrl+K c) as a single atomic undo step.
func (m *Model) toggleLineComment() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	b := m.buf
	prefix, suffix := commentStyle(b)
	if prefix == "" {
		m.status = "no comment syntax for this file"
		return nil
	}
	preRunes := []rune(prefix)
	sufRunes := []rune(suffix)
	first, last := m.selectedLineRange()

	// Collect non-blank lines in [first, last].
	var targets []int
	for l := first; l <= last; l++ {
		if !isBlankLine(b.Line(l)) {
			targets = append(targets, l)
		}
	}

	// Single blank line: insert a comment starter at the end of its indent.
	if len(targets) == 0 {
		if first != last {
			return nil
		}
		l := first
		col := len(b.Line(l))
		b.Atomic(func() {
			p := insertRunes(b, buffer.Pos{Line: l, Col: col}, []rune(prefix+" "))
			if suffix != "" {
				insertRunes(b, p, []rune(" "+suffix))
			}
			m.cur = p
		})
		m.scrollToCursor()
		return scheduleHighlight(b, b.Version)
	}

	// Uncomment only if every non-blank target line is already commented.
	allCommented := true
	for _, l := range targets {
		line := b.Line(l)
		col := len(leadingIndent(line))
		end := trimmedEndCol(line)
		if !hasPrefixRunes(line, col, preRunes) {
			allCommented = false
			break
		}
		if len(sufRunes) > 0 && (end-col < len(preRunes)+len(sufRunes) || !hasSuffixRunes(line, end, sufRunes)) {
			allCommented = false
			break
		}
	}

	adjustPos := func(p *buffer.Pos, l, editCol, delta int) {
		if p.Line != l {
			return
		}
		if delta > 0 {
			if p.Col >= editCol {
				p.Col += delta
			}
		} else if delta < 0 {
			if p.Col > editCol {
				p.Col = max(editCol, p.Col+delta)
			}
		}
	}

	b.Atomic(func() {
		if allCommented {
			for _, l := range targets {
				line := b.Line(l)
				col := len(leadingIndent(line))
				end := trimmedEndCol(line)

				// Remove block suffix first so col stays valid.
				if len(sufRunes) > 0 {
					sufStart := end - len(sufRunes)
					if sufStart > col+len(preRunes) && line[sufStart-1] == ' ' {
						sufStart--
					}
					b.DeleteRange(buffer.Pos{Line: l, Col: sufStart}, buffer.Pos{Line: l, Col: end})
					sufDelta := -(end - sufStart)
					adjustPos(&m.cur, l, sufStart, sufDelta)
					if m.selecting {
						adjustPos(&m.anchor, l, sufStart, sufDelta)
					}
					line = b.Line(l)
				}

				rem := len(preRunes)
				if col+rem < len(line) && line[col+rem] == ' ' {
					rem++
				}
				b.DeleteRange(buffer.Pos{Line: l, Col: col}, buffer.Pos{Line: l, Col: col + rem})
				adjustPos(&m.cur, l, col, -rem)
				if m.selecting {
					adjustPos(&m.anchor, l, col, -rem)
				}
			}
			return
		}

		// Comment all non-blank target lines.
		if len(sufRunes) == 0 {
			minIndent := len(leadingIndent(b.Line(targets[0])))
			for _, l := range targets[1:] {
				if ind := len(leadingIndent(b.Line(l))); ind < minIndent {
					minIndent = ind
				}
			}
			ins := []rune(prefix + " ")
			delta := utf8.RuneCountInString(prefix) + 1
			for _, l := range targets {
				insertRunes(b, buffer.Pos{Line: l, Col: minIndent}, ins)
				adjustPos(&m.cur, l, minIndent, delta)
				if m.selecting {
					adjustPos(&m.anchor, l, minIndent, delta)
				}
			}
			return
		}

		// Block-style comments wrap each non-blank line at its own indent/end.
		insPre := []rune(prefix + " ")
		insSuf := []rune(" " + suffix)
		delta := len(insPre)
		for _, l := range targets {
			line := b.Line(l)
			col := len(leadingIndent(line))
			end := trimmedEndCol(line)
			insertRunes(b, buffer.Pos{Line: l, Col: end}, insSuf)
			insertRunes(b, buffer.Pos{Line: l, Col: col}, insPre)
			adjustPos(&m.cur, l, col, delta)
			if m.selecting {
				adjustPos(&m.anchor, l, col, delta)
			}
		}
	})

	m.cur = b.Clamp(m.cur)
	if m.selecting {
		m.anchor = b.Clamp(m.anchor)
	}
	m.scrollToCursor()
	return scheduleHighlight(b, b.Version)
}

// deleteLine deletes the current line without touching the clipboard when
// Ctrl+X is pressed without a selection.
func (m *Model) deleteLine() bool {
	b := m.buf
	l := m.cur.Line
	col := m.cur.Col
	n := b.LineCount()
	if n == 1 && len(b.Line(0)) == 0 {
		return false
	}

	var a, e buffer.Pos
	targetLine := l
	switch {
	case l+1 < n:
		a = buffer.Pos{Line: l, Col: 0}
		e = buffer.Pos{Line: l + 1, Col: 0}
	case n > 1:
		a = buffer.Pos{Line: l - 1, Col: len(b.Line(l - 1))}
		e = buffer.Pos{Line: l, Col: len(b.Line(l))}
		targetLine = l - 1
	default:
		a = buffer.Pos{Line: 0, Col: 0}
		e = buffer.Pos{Line: 0, Col: len(b.Line(0))}
		col = 0
	}

	b.Atomic(func() {
		b.DeleteRange(a, e)
	})
	m.cur = b.Clamp(buffer.Pos{Line: targetLine, Col: col})
	return true
}
