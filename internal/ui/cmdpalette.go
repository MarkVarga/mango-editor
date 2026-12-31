package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/fuzzy"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/mentor"
)

const cmdPaletteMaxRows = 12

type paletteAction struct {
	group     string
	label     string
	shortcut  string
	needsFile bool
	run       func(m *Model) tea.Cmd
}

type cmdPalette struct {
	query    []rune
	cur      int
	items    []paletteAction
	filtered []int
	sel, top int
}

var openCommandPaletteFn func(*Model)

func init() {
	openCommandPaletteFn = func(m *Model) { m.openCommandPalette() }
}

func buildPaletteActions() []paletteAction {
	var out []paletteAction
	// 1. All declarative root Ctrl+K commands.
	for _, lc := range leaderCommands {
		if lc.run == nil {
			continue
		}
		kl := lc.key
		switch kl {
		case "tab":
			kl = "Tab"
		case "space":
			kl = "Space"
		}
		out = append(out, paletteAction{
			group:     lc.group,
			label:     lc.label,
			shortcut:  "Ctrl+K " + kl,
			needsFile: lc.needsFile,
			run:       lc.run,
		})
	}
	// 2. All declarative Ctrl+K sub-menu commands.
	for _, subKey := range leaderSubmenuOrder {
		sub := leaderSubmenus[subKey]
		for _, lc := range sub.cmds {
			if lc.run == nil {
				continue
			}
			kl := lc.key
			if kl == "space" {
				kl = "Space"
			}
			out = append(out, paletteAction{
				group:     sub.title,
				label:     lc.label,
				shortcut:  fmt.Sprintf("Ctrl+K %s %s", subKey, kl),
				needsFile: lc.needsFile,
				run:       lc.run,
			})
		}
	}
	// 3. Direct editor & workspace commands not duplicated in Ctrl+K.
	direct := []paletteAction{
		{group: "File", label: "Save File", shortcut: "Ctrl+S", needsFile: true, run: func(m *Model) tea.Cmd { return m.saveCmd() }},
		{group: "File", label: "Quit Mango Editor", shortcut: "Ctrl+Q", run: func(m *Model) tea.Cmd { return m.requestQuit() }},
		{group: "Edit", label: "Duplicate Line / Selection", shortcut: "Alt+Shift+↓", needsFile: true, run: func(m *Model) tea.Cmd {
			if m.duplicateLineOrSelection() {
				return scheduleHighlight(m.buf, m.buf.Version)
			}
			return nil
		}},
		{group: "Edit", label: "Jump to Matching Bracket", shortcut: "Ctrl+]", needsFile: true, run: func(m *Model) tea.Cmd {
			m.jumpToMatchingBracket()
			return nil
		}},
		{group: "Edit", label: "Add Next Occurrence (Multicursor)", shortcut: "Ctrl+D", needsFile: true, run: func(m *Model) tea.Cmd {
			m.addNextOccurrence()
			return nil
		}},
		{group: "Edit", label: "Undo Last Cursor (Multicursor)", shortcut: "Ctrl+U", needsFile: true, run: func(m *Model) tea.Cmd {
			m.undoCursorOp()
			return nil
		}},
		{group: "Edit", label: "Select All Occurrences (Multicursor)", shortcut: "", needsFile: true, run: func(m *Model) tea.Cmd {
			m.selectAllOccurrences()
			return nil
		}},
		{group: "Edit", label: "Add Cursor Above", shortcut: "Ctrl+Alt+↑", needsFile: true, run: func(m *Model) tea.Cmd {
			m.addCursorVertical(-1)
			return nil
		}},
		{group: "Edit", label: "Add Cursor Below", shortcut: "Ctrl+Alt+↓", needsFile: true, run: func(m *Model) tea.Cmd {
			m.addCursorVertical(1)
			return nil
		}},
		{group: "Code / LSP", label: "Parameter Hints / Signature Help", shortcut: "Ctrl+P", needsFile: true, run: func(m *Model) tea.Cmd {
			m.focus = focusEditor
			return m.requestSignatureHelp(true, lsp.SignatureHelpContext{TriggerKind: lsp.SigTriggerInvoked, IsRetrigger: m.sig != nil})
		}},
		{group: "Workspace", label: "Switch to Editor Workspace", shortcut: "Alt+1", run: func(m *Model) tea.Cmd { return m.switchWorkspace(wsEditor) }},
		{group: "Workspace", label: "Switch to Git Workspace", shortcut: "Alt+2", run: func(m *Model) tea.Cmd { return m.switchWorkspace(wsGit) }},
		{group: "Workspace", label: "Switch to Agents & Terminals Workspace", shortcut: "Alt+3", run: func(m *Model) tea.Cmd { return m.switchWorkspace(wsAgents) }},
		{group: "Mentor", label: "Toggle Mentor Mark Popup / List", shortcut: "Alt+M", run: func(m *Model) tea.Cmd { m.toggleMentorAtCursor(); return nil }},
		{group: "Mentor", label: "Ask Mentor Chat Window", shortcut: "Alt+C", run: func(m *Model) tea.Cmd { m.openMentorFreeformChat(); return nil }},
		{group: "Mentor", label: "Install mango-mentor Skill (AI CLIs)", shortcut: "", run: func(m *Model) tea.Cmd {
			targets, err := mentor.InstallSkill("")
			if err != nil {
				m.status = "Mentor skill install failed: " + err.Error()
				return nil
			}
			names := make([]string, 0, len(targets))
			for _, tgt := range targets {
				names = append(names, tgt.Agent)
			}
			m.status = "Mentor: installed skill for " + strings.Join(names, ", ")
			return nil
		}},
		{group: "AI", label: "AI Chat Window (ephemeral)", shortcut: "Alt+G", run: func(m *Model) tea.Cmd { m.openMentorGenericChat(); return nil }},
		{group: "AI", label: "Agent Sessions & AI Chat Picker", shortcut: "Alt+Shift+G", run: func(m *Model) tea.Cmd { m.openAgentSessionsPicker(); return nil }},
		{group: "Mango", label: "Check for Updates", shortcut: "", run: func(m *Model) tea.Cmd { return m.checkForUpdatesManualCmd() }},
		{group: "Mango", label: "What's New (Release Notes)", shortcut: "", run: func(m *Model) tea.Cmd { m.openReleaseNotesModal(); return nil }},
	}
	out = append(out, direct...)
	return out
}

func (m *Model) openCommandPalette() {
	m.hover = nil
	m.pick = nil
	m.endCompletion()
	m.endSignature()
	cp := &cmdPalette{items: buildPaletteActions()}
	cp.refilter()
	m.cmdPal = cp
}

func (cp *cmdPalette) refilter() {
	q := strings.TrimSpace(string(cp.query))
	cp.filtered = cp.filtered[:0]
	if q == "" {
		for i := range cp.items {
			cp.filtered = append(cp.filtered, i)
		}
	} else {
		type scored struct {
			idx   int
			score int
		}
		var matches []scored
		for i, it := range cp.items {
			hay := it.group + ": " + it.label + " " + it.shortcut
			if sc, _, ok := fuzzy.Match(q, hay); ok {
				matches = append(matches, scored{i, sc})
			}
		}
		for i := 1; i < len(matches); i++ {
			for j := i; j > 0 && matches[j].score > matches[j-1].score; j-- {
				matches[j], matches[j-1] = matches[j-1], matches[j]
			}
		}
		for _, mc := range matches {
			cp.filtered = append(cp.filtered, mc.idx)
		}
	}
	if cp.sel >= len(cp.filtered) {
		cp.sel = max(0, len(cp.filtered)-1)
	}
	if cp.top > cp.sel {
		cp.top = cp.sel
	}
}

func (m *Model) handleCommandPaletteKey(stroke, text string) tea.Cmd {
	cp := m.cmdPal
	if cp == nil {
		return nil
	}
	switch stroke {
	case "esc":
		m.cmdPal = nil
		return nil
	case "down", "ctrl+n":
		if cp.sel < len(cp.filtered)-1 {
			cp.sel++
			if cp.sel >= cp.top+cmdPaletteMaxRows {
				cp.top = cp.sel - cmdPaletteMaxRows + 1
			}
		}
		return nil
	case "up", "ctrl+p":
		if cp.sel > 0 {
			cp.sel--
			if cp.sel < cp.top {
				cp.top = cp.sel
			}
		}
		return nil
	case "enter":
		if len(cp.filtered) == 0 {
			m.cmdPal = nil
			return nil
		}
		act := cp.items[cp.filtered[cp.sel]]
		m.cmdPal = nil
		if act.needsFile && m.buf == nil {
			m.status = "no file open"
			return nil
		}
		return act.run(m)
	case "backspace":
		if cp.cur > 0 {
			cp.query = append(cp.query[:cp.cur-1], cp.query[cp.cur:]...)
			cp.cur--
			cp.refilter()
		}
		return nil
	case "left":
		if cp.cur > 0 {
			cp.cur--
		}
		return nil
	case "right":
		if cp.cur < len(cp.query) {
			cp.cur++
		}
		return nil
	case "home":
		cp.cur = 0
		return nil
	case "end":
		cp.cur = len(cp.query)
		return nil
	default:
		if text != "" && insertable(text) {
			rs := cleanRenameText(text)
			if len(rs) > 0 {
				head := append([]rune(nil), cp.query[:cp.cur]...)
				cp.query = append(append(head, rs...), cp.query[cp.cur:]...)
				cp.cur += len(rs)
				cp.refilter()
			}
		}
	}
	return nil
}

func (m Model) overlayCommandPalette(lines []string, w int) []string {
	cp := m.cmdPal
	if cp == nil || w < 24 || len(lines) < 6 {
		return lines
	}
	boxW := min(max(36, w-6), 74)
	inner := max(1, boxW-2)
	title := " Command Palette "
	foot := fmt.Sprintf(" %d commands · ↑/↓ select · Enter run · Esc cancel ", len(cp.filtered))

	rb := &renameBox{text: cp.query, cur: cp.cur}
	rows := []string{
		boxFill(" > "+renderRenameInputField(rb, max(8, inner-4)), inner),
		boxFill(wkDimStyle.Render(strings.Repeat("─", inner)), inner),
	}
	if len(cp.filtered) == 0 {
		rows = append(rows, boxFill(wkDimStyle.Render(" No matching commands"), inner))
	} else {
		vis := min(cmdPaletteMaxRows, len(cp.filtered)-cp.top)
		for i := 0; i < vis; i++ {
			idx := cp.top + i
			it := cp.items[cp.filtered[idx]]
			left := fmt.Sprintf(" %s: %s", it.group, it.label)
			sc := it.shortcut
			maxLeft := max(8, inner-ansi.StringWidth(sc)-2)
			leftTrunc := ansi.Truncate(left, maxLeft, "…")
			gap := max(1, inner-ansi.StringWidth(leftTrunc)-ansi.StringWidth(sc)-1)
			if idx == cp.sel {
				full := leftTrunc + strings.Repeat(" ", gap) + sc + " "
				rows = append(rows, pickSelStyle.Render(padRight(ansi.Truncate(full, inner, "…"), inner)))
			} else {
				grp := " " + wkDimStyle.Render(it.group+": ")
				lblAvail := max(4, inner-ansi.StringWidth(it.group)-4-ansi.StringWidth(sc)-2)
				lbl := ansi.Truncate(it.label, lblAvail, "…")
				gap2 := max(1, inner-ansi.StringWidth(" "+it.group+": "+lbl)-ansi.StringWidth(sc)-1)
				styled := grp + lbl + strings.Repeat(" ", gap2) + wkKeyStyle.Render(sc) + " "
				rows = append(rows, boxFill(ansi.Truncate(styled, inner, "…"), inner))
			}
		}
	}
	return overlayCenteredModal(lines, w, title, foot, rows, boxW)
}
