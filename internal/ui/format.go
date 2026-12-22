package ui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	defaultFormatTimeout = 10 * time.Second
	formatWaiting        = "formatting…"
)

// formatMsg is a server's answer to textDocument/formatting.
type formatMsg struct {
	seq       int
	edits     []lsp.TextEdit
	err       error
	saveAfter bool
}

func (m Model) tabWidth() int {
	if m.tab != nil && m.tab.ec.TabWidth > 0 {
		return m.tab.ec.TabWidth
	}
	if m.cfg.TabWidth > 0 {
		return m.cfg.TabWidth
	}
	return tabWidth
}

// formatOptions derives LSP FormattingOptions from the buffer's indentation style.
func formatOptions(m *Model) lsp.FormattingOptions {
	unit := m.indentUnit()
	if unit == "\t" {
		return lsp.FormattingOptions{TabSize: m.tabWidth(), InsertSpaces: false}
	}
	return lsp.FormattingOptions{TabSize: len([]rune(unit)), InsertSpaces: true}
}

// requestFormat asks the first ready language server for the active file that
// advertises documentFormattingProvider to format the document (Ctrl+K =).
func (m *Model) requestFormat() tea.Cmd {
	return m.requestFormatInternal(false)
}

// saveCmd saves the active file, running LSP formatting first when
// config.FormatOnSave is enabled and a ready formatter is available.
func (m *Model) saveCmd() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	if !m.cfg.FormatOnSave {
		m.save()
		return nil
	}
	// External-modification guard always runs before formatting/saving.
	if !m.overwriteArmed {
		if st, err := m.buf.CheckDisk(); err == nil && st == buffer.DiskModified {
			m.overwriteArmed = true
			m.tab.diskWarned = true
			m.status = overwritePrompt
			return nil
		}
	}
	if cmd := m.requestFormatInternal(true); cmd != nil {
		return cmd
	}
	m.saveForce()
	return nil
}

func (m *Model) requestFormatInternal(saveAfter bool) tea.Cmd {
	if m.buf == nil {
		return nil
	}
	// Check user-configured external formatter for this extension first.
	ext := strings.ToLower(filepath.Ext(m.buf.Path))
	if ext != "" {
		if fc, ok := m.cfg.CustomFormatters[ext]; ok && !strings.EqualFold(fc.Command, "lsp") {
			return m.runExternalFormatter(fc, saveAfter)
		}
	}
	specs := lsp.ServersForFile(m.buf.Path)
	if len(specs) == 0 {
		if !saveAfter {
			m.noLSPForFile()
		}
		return nil
	}

	var client *lsp.Client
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
		if c.DocumentFormattingProvider() {
			client = c
			break
		}
	}
	if !anyReady {
		if !saveAfter {
			m.status = "language server not ready"
		}
		return nil
	}
	if client == nil {
		if !saveAfter {
			m.openFormatPicker()
			m.status = "language server does not support formatting"
		}
		return nil
	}

	m.formatSeq++
	seq := m.formatSeq
	m.formatWant = defRequest{tab: m.tab, version: m.buf.Version}
	m.status = formatWaiting

	path := m.buf.Path
	opts := formatOptions(m)
	timeout := m.formatTimeout
	if timeout <= 0 {
		timeout = defaultFormatTimeout
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		edits, err := client.Format(ctx, path, opts)
		return formatMsg{seq: seq, edits: edits, err: err, saveAfter: saveAfter}
	}
}

// applyFormat applies the formatting edits if the reply is still current.
func (m *Model) applyFormat(msg formatMsg) tea.Cmd {
	if msg.seq != m.formatSeq {
		return nil
	}
	if m.tab != m.formatWant.tab || m.buf == nil || m.buf.Version != m.formatWant.version {
		return nil
	}
	if msg.err != nil {
		if msg.saveAfter {
			m.saveForce()
			return nil
		}
		if errors.Is(msg.err, context.DeadlineExceeded) {
			m.status = "format timed out"
		} else {
			m.status = "format: " + msg.err.Error()
		}
		return nil
	}
	if len(msg.edits) == 0 {
		if msg.saveAfter {
			m.saveForce()
			return nil
		}
		m.status = "already formatted"
		return nil
	}

	redits := make([]redit, len(msg.edits))
	for i, e := range msg.edits {
		redits[i] = toRedit(m.buf, e)
	}
	m.clearSelection()
	m.snip = nil
	m.endCompletion()
	m.endSignature()
	applyAll(m.buf, redits, -1)
	m.cur = m.buf.Clamp(m.cur)
	m.scrollToCursor()
	if msg.saveAfter {
		m.saveForce()
	} else {
		m.status = "formatted"
	}
	return scheduleHighlight(m.buf, m.buf.Version)
}
