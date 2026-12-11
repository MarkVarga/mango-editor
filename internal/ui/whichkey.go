package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

// leaderCmd is one entry in the declarative Ctrl+K leader table. The same
// table drives both key dispatch and the live Which-Key popup / help modal.
type leaderCmd struct {
	key       string // single keystroke after Ctrl+K (e.g. "p", "d", "?")
	group     string // display group in Which-Key
	label     string // short description
	needsFile bool   // requires an open buffer in the editor
	hidden    bool   // still dispatched as a direct alias, but omitted from root Which-Key popup
	run       func(m *Model) tea.Cmd
}

type leaderSubmenu struct {
	title string
	cmds  []leaderCmd
}

var (
	wkKeyStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	wkGroupStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("111"))
	wkDimStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("242"))
)

var leaderCommands = []leaderCmd{
	// Files & Search
	{key: "p", group: "Files & Search", label: "Quick Open file", run: func(m *Model) tea.Cmd {
		return m.openQuickOpen()
	}},
	{key: "/", group: "Files & Search", label: "Search in project", run: func(m *Model) tea.Cmd {
		return m.openProjectSearch()
	}},
	{key: "f", group: "Files & Search", label: "Find in file", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		m.openFind(false)
		return nil
	}},
	{key: "h", group: "Files & Search", label: "Find & Replace", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		m.openFind(true)
		return nil
	}},
	{key: "H", group: "Files & Search", label: "Git hunk diff / revert", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		m.openHunkDiff()
		return nil
	}},
	{key: "M", group: "Files & Search", label: "Markdown preview", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		m.toggleMarkdownPreview()
		return nil
	}},
	{key: "g", group: "Files & Search", label: "Go to Line", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		m.openGoToLine()
		return nil
	}},
	{key: "j", group: "Files & Search", label: "Jump / Select word", needsFile: true, run: func(m *Model) tea.Cmd {
		m.startJumpMode()
		return nil
	}},
	{key: "b", group: "Files & Search", label: "Focus file tree", run: func(m *Model) tea.Cmd {
		if !m.treeVisible {
			m.treeVisible = true
			m.focus = focusTree
		} else if m.focus == focusTree {
			m.focus = focusEditor
		} else {
			m.focus = focusTree
		}
		if m.focus == focusTree {
			m.defSeq++
			m.refSeq++
			m.hoverSeq++
			m.renameSeq++
			m.actionSeq++
			m.formatSeq++
		}
		m.scrollToCursor()
		return nil
	}},
	{key: "B", group: "Files & Search", label: "Show/Hide file tree", hidden: true, run: func(m *Model) tea.Cmd {
		m.treeVisible = !m.treeVisible
		if !m.treeVisible && m.focus == focusTree {
			m.focus = focusEditor
		}
		m.scrollToCursor()
		return nil
	}},
	{key: "tab", group: "Files & Search", label: "Open tabs list", needsFile: true, run: func(m *Model) tea.Cmd {
		m.openTabPicker()
		return nil
	}},
	{key: "w", group: "Files & Search", label: "Close tab", needsFile: true, run: func(m *Model) tea.Cmd {
		if m.buf.Dirty {
			m.closeArmed = true
			m.status = closePrompt
			return nil
		}
		return m.closeTab(m.active)
	}},
	{key: "]", group: "Files & Search", label: "Next tab", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		m.nextTab(1)
		return nil
	}},
	{key: "[", group: "Files & Search", label: "Previous tab", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		m.nextTab(-1)
		return nil
	}},

	// Code / LSP (daily drivers shown flat; admin/rare commands live under Ctrl+K l)
	{key: "space", group: "Code / LSP", label: "Completion", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.requestCompletion(true, lsp.CompletionTrigger{Kind: lsp.TriggerInvoked})
	}},
	{key: "i", group: "Code / LSP", label: "Hover info (2× focus)", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		if m.hover != nil {
			m.hover.focused = true
			m.status = ""
			return nil
		}
		return m.requestHover()
	}},
	{key: "d", group: "Code / LSP", label: "Go to Definition", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.gotoDefinition()
	}},
	{key: "r", group: "Code / LSP", label: "Find References", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.findReferences()
	}},
	{key: "n", group: "Code / LSP", label: "Rename Symbol", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.startRename()
	}},
	{key: "a", group: "Code / LSP", label: "Code Actions", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.requestCodeActions()
	}},
	{key: "s", group: "Code / LSP", label: "Signature Help", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.requestSignatureHelp(true, lsp.SignatureHelpContext{
			TriggerKind: lsp.SigTriggerInvoked,
			IsRetrigger: m.sig != nil,
		})
	}},
	{key: "S", group: "Code / LSP", label: "Smart select (←/→)", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		return m.startSmartSelect()
	}},
	{key: "c", group: "Code / LSP", label: "Toggle line comment", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.toggleLineComment()
	}},
	{key: "=", group: "Code / LSP", label: "Format document", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.requestFormat()
	}},
	{key: "F", group: "Code / LSP", label: "Select formatter", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		m.openFormatPicker()
		return nil
	}},
	{key: "e", group: "Code / LSP", label: "File errors (n/p)", needsFile: true, run: func(m *Model) tea.Cmd {
		m.enterDiagTransient()
		return nil
	}},
	{key: "E", group: "Code / LSP", label: "Project diagnostics", hidden: true, run: func(m *Model) tea.Cmd {
		m.openDiagPalette()
		return nil
	}},
	{key: "R", group: "Code / LSP", label: "Restart LSPs", hidden: true, run: func(m *Model) tea.Cmd {
		return m.restartLSPs()
	}},
	{key: "L", group: "Code / LSP", label: "Configure LSP", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		m.openLSPConfigModal()
		return nil
	}},

	// Splits / Window (direct aliases kept; grouped visually under Ctrl+K V)
	{key: "v", group: "Splits", label: "Split vertical", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		m.splitOpen(splitVertical)
		return nil
	}},
	{key: "-", group: "Splits", label: "Split horizontal", needsFile: true, hidden: true, run: func(m *Model) tea.Cmd {
		m.splitOpen(splitHorizontal)
		return nil
	}},
	{key: "o", group: "Splits", label: "Switch pane (or ←/→/↑/↓)", hidden: true, run: func(m *Model) tea.Cmd {
		m.switchSplitPane()
		return nil
	}},
	{key: "x", group: "Splits", label: "Close split pane", hidden: true, run: func(m *Model) tea.Cmd {
		m.closeSplitPane()
		return nil
	}},

	// Sub-menus & Workspace
	{key: "l", group: "Menus & Workspace", label: "+LSP & Tools"},
	{key: "V", group: "Menus & Workspace", label: "+View & Splits"},
	{key: "G", group: "Menus & Workspace", label: "Git workspace (Magit)", run: func(m *Model) tea.Cmd {
		return m.switchWorkspace(wsGit)
	}},
	{key: "A", group: "Menus & Workspace", label: "Agents & Terminals", run: func(m *Model) tea.Cmd {
		return m.switchWorkspace(wsAgents)
	}},
	{key: "P", group: "Menus & Workspace", label: "Switch project", run: func(m *Model) tea.Cmd {
		m.openProjectPicker()
		return nil
	}},
	{key: "W", group: "Menus & Workspace", label: "ARKAW keep-awake mode", hidden: true, run: func(m *Model) tea.Cmd {
		m.cycleArkawMode()
		return nil
	}},
	{key: "t", group: "Menus & Workspace", label: "Select theme", run: func(m *Model) tea.Cmd {
		m.openThemePicker()
		return nil
	}},
	{key: "?", group: "Menus & Workspace", label: "All shortcuts", run: func(m *Model) tea.Cmd {
		m.helpOpen = true
		m.helpTop = 0
		return nil
	}},
}

var leaderSubmenuOrder = []string{"l", "V"}

var leaderSubmenus = map[string]leaderSubmenu{
	"l": {
		title: "LSP & Tools",
		cmds: []leaderCmd{
			{key: "r", label: "Restart LSPs", run: func(m *Model) tea.Cmd {
				return m.restartLSPs()
			}},
			{key: "c", label: "Configure LSP", needsFile: true, run: func(m *Model) tea.Cmd {
				m.openLSPConfigModal()
				return nil
			}},
			{key: "f", label: "Select formatter", needsFile: true, run: func(m *Model) tea.Cmd {
				m.openFormatPicker()
				return nil
			}},
			{key: "e", label: "Project diagnostics", run: func(m *Model) tea.Cmd {
				m.openDiagPalette()
				return nil
			}},
			{key: "s", label: "Signature Help", needsFile: true, run: func(m *Model) tea.Cmd {
				m.focus = focusEditor
				return m.requestSignatureHelp(true, lsp.SignatureHelpContext{
					TriggerKind: lsp.SigTriggerInvoked,
					IsRetrigger: m.sig != nil,
				})
			}},
			{key: "S", label: "Smart select (←/→)", needsFile: true, run: func(m *Model) tea.Cmd {
				return m.startSmartSelect()
			}},
			{key: "space", label: "Completion", needsFile: true, run: func(m *Model) tea.Cmd {
				m.focus = focusEditor
				return m.requestCompletion(true, lsp.CompletionTrigger{Kind: lsp.TriggerInvoked})
			}},
		},
	},
	"V": {
		title: "View & Splits",
		cmds: []leaderCmd{
			{key: "v", label: "Split vertical", needsFile: true, run: func(m *Model) tea.Cmd {
				m.splitOpen(splitVertical)
				return nil
			}},
			{key: "-", label: "Split horizontal", needsFile: true, run: func(m *Model) tea.Cmd {
				m.splitOpen(splitHorizontal)
				return nil
			}},
			{key: "o", label: "Switch pane (or ←/→/↑/↓)", run: func(m *Model) tea.Cmd {
				m.switchSplitPane()
				return nil
			}},
			{key: "x", label: "Close split pane", run: func(m *Model) tea.Cmd {
				m.closeSplitPane()
				return nil
			}},
			{key: "b", label: "Show/Hide file tree", run: func(m *Model) tea.Cmd {
				m.treeVisible = !m.treeVisible
				if !m.treeVisible && m.focus == focusTree {
					m.focus = focusEditor
				}
				m.scrollToCursor()
				return nil
			}},
			{key: "m", label: "Markdown preview", needsFile: true, run: func(m *Model) tea.Cmd {
				m.toggleMarkdownPreview()
				return nil
			}},
			{key: "h", label: "Git hunk diff / revert", needsFile: true, run: func(m *Model) tea.Cmd {
				m.openHunkDiff()
				return nil
			}},
			{key: "w", label: "ARKAW keep-awake mode", run: func(m *Model) tea.Cmd {
				m.cycleArkawMode()
				return nil
			}},
		},
	},
}

// chordKey dispatches the key that follows Ctrl+K using leaderCommands and
// leaderSubmenus. handled is false only when a global key (like Ctrl+Q or Ctrl+S)
// must run as usual.
func (m *Model) chordKey(stroke, text string) (cmd tea.Cmd, handled bool) {
	if stroke == "ctrl+k" {
		m.chordArmed = true
		m.chordGroup = ""
		m.status = chordWaiting
		return nil, true
	}
	if stroke == "esc" {
		m.chordArmed = false
		m.chordGroup = ""
		m.status = ""
		return nil, true
	}

	matchKey := stroke
	if len(text) == 1 && stroke == "shift+"+strings.ToLower(text) {
		matchKey = text
	}

	// Sub-menu dispatch (e.g. Ctrl+K l ... or Ctrl+K V ...).
	if m.chordGroup != "" {
		if stroke == "backspace" {
			m.chordGroup = ""
			m.chordArmed = true
			m.status = chordWaiting
			return nil, true
		}
		group := m.chordGroup
		m.chordArmed = false
		m.chordGroup = ""
		if sub, ok := leaderSubmenus[group]; ok {
			for _, lc := range sub.cmds {
				if lc.key == matchKey || (len(text) == 1 && lc.key == text) {
					m.status = ""
					m.hover = nil
					if lc.needsFile && m.buf == nil {
						m.status = "no file open"
						return nil, true
					}
					return lc.run(m), true
				}
			}
		}
		if isGlobalKey(stroke) {
			m.hover = nil
			m.status = ""
			return nil, false
		}
		m.status = fmt.Sprintf("Ctrl+K %s %s is not a command", group, stroke)
		return nil, true
	}

	m.chordArmed = false
	// Open a sub-menu if the key matches one.
	if sub, ok := leaderSubmenus[matchKey]; ok {
		m.chordArmed = true
		m.chordGroup = matchKey
		m.status = fmt.Sprintf("Ctrl+K %s — %s", matchKey, sub.title)
		return nil, true
	}
	if len(text) == 1 {
		if sub, ok := leaderSubmenus[text]; ok {
			m.chordArmed = true
			m.chordGroup = text
			m.status = fmt.Sprintf("Ctrl+K %s — %s", text, sub.title)
			return nil, true
		}
	}
	// Directional split pane navigation & universal tab switching after Ctrl+K.
	switch stroke {
	case "left":
		m.status = ""
		m.hover = nil
		if m.split == splitVertical {
			m.focusSplitPane(0)
		} else {
			m.switchSplitPane()
		}
		return nil, true
	case "right":
		m.status = ""
		m.hover = nil
		if m.split == splitVertical {
			m.focusSplitPane(1)
		} else {
			m.switchSplitPane()
		}
		return nil, true
	case "up":
		m.status = ""
		m.hover = nil
		if m.split == splitHorizontal {
			m.focusSplitPane(0)
		} else {
			m.switchSplitPane()
		}
		return nil, true
	case "down":
		m.status = ""
		m.hover = nil
		if m.split == splitHorizontal {
			m.focusSplitPane(1)
		} else {
			m.switchSplitPane()
		}
		return nil, true
	}
	for _, lc := range leaderCommands {
		if lc.run == nil {
			continue
		}
		if lc.key == matchKey || (len(text) == 1 && lc.key == text) {
			m.status = ""
			if lc.key != "i" {
				m.hover = nil
			}
			if lc.needsFile && m.buf == nil {
				m.status = "no file open"
				return nil, true
			}
			return lc.run(m), true
		}
	}
	if isGlobalKey(stroke) {
		m.hover = nil
		if m.status == chordWaiting {
			m.status = ""
		}
		return nil, false
	}
	m.status = fmt.Sprintf("Ctrl+K %s is not a command", stroke)
	return nil, true
}

// overlayWhichKey draws the live Which-Key panel at the bottom of the editor
// column while Ctrl+K is armed or Jump Mode is active.
func (m Model) overlayWhichKey(lines []string, w int) []string {
	if w < 12 || len(lines) < 3 {
		return lines
	}
	var box []string
	if m.chordArmed {
		box = m.whichKeyLines(w, len(lines))
	} else if m.jump != nil && m.jump.tab == m.tab {
		box = m.jumpWhichKeyLines(w, len(lines))
	}
	if len(box) == 0 {
		return lines
	}
	out := append([]string(nil), lines...)
	startRow := max(0, len(out)-len(box))
	for i, b := range box {
		r := startRow + i
		if r >= 0 && r < len(out) {
			out[r] = padRight(ansi.Truncate(b, w, ""), w)
		}
	}
	return out
}

func (m Model) jumpWhichKeyLines(editorW, maxH int) []string {
	js := m.jump
	if js == nil {
		return nil
	}
	inner := max(1, editorW-2)

	var title, foot string
	var body []string
	if js.matched != nil {
		title = fmt.Sprintf(" Jump Mode [%c%c] Ln %d — Which-Key ",
			js.matched.label[0], js.matched.label[1], js.matched.line+1)
		foot = " Backspace back · Esc cancel "
		optJ := " " + wkKeyStyle.Render("j / Enter") + "  Jump to word"
		optS := " " + wkKeyStyle.Render("s") + "  Select through word"
		if inner >= 52 {
			pad := max(3, 28-ansi.StringWidth(optJ))
			body = append(body, optJ+strings.Repeat(" ", pad)+optS)
		} else {
			body = append(body, optJ, optS)
		}
	} else {
		var step string
		if js.first == 0 {
			title = " Jump Mode — Which-Key "
			foot = " Type 2-letter label · Esc cancel "
			step = " " + wkKeyStyle.Render("a-z") + "  Type 2-letter label"
		} else {
			title = fmt.Sprintf(" Jump Mode [%c_] — Which-Key ", js.first)
			foot = " Backspace back · Esc cancel "
			step = " " + wkKeyStyle.Render("a-z") + "  Type 2nd letter"
		}
		optJ := wkDimStyle.Render("j  Jump to word")
		optS := wkDimStyle.Render("s  Select through word")
		if inner >= 66 {
			pad1 := max(3, 28-ansi.StringWidth(step))
			pad2 := max(3, 19-ansi.StringWidth(optJ))
			body = append(body, step+strings.Repeat(" ", pad1)+optJ+strings.Repeat(" ", pad2)+optS)
		} else {
			body = append(body, step, " "+optJ+"   "+optS)
		}
	}

	maxBody := max(1, maxH-2)
	if len(body) > maxBody {
		body = body[:maxBody]
	}

	tTrunc := ansi.Truncate(title, inner, "")
	out := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}
	for _, b := range body {
		out = append(out, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	out = append(out, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))
	return out
}

func (m Model) formatLeaderEntry(lc leaderCmd, colW int) string {
	var entry string
	keyLabel := lc.key
	switch keyLabel {
	case "tab":
		keyLabel = "Tab"
	case "space":
		keyLabel = "Spc"
	}
	if lc.needsFile && m.buf == nil {
		entry = " " + wkDimStyle.Render(fmt.Sprintf("%-3s %s", keyLabel, lc.label))
	} else {
		entry = " " + wkKeyStyle.Render(fmt.Sprintf("%-3s", keyLabel)) + " " + lc.label
	}
	return ansi.Truncate(entry, max(1, colW-1), "")
}

func (m Model) whichKeyLines(editorW, maxH int) []string {
	inner := max(1, editorW-2)

	// Render compact sub-menu when inside a prefix (e.g. Ctrl+K l or Ctrl+K V).
	if m.chordGroup != "" {
		if sub, ok := leaderSubmenus[m.chordGroup]; ok {
			title := fmt.Sprintf(" Ctrl+K %s — %s ", m.chordGroup, sub.title)
			foot := " Press a key · Backspace back · Esc cancel "
			numCols := 1
			if inner >= 66 {
				numCols = 3
			} else if inner >= 42 {
				numCols = 2
			}
			colW := max(14, inner/numCols)
			var body []string
			for i := 0; i < len(sub.cmds); i += numCols {
				var row strings.Builder
				for c := 0; c < numCols && i+c < len(sub.cmds); c++ {
					entry := m.formatLeaderEntry(sub.cmds[i+c], colW)
					pad := max(0, colW-ansi.StringWidth(entry))
					row.WriteString(entry + strings.Repeat(" ", pad))
				}
				body = append(body, row.String())
			}
			maxBody := max(1, maxH-2)
			if len(body) > maxBody {
				body = body[:maxBody]
			}
			tTrunc := ansi.Truncate(title, inner, "")
			out := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}
			for _, b := range body {
				out = append(out, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
			}
			fTrunc := ansi.Truncate(foot, inner, "")
			out = append(out, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))
			return out
		}
	}

	title := " Ctrl+K — Which-Key "
	foot := " Press a key · Esc cancel "

	// Group visible commands in declaration order (hidden direct aliases stay out of the popup).
	var groups []string
	byGroup := map[string][]leaderCmd{}
	for _, lc := range leaderCommands {
		if lc.hidden {
			continue
		}
		if _, seen := byGroup[lc.group]; !seen {
			groups = append(groups, lc.group)
		}
		byGroup[lc.group] = append(byGroup[lc.group], lc)
	}

	treeDirect := [][2]string{
		{"a", "New file"},
		{"A", "New folder"},
		{"r", "Rename (or F2)"},
		{"d", "Delete (or Del)"},
		{"R", "Refresh (Ctrl+R/F5)"},
		{"?", "Tree shortcuts"},
	}

	var body []string
	if inner >= 66 {
		// Side-by-side 3-column layout: Files & Search | Code / LSP | Splits & Help (+ File Tree).
		colW := inner / 3
		buildCol := func(groupNames ...string) []string {
			var lines []string
			for gi, g := range groupNames {
				cmds := byGroup[g]
				if len(cmds) == 0 {
					continue
				}
				if gi > 0 && len(lines) > 0 {
					lines = append(lines, "")
				}
				lines = append(lines, " "+wkGroupStyle.Render(g))
				for _, lc := range cmds {
					lines = append(lines, m.formatLeaderEntry(lc, colW))
				}
			}
			return lines
		}
		col1 := buildCol("Files & Search")
		col2 := buildCol("Code / LSP")
		col3 := buildCol("Menus & Workspace")
		if m.focus == focusTree {
			if len(col3) > 0 {
				col3 = append(col3, "")
			}
			col3 = append(col3, " "+wkGroupStyle.Render("File Tree (direct keys)"))
			for _, td := range treeDirect {
				entry := " " + wkKeyStyle.Render(fmt.Sprintf("%-3s", td[0])) + " " + td[1]
				col3 = append(col3, ansi.Truncate(entry, max(1, colW-1), ""))
			}
		}
		rows := max(len(col1), max(len(col2), len(col3)))
		cols := [][]string{col1, col2, col3}
		for r := 0; r < rows; r++ {
			var row strings.Builder
			for ci, c := range cols {
				cell := ""
				if r < len(c) {
					cell = c[r]
				}
				cw := colW
				if ci == len(cols)-1 {
					cw = inner - colW*(len(cols)-1)
				}
				pad := max(0, cw-ansi.StringWidth(cell))
				row.WriteString(cell + strings.Repeat(" ", pad))
			}
			body = append(body, row.String())
		}
	} else {
		// Compact stacked fallback for narrow terminals.
		// Use 2 wide columns by default so labels stay untruncated; switch to
		// 3 columns only when focused in the tree (where the extra File Tree
		// direct-keys section needs extra vertical room on 80x24 screens).
		numCols := 1
		if m.focus == focusTree && inner >= 54 {
			numCols = 3
		} else if inner >= 36 {
			numCols = 2
		}
		colW := max(12, inner/numCols)
		fmtNarrow := func(key, label string, dim bool) string {
			kl := key
			switch kl {
			case "tab":
				kl = "Tab"
			case "space":
				kl = "Spc"
			}
			var entry string
			if dim {
				entry = " " + wkDimStyle.Render(fmt.Sprintf("%-2s %s", kl, label))
			} else {
				entry = " " + wkKeyStyle.Render(fmt.Sprintf("%-2s", kl)) + " " + label
			}
			return ansi.Truncate(entry, max(1, colW-1), "")
		}
		for _, g := range groups {
			body = append(body, " "+wkGroupStyle.Render(g))
			cmds := byGroup[g]
			for i := 0; i < len(cmds); i += numCols {
				var row strings.Builder
				for c := 0; c < numCols && i+c < len(cmds); c++ {
					lc := cmds[i+c]
					entry := fmtNarrow(lc.key, lc.label, lc.needsFile && m.buf == nil)
					pad := max(0, colW-ansi.StringWidth(entry))
					row.WriteString(entry + strings.Repeat(" ", pad))
				}
				body = append(body, row.String())
			}
		}
		if m.focus == focusTree {
			body = append(body, " "+wkGroupStyle.Render("File Tree (direct keys)"))
			for i := 0; i < len(treeDirect); i += numCols {
				var row strings.Builder
				for c := 0; c < numCols && i+c < len(treeDirect); c++ {
					td := treeDirect[i+c]
					entry := fmtNarrow(td[0], td[1], false)
					pad := max(0, colW-ansi.StringWidth(entry))
					row.WriteString(entry + strings.Repeat(" ", pad))
				}
				body = append(body, row.String())
			}
		}
	}

	maxBody := max(1, maxH-2)
	if len(body) > maxBody {
		body = body[:maxBody]
	}

	tTrunc := ansi.Truncate(title, inner, "")
	out := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}
	for _, b := range body {
		out = append(out, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	out = append(out, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))
	return out
}

// overlayTreeHelp draws the File Tree shortcuts Which-Key popup triggered by '?'
// while focused in the File Tree.
func (m Model) overlayTreeHelp(lines []string, w int) []string {
	if !m.treeHelp || w < 12 || len(lines) < 4 {
		return lines
	}
	inner := max(1, w-2)
	title := " File Tree Shortcuts "
	foot := " Press any key or Esc to close "

	entries := [][2]string{
		{"↑/↓", "Move selection"},
		{"Enter / →", "Open file / Expand"},
		{"←", "Collapse / Parent"},
		{"a", "New file"},
		{"A", "New folder"},
		{"r / F2", "Rename"},
		{"d / Del", "Delete"},
		{"R / Ctrl+R", "Refresh tree"},
		{"Ctrl+K b", "Focus editor"},
		{"Ctrl+K B", "Hide file tree"},
	}

	colW := 26
	numCols := max(1, min(3, inner/colW))
	colW = max(14, inner/numCols)

	var body []string
	body = append(body, " "+wkGroupStyle.Render("File Tree"))
	for i := 0; i < len(entries); i += numCols {
		var row strings.Builder
		for c := 0; c < numCols && i+c < len(entries); c++ {
			e := entries[i+c]
			cell := " " + wkKeyStyle.Render(fmt.Sprintf("%-9s", e[0])) + " " + e[1]
			cell = ansi.Truncate(cell, colW-1, "")
			pad := max(0, colW-ansi.StringWidth(cell))
			row.WriteString(cell + strings.Repeat(" ", pad))
		}
		body = append(body, row.String())
	}

	maxBody := max(1, len(lines)-2)
	if len(body) > maxBody {
		body = body[:maxBody]
	}
	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}
	for _, b := range body {
		box = append(box, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))

	out := append([]string(nil), lines...)
	startRow := max(0, len(out)-len(box))
	for i, b := range box {
		r := startRow + i
		if r >= 0 && r < len(out) {
			out[r] = padRight(ansi.Truncate(b, w, ""), w)
		}
	}
	return out
}

func helpModalLines() []string {
	var body []string
	body = append(body, " "+wkGroupStyle.Render("Direct Shortcuts"))
	direct := [][2]string{
		{"Alt+1 / 2 / 3", "Switch workspace (Editor / Git / Agents)"},
		{"Ctrl+S", "Save file"},
		{"Ctrl+Q", "Quit"},
		{"Ctrl+Z / Ctrl+Y", "Undo / Redo (or Ctrl+Shift+Z)"},
		{"Ctrl+C / X / V / A", "Copy / Cut (or line) / Paste / Select all"},
		{"Alt+Shift+→", "Smart Expand/Shrink Selection"},
		{"Ctrl/Alt+Space", "Completion (or Ctrl+K Space)"},
		{"Ctrl+(Shift+)Enter", "Insert line below / above"},
		{"Alt+↑ / Alt+↓", "Move line(s) up / down"},
		{"Tab / Shift+Tab", "Indent / Dedent"},
		{"Ctrl+PgUp / PgDn", "Previous / Next tab (or Ctrl+Tab)"},
		{"Alt+← / Alt+→", "Navigate back / forward"},
		{"Ctrl+K", "Open Which-Key leader menu"},
	}
	for _, d := range direct {
		k := wkKeyStyle.Render(fmt.Sprintf("%-18s", d[0]))
		body = append(body, " "+k+" "+d[1])
	}
	body = append(body, "")
	body = append(body, " "+wkGroupStyle.Render("File Tree (when focused)"))
	treeCmds := [][2]string{
		{"a / A", "New file / New folder"},
		{"r / F2", "Rename file or folder"},
		{"d / Del", "Delete file or folder"},
		{"R / Ctrl+R", "Refresh file tree (or F5)"},
	}
	for _, tc := range treeCmds {
		k := wkKeyStyle.Render(fmt.Sprintf("%-18s", tc[0]))
		body = append(body, " "+k+" "+tc[1])
	}
	body = append(body, "")
	body = append(body, " "+wkGroupStyle.Render("Leader Commands (Ctrl+K …)"))
	for _, lc := range leaderCommands {
		if lc.hidden || lc.run == nil {
			continue
		}
		kl := lc.key
		switch kl {
		case "tab":
			kl = "Tab"
		case "space":
			kl = "Space"
		}
		k := wkKeyStyle.Render(fmt.Sprintf("%-18s", "Ctrl+K "+kl))
		body = append(body, " "+k+" "+lc.label)
	}
	for _, subKey := range leaderSubmenuOrder {
		sub := leaderSubmenus[subKey]
		body = append(body, "")
		body = append(body, " "+wkGroupStyle.Render(fmt.Sprintf("Sub-menu: %s (Ctrl+K %s …)", sub.title, subKey)))
		for _, lc := range sub.cmds {
			kl := lc.key
			if kl == "space" {
				kl = "Space"
			}
			k := wkKeyStyle.Render(fmt.Sprintf("%-18s", fmt.Sprintf("Ctrl+K %s %s", subKey, kl)))
			body = append(body, " "+k+" "+lc.label)
		}
	}
	return body
}

func (m Model) helpModalMaxTop(totalLines int) int {
	avail := m.bodyHeight()
	if m.welcome != nil {
		avail = m.height
	}
	maxBody := max(1, avail-2)
	return max(0, totalLines-maxBody)
}

func (m *Model) scrollHelp(delta int) {
	maxTop := m.helpModalMaxTop(len(helpModalLines()))
	m.helpTop = max(0, min(maxTop, m.helpTop+delta))
}

func (m *Model) handleHelpKey(stroke, text string) {
	total := len(helpModalLines())
	maxTop := m.helpModalMaxTop(total)
	page := max(1, (m.bodyHeight()-2)/2)
	switch {
	case stroke == "esc" || stroke == "q" || text == "q":
		m.helpOpen = false
		m.helpTop = 0
	case stroke == "down" || stroke == "j" || stroke == "ctrl+n" || text == "j":
		m.helpTop = min(maxTop, m.helpTop+1)
	case stroke == "up" || stroke == "k" || stroke == "ctrl+p" || text == "k":
		m.helpTop = max(0, m.helpTop-1)
	case stroke == "pgdown" || stroke == "ctrl+d" || stroke == "space" || text == " ":
		m.helpTop = min(maxTop, m.helpTop+page)
	case stroke == "pgup" || stroke == "ctrl+u":
		m.helpTop = max(0, m.helpTop-page)
	case stroke == "home" || stroke == "g" || text == "g":
		m.helpTop = 0
	case stroke == "end" || stroke == "G" || text == "G":
		m.helpTop = maxTop
	}
}

// overlayHelp draws the full scrollable shortcuts cheatsheet modal (Ctrl+K ?).
func (m Model) overlayHelp(lines []string, w int) []string {
	if !m.helpOpen || w < 12 || len(lines) < 4 {
		return lines
	}
	inner := max(1, min(64, w-2))
	title := " Keyboard Shortcuts "

	body := helpModalLines()
	total := len(body)
	maxBody := max(1, len(lines)-2)
	top := max(0, min(m.helpTop, max(0, total-maxBody)))
	visible := body
	if total > maxBody {
		visible = body[top:min(total, top+maxBody)]
	}

	foot := " ↑/↓ scroll · Esc/q close "
	if total > maxBody {
		foot = fmt.Sprintf(" ↑/↓/PgUp/PgDn scroll · Esc/q close (%d-%d/%d) ", top+1, top+len(visible), total)
	}

	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}
	for _, b := range visible {
		box = append(box, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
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
		if lw := ansi.StringWidth(left); lw < col {
			left += editorBgStyle.Render(strings.Repeat(" ", col-lw))
		}
		right := ansi.TruncateLeft(out[r], col+bw, "")
		row := ansi.Truncate(left+b+right, w, "")
		if rw := ansi.StringWidth(row); rw < w {
			row += editorBgStyle.Render(strings.Repeat(" ", w-rw))
		}
		out[r] = row
	}
	return out
}
