package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	defaultActionTimeout = 10 * time.Second
	actionWaiting        = "loading code actions…"
	actionMaxRows        = 10
	actionMaxWidth       = 72
)

type actionItem struct {
	server string
	client *lsp.Client
	action lsp.CodeAction
}

type codeActionsMsg struct {
	seq   int
	items []actionItem
	err   error
}

type codeActionDoneMsg struct {
	seq    int
	title  string
	action lsp.CodeAction
	client *lsp.Client
	err    error
}

type actionMenu struct {
	items       []actionItem
	sel, top    int
	multiServer bool
}

func newActionMenu(items []actionItem) *actionMenu {
	servers := map[string]bool{}
	for _, it := range items {
		servers[it.server] = true
	}
	return &actionMenu{items: items, multiServer: len(servers) > 1}
}

func (a *actionMenu) key(stroke string) (chosen *actionItem, closed bool) {
	if len(a.items) == 0 {
		return nil, true
	}
	switch stroke {
	case "up", "ctrl+p":
		a.sel = max(0, a.sel-1)
	case "down", "ctrl+n":
		a.sel = min(len(a.items)-1, a.sel+1)
	case "home":
		a.sel = 0
	case "end":
		a.sel = len(a.items) - 1
	case "pgup":
		a.sel = max(0, a.sel-actionMaxRows)
	case "pgdown":
		a.sel = min(len(a.items)-1, a.sel+actionMaxRows)
	case "enter":
		it := a.items[a.sel]
		return &it, true
	case "esc":
		return nil, true
	default:
		return nil, false
	}
	if a.sel < a.top {
		a.top = a.sel
	}
	if a.sel >= a.top+actionMaxRows {
		a.top = a.sel - actionMaxRows + 1
	}
	return nil, false
}

func shortServerName(name string) string {
	switch name {
	case "vscode-eslint-language-server":
		return "eslint"
	case "typescript-language-server":
		return "ts"
	default:
		return name
	}
}

func (a *actionMenu) label(it actionItem) string {
	title := cleanSigLine(it.action.Title)
	if a.multiServer {
		srv := shortServerName(it.server)
		return title + " [" + srv + "]"
	}
	return title
}

func (a *actionMenu) lines(editorW int) []string {
	if editorW < 8 || len(a.items) == 0 {
		return nil
	}
	rows := min(len(a.items), actionMaxRows)
	top := max(0, min(a.top, len(a.items)-rows))
	title := fmt.Sprintf(" Code Actions (%d) ", len(a.items))
	foot := " ↑/↓ · Enter · Esc "
	inner := max(ansi.StringWidth(title), ansi.StringWidth(foot))
	labels := make([]string, rows)
	for i := 0; i < rows; i++ {
		labels[i] = a.label(a.items[top+i])
		inner = max(inner, ansi.StringWidth(labels[i])+2) // 2 = "▶ " or "  "
	}
	inner = max(1, min(inner, min(actionMaxWidth, editorW-2)))

	tTrunc := ansi.Truncate(title, inner, "")
	out := []string{pickBoxStyle.Render("┌" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "┐")}
	for i, lbl := range labels {
		idx := top + i
		prefix := "  "
		if idx == a.sel {
			prefix = "▶ "
		}
		row := ansi.Truncate(prefix+lbl, inner, "")
		row += strings.Repeat(" ", max(0, inner-ansi.StringWidth(row)))
		if idx == a.sel {
			row = pickSelStyle.Render(row)
		} else {
			row = boxFill(row, inner)
		}
		out = append(out, pickBoxStyle.Render("│")+row+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	out = append(out, pickBoxStyle.Render("└"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"┘"))
	return out
}

func (m Model) overlayActions(lines []string, w int) []string {
	if m.actions == nil || m.buf == nil {
		return lines
	}
	paneX, paneY, paneW, paneH := m.activePaneRect(w, len(lines))
	row := m.cur.Line - m.top
	col := m.gutterWidth() + visualCol(m.buf.Line(m.cur.Line), m.cur.Col) - m.lft
	box := m.actions.lines(paneW)
	return overlayBoxInPane(lines, box, w, paneX, paneY, paneW, paneH, row, col, false)
}

func diagOverlapsRange(d lsp.Diagnostic, r lsp.Range) bool {
	if d.Range.End.Line < r.Start.Line || d.Range.Start.Line > r.End.Line {
		return false
	}
	return true
}

// requestCodeActions queries all ready servers for the active file that offer
// codeActionProvider for the selection (or cursor position).
func (m *Model) requestCodeActions() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	specs := lsp.ServersForFile(m.buf.Path)
	if len(specs) == 0 {
		m.noLSPForFile()
		return nil
	}

	// Build LSP range from selection or cursor.
	startPos, endPos, hasSel := m.selection()
	if !hasSel {
		startPos, endPos = m.cur, m.cur
	}
	reqRange := lsp.Range{
		Start: lsp.Position{Line: startPos.Line, Character: lsp.RuneColToUTF16(m.buf.Line(startPos.Line), startPos.Col)},
		End:   lsp.Position{Line: endPos.Line, Character: lsp.RuneColToUTF16(m.buf.Line(endPos.Line), endPos.Col)},
	}

	type target struct {
		name   string
		client *lsp.Client
		diags  []lsp.Diagnostic
	}
	var targets []target
	anyReady := false
	for i, spec := range specs {
		c := m.lsp.clients[spec.Name]
		var synced bool
		if i == 0 {
			synced = m.lspSynced
		} else {
			_, synced = m.auxSynced[spec.Name]
		}
		if c == nil || c.Exited() || !synced {
			continue
		}
		anyReady = true
		if ok, _ := c.CodeActionProvider(); !ok {
			continue
		}
		var diags []lsp.Diagnostic
		for _, d := range m.lsp.diagsByServer[m.bufKey][spec.Name] {
			if diagOverlapsRange(d, reqRange) {
				diags = append(diags, d)
			}
		}
		targets = append(targets, target{name: spec.Name, client: c, diags: diags})
	}
	if !anyReady {
		m.status = "no code actions: " + specs[0].Name + " is not ready"
		return nil
	}
	if len(targets) == 0 {
		m.status = "no code actions: server does not offer them"
		return nil
	}

	m.actionSeq++
	m.defSeq++
	m.refSeq++
	m.hoverSeq++
	m.renameSeq++
	m.hover = nil
	m.endCompletion()
	m.endSignature()
	m.awaitingPaste = false
	m.actionWant = defRequest{tab: m.tab, version: m.buf.Version, cur: m.cur}
	m.status = actionWaiting

	seq, path := m.actionSeq, m.buf.Path
	ctx, cancel := m.lsp.startReq("codeaction", m.actionTimeout)
	return func() tea.Msg {
		defer cancel()
		var items []actionItem
		var firstErr error
		for _, tgt := range targets {
			acts, err := tgt.client.CodeAction(ctx, path, reqRange, tgt.diags)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			for _, a := range acts {
				items = append(items, actionItem{server: tgt.name, client: tgt.client, action: a})
			}
		}
		if len(items) == 0 && firstErr != nil {
			return codeActionsMsg{seq: seq, err: firstErr}
		}
		return codeActionsMsg{seq: seq, items: items}
	}
}

func actionRank(a lsp.CodeAction) int {
	if a.IsPreferred {
		return 0
	}
	if strings.HasPrefix(a.Kind, "quickfix") {
		return 1
	}
	if strings.HasPrefix(a.Kind, "source.fixAll") || strings.HasPrefix(a.Kind, "source.organizeImports") {
		return 2
	}
	return 3
}

func (m *Model) applyCodeActions(msg codeActionsMsg) {
	if msg.seq != m.actionSeq || m.pick != nil || m.rename != nil {
		return
	}
	m.actionSeq++
	if m.editorMovedFrom(m.actionWant) {
		if m.status == actionWaiting {
			m.status = ""
		}
		return
	}
	switch {
	case errors.Is(msg.err, context.DeadlineExceeded):
		m.status = "code actions failed: timed out"
	case msg.err != nil:
		m.status = "code actions failed: " + msg.err.Error()
	case len(msg.items) == 0:
		m.status = "no code actions available"
	default:
		slices.SortStableFunc(msg.items, func(a, b actionItem) int {
			return actionRank(a.action) - actionRank(b.action)
		})
		m.status = ""
		m.actions = newActionMenu(msg.items)
	}
}

func (m *Model) runCodeAction(it actionItem) tea.Cmd {
	act := it.action
	if act.Edit != nil {
		edits, files, cmd, err := m.applyWorkspaceEdit(*act.Edit)
		if err != nil {
			m.status = "code action failed: " + err.Error()
			return nil
		}
		m.status = formatActionApplied(act.Title, edits, files)
		if act.Command != nil {
			cmd = tea.Batch(cmd, m.execActionCommand(it.client, *act.Command, act.Title))
		}
		return cmd
	}

	_, canResolve := it.client.CodeActionProvider()
	if canResolve && len(act.Raw) > 0 && act.Command == nil {
		m.actionSeq++
		seq, timeout, parent := m.actionSeq, m.actionTimeout, m.lsp.ctx
		c := it.client
		m.status = "applying " + cleanSigLine(act.Title) + "…"
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(parent, timeout)
			defer cancel()
			resolved, err := c.ResolveCodeAction(ctx, act)
			return codeActionDoneMsg{seq: seq, title: act.Title, action: resolved, client: c, err: err}
		}
	}

	if act.Command != nil {
		return m.execActionCommand(it.client, *act.Command, act.Title)
	}
	m.status = "code action has no edit or command"
	return nil
}

func (m *Model) execActionCommand(c *lsp.Client, command lsp.Command, title string) tea.Cmd {
	m.actionSeq++
	seq, timeout, parent := m.actionSeq, m.actionTimeout, m.lsp.ctx
	m.status = "running " + cleanSigLine(title) + "…"
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		err := c.ExecuteCommand(ctx, command)
		return codeActionDoneMsg{seq: seq, title: title, client: c, err: err}
	}
}

func (m *Model) applyCodeActionDone(msg codeActionDoneMsg) tea.Cmd {
	if msg.seq != m.actionSeq {
		return nil
	}
	m.actionSeq++
	if msg.err != nil {
		m.status = "code action failed: " + msg.err.Error()
		return nil
	}
	if msg.action.Edit != nil {
		edits, files, cmd, err := m.applyWorkspaceEdit(*msg.action.Edit)
		if err != nil {
			m.status = "code action failed: " + err.Error()
			return nil
		}
		m.status = formatActionApplied(msg.title, edits, files)
		if msg.action.Command != nil {
			cmd = tea.Batch(cmd, m.execActionCommand(msg.client, *msg.action.Command, msg.title))
		}
		return cmd
	}
	if msg.action.Command != nil {
		return m.execActionCommand(msg.client, *msg.action.Command, msg.title)
	}
	if strings.HasPrefix(m.status, "running ") || strings.HasPrefix(m.status, "applying ") {
		m.status = "applied: " + cleanSigLine(msg.title)
	}
	return nil
}

func formatActionApplied(title string, edits, files int) string {
	t := cleanSigLine(title)
	if edits == 0 {
		return "applied: " + t
	}
	ew := "edits"
	if edits == 1 {
		ew = "edit"
	}
	fw := "files"
	if files == 1 {
		fw = "file"
	}
	return fmt.Sprintf("%s (%d %s in %d %s)", t, edits, ew, files, fw)
}
