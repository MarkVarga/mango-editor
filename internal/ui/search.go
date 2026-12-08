package ui

import (
	"bytes"
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	projectSearchMaxMatches = 500
	projectSearchMaxFile    = 2 << 20 // 2 MiB
	projectSearchMaxWidth   = 78
	projectSearchMaxRows    = 10
)

type previewLine struct {
	lineNum int // 1-based
	text    string
	isMatch bool
	start   int // rune col of match (only when isMatch)
	end     int
}

type projectMatch struct {
	rel      string
	full     string
	line     int // 0-based
	startCol int // rune col
	endCol   int // rune col
	text     string
	preview  []previewLine
}

type projectSearchMsg struct {
	seq       int
	matches   []projectMatch
	fileCount int
	truncated bool
}

type projectSearch struct {
	query         []rune
	cur           int
	allSel        bool
	caseSensitive bool
	searching     bool
	matches       []projectMatch
	fileCount     int
	truncated     bool
	sel, top      int
}

var (
	searchMatchStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	searchPathStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("111"))
	searchPreviewCurLn = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
)

func (m *Model) openProjectSearch() tea.Cmd {
	m.hover = nil
	m.pick = nil
	m.actions = nil
	m.rename = nil
	m.find = nil
	m.quick = nil
	m.endCompletion()
	m.endSignature()
	m.snip = nil
	m.awaitingPaste = false

	initial := m.lastSearchQuery
	if m.buf != nil {
		if start, end, ok := m.selection(); ok && start.Line == end.Line && end.Col > start.Col {
			initial = string(m.buf.Line(start.Line)[start.Col:end.Col])
		}
	}
	rs := cleanRenameText(initial)
	m.search = &projectSearch{
		query:         rs,
		cur:           len(rs),
		allSel:        len(rs) > 0,
		caseSensitive: m.lastSearchCase,
	}
	if len(rs) > 0 {
		return m.triggerProjectSearch()
	}
	return nil
}

func (m *Model) triggerProjectSearch() tea.Cmd {
	s := m.search
	if s == nil {
		return nil
	}
	m.searchSeq++
	m.lastSearchQuery = string(s.query)
	m.lastSearchCase = s.caseSensitive
	if len(s.query) == 0 {
		s.searching = false
		s.matches = nil
		s.fileCount = 0
		s.truncated = false
		s.sel, s.top = 0, 0
		return nil
	}
	s.searching = true
	// Snapshot open buffers on the UI goroutine so the background scan never
	// races with Model.tabs and searches unsaved edits accurately.
	openDocs := make(map[string]string, len(m.tabs))
	for _, t := range m.tabs {
		openDocs[t.bufKey] = t.buf.Text()
	}
	seq := m.searchSeq
	root := m.root
	query := append([]rune(nil), s.query...)
	caseSens := s.caseSensitive
	return runProjectSearch(root, seq, query, caseSens, openDocs)
}

func runProjectSearch(root string, seq int, query []rune, caseSensitive bool, openDocs map[string]string) tea.Cmd {
	return func() tea.Msg {
		needle := query
		if !caseSensitive {
			needle = make([]rune, len(query))
			for i, r := range query {
				needle[i] = unicode.ToLower(r)
			}
		}
		n := len(needle)

		// Collect candidate files first in deterministic sorted order.
		type fileItem struct{ rel, full string }
		var files []fileItem
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if path != root && quickOpenSkipDirs[name] {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return nil
			}
			files = append(files, fileItem{rel: filepath.ToSlash(rel), full: path})
			return nil
		})
		slices.SortFunc(files, func(a, b fileItem) int {
			return cmp.Compare(strings.ToLower(a.rel), strings.ToLower(b.rel))
		})

		var matches []projectMatch
		fileCount := 0
		truncated := false

		for _, f := range files {
			var content string
			if text, ok := openDocs[lsp.Canonical(f.full)]; ok {
				content = text
			} else {
				info, err := os.Stat(f.full)
				if err != nil || !info.Mode().IsRegular() || info.Size() > projectSearchMaxFile {
					continue
				}
				data, err := os.ReadFile(f.full)
				if err != nil {
					continue
				}
				sniff := data
				if len(sniff) > 8192 {
					sniff = sniff[:8192]
				}
				if bytes.IndexByte(sniff, 0) >= 0 {
					continue // skip binary files
				}
				content = string(data)
			}

			rawLines := strings.Split(content, "\n")
			fileMatched := false
			for ln, raw := range rawLines {
				clean := strings.TrimSuffix(raw, "\r")
				rs := []rune(clean)
				if len(rs) < n {
					continue
				}
				for col := 0; col <= len(rs)-n; {
					ok := true
					for j := 0; j < n; j++ {
						r := rs[col+j]
						if !caseSensitive {
							r = unicode.ToLower(r)
						}
						if r != needle[j] {
							ok = false
							break
						}
					}
					if ok {
						if !fileMatched {
							fileMatched = true
							fileCount++
						}
						matches = append(matches, projectMatch{
							rel:      f.rel,
							full:     f.full,
							line:     ln,
							startCol: col,
							endCol:   col + n,
							text:     clean,
							preview:  buildPreview(rawLines, ln, col, col+n),
						})
						if len(matches) >= projectSearchMaxMatches {
							truncated = true
							return projectSearchMsg{seq: seq, matches: matches, fileCount: fileCount, truncated: truncated}
						}
						col += n
					} else {
						col++
					}
				}
			}
		}
		return projectSearchMsg{seq: seq, matches: matches, fileCount: fileCount, truncated: truncated}
	}
}

func buildPreview(rawLines []string, matchLine, startCol, endCol int) []previewLine {
	from := max(0, matchLine-2)
	to := min(len(rawLines)-1, matchLine+2)
	out := make([]previewLine, 0, to-from+1)
	for i := from; i <= to; i++ {
		pl := previewLine{
			lineNum: i + 1,
			text:    strings.TrimSuffix(rawLines[i], "\r"),
			isMatch: i == matchLine,
		}
		if i == matchLine {
			pl.start = startCol
			pl.end = endCol
		}
		out = append(out, pl)
	}
	return out
}

func (m *Model) applyProjectSearch(msg projectSearchMsg) {
	if msg.seq != m.searchSeq || m.search == nil {
		return
	}
	m.search.searching = false
	m.search.matches = msg.matches
	m.search.fileCount = msg.fileCount
	m.search.truncated = msg.truncated
	m.search.sel = 0
	m.search.top = 0
}

func (s *projectSearch) insert(text string) bool {
	rs := cleanRenameText(text)
	if len(rs) == 0 {
		return false
	}
	if s.allSel {
		s.query = rs
		s.cur = len(rs)
		s.allSel = false
		return true
	}
	head := append([]rune(nil), s.query[:s.cur]...)
	tail := s.query[s.cur:]
	s.query = append(append(head, rs...), tail...)
	s.cur += len(rs)
	return true
}

func (m *Model) handleProjectSearchKey(stroke, text string) tea.Cmd {
	s := m.search
	if s == nil {
		return nil
	}
	switch stroke {
	case "esc":
		m.search = nil
		return nil
	case "enter":
		if len(s.matches) > 0 && s.sel >= 0 && s.sel < len(s.matches) {
			mt := s.matches[s.sel]
			m.search = nil
			m.openAt(mt.full, func(b *buffer.Buffer) buffer.Pos {
				return buffer.Pos{Line: mt.line, Col: mt.startCol}
			}, true)
		} else {
			m.search = nil
		}
		return nil
	case "alt+c":
		s.caseSensitive = !s.caseSensitive
		return m.triggerProjectSearch()
	case "up", "ctrl+p":
		if s.sel > 0 {
			s.sel--
		}
	case "down", "ctrl+n":
		if s.sel+1 < len(s.matches) {
			s.sel++
		}
	case "pgup":
		s.sel = max(0, s.sel-projectSearchMaxRows)
	case "pgdown":
		s.sel = min(max(0, len(s.matches)-1), s.sel+projectSearchMaxRows)
	case "left":
		if s.allSel {
			s.cur, s.allSel = 0, false
		} else if s.cur > 0 {
			s.cur--
		}
	case "right":
		if s.allSel {
			s.cur, s.allSel = len(s.query), false
		} else if s.cur < len(s.query) {
			s.cur++
		}
	case "home":
		s.cur, s.allSel = 0, false
	case "end":
		s.cur, s.allSel = len(s.query), false
	case "ctrl+a":
		s.allSel = len(s.query) > 0
		s.cur = len(s.query)
	case "ctrl+u":
		if len(s.query) > 0 {
			s.query, s.cur, s.allSel = nil, 0, false
			return m.triggerProjectSearch()
		}
	case "backspace":
		if s.allSel {
			s.query, s.cur, s.allSel = nil, 0, false
			return m.triggerProjectSearch()
		} else if s.cur > 0 {
			s.query = append(s.query[:s.cur-1], s.query[s.cur:]...)
			s.cur--
			return m.triggerProjectSearch()
		}
	case "delete":
		if s.allSel {
			s.query, s.cur, s.allSel = nil, 0, false
			return m.triggerProjectSearch()
		} else if s.cur < len(s.query) {
			s.query = append(s.query[:s.cur], s.query[s.cur+1:]...)
			return m.triggerProjectSearch()
		}
	default:
		if text != "" && s.insert(text) {
			return m.triggerProjectSearch()
		}
	}
	if s.sel < s.top {
		s.top = s.sel
	}
	if s.sel >= s.top+projectSearchMaxRows {
		s.top = s.sel - projectSearchMaxRows + 1
	}
	return nil
}

// highlightSpan renders line with runes [start, end) highlighted (replacing tabs with spaces).
func highlightSpan(line string, start, end int, selected bool) string {
	rs := []rune(line)
	var sb strings.Builder
	for i, r := range rs {
		ch := string(r)
		if r == '\t' {
			ch = "  "
		} else if unicode.IsControl(r) || isInvisible(r) {
			ch = " "
		}
		if !selected && i >= start && i < end {
			sb.WriteString(searchMatchStyle.Render(ch))
		} else {
			sb.WriteString(ch)
		}
	}
	return sb.String()
}

func (s *projectSearch) lines(editorW, maxBody int) []string {
	if editorW < 12 || maxBody < 6 {
		return nil
	}
	inner := max(1, min(projectSearchMaxWidth, editorW-2))

	caseTag := ""
	if s.caseSensitive {
		caseTag = " [Aa]"
	}
	var title string
	switch {
	case s.searching:
		title = " Search in Project (searching…)" + caseTag + " "
	case len(s.query) == 0:
		title = " Search in Project" + caseTag + " "
	case len(s.matches) == 0:
		title = " Search in Project (0 matches)" + caseTag + " "
	default:
		plus := ""
		if s.truncated {
			plus = "+"
		}
		title = fmt.Sprintf(" Search in Project (%d%s in %d files)%s ", len(s.matches), plus, s.fileCount, caseTag)
	}
	tTrunc := ansi.Truncate(title, inner, "")
	out := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}

	fieldW := max(1, inner-3)
	inputRow := findLabelStyle.Render("> ") + renderFindField(s.query, s.cur, s.allSel, true, fieldW)
	out = append(out, pickBoxStyle.Render("│")+boxFill(" "+inputRow, inner)+pickBoxStyle.Render("│"))
	out = append(out, pickBoxStyle.Render("├"+strings.Repeat("─", inner)+"┤"))

	// Decide whether we have room for the bottom context preview pane.
	var prevLines []previewLine
	if len(s.matches) > 0 && s.sel >= 0 && s.sel < len(s.matches) && maxBody >= 12 {
		prevLines = s.matches[s.sel].preview
	}
	prevReserve := 0
	if len(prevLines) > 0 {
		prevReserve = len(prevLines) + 1 // +1 for divider
	}
	maxListRows := min(projectSearchMaxRows, max(1, maxBody-4-prevReserve))

	switch {
	case s.searching && len(s.matches) == 0:
		out = append(out, pickBoxStyle.Render("│")+boxFill("  searching…", inner)+pickBoxStyle.Render("│"))
	case len(s.query) == 0:
		out = append(out, pickBoxStyle.Render("│")+boxFill("  type to search across workspace files", inner)+pickBoxStyle.Render("│"))
	case len(s.matches) == 0:
		out = append(out, pickBoxStyle.Render("│")+boxFill("  no matches", inner)+pickBoxStyle.Render("│"))
	default:
		rows := min(len(s.matches), maxListRows)
		top := max(0, min(s.top, len(s.matches)-rows))
		pathColW := min(28, max(12, inner/3))
		for i := 0; i < rows; i++ {
			idx := top + i
			mt := s.matches[idx]
			sel := idx == s.sel
			prefix := "  "
			if sel {
				prefix = "▶ "
			}
			loc := fmt.Sprintf("%s:%d", mt.rel, mt.line+1)
			locTrunc := ansi.Truncate(loc, pathColW, "…")
			locPad := locTrunc + strings.Repeat(" ", max(0, pathColW-ansi.StringWidth(locTrunc)))
			if !sel {
				locPad = searchPathStyle.Render(locPad)
			}
			trimmed := strings.TrimLeft(mt.text, " \t")
			trimOff := len([]rune(mt.text)) - len([]rune(trimmed))
			snippet := highlightSpan(trimmed, max(0, mt.startCol-trimOff), max(0, mt.endCol-trimOff), sel)
			row := ansi.Truncate(prefix+locPad+"  "+snippet, inner, "")
			row += strings.Repeat(" ", max(0, inner-ansi.StringWidth(row)))
			if sel {
				row = pickSelStyle.Render(row)
			} else {
				row = boxFill(row, inner)
			}
			out = append(out, pickBoxStyle.Render("│")+row+pickBoxStyle.Render("│"))
		}
	}

	if len(prevLines) > 0 {
		out = append(out, pickBoxStyle.Render("├"+strings.Repeat("─", inner)+"┤"))
		for _, pl := range prevLines {
			var numStr string
			if pl.isMatch {
				numStr = searchPreviewCurLn.Render(fmt.Sprintf(">%4d ", pl.lineNum))
			} else {
				numStr = gutterStyle.Render(fmt.Sprintf(" %4d ", pl.lineNum))
			}
			code := highlightSpan(pl.text, pl.start, pl.end, !pl.isMatch)
			if !pl.isMatch {
				code = highlightSpan(pl.text, -1, -1, false)
			}
			out = append(out, pickBoxStyle.Render("│")+boxFill(numStr+code, inner)+pickBoxStyle.Render("│"))
		}
	}

	foot := " ↑/↓ · Enter open · Alt+C Aa · Esc "
	fTrunc := ansi.Truncate(foot, inner, "")
	out = append(out, pickBoxStyle.Render("└"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"┘"))
	return out
}

func (m Model) overlaySearch(lines []string, w int) []string {
	if m.search == nil || len(lines) == 0 {
		return lines
	}
	bar := 0
	if len(m.tabs) > 0 {
		bar = 1
	}
	box := m.search.lines(w, len(lines)-bar)
	if len(box) == 0 {
		return lines
	}
	bw := 0
	for _, b := range box {
		bw = max(bw, ansi.StringWidth(b))
	}
	col := max(0, (w-bw)/2)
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
