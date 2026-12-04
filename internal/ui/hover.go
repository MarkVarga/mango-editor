package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"vsgo/internal/lsp"
	"vsgo/internal/mdlite"
)

const (
	defaultHoverTimeout = 10 * time.Second
	hoverWaiting        = "loading hover…"
	chordWaiting        = "Ctrl+K pressed, waiting for the second key…"
)

// hoverMsg is a server's answer to the hover request numbered seq.
type hoverMsg struct {
	seq   int
	parts []lsp.HoverPart
	err   error
}

// hoverBox is the open hover. tab and version say what text it describes.
type hoverBox struct {
	tab     *tab
	version int
	parts   []lsp.HoverPart
	focused bool
	top     int // first visible content row
	total   int // content rows; set when a focused key is handled
}

const (
	hoverMaxWidth = 80 // content cells
	hoverMaxRows  = 12 // content rows
)

// boxOpen and boxClose are the escape codes of pickBoxStyle, so the box
// background survives the resets inside colored content.
var boxOpen, boxClose, _ = strings.Cut(pickBoxStyle.Render("x"), "x")

// boxFill pads s to inner cells and paints the box background behind it.
func boxFill(s string, inner int) string {
	s = ansi.Truncate(s, inner, "")
	s += strings.Repeat(" ", inner-ansi.StringWidth(s))
	s = strings.ReplaceAll(s, "\x1b[m", boxClose+boxOpen)
	s = strings.ReplaceAll(s, "\x1b[0m", boxClose+boxOpen)
	return boxOpen + s + boxClose
}

// layout renders the content for an editor editorW cells wide and says how
// many rows of it the box shows when room rows are free (borders included).
func (h *hoverBox) layout(editorW, room int, fileExt string) (content []string, rows int) {
	content = mdlite.Render(h.parts, max(1, min(hoverMaxWidth, editorW-2)), fileExt)
	return content, max(1, min(hoverMaxRows, room-2, len(content)))
}

// lines renders the box: borders, the visible content rows and, when not
// everything fits, a footer in the bottom border. Nil when there is no room
// for even one content row.
func (h *hoverBox) lines(editorW, room int, fileExt string) []string {
	if room < 3 {
		return nil
	}
	content, rows := h.layout(editorW, room, fileExt)
	if len(content) == 0 {
		return nil
	}
	top := max(0, min(h.top, len(content)-rows))
	inner := 1
	for _, l := range content {
		inner = max(inner, ansi.StringWidth(l))
	}
	footer := ""
	if len(content) > rows {
		footer = fmt.Sprintf(" %d-%d of %d", top+1, top+rows, len(content))
		if !h.focused {
			footer += " · Ctrl+K Tab to scroll"
		}
		footer += " "
		inner = max(inner, ansi.StringWidth(footer))
	}
	inner = max(1, min(inner, editorW-2))
	border := func(l, mid, r string) string {
		return pickBoxStyle.Render(l + mid + r)
	}
	out := []string{border("┌", strings.Repeat("─", inner), "┐")}
	for _, l := range content[top : top+rows] {
		out = append(out, pickBoxStyle.Render("│")+boxFill(l, inner)+pickBoxStyle.Render("│"))
	}
	foot := ansi.Truncate(footer, inner, "")
	out = append(out, border("└", foot+strings.Repeat("─", inner-ansi.StringWidth(foot)), "┘"))
	return out
}

// key handles a keystroke while the box is focused: Up/Down scroll a row,
// PgUp/PgDn a box height (rows), Home/End jump; anything else, Esc included,
// closes it. h.total must hold the content's row count.
func (h *hoverBox) key(stroke string, rows int) (closed bool) {
	switch stroke {
	case "up":
		h.top--
	case "down":
		h.top++
	case "pgup":
		h.top -= rows
	case "pgdown":
		h.top += rows
	case "home":
		h.top = 0
	case "end":
		h.top = h.total
	default:
		return true
	}
	h.top = max(0, min(h.top, h.total-rows))
	return false
}

// hoverRoom is the larger of the rows below and above the cursor row.
func (m Model) hoverRoom() int {
	bar := 0
	if len(m.tabs) > 0 {
		bar = 1
	}
	row := bar + m.cur.Line - m.top
	below := bar + m.editorHeight() - row - 1
	return max(below, row-bar)
}

// hoverExt is the active file's extension, which colors indented code.
func (m Model) hoverExt() string { return filepath.Ext(m.buf.Path) }

// overlayHover draws the open hover box over the editor column lines (each
// exactly w cells), like the pick list.
func (m Model) overlayHover(lines []string, w int) []string {
	if m.hover == nil || m.buf == nil {
		return lines
	}
	bar := 0
	if len(m.tabs) > 0 {
		bar = 1
	}
	row := bar + m.cur.Line - m.top
	col := m.gutterWidth() + visualCol(m.buf.Line(m.cur.Line), m.cur.Col) - m.lft
	box := m.hover.lines(w, m.hoverRoom(), m.hoverExt())
	return overlayBox(lines, box, w, bar, row, col)
}

// focusedHoverKey scrolls the focused box (or closes it).
func (m *Model) focusedHoverKey(stroke string) {
	content, rows := m.hover.layout(m.editorWidth(), m.hoverRoom(), m.hoverExt())
	m.hover.total = len(content)
	if m.hover.key(stroke, rows) {
		m.hover = nil
	}
}

// globalKeys win over an armed chord and an open hover box. Keep it in sync
// with the global switch in handleKeyPress (keys.go).
var globalKeys = map[string]bool{
	"ctrl+q": true, "ctrl+s": true, "ctrl+w": true, "ctrl+b": true, "ctrl+p": true, "ctrl+g": true,
	"ctrl+tab": true, "ctrl+shift+tab": true, "ctrl+pgdown": true, "ctrl+pgup": true,
	"alt+left": true, "alt+right": true, "alt+b": true, "alt+f": true, "f12": true, "shift+f12": true,
}

func isGlobalKey(stroke string) bool { return globalKeys[stroke] }

// chordKey handles the key that follows Ctrl+K. handled is false when the key
// is a global shortcut that must run as usual (the chord is already disarmed).
func (m *Model) chordKey(stroke string) (cmd tea.Cmd, handled bool) {
	m.chordArmed = false
	switch {
	case stroke == "ctrl+i" || stroke == "tab":
		if m.hover != nil { // an open box takes the focus; no new request
			m.hover.focused = true
			m.status = ""
			return nil, true
		}
		return m.requestHover(), true
	case stroke == "ctrl+p" || stroke == "p":
		m.status = ""
		return m.requestSignatureHelp(true, lsp.SignatureHelpContext{TriggerKind: lsp.SigTriggerInvoked, IsRetrigger: m.sig != nil}), true
	case stroke == "." || stroke == "a" || stroke == "ctrl+a":
		m.status = ""
		return m.requestCodeActions(), true
	case stroke == "r" || stroke == "ctrl+r":
		m.status = ""
		m.openFind(true)
		return nil, true
	case stroke == "esc":
		m.status = ""
	case isGlobalKey(stroke):
		m.hover = nil
		if m.status == chordWaiting {
			m.status = ""
		}
		return nil, false
	default:
		m.status = fmt.Sprintf("Ctrl+K %s is not a command", stroke)
	}
	return nil, true
}

// requestHover asks the active file's server for hover information at the
// cursor. The request runs in the returned command; the editor stays live.
func (m *Model) requestHover() tea.Cmd {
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
		m.status = "no hover: " + spec.Name + " is not ready"
		return nil
	}
	m.hoverSeq++
	m.defSeq++    // a pending F12 answer must not land after this
	m.refSeq++    // nor a references answer
	m.renameSeq++ // nor a rename answer
	m.hoverWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
	m.status = hoverWaiting
	seq, path, timeout, parent := m.hoverSeq, m.buf.Path, m.hoverTimeout, m.lsp.ctx
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		parts, err := c.Hover(ctx, path, pos)
		return hoverMsg{seq: seq, parts: parts, err: err}
	}
}

// applyHover handles a reply, dropping it under the same rule as F12.
func (m *Model) applyHover(msg hoverMsg) {
	if msg.seq != m.hoverSeq || m.pick != nil {
		return
	}
	m.hoverSeq++ // answered: nothing else may use this request
	if m.editorMovedFrom(m.hoverWant) {
		if m.status == hoverWaiting {
			m.status = ""
		}
		return
	}
	switch {
	case errors.Is(msg.err, context.DeadlineExceeded):
		m.status = "hover failed: timed out"
	case msg.err != nil:
		m.status = "hover failed: " + msg.err.Error()
	case len(msg.parts) == 0:
		m.status = "no hover information"
	case m.hoverRoom() < 3: // a box needs two borders and one row; an invisible one would still take keys
		m.status = "no room for hover"
	default:
		m.status = ""
		m.endCompletion()
		m.hover = &hoverBox{tab: m.tab, version: m.buf.Version, parts: msg.parts}
	}
}
