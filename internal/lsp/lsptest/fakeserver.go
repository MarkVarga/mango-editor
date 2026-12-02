// Package lsptest provides a fake language server for tests. A test binary
// runs it from TestMain when EnvVar is set, so tests can start os.Args[0]
// as a real child process.
package lsptest

import (
	"bufio"
	"encoding/json"
	"os"
	"time"

	"vsgo/internal/lsp"
)

// EnvVar selects the fake server mode: "ok", "crash", "hang" or "slowinit".
const EnvVar = "VSGO_FAKE_LSP"

// ConfigReplyFile, when set, receives the raw result of the
// workspace/configuration request the fake server sends.
const ConfigReplyFile = "VSGO_FAKE_LSP_CFG_OUT"

// DiagnosticMessage is the message of the diagnostic published on didOpen.
const DiagnosticMessage = "fake: something is wrong"

// DiagnosticChar is the UTF-16 character offset of that diagnostic on line 0.
const DiagnosticChar = 4

// MaybeRun runs the fake server and exits if EnvVar is set; otherwise it returns.
func MaybeRun() {
	mode := os.Getenv(EnvVar)
	if mode == "" {
		return
	}
	run(mode)
	os.Exit(0)
}

type msg struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

func run(mode string) {
	in := bufio.NewReader(os.Stdin)
	send := func(v any) { lsp.WriteMessage(os.Stdout, v) }
	for {
		body, err := lsp.ReadMessage(in)
		if err != nil {
			return
		}
		var m msg
		json.Unmarshal(body, &m)
		switch {
		case m.Method == "initialize":
			if mode == "slowinit" {
				time.Sleep(700 * time.Millisecond)
			}
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID,
				"result": map[string]any{"capabilities": map[string]any{"textDocumentSync": 1}}})
			if mode == "crash" {
				os.Exit(3)
			}
			if mode == "hang" {
				time.Sleep(time.Hour) // alive, but never reads stdin again (a bare select{} would abort as a deadlock)
			}
		case m.Method == "initialized":
			send(map[string]any{"jsonrpc": "2.0", "id": "cfg1", "method": "workspace/configuration",
				"params": map[string]any{"items": []any{map[string]any{}, map[string]any{}}}})
		case m.Method == "" && string(m.ID) == `"cfg1"`:
			if out := os.Getenv(ConfigReplyFile); out != "" {
				os.WriteFile(out, m.Result, 0o644)
			}
		case m.Method == "textDocument/didOpen":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			json.Unmarshal(m.Params, &p)
			send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics",
				"params": lsp.PublishDiagnosticsParams{URI: p.TextDocument.URI, Diagnostics: []lsp.Diagnostic{{
					Range: lsp.Range{
						Start: lsp.Position{Line: 0, Character: DiagnosticChar},
						End:   lsp.Position{Line: 0, Character: DiagnosticChar + 1},
					},
					Severity: lsp.SeverityError,
					Message:  DiagnosticMessage,
				}}}})
		case m.Method == "textDocument/didClose": // like real servers: clear the file's diagnostics
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			json.Unmarshal(m.Params, &p)
			send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics",
				"params": lsp.PublishDiagnosticsParams{URI: p.TextDocument.URI, Diagnostics: []lsp.Diagnostic{}}})
		case m.Method == "shutdown":
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": nil})
		case m.Method == "exit":
			return
		}
	}
}
