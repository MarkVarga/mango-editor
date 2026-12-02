// Package lsptest provides a fake language server for tests. A test binary
// runs it from TestMain when EnvVar is set, so tests can start os.Args[0]
// as a real child process.
package lsptest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vsgo/internal/lsp"
)

// EnvVar selects the fake server mode: "ok", "crash", "hang" or "slowinit".
const EnvVar = "VSGO_FAKE_LSP"

// ConfigReplyFile, when set, receives the raw result of the
// workspace/configuration request the fake server sends.
const ConfigReplyFile = "VSGO_FAKE_LSP_CFG_OUT"

// DefEnvVar selects how textDocument/definition is answered: "one", "other",
// "many", "link", "upper", "far", "nonfile" (a jdt: URI), "null" (default), "error" or "slow" (never answers).
const DefEnvVar = "VSGO_FAKE_DEF"

// HoverEnvVar selects how textDocument/hover is answered: "markdown",
// "plaintext", "marked" (a plain string), "markedlist", "null" (default),
// "blank", "error", "slow" (never answers) or "long" (HoverLongItems list items).
const HoverEnvVar = "VSGO_FAKE_HOVER"

// HoverCountFile, when set, names a file the fake server appends one line to
// for every hover request it receives.
const HoverCountFile = "VSGO_FAKE_HOVER_COUNT"

// HoverLongItems is the number of list items the "long" hover mode returns.
const HoverLongItems = 40

// HoverMarkdown is the markdown the "markdown" hover mode returns.
const HoverMarkdown = "```go\nfunc F(a int) string\n```\n\nF does **things**."

// DefOtherFile is the file (next to the requested one) that "other" and
// "many" point into.
const DefOtherFile = "other.go"

// InitParamsFile, when set, receives the raw params of the initialize request.
const InitParamsFile = "VSGO_FAKE_LSP_INIT_OUT"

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
			if out := os.Getenv(InitParamsFile); out != "" {
				os.WriteFile(out, m.Params, 0o644)
			}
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
		case m.Method == "textDocument/definition":
			answerDefinition(send, m)
		case m.Method == "textDocument/hover":
			answerHover(send, m)
		case m.Method == "shutdown":
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": nil})
		case m.Method == "exit":
			return
		}
	}
}

// answerHover replies to textDocument/hover per HoverEnvVar.
func answerHover(send func(any), m msg) {
	if out := os.Getenv(HoverCountFile); out != "" {
		if f, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			f.WriteString("hover\n")
			f.Close()
		}
	}
	markup := func(kind, value string) map[string]any {
		return map[string]any{"contents": map[string]any{"kind": kind, "value": value}}
	}
	var result any
	switch os.Getenv(HoverEnvVar) {
	case "markdown":
		result = markup("markdown", HoverMarkdown)
	case "long":
		var sb strings.Builder
		for i := 1; i <= HoverLongItems; i++ {
			fmt.Fprintf(&sb, "- item %02d\n", i)
		}
		result = markup("markdown", sb.String())
	case "plaintext":
		result = markup("plaintext", "F does things.")
	case "marked":
		result = map[string]any{"contents": "F does things."}
	case "markedlist":
		result = map[string]any{"contents": []any{
			map[string]any{"language": "go", "value": "var x int"}, "doc"}}
	case "blank":
		result = markup("markdown", "  \n")
	case "error":
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "boom"}})
		return
	case "slow":
		return // never answers
	}
	send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
}

// answerDefinition replies to textDocument/definition per DefEnvVar.
func answerDefinition(send func(any), m msg) {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	json.Unmarshal(m.Params, &p)
	uri := p.TextDocument.URI
	other := lsp.PathToURI(filepath.Join(filepath.Dir(lsp.URIToPath(uri)), DefOtherFile))
	at := func(u string, line, char int) map[string]any {
		r := lsp.Range{Start: lsp.Position{Line: line, Character: char}, End: lsp.Position{Line: line, Character: char + 1}}
		return map[string]any{"uri": u, "range": r}
	}
	var result any
	switch os.Getenv(DefEnvVar) {
	case "one":
		result = at(uri, 2, 5)
	case "other":
		result = []any{at(other, 3, 1)}
	case "many":
		result = []any{at(uri, 0, 0), at(other, 3, 1), at(uri, 0, 0)}
	case "link":
		result = []any{map[string]any{
			"targetUri":            uri,
			"targetRange":          lsp.Range{End: lsp.Position{Line: 5}},
			"targetSelectionRange": lsp.Range{Start: lsp.Position{Line: 1, Character: 2}, End: lsp.Position{Line: 1, Character: 3}},
		}}
	case "upper": // the same file, its name spelled in upper case (case-insensitive file systems)
		dir, base := filepath.Split(lsp.URIToPath(uri))
		result = at(lsp.PathToURI(filepath.Join(dir, strings.ToUpper(base))), 1, 0)
	case "nonfile":
		result = at("jdt://x/y", 0, 0)
	case "far": // past the end of the file
		result = at(uri, 99, 99)
	case "error":
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "boom"}})
		return
	case "slow":
		return // never answers
	}
	send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
}
