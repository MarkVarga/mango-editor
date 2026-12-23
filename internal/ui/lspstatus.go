package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

var (
	lspPillReadyStyle = lipgloss.NewStyle().Background(lipgloss.Color("238")).Foreground(lipgloss.Color("114")).Bold(true)
	lspPillWarnStyle  = lipgloss.NewStyle().Background(lipgloss.Color("238")).Foreground(lipgloss.Color("220")).Bold(true)
	lspPillErrStyle   = lipgloss.NewStyle().Background(lipgloss.Color("238")).Foreground(lipgloss.Color("203")).Bold(true)
	lspPillDimStyle   = lipgloss.NewStyle().Background(lipgloss.Color("238")).Foreground(lipgloss.Color("245"))
)

func shortLSPName(name string) string {
	switch name {
	case "typescript-language-server":
		return "tsserver"
	case "vscode-eslint-language-server":
		return "eslint"
	case "golangci-lint-langserver":
		return "golangci"
	case "rust-analyzer":
		return "rust"
	case "yaml-language-server":
		return "yaml"
	case "bash-language-server":
		return "bash"
	case "lua-language-server":
		return "lua"
	default:
		return name
	}
}

// lspStatusPill returns the right-aligned status bar indicator for the active
// file's language server(s). Healthy/starting/multi-server states render as a
// compact clickable pill ("● gopls", "● LSP (2)", "◌ LSP…", "○ No LSP") so the
// status bar stays uncramped; actionable errors/crashes/install failures still
// surface their details when no transient editor status message is competing.
func (m Model) lspStatusPill(availWidth int) (text string, style lipgloss.Style, ok bool) {
	if m.buf == nil || m.lsp == nil {
		return "", statusStyle, false
	}
	specs := lsp.ServersForFile(m.buf.Path)
	if len(specs) == 0 {
		return "", statusStyle, false
	}
	readyCount := 0
	var readyName string
	starting := false
	failed := false
	alertText := ""
	for _, spec := range specs {
		st := m.lsp.state[spec.Name]
		switch {
		case st == "ready":
			readyCount++
			if readyName == "" {
				readyName = shortLSPName(spec.Name)
			}
		case st == "starting" || st == "installing…" || st == "stopping":
			starting = true
		case st == stateFailed:
			failed = true
			if alertText == "" && m.status == "" {
				f := m.lsp.failures[spec.Name]
				alertText = " " + fitFailure(spec.Name, f.reason, shortenHome(f.log), max(12, availWidth-2)) + " "
			}
		case strings.HasPrefix(st, "failed:") || strings.HasPrefix(st, "install failed") || strings.Contains(st, "exited") || strings.HasPrefix(st, "not installed:"):
			if strings.HasPrefix(st, "failed:") || strings.HasPrefix(st, "install failed") || strings.Contains(st, "exited") {
				failed = true
			}
			if alertText == "" && m.status == "" {
				alertText = " " + spec.Name + ": " + st + " "
			}
		}
	}
	if alertText != "" {
		st := lspPillDimStyle
		if failed {
			st = lspPillErrStyle
		}
		return alertText, st, true
	}
	switch {
	case starting:
		return " ◌ LSP… ", lspPillWarnStyle, true
	case failed:
		return " ⚠ LSP ", lspPillErrStyle, true
	case readyCount == 1:
		if len(readyName) <= 10 {
			return " ● " + readyName + " ", lspPillReadyStyle, true
		}
		return " ● LSP (1) ", lspPillReadyStyle, true
	case readyCount > 1:
		return fmt.Sprintf(" ● LSP (%d) ", readyCount), lspPillReadyStyle, true
	default:
		return " ○ No LSP ", lspPillDimStyle, true
	}
}

// lspStatusPillBounds returns the inclusive-start, exclusive-end X columns of
// the clickable LSP status pill on the bottom status bar row.
func (m Model) lspStatusPillBounds() (startX, endX int, ok bool) {
	if m.confirmPopupVisible() || m.smartSel != nil {
		return 0, 0, false
	}
	pill, _, has := m.lspStatusPill(m.width)
	if !has || pill == "" || m.width <= 0 {
		return 0, 0, false
	}
	pw := lipgloss.Width(pill)
	if pw >= m.width {
		return 0, m.width, true
	}
	return m.width - pw, m.width, true
}

func (m *Model) handleLSPStatusKey(stroke, text string) tea.Cmd {
	switch {
	case stroke == "esc" || stroke == "q" || text == "q" || stroke == "enter":
		m.lspPopOpen = false
		return nil
	case stroke == "r" || text == "r":
		m.lspPopOpen = false
		return m.restartLSPs()
	case stroke == "c" || text == "c":
		m.lspPopOpen = false
		m.openLSPConfigModal()
		return nil
	case stroke == "f" || text == "f":
		m.lspPopOpen = false
		m.openFormatPicker()
		return nil
	case stroke == "l" || text == "l":
		m.lspPopOpen = false
		m.openLinterPicker()
		return nil
	}
	m.lspPopOpen = false
	return nil
}

// overlayLSPStatus draws a compact floating card anchored above the bottom-right
// status bar listing all language servers for the active file and quick actions.
func (m Model) overlayLSPStatus(lines []string, w int) []string {
	if !m.lspPopOpen || m.buf == nil || m.lsp == nil || w < 24 || len(lines) < 5 {
		return lines
	}
	specs := lsp.ServersForFile(m.buf.Path)
	if len(specs) == 0 {
		return lines
	}

	inner := max(24, min(62, w-2))
	var rows []string
	for _, spec := range specs {
		st := m.lsp.state[spec.Name]
		if st == "" {
			st = "idle"
		}
		var dot string
		switch {
		case st == "ready":
			dot = lspPillReadyStyle.Background(pickBoxStyle.GetBackground()).Render("●")
		case st == "starting" || st == "installing…" || st == "stopping":
			dot = lspPillWarnStyle.Background(pickBoxStyle.GetBackground()).Render("◌")
		case st == stateFailed || strings.HasPrefix(st, "failed:") || strings.HasPrefix(st, "install failed") || strings.Contains(st, "exited"):
			dot = lspPillErrStyle.Background(pickBoxStyle.GetBackground()).Render("⚠")
		default:
			dot = lspPillDimStyle.Background(pickBoxStyle.GetBackground()).Render("○")
		}
		displayState := st
		if st == stateMissing {
			displayState = "not installed (Ctrl+R install)"
		} else if st == stateFailed {
			if f, ok := m.lsp.failures[spec.Name]; ok && f.reason != "" {
				displayState = "failed: " + f.reason
			}
		}
		var caps []string
		if c := m.lsp.clients[spec.Name]; c != nil && !c.Exited() && st == "ready" {
			if c.InlayHintProvider() {
				caps = append(caps, "inlay")
			}
			if c.SelectionRangeProvider() {
				caps = append(caps, "AST")
			}
		}
		capStr := ""
		if len(caps) > 0 {
			capStr = "  " + hintStyle.Render("["+strings.Join(caps, "·")+"]")
		}
		rows = append(rows, fmt.Sprintf(" %s %s  %s%s", dot, wkGroupStyle.Render(spec.Name), displayState, capStr))
		if st == stateFailed {
			if f, ok := m.lsp.failures[spec.Name]; ok && f.log != "" {
				rows = append(rows, "   "+hintStyle.Render("log: "+shortenHome(f.log)))
			}
		}
	}

	title := " Language Servers "
	foot := " r restart · c configure · f fmt · l linter · Esc "
	tTrunc := ansi.Truncate(title, inner, "")
	box := []string{pickBoxStyle.Render("╭" + tTrunc + strings.Repeat("─", max(0, inner-ansi.StringWidth(tTrunc))) + "╮")}
	for _, r := range rows {
		box = append(box, pickBoxStyle.Render("│")+boxFill(r, inner)+pickBoxStyle.Render("│"))
	}
	fTrunc := ansi.Truncate(foot, inner, "")
	box = append(box, pickBoxStyle.Render("╰"+fTrunc+strings.Repeat("─", max(0, inner-ansi.StringWidth(fTrunc)))+"╯"))

	bw := ansi.StringWidth(box[0])
	col := max(0, w-bw)
	startRow := max(0, len(lines)-len(box))
	out := append([]string(nil), lines...)
	for i, bRow := range box {
		r := startRow + i
		if r < 0 || r >= len(out) {
			continue
		}
		left := ansi.Truncate(out[r], col, "")
		if lw := ansi.StringWidth(left); lw < col {
			left += editorBgStyle.Render(strings.Repeat(" ", col-lw))
		}
		right := ansi.TruncateLeft(out[r], col+bw, "")
		out[r] = padRight(ansi.Truncate(left+bRow+right, w, ""), w)
	}
	return out
}
