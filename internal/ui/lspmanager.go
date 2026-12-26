package ui

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

const (
	serverStartTimeout = 45 * time.Second
	pullDiagTimeout    = 10 * time.Second
	pullDiagDebounce   = 300 * time.Millisecond
	shutdownBudget     = 2 * time.Second
)

// lspManager owns the running language servers (one per server name) and
// the latest diagnostics per file. The maps are only touched from Update;
// server starts run in tea.Cmd goroutines and coordinate through mu/closed.
type lspManager struct {
	root          string
	resolve       func(lsp.ServerSpec) (string, error)
	installer     serverInstaller // nil: missing servers only get a hint
	clients       map[string]*lsp.Client
	state         map[string]string                      // server name -> "starting", "ready", ...
	diags         map[string][]lsp.Diagnostic            // lsp.Canonical(path) -> merged diagnostics
	diagsByServer map[string]map[string][]lsp.Diagnostic // file key -> server name -> diagnostics
	diagsByLine   map[string]map[int]int                 // file key -> 0-based line -> worst severity
	diagWorst     map[string]int                         // file key -> worst severity across file
	failures      map[string]installFailure              // server name -> why its install failed
	pullDiagSeq   map[string]int                         // "server\x00fileKey" -> latest debounce seq

	reqMu      sync.Mutex
	reqCancels map[string]context.CancelFunc // slot -> cancel func of in-flight LSP request

	ctx      context.Context // cancelled on quit: aborts starts in progress
	cancel   context.CancelFunc
	gen      int // incremented on restartLSPs to ignore stale start/exit/diag messages
	mu       sync.Mutex
	closed   bool
	starting sync.WaitGroup
}

func newLSPManager(root string) *lspManager {
	ctx, cancel := context.WithCancel(context.Background())
	return &lspManager{
		ctx:           ctx,
		cancel:        cancel,
		root:          root,
		resolve:       lsp.Resolve,
		clients:       map[string]*lsp.Client{},
		state:         map[string]string{},
		diags:         map[string][]lsp.Diagnostic{},
		diagsByServer: map[string]map[string][]lsp.Diagnostic{},
		diagsByLine:   map[string]map[int]int{},
		diagWorst:     map[string]int{},
		failures:      map[string]installFailure{},
		pullDiagSeq:   map[string]int{},
		reqCancels:    map[string]context.CancelFunc{},
	}
}

// startReq cancels any previous in-flight request in slot (sending
// $/cancelRequest to the server) and returns a fresh timeout context derived
// from lm.ctx. Callers should defer the returned cancel func.
func (lm *lspManager) startReq(slot string, timeout time.Duration) (context.Context, context.CancelFunc) {
	if lm == nil {
		return context.WithTimeout(context.Background(), timeout)
	}
	ctx, cancel := context.WithTimeout(lm.ctx, timeout)
	lm.reqMu.Lock()
	prev := lm.reqCancels[slot]
	if lm.reqCancels == nil {
		lm.reqCancels = map[string]context.CancelFunc{}
	}
	lm.reqCancels[slot] = cancel
	lm.reqMu.Unlock()
	if prev != nil {
		prev()
	}
	return ctx, cancel
}

// cancelReq cancels the in-flight request in slot, if any.
func (lm *lspManager) cancelReq(slot string) {
	if lm == nil {
		return
	}
	lm.reqMu.Lock()
	prev := lm.reqCancels[slot]
	delete(lm.reqCancels, slot)
	lm.reqMu.Unlock()
	if prev != nil {
		prev()
	}
}

// cancelAllReqs cancels every tracked in-flight request.
func (lm *lspManager) cancelAllReqs() {
	if lm == nil {
		return
	}
	lm.reqMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(lm.reqCancels))
	for k, fn := range lm.reqCancels {
		if fn != nil {
			cancels = append(cancels, fn)
		}
		delete(lm.reqCancels, k)
	}
	lm.reqMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

type serverStartedMsg struct {
	name   string
	gen    int
	client *lsp.Client
	err    error
}

type diagnosticsMsg struct {
	name   string
	client *lsp.Client
	pulled bool // true when fetched via textDocument/diagnostic (don't re-arm waitDiagnostics)
	params lsp.PublishDiagnosticsParams
}

type serverExitedMsg struct {
	name   string
	client *lsp.Client
}

// lspStoppedMsg is sent once old language servers have finished shutting down
// during a restart, allowing syncLSP to start fresh instances.
type lspStoppedMsg struct {
	gen   int
	names []string
}

var errQuitting = errors.New("editor is quitting")

// startServer starts a server in a tea.Cmd goroutine. A start still in
// progress at quit is cancelled; one that completes just after quit is shut
// down here, so no server outlives the editor.
func (lm *lspManager) startServer(spec lsp.ServerSpec, exe string) tea.Cmd {
	gen := lm.gen
	lm.starting.Add(1)
	return func() tea.Msg {
		defer lm.starting.Done()
		ctx, cancel := context.WithTimeout(lm.ctx, serverStartTimeout)
		defer cancel()
		c, err := lsp.Start(ctx, exe, spec, lm.root)
		if err != nil {
			return serverStartedMsg{name: spec.Name, gen: gen, err: err}
		}
		lm.mu.Lock()
		closed := lm.closed
		lm.mu.Unlock()
		if closed {
			sctx, scancel := context.WithTimeout(context.Background(), shutdownBudget)
			defer scancel()
			c.Shutdown(sctx)
			return serverStartedMsg{name: spec.Name, gen: gen, err: errQuitting}
		}
		return serverStartedMsg{name: spec.Name, gen: gen, client: c, err: err}
	}
}

// waitDiagnostics delivers the next diagnostics batch; Update re-arms it.
func waitDiagnostics(name string, c *lsp.Client) tea.Cmd {
	return func() tea.Msg {
		p, ok := <-c.Diagnostics()
		if !ok {
			return serverExitedMsg{name: name, client: c}
		}
		return diagnosticsMsg{name: name, client: c, params: p}
	}
}

type applyEditMsg struct {
	name   string
	client *lsp.Client
	edit   lsp.WorkspaceEdit
}

func waitApplyEdit(name string, c *lsp.Client) tea.Cmd {
	return func() tea.Msg {
		we, ok := <-c.ApplyEdits()
		if !ok {
			return nil
		}
		return applyEditMsg{name: name, client: c, edit: we}
	}
}

type pullDiagDebounceMsg struct {
	key    string
	seq    int
	name   string
	client *lsp.Client
	path   string
}

// pullDiagnostics requests diagnostics via LSP 3.17 textDocument/diagnostic,
// cancelling any superseded pull request for the same server and file.
func (lm *lspManager) pullDiagnostics(name string, c *lsp.Client, path string) tea.Cmd {
	slot := "pulldiag:" + name + ":" + lsp.Canonical(path)
	ctx, cancel := lm.startReq(slot, pullDiagTimeout)
	return func() tea.Msg {
		defer cancel()
		items, err := c.PullDiagnostics(ctx, path)
		if err != nil {
			return nil
		}
		return diagnosticsMsg{
			name:   name,
			client: c,
			pulled: true,
			params: lsp.PublishDiagnosticsParams{
				URI:         lsp.PathToURI(lsp.Canonical(path)),
				Diagnostics: items,
			},
		}
	}
}

// schedulePullDiagnostics debounces textDocument/diagnostic after didChange
// bursts so rapid typing does not flood the server with full-file lint runs.
func (lm *lspManager) schedulePullDiagnostics(name string, c *lsp.Client, path string) tea.Cmd {
	fileKey := lsp.Canonical(path)
	key := name + "\x00" + fileKey
	lm.cancelReq("pulldiag:" + name + ":" + fileKey)
	if lm.pullDiagSeq == nil {
		lm.pullDiagSeq = map[string]int{}
	}
	lm.pullDiagSeq[key]++
	seq := lm.pullDiagSeq[key]
	return tea.Tick(pullDiagDebounce, func(time.Time) tea.Msg {
		return pullDiagDebounceMsg{key: key, seq: seq, name: name, client: c, path: path}
	})
}

func (lm *lspManager) setDiagnostics(serverName, fileKey string, list []lsp.Diagnostic) {
	bySrv := lm.diagsByServer[fileKey]
	if bySrv == nil {
		bySrv = map[string][]lsp.Diagnostic{}
		lm.diagsByServer[fileKey] = bySrv
	}
	bySrv[serverName] = list
	names := make([]string, 0, len(bySrv))
	for n := range bySrv {
		names = append(names, n)
	}
	sort.Strings(names)
	var merged []lsp.Diagnostic
	for _, n := range names {
		merged = append(merged, bySrv[n]...)
	}
	lm.diags[fileKey] = merged
	lm.rebuildDiagIndex(fileKey, merged)
}

func (lm *lspManager) rebuildDiagIndex(fileKey string, list []lsp.Diagnostic) {
	if lm.diagsByLine == nil {
		lm.diagsByLine = map[string]map[int]int{}
	}
	if lm.diagWorst == nil {
		lm.diagWorst = map[string]int{}
	}
	if len(list) == 0 {
		delete(lm.diagsByLine, fileKey)
		delete(lm.diagWorst, fileKey)
		return
	}
	byLine := make(map[int]int, len(list))
	worst := 0
	for _, d := range list {
		sev := d.Severity
		if sev == 0 {
			sev = lsp.SeverityError
		}
		ln := d.Range.Start.Line
		if cur := byLine[ln]; cur == 0 || sev < cur {
			byLine[ln] = sev
		}
		if worst == 0 || sev < worst {
			worst = sev
		}
	}
	lm.diagsByLine[fileKey] = byLine
	lm.diagWorst[fileKey] = worst
}

func (lm *lspManager) clearServerDiagnostics(serverName, fileKey string) {
	bySrv := lm.diagsByServer[fileKey]
	if bySrv == nil {
		return
	}
	if _, ok := bySrv[serverName]; !ok {
		return
	}
	delete(bySrv, serverName)
	if len(bySrv) == 0 {
		delete(lm.diagsByServer, fileKey)
		delete(lm.diags, fileKey)
		delete(lm.diagsByLine, fileKey)
		delete(lm.diagWorst, fileKey)
		return
	}
	names := make([]string, 0, len(bySrv))
	for n := range bySrv {
		names = append(names, n)
	}
	sort.Strings(names)
	var merged []lsp.Diagnostic
	for _, n := range names {
		merged = append(merged, bySrv[n]...)
	}
	lm.diags[fileKey] = merged
	lm.rebuildDiagIndex(fileKey, merged)
}

func (lm *lspManager) handle(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case serverStartedMsg:
		if msg.gen != lm.gen {
			if msg.client != nil {
				return shutdownClientsCmd([]*lsp.Client{msg.client}, 0, nil), true
			}
			return nil, true
		}
		if msg.err != nil {
			lm.state[msg.name] = "failed: " + msg.err.Error()
			return nil, true
		}
		lm.clients[msg.name] = msg.client
		lm.state[msg.name] = "ready"
		return tea.Batch(waitDiagnostics(msg.name, msg.client), waitApplyEdit(msg.name, msg.client)), true
	case pullDiagDebounceMsg:
		if lm.clients[msg.name] != msg.client || msg.client.Exited() {
			return nil, true
		}
		if lm.pullDiagSeq[msg.key] != msg.seq {
			return nil, true
		}
		return lm.pullDiagnostics(msg.name, msg.client, msg.path), true
	case diagnosticsMsg:
		if lm.clients[msg.name] != msg.client {
			return nil, true
		}
		lm.setDiagnostics(msg.name, lsp.Canonical(lsp.URIToPath(msg.params.URI)), msg.params.Diagnostics)
		if msg.pulled {
			return nil, true
		}
		return waitDiagnostics(msg.name, msg.client), true
	case serverInstalledMsg:
		return lm.handleInstalled(msg), true
	case serverExitedMsg:
		if lm.clients[msg.name] != msg.client {
			return nil, true
		}
		lm.state[msg.name] = "exited (log: " + lsp.LogPath(msg.name) + ")"
		return nil, true
	case lspStoppedMsg:
		if msg.gen != lm.gen {
			return nil, true
		}
		for _, name := range msg.names {
			if lm.state[name] == "stopping" {
				delete(lm.state, name)
			}
		}
		return nil, true
	}
	return nil, false
}

func shutdownClientsCmd(clients []*lsp.Client, gen int, names []string) tea.Cmd {
	if len(clients) == 0 {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownBudget)
		defer cancel()
		var wg sync.WaitGroup
		for _, c := range clients {
			wg.Add(1)
			go func(c *lsp.Client) {
				defer wg.Done()
				c.Shutdown(ctx)
			}(c)
		}
		wg.Wait()
		if len(names) > 0 {
			return lspStoppedMsg{gen: gen, names: names}
		}
		return nil
	}
}

// restartLSPs cleanly shuts down all running language servers, clears cached
// diagnostics and per-tab sync flags, and triggers fresh server starts once
// shutdown completes so the status bar reflects stopping -> starting -> ready
// and syncLSP re-sends didOpen for every matching open tab.
func (m *Model) restartLSPs() tea.Cmd {
	if m.lsp == nil {
		m.status = "no active language servers to restart"
		return nil
	}
	oldClients := make([]*lsp.Client, 0, len(m.lsp.clients))
	oldNames := make([]string, 0, len(m.lsp.clients))
	for name, c := range m.lsp.clients {
		oldNames = append(oldNames, name)
		if c != nil {
			oldClients = append(oldClients, c)
		}
	}
	sort.Strings(oldNames)

	hasMatchingTab := false
	for _, t := range m.tabs {
		t.lspSynced = false
		t.lspVersion = 0
		t.auxSynced = nil
		if len(lsp.ServersForFile(t.buf.Path)) > 0 {
			hasMatchingTab = true
		}
	}

	if len(oldClients) == 0 && len(m.lsp.state) == 0 && !hasMatchingTab {
		m.status = "no active language servers to restart"
		return nil
	}

	m.lsp.gen++
	gen := m.lsp.gen
	m.lsp.cancelAllReqs()
	m.lsp.clients = map[string]*lsp.Client{}
	m.lsp.state = map[string]string{}
	m.lsp.failures = map[string]installFailure{}
	m.lsp.diags = map[string][]lsp.Diagnostic{}
	m.lsp.diagsByServer = map[string]map[string][]lsp.Diagnostic{}
	m.lsp.diagsByLine = map[string]map[int]int{}
	m.lsp.diagWorst = map[string]int{}
	m.lsp.pullDiagSeq = map[string]int{}

	// Mark running servers as "stopping" while they shut down so the status bar
	// shows the transition and syncLSP waits before starting fresh instances.
	for _, name := range oldNames {
		m.lsp.state[name] = "stopping"
	}

	// Drop popups and in-flight requests bound to the previous server generation.
	m.hover = nil
	m.diagPop = nil
	m.diagMode = false
	m.diagList = nil
	m.actions = nil
	m.pick = nil
	m.rename = nil
	m.endCompletion()
	m.endSignature()
	m.defSeq++
	m.refSeq++
	m.hoverSeq++
	m.renameSeq++
	m.actionSeq++
	m.formatSeq++
	m.smartSelSeq++

	switch len(oldNames) {
	case 0:
		m.status = "restarting language servers..."
	case 1:
		m.status = "stopping " + oldNames[0] + "..."
	default:
		m.status = "stopping language servers..."
	}

	return shutdownClientsCmd(oldClients, gen, oldNames)
}

// close marks the manager closed and cancels starts in progress. It must
// run in Update; it returns the clients to stop, so the shutdown goroutine
// never reads the clients map while Update may still write it.
func (lm *lspManager) close() []*lsp.Client {
	lm.mu.Lock()
	lm.closed = true
	lm.mu.Unlock()
	lm.cancelAllReqs()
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

// syncLSP brings the servers up to date with every open tab: starts each
// tab's server, sends didOpen once per tab, then didChange whenever that
// tab's buffer version moved. Called after every Update.
func (m *Model) syncLSP() tea.Cmd {
	var cmds []tea.Cmd
	for _, t := range m.tabs {
		if c := m.syncTab(t); c != nil {
			cmds = append(cmds, c)
		}
	}
	return tea.Batch(cmds...)
}

const maxIncrementalDidChangeOps = 64

func sendDidChange(c *lsp.Client, b *buffer.Buffer, prevVersion int) {
	if c.SupportsIncrementalSync() {
		if deltas, ok := b.ChangesSince(prevVersion); ok && len(deltas) > 0 && len(deltas) <= maxIncrementalDidChangeOps {
			changes := make([]lsp.ContentChange, len(deltas))
			for i, d := range deltas {
				r := lsp.Range{
					Start: lsp.Position{Line: d.StartLine, Character: d.StartUTF16},
					End:   lsp.Position{Line: d.EndLine, Character: d.EndUTF16},
				}
				changes[i] = lsp.ContentChange{Range: &r, Text: d.Text}
			}
			c.DidChangeIncremental(b.Path, b.Version, changes)
			return
		}
	}
	c.DidChange(b.Path, b.Version, b.Text())
}

func (m *Model) syncTab(t *tab) tea.Cmd {
	specs := lsp.ServersForFile(t.buf.Path)
	if len(specs) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for i, spec := range specs {
		c := m.lsp.clients[spec.Name]
		if c == nil {
			if _, seen := m.lsp.state[spec.Name]; seen {
				continue // starting, failed or not installed
			}
			exe, err := m.lsp.find(spec)
			if err != nil {
				if i == 0 && m.lsp.installer != nil && spec.Mason != "" {
					m.lsp.state[spec.Name] = stateMissing // the status bar asks
				} else {
					m.lsp.state[spec.Name] = "not installed: " + spec.InstallHint
				}
				continue
			}
			m.lsp.state[spec.Name] = "starting"
			cmds = append(cmds, m.lsp.startServer(spec, exe))
			continue
		}
		if c.Exited() {
			continue
		}
		opened, changed := false, false
		if i == 0 {
			switch {
			case !t.lspSynced:
				c.DidOpen(t.buf.Path, spec.LanguageID, t.buf.Version, t.buf.Text())
				t.lspSynced, t.lspVersion = true, t.buf.Version
				opened = true
			case t.lspVersion != t.buf.Version:
				sendDidChange(c, t.buf, t.lspVersion)
				t.lspVersion = t.buf.Version
				changed = true
			}
		} else {
			v, synced := t.auxSynced[spec.Name]
			switch {
			case !synced:
				c.DidOpen(t.buf.Path, spec.LanguageID, t.buf.Version, t.buf.Text())
				if t.auxSynced == nil {
					t.auxSynced = map[string]int{}
				}
				t.auxSynced[spec.Name] = t.buf.Version
				opened = true
			case v != t.buf.Version:
				sendDidChange(c, t.buf, v)
				t.auxSynced[spec.Name] = t.buf.Version
				changed = true
			}
		}
		if c.SupportsPullDiagnostics() {
			if opened {
				cmds = append(cmds, m.lsp.pullDiagnostics(spec.Name, c, t.buf.Path))
			} else if changed {
				cmds = append(cmds, m.lsp.schedulePullDiagnostics(spec.Name, c, t.buf.Path))
			}
		}
	}
	return tea.Batch(cmds...)
}

// closeLSP tells t's servers the file was closed and forgets its diagnostics.
func (m *Model) closeLSP(t *tab) {
	delete(m.lsp.diags, t.bufKey)
	delete(m.lsp.diagsByServer, t.bufKey)
	delete(m.lsp.diagsByLine, t.bufKey)
	delete(m.lsp.diagWorst, t.bufKey)
	m.lsp.cancelReq("inlay:" + t.bufKey)
	for i, spec := range lsp.ServersForFile(t.buf.Path) {
		m.lsp.cancelReq("pulldiag:" + spec.Name + ":" + t.bufKey)
		delete(m.lsp.pullDiagSeq, spec.Name+"\x00"+t.bufKey)
		synced := t.lspSynced
		if i > 0 {
			_, synced = t.auxSynced[spec.Name]
		}
		if !synced {
			continue
		}
		if c := m.lsp.clients[spec.Name]; c != nil && !c.Exited() {
			c.DidClose(t.buf.Path)
		}
	}
}

func (m *Model) notifySaved() {
	specs := lsp.ServersForFile(m.buf.Path)
	if len(specs) == 0 {
		return
	}
	m.syncTab(m.tab) // didChange must precede didSave
	for i, spec := range specs {
		synced := m.lspSynced
		if i > 0 {
			_, synced = m.auxSynced[spec.Name]
		}
		if !synced {
			continue
		}
		if c := m.lsp.clients[spec.Name]; c != nil && !c.Exited() {
			c.DidSave(m.buf.Path)
		}
	}
}

// serverStatus is the status-bar text for the open buffer's server(s), fitted
// into width cells.
func (m Model) serverStatus(width int) string {
	if m.buf == nil {
		return ""
	}
	specs := lsp.ServersForFile(m.buf.Path)
	if len(specs) == 0 {
		return ""
	}
	spec := specs[0]
	var primary string
	if st := m.lsp.state[spec.Name]; st == stateMissing {
		return spec.Name + " is not installed. Ctrl+R install · Esc not now"
	} else if st == stateFailed {
		f := m.lsp.failures[spec.Name]
		return fitFailure(spec.Name, f.reason, shortenHome(f.log), width)
	} else if st != "" {
		primary = spec.Name + ": " + st
	}
	for _, aux := range specs[1:] {
		st := m.lsp.state[aux.Name]
		if st == "stopping" || st == "stopped" || st == "starting" || st == "ready" || st == "installing…" {
			label := aux.Name
			if label == "vscode-eslint-language-server" {
				label = "eslint"
			}
			part := label + ": " + st
			if primary == "" {
				primary = part
			} else {
				primary += " · " + part
			}
		}
	}
	return primary
}

type diag struct {
	col, severity int
	msg           string
}

// worstDiagSeverityAt returns the most severe diagnostic severity (1=Error,
// 2=Warning, ...) on line of the active buffer in O(1) without allocations
// when indexed via setDiagnostics (falling back to a scan if tests mutated
// m.lsp.diags directly).
func (m Model) worstDiagSeverityAt(line int) int {
	if m.lsp == nil || m.buf == nil || line < 0 || line >= m.buf.LineCount() {
		return 0
	}
	if byLine, ok := m.lsp.diagsByLine[m.bufKey]; ok {
		return byLine[line]
	}
	worst := 0
	for _, d := range m.lsp.diags[m.bufKey] {
		if d.Range.Start.Line != line {
			continue
		}
		sev := d.Severity
		if sev == 0 {
			sev = lsp.SeverityError
		}
		if worst == 0 || sev < worst {
			worst = sev
		}
	}
	return worst
}

// worstDiagSeverityForTab returns the worst diagnostic severity across t's file.
func (m Model) worstDiagSeverityForTab(t *tab) int {
	if m.lsp == nil || t == nil {
		return 0
	}
	if sev, ok := m.lsp.diagWorst[t.bufKey]; ok {
		return sev
	}
	worst := 0
	for _, d := range m.lsp.diags[t.bufKey] {
		sev := d.Severity
		if sev == 0 {
			sev = lsp.SeverityError
		}
		if worst == 0 || sev < worst {
			worst = sev
		}
	}
	return worst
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
