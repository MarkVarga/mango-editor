package ui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"mango-editor/internal/lsp"
)

const (
	defaultFormatTimeout = 10 * time.Second
	formatWaiting        = "formatting…"
)

// formatMsg is a server's answer to textDocument/formatting.
type formatMsg struct {
	seq   int
	edits []lsp.TextEdit
	err   error
}

// formatOptions derives LSP FormattingOptions from the buffer's indentation style.
func formatOptions(m *Model) lsp.FormattingOptions {
	unit := detectIndentUnit(m.buf)
	if unit == "\t" {
		return lsp.FormattingOptions{TabSize: 4, InsertSpaces: false}
	}
	return lsp.FormattingOptions{TabSize: len([]rune(unit)), InsertSpaces: true}
}

// requestFormat asks the first ready language server for the active file that
// advertises documentFormattingProvider to format the document (Ctrl+K =).
func (m *Model) requestFormat() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	specs := lsp.ServersForFile(m.buf.Path)
	if len(specs) == 0 {
		m.status = "no language server for this file"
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
		m.status = "language server not ready"
		return nil
	}
	if client == nil {
		m.status = "language server does not support formatting"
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
		return formatMsg{seq: seq, edits: edits, err: err}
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
		if errors.Is(msg.err, context.DeadlineExceeded) {
			m.status = "format timed out"
		} else {
			m.status = "format: " + msg.err.Error()
		}
		return nil
	}
	if len(msg.edits) == 0 {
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
	m.status = "formatted"
	return scheduleHighlight(m.buf, m.buf.Version)
}
