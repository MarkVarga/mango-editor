// Package mdlite renders language-server hover text (light Markdown) into
// styled terminal lines.
package mdlite

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"charm.land/lipgloss/v2"

	"github.com/MarkVarga/mango-editor/internal/highlight"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

var langExts = map[string]string{
	"go": ".go", "golang": ".go",
	"python": ".py", "py": ".py",
	"typescript": ".ts", "ts": ".ts", "tsx": ".tsx",
	"javascript": ".js", "js": ".js", "jsx": ".jsx",
	"rust": ".rs", "rs": ".rs",
	"lua": ".lua", "json": ".json",
	"c": ".c", "cpp": ".cpp", "c++": ".cpp",
	"java":   ".java",
	"csharp": ".cs", "cs": ".cs", "c#": ".cs",
	"sh": ".sh", "bash": ".sh", "shell": ".sh", "zsh": ".sh",
	"yaml": ".yaml", "yml": ".yaml", "toml": ".toml",
	"html": ".html", "css": ".css", "sql": ".sql", "xml": ".xml",
	"ruby": ".rb", "php": ".php", "kotlin": ".kt", "swift": ".swift", "zig": ".zig",
}

// LangExt maps a fence language to a file extension ("" if unknown).
func LangExt(lang string) string {
	return langExts[strings.ToLower(strings.TrimSpace(lang))]
}

type kind int

const (
	kPara kind = iota
	kList
	kHead
	kRule
	kQuote
	kCode
	kTable
	kMath
)

type tableAlign int

const (
	alignLeft tableAlign = iota
	alignCenter
	alignRight
)

type tableBlock struct {
	header []string
	aligns []tableAlign
	rows   [][]string
}

type block struct {
	kind        kind
	lines       []string
	ext         string      // code: extension used for coloring
	indent      int         // list: leading spaces
	marker      string      // list: "-", "1."
	table       *tableBlock // table: parsed GFM pipe table
	blankBefore bool
}

type outLine struct {
	s    string
	rule bool
}

var (
	reHeading        = regexp.MustCompile(`^#{1,6}\s+(.*?)(?:\s+#+)?\s*$`)
	reList           = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])\s+(\S.*)$`)
	reLink           = regexp.MustCompile(`!?\[([^\]]*)\]\(([^()\s]*(?:\([^()\s]*\)[^()\s]*)*)(?:\s+"[^"]*")?\)`)
	reBold1          = regexp.MustCompile(`\*\*(.+?)\*\*`)
	reBold2          = regexp.MustCompile(`__(.+?)__`)
	reItalic         = regexp.MustCompile(`\*([^\s*](?:[^*]*[^\s*])?)\*`)
	rePlace          = regexp.MustCompile(`\x{E000}(\d+)\x{E001}`)
	reTableDelim     = regexp.MustCompile(`^:?-+:?$`)
	reTableBR        = regexp.MustCompile(`(?i)<br\s*/?>`)
	headStyle        = lipgloss.NewStyle().Bold(true)
	tableBorderStyle = lipgloss.NewStyle().Faint(true)
)

// Render turns hover parts into styled lines, each at most maxWidth cells.
// fileLang is a file extension (".go") used to color indented code blocks.
func Render(parts []lsp.HoverPart, maxWidth int, fileLang string) []string {
	if maxWidth < 1 {
		maxWidth = 1
	}
	var all []outLine
	for _, p := range parts {
		lines := renderPart(p, maxWidth, fileLang)
		lines = tidy(lines)
		if len(lines) == 0 {
			continue
		}
		if len(all) > 0 {
			all = append(all, outLine{rule: true})
		}
		all = append(all, lines...)
	}
	w := 0
	for _, l := range all {
		if !l.rule {
			w = max(w, ansi.StringWidth(l.s))
		}
	}
	if w == 0 {
		w = maxWidth
	}
	w = min(w, maxWidth)
	out := make([]string, len(all))
	for i, l := range all {
		if l.rule {
			out[i] = strings.Repeat("─", w)
		} else {
			out[i] = l.s
		}
	}
	return out
}

var (
	reTaskUnchecked = regexp.MustCompile(`^(\s*[-*+]\s+)\[ \]\s+`)
	reTaskChecked   = regexp.MustCompile(`^(\s*[-*+]\s+)\[[xX]\]\s+`)
)

// RenderDocument renders a full Markdown document into styled terminal lines
// wrapped to at most maxWidth cells, including task-list checkboxes.
func RenderDocument(markdown string, maxWidth int) []string {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	inFence := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if reTaskUnchecked.MatchString(l) {
			lines[i] = reTaskUnchecked.ReplaceAllString(l, "${1}☐ ")
		} else if reTaskChecked.MatchString(l) {
			lines[i] = reTaskChecked.ReplaceAllString(l, "${1}☑ ")
		}
	}
	return Render([]lsp.HoverPart{{Kind: "markdown", Value: strings.Join(lines, "\n")}}, maxWidth, ".md")
}

// tidy drops leading/trailing blank lines and collapses blank runs.
func tidy(lines []outLine) []outLine {
	var out []outLine
	for _, l := range lines {
		if !l.rule && l.s == "" && (len(out) == 0 || (!out[len(out)-1].rule && out[len(out)-1].s == "")) {
			continue
		}
		out = append(out, l)
	}
	for len(out) > 0 && !out[len(out)-1].rule && out[len(out)-1].s == "" {
		out = out[:len(out)-1]
	}
	return out
}

func renderPart(p lsp.HoverPart, w int, fileLang string) []outLine {
	text := strings.ReplaceAll(strings.ReplaceAll(p.Value, "\r\n", "\n"), "\t", "    ")
	text = strings.Map(func(r rune) rune { // the server's text must not drive the terminal; same set as the editor's isInvisible
		if r != '\n' && (unicode.IsControl(r) || r == 0xFEFF) {
			return '·'
		}
		return r
	}, text)
	switch p.Kind {
	case "plaintext":
		var out []outLine
		for _, line := range strings.Split(text, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				out = append(out, outLine{})
				continue
			}
			lead := line[:len(line)-len(strings.TrimLeft(line, " "))]
			if len(lead) >= w {
				lead = ""
			}
			out = append(out, wrapLines(trimmed, w, lead, lead, nil)...)
		}
		return out
	case "code":
		return codeLines(strings.Split(text, "\n"), LangExt(p.Lang), w)
	}
	var out []outLine
	for _, b := range classify(text, fileLang) {
		if b.blankBefore {
			out = append(out, outLine{})
		}
		out = append(out, layout(b, w)...)
	}
	return out
}

func indentWidth(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

func isRule(trimmed string) bool {
	s := strings.ReplaceAll(trimmed, " ", "")
	if len(s) < 3 || (s[0] != '-' && s[0] != '*' && s[0] != '_') {
		return false
	}
	return strings.Count(s, s[:1]) == len(s)
}

// classify is pass one: lines to blocks.
func classify(text, fileLang string) []block {
	lines := strings.Split(text, "\n")
	var blocks []block
	blank := false
	last := func() *block {
		if len(blocks) == 0 {
			return nil
		}
		return &blocks[len(blocks)-1]
	}
	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			blank = true
			i++
			continue
		}
		hadBlank := blank
		blank = false
		lb := last()

		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fc := trimmed[:1]
			run := trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, fc))]
			fields := strings.Fields(trimmed[len(run):])
			lang := ""
			if len(fields) > 0 {
				lang = fields[0]
			}
			b := block{kind: kCode, ext: LangExt(lang), blankBefore: hadBlank}
			i++
			for i < len(lines) {
				t := strings.TrimSpace(lines[i])
				i++
				if strings.HasPrefix(t, run) && strings.Trim(t, fc) == "" {
					break
				}
				b.lines = append(b.lines, lines[i-1])
			}
			blocks = append(blocks, b)
			continue
		}
		if strings.HasPrefix(trimmed, "$$") {
			if len(trimmed) >= 4 && strings.HasSuffix(trimmed, "$$") {
				blocks = append(blocks, block{kind: kMath, lines: []string{strings.TrimSpace(trimmed[2 : len(trimmed)-2])}, blankBefore: hadBlank})
				i++
				continue
			}
			// Multi-line $$ ... $$ block: only consume as math block if a closing $$ exists.
			endIdx := -1
			for j := i + 1; j < len(lines); j++ {
				if strings.HasSuffix(strings.TrimSpace(lines[j]), "$$") {
					endIdx = j
					break
				}
			}
			if endIdx >= 0 {
				var ml []string
				if first := strings.TrimSpace(trimmed[2:]); first != "" {
					ml = append(ml, first)
				}
				for j := i + 1; j < endIdx; j++ {
					ml = append(ml, lines[j])
				}
				endTrim := strings.TrimSpace(lines[endIdx])
				if lastPart := strings.TrimSpace(strings.TrimSuffix(endTrim, "$$")); lastPart != "" {
					ml = append(ml, lastPart)
				}
				blocks = append(blocks, block{kind: kMath, lines: ml, blankBefore: hadBlank})
				i = endIdx + 1
				continue
			}
		}
		if strings.HasPrefix(trimmed, `\[`) {
			if len(trimmed) >= 4 && strings.HasSuffix(trimmed, `\]`) {
				blocks = append(blocks, block{kind: kMath, lines: []string{strings.TrimSpace(trimmed[2 : len(trimmed)-2])}, blankBefore: hadBlank})
				i++
				continue
			}
			endIdx := -1
			for j := i + 1; j < len(lines); j++ {
				if strings.HasSuffix(strings.TrimSpace(lines[j]), `\]`) {
					endIdx = j
					break
				}
			}
			if endIdx >= 0 {
				var ml []string
				if first := strings.TrimSpace(trimmed[2:]); first != "" {
					ml = append(ml, first)
				}
				for j := i + 1; j < endIdx; j++ {
					ml = append(ml, lines[j])
				}
				endTrim := strings.TrimSpace(lines[endIdx])
				if lastPart := strings.TrimSpace(strings.TrimSuffix(endTrim, `\]`)); lastPart != "" {
					ml = append(ml, lastPart)
				}
				blocks = append(blocks, block{kind: kMath, lines: ml, blankBefore: hadBlank})
				i = endIdx + 1
				continue
			}
		}
		if hadBlank && indentWidth(line) >= 4 && (lb == nil || lb.kind != kList) {
			b := block{kind: kCode, ext: fileLang, blankBefore: true}
			for i < len(lines) {
				if indentWidth(lines[i]) >= 4 && strings.TrimSpace(lines[i]) != "" {
					b.lines = append(b.lines, lines[i])
					i++
					continue
				}
				if strings.TrimSpace(lines[i]) == "" {
					j := i
					for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
						j++
					}
					if j < len(lines) && indentWidth(lines[j]) >= 4 {
						for ; i < j; i++ {
							b.lines = append(b.lines, "")
						}
						continue
					}
				}
				break
			}
			blocks = append(blocks, b)
			continue
		}
		i++
		if m := reHeading.FindStringSubmatch(trimmed); m != nil {
			blocks = append(blocks, block{kind: kHead, lines: []string{m[1]}, blankBefore: hadBlank})
			continue
		}
		if isRule(trimmed) {
			blocks = append(blocks, block{kind: kRule, blankBefore: hadBlank})
			continue
		}
		if strings.HasPrefix(trimmed, ">") {
			q := strings.TrimPrefix(strings.TrimPrefix(trimmed, ">"), " ")
			if lb != nil && lb.kind == kQuote && !hadBlank {
				lb.lines = append(lb.lines, q)
			} else {
				blocks = append(blocks, block{kind: kQuote, lines: []string{q}, blankBefore: hadBlank})
			}
			continue
		}
		if m := reList.FindStringSubmatch(line); m != nil {
			blocks = append(blocks, block{kind: kList, lines: []string{m[3]}, indent: len(m[1]), marker: m[2], blankBefore: hadBlank})
			continue
		}
		if i < len(lines) {
			if hdr, ok := splitTableRow(line); ok {
				if aligns, ok := parseTableSeparator(lines[i]); ok && len(hdr) == len(aligns) {
					tb := &tableBlock{header: hdr, aligns: aligns}
					i++ // consume separator row
					for i < len(lines) {
						rt := strings.TrimSpace(lines[i])
						if rt == "" || strings.HasPrefix(rt, "```") || strings.HasPrefix(rt, "~~~") ||
							reHeading.MatchString(rt) || isRule(rt) || strings.HasPrefix(rt, ">") ||
							reList.MatchString(lines[i]) {
							break
						}
						row, ok := splitTableRow(lines[i])
						if !ok {
							break
						}
						if len(row) < len(hdr) {
							padded := make([]string, len(hdr))
							copy(padded, row)
							row = padded
						} else if len(row) > len(hdr) {
							row = row[:len(hdr)]
						}
						tb.rows = append(tb.rows, row)
						i++
					}
					blocks = append(blocks, block{kind: kTable, table: tb, blankBefore: hadBlank})
					continue
				}
			}
		}
		if lb != nil && !hadBlank && (lb.kind == kPara || lb.kind == kList || lb.kind == kQuote) {
			lb.lines = append(lb.lines, trimmed)
			continue
		}
		blocks = append(blocks, block{kind: kPara, lines: []string{trimmed}, blankBefore: hadBlank})
	}
	return blocks
}

// layout is pass two: one block to lines at width w.
func layout(b block, w int) []outLine {
	switch b.kind {
	case kRule:
		return []outLine{{rule: true}}
	case kCode:
		return codeLines(b.lines, b.ext, w)
	case kTable:
		return layoutTable(b.table, w)
	case kMath:
		return layoutMath(b.lines, w)
	case kHead:
		return wrapLines(inline(b.lines[0]), w, "", "", &headStyle)
	case kQuote:
		prefix := "  "
		if w < 3 {
			prefix = ""
		}
		var out []outLine
		var para []string
		flush := func() {
			if len(para) > 0 {
				out = append(out, wrapLines(inline(strings.Join(para, " ")), w, prefix, prefix, nil)...)
				para = nil
			}
		}
		for _, l := range b.lines {
			if strings.TrimSpace(l) == "" {
				flush()
				out = append(out, outLine{})
				continue
			}
			if m := reList.FindStringSubmatch(l); m != nil {
				flush()
				first := prefix + strings.Repeat(" ", len(m[1])) + m[2] + " "
				if ansi.StringWidth(first) > w-1 {
					first = prefix + m[2] + " "
				}
				rest := strings.Repeat(" ", ansi.StringWidth(first))
				if ansi.StringWidth(first) > w-1 {
					first, rest = prefix, prefix
				}
				out = append(out, wrapLines(inline(m[3]), w, first, rest, nil)...)
				continue
			}
			para = append(para, l)
		}
		flush()
		return out
	case kList:
		first := strings.Repeat(" ", b.indent) + b.marker + " "
		if ansi.StringWidth(first) > w-1 {
			first = b.marker + " "
		}
		rest := strings.Repeat(" ", ansi.StringWidth(first))
		if ansi.StringWidth(first) > w-1 {
			first, rest = "", ""
		}
		return wrapLines(inline(strings.Join(b.lines, " ")), w, first, rest, nil)
	}
	return wrapLines(inline(strings.Join(b.lines, " ")), w, "", "", nil)
}

// wrapLines word-wraps text; the first row gets firstPfx, later rows restPfx.
func wrapLines(text string, w int, firstPfx, restPfx string, st *lipgloss.Style) []outLine {
	var rows []string
	pfx := firstPfx
	avail := func() int { return max(1, w-ansi.StringWidth(pfx)) }
	cur, curW := "", 0
	flush := func() {
		rows = append(rows, pfx+cur)
		pfx = restPfx
		cur, curW = "", 0
	}
	for _, word := range strings.Fields(text) {
		ww := ansi.StringWidth(word)
		switch {
		case ww > avail():
			if cur != "" {
				flush()
			}
			pieces := breakCells(word, avail())
			for _, p := range pieces[:len(pieces)-1] {
				cur = p
				flush()
			}
			cur, curW = pieces[len(pieces)-1], ansi.StringWidth(pieces[len(pieces)-1])
		case cur == "":
			cur, curW = word, ww
		case curW+1+ww <= avail():
			cur += " " + word
			curW += 1 + ww
		default:
			flush()
			cur, curW = word, ww
		}
	}
	if cur != "" || len(rows) == 0 {
		flush()
	}
	out := make([]outLine, len(rows))
	for i, r := range rows {
		if st != nil {
			r = st.Render(r)
		}
		out[i] = outLine{s: r}
	}
	return out
}

// breakCells splits s into pieces of at most w cells (a wide rune wider than
// w stands alone). Always returns at least one piece.
func breakCells(s string, w int) []string {
	var out []string
	var cur strings.Builder
	cw := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if cw > 0 && cw+rw > w {
			out = append(out, cur.String())
			cur.Reset()
			cw = 0
		}
		cur.WriteRune(r)
		cw += rw
	}
	if cur.Len() > 0 || len(out) == 0 {
		out = append(out, cur.String())
	}
	return out
}

// codeLines never reflows: lines are cut at w cells and colored by ext.
func codeLines(lines []string, ext string, w int) []outLine {
	var spans [][]highlight.Span
	if ext != "" {
		spans = highlight.Highlight("x"+ext, strings.Join(lines, "\n"))
	}
	var out []outLine
	for li, line := range lines {
		runes := []rune(line)
		var sp []highlight.Span
		if li < len(spans) {
			sp = spans[li]
		}
		start, cw := 0, 0
		emit := func(end int) {
			out = append(out, outLine{s: styled(runes, start, end, sp)})
			start, cw = end, 0
		}
		for i, r := range runes {
			rw := runewidth.RuneWidth(r)
			if cw > 0 && cw+rw > w {
				emit(i)
			}
			cw += rw
		}
		emit(len(runes))
	}
	return out
}

// styled renders runes[from:to] with the spans of the whole line.
// Spans are sorted and non-overlapping, so a single forward scan suffices.
func styled(runes []rune, from, to int, spans []highlight.Span) string {
	if len(spans) == 0 || from >= to {
		return string(runes[from:to])
	}
	var sb strings.Builder
	si := 0
	for si < len(spans) && spans[si].End <= from {
		si++
	}
	for i := from; i < to; {
		for si < len(spans) && spans[si].End <= i {
			si++
		}
		if si < len(spans) && spans[si].Start <= i {
			j := min(to, spans[si].End)
			sb.WriteString(spans[si].Style.Render(string(runes[i:j])))
			i = j
			continue
		}
		j := to
		if si < len(spans) && spans[si].Start < j {
			j = spans[si].Start
		}
		sb.WriteString(string(runes[i:j]))
		i = j
	}
	return sb.String()
}

func isPunct(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

// inline strips inline Markdown from one paragraph's text.
func inline(s string) string {
	s = dropPlaceholderRunes(s) // text from the server must not forge a placeholder
	var held []string
	hold := func(lit string) string {
		held = append(held, lit)
		return "" + strconv.Itoa(len(held)-1) + ""
	}
	var sb strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && (s[i+1] == '(' || s[i+1] == '['):
			if content, end, ok := findDelimMathEnd(s, i); ok {
				sb.WriteString(hold(renderMath(content)))
				i = end
				continue
			}
			sb.WriteString(hold(s[i+1 : i+2]))
			i += 2
		case c == '\\' && i+1 < len(s) && isPunct(s[i+1]):
			sb.WriteString(hold(s[i+1 : i+2]))
			i += 2
		case c == '$':
			if content, end, ok := findInlineMathEnd(s, i); ok {
				sb.WriteString(hold(renderMath(content)))
				i = end
				continue
			}
			sb.WriteByte(c)
			i++
		case c == '`':
			n := 1
			for i+n < len(s) && s[i+n] == '`' {
				n++
			}
			fence := s[i : i+n]
			end := -1
			for j := i + n; j < len(s); j++ {
				if strings.HasPrefix(s[j:], fence) && (j+n >= len(s) || s[j+n] != '`') && s[j-1] != '`' {
					end = j
					break
				}
			}
			if end < 0 {
				sb.WriteString(fence)
				i += n
				continue
			}
			code := s[i+n : end]
			if len(code) > 1 && code[0] == ' ' && code[len(code)-1] == ' ' {
				code = code[1 : len(code)-1]
			}
			sb.WriteString(hold(code))
			i = end + n
		default:
			sb.WriteByte(c)
			i++
		}
	}
	t := sb.String()
	t = reLink.ReplaceAllString(t, "$1")
	t = stripDelims(reBold1, t)
	t = stripDelims(reBold2, t)
	t = stripDelims(reItalic, t)
	// Unescape only between placeholders, and drop placeholder lookalikes that
	// an entity could produce (&#xE000;).
	var out strings.Builder
	last := 0
	for _, loc := range rePlace.FindAllStringSubmatchIndex(t, -1) {
		out.WriteString(dropPlaceholderRunes(html.UnescapeString(t[last:loc[0]])))
		idx, err := strconv.Atoi(t[loc[2]:loc[3]])
		if err == nil && idx >= 0 && idx < len(held) {
			out.WriteString(held[idx])
		} else {
			out.WriteString(t[loc[0]:loc[1]])
		}
		last = loc[1]
	}
	out.WriteString(dropPlaceholderRunes(html.UnescapeString(t[last:])))
	return out.String()
}

func dropPlaceholderRunes(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0xE000 || r == 0xE001 {
			return -1
		}
		return r
	}, s)
}

// stripDelims replaces each match of re by its first group, but only when the
// match is not glued to a letter, digit or underscore (so __init__ and 2*x*y
// keep their characters, like CommonMark).
func stripDelims(re *regexp.Regexp, t string) string {
	var out strings.Builder
	last := 0
	for _, loc := range re.FindAllStringSubmatchIndex(t, -1) {
		before, _ := utf8.DecodeLastRuneInString(t[:loc[0]])
		after, _ := utf8.DecodeRuneInString(t[loc[1]:])
		if wordRune(before) || wordRune(after) {
			continue
		}
		out.WriteString(t[last:loc[0]])
		out.WriteString(t[loc[2]:loc[3]])
		last = loc[1]
	}
	out.WriteString(t[last:])
	return out.String()
}

func wordRune(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
}
