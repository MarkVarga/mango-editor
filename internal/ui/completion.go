package ui

import (
	"context"
	"errors"
	"slices"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"vsgo/internal/buffer"
	"vsgo/internal/fuzzy"
	"vsgo/internal/highlight"
	"vsgo/internal/lsp"
)

const defaultCompTimeout = 10 * time.Second

// completion is one completion session: one word in one tab. comp == nil on
// the Model means no session.
type completion struct {
	tab     *tab
	line    int
	anchor  buffer.Pos // where the word starts
	manual  bool       // opened with Ctrl+Space: failures and empty replies are shown
	pending bool       // a request for this session is in flight
	applied bool       // a reply has been applied to this session
	list    lsp.CompletionList
	shown   []int   // indexes into list.Items after ranking
	matched [][]int // matched rune indexes per shown item
	sel     int
	top     int
}

// visible reports whether the list is drawn: a reply was applied and at least
// one item matches the word. Only then does the list take keys.
func (c *completion) visible() bool { return c != nil && c.applied && len(c.shown) > 0 }

// completionMsg is a server's answer to the completion request numbered seq.
type completionMsg struct {
	seq  int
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
	if spec, ok := lsp.ForFile(m.buf.Path); !ok {
		return false
	} else if cl := m.lsp.clients[spec.Name]; cl == nil || cl.Exited() {
		return false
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

// endCompletion closes the session; a reply still in flight for it is dropped.
func (m *Model) endCompletion() {
	m.comp = nil
	m.compSeq++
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
	if m.kindBefore(col-1) != highlight.TokenOther {
		return nil
	}
	return m.requestCompletion(false, trig)
}

// kindBefore is the token kind of the rune left of col on the cursor line,
// from the latest spans (half-open: the rune before the anchor, not at it).
func (m *Model) kindBefore(col int) highlight.TokenKind {
	if m.cur.Line >= len(m.spans) {
		return highlight.TokenOther
	}
	return highlight.KindAt(m.spans[m.cur.Line], col-1)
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
			m.status = why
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
				return nil // one session per word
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
	seq, path, timeout, parent := m.compSeq, m.buf.Path, m.compTimeout, m.lsp.ctx
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		list, err := c.Completion(ctx, path, pos, trig)
		return completionMsg{seq: seq, list: list, err: err}
	}
}

// applyCompletionReply handles a reply: only the newest request of a session
// that is still alive on its word counts; the items are filtered with the word
// as it is now.
func (m *Model) applyCompletionReply(msg completionMsg) {
	c := m.comp
	if msg.seq != m.compSeq || c == nil {
		return
	}
	if !m.completionValid() {
		m.endCompletion()
		return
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
		return
	}
	c.list, c.applied = msg.list, true
	m.refilterCompletion()
	if len(msg.list.Items) == 0 && c.manual && !msg.list.Incomplete {
		m.status = "no suggestions"
		m.endCompletion()
	}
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
