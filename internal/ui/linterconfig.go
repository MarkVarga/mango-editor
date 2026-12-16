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

const linterPickerMaxRows = 9

type linterPickerItem struct {
	spec        lsp.ServerSpec
	summary     string
	recommended bool
	installed   bool
	active      bool
	custom      bool
	matched     []int
	score       int
}

type linterPickerModal struct {
	ext      string
	related  []string
	applyAll bool
	catalog  []linterPickerItem
	query    []rune
	cur      int
	shown    []linterPickerItem
	sel      int
	top      int
}

// loadCustomLinters applies persisted CustomLinters from config.Config to the LSP registry.
func loadCustomLinters(cfg config.Config) {
	if len(cfg.CustomLinters) == 0 {
		lsp.SetCustomLinters(nil)
		return
	}
	m := make(map[string]lsp.ServerSpec, len(cfg.CustomLinters))
	for ext, c := range cfg.CustomLinters {
		m[ext] = lsp.ServerSpec{
			Name:       c.Name,
			Command:    c.Command,
			Args:       append([]string(nil), c.Args...),
			LanguageID: c.LanguageID,
			Mason:      c.Mason,
		}
	}
	lsp.SetCustomLinters(m)
}

func (m *Model) openLinterPicker() {
	if m.buf == nil {
		m.status = "no file open"
		return
	}
	ext := strings.ToLower(filepath.Ext(m.buf.Path))
	if ext == "" {
		m.status = "file has no extension to bind a linter"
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
	m.lspCfg = nil
	m.fmtPick = nil
	m.projectPick = nil
	m.themePick = nil
	m.diagMode = false
	m.diagPop = nil
	m.diagList = nil
	m.endCompletion()
	m.endSignature()
	m.awaitingPaste = false

	activeSpec, hasActive := lsp.LinterForExt(ext)
	entries := lsp.LinterCatalog()
	cat := make([]linterPickerItem, 0, len(entries)+1)
	cat = append(cat, linterPickerItem{
		spec:      lsp.ServerSpec{Name: "None (disable)", Command: "none"},
		summary:   "Disable auxiliary linter",
		installed: true,
		active:    !hasActive,
	})
	for _, e := range entries {
		rec := slices.Contains(e.Extensions, ext)
		installed := false
		if m.lsp != nil {
			if _, err := m.lsp.find(e.Spec); err == nil {
				installed = true
			}
		}
		active := hasActive && strings.EqualFold(activeSpec.Command, e.Spec.Command) && activeSpec.Name == e.Spec.Name
		cat = append(cat, linterPickerItem{
			spec:        e.Spec,
			summary:     e.Summary,
			recommended: rec,
			installed:   installed,
			active:      active,
		})
	}
	slices.SortStableFunc(cat, func(a, b linterPickerItem) int {
		if a.recommended != b.recommended {
			if a.recommended {
				return -1
			}
			return 1
		}
		if a.active != b.active {
			if a.active {
				return -1
			}
			return 1
		}
		return 0
	})

	rel := relatedExtensions(ext)
	modal := &linterPickerModal{
		ext:      ext,
		related:  rel,
		applyAll: len(rel) > 1,
		catalog:  cat,
	}
	modal.refilter()
	m.lintPick = modal
}

func (lp *linterPickerModal) refilter() {
	raw := strings.TrimSpace(string(lp.query))
	if raw == "" {
		lp.shown = append([]linterPickerItem(nil), lp.catalog...)
		lp.sel = 0
		lp.top = 0
		return
	}

	var matches []linterPickerItem
	for _, item := range lp.catalog {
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
	slices.SortStableFunc(matches, func(a, b linterPickerItem) int {
		return cmp.Compare(b.score, a.score)
	})

	fields := strings.Fields(raw)
	if len(fields) > 0 {
		matches = append(matches, linterPickerItem{
			spec: lsp.ServerSpec{
				Name:    filepath.Base(fields[0]),
				Command: fields[0],
				Args:    fields[1:],
			},
			summary: "custom LSP linter command",
			custom:  true,
		})
	}

	lp.shown = matches
	lp.sel = 0
	lp.top = 0
}

func (m *Model) handleLinterPickerKey(stroke, text string) tea.Cmd {
	lp := m.lintPick
	if lp == nil {
		return nil
	}
	n := len(lp.shown)
	switch stroke {
	case "esc":
		m.lintPick = nil
		return nil
	case "ctrl+a":
		if len(lp.related) > 1 {
			lp.applyAll = !lp.applyAll
		}
	case "enter":
		if n == 0 || lp.sel < 0 || lp.sel >= n {
			m.lintPick = nil
			return nil
		}
		chosen := lp.shown[lp.sel]
		exts := pickerTargetExts(lp.ext, lp.related, lp.applyAll)
		m.lintPick = nil
		return m.applyLinterConfig(exts, chosen.spec)
	case "down", "tab", "ctrl+n":
		if n > 0 {
			lp.sel = (lp.sel + 1) % n
		}
	case "up", "shift+tab", "ctrl+p":
		if n > 0 {
			lp.sel = (lp.sel - 1 + n) % n
		}
	case "pgdown":
		if n > 0 {
			lp.sel = min(n-1, lp.sel+linterPickerMaxRows)
		}
	case "pgup":
		if n > 0 {
			lp.sel = max(0, lp.sel-linterPickerMaxRows)
		}
	case "left":
		if lp.cur > 0 {
			lp.cur--
		}
	case "right":
		if lp.cur < len(lp.query) {
			lp.cur++
		}
	case "home":
		lp.cur = 0
	case "end":
		lp.cur = len(lp.query)
	case "ctrl+u":
		if len(lp.query) > 0 {
			lp.query = nil
			lp.cur = 0
			lp.refilter()
		}
	case "backspace":
		if lp.cur > 0 {
			lp.query = append(lp.query[:lp.cur-1], lp.query[lp.cur:]...)
			lp.cur--
			lp.refilter()
		}
	case "delete":
		if lp.cur < len(lp.query) {
			lp.query = append(lp.query[:lp.cur], lp.query[lp.cur+1:]...)
			lp.refilter()
		}
	default:
		if insertable(text) {
			rs := []rune(text)
			out := make([]rune, 0, len(lp.query)+len(rs))
			out = append(out, lp.query[:lp.cur]...)
			out = append(out, rs...)
			out = append(out, lp.query[lp.cur:]...)
			lp.query = out
			lp.cur += len(rs)
			lp.refilter()
		}
	}
	if lp.sel < lp.top {
		lp.top = lp.sel
	}
	if lp.sel >= lp.top+linterPickerMaxRows {
		lp.top = lp.sel - linterPickerMaxRows + 1
	}
	return nil
}

func (m *Model) applyLinterConfig(exts []string, spec lsp.ServerSpec) tea.Cmd {
	if len(exts) == 0 {
		return nil
	}
	label := pickerScopeLabel(exts)
	isNone := strings.EqualFold(spec.Command, "none")

	prevByExt := make(map[string]lsp.ServerSpec, len(exts))
	for _, ext := range exts {
		if prev, ok := lsp.LinterForExt(ext); ok {
			prevByExt[ext] = prev
		}
	}

	if m.cfg.CustomLinters == nil {
		m.cfg.CustomLinters = map[string]config.LinterConfig{}
	}
	cfg, _ := config.Load()

	for _, ext := range exts {
		_, hasDefault := lsp.DefaultLinterForExt(ext)
		if isNone {
			if hasDefault {
				noneCfg := config.LinterConfig{Name: "None", Command: "none"}
				m.cfg.CustomLinters[ext] = noneCfg
				if cfg.CustomLinters == nil {
					cfg.CustomLinters = map[string]config.LinterConfig{}
				}
				cfg.CustomLinters[ext] = noneCfg
				lsp.SetCustomLinter(ext, lsp.ServerSpec{Name: "None", Command: "none"})
			} else {
				delete(m.cfg.CustomLinters, ext)
				delete(cfg.CustomLinters, ext)
				lsp.ClearCustomLinter(ext)
			}
			continue
		}
		lc := config.LinterConfig{
			Name:       spec.Name,
			Command:    spec.Command,
			Args:       append([]string(nil), spec.Args...),
			LanguageID: spec.LanguageID,
			Mason:      spec.Mason,
		}
		m.cfg.CustomLinters[ext] = lc
		if cfg.CustomLinters == nil {
			cfg.CustomLinters = map[string]config.LinterConfig{}
		}
		cfg.CustomLinters[ext] = lc
		lsp.SetCustomLinter(ext, spec)
	}
	_ = config.Save(cfg)

	if m.lsp == nil {
		if isNone {
			m.status = fmt.Sprintf("linter for %s disabled", label)
		} else {
			m.status = fmt.Sprintf("linter for %s set to %s", label, spec.Name)
		}
		return nil
	}

	// Clean up previous linter state & diagnostics on matching open tabs.
	for _, t := range m.tabs {
		tabExt := strings.ToLower(filepath.Ext(t.buf.Path))
		prevLinter, hadPrev := prevByExt[tabExt]
		if !hadPrev || (!isNone && prevLinter.Name == spec.Name) {
			continue
		}
		closed := false
		if t.auxSynced != nil {
			if _, ok := t.auxSynced[prevLinter.Name]; ok {
				delete(t.auxSynced, prevLinter.Name)
				closed = true
			}
		}
		if !closed && t.lspSynced {
			specs := lsp.ServersForFile(t.buf.Path)
			if len(specs) == 0 || specs[0].Name != prevLinter.Name {
				t.lspSynced = false
				t.lspVersion = 0
				closed = true
			}
		}
		if closed {
			if c := m.lsp.clients[prevLinter.Name]; c != nil && !c.Exited() {
				c.DidClose(t.buf.Path)
			}
		}
		m.lsp.clearServerDiagnostics(prevLinter.Name, t.bufKey)
	}

	if isNone {
		m.status = fmt.Sprintf("linter for %s disabled", label)
		return nil
	}

	// Reset sync state on matching tabs so syncLSP opens them on the new linter.
	for _, t := range m.tabs {
		if !extInSlice(exts, filepath.Ext(t.buf.Path)) {
			continue
		}
		if t.auxSynced != nil {
			delete(t.auxSynced, spec.Name)
		}
		specs := lsp.ServersForFile(t.buf.Path)
		if len(specs) > 0 && specs[0].Name == spec.Name {
			t.lspSynced = false
			t.lspVersion = 0
		}
	}
	delete(m.lsp.failures, spec.Name)

	// If already running, syncLSP will immediately send didOpen on this Update.
	if c := m.lsp.clients[spec.Name]; c != nil && !c.Exited() {
		m.status = fmt.Sprintf("linter for %s set to %s", label, spec.Name)
		return nil
	}
	delete(m.lsp.state, spec.Name)

	if exe, err := m.lsp.find(spec); err == nil {
		m.lsp.state[spec.Name] = "starting"
		m.status = fmt.Sprintf("linter for %s set to %s — starting...", label, spec.Name)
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
	m.status = fmt.Sprintf("linter for %s set to %s (%s)", label, spec.Name, hint)
	return nil
}

func (m Model) overlayLinterPicker(lines []string, w int) []string {
	lp := m.lintPick
	if lp == nil || w < 20 || len(lines) < 7 {
		return lines
	}
	inner := max(18, min(68, w-2))
	title := fmt.Sprintf(" Select Linter for %s ", lp.ext)
	foot := " ↑/↓ · Type linter or command · Enter select/install · Esc "
	if len(lp.related) > 1 {
		foot = " ↑/↓ · Ctrl+A scope · Enter select/install · Esc "
	}

	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}

	hintText := " Pick a linter for " + lp.ext + " or type a custom LSP linter command:"
	if len(lp.related) > 1 {
		hintText = pickerScopeHint(lp.ext, lp.related, lp.applyAll)
	}
	hint := wkDimStyle.Render(hintText)
	box = append(box, pickBoxStyle.Render("│")+boxFill(hint, inner)+pickBoxStyle.Render("│"))

	fieldW := max(1, inner-3)
	inputRow := findLabelStyle.Render("> ") + renderFindField(lp.query, lp.cur, false, true, fieldW)
	box = append(box,
		pickBoxStyle.Render("│")+boxFill(" "+inputRow, inner)+pickBoxStyle.Render("│"),
		pickBoxStyle.Render("├"+strings.Repeat("─", inner)+"┤"),
	)

	maxListRows := min(linterPickerMaxRows, max(1, len(lines)-5))
	if len(lp.shown) == 0 {
		empty := wkDimStyle.Render("  Type a custom command (e.g. ruff server)")
		box = append(box, pickBoxStyle.Render("│")+boxFill(empty, inner)+pickBoxStyle.Render("│"))
	} else {
		rows := min(len(lp.shown), maxListRows)
		top := max(0, min(lp.top, len(lp.shown)-rows))
		for i := 0; i < rows; i++ {
			idx := top + i
			it := lp.shown[idx]
			sel := idx == lp.sel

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
			case it.active:
				tag = "[active]"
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
				if it.active || it.installed {
					right = statusLspReadyStyle.Render(tag)
				} else if it.spec.Mason != "" && m.lsp != nil && m.lsp.installer != nil {
					right = wkKeyStyle.Render(tag)
				} else {
					right = wkDimStyle.Render(tag)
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
