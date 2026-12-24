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

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	defaultSigTimeout = 10 * time.Second
	sigMaxWidth       = 72
)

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
}

// validateSignature closes signature help if the user switched tabs, left the
// editor, moved off the call's line, or the server exited.
func (m *Model) validateSignature() {
	s := m.sig
	if s == nil {
		return
	}
	if s.tab != m.tab || m.buf == nil || m.focus != focusEditor || m.cur.Line != s.line {
		m.endSignature()
		return
	}
	if spec, ok := lsp.ForFile(m.buf.Path); !ok {
		m.endSignature()
	} else if cl := m.lsp.clients[spec.Name]; cl == nil || cl.Exited() {
		m.endSignature()
	}
}

// requestSignatureHelp asks the active file's server for signature help at the
// cursor. Manual requests report errors/empty results in the status bar.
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
	m.sigSeq++
	seq, tab, line := m.sigSeq, m.tab, m.cur.Line
	path, timeout, parent := m.buf.Path, m.sigTimeout, m.lsp.ctx
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		help, err := c.SignatureHelp(ctx, path, pos, trig)
		return signatureMsg{seq: seq, tab: tab, line: line, manual: manual, help: help, err: err}
	}
}

func (m *Model) applySignatureReply(msg signatureMsg) {
	if msg.seq != m.sigSeq {
		return
	}
	if msg.tab != m.tab || m.buf == nil || m.focus != focusEditor || m.cur.Line != msg.line || m.pick != nil || m.rename != nil {
		return
	}
	switch {
	case errors.Is(msg.err, context.DeadlineExceeded):
		if msg.manual {
			m.status = "signature help failed: timed out"
		}
		m.sig = nil
	case msg.err != nil:
		if msg.manual {
			m.status = "signature help failed: " + msg.err.Error()
		}
		m.sig = nil
	case len(msg.help.Signatures) == 0:
		if msg.manual {
			m.status = "no signature help"
		}
		m.sig = nil
	default:
		active := msg.help.ActiveSignature
		if active < 0 || active >= len(msg.help.Signatures) {
			active = 0
		}
		m.sig = &signatureBox{
			tab:    msg.tab,
			line:   msg.line,
			help:   msg.help,
			active: active,
		}
		if msg.manual && m.status == chordWaiting {
			m.status = ""
		}
	}
}

// signatureAfterKey runs after an editor key: triggers signature help on server
// trigger characters, updates an open popup on edits or horizontal cursor moves,
// and closes it on ')' or leaving the line.
func (m *Model) signatureAfterKey(typed string, edited, moved bool) tea.Cmd {
	if m.buf == nil || m.focus != focusEditor || m.pick != nil || m.rename != nil {
		return nil
	}
	if m.sig != nil && m.cur.Line != m.sig.line {
		m.endSignature()
		return nil
	}
	if typed == ")" && m.sig != nil {
		m.endSignature()
		return nil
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

// renderSigLabel highlights the active parameter inside sig.Label.
func renderSigLabel(sig lsp.SignatureInfo, activeParam int) string {
	label := cleanSigLine(sig.Label)
	if sig.ActiveParameter != nil {
		activeParam = *sig.ActiveParameter
	}
	if activeParam < 0 || activeParam >= len(sig.Parameters) {
		return label
	}
	p := sig.Parameters[activeParam]
	runes := []rune(label)
	start, end := -1, -1
	if p.HasOffsets {
		start = lsp.UTF16ToRuneCol(runes, max(0, p.Start))
		end = lsp.UTF16ToRuneCol(runes, max(0, p.End))
	} else if p.Label != "" {
		pl := cleanSigLine(p.Label)
		if idx := strings.Index(label, pl); idx >= 0 {
			start = len([]rune(label[:idx]))
			end = start + len([]rune(pl))
		}
	}
	if start < 0 || end <= start || end > len(runes) {
		return label
	}
	return string(runes[:start]) + sigActiveParamStyle.Render(string(runes[start:end])) + string(runes[end:])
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
	sigLine := renderSigLabel(sig, activeParam)
	content := []string{sigLine}
	if activeParam >= 0 && activeParam < len(sig.Parameters) {
		if pdoc := cleanSigLine(sig.Parameters[activeParam].Documentation); pdoc != "" {
			content = append(content, sigDocStyle.Render(pdoc))
		}
	}
	if doc := cleanSigLine(sig.Documentation); doc != "" {
		content = append(content, sigDocStyle.Render(doc))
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
	inner = max(1, min(inner, min(sigMaxWidth, editorW-2)))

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
