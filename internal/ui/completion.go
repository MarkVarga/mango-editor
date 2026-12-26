package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/fuzzy"
	"github.com/MarkVarga/mango-editor/internal/highlight"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	defaultCompTimeout  = 10 * time.Second
	compReissueDebounce = 75 * time.Millisecond
)

// compReissueMsg fires after a short typing pause to reissue an incomplete
// completion list without flooding the language server on every keystroke.
type compReissueMsg struct {
	seq int
}

// completion is one completion session: one word in one tab. comp == nil on
// the Model means no session.
type completion struct {
	tab          *tab
	line         int
	anchor       buffer.Pos // where the word starts
	manual       bool       // opened with Ctrl+Space: failures and empty replies are shown
	snippetsOnly bool       // local built-in/user snippets without an active LSP server
	reqCol       int        // cursor column (runes) of the request whose reply was applied
	pending      bool       // a request for this session is in flight
	applied      bool       // a reply has been applied to this session
	list         lsp.CompletionList
	shown        []int   // indexes into list.Items after ranking
	matched      [][]int // matched rune indexes per shown item
	sel          int
	top          int
}

// visible reports whether the list is drawn: a reply was applied and at least
// one item matches the word. Only then does the list take keys.
func (c *completion) visible() bool { return c != nil && c.applied && len(c.shown) > 0 }

// completionMsg is a server's answer to the completion request numbered seq.
type completionMsg struct {
	seq  int
	col  int // the cursor column the request was made at
	list lsp.CompletionList
	err  error
}

func isIdentRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// completionServer returns the client of the active file's server when it can
// be asked for completions; otherwise the status text that says why (manual
// requests show it, auto-open stays silent).
func (m *Model) completionServer() (c *lsp.Client, why string) {
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		return nil, "no language server for this file"
	}
	c = m.lsp.clients[spec.Name]
	if c == nil || c.Exited() || !m.lspSynced {
		return nil, "no completion: " + spec.Name + " is not ready"
	}
	if _, _, ok := c.CompletionProvider(); !ok {
		return nil, "no completion: " + spec.Name + " does not offer it"
	}
	return c, ""
}

// completionValid is the one rule for a session being alive (and for a reply
// to be applied): same tab, editor focus, the cursor on the session's line at
// or after the anchor with only identifier characters between, server alive.
func (m *Model) completionValid() bool {
	c := m.comp
	if c == nil || c.tab != m.tab || m.buf == nil || m.focus != focusEditor || m.cur.Line != c.line {
		return false
	}
	line := m.buf.Line(m.cur.Line)
	if c.anchor.Col > m.cur.Col || m.cur.Col > len(line) {
		return false
	}
	for _, r := range line[c.anchor.Col:m.cur.Col] {
		if !isIdentRune(r) {
			return false
		}
	}
	if !c.snippetsOnly {
		if spec, ok := lsp.ForFile(m.buf.Path); !ok {
			return false
		} else if cl := m.lsp.clients[spec.Name]; cl == nil || cl.Exited() {
			return false
		}
	}
	return true
}

// validateCompletion ends a session whose word was left. Runs after every
// message.
func (m *Model) validateCompletion() {
	if m.comp != nil && !m.completionValid() {
		m.endCompletion()
	}
}

// endCompletion closes the session; a reply still in flight for it is dropped
// and cancelled on the language server.
func (m *Model) endCompletion() {
	m.comp = nil
	m.compSeq++
	if m.lsp != nil {
		m.lsp.cancelReq("completion")
	}
}

// completionAfterKey runs after an editor key: it keeps or ends the session,
// re-filters it, re-asks an incomplete list, or opens a new session after a
// typed character. typed is the single character typed ("" otherwise).
func (m *Model) completionAfterKey(typed string, backspace, hadSel, edited bool) tea.Cmd {
	if m.comp != nil {
		// Only typing and backspace inside the word keep the session alive.
		if edited && (hadSel || (typed == "" && !backspace)) {
			m.endCompletion()
		} else {
			m.validateCompletion()
		}
	}
	if c := m.comp; c != nil {
		m.refilterCompletion()
		if edited && c.applied && c.list.Incomplete {
			return m.requestCompletion(false, lsp.CompletionTrigger{Kind: lsp.TriggerIncompleteReissue})
		}
		return nil
	}
	if typed == "" || !edited {
		return nil
	}
	return m.maybeTriggerCompletion(typed)
}

// maybeTriggerCompletion opens a session after typed was inserted at the
// cursor: a server trigger character, or an identifier character that starts a
// word (not mid-word, not digits only), outside comments and strings.
func (m *Model) maybeTriggerCompletion(typed string) tea.Cmd {
	rs := []rune(typed)
	if m.buf == nil || m.focus != focusEditor || m.pick != nil || m.chordArmed ||
		(m.hover != nil && m.hover.focused) || len(rs) != 1 {
		return nil
	}
	line, col := m.buf.Line(m.cur.Line), m.cur.Col
	if col < 1 || line[col-1] != rs[0] {
		return nil
	}
	c, _ := m.completionServer()
	if c == nil {
		return nil
	}
	triggers, _, _ := c.CompletionProvider()
	trig := lsp.CompletionTrigger{Kind: lsp.TriggerInvoked}
	switch {
	case slices.Contains(triggers, typed):
		trig = lsp.CompletionTrigger{Kind: lsp.TriggerCharacter, Char: typed}
	case isIdentRune(rs[0]):
		if unicode.IsDigit(rs[0]) || (col >= 2 && isIdentRune(line[col-2])) || (col < len(line) && isIdentRune(line[col])) {
			return nil
		}
	default:
		return nil
	}
	if m.inCommentOrString(line, col-1, trig.Kind == lsp.TriggerCharacter) {
		return nil
	}
	return m.requestCompletion(false, trig)
}

// inCommentOrString reports whether the rune left of col (the typed character
// sits at col) is in a comment or string, by the latest spans or, when those
// are stale (the highlight runs after a pause), by lexing the line up to the
// typed character now. afterTrigger: the typed character is a trigger
// character, so a closing quote left of it ends a string that is over.
func (m *Model) inCommentOrString(line []rune, col int, afterTrigger bool) bool {
	if col < 1 {
		return false
	}
	blocked := func(spans []highlight.Span) bool {
		if highlight.KindAt(spans, col-1) == highlight.TokenOther {
			return false
		}
		return !(afterTrigger && closesString(spans, line, col-1))
	}
	if spans := m.tab.lineSpans(m.cur.Line); spans != nil && blocked(spans) {
		return true
	}
	if m.spansVersion == m.buf.Version {
		return false
	}
	return blocked(highlight.LineSpans(m.buf.Path, string(line[:col])))
}

// closesString reports whether the rune at col is the quote that ends a
// terminated string: the last rune of a string span of two or more runes that
// starts with the same quote (a lone opening quote is a span of one).
func closesString(spans []highlight.Span, line []rune, col int) bool {
	if col >= len(line) || (line[col] != '"' && line[col] != '\'' && line[col] != '`') {
		return false
	}
	for _, s := range spans {
		if s.Start <= col && col < s.End {
			return s.Kind == highlight.TokenString && s.End == col+1 && s.End-s.Start >= 2 && line[s.Start] == line[col]
		}
	}
	return false
}

// requestCompletion asks the active file's server for completions at the
// cursor. A manual request reports why it cannot. The request runs in the
// returned command, which is queued after syncLSP's didChange.
func (m *Model) requestCompletion(manual bool, trig lsp.CompletionTrigger) tea.Cmd {
	if m.buf == nil {
		return nil
	}
	c, why := m.completionServer()
	if c == nil {
		if manual {
			if snips := m.snippetCompletionItems(m.buf.Path); len(snips) > 0 {
				line := m.buf.Line(m.cur.Line)
				anchor := m.cur.Col
				for anchor > 0 && isIdentRune(line[anchor-1]) {
					anchor--
				}
				word := string(line[anchor:m.cur.Col])
				merged := mergeSnippetCompletions(nil, snips, word, false)
				if len(merged) > 0 {
					m.comp = &completion{
						tab:          m.tab,
						line:         m.cur.Line,
						anchor:       buffer.Pos{Line: m.cur.Line, Col: anchor},
						manual:       true,
						snippetsOnly: true,
						applied:      true,
						reqCol:       m.cur.Col,
						list:         lsp.CompletionList{Items: merged},
					}
					m.refilterCompletion()
					if m.comp.visible() {
						return nil
					}
					m.endCompletion()
				}
			}
			if why == "no language server for this file" {
				m.noLSPForFile()
			} else {
				m.status = why
			}
		}
		return nil
	}
	if trig.Kind == lsp.TriggerIncompleteReissue {
		if m.comp == nil {
			return nil
		}
	} else {
		if m.comp != nil {
			if m.completionValid() {
				// One session per word. Ctrl+Space on a session that draws no
				// list (an auto-open still waiting, or answered with nothing)
				// makes it manual so failures and "no suggestions" show; an
				// answered one is asked again.
				if !manual || m.comp.visible() {
					return nil
				}
				m.comp.manual = true
				if m.comp.pending {
					return nil
				}
			}
			m.endCompletion()
		}
		line := m.buf.Line(m.cur.Line)
		anchor := m.cur.Col
		for anchor > 0 && isIdentRune(line[anchor-1]) {
			anchor--
		}
		m.comp = &completion{tab: m.tab, line: m.cur.Line, anchor: buffer.Pos{Line: m.cur.Line, Col: anchor}, manual: manual}
	}
	m.comp.pending = true
	m.compSeq++
	seq := m.compSeq
	if trig.Kind == lsp.TriggerIncompleteReissue {
		m.lsp.cancelReq("completion")
		return tea.Tick(compReissueDebounce, func(time.Time) tea.Msg {
			return compReissueMsg{seq: seq}
		})
	}
	return m.dispatchCompletion(c, seq, trig)
}

func (m *Model) dispatchCompletion(c *lsp.Client, seq int, trig lsp.CompletionTrigger) tea.Cmd {
	col, path := m.cur.Col, m.buf.Path
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	ctx, cancel := m.lsp.startReq("completion", m.compTimeout)
	return func() tea.Msg {
		defer cancel()
		list, err := c.Completion(ctx, path, pos, trig)
		return completionMsg{seq: seq, col: col, list: list, err: err}
	}
}

func (m *Model) runCompReissue(msg compReissueMsg) tea.Cmd {
	if m.comp == nil || msg.seq != m.compSeq || !m.completionValid() {
		return nil
	}
	c, _ := m.completionServer()
	if c == nil {
		m.comp.pending = false
		return nil
	}
	return m.dispatchCompletion(c, msg.seq, lsp.CompletionTrigger{Kind: lsp.TriggerIncompleteReissue})
}

// applyCompletionReply handles a reply: only the newest request of a session
// that is still alive on its word counts; the items are filtered with the word
// as it is now.
func (m *Model) applyCompletionReply(msg completionMsg) tea.Cmd {
	c := m.comp
	if msg.seq != m.compSeq || c == nil {
		return nil
	}
	if !m.completionValid() {
		m.endCompletion()
		return nil
	}
	c.pending = false
	if msg.err != nil {
		if c.manual {
			if errors.Is(msg.err, context.DeadlineExceeded) {
				m.status = "completion failed: timed out"
			} else {
				m.status = "completion failed: " + msg.err.Error()
			}
		}
		m.endCompletion()
		return nil
	}
	if m.buf != nil && c.line < m.buf.LineCount() {
		line := m.buf.Line(c.line)
		cur := min(m.cur.Col, len(line))
		word := ""
		if c.anchor.Col <= cur {
			word = string(line[c.anchor.Col:cur])
		}
		msg.list.Items = mergeSnippetCompletions(msg.list.Items, m.snippetCompletionItems(m.buf.Path), word, false)
	}
	c.list, c.applied, c.reqCol = msg.list, true, msg.col
	m.refilterCompletion()
	if len(msg.list.Items) == 0 && c.manual && !msg.list.Incomplete {
		m.status = "no suggestions"
		m.endCompletion()
		return nil
	}
	// If the server returned an incomplete list for an earlier cursor column
	// while the user kept typing, schedule a debounced reissue for the current
	// word so completion doesn't stall with stale items.
	if msg.list.Incomplete && m.cur.Col != msg.col && !c.snippetsOnly {
		return m.requestCompletion(false, lsp.CompletionTrigger{Kind: lsp.TriggerIncompleteReissue})
	}
	return nil
}

// refilterCompletion ranks the items against the current word. Each item is
// matched against the text from its own edit start (else the anchor) to the
// cursor. The selection returns to the first row when the shown set changes.
func (m *Model) refilterCompletion() {
	c := m.comp
	if c == nil || !c.applied || m.buf == nil {
		return
	}
	line := m.buf.Line(c.line)
	cur := min(m.cur.Col, len(line))
	cands := make([]fuzzy.Candidate, len(c.list.Items))
	for i, it := range c.list.Items {
		start := c.anchor.Col
		if e := it.Edit; e != nil && e.Range.Start.Line == c.line {
			if s := lsp.UTF16ToRuneCol(line, e.Range.Start.Character); s <= cur {
				start = s
			}
		}
		target := it.FilterText
		if target == "" {
			target = it.Label
		}
		cands[i] = fuzzy.Candidate{
			Word: string(line[min(start, cur):cur]), Target: target,
			SortText: it.SortText, Label: it.Label, Preselect: it.Preselect,
		}
	}
	order, matched := fuzzy.Rank(cands)
	if !slices.Equal(order, c.shown) {
		c.sel, c.top = 0, 0
	}
	c.shown, c.matched = order, matched
}

const (
	compMaxRows  = 10 // list rows in the box
	compMaxWidth = 60 // content cells in the box
	compTagWidth = 4  // the widest kind tag
)

// kindTag is the short ASCII tag of an LSP CompletionItemKind, padded to one
// width.
func kindTag(kind int) string {
	tag := "txt"
	switch kind {
	case 3:
		tag = "fn"
	case 2, 4:
		tag = "meth"
	case 6:
		tag = "var"
	case 5, 10:
		tag = "fld"
	case 7, 22, 13, 25:
		tag = "type"
	case 8:
		tag = "ifc"
	case 20, 21:
		tag = "con"
	case 9:
		tag = "mod"
	case 14:
		tag = "kw"
	case 15:
		tag = "snip"
	}
	return fmt.Sprintf("%-*s", compTagWidth, tag)
}

// cleanText neutralizes server text before it is measured or drawn: escape
// sequences are removed, tabs and line breaks become a space, other control
// characters are dropped.
func cleanText(s string) string {
	s = strings.ToValidUTF8(ansi.Strip(s), "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case unicode.IsControl(r) || r == 0xFEFF:
			return -1
		}
		return r
	}, s)
}

// window is the first visible row for a box of rows rows: c.top, moved only as
// far as needed to keep the selection inside.
func (c *completion) window(rows int) int {
	top := max(0, min(c.top, len(c.shown)-rows))
	if c.sel < top {
		top = c.sel
	}
	if c.sel >= top+rows {
		top = c.sel - rows + 1
	}
	return max(0, top)
}

// boxRows is how many list rows the box shows when room rows (borders
// included) are free on the roomier side of the cursor row.
func (c *completion) boxRows(room int) int { return max(1, min(compMaxRows, len(c.shown), room-2)) }

var (
	compDim    = pickBoxStyle.Foreground(lipgloss.Color("245"))
	compBold   = pickBoxStyle.Bold(true)
	compSelDim = pickSelStyle.Foreground(lipgloss.Color("251"))
	compSelBld = pickSelStyle.Bold(true)
)

// fitRunes cuts rs to w cells, leaving room for an ellipsis when it had to cut.
func fitRunes(rs []rune, w int) (kept []rune, ellipsis bool) {
	total := 0
	for _, r := range rs {
		total += ansi.StringWidth(string(r))
	}
	if total <= w {
		return rs, false
	}
	used := 0
	for _, r := range rs {
		rw := ansi.StringWidth(string(r))
		if used+rw > w-1 {
			break
		}
		kept, used = append(kept, r), used+rw
	}
	return kept, true
}

// compRow renders one list row exactly inner cells wide.
func compRow(tag string, label []rune, bold map[int]bool, detail string, sel bool, inner int) string {
	base, dim, bld := pickBoxStyle, compDim, compBold
	if sel {
		base, dim, bld = pickSelStyle, compSelDim, compSelBld
	}
	var sb strings.Builder
	used := 0
	put := func(s string, st lipgloss.Style) {
		if rest := inner - used; rest > 0 && s != "" {
			s = ansi.Truncate(s, rest, "")
			sb.WriteString(st.Render(s))
			used += ansi.StringWidth(s)
		}
	}
	put(tag+" ", dim)
	if avail := inner - used; avail > 0 {
		kept, cut := fitRunes(label, avail)
		for i := 0; i < len(kept); {
			j := i
			for j < len(kept) && bold[j] == bold[i] {
				j++
			}
			st := base
			if bold[i] {
				st = bld
			}
			put(string(kept[i:j]), st)
			i = j
		}
		if cut {
			put("…", base)
		}
	}
	if rest := inner - used - 2; detail != "" && rest > 0 {
		put("  ", base)
		put(ansi.Truncate(detail, rest, "…"), dim)
	}
	if used < inner {
		sb.WriteString(base.Render(strings.Repeat(" ", inner-used)))
	}
	return sb.String()
}

// lines renders the box for an editor editorW cells wide: up to compMaxRows
// rows scrolled to show the selection, the selected row's detail, and the
// "<selected> of <total>" footer in the bottom border. Nil when nothing is
// shown.
func (c *completion) lines(items []lsp.CompletionItem, editorW, room int) []string {
	n := len(c.shown)
	if n == 0 {
		return nil
	}
	rows := c.boxRows(room)
	top := c.window(rows)
	footer := fmt.Sprintf(" %d of %d ", min(c.sel, n-1)+1, n)
	type rowData struct {
		tag, detail string
		label       []rune
		bold        map[int]bool
		sel         bool
	}
	var data []rowData
	inner := ansi.StringWidth(footer)
	for i := top; i < top+rows; i++ {
		if c.shown[i] >= len(items) {
			continue
		}
		it := items[c.shown[i]]
		label := cleanText(it.Label)
		d := rowData{tag: kindTag(it.Kind), label: []rune(label), sel: i == c.sel}
		w := compTagWidth + 1 + ansi.StringWidth(label)
		if d.sel {
			d.detail = cleanText(it.Detail)
			if d.detail != "" {
				w += 2 + ansi.StringWidth(d.detail)
			}
		}
		// Matched indexes belong to the filter target; they only line up with
		// the label when that is the label and cleaning kept every rune.
		if (it.FilterText == "" || it.FilterText == it.Label) && utf8.RuneCountInString(it.Label) == len(d.label) && i < len(c.matched) {
			d.bold = map[int]bool{}
			for _, x := range c.matched[i] {
				d.bold[x] = true
			}
		}
		inner = max(inner, w)
		data = append(data, d)
	}
	inner = max(1, min(inner, compMaxWidth, editorW-2))
	border := func(s string) string { return pickBoxStyle.Render(s) }
	out := []string{border("┌" + strings.Repeat("─", inner) + "┐")}
	for _, d := range data {
		out = append(out, border("│")+compRow(d.tag, d.label, d.bold, d.detail, d.sel, inner)+border("│"))
	}
	foot := ansi.Truncate(footer, inner, "")
	return append(out, border("└"+foot+strings.Repeat("─", inner-ansi.StringWidth(foot))+"┘"))
}

// overlayCompletion draws the box over the editor column lines (each exactly w
// cells): its left edge at the anchor's screen column in the active pane.
func (m Model) overlayCompletion(lines []string, w int) []string {
	c := m.comp
	if !c.visible() || c.tab != m.tab || m.buf == nil {
		return lines
	}
	paneX, paneY, paneW, paneH := m.activePaneRect(w, len(lines))
	row := m.cur.Line - m.top
	col := m.gutterWidth() + visualCol(m.buf.Line(c.line), c.anchor.Col) - m.lft
	box := c.lines(c.list.Items, paneW, m.hoverRoom())
	return overlayBoxInPane(lines, box, w, paneX, paneY, paneW, paneH, row, col, false)
}

// completionKey handles a key while the list is drawn. handled is false when
// the key must still run normally (the session may be over by then).
func (m *Model) completionKey(stroke, text string) (handled bool, cmd tea.Cmd) {
	c := m.comp
	if !c.visible() {
		return false, nil
	}
	n, rows := len(c.shown), c.boxRows(m.hoverRoom())
	switch stroke {
	case "up", "ctrl+p":
		c.sel = (c.sel + n - 1) % n
	case "down", "ctrl+n":
		c.sel = (c.sel + 1) % n
	case "pgup":
		c.sel = max(0, c.sel-rows)
	case "pgdown":
		c.sel = min(n-1, c.sel+rows)
	case "tab", "enter":
		return true, m.acceptCompletion()
	case "esc":
		m.endCompletion()
		return true, nil
	case "backspace", "ctrl+space", "ctrl+@", "alt+space":
		return false, nil
	default:
		// Typed characters are completionAfterKey's: identifier characters keep
		// the session, others end it. Every other key closes the list first.
		if text == "" {
			m.endCompletion()
		}
		return false, nil
	}
	c.top = c.window(rows)
	return true, nil
}
