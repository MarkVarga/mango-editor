package ui

import (
	"cmp"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/fuzzy"
)

const (
	quickOpenMaxFiles = 20000
	quickOpenMaxRows  = 12
	quickOpenMaxWidth = 68
)

var quickOpenSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	".next":        true,
	"target":       true,
	"__pycache__":  true,
	".venv":        true,
	".cache":       true,
}

type quickFile struct {
	rel  string // slash-separated path relative to workspace root
	base string // filepath.Base
	full string // absolute path on disk
}

type quickMatch struct {
	fileIdx int
	score   int
	matched []int // rune indices into quickFile.rel
}

type quickOpenFilesMsg struct {
	seq   int
	files []quickFile
}

type quickOpen struct {
	query    []rune
	cur      int
	loading  bool
	files    []quickFile
	shown    []quickMatch
	sel, top int
}

var quickMatchCharStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))

func scanWorkspaceFiles(root string, seq int) tea.Cmd {
	return func() tea.Msg {
		var files []quickFile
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
			rel = filepath.ToSlash(rel)
			files = append(files, quickFile{rel: rel, base: name, full: path})
			if len(files) >= quickOpenMaxFiles {
				return filepath.SkipAll
			}
			return nil
		})
		slices.SortFunc(files, func(a, b quickFile) int {
			return cmp.Compare(strings.ToLower(a.rel), strings.ToLower(b.rel))
		})
		return quickOpenFilesMsg{seq: seq, files: files}
	}
}

func (m *Model) openQuickOpen() tea.Cmd {
	m.hover = nil
	m.pick = nil
	m.actions = nil
	m.rename = nil
	m.find = nil
	m.endCompletion()
	m.endSignature()
	m.snip = nil
	m.awaitingPaste = false
	m.quickSeq++
	m.quick = &quickOpen{loading: true}
	return scanWorkspaceFiles(m.root, m.quickSeq)
}

func (m *Model) applyQuickOpenFiles(msg quickOpenFilesMsg) {
	if msg.seq != m.quickSeq || m.quick == nil {
		return
	}
	m.quick.loading = false
	m.quick.files = msg.files
	m.quick.refilter()
}

// splitQueryLine splits "path/file.go:42" into ("path/file.go", 42, true).
func splitQueryLine(raw string) (query string, line int, hasLine bool) {
	idx := strings.LastIndexByte(raw, ':')
	if idx < 0 {
		return raw, 0, false
	}
	numStr := strings.TrimSpace(raw[idx+1:])
	if numStr == "" {
		return raw[:idx], 0, false
	}
	n, err := strconv.Atoi(numStr)
	if err != nil || n <= 0 {
		return raw, 0, false
	}
	return raw[:idx], n, true
}

func (m *Model) openGoToLine() {
	if m.buf == nil {
		return
	}
	m.hover = nil
	m.pick = nil
	m.actions = nil
	m.rename = nil
	m.find = nil
	m.endCompletion()
	m.endSignature()
	m.snip = nil
	m.awaitingPaste = false
	m.quickSeq++
	m.quick = &quickOpen{query: []rune{':'}, cur: 1}
}

func (q *quickOpen) isGoToLine() bool {
	return strings.HasPrefix(strings.TrimSpace(string(q.query)), ":")
}

func (q *quickOpen) refilter() {
	if q.isGoToLine() {
		q.shown = nil
		q.sel, q.top = 0, 0
		return
	}
	word, _, _ := splitQueryLine(strings.TrimSpace(string(q.query)))
	if word == "" {
		q.shown = make([]quickMatch, len(q.files))
		for i := range q.files {
			q.shown[i] = quickMatch{fileIdx: i}
		}
		q.sel, q.top = 0, 0
		return
	}
	var out []quickMatch
	for i, f := range q.files {
		score, idxs, ok := fuzzy.Match(word, f.rel)
		if !ok {
			continue
		}
		// Prefer matches that also hit the file's basename.
		if bScore, _, bok := fuzzy.Match(word, f.base); bok {
			score += bScore + 20
		}
		out = append(out, quickMatch{fileIdx: i, score: score, matched: idxs})
	}
	slices.SortStableFunc(out, func(a, b quickMatch) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return cmp.Compare(len(q.files[a.fileIdx].rel), len(q.files[b.fileIdx].rel))
	})
	q.shown = out
	q.sel, q.top = 0, 0
}

func (q *quickOpen) insert(s string) {
	rs := cleanRenameText(s)
	if len(rs) == 0 {
		return
	}
	head := append([]rune(nil), q.query[:q.cur]...)
	tail := q.query[q.cur:]
	q.query = append(append(head, rs...), tail...)
	q.cur += len(rs)
	q.refilter()
}

func (m *Model) handleQuickOpenKey(stroke, text string) {
	q := m.quick
	if q == nil {
		return
	}
	switch stroke {
	case "esc":
		m.quick = nil
		return
	case "enter":
		_, lineNum, hasLine := splitQueryLine(strings.TrimSpace(string(q.query)))
		if q.isGoToLine() {
			m.quick = nil
			if hasLine && m.buf != nil {
				m.clearSelection()
				m.cur = m.buf.Clamp(buffer.Pos{Line: lineNum - 1, Col: 0})
				m.scrollToCursor()
				m.focus = focusEditor
			}
			return
		}
		if len(q.shown) > 0 && q.sel >= 0 && q.sel < len(q.shown) {
			f := q.files[q.shown[q.sel].fileIdx]
			m.quick = nil
			if hasLine {
				m.openAt(f.full, func(b *buffer.Buffer) buffer.Pos {
					return buffer.Pos{Line: lineNum - 1, Col: 0}
				}, true)
			} else {
				_ = m.OpenFile(f.full)
			}
		} else {
			m.quick = nil
		}
		return
	case "up", "ctrl+p":
		if q.sel > 0 {
			q.sel--
		}
	case "down", "ctrl+n":
		if q.sel+1 < len(q.shown) {
			q.sel++
		}
	case "pgup":
		q.sel = max(0, q.sel-quickOpenMaxRows)
	case "pgdown":
		q.sel = min(max(0, len(q.shown)-1), q.sel+quickOpenMaxRows)
	case "left":
		if q.cur > 0 {
			q.cur--
		}
	case "right":
		if q.cur < len(q.query) {
			q.cur++
		}
	case "home":
		q.cur = 0
	case "end":
		q.cur = len(q.query)
	case "ctrl+u":
		q.query = nil
		q.cur = 0
		q.refilter()
	case "backspace":
		if q.cur > 0 {
			q.query = append(q.query[:q.cur-1], q.query[q.cur:]...)
			q.cur--
			q.refilter()
		}
	case "delete":
		if q.cur < len(q.query) {
			q.query = append(q.query[:q.cur], q.query[q.cur+1:]...)
			q.refilter()
		}
	default:
		if text != "" {
			q.insert(text)
		}
	}
	if q.sel < q.top {
		q.top = q.sel
	}
	if q.sel >= q.top+quickOpenMaxRows {
		q.top = q.sel - quickOpenMaxRows + 1
	}
}

func renderMatchedPath(path string, matched []int, selected bool) string {
	if len(matched) == 0 || selected {
		return path
	}
	mset := make(map[int]bool, len(matched))
	for _, idx := range matched {
		mset[idx] = true
	}
	var sb strings.Builder
	for i, r := range []rune(path) {
		if mset[i] {
			sb.WriteString(quickMatchCharStyle.Render(string(r)))
		} else {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func (q *quickOpen) lines(editorW, maxBody, activeLines int) []string {
	if editorW < 10 || maxBody < 3 {
		return nil
	}
	inner := min(quickOpenMaxWidth, editorW-2)
	inner = max(1, inner)

	if q.isGoToLine() {
		title := " Go to Line "
		if activeLines > 0 {
			title = fmt.Sprintf(" Go to Line (1–%d) ", activeLines)
		}
		tTrunc := ansi.Truncate(title, inner, "")
		fieldW := max(1, inner-3)
		inputRow := findLabelStyle.Render("> ") + renderFindField(q.query, q.cur, false, true, fieldW)
		foot := " Enter jump · Esc "
		fTrunc := ansi.Truncate(foot, inner, "")
		return []string{
			pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐"),
			pickBoxStyle.Render("│") + boxFill(" "+inputRow, inner) + pickBoxStyle.Render("│"),
			pickBoxStyle.Render("└" + fTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc))) + "┘"),
		}
	}

	if maxBody < 5 {
		return nil
	}
	title := " Quick Open "
	if q.loading {
		title = " Quick Open (scanning…) "
	} else {
		title = fmt.Sprintf(" Quick Open (%d/%d) ", len(q.shown), len(q.files))
	}
	tTrunc := ansi.Truncate(title, inner, "")
	out := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}

	fieldW := max(1, inner-3) // " > "
	inputRow := findLabelStyle.Render("> ") + renderFindField(q.query, q.cur, false, true, fieldW)
	out = append(out, pickBoxStyle.Render("│")+boxFill(" "+inputRow, inner)+pickBoxStyle.Render("│"))
	out = append(out, pickBoxStyle.Render("├"+strings.Repeat("─", inner)+"┤"))

	maxRows := min(quickOpenMaxRows, max(1, maxBody-4))
	if q.loading {
		out = append(out, pickBoxStyle.Render("│")+boxFill("  scanning workspace…", inner)+pickBoxStyle.Render("│"))
	} else if len(q.shown) == 0 {
		out = append(out, pickBoxStyle.Render("│")+boxFill("  no matching files", inner)+pickBoxStyle.Render("│"))
	} else {
		rows := min(len(q.shown), maxRows)
		top := max(0, min(q.top, len(q.shown)-rows))
		for i := 0; i < rows; i++ {
			idx := top + i
			mt := q.shown[idx]
			f := q.files[mt.fileIdx]
			prefix := "  "
			if idx == q.sel {
				prefix = "▶ "
			}
			label := renderMatchedPath(f.rel, mt.matched, idx == q.sel)
			row := ansi.Truncate(prefix+label, inner, "")
			row += strings.Repeat(" ", max(0, inner-ansi.StringWidth(row)))
			if idx == q.sel {
				row = pickSelStyle.Render(row)
			} else {
				row = boxFill(row, inner)
			}
			out = append(out, pickBoxStyle.Render("│")+row+pickBoxStyle.Render("│"))
		}
	}
	foot := " ↑/↓ · Enter open · :line · Esc "
	fTrunc := ansi.Truncate(foot, inner, "")
	out = append(out, pickBoxStyle.Render("└"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"┘"))
	return out
}

// overlayQuickOpen centers the Quick Open palette near the top of the editor column.
func (m Model) overlayQuickOpen(lines []string, w int) []string {
	if m.quick == nil || len(lines) == 0 {
		return lines
	}
	bar := 0
	if len(m.tabs) > 0 {
		bar = 1
	}
	activeLines := 0
	if m.buf != nil {
		activeLines = m.buf.LineCount()
	}
	box := m.quick.lines(w, len(lines)-bar, activeLines)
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
