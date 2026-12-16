package ui

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/fuzzy"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const lspConfigMaxRows = 9

type lspConfigItem struct {
	spec        lsp.ServerSpec
	summary     string
	recommended bool
	installed   bool
	custom      bool
	matched     []int
	score       int
}

var extensionGroups = [][]string{
	{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"},
	{".py", ".pyw"},
	{".c", ".h", ".cpp", ".cc", ".hpp"},
	{".css", ".scss", ".less"},
	{".html", ".htm"},
	{".yaml", ".yml"},
	{".sh", ".bash", ".zsh"},
	{".json", ".jsonc"},
	{".md", ".markdown"},
	{".tf", ".tfvars"},
	{".kt", ".kts"},
	{".graphql", ".gql"},
}

// relatedExtensions returns the language-family extensions for ext (with ext
// preserved in the group), or []string{ext} if ext is standalone.
func relatedExtensions(ext string) []string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	for _, g := range extensionGroups {
		if slices.Contains(g, ext) {
			return append([]string(nil), g...)
		}
	}
	return []string{ext}
}

func pickerTargetExts(ext string, related []string, applyAll bool) []string {
	if applyAll && len(related) > 1 {
		return related
	}
	return []string{ext}
}

func pickerScopeLabel(exts []string) string {
	if len(exts) <= 1 {
		if len(exts) == 1 {
			return exts[0]
		}
		return ""
	}
	return fmt.Sprintf("%s (+%d related)", exts[0], len(exts)-1)
}

func pickerScopeHint(ext string, related []string, applyAll bool) string {
	if applyAll {
		return fmt.Sprintf(" Scope: %s  (Ctrl+A: %s only)", strings.Join(related, " "), ext)
	}
	return fmt.Sprintf(" Scope: %s only  (Ctrl+A: all %d related)", ext, len(related))
}

func extInSlice(exts []string, ext string) bool {
	for _, e := range exts {
		if strings.EqualFold(e, ext) {
			return true
		}
	}
	return false
}

type lspConfigModal struct {
	ext      string   // lower-case file extension, e.g. ".zig"
	related  []string // related language-family extensions (includes ext)
	applyAll bool     // true = apply to all related extensions; toggle with Ctrl+A
	catalog  []lspConfigItem
	query    []rune
	cur      int
	shown    []lspConfigItem
	sel      int
	top      int
}

// loadCustomLSPs applies persisted CustomLSPs from config.Config to the LSP registry.
func loadCustomLSPs(cfg config.Config) {
	if len(cfg.CustomLSPs) == 0 {
		return
	}
	m := make(map[string]lsp.ServerSpec, len(cfg.CustomLSPs))
	for ext, c := range cfg.CustomLSPs {
		m[ext] = lsp.ServerSpec{
			Name:       c.Name,
			Command:    c.Command,
			Args:       append([]string(nil), c.Args...),
			LanguageID: c.LanguageID,
			Mason:      c.Mason,
		}
	}
	lsp.SetCustomServers(m)
}

// noLSPForFile sets the standard status message and prompts the user to
// configure or install a language server for the active file's extension.
func (m *Model) noLSPForFile() {
	m.status = "no language server for this file"
	m.openLSPConfigModal()
}

func (m *Model) openLSPConfigModal() {
	if m.buf == nil {
		m.status = "no file open"
		return
	}
	ext := strings.ToLower(filepath.Ext(m.buf.Path))
	if ext == "" {
		return
	}
	m.hover = nil
	m.pick = nil
	m.actions = nil
	m.rename = nil
	m.find = nil
	m.quick = nil
	m.search = nil
	m.tabPick = nil
	m.fmtPick = nil
	m.lintPick = nil
	m.projectPick = nil
	m.themePick = nil
	m.diagMode = false
	m.diagPop = nil
	m.diagList = nil
	m.endCompletion()
	m.endSignature()
	m.awaitingPaste = false

	entries := lsp.ServerCatalog()
	cat := make([]lspConfigItem, 0, len(entries))
	for _, e := range entries {
		rec := slices.Contains(e.Extensions, ext)
		installed := false
		if m.lsp != nil {
			if _, err := m.lsp.find(e.Spec); err == nil {
				installed = true
			}
		}
		cat = append(cat, lspConfigItem{
			spec:        e.Spec,
			summary:     e.Summary,
			recommended: rec,
			installed:   installed,
		})
	}
	// Put recommended servers for this extension first.
	slices.SortStableFunc(cat, func(a, b lspConfigItem) int {
		if a.recommended != b.recommended {
			if a.recommended {
				return -1
			}
			return 1
		}
		return 0
	})

	rel := relatedExtensions(ext)
	modal := &lspConfigModal{
		ext:      ext,
		related:  rel,
		applyAll: len(rel) > 1,
		catalog:  cat,
	}
	modal.refilter()
	m.lspCfg = modal
}

func (lc *lspConfigModal) refilter() {
	raw := strings.TrimSpace(string(lc.query))
	if raw == "" {
		lc.shown = append([]lspConfigItem(nil), lc.catalog...)
		lc.sel = 0
		lc.top = 0
		return
	}

	var matches []lspConfigItem
	for _, item := range lc.catalog {
		nScore, nIdx, nOK := fuzzy.Match(raw, item.spec.Name)
		sScore, _, sOK := fuzzy.Match(raw, item.summary)
		if !nOK && !sOK {
			continue
		}
		it := item
		if nOK && (!sOK || nScore+8 >= sScore) {
			it.score = nScore + 8
			it.matched = nIdx
		} else {
			it.score = sScore
		}
		if it.recommended {
			it.score += 20
		}
		matches = append(matches, it)
	}
	slices.SortStableFunc(matches, func(a, b lspConfigItem) int {
		return cmp.Compare(b.score, a.score)
	})

	// Always offer the typed text as a custom LSP command (e.g. "my-lsp --stdio").
	fields := strings.Fields(raw)
	if len(fields) > 0 {
		cmdSpec := lsp.ServerSpec{
			Name:       filepath.Base(fields[0]),
			Command:    fields[0],
			Args:       fields[1:],
			LanguageID: strings.TrimPrefix(lc.ext, "."),
		}
		matches = append(matches, lspConfigItem{
			spec:    cmdSpec,
			summary: "custom command: " + raw,
			custom:  true,
		})
	}

	lc.shown = matches
	lc.sel = 0
	lc.top = 0
}

func (m *Model) handleLSPConfigKey(stroke, text string) tea.Cmd {
	lc := m.lspCfg
	if lc == nil {
		return nil
	}
	n := len(lc.shown)
	switch stroke {
	case "esc":
		m.lspCfg = nil
		return nil
	case "ctrl+a":
		if len(lc.related) > 1 {
			lc.applyAll = !lc.applyAll
		}
	case "enter":
		if n == 0 || lc.sel < 0 || lc.sel >= n {
			m.lspCfg = nil
			return nil
		}
		chosen := lc.shown[lc.sel]
		exts := pickerTargetExts(lc.ext, lc.related, lc.applyAll)
		m.lspCfg = nil
		return m.applyLSPConfig(exts, chosen.spec)
	case "down", "tab", "ctrl+n":
		if n > 0 {
			lc.sel = (lc.sel + 1) % n
		}
	case "up", "shift+tab", "ctrl+p":
		if n > 0 {
			lc.sel = (lc.sel - 1 + n) % n
		}
	case "pgdown":
		if n > 0 {
			lc.sel = min(n-1, lc.sel+lspConfigMaxRows)
		}
	case "pgup":
		if n > 0 {
			lc.sel = max(0, lc.sel-lspConfigMaxRows)
		}
	case "left":
		if lc.cur > 0 {
			lc.cur--
		}
	case "right":
		if lc.cur < len(lc.query) {
			lc.cur++
		}
	case "home":
		lc.cur = 0
	case "end":
		lc.cur = len(lc.query)
	case "ctrl+u":
		if len(lc.query) > 0 {
			lc.query = nil
			lc.cur = 0
			lc.refilter()
		}
	case "backspace":
		if lc.cur > 0 {
			lc.query = append(lc.query[:lc.cur-1], lc.query[lc.cur:]...)
			lc.cur--
			lc.refilter()
		}
	case "delete":
		if lc.cur < len(lc.query) {
			lc.query = append(lc.query[:lc.cur], lc.query[lc.cur+1:]...)
			lc.refilter()
		}
	default:
		if insertable(text) {
			rs := []rune(text)
			out := make([]rune, 0, len(lc.query)+len(rs))
			out = append(out, lc.query[:lc.cur]...)
			out = append(out, rs...)
			out = append(out, lc.query[lc.cur:]...)
			lc.query = out
			lc.cur += len(rs)
			lc.refilter()
		}
	}
	if lc.sel < lc.top {
		lc.top = lc.sel
	}
	if lc.sel >= lc.top+lspConfigMaxRows {
		lc.top = lc.sel - lspConfigMaxRows + 1
	}
	return nil
}

func (m *Model) applyLSPConfig(exts []string, spec lsp.ServerSpec) tea.Cmd {
	if len(exts) == 0 {
		return nil
	}
	label := pickerScopeLabel(exts)

	// Persist mapping to user config.json for all target extensions.
	cfg, _ := config.Load()
	if cfg.CustomLSPs == nil {
		cfg.CustomLSPs = map[string]config.LSPServerConfig{}
	}
	if m.cfg.CustomLSPs == nil {
		m.cfg.CustomLSPs = map[string]config.LSPServerConfig{}
	}
	for _, ext := range exts {
		s := spec
		if len(exts) > 1 || s.LanguageID == "" {
			s.LanguageID = lsp.LanguageIDForExt(ext)
		}
		lsp.SetCustomServer(ext, s)
		entry := config.LSPServerConfig{
			Name:       s.Name,
			Command:    s.Command,
			Args:       append([]string(nil), s.Args...),
			LanguageID: s.LanguageID,
			Mason:      s.Mason,
		}
		m.cfg.CustomLSPs[ext] = entry
		cfg.CustomLSPs[ext] = entry
	}
	_ = config.Save(cfg)

	if m.lsp == nil {
		m.status = fmt.Sprintf("configured %s for %s", spec.Name, label)
		return nil
	}

	// Reset sync state on matching tabs so syncLSP opens them on the new server.
	for _, t := range m.tabs {
		if extInSlice(exts, filepath.Ext(t.buf.Path)) {
			t.lspSynced = false
			t.lspVersion = 0
		}
	}
	delete(m.lsp.failures, spec.Name)

	// If already running, syncLSP will immediately send didOpen on this Update.
	if c := m.lsp.clients[spec.Name]; c != nil && !c.Exited() {
		m.status = fmt.Sprintf("configured %s for %s", spec.Name, label)
		return nil
	}
	delete(m.lsp.state, spec.Name)

	if exe, err := m.lsp.find(spec); err == nil {
		m.lsp.state[spec.Name] = "starting"
		m.status = fmt.Sprintf("configured %s for %s — starting...", spec.Name, label)
		return m.lsp.startServer(spec, exe)
	}
	if m.lsp.installer != nil && spec.Mason != "" {
		m.status = fmt.Sprintf("installing %s for %s...", spec.Name, label)
		return m.lsp.installServer(spec)
	}
	hint := spec.InstallHint
	if hint == "" {
		hint = spec.Command + " not found on PATH"
	}
	m.lsp.state[spec.Name] = "not installed: " + hint
	m.status = fmt.Sprintf("configured %s for %s (%s)", spec.Name, label, hint)
	return nil
}

func (m Model) overlayLSPConfig(lines []string, w int) []string {
	lc := m.lspCfg
	if lc == nil || w < 20 || len(lines) < 7 {
		return lines
	}
	inner := max(18, min(68, w-2))
	title := fmt.Sprintf(" Configure LSP for %s ", lc.ext)
	foot := " ↑/↓ · Type server or command · Enter select/install · Esc "
	if len(lc.related) > 1 {
		foot = " ↑/↓ · Ctrl+A scope · Enter select/install · Esc "
	}

	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}

	hintText := " Pick a server to use/install, or type a custom LSP command:"
	if len(lc.related) > 1 {
		hintText = pickerScopeHint(lc.ext, lc.related, lc.applyAll)
	}
	hint := wkDimStyle.Render(hintText)
	box = append(box, pickBoxStyle.Render("│")+boxFill(hint, inner)+pickBoxStyle.Render("│"))

	fieldW := max(1, inner-3)
	inputRow := findLabelStyle.Render("> ") + renderFindField(lc.query, lc.cur, false, true, fieldW)
	box = append(box,
		pickBoxStyle.Render("│")+boxFill(" "+inputRow, inner)+pickBoxStyle.Render("│"),
		pickBoxStyle.Render("├"+strings.Repeat("─", inner)+"┤"),
	)

	maxListRows := min(lspConfigMaxRows, max(1, len(lines)-5))
	if len(lc.shown) == 0 {
		empty := wkDimStyle.Render("  Type a custom command (e.g. my-lsp --stdio)")
		box = append(box, pickBoxStyle.Render("│")+boxFill(empty, inner)+pickBoxStyle.Render("│"))
	} else {
		rows := min(len(lc.shown), maxListRows)
		top := max(0, min(lc.top, len(lc.shown)-rows))
		for i := 0; i < rows; i++ {
			idx := top + i
			it := lc.shown[idx]
			sel := idx == lc.sel

			prefix := "  "
			if sel {
				prefix = "▶ "
			}
			label := it.spec.Name
			if it.custom {
				label = "Use custom: " + it.spec.Command
				if len(it.spec.Args) > 0 {
					label += " " + strings.Join(it.spec.Args, " ")
				}
			} else if len(it.matched) > 0 {
				label = renderMatchedPath(it.spec.Name, it.matched, sel)
			}

			var tag string
			switch {
			case it.custom:
				tag = "[custom]"
			case it.installed:
				tag = "[installed]"
			case it.spec.Mason != "" && m.lsp != nil && m.lsp.installer != nil:
				tag = "[install]"
			default:
				tag = "[manual]"
			}
			if it.recommended && !it.custom {
				tag = "★ " + tag
			}

			left := prefix + label
			if !it.custom && it.summary != "" {
				if sel {
					left += "  " + it.summary
				} else {
					left += "  " + wkDimStyle.Render(it.summary)
				}
			}
			right := tag
			if !sel {
				if it.installed {
					right = statusLspReadyStyle.Render(tag)
				} else {
					right = wkKeyStyle.Render(tag)
				}
			}
			gap := max(2, inner-ansi.StringWidth(left)-ansi.StringWidth(tag)-1)
			row := ansi.Truncate(left+strings.Repeat(" ", gap)+right+" ", inner, "…")
			row += strings.Repeat(" ", max(0, inner-ansi.StringWidth(row)))
			if sel {
				row = pickSelStyle.Render(row)
			} else {
				row = boxFill(row, inner)
			}
			box = append(box, pickBoxStyle.Render("│")+row+pickBoxStyle.Render("│"))
		}
	}

	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))

	bw := ansi.StringWidth(box[0])
	col := max(0, (w-bw)/2)
	startRow := max(0, (len(lines)-len(box))/2)
	out := append([]string(nil), lines...)
	for i, b := range box {
		r := startRow + i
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
