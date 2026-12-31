package ui

import (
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
	"github.com/mattn/go-runewidth"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	defaultSigTimeout = 10 * time.Second
	sigDebounce       = 80 * time.Millisecond
	sigWaiting        = "parameter hints…"
	sigMaxWidth       = 72
	sigMaxDocLines    = 3
)

type sigCacheEntry struct {
	version int
	pos     buffer.Pos
	help    lsp.SignatureHelp
	active  int
	valid   bool
}

// sigDebounceMsg fires after a brief pause in typing/cursor movement inside an
// active call so rapid edits don't flood the language server.
type sigDebounceMsg struct {
	seq  int
	tab  *tab
	trig lsp.SignatureHelpContext
}

// signatureBox holds the currently displayed signature help popup.
type signatureBox struct {
	tab    *tab
	line   int
	help   lsp.SignatureHelp
	active int // index into help.Signatures
}

// signatureMsg is a server's answer to textDocument/signatureHelp.
type signatureMsg struct {
	seq    int
	tab    *tab
	line   int
	manual bool
	help   lsp.SignatureHelp
	err    error
}

var sigActiveParamStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).Underline(true)
var sigDocStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))

func (m *Model) sigServer() (c *lsp.Client, why string) {
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		return nil, "no language server for this file"
	}
	c = m.lsp.clients[spec.Name]
	if c == nil || c.Exited() || !m.lspSynced {
		return nil, "no signature help: " + spec.Name + " is not ready"
	}
	if _, _, ok := c.SignatureHelpProvider(); !ok {
		return nil, "no signature help: " + spec.Name + " does not offer it"
	}
	return c, ""
}

func (m *Model) endSignature() {
	m.sig = nil
	m.sigSeq++
	if m.status == sigWaiting {
		m.status = ""
	}
	if m.lsp != nil {
		m.lsp.cancelReq("signature")
	}
}

// insideOpenCall reports whether cur sits inside an unclosed '(' call
// expression within the preceding 100 lines, ignoring parentheses inside
// string literals and line comments.
func insideOpenCall(b *buffer.Buffer, cur buffer.Pos) bool {
	if b == nil || cur.Line < 0 || cur.Line >= b.LineCount() {
		return false
	}
	minLine := max(0, cur.Line-100)
	depth := 0
	for ln := cur.Line; ln >= minLine; ln-- {
		line := b.Line(ln)
		endCol := len(line)
		if ln == cur.Line {
			endCol = min(cur.Col, len(line))
		}
		// Forward-scan this line up to endCol to skip strings and // comments,
		// recording paren tokens in order, then apply them right-to-left.
		var parens []rune
		var quote rune
		for i := 0; i < endCol; i++ {
			r := line[i]
			if quote != 0 {
				if r == '\\' && quote != '`' && i+1 < endCol {
					i++
					continue
				}
				if r == quote {
					quote = 0
				}
				continue
			}
			if r == '/' && i+1 < endCol && line[i+1] == '/' {
				break
			}
			if r == '"' || r == '\'' || r == '`' {
				quote = r
				continue
			}
			if r == '(' || r == ')' {
				parens = append(parens, r)
			}
		}
		for i := len(parens) - 1; i >= 0; i-- {
			if parens[i] == ')' {
				depth++
			} else {
				if depth == 0 {
					return true
				}
				depth--
			}
		}
	}
	return false
}

// validateSignature closes signature help if the user switched tabs, left the
// editor, moved off the call's line outside an open call, or the server exited.
func (m *Model) validateSignature() {
	s := m.sig
	if s == nil {
		return
	}
	if s.tab != m.tab || m.buf == nil || m.focus != focusEditor {
		m.endSignature()
		return
	}
	if m.cur.Line != s.line && !insideOpenCall(m.buf, m.cur) {
		m.endSignature()
		return
	}
	if spec, ok := lsp.ForFile(m.buf.Path); !ok {
		m.endSignature()
	} else if cl := m.lsp.clients[spec.Name]; cl == nil || cl.Exited() {
		m.endSignature()
	}
}

// cancelCompetingLSPForSignature preempts lower-priority background LSP
// requests (inlay hints, pull diagnostics, stale hover/completion) so
// single-threaded LSP servers (e.g. pyright, tsserver) answer manual Ctrl+P
// immediately instead of queueing it behind background work.
func (m *Model) cancelCompetingLSPForSignature() {
	if m.lsp == nil || m.tab == nil || m.buf == nil {
		return
	}
	if m.comp == nil {
		m.lsp.cancelReq("completion")
	}
	if m.hover == nil {
		m.lsp.cancelReq("hover")
	}
	if m.tab.inlayPending {
		m.lsp.cancelReq("inlay:" + m.tab.bufKey)
		m.tab.inlayPending = false
		m.tab.inlayVersion = -1
	}
	if spec, ok := lsp.ForFile(m.buf.Path); ok {
		m.lsp.cancelReq("pulldiag:" + spec.Name + ":" + m.tab.bufKey)
	}
}

// requestSignatureHelp asks the active file's server for signature help at the
// cursor. Manual requests check the per-position cache first, preempt
// lower-priority background LSP work, and fire immediately with status
// feedback; routine content edits and cursor moves are debounced so rapid
// typing does not queue up stale requests.
func (m *Model) requestSignatureHelp(manual bool, trig lsp.SignatureHelpContext) tea.Cmd {
	if m.buf == nil {
		return nil
	}
	c, why := m.sigServer()
	if c == nil {
		if manual {
			if why == "no language server for this file" {
				m.noLSPForFile()
			} else {
				m.status = why
			}
		}
		return nil
	}
	if manual && m.tab != nil && m.tab.sigCache.valid &&
		m.tab.sigCache.version == m.buf.Version && m.tab.sigCache.pos == m.cur {
		active := m.tab.sigCache.active
		if active < 0 || active >= len(m.tab.sigCache.help.Signatures) {
			active = 0
		}
		m.sig = &signatureBox{
			tab:    m.tab,
			line:   m.cur.Line,
			help:   m.tab.sigCache.help,
			active: active,
		}
		if m.status == chordWaiting || m.status == sigWaiting {
			m.status = ""
		}
		return nil
	}
	m.sigSeq++
	seq := m.sigSeq
	immediate := manual || trig.TriggerKind == lsp.SigTriggerChar
	if !immediate {
		if m.lsp != nil {
			m.lsp.cancelReq("signature")
		}
		tb := m.tab
		return tea.Tick(sigDebounce, func(time.Time) tea.Msg {
			return sigDebounceMsg{seq: seq, tab: tb, trig: trig}
		})
	}
	if manual {
		m.cancelCompetingLSPForSignature()
		m.sigWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
		m.status = sigWaiting
	}
	return m.dispatchSignatureHelp(c, seq, manual, trig)
}

func (m *Model) dispatchSignatureHelp(c *lsp.Client, seq int, manual bool, trig lsp.SignatureHelpContext) tea.Cmd {
	tb, line := m.tab, m.cur.Line
	path := m.buf.Path
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	ctx, cancel := m.lsp.startReq("signature", m.sigTimeout)
	return func() tea.Msg {
		defer cancel()
		help, err := c.SignatureHelp(ctx, path, pos, trig)
		return signatureMsg{seq: seq, tab: tb, line: line, manual: manual, help: help, err: err}
	}
}

func (m *Model) runSigDebounce(msg sigDebounceMsg) tea.Cmd {
	if msg.seq != m.sigSeq || m.sig == nil || msg.tab != m.tab || m.buf == nil || m.focus != focusEditor || m.pick != nil || m.rename != nil {
		return nil
	}
	c, _ := m.sigServer()
	if c == nil {
		return nil
	}
	return m.dispatchSignatureHelp(c, msg.seq, false, msg.trig)
}

func (m *Model) applySignatureReply(msg signatureMsg) {
	if msg.seq != m.sigSeq {
		return
	}
	if msg.tab != m.tab || m.buf == nil || m.focus != focusEditor || m.pick != nil || m.rename != nil {
		return
	}
	if m.cur.Line != msg.line && !insideOpenCall(m.buf, m.cur) {
		return
	}
	switch {
	case errors.Is(msg.err, context.DeadlineExceeded):
		if msg.manual {
			m.status = "signature help failed: timed out"
		} else if m.status == sigWaiting {
			m.status = ""
		}
		m.sig = nil
	case msg.err != nil:
		if msg.manual {
			m.status = "signature help failed: " + msg.err.Error()
		} else if m.status == sigWaiting {
			m.status = ""
		}
		m.sig = nil
	case len(msg.help.Signatures) == 0:
		if msg.manual {
			m.status = "no signature help"
		} else if m.status == sigWaiting {
			m.status = ""
		}
		m.sig = nil
	default:
		active := msg.help.ActiveSignature
		if active < 0 || active >= len(msg.help.Signatures) {
			active = 0
		}
		m.sig = &signatureBox{
			tab:    msg.tab,
			line:   m.cur.Line,
			help:   msg.help,
			active: active,
		}
		if msg.tab != nil && msg.tab.buf != nil {
			msg.tab.sigCache = sigCacheEntry{
				version: msg.tab.buf.Version,
				pos:     m.cur,
				help:    msg.help,
				active:  active,
				valid:   true,
			}
		}
		if m.status == sigWaiting || (msg.manual && m.status == chordWaiting) {
			m.status = ""
		}
	}
}

// signatureAfterKey runs after an editor key: triggers signature help on server
// trigger characters, updates an open popup on edits or cursor moves (including
// across lines inside a multi-line call), and closes it when leaving the call.
func (m *Model) signatureAfterKey(typed string, edited, moved bool) tea.Cmd {
	if m.buf == nil || m.focus != focusEditor || m.pick != nil || m.rename != nil {
		return nil
	}
	if m.sig != nil && m.cur.Line != m.sig.line {
		if !insideOpenCall(m.buf, m.cur) {
			m.endSignature()
			return nil
		}
		m.sig.line = m.cur.Line
	}
	if typed == ")" && m.sig != nil {
		if !insideOpenCall(m.buf, m.cur) {
			m.endSignature()
			return nil
		}
		// Still inside an outer call (e.g. outer(a, inner(b)|)): refresh immediately
		// so the outer signature and active parameter come back right away.
		return m.requestSignatureHelp(false, lsp.SignatureHelpContext{
			TriggerKind:      lsp.SigTriggerChar,
			TriggerCharacter: ")",
			IsRetrigger:      true,
		})
	}
	c, _ := m.sigServer()
	if c == nil {
		return nil
	}
	triggers, retriggers, _ := c.SignatureHelpProvider()
	if typed != "" && edited {
		if slices.Contains(triggers, typed) {
			line := m.buf.Line(m.cur.Line)
			if m.cur.Col > 0 && m.inCommentOrString(line, m.cur.Col-1, true) {
				return nil
			}
			return m.requestSignatureHelp(false, lsp.SignatureHelpContext{
				TriggerKind:      lsp.SigTriggerChar,
				TriggerCharacter: typed,
				IsRetrigger:      m.sig != nil,
			})
		}
		if m.sig != nil && slices.Contains(retriggers, typed) {
			return m.requestSignatureHelp(false, lsp.SignatureHelpContext{
				TriggerKind:      lsp.SigTriggerChar,
				TriggerCharacter: typed,
				IsRetrigger:      true,
			})
		}
	}
	if m.sig != nil && edited {
		return m.requestSignatureHelp(false, lsp.SignatureHelpContext{
			TriggerKind: lsp.SigTriggerContentChange,
			IsRetrigger: true,
		})
	}
	if m.sig != nil && moved {
		return m.requestSignatureHelp(false, lsp.SignatureHelpContext{
			TriggerKind: lsp.SigTriggerInvoked,
			IsRetrigger: true,
		})
	}
	return nil
}

// cycleSignature moves between overloads when multiple signatures are present.
func (m *Model) cycleSignature(delta int) bool {
	if m.sig == nil || len(m.sig.help.Signatures) < 2 {
		return false
	}
	n := len(m.sig.help.Signatures)
	m.sig.active = ((m.sig.active+delta)%n + n) % n
	if m.tab != nil && m.tab.sigCache.valid && m.tab.sigCache.version == m.buf.Version && m.tab.sigCache.pos == m.cur {
		m.tab.sigCache.active = m.sig.active
	}
	return true
}

// cleanSigLine strips control/invisible characters and collapses newlines to spaces.
func cleanSigLine(s string) string {
	var sb strings.Builder
	prevSpace := false
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			if !prevSpace {
				sb.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		if unicode.IsControl(r) || isInvisible(r) {
			continue
		}
		sb.WriteRune(r)
		prevSpace = false
	}
	return strings.TrimSpace(sb.String())
}

// cleanSigLineWithSpan cleans s like cleanSigLine while remapping a rune range
// [rawStart, rawEnd) from the original string into rune indices of the cleaned
// output, preserving LSP [start, end] offsets across multi-line signatures.
func cleanSigLineWithSpan(s string, rawStart, rawEnd int) (string, int, int) {
	rawRunes := []rune(s)
	var cleaned []rune
	// mapPos[i] is the cleaned rune index corresponding to raw rune index i.
	mapPos := make([]int, len(rawRunes)+1)
	prevSpace := false
	for i, r := range rawRunes {
		mapPos[i] = len(cleaned)
		if r == '\n' || r == '\r' || r == '\t' {
			if !prevSpace {
				cleaned = append(cleaned, ' ')
				prevSpace = true
			}
			continue
		}
		if unicode.IsControl(r) || isInvisible(r) {
			continue
		}
		cleaned = append(cleaned, r)
		prevSpace = false
	}
	mapPos[len(rawRunes)] = len(cleaned)

	lead := 0
	for lead < len(cleaned) && unicode.IsSpace(cleaned[lead]) {
		lead++
	}
	trail := len(cleaned)
	for trail > lead && unicode.IsSpace(cleaned[trail-1]) {
		trail--
	}
	out := cleaned[lead:trail]
	if rawStart < 0 || rawEnd <= rawStart || rawStart > len(rawRunes) {
		return string(out), -1, -1
	}
	if rawEnd > len(rawRunes) {
		rawEnd = len(rawRunes)
	}
	cs := max(0, min(len(out), mapPos[rawStart]-lead))
	ce := max(0, min(len(out), mapPos[rawEnd]-lead))
	if ce <= cs {
		return string(out), -1, -1
	}
	return string(out), cs, ce
}

// findParamSpanInLabel locates parameter index activeParam in cleaned label
// when the server provided string labels instead of [start, end] offsets.
// It searches inside the parameter list (after the first '(') and walks
// parameters sequentially so duplicate labels or short names that appear in
// the function name never highlight the wrong parameter.
func findParamSpanInLabel(label string, params []lsp.ParameterInfo, activeParam int) (int, int) {
	if activeParam < 0 || activeParam >= len(params) {
		return -1, -1
	}
	searchFrom := 0
	if paren := strings.IndexByte(label, '('); paren >= 0 {
		searchFrom = paren + 1
	}
	findNext := func(from int, needle string) (int, int) {
		if needle == "" || from >= len(label) {
			return -1, -1
		}
		nRunes := []rune(needle)
		firstIdent := isIdentRune(nRunes[0])
		lastIdent := isIdentRune(nRunes[len(nRunes)-1])
		fallback := -1
		off := from
		for off < len(label) {
			idx := strings.Index(label[off:], needle)
			if idx < 0 {
				break
			}
			pos := off + idx
			if fallback < 0 {
				fallback = pos
			}
			okLeft := true
			if firstIdent && pos > 0 {
				prevR := []rune(label[:pos])
				okLeft = !isIdentRune(prevR[len(prevR)-1])
			}
			okRight := true
			if lastIdent && pos+len(needle) < len(label) {
				nextR := []rune(label[pos+len(needle):])
				okRight = !isIdentRune(nextR[0])
			}
			if okLeft && okRight {
				return pos, pos + len(needle)
			}
			off = pos + 1
		}
		if fallback >= 0 {
			return fallback, fallback + len(needle)
		}
		return -1, -1
	}

	byteStart, byteEnd := -1, -1
	for i := 0; i <= activeParam; i++ {
		pl := cleanSigLine(params[i].Label)
		if pl == "" {
			if i == activeParam {
				return -1, -1
			}
			continue
		}
		s, e := findNext(searchFrom, pl)
		if s < 0 {
			if i == activeParam {
				// Fallback to whole label if signature had an unexpected shape.
				s, e = findNext(0, pl)
				if s < 0 {
					return -1, -1
				}
				byteStart, byteEnd = s, e
			}
			continue
		}
		searchFrom = e
		if i == activeParam {
			byteStart, byteEnd = s, e
		}
	}
	if byteStart < 0 || byteEnd <= byteStart {
		return -1, -1
	}
	start := len([]rune(label[:byteStart]))
	end := start + len([]rune(label[byteStart:byteEnd]))
	return start, end
}

// sigLabelSpan returns the cleaned signature label and the rune range
// [hlStart, hlEnd) of the active parameter (or -1, -1 when none).
func sigLabelSpan(sig lsp.SignatureInfo, activeParam int) (string, int, int) {
	if sig.ActiveParameter != nil {
		activeParam = *sig.ActiveParameter
	}
	if activeParam < 0 || activeParam >= len(sig.Parameters) {
		return cleanSigLine(sig.Label), -1, -1
	}
	p := sig.Parameters[activeParam]
	if p.HasOffsets {
		rawRunes := []rune(sig.Label)
		rawStart := lsp.UTF16ToRuneCol(rawRunes, max(0, p.Start))
		rawEnd := lsp.UTF16ToRuneCol(rawRunes, max(0, p.End))
		return cleanSigLineWithSpan(sig.Label, rawStart, rawEnd)
	}
	label := cleanSigLine(sig.Label)
	if p.Label == "" {
		return label, -1, -1
	}
	start, end := findParamSpanInLabel(label, sig.Parameters, activeParam)
	return label, start, end
}

// renderSigLabel highlights the active parameter inside sig.Label.
func renderSigLabel(sig lsp.SignatureInfo, activeParam int) string {
	label, start, end := sigLabelSpan(sig, activeParam)
	runes := []rune(label)
	if start < 0 || end <= start || end > len(runes) {
		return label
	}
	return string(runes[:start]) + sigActiveParamStyle.Render(string(runes[start:end])) + string(runes[end:])
}

// wrapSigHighlight wraps label into lines of at most maxW cells while
// highlighting rune range [hlStart, hlEnd) with sigActiveParamStyle so later
// parameters in long signatures are never truncated off-screen.
func wrapSigHighlight(label string, hlStart, hlEnd, maxW int) []string {
	runes := []rune(label)
	if len(runes) == 0 || maxW < 1 {
		return []string{label}
	}
	renderSlice := func(from, to int) string {
		if hlStart < 0 || hlEnd <= hlStart || hlEnd <= from || hlStart >= to {
			return string(runes[from:to])
		}
		hs := max(from, hlStart)
		he := min(to, hlEnd)
		var sb strings.Builder
		if hs > from {
			sb.WriteString(string(runes[from:hs]))
		}
		sb.WriteString(sigActiveParamStyle.Render(string(runes[hs:he])))
		if he < to {
			sb.WriteString(string(runes[he:to]))
		}
		return sb.String()
	}

	var out []string
	start := 0
	for start < len(runes) {
		cw := 0
		end := start
		lastBreak := -1
		for end < len(runes) {
			rw := max(1, runewidth.RuneWidth(runes[end]))
			if cw > 0 && cw+rw > maxW {
				break
			}
			cw += rw
			if runes[end] == ' ' || runes[end] == ',' {
				lastBreak = end + 1
			}
			end++
		}
		if end < len(runes) && lastBreak > start {
			end = lastBreak
		}
		if end == start {
			end++
		}
		// Trim a single trailing space at wrap boundary so continuation looks tidy.
		trimEnd := end
		if end < len(runes) && trimEnd > start && runes[trimEnd-1] == ' ' {
			trimEnd--
		}
		out = append(out, renderSlice(start, trimEnd))
		start = end
		for start < len(runes) && runes[start] == ' ' {
			start++
		}
	}
	return out
}

// wrapSigDoc wraps plain documentation text to maxW cells, capping at maxLines.
func wrapSigDoc(text string, maxW, maxLines int) []string {
	if text == "" || maxW < 1 || maxLines < 1 {
		return nil
	}
	lines := wrapSigHighlight(text, -1, -1, maxW)
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = ansi.Truncate(lines[maxLines-1], max(1, maxW-1), "") + "…"
	}
	for i, l := range lines {
		lines[i] = sigDocStyle.Render(l)
	}
	return lines
}

func (s *signatureBox) lines(editorW int) []string {
	if editorW < 6 || len(s.help.Signatures) == 0 {
		return nil
	}
	idx := max(0, min(s.active, len(s.help.Signatures)-1))
	sig := s.help.Signatures[idx]
	activeParam := s.help.ActiveParameter
	if sig.ActiveParameter != nil {
		activeParam = *sig.ActiveParameter
	}
	maxW := max(1, min(sigMaxWidth, editorW-2))
	label, hlStart, hlEnd := sigLabelSpan(sig, activeParam)
	content := wrapSigHighlight(label, hlStart, hlEnd, maxW)
	if activeParam >= 0 && activeParam < len(sig.Parameters) {
		if pdoc := cleanSigLine(sig.Parameters[activeParam].Documentation); pdoc != "" {
			content = append(content, wrapSigDoc(pdoc, maxW, sigMaxDocLines)...)
		}
	}
	if doc := cleanSigLine(sig.Documentation); doc != "" {
		content = append(content, wrapSigDoc(doc, maxW, sigMaxDocLines)...)
	}
	inner := 1
	for _, l := range content {
		inner = max(inner, ansi.StringWidth(l))
	}
	header := ""
	if len(s.help.Signatures) > 1 {
		header = fmt.Sprintf(" %d/%d · Alt+↑/↓ ", idx+1, len(s.help.Signatures))
		inner = max(inner, ansi.StringWidth(header))
	}
	inner = max(1, min(inner, maxW))

	headTrunc := ansi.Truncate(header, inner, "")
	topFill := max(0, inner-ansi.StringWidth(headTrunc))
	out := []string{pickBoxStyle.Render("┌" + headTrunc + strings.Repeat("─", topFill) + "┐")}
	for _, l := range content {
		out = append(out, pickBoxStyle.Render("│")+boxFill(l, inner)+pickBoxStyle.Render("│"))
	}
	out = append(out, pickBoxStyle.Render("└"+strings.Repeat("─", inner)+"┘"))
	return out
}

// overlaySignature draws the open signature help popup above the cursor (or
// below if near the top of the editor).
func (m Model) overlaySignature(lines []string, w int) []string {
	if m.sig == nil || m.buf == nil {
		return lines
	}
	paneX, paneY, paneW, paneH := m.activePaneRect(w, len(lines))
	row := m.cur.Line - m.top
	col := m.gutterWidth() + visualCol(m.buf.Line(m.cur.Line), m.cur.Col) - m.lft
	box := m.sig.lines(paneW)
	return overlayBoxInPane(lines, box, w, paneX, paneY, paneW, paneH, row, col, true)
}
