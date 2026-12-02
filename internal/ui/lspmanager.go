package ui

import (
	"context"
	"sort"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"vsgo/internal/lsp"
)

const (
	serverStartTimeout = 15 * time.Second
	shutdownBudget     = 2 * time.Second
)

// lspManager owns the running language servers (one per server name) and
// the latest diagnostics per file. It is only touched from Update.
type lspManager struct {
	root    string
	resolve func(lsp.ServerSpec) (string, error)
	clients map[string]*lsp.Client
	state   map[string]string           // server name -> "starting", "ready", ...
	diags   map[string][]lsp.Diagnostic // lsp.Canonical(path) -> diagnostics
}

func newLSPManager(root string) *lspManager {
	return &lspManager{
		root:    root,
		resolve: lsp.Resolve,
		clients: map[string]*lsp.Client{},
		state:   map[string]string{},
		diags:   map[string][]lsp.Diagnostic{},
	}
}

type serverStartedMsg struct {
	name   string
	client *lsp.Client
	err    error
}

type diagnosticsMsg struct {
	name   string
	client *lsp.Client
	params lsp.PublishDiagnosticsParams
}

type serverExitedMsg struct{ name string }

func startServer(spec lsp.ServerSpec, exe, root string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), serverStartTimeout)
		defer cancel()
		c, err := lsp.Start(ctx, exe, spec, root)
		return serverStartedMsg{name: spec.Name, client: c, err: err}
	}
}

// waitDiagnostics delivers the next diagnostics batch; Update re-arms it.
func waitDiagnostics(name string, c *lsp.Client) tea.Cmd {
	return func() tea.Msg {
		p, ok := <-c.Diagnostics()
		if !ok {
			return serverExitedMsg{name: name}
		}
		return diagnosticsMsg{name: name, client: c, params: p}
	}
}

func (lm *lspManager) handle(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case serverStartedMsg:
		if msg.err != nil {
			lm.state[msg.name] = "failed: " + msg.err.Error()
			return nil, true
		}
		lm.clients[msg.name] = msg.client
		lm.state[msg.name] = "ready"
		return waitDiagnostics(msg.name, msg.client), true
	case diagnosticsMsg:
		lm.diags[lsp.Canonical(lsp.URIToPath(msg.params.URI))] = msg.params.Diagnostics
		return waitDiagnostics(msg.name, msg.client), true
	case serverExitedMsg:
		lm.state[msg.name] = "exited (log: " + lsp.LogPath(msg.name) + ")"
		return nil, true
	}
	return nil, false
}

// shutdownAll stops every server in parallel within shutdownBudget.
func (lm *lspManager) shutdownAll() {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownBudget)
	defer cancel()
	var wg sync.WaitGroup
	for _, c := range lm.clients {
		wg.Add(1)
		go func(c *lsp.Client) {
			defer wg.Done()
			c.Shutdown(ctx)
		}(c)
	}
	wg.Wait()
}

// syncLSP brings the server for the open buffer up to date: starts it,
// sends didOpen once per opened file, then didChange whenever the buffer
// version moved. Called after every Update.
func (m *Model) syncLSP() tea.Cmd {
	if m.buf == nil {
		return nil
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		return nil
	}
	c := m.lsp.clients[spec.Name]
	if c == nil {
		if _, seen := m.lsp.state[spec.Name]; seen {
			return nil // starting, failed or not installed
		}
		exe, err := m.lsp.resolve(spec)
		if err != nil {
			m.lsp.state[spec.Name] = "not installed: " + spec.InstallHint
			return nil
		}
		m.lsp.state[spec.Name] = "starting"
		return startServer(spec, exe, m.lsp.root)
	}
	if c.Exited() {
		return nil
	}
	switch {
	case !m.lspSynced:
		c.DidOpen(m.buf.Path, spec.LanguageID, m.buf.Version, m.buf.Text())
		m.lspSynced, m.lspVersion = true, m.buf.Version
	case m.lspVersion != m.buf.Version:
		c.DidChange(m.buf.Path, m.buf.Version, m.buf.Text())
		m.lspVersion = m.buf.Version
	}
	return nil
}

func (m *Model) notifySaved() {
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		return
	}
	if c := m.lsp.clients[spec.Name]; c != nil && m.lspSynced && !c.Exited() {
		m.syncLSP() // didChange must precede didSave
		c.DidSave(m.buf.Path)
	}
}

// serverStatus is the status-bar text for the open buffer's server.
func (m Model) serverStatus() string {
	if m.buf == nil {
		return ""
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		return ""
	}
	if st := m.lsp.state[spec.Name]; st != "" {
		return spec.Name + ": " + st
	}
	return ""
}

type diag struct {
	col, severity int
	msg           string
}

// diagnosticsAt returns the diagnostics starting on line of the open buffer,
// columns converted to runes, most severe first.
func (m Model) diagnosticsAt(line int) []diag {
	if m.buf == nil || line >= m.buf.LineCount() {
		return nil
	}
	var out []diag
	for _, d := range m.lsp.diags[m.bufKey] {
		if d.Range.Start.Line != line {
			continue
		}
		sev := d.Severity
		if sev == 0 {
			sev = lsp.SeverityError
		}
		out = append(out, diag{
			col:      lsp.UTF16ToRuneCol(m.buf.Line(line), d.Range.Start.Character),
			severity: sev,
			msg:      d.Message,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].severity < out[j].severity })
	return out
}
