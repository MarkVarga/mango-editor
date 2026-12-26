package ui

import (
	"bytes"
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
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
	searchGlobCacheTTL      = 30 * time.Second
)

type searchGlobPoolMsg struct {
	root string
	pool []string
}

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
	regexErr  string
}

type projectSearch struct {
	query         []rune
	cur           int
	allSel        bool
	glob          []rune
	gCur          int
	gAllSel       bool
	globPool      []string // cached workspace files, dir/**, and *.ext patterns for suggestions
	globSugg      []string // live suggestions for the current comma-separated token
	globSuggIdx   int
	replace       []rune
	rCur          int
	rAllSel       bool
	showReplace   bool
	focusField    int // 0=query, 1=glob, 2=replace
	caseSensitive bool
	useRegex      bool
	wholeWord     bool
	regexErr      string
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
	var cachedPool []string
	needScan := true
	if len(m.searchGlobCache) > 0 && time.Since(m.searchGlobAt) < searchGlobCacheTTL {
		cachedPool = m.searchGlobCache
		needScan = false
	}
	m.search = &projectSearch{
		query:         rs,
		cur:           len(rs),
		allSel:        len(rs) > 0,
		caseSensitive: m.lastSearchCase,
		globPool:      cachedPool,
	}
	var cmds []tea.Cmd
	if needScan && m.root != "" {
		root := m.root
		cmds = append(cmds, func() tea.Msg {
			return searchGlobPoolMsg{root: root, pool: collectSearchGlobPool(root)}
		})
	}
	if len(rs) > 0 {
		cmds = append(cmds, m.triggerProjectSearch())
	}
	return tea.Batch(cmds...)
}

func (m *Model) applySearchGlobPool(msg searchGlobPoolMsg) {
	if msg.root != m.root {
		return
	}
	m.searchGlobCache = msg.pool
	m.searchGlobAt = time.Now()
	if m.search != nil {
		m.search.globPool = msg.pool
		m.search.refreshGlobSuggestions()
	}
}

// collectSearchGlobPool walks root once (skipping ignored dirs, capped at 2000
// files) to build completion candidates for the Files glob input: extension
// patterns (*.go), directory globs (internal/ui/**), and workspace file paths.
func collectSearchGlobPool(root string) []string {
	if root == "" {
		return nil
	}
	extSeen := map[string]struct{}{}
	dirSeen := map[string]struct{}{}
	var exts, dirs, files []string
	const maxFiles = 2000
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && quickOpenSkipDirs[name] {
				return filepath.SkipDir
			}
			if path != root {
				if rel, err := filepath.Rel(root, path); err == nil {
					pat := filepath.ToSlash(rel) + "/**"
					if _, ok := dirSeen[pat]; !ok {
						dirSeen[pat] = struct{}{}
						dirs = append(dirs, pat)
					}
				}
			}
			return nil
		}
		if len(files) >= maxFiles {
			return nil
		}
		if rel, err := filepath.Rel(root, path); err == nil {
			relSlash := filepath.ToSlash(rel)
			files = append(files, relSlash)
			if ext := filepath.Ext(name); ext != "" {
				pat := "*" + ext
				if _, ok := extSeen[pat]; !ok {
					extSeen[pat] = struct{}{}
					exts = append(exts, pat)
				}
			}
		}
		return nil
	})
	slices.Sort(exts)
	slices.Sort(dirs)
	slices.Sort(files)
	out := make([]string, 0, len(exts)+len(dirs)+len(files))
	out = append(out, exts...)
	out = append(out, dirs...)
	out = append(out, files...)
	return out
}

// globTokenAtCursor extracts the comma-separated token before gCur and its
// start rune index, plus any leading "!" exclusion prefix.
func (s *projectSearch) globTokenAtCursor() (tokStart int, neg bool, token string) {
	prefix := string(s.glob[:min(s.gCur, len(s.glob))])
	lastComma := strings.LastIndexByte(prefix, ',')
	raw := prefix
	tokStart = 0
	if lastComma >= 0 {
		raw = prefix[lastComma+1:]
		tokStart = len([]rune(prefix[:lastComma+1]))
	}
	trimmed := strings.TrimLeft(raw, " \t")
	tokStart += len([]rune(raw)) - len([]rune(trimmed))
	if strings.HasPrefix(trimmed, "!") {
		neg = true
		trimmed = strings.TrimLeft(trimmed[1:], " \t")
		tokStart = len([]rune(prefix)) - len([]rune(trimmed))
	}
	return tokStart, neg, trimmed
}

func (s *projectSearch) refreshGlobSuggestions() {
	s.globSugg = nil
	s.globSuggIdx = 0
	if s.focusField != 1 || len(s.globPool) == 0 {
		return
	}
	_, _, tok := s.globTokenAtCursor()
	if tok == "" {
		return
	}
	low := strings.ToLower(tok)
	var prefMatches, subMatches []string
	for _, cand := range s.globPool {
		cl := strings.ToLower(cand)
		if cl == low {
			continue
		}
		base := strings.ToLower(filepath.Base(cand))
		switch {
		case strings.HasPrefix(cl, low) || strings.HasPrefix(base, low):
			prefMatches = append(prefMatches, cand)
		case strings.Contains(cl, low):
			subMatches = append(subMatches, cand)
		}
		if len(prefMatches) >= 6 {
			break
		}
	}
	s.globSugg = append(prefMatches, subMatches...)
	if len(s.globSugg) > 6 {
		s.globSugg = s.globSugg[:6]
	}
}

func (s *projectSearch) acceptGlobSuggestion() bool {
	if s.focusField != 1 || len(s.globSugg) == 0 {
		return false
	}
	idx := s.globSuggIdx
	if idx < 0 || idx >= len(s.globSugg) {
		idx = 0
	}
	chosen := s.globSugg[idx]
	tokStart, _, _ := s.globTokenAtCursor()
	head := append([]rune(nil), s.glob[:tokStart]...)
	tail := s.glob[min(s.gCur, len(s.glob)):]
	ins := []rune(chosen)
	s.glob = append(append(head, ins...), tail...)
	s.gCur = tokStart + len(ins)
	s.gAllSel = false
	s.refreshGlobSuggestions()
	return true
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
	useRegex := s.useRegex
	wholeWord := s.wholeWord
	globStr := strings.TrimSpace(string(s.glob))
	return runProjectSearch(root, seq, query, caseSens, useRegex, wholeWord, globStr, openDocs)
}

// matchSearchGlob checks relSlash (forward-slash relative path) against a
// comma-separated glob list supporting optional "!" exclusions (e.g. "*.go, !*_test.go").
func matchSearchGlob(globStr, relSlash string) bool {
	if globStr == "" {
		return true
	}
	base := filepath.Base(relSlash)
	var includes, excludes []string
	for _, part := range strings.Split(globStr, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "!") {
			if ex := strings.TrimSpace(p[1:]); ex != "" {
				excludes = append(excludes, ex)
			}
		} else {
			includes = append(includes, p)
		}
	}
	matchOne := func(pat string) bool {
		pat = filepath.ToSlash(pat)
		if strings.Contains(pat, "/") {
			ok, err := filepath.Match(pat, relSlash)
			if err == nil && ok {
				return true
			}
			// Handle "**/" prefix recursively.
			if strings.HasPrefix(pat, "**/") {
				sub := strings.TrimPrefix(pat, "**/")
				if ok, _ := filepath.Match(sub, base); ok {
					return true
				}
				if ok, _ := filepath.Match(sub, relSlash); ok {
					return true
				}
			}
			if strings.HasSuffix(pat, "/**") {
				pref := strings.TrimSuffix(pat, "/**") + "/"
				return strings.HasPrefix(relSlash, pref)
			}
			return false
		}
		ok, err := filepath.Match(pat, base)
		return err == nil && ok
	}
	if len(includes) > 0 {
		matched := false
		for _, inc := range includes {
			if matchOne(inc) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	for _, exc := range excludes {
		if matchOne(exc) {
			return false
		}
	}
	return true
}

func runProjectSearch(root string, seq int, query []rune, caseSensitive, useRegex, wholeWord bool, globStr string, openDocs map[string]string) tea.Cmd {
	return func() tea.Msg {
		var re *regexp.Regexp
		if useRegex {
			var err error
			re, err = compileSearchRegex(string(query), caseSensitive)
			if err != nil {
				return projectSearchMsg{seq: seq, regexErr: err.Error()}
			}
		}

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
			relSlash := filepath.ToSlash(rel)
			if !matchSearchGlob(globStr, relSlash) {
				return nil
			}
			files = append(files, fileItem{rel: relSlash, full: path})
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
				spans := findLineMatches(rs, query, caseSensitive, wholeWord, re)
				for _, sp := range spans {
					if !fileMatched {
						fileMatched = true
						fileCount++
					}
					matches = append(matches, projectMatch{
						rel:      f.rel,
						full:     f.full,
						line:     ln,
						startCol: sp[0],
						endCol:   sp[1],
						text:     clean,
						preview:  buildPreview(rawLines, ln, sp[0], sp[1]),
					})
					if len(matches) >= projectSearchMaxMatches {
						truncated = true
						return projectSearchMsg{seq: seq, matches: matches, fileCount: fileCount, truncated: truncated}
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
	m.search.regexErr = msg.regexErr
	m.search.matches = msg.matches
	m.search.fileCount = msg.fileCount
	m.search.truncated = msg.truncated
	m.search.sel = 0
	m.search.top = 0
}

func (s *projectSearch) activeField() (buf *[]rune, cur *int, allSel *bool) {
	switch s.focusField {
	case 1:
		return &s.glob, &s.gCur, &s.gAllSel
	case 2:
		if s.showReplace {
			return &s.replace, &s.rCur, &s.rAllSel
		}
	}
	return &s.query, &s.cur, &s.allSel
}

func (s *projectSearch) insert(text string) bool {
	rs := cleanRenameText(text)
	if len(rs) == 0 {
		return false
	}
	buf, cur, allSel := s.activeField()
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

func (m *Model) projectReplaceAll() (totalRepl, totalFiles int) {
	s := m.search
	if s == nil || len(s.query) == 0 || s.regexErr != "" || len(s.matches) == 0 {
		return 0, 0
	}
	// Group matches by file path preserving document order.
	byFile := map[string][]projectMatch{}
	var order []string
	for _, mt := range s.matches {
		if _, seen := byFile[mt.full]; !seen {
			order = append(order, mt.full)
		}
		byFile[mt.full] = append(byFile[mt.full], mt)
	}
	rep := s.replace
	for _, fullPath := range order {
		fMatches := byFile[fullPath]
		if idx := m.findTab(fullPath); idx >= 0 {
			t := m.tabs[idx]
			t.buf.Atomic(func() {
				for i := len(fMatches) - 1; i >= 0; i-- {
					mt := fMatches[i]
					replaceRange(t.buf, buffer.Pos{Line: mt.line, Col: mt.startCol}, buffer.Pos{Line: mt.line, Col: mt.endCol}, rep)
				}
			})
			t.cur = t.buf.Clamp(t.cur)
			t.rehighlight()
			totalRepl += len(fMatches)
			totalFiles++
			continue
		}
		b, err := buffer.Load(fullPath)
		if err != nil {
			continue
		}
		b.Atomic(func() {
			for i := len(fMatches) - 1; i >= 0; i-- {
				mt := fMatches[i]
				replaceRange(b, buffer.Pos{Line: mt.line, Col: mt.startCol}, buffer.Pos{Line: mt.line, Col: mt.endCol}, rep)
			}
		})
		if err := b.Save(); err != nil {
			continue
		}
		totalRepl += len(fMatches)
		totalFiles++
	}
	if totalFiles > 0 {
		if m.gitRoot != "" {
			m.gitDirty = true
		}
		m.status = fmt.Sprintf("replaced %d occurrences across %d file(s)", totalRepl, totalFiles)
	}
	return totalRepl, totalFiles
}

func (m *Model) handleProjectSearchKey(stroke, text string) tea.Cmd {
	s := m.search
	if s == nil {
		return nil
	}
	maxField := 1
	if s.showReplace {
		maxField = 2
	}
	switch stroke {
	case "esc":
		m.search = nil
		return nil
	case "tab":
		s.focusField = (s.focusField + 1) % (maxField + 1)
		s.refreshGlobSuggestions()
		return nil
	case "shift+tab":
		s.focusField = (s.focusField - 1 + (maxField + 1)) % (maxField + 1)
		s.refreshGlobSuggestions()
		return nil
	case "ctrl+space", "ctrl+@", "alt+space":
		if s.focusField == 1 && len(s.globSugg) > 0 {
			if s.acceptGlobSuggestion() {
				return m.triggerProjectSearch()
			}
		}
		return nil
	case "ctrl+h":
		s.showReplace = !s.showReplace
		if s.showReplace {
			s.focusField = 2
		} else if s.focusField == 2 {
			s.focusField = 0
		}
		s.refreshGlobSuggestions()
		return nil
	case "ctrl+r", "alt+enter":
		if s.showReplace {
			if n, _ := m.projectReplaceAll(); n > 0 {
				return m.triggerProjectSearch()
			}
		}
		return nil
	case "enter":
		if s.focusField == 1 && len(s.globSugg) > 0 {
			if s.acceptGlobSuggestion() {
				return m.triggerProjectSearch()
			}
			return nil
		}
		if s.focusField == 1 && len(s.query) == 0 {
			s.focusField = 0
			return nil
		}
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
	case "alt+r":
		s.useRegex = !s.useRegex
		return m.triggerProjectSearch()
	case "alt+w":
		s.wholeWord = !s.wholeWord
		return m.triggerProjectSearch()
	case "up", "ctrl+p":
		if s.focusField == 1 && len(s.globSugg) > 0 {
			s.globSuggIdx = (s.globSuggIdx - 1 + len(s.globSugg)) % len(s.globSugg)
			return nil
		}
		if s.sel > 0 {
			s.sel--
		}
	case "down", "ctrl+n":
		if s.focusField == 1 && len(s.globSugg) > 0 {
			s.globSuggIdx = (s.globSuggIdx + 1) % len(s.globSugg)
			return nil
		}
		if s.sel+1 < len(s.matches) {
			s.sel++
		}
	case "pgup":
		s.sel = max(0, s.sel-projectSearchMaxRows)
	case "pgdown":
		s.sel = min(max(0, len(s.matches)-1), s.sel+projectSearchMaxRows)
	default:
		buf, cur, allSel := s.activeField()
		changed := false
		switch stroke {
		case "left":
			if *allSel {
				*cur, *allSel = 0, false
			} else if *cur > 0 {
				*cur--
			}
		case "right":
			if s.focusField == 1 && !*allSel && *cur == len(*buf) && len(s.globSugg) > 0 {
				if s.acceptGlobSuggestion() {
					return m.triggerProjectSearch()
				}
			}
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
			if text != "" && s.insert(text) {
				changed = true
			}
		}
		if changed {
			if s.focusField == 1 {
				s.refreshGlobSuggestions()
			}
			if s.focusField != 2 {
				return m.triggerProjectSearch()
			}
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

	var title string
	switch {
	case s.regexErr != "":
		title = " Search in Project (invalid regex) "
	case s.searching:
		title = " Search in Project (searching…) "
	case len(s.query) == 0:
		title = " Search in Project "
	case len(s.matches) == 0:
		title = " Search in Project (0 matches) "
	default:
		plus := ""
		if s.truncated {
			plus = "+"
		}
		title = fmt.Sprintf(" Search in Project (%d%s in %d files) ", len(s.matches), plus, s.fileCount)
	}
	tTrunc := ansi.Truncate(title, inner, "")
	out := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}

	fieldW := max(1, inner-9)
	inputRow := findLabelStyle.Render("Find    ") + renderFindField(s.query, s.cur, s.allSel, s.focusField == 0, fieldW)
	out = append(out, pickBoxStyle.Render("│")+boxFill(" "+inputRow, inner)+pickBoxStyle.Render("│"))
	globRow := findLabelStyle.Render("Files   ") + renderFindField(s.glob, s.gCur, s.gAllSel, s.focusField == 1, fieldW)
	out = append(out, pickBoxStyle.Render("│")+boxFill(" "+globRow, inner)+pickBoxStyle.Render("│"))
	if s.focusField == 1 && len(s.globSugg) > 0 {
		var sb strings.Builder
		sb.WriteString("        " + hintStyle.Render("↳ "))
		for i, sg := range s.globSugg {
			if i > 0 {
				sb.WriteString(hintStyle.Render(" · "))
			}
			if i == s.globSuggIdx {
				sb.WriteString(wkKeyStyle.Render(sg))
			} else {
				sb.WriteString(hintStyle.Render(sg))
			}
		}
		sb.WriteString(hintStyle.Render("  (Ctrl+N/P · Enter/→)"))
		out = append(out, pickBoxStyle.Render("│")+boxFill(sb.String(), inner)+pickBoxStyle.Render("│"))
	}
	if s.showReplace {
		replRow := findLabelStyle.Render("Replace ") + renderFindField(s.replace, s.rCur, s.rAllSel, s.focusField == 2, fieldW)
		out = append(out, pickBoxStyle.Render("│")+boxFill(" "+replRow, inner)+pickBoxStyle.Render("│"))
	}
	out = append(out, pickBoxStyle.Render("│")+boxFill(renderSearchToggleStrip(s.caseSensitive, s.wholeWord, s.useRegex), inner)+pickBoxStyle.Render("│"))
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

	foot := " Tab field · Ctrl+H replace · Enter open · Esc "
	if s.showReplace {
		foot = " Tab field · Ctrl+R replace all · Enter open · Esc "
	}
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
