package ui

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"vsgo/internal/lsp"
)

const (
	serverStartTimeout = 15 * time.Second
	shutdownBudget     = 2 * time.Second
)

// lspManager owns the running language servers (one per server name) and
// the latest diagnostics per file. The maps are only touched from Update;
// server starts run in tea.Cmd goroutines and coordinate through mu/closed.
type lspManager struct {
	root      string
	resolve   func(lsp.ServerSpec) (string, error)
	installer serverInstaller // nil: missing servers only get a hint
	clients   map[string]*lsp.Client
	state     map[string]string           // server name -> "starting", "ready", ...
	diags     map[string][]lsp.Diagnostic // lsp.Canonical(path) -> diagnostics
	failures  map[string]installFailure   // server name -> why its install failed

	ctx      context.Context // cancelled on quit: aborts starts in progress
	cancel   context.CancelFunc
	mu       sync.Mutex
	closed   bool
	starting sync.WaitGroup
}

func newLSPManager(root string) *lspManager {
	ctx, cancel := context.WithCancel(context.Background())
	return &lspManager{
		ctx:      ctx,
		cancel:   cancel,
		root:     root,
		resolve:  lsp.Resolve,
		clients:  map[string]*lsp.Client{},
		state:    map[string]string{},
		diags:    map[string][]lsp.Diagnostic{},
		failures: map[string]installFailure{},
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

var errQuitting = errors.New("editor is quitting")

// startServer starts a server in a tea.Cmd goroutine. A start still in
// progress at quit is cancelled; one that completes just after quit is shut
// down here, so no server outlives the editor.
func (lm *lspManager) startServer(spec lsp.ServerSpec, exe string) tea.Cmd {
	lm.starting.Add(1)
	return func() tea.Msg {
		defer lm.starting.Done()
		ctx, cancel := context.WithTimeout(lm.ctx, serverStartTimeout)
		defer cancel()
		c, err := lsp.Start(ctx, exe, spec, lm.root)
		if err != nil {
			return serverStartedMsg{name: spec.Name, err: err}
		}
		lm.mu.Lock()
		closed := lm.closed
		lm.mu.Unlock()
		if closed {
			sctx, scancel := context.WithTimeout(context.Background(), shutdownBudget)
			defer scancel()
			c.Shutdown(sctx)
			return serverStartedMsg{name: spec.Name, err: errQuitting}
		}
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
	case serverInstalledMsg:
		return lm.handleInstalled(msg), true
	case serverExitedMsg:
		lm.state[msg.name] = "exited (log: " + lsp.LogPath(msg.name) + ")"
		return nil, true
	}
	return nil, false
}

// close marks the manager closed and cancels starts in progress. It must
// run in Update; it returns the clients to stop, so the shutdown goroutine
// never reads the clients map while Update may still write it.
func (lm *lspManager) close() []*lsp.Client {
	lm.mu.Lock()
	lm.closed = true
	lm.mu.Unlock()
	lm.cancel()
	clients := make([]*lsp.Client, 0, len(lm.clients))
	for _, c := range lm.clients {
		clients = append(clients, c)
	}
	return clients
}

// shutdownAll closes the manager and stops every server (tests and quit).
func (lm *lspManager) shutdownAll() { lm.stop(lm.close()) }

// stop shuts the given clients down in parallel and waits for starts in
// progress to wind down, all within shutdownBudget.
func (lm *lspManager) stop(clients []*lsp.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownBudget)
	defer cancel()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		done := make(chan struct{})
		go func() { lm.starting.Wait(); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
		}
	}()
	for _, c := range clients {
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
		exe, err := m.lsp.find(spec)
		if err != nil {
			if m.lsp.installer != nil && spec.Mason != "" {
				m.lsp.state[spec.Name] = stateMissing // the status bar asks
			} else {
				m.lsp.state[spec.Name] = "not installed: " + spec.InstallHint
			}
			return nil
		}
		m.lsp.state[spec.Name] = "starting"
		return m.lsp.startServer(spec, exe)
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

// serverStatus is the status-bar text for the open buffer's server, fitted
// into width cells.
func (m Model) serverStatus(width int) string {
	if m.buf == nil {
		return ""
	}
	spec, ok := lsp.ForFile(m.buf.Path)
	if !ok {
		return ""
	}
	if st := m.lsp.state[spec.Name]; st == stateMissing {
		return spec.Name + " is not installed. Ctrl+R install · Esc not now"
	} else if st == stateFailed {
		f := m.lsp.failures[spec.Name]
		return fitFailure(spec.Name, f.reason, shortenHome(f.log), width)
	} else if st != "" {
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
