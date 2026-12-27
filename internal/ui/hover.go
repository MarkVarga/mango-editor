package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/highlight"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/mdlite"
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

// hoverExpandMsg delivers expanded hover details (verbose hover and/or resolved
// type/symbol definitions) for the currently open hover box.
type hoverExpandMsg struct {
	seq       int
	verbosity int
	verbose   []lsp.HoverPart
	targets   []lsp.TargetLocation
	err       error
}

type hoverCacheKey struct {
	partsVer int
	wrapW    int
	fileExt  string
	style    string
}

// hoverBox is the open hover. tab and version say what text it describes.
type hoverBox struct {
	tab       *tab
	version   int
	cur       buffer.Pos
	baseParts []lsp.HoverPart // original LSP hover parts (for collapse)
	parts     []lsp.HoverPart
	focused   bool
	expanded  bool
	expanding bool
	verbosity int
	top       int // first visible content row
	total     int // content rows; set when a focused key is handled
	sel       popupSelection

	partsVer     int
	cacheKey     hoverCacheKey
	cacheContent []string
	cachePlain   [][]rune
	cacheWidth   int
}

const (
	hoverMaxWidth         = 80 // content cells
	hoverMaxRows          = 12 // content rows
	hoverExpandedMaxWidth = 96 // content cells when expanded
	hoverExpandedMaxRows  = 22 // content rows when expanded
	hoverExpandMaxLines   = 60 // max lines extracted from a single type definition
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

// rendered returns the cached styled lines, plain rune lines, max content
// width, and max visible row budget for the hover box. Re-renders via mdlite
// (and Chroma) only when parts, expanded state, wrap width, file extension,
// or highlight style changes.
func (h *hoverBox) rendered(editorW int, fileExt string) (content []string, plain [][]rune, contentW, maxR int) {
	maxW, maxR := hoverMaxWidth, hoverMaxRows
	if h.expanded {
		maxW, maxR = hoverExpandedMaxWidth, hoverExpandedMaxRows
	}
	wrapW := max(1, min(maxW, editorW-2))
	key := hoverCacheKey{
		partsVer: h.partsVer,
		wrapW:    wrapW,
		fileExt:  fileExt,
		style:    highlight.StyleName(),
	}
	if h.cacheContent != nil && h.cacheKey == key {
		return h.cacheContent, h.cachePlain, h.cacheWidth, maxR
	}
	content = mdlite.Render(h.parts, wrapW, fileExt)
	plain = stripPopupLines(content)
	contentW = 1
	for _, l := range content {
		contentW = max(contentW, ansi.StringWidth(l))
	}
	h.cacheKey = key
	h.cacheContent = content
	h.cachePlain = plain
	h.cacheWidth = contentW
	return content, plain, contentW, maxR
}

func (h *hoverBox) invalidateCache() {
	h.partsVer++
	h.cacheContent = nil
	h.cachePlain = nil
	h.cacheWidth = 0
}

// layout renders the content for an editor editorW cells wide and says how
// many rows of it the box shows when room rows are free (borders included).
func (h *hoverBox) layout(editorW, room int, fileExt string) (content []string, rows int) {
	content, _, _, maxR := h.rendered(editorW, fileExt)
	return content, max(1, min(maxR, room-2, len(content)))
}

// lines renders the box: borders, the visible content rows and, when not
// everything fits, a footer in the bottom border. Nil when there is no room
// for even one content row.
func (h *hoverBox) lines(editorW, room int, fileExt string, meow bool) []string {
	if room < 3 {
		return nil
	}
	content, plain, inner, maxR := h.rendered(editorW, fileExt)
	if len(content) == 0 {
		return nil
	}
	rows := max(1, min(maxR, room-2, len(content)))
	top := max(0, min(h.top, len(content)-rows))
	expandKey := "e"
	if meow && h.focused {
		expandKey = "E"
	}
	expandHint := expandKey + " expand"
	if h.expanding {
		expandHint = "expanding…"
	} else if h.expanded {
		expandHint = expandKey + " collapse"
	}
	footer := ""
	switch {
	case h.sel.active && h.sel.selecting:
		if len(content) > rows {
			footer = fmt.Sprintf(" %d-%d of %d · SELECT · Ctrl+C/y copy · v/Esc ", top+1, top+rows, len(content))
		} else {
			footer = " SELECT · ↑/↓/←/→ extend · Ctrl+C/y copy · v/Esc "
		}
		inner = max(inner, ansi.StringWidth(footer))
	case h.sel.active:
		if len(content) > rows {
			footer = fmt.Sprintf(" %d-%d of %d · v select · %s · Ctrl+C copy · Esc ", top+1, top+rows, len(content), expandHint)
		} else {
			footer = fmt.Sprintf(" ↑/↓/←/→ move · v select · %s · Ctrl+C/y copy · Esc ", expandHint)
		}
		inner = max(inner, ansi.StringWidth(footer))
	case len(content) > rows:
		footer = fmt.Sprintf(" %d-%d of %d", top+1, top+rows, len(content))
		if !h.focused {
			footer += " · Enter focus · " + expandHint
		} else {
			footer += " · " + expandHint + " · Ctrl+C copy"
		}
		footer += " "
		inner = max(inner, ansi.StringWidth(footer))
	case h.focused:
		footer = fmt.Sprintf(" ↑/↓/←/→ move · v select · %s · Ctrl+C/y copy · Esc ", expandHint)
		inner = max(inner, ansi.StringWidth(footer))
	default:
		fullHint := " Enter focus · " + expandHint + " "
		shortHint := " Enter · " + expandHint + " "
		if inner >= ansi.StringWidth(fullHint) {
			footer = fullHint
		} else if inner >= ansi.StringWidth(shortHint) {
			footer = shortHint
		}
	}
	inner = max(1, min(inner, editorW-2))
	border := func(l, mid, r string) string {
		return pickBoxStyle.Render(l + mid + r)
	}
	out := []string{border("┌", strings.Repeat("─", inner), "┐")}
	for i, l := range content[top : top+rows] {
		rendered := l
		if h.sel.active {
			rendered = h.sel.renderLine(top+i, l, plain)
		}
		out = append(out, pickBoxStyle.Render("│")+boxFill(rendered, inner)+pickBoxStyle.Render("│"))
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
	case "up", "ctrl+p":
		h.top--
	case "down", "ctrl+n":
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
	row := m.cur.Line - m.top
	below := m.editorHeight() - row - 1
	return max(below, row)
}

// hoverExt is the active file's extension, which colors indented code.
func (m Model) hoverExt() string { return filepath.Ext(m.buf.Path) }

// overlayHover draws the open hover box over the editor column lines (each
// exactly w cells), like the pick list.
func (m Model) overlayHover(lines []string, w int) []string {
	if m.hover == nil || m.buf == nil {
		return lines
	}
	paneX, paneY, paneW, paneH := m.activePaneRect(w, len(lines))
	row := m.cur.Line - m.top
	col := m.gutterWidth() + visualCol(m.buf.Line(m.cur.Line), m.cur.Col) - m.lft
	box := m.hover.lines(paneW, m.hoverRoom(), m.hoverExt(), m.meowEnabled())
	return overlayBoxInPane(lines, box, w, paneX, paneY, paneW, paneH, row, col, false)
}

// focusHover enters cursor mode inside the currently open hover box without
// starting a text selection.
func (m *Model) focusHover() {
	if m.hover == nil || m.buf == nil {
		return
	}
	m.hover.focused = true
	content, plain, _, maxR := m.hover.rendered(m.editorWidth(), m.hoverExt())
	rows := max(1, min(maxR, m.hoverRoom()-2, len(content)))
	m.hover.total = len(content)
	if !m.hover.sel.active && len(content) > 0 {
		top := max(0, min(m.hover.top, max(0, len(content)-rows)))
		m.hover.sel.enterCursor(plain, top)
	}
	m.status = ""
}

// focusedHoverKey handles cursor navigation, text selection, expansion, and
// clipboard copy inside a focused hover box (or closes it).
func (m *Model) focusedHoverKey(stroke, text string) tea.Cmd {
	content, plain, _, maxR := m.hover.rendered(m.editorWidth(), m.hoverExt())
	rows := max(1, min(maxR, m.hoverRoom()-2, len(content)))
	m.hover.total = len(content)
	if !m.hover.sel.active && len(plain) > 0 {
		m.hover.sel.enterCursor(plain, m.hover.top)
	}
	if stroke == "enter" {
		return nil
	}
	// Toggle expand/collapse of hover type details: 'e' in normal mode, or
	// 'E' (Shift+E) when Meow mode is active so lowercase 'e' stays free for
	// Meow word/symbol navigation inside the focused popup.
	isExpand := stroke == "e" || text == "e"
	if m.meowEnabled() {
		isExpand = stroke == "E" || stroke == "shift+e" || text == "E"
	}
	if isExpand {
		if m.hover.expanded {
			m.collapseHover()
			return nil
		}
		return m.requestHoverExpand()
	}
	if handled, copied := m.hover.sel.handleKey(stroke, text, plain, &m.hover.top, rows, m.meowEnabled()); handled {
		if copied != "" {
			return m.copyPopupText(copied)
		}
		return nil
	}
	if m.hover.key(stroke, rows) {
		m.hover = nil
	}
	return nil
}

func (m *Model) collapseHover() {
	if m.hover == nil || !m.hover.expanded {
		return
	}
	m.hover.expanded = false
	m.hover.expanding = false
	m.hover.verbosity = 0
	if len(m.hover.baseParts) > 0 {
		m.hover.parts = append([]lsp.HoverPart(nil), m.hover.baseParts...)
	}
	m.hover.top = 0
	m.hover.sel.selecting = false
	m.hover.sel.visual = false
	m.hover.invalidateCache()
	content, plain, _, _ := m.hover.rendered(m.editorWidth(), m.hoverExt())
	m.hover.total = len(content)
	if m.hover.focused && len(content) > 0 {
		m.hover.sel.enterCursor(plain, 0)
	}
	m.status = ""
}

func supportsVerboseHover(serverName string) bool {
	switch serverName {
	case "typescript-language-server", "vtsls", "ts_ls", "tsserver":
		return true
	}
	return false
}

// requestHoverExpand fetches deeper type internals for the currently open hover
// box using textDocument/typeDefinition (falling back to textDocument/definition)
// and, for TypeScript servers, incremental verbosityLevel hover requests.
func (m *Model) requestHoverExpand() tea.Cmd {
	if m.hover == nil || m.buf == nil || m.hover.expanding {
		return nil
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		m.status = "no additional type details available"
		return nil
	}
	c := m.lsp.clients[spec.Name]
	if c == nil || c.Exited() || !m.lspSynced {
		m.status = "no hover expand: " + spec.Name + " is not ready"
		return nil
	}
	m.hoverSeq++
	seq := m.hoverSeq
	nextVerb := m.hover.verbosity + 1
	m.hover.expanding = true
	m.hoverWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
	path := m.buf.Path
	cur := m.hover.cur
	if cur.Line < 0 || cur.Line >= m.buf.LineCount() {
		cur = m.cur
	}
	pos := lsp.Position{Line: cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(cur.Line), cur.Col)}
	tryVerbose := supportsVerboseHover(c.Name)
	ctx, cancel := m.lsp.startReq("hover", m.hoverTimeout)

	return func() tea.Msg {
		defer cancel()

		var verbose []lsp.HoverPart
		if tryVerbose {
			if vp, err := c.HoverWithVerbosity(ctx, path, pos, nextVerb); err == nil && len(vp) > 0 {
				verbose = vp
			}
		}
		targets, err := c.TypeDefinition(ctx, path, pos)
		if err != nil || len(targets) == 0 {
			defTargets, defErr := c.DefinitionTargets(ctx, path, pos)
			if defErr == nil && len(defTargets) > 0 {
				targets = defTargets
				err = nil
			} else if err == nil {
				err = defErr
			}
		}
		return hoverExpandMsg{
			seq:       seq,
			verbosity: nextVerb,
			verbose:   verbose,
			targets:   targets,
			err:       err,
		}
	}
}

func (m *Model) applyHoverExpand(msg hoverExpandMsg) {
	if m.hover == nil || msg.seq != m.hoverSeq {
		return
	}
	m.hover.expanding = false
	if m.editorMovedFrom(m.hoverWant) {
		return
	}

	base := m.hover.baseParts
	if len(base) == 0 {
		base = m.hover.parts
	}
	var out []lsp.HoverPart
	added := false

	// Prefer richer verbose hover when the server returned expanded details.
	if len(msg.verbose) > 0 && !lsp.HoverPartsEqual(msg.verbose, base) {
		out = append(out, msg.verbose...)
		added = true
	} else {
		out = append(out, base...)
	}

	// Build a plain corpus of existing parts to avoid duplicating verbatim snippets.
	var existing strings.Builder
	for _, p := range out {
		existing.WriteString(p.Value)
		existing.WriteByte('\n')
	}
	existingStr := existing.String()

	seenSnippets := map[string]bool{}
	shown := 0
	for _, tl := range msg.targets {
		if shown >= 3 {
			break
		}
		if !strings.HasPrefix(strings.ToLower(tl.URI), "file://") {
			continue
		}
		defPath := lsp.URIToPath(tl.URI)
		if defPath == "" {
			continue
		}
		lines := m.loadSourceLines(defPath)
		if len(lines) == 0 {
			continue
		}
		snippet := extractTargetDeclaration(lines, tl)
		trimmed := strings.TrimSpace(snippet)
		if trimmed == "" || seenSnippets[trimmed] || strings.Contains(existingStr, trimmed) {
			continue
		}
		seenSnippets[trimmed] = true
		label := m.relPath(defPath)
		if filepath.IsAbs(label) {
			label = shortenHome(label)
		}
		out = append(out,
			lsp.HoverPart{Kind: "markdown", Value: fmt.Sprintf("---\n*%s:%d*", filepath.ToSlash(label), tl.Range.Start.Line+1)},
			lsp.HoverPart{Kind: "code", Lang: langFromExt(filepath.Ext(defPath)), Value: snippet},
		)
		added = true
		shown++
	}

	if !added {
		if msg.err != nil {
			m.status = "hover expand: " + msg.err.Error()
		} else {
			m.status = "no additional type details available"
		}
		return
	}

	m.hover.parts = out
	m.hover.expanded = true
	m.hover.verbosity = msg.verbosity
	m.hover.invalidateCache()
	content, plain, _, maxR := m.hover.rendered(m.editorWidth(), m.hoverExt())
	rows := max(1, min(maxR, m.hoverRoom()-2, len(content)))
	m.hover.total = len(content)
	m.hover.top = max(0, min(m.hover.top, max(0, len(content)-rows)))
	if m.hover.sel.active && len(content) > 0 {
		m.hover.sel.cur = clampPopupPos(m.hover.sel.cur, plain)
		m.hover.sel.anchor = clampPopupPos(m.hover.sel.anchor, plain)
	}
	m.status = ""
}

func (m *Model) loadSourceLines(path string) []string {
	for _, t := range m.tabs {
		if t.buf != nil && lsp.SamePath(t.buf.Path, path) {
			out := make([]string, t.buf.LineCount())
			for i := range out {
				out[i] = string(t.buf.Line(i))
			}
			return out
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.Split(text, "\n")
}

func langFromExt(ext string) string {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	switch ext {
	case "ts", "mts", "cts":
		return "typescript"
	case "tsx":
		return "tsx"
	case "js", "mjs", "cjs":
		return "javascript"
	case "jsx":
		return "jsx"
	case "py", "pyi":
		return "python"
	case "rs":
		return "rust"
	case "h", "hpp", "cc", "cpp":
		return "cpp"
	default:
		return ext
	}
}

func extractTargetDeclaration(lines []string, tl lsp.TargetLocation) string {
	if len(lines) == 0 {
		return ""
	}
	if tl.TargetRange != nil && tl.TargetRange.End.Line > tl.TargetRange.Start.Line {
		start := max(0, min(tl.TargetRange.Start.Line, len(lines)-1))
		end := max(start, min(tl.TargetRange.End.Line, len(lines)-1))
		truncated := false
		if end-start+1 > hoverExpandMaxLines {
			end = start + hoverExpandMaxLines - 1
			truncated = true
		}
		out := append([]string(nil), lines[start:end+1]...)
		if truncated {
			out = append(out, "// ... (truncated)")
		}
		return strings.Join(out, "\n")
	}
	return extractDeclarationBlock(lines, tl.Range.Start.Line, hoverExpandMaxLines)
}

// extractDeclarationBlock extracts the full declaration (interface, struct,
// type alias, class, enum, etc.) starting at startLine, handling brace-delimited,
// indentation-delimited (Python), and multi-line union/alias declarations.
func extractDeclarationBlock(lines []string, startLine, maxLines int) string {
	if len(lines) == 0 || startLine < 0 || startLine >= len(lines) {
		return ""
	}
	if maxLines < 1 {
		maxLines = 1
	}
	endLimit := min(len(lines)-1, startLine+maxLines-1)
	first := lines[startLine]
	trimmedFirst := strings.TrimSpace(first)

	// 1. Brace-delimited block (possibly with '{' on the next line for Allman style).
	braceDepth := 0
	sawBrace := false
	inBlockComment := false
	scanLineBraces := func(line string) {
		var quote byte
		for i := 0; i < len(line); i++ {
			ch := line[i]
			if inBlockComment {
				if ch == '*' && i+1 < len(line) && line[i+1] == '/' {
					inBlockComment = false
					i++
				}
				continue
			}
			if quote != 0 {
				if ch == '\\' && quote != '`' {
					i++
					continue
				}
				if ch == quote {
					quote = 0
				}
				continue
			}
			if ch == '/' && i+1 < len(line) {
				if line[i+1] == '/' {
					break
				}
				if line[i+1] == '*' {
					inBlockComment = true
					i++
					continue
				}
			}
			if ch == '"' || ch == '\'' || ch == '`' {
				quote = ch
				continue
			}
			if ch == '{' {
				braceDepth++
				sawBrace = true
			} else if ch == '}' && braceDepth > 0 {
				braceDepth--
			}
		}
	}

	scanLineBraces(first)
	if !sawBrace && startLine+1 <= endLimit && strings.HasPrefix(strings.TrimSpace(lines[startLine+1]), "{") {
		scanLineBraces(lines[startLine+1])
		if sawBrace {
			end := startLine + 1
			for i := startLine + 2; i <= endLimit && braceDepth > 0; i++ {
				scanLineBraces(lines[i])
				end = i
			}
			out := append([]string(nil), lines[startLine:end+1]...)
			if braceDepth > 0 {
				out = append(out, "// ... (truncated)")
			}
			return strings.Join(out, "\n")
		}
	}
	if sawBrace {
		end := startLine
		for i := startLine + 1; i <= endLimit && braceDepth > 0; i++ {
			scanLineBraces(lines[i])
			end = i
		}
		out := append([]string(nil), lines[startLine:end+1]...)
		if braceDepth > 0 {
			out = append(out, "// ... (truncated)")
		}
		return strings.Join(out, "\n")
	}

	// 2. Indentation-delimited block (e.g. Python class / def).
	if strings.HasSuffix(trimmedFirst, ":") {
		baseIndent := indentColumns(first)
		end := startLine
		for i := startLine + 1; i <= endLimit; i++ {
			t := strings.TrimSpace(lines[i])
			if t == "" {
				continue
			}
			if indentColumns(lines[i]) <= baseIndent {
				break
			}
			end = i
		}
		out := append([]string(nil), lines[startLine:end+1]...)
		if end == endLimit && end+1 < len(lines) && strings.TrimSpace(lines[end+1]) != "" && indentColumns(lines[end+1]) > baseIndent {
			out = append(out, "# ... (truncated)")
		}
		return strings.Join(out, "\n")
	}

	// 3. Multi-line type aliases / unions / intersections (e.g. TS `type T =\n | A\n | B;`).
	if strings.Contains(trimmedFirst, "=") && !strings.HasSuffix(trimmedFirst, ";") {
		baseIndent := indentColumns(first)
		end := startLine
		for i := startLine + 1; i <= endLimit; i++ {
			t := strings.TrimSpace(lines[i])
			if t == "" {
				break
			}
			if indentColumns(lines[i]) > baseIndent || strings.HasPrefix(t, "|") || strings.HasPrefix(t, "&") {
				end = i
				if strings.HasSuffix(t, ";") {
					break
				}
				continue
			}
			break
		}
		return strings.Join(lines[startLine:end+1], "\n")
	}

	return first
}

func indentColumns(line string) int {
	n := 0
	for _, r := range line {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

// globalKeys win over an armed chord (when not a leader key) and an open hover
// box. Keep it in sync with the global switch in handleKeyPress (keys.go).
var globalKeys = map[string]bool{
	"ctrl+q": true, "ctrl+s": true,
	"ctrl+tab": true, "ctrl+shift+tab": true, "ctrl+pgdown": true, "ctrl+pgup": true,
	"alt+left": true, "alt+right": true, "alt+b": true, "alt+f": true,
}

func isGlobalKey(stroke string) bool { return globalKeys[stroke] }

// requestHover asks the active file's server for hover information at the
// cursor. The request runs in the returned command; the editor stays live.
func (m *Model) requestHover() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		m.noLSPForFile()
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
	seq, path := m.hoverSeq, m.buf.Path
	pos := lsp.Position{Line: m.cur.Line, Character: lsp.RuneColToUTF16(m.buf.Line(m.cur.Line), m.cur.Col)}
	ctx, cancel := m.lsp.startReq("hover", m.hoverTimeout)
	return func() tea.Msg {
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
		m.hover = &hoverBox{
			tab:       m.tab,
			version:   m.buf.Version,
			cur:       m.cur,
			baseParts: append([]lsp.HoverPart(nil), msg.parts...),
			parts:     msg.parts,
		}
	}
}
