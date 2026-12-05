package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"mango-editor/internal/lsp"
)

// leaderCmd is one entry in the declarative Ctrl+K leader table. The same
// table drives both key dispatch and the live Which-Key popup / help modal.
type leaderCmd struct {
	key       string // single keystroke after Ctrl+K (e.g. "p", "d", "?")
	group     string // display group in Which-Key
	label     string // short description
	needsFile bool   // requires an open buffer in the editor
	run       func(m *Model) tea.Cmd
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
	{key: "g", group: "Files & Search", label: "Go to Line", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		m.openGoToLine()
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
	{key: "B", group: "Files & Search", label: "Show/Hide file tree", run: func(m *Model) tea.Cmd {
		m.treeVisible = !m.treeVisible
		if !m.treeVisible && m.focus == focusTree {
			m.focus = focusEditor
		}
		m.scrollToCursor()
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
	{key: "]", group: "Files & Search", label: "Next tab", needsFile: true, run: func(m *Model) tea.Cmd {
		m.nextTab(1)
		return nil
	}},
	{key: "[", group: "Files & Search", label: "Previous tab", needsFile: true, run: func(m *Model) tea.Cmd {
		m.nextTab(-1)
		return nil
	}},

	// Code / LSP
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
	{key: "s", group: "Code / LSP", label: "Signature Help", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.requestSignatureHelp(true, lsp.SignatureHelpContext{
			TriggerKind: lsp.SigTriggerInvoked,
			IsRetrigger: m.sig != nil,
		})
	}},
	{key: "c", group: "Code / LSP", label: "Toggle line comment", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.toggleLineComment()
	}},
	{key: "=", group: "Code / LSP", label: "Format document", needsFile: true, run: func(m *Model) tea.Cmd {
		m.focus = focusEditor
		return m.requestFormat()
	}},
	{key: "e", group: "Code / LSP", label: "File errors (n/p)", needsFile: true, run: func(m *Model) tea.Cmd {
		m.enterDiagTransient()
		return nil
	}},
	{key: "E", group: "Code / LSP", label: "Project diagnostics", run: func(m *Model) tea.Cmd {
		m.openDiagPalette()
		return nil
	}},

	// Splits / Window
	{key: "v", group: "Splits", label: "Split vertical", needsFile: true, run: func(m *Model) tea.Cmd {
		m.splitOpen(splitVertical)
		return nil
	}},
	{key: "-", group: "Splits", label: "Split horizontal", needsFile: true, run: func(m *Model) tea.Cmd {
		m.splitOpen(splitHorizontal)
		return nil
	}},
	{key: "o", group: "Splits", label: "Switch pane (or ←/→/↑/↓)", run: func(m *Model) tea.Cmd {
		m.switchSplitPane()
		return nil
	}},
	{key: "x", group: "Splits", label: "Close split pane", run: func(m *Model) tea.Cmd {
		m.closeSplitPane()
		return nil
	}},

	// Help
	{key: "t", group: "Help", label: "Select theme", run: func(m *Model) tea.Cmd {
		m.openThemePicker()
		return nil
	}},
	{key: "?", group: "Help", label: "All shortcuts", run: func(m *Model) tea.Cmd {
		m.helpOpen = true
		return nil
	}},
}

// chordKey dispatches the key that follows Ctrl+K using leaderCommands.
// handled is false only when a global key (like Ctrl+Q or Ctrl+S) must run as usual.
func (m *Model) chordKey(stroke, text string) (cmd tea.Cmd, handled bool) {
	if stroke == "ctrl+k" {
		m.chordArmed = true
		m.status = chordWaiting
		return nil, true
	}
	m.chordArmed = false
	if stroke == "esc" {
		m.status = ""
		return nil, true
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
	case "tab":
		m.status = ""
		m.hover = nil
		m.nextTab(1)
		return nil, true
	case "shift+tab":
		m.status = ""
		m.hover = nil
		m.nextTab(-1)
		return nil, true
	}
	matchKey := stroke
	if len(text) == 1 && stroke == "shift+"+strings.ToLower(text) {
		matchKey = text
	}
	for _, lc := range leaderCommands {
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
// column while Ctrl+K is armed.
func (m Model) overlayWhichKey(lines []string, w int) []string {
	if !m.chordArmed || w < 12 || len(lines) < 3 {
		return lines
	}
	box := m.whichKeyLines(w, len(lines))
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

func (m Model) whichKeyLines(editorW, maxH int) []string {
	inner := max(1, editorW-2)
	title := " Ctrl+K — Which-Key "
	foot := " Press a key · Esc cancel "

	// Group commands in declaration order.
	var groups []string
	byGroup := map[string][]leaderCmd{}
	for _, lc := range leaderCommands {
		if _, seen := byGroup[lc.group]; !seen {
			groups = append(groups, lc.group)
		}
		byGroup[lc.group] = append(byGroup[lc.group], lc)
	}

	// Render into columns that fit inner width.
	colW := 26
	numCols := max(1, inner/colW)
	if numCols > 3 {
		numCols = 3
	}
	colW = max(12, inner/numCols)

	var body []string
	for _, g := range groups {
		body = append(body, " "+wkGroupStyle.Render(g))
		cmds := byGroup[g]
		for i := 0; i < len(cmds); i += numCols {
			var row strings.Builder
			for c := 0; c < numCols && i+c < len(cmds); c++ {
				lc := cmds[i+c]
				var entry string
				if lc.needsFile && m.buf == nil {
					entry = " " + wkDimStyle.Render(lc.key+"  "+lc.label)
				} else {
					entry = " " + wkKeyStyle.Render(lc.key) + "  " + lc.label
				}
				entry = ansi.Truncate(entry, colW-1, "")
				pad := max(0, colW-ansi.StringWidth(entry))
				row.WriteString(entry + strings.Repeat(" ", pad))
			}
			body = append(body, row.String())
		}
	}

	// When focused in the File Tree, also display direct tree shortcuts right in Which-Key.
	if m.focus == focusTree {
		body = append(body, " "+wkGroupStyle.Render("File Tree (direct keys)"))
		treeDirect := [][2]string{
			{"a", "New file"},
			{"A", "New folder"},
			{"r", "Rename (or F2)"},
			{"d", "Delete (or Del)"},
			{"?", "Tree shortcuts"},
		}
		for i := 0; i < len(treeDirect); i += numCols {
			var row strings.Builder
			for c := 0; c < numCols && i+c < len(treeDirect); c++ {
				td := treeDirect[i+c]
				entry := " " + wkKeyStyle.Render(td[0]) + "  " + td[1]
				entry = ansi.Truncate(entry, colW-1, "")
				pad := max(0, colW-ansi.StringWidth(entry))
				row.WriteString(entry + strings.Repeat(" ", pad))
			}
			body = append(body, row.String())
		}
	}

	maxBody := max(1, maxH-2)
	if len(body) > maxBody {
		body = body[:maxBody]
	}

	tTrunc := ansi.Truncate(title, inner, "")
	out := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}
	for _, b := range body {
		out = append(out, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	out = append(out, pickBoxStyle.Render("└"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"┘"))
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
	box := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}
	for _, b := range body {
		box = append(box, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("└"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"┘"))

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

// overlayHelp draws the full shortcuts cheatsheet modal (Ctrl+K ?).
func (m Model) overlayHelp(lines []string, w int) []string {
	if !m.helpOpen || w < 12 || len(lines) < 4 {
		return lines
	}
	inner := max(1, min(62, w-2))
	title := " Keyboard Shortcuts "
	foot := " Press any key or Esc to close "

	var body []string
	body = append(body, " "+wkGroupStyle.Render("Direct Shortcuts"))
	direct := [][2]string{
		{"Ctrl+S", "Save file"},
		{"Ctrl+Q", "Quit"},
		{"Ctrl+Z / Ctrl+Y", "Undo / Redo"},
		{"Ctrl+C / X / V / A", "Copy / Cut (or line) / Paste / Select all"},
		{"Ctrl+Space", "Completion"},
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
	}
	for _, tc := range treeCmds {
		k := wkKeyStyle.Render(fmt.Sprintf("%-18s", tc[0]))
		body = append(body, " "+k+" "+tc[1])
	}
	body = append(body, "")
	body = append(body, " "+wkGroupStyle.Render("Leader Commands (Ctrl+K …)"))
	for _, lc := range leaderCommands {
		k := wkKeyStyle.Render(fmt.Sprintf("%-18s", "Ctrl+K "+lc.key))
		body = append(body, " "+k+" "+lc.label)
	}

	maxBody := max(1, len(lines)-2)
	if len(body) > maxBody {
		body = body[:maxBody]
	}
	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}
	for _, b := range body {
		box = append(box, pickBoxStyle.Render("│")+boxFill(b, inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("└"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"┘"))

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
