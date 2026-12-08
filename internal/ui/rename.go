package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
	defaultRenameTimeout = 10 * time.Second
	renamePreparing      = "preparing rename…"
	renameWaiting        = "renaming…"
)

// prepareRenameMsg is a server's answer to textDocument/prepareRename.
type prepareRenameMsg struct {
	seq int
	res *lsp.PrepareRenameResult
	err error
}

// renameMsg is a server's answer to textDocument/rename.
type renameMsg struct {
	seq     int
	newName string
	edit    lsp.WorkspaceEdit
	err     error
}

// renameBox is the modal input popup shown when renaming a symbol (F2).
type renameBox struct {
	orig   string
	text   []rune
	cur    int
	allSel bool
}

var (
	renameSelStyle = lipgloss.NewStyle().Background(lipgloss.Color("62")).Foreground(lipgloss.Color("255"))
	renameCurStyle = lipgloss.NewStyle().Reverse(true)
)

func newRenameBox(initial string) *renameBox {
	rs := cleanRenameText(initial)
	return &renameBox{
		orig:   string(rs),
		text:   rs,
		cur:    len(rs),
		allSel: len(rs) > 0,
	}
}

// cleanRenameText strips control characters (including newlines and tabs) from
// symbol names coming from the server or clipboard.
func cleanRenameText(s string) []rune {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if !unicode.IsControl(r) && !isInvisible(r) {
			out = append(out, r)
		}
	}
	return out
}

func (r *renameBox) insert(s string) {
	rs := cleanRenameText(s)
	if len(rs) == 0 {
		return
	}
	if r.allSel {
		r.text = rs
		r.cur = len(rs)
		r.allSel = false
		return
	}
	head := append([]rune(nil), r.text[:r.cur]...)
	tail := r.text[r.cur:]
	r.text = append(append(head, rs...), tail...)
	r.cur += len(rs)
}

// key handles a keystroke while the rename box is open.
func (r *renameBox) key(stroke, text string) (submit, cancel bool) {
	switch stroke {
	case "esc":
		return false, true
	case "enter":
		return true, false
	case "left":
		if r.allSel {
			r.cur = 0
			r.allSel = false
		} else if r.cur > 0 {
			r.cur--
		}
	case "right":
		if r.allSel {
			r.cur = len(r.text)
			r.allSel = false
		} else if r.cur < len(r.text) {
			r.cur++
		}
	case "home":
		r.cur = 0
		r.allSel = false
	case "end":
		r.cur = len(r.text)
		r.allSel = false
	case "ctrl+a":
		r.allSel = len(r.text) > 0
		r.cur = len(r.text)
	case "ctrl+u":
		r.text = nil
		r.cur = 0
		r.allSel = false
	case "backspace":
		if r.allSel {
			r.text = nil
			r.cur = 0
			r.allSel = false
		} else if r.cur > 0 {
			r.text = append(r.text[:r.cur-1], r.text[r.cur:]...)
			r.cur--
		}
	case "delete":
		if r.allSel {
			r.text = nil
			r.cur = 0
			r.allSel = false
		} else if r.cur < len(r.text) {
			r.text = append(r.text[:r.cur], r.text[r.cur+1:]...)
		}
	default:
		if text != "" {
			r.insert(text)
		}
	}
	return false, false
}

// lines renders the 3-row rename input box for an editor editorW cells wide.
func (r *renameBox) lines(editorW int) []string {
	if editorW < 6 {
		return nil
	}
	inner := max(16, min(40, editorW-2))
	inner = min(inner, editorW-2)

	title := " Rename "
	topFill := max(0, inner-ansi.StringWidth(title))
	top := pickBoxStyle.Render("┌" + ansi.Truncate(title, inner, "") + strings.Repeat("─", topFill) + "┐")

	foot := " Enter · Esc "
	footTrunc := ansi.Truncate(foot, inner, "")
	botFill := max(0, inner-ansi.StringWidth(footTrunc))
	bot := pickBoxStyle.Render("└" + footTrunc + strings.Repeat("─", botFill) + "┘")

	fieldW := max(1, inner-2) // 1 space padding left & right
	var field string
	if r.allSel && len(r.text) > 0 {
		s := ansi.Truncate(string(r.text), fieldW, "")
		field = renameSelStyle.Render(s)
	} else {
		// Window r.text so r.cur is always visible inside fieldW.
		start := 0
		for start < r.cur && ansi.StringWidth(string(r.text[start:r.cur])) >= fieldW {
			start++
		}
		var sb strings.Builder
		used := 0
		for i := start; i < len(r.text); i++ {
			ch := string(r.text[i])
			cw := ansi.StringWidth(ch)
			if used+cw > fieldW {
				break
			}
			if i == r.cur {
				sb.WriteString(renameCurStyle.Render(ch))
			} else {
				sb.WriteString(ch)
			}
			used += cw
		}
		if r.cur == len(r.text) && used < fieldW {
			sb.WriteString(renameCurStyle.Render(" "))
		}
		field = sb.String()
	}
	mid := pickBoxStyle.Render("│") + boxFill(" "+field, inner) + pickBoxStyle.Render("│")
	return []string{top, mid, bot}
}

// overlayRename draws the open rename input box over the editor column lines.
func (m Model) overlayRename(lines []string, w int) []string {
	if m.rename == nil || m.buf == nil {
		return lines
	}
	bar := 0
	if len(m.tabs) > 0 {
		bar = 1
	}
	row := bar + m.cur.Line - m.top
	col := m.gutterWidth() + visualCol(m.buf.Line(m.cur.Line), m.cur.Col) - m.lft
	box := m.rename.lines(w)
	return overlayBox(lines, box, w, bar, row, col)
}

// wordAtCursor returns the identifier surrounding the cursor, or "".
func wordAtCursor(b *buffer.Buffer, cur buffer.Pos) string {
	line := b.Line(cur.Line)
	if len(line) == 0 {
		return ""
	}
	c := cur.Col
	if c == len(line) || !isIdentRune(line[c]) {
		if c > 0 && isIdentRune(line[c-1]) {
			c--
		} else {
			return ""
		}
	}
	start, end := c, c+1
	for start > 0 && isIdentRune(line[start-1]) {
		start--
	}
	for end < len(line) && isIdentRune(line[end]) {
		end++
	}
	return string(line[start:end])
}

// textInRange extracts single-line text for r from b, or "" if out of bounds.
func textInRange(b *buffer.Buffer, r lsp.Range) string {
	s := bufPos(b, r.Start)
	e := bufPos(b, r.End)
	s, e = buffer.Ordered(s, e)
	if s.Line != e.Line {
		return ""
	}
	line := b.Line(s.Line)
	if s.Col >= len(line) || e.Col > len(line) || s.Col >= e.Col {
		return ""
	}
	return string(line[s.Col:e.Col])
}

// startRename begins a rename (F2) on the symbol at the cursor.
func (m *Model) startRename() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		m.status = "no language server for this file"
		return nil
	}
	c := m.lsp.clients[spec.Name]
	if c == nil || c.Exited() || !m.lspSynced {
		m.status = "no rename: " + spec.Name + " is not ready"
		return nil
	}
	supported, hasPrepare := c.RenameProvider()
	if !supported {
		m.status = "no rename: " + spec.Name + " does not offer it"
		return nil
	}
	m.renameSeq++
	m.defSeq++
	m.refSeq++
	m.hoverSeq++
	m.hover = nil
	m.endCompletion()
	m.awaitingPaste = false
	m.renameWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}

	if !hasPrepare {
		word := wordAtCursor(m.buf, m.cur)
		if word == "" {
			m.status = "cannot rename this symbol"
			return nil
		}
		m.status = ""
		m.rename = newRenameBox(word)
		return nil
	}

	m.status = renamePreparing
	seq, path, timeout, parent := m.renameSeq, m.buf.Path, m.renameTimeout, m.lsp.ctx
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		res, err := c.PrepareRename(ctx, path, pos)
		return prepareRenameMsg{seq: seq, res: res, err: err}
	}
}

// applyPrepareRename handles the server's reply to textDocument/prepareRename.
func (m *Model) applyPrepareRename(msg prepareRenameMsg) {
	if msg.seq != m.renameSeq || m.pick != nil || m.rename != nil {
		return
	}
	m.renameSeq++
	if m.editorMovedFrom(m.renameWant) {
		if m.status == renamePreparing {
			m.status = ""
		}
		return
	}
	switch {
	case errors.Is(msg.err, context.DeadlineExceeded):
		m.status = "rename failed: timed out"
	case msg.err != nil:
		m.status = "cannot rename: " + msg.err.Error()
	case msg.res == nil:
		m.status = "cannot rename this symbol"
	default:
		initial := msg.res.Placeholder
		if initial == "" && msg.res.HasRange {
			initial = textInRange(m.buf, msg.res.Range)
		}
		if initial == "" {
			initial = wordAtCursor(m.buf, m.cur)
		}
		m.status = ""
		m.endCompletion()
		m.hover = nil
		m.rename = newRenameBox(initial)
	}
}

// submitRename sends textDocument/rename with the text currently in m.rename.
func (m *Model) submitRename() tea.Cmd {
	if m.rename == nil || m.buf == nil {
		return nil
	}
	newName := string(m.rename.text)
	orig := m.rename.orig
	m.rename = nil
	if newName == "" || newName == orig {
		m.status = ""
		return nil
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		m.status = "no language server for this file"
		return nil
	}
	c := m.lsp.clients[spec.Name]
	if c == nil || c.Exited() || !m.lspSynced {
		m.status = "no rename: " + spec.Name + " is not ready"
		return nil
	}
	m.renameSeq++
	m.renameWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
	m.status = renameWaiting
	seq, path, timeout, parent := m.renameSeq, m.buf.Path, m.renameTimeout, m.lsp.ctx
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		edit, err := c.Rename(ctx, path, pos, newName)
		return renameMsg{seq: seq, newName: newName, edit: edit, err: err}
	}
}

type fileRenamePlan struct {
	path  string
	key   string
	tab   *tab
	buf   *buffer.Buffer // non-nil when loaded from disk (not yet in a tab)
	edits []lsp.TextEdit
}

// applyRename applies the WorkspaceEdit returned by textDocument/rename.
func (m *Model) applyRename(msg renameMsg) tea.Cmd {
	if msg.seq != m.renameSeq {
		return nil
	}
	m.renameSeq++
	if m.editorMovedFrom(m.renameWant) {
		if m.status == renameWaiting {
			m.status = ""
		}
		return nil
	}
	switch {
	case errors.Is(msg.err, context.DeadlineExceeded):
		m.status = "rename failed: timed out"
		return nil
	case msg.err != nil:
		m.status = "rename failed: " + msg.err.Error()
		return nil
	case len(msg.edit.Changes) == 0:
		m.status = "no changes from rename"
		return nil
	}

	totalEdits, totalFiles, cmd, err := m.applyWorkspaceEdit(msg.edit)
	if err != nil {
		m.status = "rename failed: " + err.Error()
		return nil
	}
	if totalEdits == 0 {
		m.status = "no changes from rename"
		return nil
	}
	editWord := "edits"
	if totalEdits == 1 {
		editWord = "edit"
	}
	fileWord := "files"
	if totalFiles == 1 {
		fileWord = "file"
	}
	m.status = fmt.Sprintf("renamed to %s (%d %s in %d %s)", msg.newName, totalEdits, editWord, totalFiles, fileWord)
	return cmd
}

// applyWorkspaceEdit validates and atomically applies a multi-file WorkspaceEdit
// across open tabs and closed files (opening touched closed files as dirty
// background tabs so nothing is overwritten silently and Ctrl+Z works).
func (m *Model) applyWorkspaceEdit(edit lsp.WorkspaceEdit) (totalEdits, totalFiles int, cmd tea.Cmd, err error) {
	if len(edit.Changes) == 0 {
		return 0, 0, nil, nil
	}
	keys := newPathKeys()
	tabByKey := make(map[string]*tab, len(m.tabs))
	for _, t := range m.tabs {
		tabByKey[keys.of(t.buf.Path)] = t
	}
	activeKey := ""
	if m.buf != nil {
		activeKey = keys.of(m.buf.Path)
	}

	byKey := map[string]*fileRenamePlan{}
	for uri, edits := range edit.Changes {
		if len(edits) == 0 {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(uri), "file:") {
			scheme, _, _ := strings.Cut(uri, ":")
			return 0, 0, nil, fmt.Errorf("target is in %s: (not a file)", scheme)
		}
		path := lsp.URIToPath(uri)
		k := keys.of(path)
		p := byKey[k]
		if p == nil {
			p = &fileRenamePlan{path: path, key: k, tab: tabByKey[k]}
			byKey[k] = p
		}
		p.edits = append(p.edits, edits...)
	}
	if len(byKey) == 0 {
		return 0, 0, nil, nil
	}

	plans := make([]*fileRenamePlan, 0, len(byKey))
	for _, p := range byKey {
		plans = append(plans, p)
	}
	slices.SortFunc(plans, func(a, b *fileRenamePlan) int {
		if (a.key == activeKey) != (b.key == activeKey) {
			if a.key == activeKey {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.key, b.key)
	})

	// Validate and load all closed files before mutating any buffer so a load
	// error cannot leave a half-applied workspace edit.
	for _, p := range plans {
		if p.tab != nil {
			continue
		}
		b, loadErr := buffer.Load(p.path)
		if loadErr != nil {
			return 0, 0, nil, loadErr
		}
		p.buf = b
	}

	var cmds []tea.Cmd
	for _, p := range plans {
		totalEdits += len(p.edits)
		t := p.tab
		if t == nil {
			t = &tab{buf: p.buf, bufKey: lsp.Canonical(p.path)}
			m.tabs = append(m.tabs, t)
		}
		applyEdits(t.buf, p.edits)
		t.cur = t.buf.Clamp(t.cur)
		t.selecting = false
		t.rehighlight()
		if t != m.tab {
			if c := m.syncTab(t); c != nil {
				cmds = append(cmds, c)
			}
		}
	}
	m.scrollToCursor()
	if len(cmds) > 0 {
		cmd = tea.Batch(cmds...)
	}
	return totalEdits, len(plans), cmd, nil
}
