package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MarkVarga/mango-editor/internal/proc"
)

const diagnosticsBuffer = 64

// ErrServerExited is returned for requests made after the server process ended.
var ErrServerExited = errors.New("language server exited")

// Client talks to one language server process over stdio.
type Client struct {
	Name string

	cmd   *exec.Cmd
	stdin io.WriteCloser
	log   *os.File

	// Outgoing messages go through a queue drained by writeLoop, so callers
	// (the UI thread) never block on a server that stopped reading stdin.
	queueMu sync.Mutex
	queue   []outgoing
	wake    chan struct{}

	mu      sync.Mutex
	nextID  int
	pending map[int]chan response

	compProv           completionProvider    // the completionProvider capability, parsed at initialize
	renameProv         renameProvider        // the renameProvider capability, parsed at initialize
	sigProv            signatureHelpProvider // the signatureHelpProvider capability, parsed at initialize
	codeActionProv     codeActionProvider    // the codeActionProvider capability, parsed at initialize
	formatProv         bool                  // server advertises documentFormattingProvider
	selectionRangeProv bool                  // server advertises selectionRangeProvider
	inlayHintProv      bool                  // server advertises inlayHintProvider
	pullDiag           bool                  // server advertises diagnosticProvider (LSP 3.17 pull diagnostics)
	syncKind           int                   // textDocumentSync change kind (0=none, 1=full, 2=incremental)
	rootURI            string
	rootName           string

	diags      chan PublishDiagnosticsParams
	applyEdits chan WorkspaceEdit
	done       chan struct{} // closed after the process has exited
}

type response struct {
	result json.RawMessage
	err    error
}

type envelope struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// LogPath is where a server's stderr goes.
func LogPath(name string) string {
	return filepath.Join(os.TempDir(), "mango-lsp-"+name+".log")
}

// ResolveShebangCommand handles script-based executables (e.g. npm/pypi
// packages with `#!/usr/bin/env node` or `#!/usr/bin/env python3`) on Unix
// environments like Termux where /usr/bin/env or /bin/sh does not exist at the
// hardcoded shebang path.
func ResolveShebangCommand(exe string, args []string) (string, []string) {
	if runtime.GOOS == "windows" {
		return exe, args
	}
	f, err := os.Open(exe)
	if err != nil {
		return exe, args
	}
	var buf [256]byte
	n, _ := f.Read(buf[:])
	f.Close()
	if n < 3 || buf[0] != '#' || buf[1] != '!' {
		return exe, args
	}
	line := string(buf[2:n])
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = line[:idx]
	}
	line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return exe, args
	}
	interp := fields[0]
	interpArgs := fields[1:]
	if _, err := os.Stat(interp); err == nil {
		return exe, args // interpreter exists at its shebang path
	}
	if filepath.Base(interp) == "env" {
		// Resolve the target tool directly if possible (e.g. "node").
		idx := 0
		if idx < len(interpArgs) && interpArgs[idx] == "-S" {
			idx++
		}
		if idx < len(interpArgs) {
			if resolved, err := exec.LookPath(interpArgs[idx]); err == nil {
				out := make([]string, 0, len(interpArgs)-idx-1+1+len(args))
				out = append(out, interpArgs[idx+1:]...)
				out = append(out, exe)
				out = append(out, args...)
				return resolved, out
			}
		}
		if envPath, err := exec.LookPath("env"); err == nil {
			out := make([]string, 0, len(interpArgs)+1+len(args))
			out = append(out, interpArgs...)
			out = append(out, exe)
			out = append(out, args...)
			return envPath, out
		}
		return exe, args
	}
	if resolved, err := exec.LookPath(filepath.Base(interp)); err == nil {
		out := make([]string, 0, len(interpArgs)+1+len(args))
		out = append(out, interpArgs...)
		out = append(out, exe)
		out = append(out, args...)
		return resolved, out
	}
	return exe, args
}

// Start launches exe, performs the initialize handshake and returns a ready client.
func Start(ctx context.Context, exe string, spec ServerSpec, rootDir string) (*Client, error) {
	root := Canonical(rootDir)
	runExe, runArgs := ResolveShebangCommand(exe, spec.Args)
	cmd := exec.Command(runExe, runArgs...)
	proc.Configure(cmd) // killing a .cmd shim server must stop its node.exe as well
	cmd.Dir = root
	logFile, err := os.Create(LogPath(spec.Name))
	if err != nil {
		return nil, err
	}
	cmd.Stderr = logFile
	stdin, err := cmd.StdinPipe()
	if err != nil {
		logFile.Close()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		logFile.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return nil, err
	}
	rootURI := PathToURI(root)
	rootName := filepath.Base(root)
	c := &Client{
		Name:       spec.Name,
		cmd:        cmd,
		stdin:      stdin,
		log:        logFile,
		pending:    map[int]chan response{},
		rootURI:    rootURI,
		rootName:   rootName,
		diags:      make(chan PublishDiagnosticsParams, diagnosticsBuffer),
		applyEdits: make(chan WorkspaceEdit, 16),
		done:       make(chan struct{}),
		wake:       make(chan struct{}, 1),
	}
	go c.readLoop(bufio.NewReader(stdout))
	go c.writeLoop()

	initResult, err := c.request(ctx, "initialize", map[string]any{
		"processId": os.Getpid(),
		"rootUri":   rootURI,
		"workspaceFolders": []map[string]string{
			{"uri": rootURI, "name": rootName},
		},
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"publishDiagnostics": map[string]any{},
				"diagnostic":         map[string]any{},
				"definition":         map[string]any{"linkSupport": true},
				"typeDefinition":     map[string]any{"linkSupport": true},
				"references":         map[string]any{},
				"rename":             map[string]any{"prepareSupport": true},
				"codeAction": map[string]any{
					"codeActionLiteralSupport": map[string]any{
						"codeActionKind": map[string]any{
							"valueSet": []string{
								"", "quickfix", "refactor", "refactor.extract",
								"refactor.inline", "refactor.rewrite",
								"source", "source.organizeImports", "source.fixAll",
							},
						},
					},
					"isPreferredSupport": true,
					"resolveSupport":     map[string]any{"properties": []string{"edit"}},
				},
				"signatureHelp": map[string]any{
					"contextSupport": true,
					"signatureInformation": map[string]any{
						"documentationFormat":    []string{"plaintext"},
						"parameterInformation":   map[string]any{"labelOffsetSupport": true},
						"activeParameterSupport": true,
					},
				},
				"hover":           map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
				"formatting":      map[string]any{},
				"selectionRange":  map[string]any{},
				"documentSymbol":  map[string]any{"hierarchicalDocumentSymbolSupport": true},
				"inlayHint":       map[string]any{},
				"synchronization": map[string]any{"didSave": true},
				"completion": map[string]any{
					"contextSupport": true,
					"completionItem": map[string]any{
						"snippetSupport":       true,
						"insertReplaceSupport": false,
						"documentationFormat":  []string{"plaintext"},
						"resolveSupport":       map[string]any{"properties": []string{"additionalTextEdits"}},
					},
				},
			},
			"workspace": map[string]any{
				"applyEdit":        true,
				"configuration":    true,
				"symbol":           map[string]any{},
				"workspaceFolders": true,
			},
		},
	})
	if err != nil {
		c.kill()
		return nil, fmt.Errorf("%s initialize: %w", spec.Name, err)
	}
	c.compProv = parseCompletionProvider(initResult)
	c.renameProv = parseRenameProvider(initResult)
	c.sigProv = parseSignatureHelpProvider(initResult)
	c.codeActionProv = parseCodeActionProvider(initResult)
	c.formatProv = parseDocumentFormattingProvider(initResult)
	c.selectionRangeProv = parseSelectionRangeProvider(initResult)
	c.inlayHintProv = parseInlayHintProvider(initResult)
	c.pullDiag = parseDiagnosticProvider(initResult)
	c.syncKind = parseTextDocumentSync(initResult)
	// A server that dies right after initialize is reported through the
	// closed Diagnostics channel, not here.
	_ = c.notify("initialized", map[string]any{})
	return c, nil
}

func (c *Client) readLoop(r *bufio.Reader) {
	defer func() {
		close(c.diags)
		close(c.applyEdits)
		c.cmd.Wait()
		c.log.Close()
		c.mu.Lock()
		for id, ch := range c.pending {
			ch <- response{err: ErrServerExited}
			delete(c.pending, id)
		}
		c.mu.Unlock()
		close(c.done)
	}()
	for {
		body, err := ReadMessage(r)
		if err != nil {
			return
		}
		var m envelope
		if json.Unmarshal(body, &m) != nil {
			continue
		}
		switch {
		case m.Method != "" && len(m.ID) > 0:
			c.answerServerRequest(m)
		case m.Method == "textDocument/publishDiagnostics":
			var p PublishDiagnosticsParams
			if json.Unmarshal(m.Params, &p) == nil {
				c.pushDiagnostics(p)
			}
		case m.Method == "" && len(m.ID) > 0:
			id, err := strconv.Atoi(string(m.ID))
			if err != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[id]
			delete(c.pending, id)
			c.mu.Unlock()
			if ch == nil {
				continue
			}
			if m.Error != nil {
				ch <- response{err: fmt.Errorf("%s (code %d)", m.Error.Message, m.Error.Code)}
			} else {
				ch <- response{result: m.Result}
			}
		}
	}
}

// pushDiagnostics never blocks the reader: when the buffer is full the oldest entry is dropped.
func (c *Client) pushDiagnostics(p PublishDiagnosticsParams) {
	for {
		select {
		case c.diags <- p:
			return
		default:
			select {
			case <-c.diags:
			default:
			}
		}
	}
}

// answerServerRequest replies to requests a server sends us. Unanswered,
// servers such as gopls wait forever.
func (c *Client) answerServerRequest(m envelope) {
	var result any
	switch m.Method {
	case "workspace/configuration":
		var p struct {
			Items []json.RawMessage `json:"items"`
		}
		json.Unmarshal(m.Params, &p)
		items := make([]any, len(p.Items))
		if c.Name == "vscode-eslint-language-server" {
			cfg := c.eslintConfig()
			for i := range items {
				items[i] = cfg
			}
		}
		result = items
	case "eslint/confirmESLintExecution":
		result = 4 // ConfirmExecutionResult.approved
	case "workspace/applyEdit":
		var p struct {
			Edit json.RawMessage `json:"edit"`
		}
		if json.Unmarshal(m.Params, &p) == nil {
			if we, err := parseWorkspaceEdit(p.Edit); err == nil && len(we.Changes) > 0 {
				select {
				case c.applyEdits <- we:
					result = map[string]any{"applied": true}
				default:
					result = map[string]any{"applied": false, "failureReason": "queue full"}
				}
			} else {
				result = map[string]any{"applied": false}
			}
		} else {
			result = map[string]any{"applied": false}
		}
	}
	c.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
}

func (c *Client) eslintConfig() map[string]any {
	return map[string]any{
		"validate":       "on",
		"packageManager": "npm",
		"useESLintClass": false,
		"experimental":   map[string]any{"useFlatConfig": false},
		"codeAction": map[string]any{
			"disableRuleComment": map[string]any{"enable": true, "location": "separateLine"},
			"showDocumentation":  map[string]any{"enable": true},
		},
		"codeActionOnSave":    map[string]any{"mode": "all"},
		"format":              false,
		"quiet":               false,
		"onIgnoredFiles":      "off",
		"options":             map[string]any{},
		"rulesCustomizations": []any{},
		"run":                 "onType",
		"problems":            map[string]any{"shortenToSingleLine": false},
		"nodePath":            nil,
		"workingDirectory":    map[string]any{"mode": "auto"},
		"workspaceFolder":     map[string]any{"uri": c.rootURI, "name": c.rootName},
	}
}

func parseDiagnosticProvider(initResult json.RawMessage) bool {
	var r struct {
		Capabilities struct {
			DiagnosticProvider json.RawMessage `json:"diagnosticProvider"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(initResult, &r) != nil {
		return false
	}
	raw := string(r.Capabilities.DiagnosticProvider)
	return raw != "" && raw != "null" && raw != "false"
}

// TextDocumentSyncKind values from the LSP specification.
const (
	SyncNone        = 0
	SyncFull        = 1
	SyncIncremental = 2
)

// ContentChange is one entry in textDocument/didChange contentChanges.
type ContentChange struct {
	Range *Range `json:"range,omitempty"`
	Text  string `json:"text"`
}

func parseTextDocumentSync(initResult json.RawMessage) int {
	var r struct {
		Capabilities struct {
			TextDocumentSync json.RawMessage `json:"textDocumentSync"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(initResult, &r) != nil {
		return SyncFull
	}
	raw := strings.TrimSpace(string(r.Capabilities.TextDocumentSync))
	if raw == "" || raw == "null" {
		return SyncFull
	}
	var kind int
	if json.Unmarshal(r.Capabilities.TextDocumentSync, &kind) == nil {
		return kind
	}
	var opts struct {
		Change *int `json:"change"`
	}
	if json.Unmarshal(r.Capabilities.TextDocumentSync, &opts) == nil && opts.Change != nil {
		return *opts.Change
	}
	return SyncFull
}

// SupportsIncrementalSync reports whether the server advertised incremental
// textDocument/didChange synchronization (textDocumentSync == 2).
func (c *Client) SupportsIncrementalSync() bool { return c.syncKind == SyncIncremental }

// SupportsPullDiagnostics reports whether the server advertised
// capabilities.diagnosticProvider (LSP 3.17 textDocument/diagnostic).
func (c *Client) SupportsPullDiagnostics() bool { return c.pullDiag }

// PullDiagnostics requests diagnostics for path via textDocument/diagnostic.
func (c *Client) PullDiagnostics(ctx context.Context, path string) ([]Diagnostic, error) {
	raw, err := c.request(ctx, "textDocument/diagnostic", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
	})
	if err != nil {
		return nil, err
	}
	var report struct {
		Kind  string       `json:"kind"`
		Items []Diagnostic `json:"items"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return nil, err
	}
	return report.Items, nil
}

// outgoing is one queued message. changeURI is set for didChange, whose
// full-text payload makes an earlier queued change to the same document
// obsolete unless a request or lifecycle notification sits in between.
// cancel is true for $/cancelRequest notifications, which never depend on
// document version order and can be skipped when coalescing didChange.
type outgoing struct {
	v         any
	changeURI string
	cancel    bool
}

func (c *Client) enqueue(o outgoing) {
	c.queueMu.Lock()
	coalesced := false
	if o.changeURI != "" {
		for i := len(c.queue) - 1; i >= 0; i-- {
			q := c.queue[i]
			if q.changeURI == o.changeURI {
				c.queue[i] = o // coalesce keystroke bursts
				coalesced = true
				break
			}
			if q.cancel || (q.changeURI != "" && q.changeURI != o.changeURI) {
				continue
			}
			break
		}
	}
	if !coalesced {
		c.queue = append(c.queue, o)
	}
	c.queueMu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *Client) write(v any) { c.enqueue(outgoing{v: v}) }

func (c *Client) writeLoop() {
	for {
		select {
		case <-c.wake:
		case <-c.done:
			return
		}
		for {
			c.queueMu.Lock()
			if len(c.queue) == 0 {
				c.queueMu.Unlock()
				break
			}
			o := c.queue[0]
			c.queue[0] = outgoing{} // release payload references for GC
			c.queue = c.queue[1:]
			if len(c.queue) == 0 {
				if cap(c.queue) > 64 {
					c.queue = nil
				} else {
					c.queue = c.queue[:0]
				}
			}
			c.queueMu.Unlock()
			WriteMessage(c.stdin, o.v) // errors mean the server is gone; readLoop reports that
		}
	}
}

func (c *Client) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	ch := make(chan response, 1)
	c.mu.Lock()
	if c.Exited() {
		c.mu.Unlock()
		return nil, ErrServerExited
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	c.mu.Unlock()
	c.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	select {
	case r := <-ch:
		return r.result, r.err
	case <-ctx.Done():
		c.mu.Lock()
		_, stillPending := c.pending[id]
		delete(c.pending, id)
		c.mu.Unlock()
		if stillPending && !c.Exited() {
			c.enqueue(outgoing{
				cancel: true,
				v: map[string]any{
					"jsonrpc": "2.0",
					"method":  "$/cancelRequest",
					"params":  map[string]any{"id": id},
				},
			})
		}
		return nil, ctx.Err()
	}
}

func (c *Client) notify(method string, params any) error {
	if c.Exited() {
		return ErrServerExited
	}
	c.write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	return nil
}

// DidOpen tells the server a document was opened.
func (c *Client) DidOpen(path, languageID string, version int, text string) error {
	return c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri": PathToURI(Canonical(path)), "languageId": languageID, "version": version, "text": text,
		},
	})
}

// DidChange sends the full new text of a document.
func (c *Client) DidChange(path string, version int, text string) error {
	if c.Exited() {
		return ErrServerExited
	}
	uri := PathToURI(Canonical(path))
	c.enqueue(outgoing{changeURI: uri, v: map[string]any{
		"jsonrpc": "2.0", "method": "textDocument/didChange", "params": map[string]any{
			"textDocument":   map[string]any{"uri": uri, "version": version},
			"contentChanges": []map[string]any{{"text": text}},
		}}})
	return nil
}

// DidChangeIncremental sends ordered incremental range deltas for a document.
// Incremental changes are never coalesced over earlier queued changes because
// each delta builds on the preceding document state.
func (c *Client) DidChangeIncremental(path string, version int, changes []ContentChange) error {
	if c.Exited() {
		return ErrServerExited
	}
	uri := PathToURI(Canonical(path))
	c.write(map[string]any{
		"jsonrpc": "2.0", "method": "textDocument/didChange", "params": map[string]any{
			"textDocument":   map[string]any{"uri": uri, "version": version},
			"contentChanges": changes,
		},
	})
	return nil
}

// DidSave tells the server a document was saved.
func (c *Client) DidSave(path string) error {
	return c.notify("textDocument/didSave", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
	})
}

// DidClose tells the server a document was closed.
func (c *Client) DidClose(path string) error {
	return c.notify("textDocument/didClose", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
	})
}

// Diagnostics delivers published diagnostics; it is closed when the server exits.
func (c *Client) Diagnostics() <-chan PublishDiagnosticsParams { return c.diags }

// Exited reports whether the server process has ended.
func (c *Client) Exited() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// Shutdown asks the server to stop and kills it if it has not exited within 2s
// (or when ctx ends, whichever is first).
func (c *Client) Shutdown(ctx context.Context) error {
	if c.Exited() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	c.request(ctx, "shutdown", nil)
	c.notify("exit", nil)
	c.stdin.Close()
	select {
	case <-c.done:
	case <-ctx.Done():
		c.kill()
	}
	return nil
}

func (c *Client) kill() {
	if c.cmd.Process != nil {
		proc.KillTree(c.cmd.Process)
	}
	<-c.done
}
