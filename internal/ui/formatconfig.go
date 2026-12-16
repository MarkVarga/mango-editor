package ui

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/fuzzy"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/proc"
)

const formatPickerMaxRows = 9

type formatterCatalogEntry struct {
	cfg        config.FormatterConfig
	extensions []string
	summary    string
}

func formatterCatalog() []formatterCatalogEntry {
	return []formatterCatalogEntry{
		{cfg: config.FormatterConfig{Name: "LSP (default)", Command: "lsp"}, summary: "Active language server"},
		{cfg: config.FormatterConfig{Name: "ruff", Command: "ruff", Args: []string{"format", "--stdin-filename", "{file}", "-"}, Mason: "ruff"}, extensions: []string{".py", ".pyw"}, summary: "Python (Ruff)"},
		{cfg: config.FormatterConfig{Name: "black", Command: "black", Args: []string{"-"}, Mason: "black"}, extensions: []string{".py", ".pyw"}, summary: "Python (Black)"},
		{cfg: config.FormatterConfig{Name: "prettier", Command: "prettier", Args: []string{"--stdin-filepath", "{file}"}, Mason: "prettier"}, extensions: []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".json", ".jsonc", ".css", ".scss", ".less", ".html", ".htm", ".yaml", ".yml", ".md", ".markdown", ".vue", ".svelte", ".graphql"}, summary: "JS / TS / Web / JSON / MD"},
		{cfg: config.FormatterConfig{Name: "biome", Command: "biome", Args: []string{"format", "--stdin-file-path", "{file}"}, Mason: "biome"}, extensions: []string{".ts", ".tsx", ".js", ".jsx", ".json", ".jsonc", ".css"}, summary: "JS / TS / JSON / CSS"},
		{cfg: config.FormatterConfig{Name: "gofmt", Command: "gofmt"}, extensions: []string{".go"}, summary: "Go"},
		{cfg: config.FormatterConfig{Name: "goimports", Command: "goimports", Mason: "goimports"}, extensions: []string{".go"}, summary: "Go (with imports)"},
		{cfg: config.FormatterConfig{Name: "rustfmt", Command: "rustfmt", Args: []string{"--edition", "2021"}}, extensions: []string{".rs"}, summary: "Rust"},
		{cfg: config.FormatterConfig{Name: "clang-format", Command: "clang-format", Args: []string{"--assume-filename={file}"}, Mason: "clang-format"}, extensions: []string{".c", ".h", ".cpp", ".cc", ".hpp"}, summary: "C / C++"},
		{cfg: config.FormatterConfig{Name: "shfmt", Command: "shfmt", Args: []string{"-"}, Mason: "shfmt"}, extensions: []string{".sh", ".bash", ".zsh"}, summary: "Shell"},
		{cfg: config.FormatterConfig{Name: "stylua", Command: "stylua", Args: []string{"-"}, Mason: "stylua"}, extensions: []string{".lua"}, summary: "Lua"},
		{cfg: config.FormatterConfig{Name: "taplo", Command: "taplo", Args: []string{"fmt", "-"}, Mason: "taplo"}, extensions: []string{".toml"}, summary: "TOML"},
		{cfg: config.FormatterConfig{Name: "jq", Command: "jq", Args: []string{"."}, Mason: "jq"}, extensions: []string{".json"}, summary: "JSON"},
		{cfg: config.FormatterConfig{Name: "zig fmt", Command: "zig", Args: []string{"fmt", "--stdin"}}, extensions: []string{".zig"}, summary: "Zig"},
		{cfg: config.FormatterConfig{Name: "terraform fmt", Command: "terraform", Args: []string{"fmt", "-"}}, extensions: []string{".tf", ".tfvars"}, summary: "Terraform"},
	}
}

type formatterInstalledMsg struct {
	fc  config.FormatterConfig
	exe string
	err error
}

// findFormatter resolves a formatter executable on PATH first, then in Mango's
// Mason-managed server directory (~/.cache/mango/servers/<mason>/...).
func (m Model) findFormatter(fc config.FormatterConfig) (string, bool) {
	if fc.Command == "" {
		return "", false
	}
	if exe, err := exec.LookPath(fc.Command); err == nil {
		return exe, true
	}
	if m.lsp != nil && m.lsp.installer != nil && fc.Mason != "" {
		if exe, ok := m.lsp.installer.Installed(fc.Mason); ok {
			return exe, true
		}
	}
	return "", false
}

func (m *Model) installFormatterCmd(fc config.FormatterConfig) tea.Cmd {
	if m.lsp == nil || m.lsp.installer == nil || fc.Mason == "" {
		return nil
	}
	spec := lsp.ServerSpec{
		Name:    fc.Name,
		Command: fc.Command,
		Mason:   fc.Mason,
	}
	lm := m.lsp
	lm.starting.Add(1)
	return func() tea.Msg {
		defer lm.starting.Done()
		exe, err := lm.installer.Install(lm.ctx, spec)
		return formatterInstalledMsg{fc: fc, exe: exe, err: err}
	}
}

type formatPickerItem struct {
	cfg         config.FormatterConfig
	summary     string
	recommended bool
	installed   bool
	active      bool
	custom      bool
	matched     []int
	score       int
}

type formatPickerModal struct {
	ext      string
	related  []string
	applyAll bool
	catalog  []formatPickerItem
	query    []rune
	cur      int
	shown    []formatPickerItem
	sel      int
	top      int
}

func (m *Model) openFormatPicker() {
	if m.buf == nil {
		m.status = "no file open"
		return
	}
	ext := strings.ToLower(filepath.Ext(m.buf.Path))
	if ext == "" {
		m.status = "file has no extension to bind a formatter"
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
	m.lintPick = nil
	m.projectPick = nil
	m.themePick = nil
	m.diagMode = false
	m.diagPop = nil
	m.diagList = nil
	m.endCompletion()
	m.endSignature()
	m.awaitingPaste = false

	current, hasCurrent := m.cfg.CustomFormatters[ext]
	entries := formatterCatalog()
	cat := make([]formatPickerItem, 0, len(entries))
	for _, e := range entries {
		isLSP := strings.EqualFold(e.cfg.Command, "lsp")
		rec := slices.Contains(e.extensions, ext)
		installed := isLSP
		if !isLSP {
			_, installed = m.findFormatter(e.cfg)
		}
		active := false
		if hasCurrent {
			active = strings.EqualFold(current.Command, e.cfg.Command) && current.Name == e.cfg.Name
		} else if isLSP {
			active = true
		}
		cat = append(cat, formatPickerItem{
			cfg:         e.cfg,
			summary:     e.summary,
			recommended: rec,
			installed:   installed,
			active:      active,
		})
	}
	slices.SortStableFunc(cat, func(a, b formatPickerItem) int {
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
	modal := &formatPickerModal{
		ext:      ext,
		related:  rel,
		applyAll: len(rel) > 1,
		catalog:  cat,
	}
	modal.refilter()
	m.fmtPick = modal
}

func (fp *formatPickerModal) refilter() {
	raw := strings.TrimSpace(string(fp.query))
	if raw == "" {
		fp.shown = append([]formatPickerItem(nil), fp.catalog...)
		fp.sel = 0
		fp.top = 0
		return
	}

	var matches []formatPickerItem
	for _, item := range fp.catalog {
		nScore, nIdx, nOK := fuzzy.Match(raw, item.cfg.Name)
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
	slices.SortStableFunc(matches, func(a, b formatPickerItem) int {
		return cmp.Compare(b.score, a.score)
	})

	fields := strings.Fields(raw)
	if len(fields) > 0 {
		matches = append(matches, formatPickerItem{
			cfg: config.FormatterConfig{
				Name:    filepath.Base(fields[0]),
				Command: fields[0],
				Args:    fields[1:],
			},
			summary: "custom stdin→stdout command",
			custom:  true,
		})
	}

	fp.shown = matches
	fp.sel = 0
	fp.top = 0
}

func (m *Model) handleFormatPickerKey(stroke, text string) tea.Cmd {
	fp := m.fmtPick
	if fp == nil {
		return nil
	}
	n := len(fp.shown)
	switch stroke {
	case "esc":
		m.fmtPick = nil
		return nil
	case "ctrl+a":
		if len(fp.related) > 1 {
			fp.applyAll = !fp.applyAll
		}
	case "enter":
		if n == 0 || fp.sel < 0 || fp.sel >= n {
			m.fmtPick = nil
			return nil
		}
		chosen := fp.shown[fp.sel]
		exts := pickerTargetExts(fp.ext, fp.related, fp.applyAll)
		m.fmtPick = nil
		return m.applyFormatConfig(exts, chosen.cfg)
	case "down", "tab", "ctrl+n":
		if n > 0 {
			fp.sel = (fp.sel + 1) % n
		}
	case "up", "shift+tab", "ctrl+p":
		if n > 0 {
			fp.sel = (fp.sel - 1 + n) % n
		}
	case "pgdown":
		if n > 0 {
			fp.sel = min(n-1, fp.sel+formatPickerMaxRows)
		}
	case "pgup":
		if n > 0 {
			fp.sel = max(0, fp.sel-formatPickerMaxRows)
		}
	case "left":
		if fp.cur > 0 {
			fp.cur--
		}
	case "right":
		if fp.cur < len(fp.query) {
			fp.cur++
		}
	case "home":
		fp.cur = 0
	case "end":
		fp.cur = len(fp.query)
	case "ctrl+u":
		if len(fp.query) > 0 {
			fp.query = nil
			fp.cur = 0
			fp.refilter()
		}
	case "backspace":
		if fp.cur > 0 {
			fp.query = append(fp.query[:fp.cur-1], fp.query[fp.cur:]...)
			fp.cur--
			fp.refilter()
		}
	case "delete":
		if fp.cur < len(fp.query) {
			fp.query = append(fp.query[:fp.cur], fp.query[fp.cur+1:]...)
			fp.refilter()
		}
	default:
		if insertable(text) {
			rs := []rune(text)
			out := make([]rune, 0, len(fp.query)+len(rs))
			out = append(out, fp.query[:fp.cur]...)
			out = append(out, rs...)
			out = append(out, fp.query[fp.cur:]...)
			fp.query = out
			fp.cur += len(rs)
			fp.refilter()
		}
	}
	if fp.sel < fp.top {
		fp.top = fp.sel
	}
	if fp.sel >= fp.top+formatPickerMaxRows {
		fp.top = fp.sel - formatPickerMaxRows + 1
	}
	return nil
}

func (m *Model) applyFormatConfig(exts []string, fc config.FormatterConfig) tea.Cmd {
	if len(exts) == 0 {
		return nil
	}
	label := pickerScopeLabel(exts)
	if m.cfg.CustomFormatters == nil {
		m.cfg.CustomFormatters = map[string]config.FormatterConfig{}
	}
	cfg, _ := config.Load()
	for _, ext := range exts {
		if strings.EqualFold(fc.Command, "lsp") {
			delete(m.cfg.CustomFormatters, ext)
			delete(cfg.CustomFormatters, ext)
		} else {
			m.cfg.CustomFormatters[ext] = fc
			if cfg.CustomFormatters == nil {
				cfg.CustomFormatters = map[string]config.FormatterConfig{}
			}
			cfg.CustomFormatters[ext] = fc
		}
	}
	_ = config.Save(cfg)

	if strings.EqualFold(fc.Command, "lsp") {
		m.status = fmt.Sprintf("formatter for %s set to %s", label, fc.Name)
		return m.requestFormatInternal(false)
	}
	if _, ok := m.findFormatter(fc); ok {
		m.status = fmt.Sprintf("formatter for %s set to %s", label, fc.Name)
		return m.requestFormatInternal(false)
	}
	if m.lsp != nil && m.lsp.installer != nil && fc.Mason != "" {
		m.status = fmt.Sprintf("installing %s for %s...", fc.Name, label)
		return m.installFormatterCmd(fc)
	}
	m.status = fmt.Sprintf("formatter for %s set to %s (not found on PATH)", label, fc.Command)
	return nil
}

// runExternalFormatter executes a stdin -> stdout CLI formatter asynchronously
// and returns a formatMsg with a full-document TextEdit on changes.
func (m *Model) runExternalFormatter(fc config.FormatterConfig, saveAfter bool) tea.Cmd {
	exe, found := m.findFormatter(fc)
	if !found {
		if !saveAfter && m.lsp != nil && m.lsp.installer != nil && fc.Mason != "" {
			m.status = fmt.Sprintf("installing %s...", fc.Name)
			return m.installFormatterCmd(fc)
		}
		if !saveAfter {
			m.status = fmt.Sprintf("format: %s not found on PATH", fc.Command)
		}
		return nil
	}

	m.formatSeq++
	seq := m.formatSeq
	m.formatWant = defRequest{tab: m.tab, version: m.buf.Version}
	m.status = formatWaiting

	path := m.buf.Path
	src := m.buf.Text()
	lastLine := m.buf.LineCount() - 1
	lastCol := lsp.RuneColToUTF16(m.buf.Line(lastLine), len(m.buf.Line(lastLine)))
	root := m.root
	timeout := m.formatTimeout
	if timeout <= 0 {
		timeout = defaultFormatTimeout
	}

	args := make([]string, len(fc.Args))
	for i, a := range fc.Args {
		args[i] = strings.ReplaceAll(a, "{file}", path)
	}
	runExe, runArgs := lsp.ResolveShebangCommand(exe, args)
	command := fc.Command

	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		cmd := proc.CommandContext(ctx, runExe, runArgs...)
		if root != "" {
			cmd.Dir = root
		}
		cmd.Stdin = strings.NewReader(src)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return formatMsg{seq: seq, err: ctx.Err(), saveAfter: saveAfter}
			}
			errMsg := strings.TrimSpace(stderr.String())
			if errMsg != "" {
				first, _, _ := strings.Cut(errMsg, "\n")
				return formatMsg{seq: seq, err: fmt.Errorf("%s: %s", command, first), saveAfter: saveAfter}
			}
			return formatMsg{seq: seq, err: err, saveAfter: saveAfter}
		}
		formatted := strings.ReplaceAll(stdout.String(), "\r\n", "\n")
		if formatted == src {
			return formatMsg{seq: seq, saveAfter: saveAfter}
		}
		edit := lsp.TextEdit{
			Range: lsp.Range{
				Start: lsp.Position{Line: 0, Character: 0},
				End:   lsp.Position{Line: lastLine, Character: lastCol},
			},
			NewText: formatted,
		}
		return formatMsg{seq: seq, edits: []lsp.TextEdit{edit}, saveAfter: saveAfter}
	}
}

func (m Model) overlayFormatPicker(lines []string, w int) []string {
	fp := m.fmtPick
	if fp == nil || w < 20 || len(lines) < 7 {
		return lines
	}
	inner := max(18, min(68, w-2))
	title := fmt.Sprintf(" Select Formatter for %s ", fp.ext)
	foot := " ↑/↓ · Type formatter or command ({file}) · Enter apply · Esc "
	if len(fp.related) > 1 {
		foot = " ↑/↓ · Ctrl+A scope · Enter apply · Esc "
	}

	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}

	hintText := " Pick a formatter for " + fp.ext + " or type a stdin→stdout command:"
	if len(fp.related) > 1 {
		hintText = pickerScopeHint(fp.ext, fp.related, fp.applyAll)
	}
	hint := wkDimStyle.Render(hintText)
	box = append(box, pickBoxStyle.Render("│")+boxFill(hint, inner)+pickBoxStyle.Render("│"))

	fieldW := max(1, inner-3)
	inputRow := findLabelStyle.Render("> ") + renderFindField(fp.query, fp.cur, false, true, fieldW)
	box = append(box,
		pickBoxStyle.Render("│")+boxFill(" "+inputRow, inner)+pickBoxStyle.Render("│"),
		pickBoxStyle.Render("├"+strings.Repeat("─", inner)+"┤"),
	)

	maxListRows := min(formatPickerMaxRows, max(1, len(lines)-5))
	if len(fp.shown) == 0 {
		empty := wkDimStyle.Render("  Type a custom command (e.g. prettier --stdin-filepath {file})")
		box = append(box, pickBoxStyle.Render("│")+boxFill(empty, inner)+pickBoxStyle.Render("│"))
	} else {
		rows := min(len(fp.shown), maxListRows)
		top := max(0, min(fp.top, len(fp.shown)-rows))
		for i := 0; i < rows; i++ {
			idx := top + i
			it := fp.shown[idx]
			sel := idx == fp.sel

			prefix := "  "
			if sel {
				prefix = "▶ "
			}
			label := it.cfg.Name
			if it.custom {
				label = "Use custom: " + it.cfg.Command
				if len(it.cfg.Args) > 0 {
					label += " " + strings.Join(it.cfg.Args, " ")
				}
			} else if len(it.matched) > 0 {
				label = renderMatchedPath(it.cfg.Name, it.matched, sel)
			}

			var tag string
			switch {
			case it.custom:
				tag = "[custom]"
			case it.active:
				tag = "[active]"
			case it.installed:
				tag = "[installed]"
			case it.cfg.Mason != "" && m.lsp != nil && m.lsp.installer != nil:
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
				} else if it.cfg.Mason != "" && m.lsp != nil && m.lsp.installer != nil {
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
