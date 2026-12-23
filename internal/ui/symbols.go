package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/fuzzy"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	symbolTimeout = 8 * time.Second
	symbolMaxRows = 12
)

type symbolPicker struct {
	workspace bool // false = file outline (Ctrl+K o), true = workspace symbols (Ctrl+K l o)
	loading   bool
	query     []rune
	cur       int
	items     []lsp.SymbolItem
	filtered  []int // indices into items
	sel, top  int
}

type symbolsMsg struct {
	seq       int
	workspace bool
	items     []lsp.SymbolItem
	err       error
}

func (m *Model) openFileSymbols() tea.Cmd {
	if m.buf == nil {
		m.status = "no file open"
		return nil
	}
	m.focus = focusEditor
	m.hover = nil
	m.pick = nil
	m.endCompletion()
	m.endSignature()

	sp := &symbolPicker{workspace: false}
	// Populate immediately with structural fallback so the modal is responsive
	// even without an LSP (and upgrades seamlessly when LSP replies).
	sp.items = extractFallbackSymbols(m.buf)
	sp.refilter()
	m.symPick = sp

	if spec, ok := lsp.ForFile(m.buf.Path); ok {
		if c := m.lsp.clients[spec.Name]; c != nil && !c.Exited() && m.lspSynced {
			sp.loading = true
			m.symSeq++
			seq, path, parent := m.symSeq, m.buf.Path, m.lsp.ctx
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(parent, symbolTimeout)
				defer cancel()
				items, err := c.DocumentSymbols(ctx, path)
				return symbolsMsg{seq: seq, workspace: false, items: items, err: err}
			}
		}
	}
	return nil
}

func (m *Model) openWorkspaceSymbols() tea.Cmd {
	m.hover = nil
	m.pick = nil
	m.endCompletion()
	m.endSignature()

	c := m.firstReadyLSP()
	if c == nil {
		m.status = "no language server ready for workspace symbols"
		return nil
	}
	m.symPick = &symbolPicker{workspace: true, loading: true}
	return m.queryWorkspaceSymbols("")
}

func (m *Model) firstReadyLSP() *lsp.Client {
	if m.lsp == nil {
		return nil
	}
	if m.buf != nil {
		if spec, ok := lsp.ForFile(m.buf.Path); ok {
			if c := m.lsp.clients[spec.Name]; c != nil && !c.Exited() {
				return c
			}
		}
	}
	for _, c := range m.lsp.clients {
		if c != nil && !c.Exited() {
			return c
		}
	}
	return nil
}

func (m *Model) queryWorkspaceSymbols(query string) tea.Cmd {
	c := m.firstReadyLSP()
	if c == nil || m.symPick == nil {
		return nil
	}
	m.symPick.loading = true
	m.symSeq++
	seq, parent := m.symSeq, m.lsp.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, symbolTimeout)
		defer cancel()
		items, err := c.WorkspaceSymbols(ctx, query)
		return symbolsMsg{seq: seq, workspace: true, items: items, err: err}
	}
}

func (m *Model) applySymbols(msg symbolsMsg) {
	if m.symPick == nil || msg.seq != m.symSeq || m.symPick.workspace != msg.workspace {
		return
	}
	m.symPick.loading = false
	if msg.err != nil {
		if len(m.symPick.items) == 0 {
			m.status = "symbols: " + msg.err.Error()
		}
		return
	}
	if len(msg.items) > 0 || msg.workspace {
		m.symPick.items = msg.items
		m.symPick.refilter()
	}
}

func (sp *symbolPicker) refilter() {
	q := strings.TrimSpace(string(sp.query))
	sp.filtered = sp.filtered[:0]
	if q == "" {
		for i := range sp.items {
			sp.filtered = append(sp.filtered, i)
		}
	} else {
		type scored struct {
			idx   int
			score int
		}
		var matches []scored
		for i, it := range sp.items {
			cand := it.Name
			if it.Container != "" {
				cand = it.Container + "." + it.Name
			}
			if sc, _, ok := fuzzy.Match(q, cand); ok {
				matches = append(matches, scored{i, sc})
			}
		}
		// Simple insertion sort by descending score (small N).
		for i := 1; i < len(matches); i++ {
			for j := i; j > 0 && matches[j].score > matches[j-1].score; j-- {
				matches[j], matches[j-1] = matches[j-1], matches[j]
			}
		}
		for _, mc := range matches {
			sp.filtered = append(sp.filtered, mc.idx)
		}
	}
	if sp.sel >= len(sp.filtered) {
		sp.sel = max(0, len(sp.filtered)-1)
	}
	if sp.top > sp.sel {
		sp.top = sp.sel
	}
}

func (m *Model) handleSymbolPickerKey(stroke, text string) tea.Cmd {
	sp := m.symPick
	if sp == nil {
		return nil
	}
	switch stroke {
	case "esc":
		m.symPick = nil
		return nil
	case "down", "ctrl+n":
		if sp.sel < len(sp.filtered)-1 {
			sp.sel++
			if sp.sel >= sp.top+symbolMaxRows {
				sp.top = sp.sel - symbolMaxRows + 1
			}
		}
		return nil
	case "up", "ctrl+p":
		if sp.sel > 0 {
			sp.sel--
			if sp.sel < sp.top {
				sp.top = sp.sel
			}
		}
		return nil
	case "enter":
		if len(sp.filtered) == 0 {
			m.symPick = nil
			return nil
		}
		chosen := sp.items[sp.filtered[sp.sel]]
		m.symPick = nil
		m.jumpToSymbol(chosen)
		return nil
	case "backspace":
		if sp.cur > 0 {
			sp.query = append(sp.query[:sp.cur-1], sp.query[sp.cur:]...)
			sp.cur--
			sp.refilter()
			if sp.workspace {
				return m.queryWorkspaceSymbols(string(sp.query))
			}
		}
		return nil
	case "left":
		if sp.cur > 0 {
			sp.cur--
		}
		return nil
	case "right":
		if sp.cur < len(sp.query) {
			sp.cur++
		}
		return nil
	case "home":
		sp.cur = 0
		return nil
	case "end":
		sp.cur = len(sp.query)
		return nil
	default:
		if text != "" && insertable(text) {
			rs := cleanRenameText(text)
			if len(rs) > 0 {
				head := append([]rune(nil), sp.query[:sp.cur]...)
				sp.query = append(append(head, rs...), sp.query[sp.cur:]...)
				sp.cur += len(rs)
				sp.refilter()
				if sp.workspace {
					return m.queryWorkspaceSymbols(string(sp.query))
				}
			}
		}
	}
	return nil
}

func (m *Model) jumpToSymbol(it lsp.SymbolItem) {
	if m.buf != nil {
		m.pushBack(place{path: m.buf.Path, pos: m.cur})
	}
	if it.Path != "" && (m.buf == nil || !lsp.SamePath(m.buf.Path, it.Path)) {
		if err := m.OpenFile(it.Path); err != nil {
			return
		}
	}
	if m.buf == nil {
		return
	}
	line := max(0, min(it.Line, m.buf.LineCount()-1))
	col := lsp.UTF16ToRuneCol(m.buf.Line(line), max(0, it.Col))
	m.clearSelection()
	m.clearExtraCursors()
	m.cur = m.buf.Clamp(buffer.Pos{Line: line, Col: col})
	m.focus = focusEditor
	m.scrollToCursor()
}

func (m Model) overlaySymbolPicker(lines []string, w int) []string {
	sp := m.symPick
	if sp == nil || w < 24 || len(lines) < 6 {
		return lines
	}
	boxW := min(max(36, w-6), 74)
	inner := max(1, boxW-2)

	title := " Go to Symbol in File "
	if sp.workspace {
		title = " Go to Symbol in Workspace "
	}
	if sp.loading {
		title += "(loading…) "
	}
	foot := fmt.Sprintf(" %d symbols · ↑/↓ navigate · Enter jump · Esc cancel ", len(sp.filtered))

	rb := &renameBox{text: sp.query, cur: sp.cur}
	rows := []string{
		boxFill(" > "+renderRenameInputField(rb, max(8, inner-4)), inner),
		boxFill(wkDimStyle.Render(strings.Repeat("─", inner)), inner),
	}

	if len(sp.filtered) == 0 {
		msg := " No matching symbols"
		if sp.loading {
			msg = " Searching symbols…"
		}
		rows = append(rows, boxFill(wkDimStyle.Render(msg), inner))
	} else {
		vis := min(symbolMaxRows, len(sp.filtered)-sp.top)
		for i := 0; i < vis; i++ {
			idx := sp.top + i
			it := sp.items[sp.filtered[idx]]
			badge := fmt.Sprintf("%-6s", lsp.SymbolKindShort(it.Kind))
			loc := fmt.Sprintf(":%d", it.Line+1)
			if sp.workspace && it.Path != "" {
				loc = filepath.ToSlash(m.relPath(it.Path)) + loc
			} else if it.Container != "" {
				loc = it.Container + " " + loc
			}
			left := fmt.Sprintf(" %s %s", badge, it.Name)
			availLoc := max(0, inner-ansi.StringWidth(left)-2)
			locTrunc := ansi.Truncate(loc, availLoc, "…")
			gap := max(1, inner-ansi.StringWidth(left)-ansi.StringWidth(locTrunc)-1)
			if idx == sp.sel {
				full := left + strings.Repeat(" ", gap) + locTrunc + " "
				rows = append(rows, pickSelStyle.Render(padRight(ansi.Truncate(full, inner, "…"), inner)))
			} else {
				styled := " " + wkGroupStyle.Render(badge) + " " + it.Name + strings.Repeat(" ", gap) + wkDimStyle.Render(locTrunc) + " "
				rows = append(rows, boxFill(ansi.Truncate(styled, inner, "…"), inner))
			}
		}
	}
	return overlayCenteredModal(lines, w, title, foot, rows, boxW)
}

var (
	reGoFunc    = regexp.MustCompile(`^func\s+(?:\([^)]+\)\s+)?([A-Za-z_]\w*)\s*\(`)
	reGoType    = regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\s+(struct|interface|\S+)`)
	rePyDef     = regexp.MustCompile(`^\s*(?:async\s+)?(def|class)\s+([A-Za-z_]\w*)`)
	reTSDecl    = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?(function|class|interface|type|enum)\s+([A-Za-z_$][\w$]*)`)
	reRustDecl  = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(fn|struct|enum|trait|impl)\s+([A-Za-z_]\w*)`)
	reMdHeading = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*$`)
)

// extractFallbackSymbols parses top-level declarations when no LSP is ready.
func extractFallbackSymbols(b *buffer.Buffer) []lsp.SymbolItem {
	if b == nil {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(b.Path))
	var out []lsp.SymbolItem
	for i := 0; i < b.LineCount(); i++ {
		line := string(b.Line(i))
		switch ext {
		case ".md", ".markdown":
			if ms := reMdHeading.FindStringSubmatch(line); ms != nil {
				out = append(out, lsp.SymbolItem{Name: ms[1] + " " + ms[2], Kind: 15, Path: b.Path, Line: i})
			}
		case ".go":
			if ms := reGoFunc.FindStringSubmatch(line); ms != nil {
				kind := 12
				if strings.HasPrefix(line, "func (") {
					kind = 6
				}
				out = append(out, lsp.SymbolItem{Name: ms[1], Kind: kind, Path: b.Path, Line: i})
			} else if ms := reGoType.FindStringSubmatch(line); ms != nil {
				kind := 23
				if ms[2] == "interface" {
					kind = 11
				}
				out = append(out, lsp.SymbolItem{Name: ms[1], Kind: kind, Path: b.Path, Line: i})
			}
		case ".py", ".pyw":
			if ms := rePyDef.FindStringSubmatch(line); ms != nil {
				kind := 12
				if ms[1] == "class" {
					kind = 5
				}
				out = append(out, lsp.SymbolItem{Name: ms[2], Kind: kind, Path: b.Path, Line: i})
			}
		case ".rs":
			if ms := reRustDecl.FindStringSubmatch(line); ms != nil {
				kind := 12
				switch ms[1] {
				case "struct":
					kind = 23
				case "enum":
					kind = 10
				case "trait":
					kind = 11
				}
				out = append(out, lsp.SymbolItem{Name: ms[2], Kind: kind, Path: b.Path, Line: i})
			}
		default:
			if ms := reTSDecl.FindStringSubmatch(line); ms != nil {
				kind := 12
				switch ms[1] {
				case "class":
					kind = 5
				case "interface":
					kind = 11
				case "enum":
					kind = 10
				case "type":
					kind = 23
				}
				out = append(out, lsp.SymbolItem{Name: ms[2], Kind: kind, Path: b.Path, Line: i})
			}
		}
	}
	return out
}
