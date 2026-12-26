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
	"unicode"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

// EnvVar selects the fake server mode: "ok", "crash", "hang" or "slowinit".
const EnvVar = "MANGO_FAKE_LSP"

// ConfigReplyFile, when set, receives the raw result of the
// workspace/configuration request the fake server sends.
const ConfigReplyFile = "MANGO_FAKE_LSP_CFG_OUT"

// DefEnvVar selects how textDocument/definition is answered: "one", "other",
// "many", "link", "upper", "far", "nonfile" (a jdt: URI), "null" (default), "error" or "slow" (never answers).
const DefEnvVar = "MANGO_FAKE_DEF"

// RefEnvVar selects how textDocument/references is answered: "many" (with a
// duplicate), "one", "far" (past the end of the file), "missing" (one entry in
// a file that does not exist), "null" (default), "error" or "slow" (never
// answers). Every mode except "slow" answers an error unless the request asks
// for includeDeclaration.
const RefEnvVar = "MANGO_FAKE_REFS"

// HoverEnvVar selects how textDocument/hover is answered: "markdown",
// "plaintext", "marked" (a plain string), "markedlist", "null" (default),
// "blank", "error", "slow" (never answers) or "long" (HoverLongItems list items).
const HoverEnvVar = "MANGO_FAKE_HOVER"

// HoverCountFile, when set, names a file the fake server appends one line to
// for every hover request it receives.
const HoverCountFile = "MANGO_FAKE_HOVER_COUNT"

// HoverLongItems is the number of list items the "long" hover mode returns.
const HoverLongItems = 40

// HoverMarkdown is the markdown the "markdown" hover mode returns.
const HoverMarkdown = "```go\nfunc F(a int) string\n```\n\nF does **things**."

// CompletionEnvVar selects how textDocument/completion is answered: "items"
// (an array), "list", "incomplete", "defaults", "textedit", "import",
// "resolve", "snippet", "hostile", "null" (default), "error", "slow" (never
// answers), "delay" (the "items" answer after 300 ms) or "many" (15 items).
// "none" makes the initialize result advertise no completionProvider.
const CompletionEnvVar = "MANGO_FAKE_COMPLETION"

// RenameEnvVar selects how textDocument/rename (and renameProvider) behaves:
// "changes" (single-file edits in changes), "docchanges" (two-file edits in
// documentChanges, touching DefOtherFile), "noprepare" (renameProvider: true,
// single-file changes), "none" (no renameProvider advertised), "empty" (null),
// "nonfile" (jdt:// URI), "resourceop" (rename file op), "error", "slow".
const RenameEnvVar = "MANGO_FAKE_RENAME"

// PrepareRenameEnvVar selects how textDocument/prepareRename is answered:
// "placeholder" (default when RenameEnvVar is set and not noprepare/none),
// "range" (bare Range), "default" ({defaultBehavior: true}), "null", "error", "slow".
const PrepareRenameEnvVar = "MANGO_FAKE_PREPARE_RENAME"

// SigEnvVar selects how textDocument/signatureHelp (and signatureHelpProvider)
// behaves: "one" (single signature with string params, activeParameter based on
// comma count on line), "offsets" (label offsets [start, end]), "overloads"
// (2 signatures), "null" (default), "none" (no signatureHelpProvider), "error", "slow".
const SigEnvVar = "MANGO_FAKE_SIG"

// CodeActionEnvVar selects how textDocument/codeAction (and codeActionProvider)
// behaves: "edits" (2 actions: a preferred quickfix with direct edit + a
// refactor), "resolve" (lazy action resolved by codeAction/resolve), "command"
// (command action whose executeCommand sends workspace/applyEdit), "empty"
// (default), "none" (no codeActionProvider), "error".
const CodeActionEnvVar = "MANGO_FAKE_CODE_ACTION"

// FormatEnvVar selects how textDocument/formatting behaves:
// "edits" (returns a TextEdit replacing line 0 with "formatted\n"),
// "empty" (returns null), "none" (no documentFormattingProvider),
// "error", "slow" (never answers).
const FormatEnvVar = "MANGO_FAKE_FORMAT"

// CompletionCountFile, when set, names a file the fake server appends one line
// per completion request ("completion <line>:<char> <triggerKind> [<triggerChar>]") and per
// didChange ("change <version>") to, in arrival order.
const CompletionCountFile = "MANGO_FAKE_COMPLETION_LOG"

// CancelLogFile, when set, names a file the fake server appends one line
// ("cancel <id>") to for every $/cancelRequest notification it receives.
const CancelLogFile = "MANGO_FAKE_CANCEL_LOG"

// DefOtherFile is the file (next to the requested one) that "other" and
// "many" point into.
const DefOtherFile = "other.go"

// InitParamsFile, when set, receives the raw params of the initialize request.
const InitParamsFile = "MANGO_FAKE_LSP_INIT_OUT"

// DiagnosticMessage is the message of the diagnostic published on didOpen.
const DiagnosticMessage = "fake: something is wrong"

// PullDiagnosticMessage is the message returned by textDocument/diagnostic in "pulldiag" mode.
const PullDiagnosticMessage = "fake-pull: lint warning"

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
	docs := map[string]string{} // document text by URI, from didOpen/didChange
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
			caps := map[string]any{"textDocumentSync": 1}
			if os.Getenv(CompletionEnvVar) != "none" {
				caps["completionProvider"] = map[string]any{"triggerCharacters": []string{"."}, "resolveProvider": true}
			}
			switch os.Getenv(RenameEnvVar) {
			case "none":
			case "noprepare":
				caps["renameProvider"] = true
			default:
				caps["renameProvider"] = map[string]any{"prepareProvider": true}
			}
			if os.Getenv(SigEnvVar) != "none" {
				caps["signatureHelpProvider"] = map[string]any{
					"triggerCharacters":   []string{"(", ","},
					"retriggerCharacters": []string{","},
				}
			}
			if os.Getenv(CodeActionEnvVar) != "none" {
				caps["codeActionProvider"] = map[string]any{"resolveProvider": true}
			}
			if os.Getenv(FormatEnvVar) != "none" {
				caps["documentFormattingProvider"] = true
			}
			caps["inlayHintProvider"] = true
			if mode == "pulldiag" {
				caps["diagnosticProvider"] = map[string]any{"identifier": "fake-pull"}
			}
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID,
				"result": map[string]any{"capabilities": caps}})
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
		case m.Method == "$/cancelRequest":
			var p struct {
				ID json.RawMessage `json:"id"`
			}
			json.Unmarshal(m.Params, &p)
			if out := os.Getenv(CancelLogFile); out != "" {
				if f, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
					f.WriteString(fmt.Sprintf("cancel %s\n", strings.TrimSpace(string(p.ID))))
					f.Close()
				}
			}
		case m.Method == "textDocument/didChange":
			var p struct {
				TextDocument struct {
					URI     string `json:"uri"`
					Version int    `json:"version"`
				} `json:"textDocument"`
				ContentChanges []struct {
					Text string `json:"text"`
				} `json:"contentChanges"`
			}
			json.Unmarshal(m.Params, &p)
			if n := len(p.ContentChanges); n > 0 {
				docs[p.TextDocument.URI] = p.ContentChanges[n-1].Text
			}
			appendLog(fmt.Sprintf("change %d", p.TextDocument.Version))
		case m.Method == "textDocument/completion":
			answerCompletion(send, m, docs)
		case m.Method == "completionItem/resolve":
			answerResolve(send, m)
		case m.Method == "textDocument/didOpen":
			var p struct {
				TextDocument struct {
					URI  string `json:"uri"`
					Text string `json:"text"`
				} `json:"textDocument"`
			}
			json.Unmarshal(m.Params, &p)
			docs[p.TextDocument.URI] = p.TextDocument.Text
			if mode != "pulldiag" {
				send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics",
					"params": lsp.PublishDiagnosticsParams{URI: p.TextDocument.URI, Diagnostics: []lsp.Diagnostic{{
						Range: lsp.Range{
							Start: lsp.Position{Line: 0, Character: DiagnosticChar},
							End:   lsp.Position{Line: 0, Character: DiagnosticChar + 1},
						},
						Severity: lsp.SeverityError,
						Message:  DiagnosticMessage,
					}}}})
			}
		case m.Method == "textDocument/diagnostic":
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{
				"kind": "full",
				"items": []lsp.Diagnostic{{
					Range: lsp.Range{
						Start: lsp.Position{Line: 0, Character: 0},
						End:   lsp.Position{Line: 0, Character: 1},
					},
					Severity: lsp.SeverityWarning,
					Message:  PullDiagnosticMessage,
				}},
			}})
		case m.Method == "textDocument/didClose": // like real servers: clear the file's diagnostics
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			json.Unmarshal(m.Params, &p)
			send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics",
				"params": lsp.PublishDiagnosticsParams{URI: p.TextDocument.URI, Diagnostics: []lsp.Diagnostic{}}})
		case m.Method == "textDocument/definition", m.Method == "textDocument/typeDefinition":
			answerDefinition(send, m)
		case m.Method == "textDocument/references":
			answerReferences(send, m)
		case m.Method == "textDocument/hover":
			answerHover(send, m)
		case m.Method == "textDocument/prepareRename":
			answerPrepareRename(send, m)
		case m.Method == "textDocument/rename":
			answerRename(send, m)
		case m.Method == "textDocument/signatureHelp":
			answerSignatureHelp(send, m, docs)
		case m.Method == "textDocument/codeAction":
			answerCodeAction(send, m)
		case m.Method == "codeAction/resolve":
			answerCodeActionResolve(send, m)
		case m.Method == "workspace/executeCommand":
			answerExecuteCommand(send, m)
		case m.Method == "textDocument/formatting":
			answerFormatting(send, m)
		case m.Method == "textDocument/documentSymbol":
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": []map[string]any{
				{
					"name":           "MainFunc",
					"kind":           12,
					"range":          lsp.Range{Start: lsp.Position{Line: 2, Character: 0}, End: lsp.Position{Line: 4, Character: 1}},
					"selectionRange": lsp.Range{Start: lsp.Position{Line: 2, Character: 5}, End: lsp.Position{Line: 2, Character: 13}},
				},
			}})
		case m.Method == "workspace/symbol":
			var p struct {
				TextDocument struct{ URI string } `json:"textDocument"`
				Query        string               `json:"query"`
			}
			_ = json.Unmarshal(m.Params, &p)
			var res []map[string]any
			for uri := range docs {
				res = append(res, map[string]any{
					"name":          "WorkspaceTarget",
					"kind":          12,
					"containerName": "demo",
					"location": lsp.Location{
						URI:   uri,
						Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 0}, End: lsp.Position{Line: 1, Character: 10}},
					},
				})
				break
			}
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": res})
		case m.Method == "textDocument/inlayHint":
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": []map[string]any{
				{
					"position": lsp.Position{Line: 0, Character: 7},
					"label":    ": string",
					"kind":     1,
				},
			}})
		case m.Method == "shutdown":
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": nil})
		case m.Method == "exit":
			return
		}
	}
}

func appendLog(line string) {
	out := os.Getenv(CompletionCountFile)
	if out == "" {
		return
	}
	if f, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		f.WriteString(line + "\n")
		f.Close()
	}
}

// importEdit inserts `import "strings"` at line 1.
func importEdit() map[string]any {
	at := lsp.Position{Line: 1}
	return map[string]any{"range": lsp.Range{Start: at, End: at}, "newText": "import \"strings\"\n"}
}

// answerResolve replies to completionItem/resolve: the item it was sent, plus
// the import edit when it carries the data the "resolve" mode gave it.
func answerResolve(send func(any), m msg) {
	var item map[string]any
	json.Unmarshal(m.Params, &item)
	if data, _ := item["data"].(map[string]any); data["id"] == float64(7) {
		item["additionalTextEdits"] = []any{importEdit()}
	}
	send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": item})
}

// answerCompletion replies to textDocument/completion per CompletionEnvVar.
func answerCompletion(send func(any), m msg, docs map[string]string) {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Position lsp.Position `json:"position"`
		Context  struct {
			TriggerKind      int    `json:"triggerKind"`
			TriggerCharacter string `json:"triggerCharacter"`
		} `json:"context"`
	}
	json.Unmarshal(m.Params, &p)
	logLine := fmt.Sprintf("completion %d:%d %d", p.Position.Line, p.Position.Character, p.Context.TriggerKind)
	if p.Context.TriggerCharacter != "" {
		logLine += " " + p.Context.TriggerCharacter
	}
	appendLog(logLine)

	// The identifier run before the cursor, from the document text.
	prefix := ""
	if lines := strings.Split(docs[p.TextDocument.URI], "\n"); p.Position.Line < len(lines) {
		line := []rune(lines[p.Position.Line])
		end := min(p.Position.Character, len(line))
		start := end
		for start > 0 && (unicode.IsLetter(line[start-1]) || unicode.IsDigit(line[start-1]) || line[start-1] == '_') {
			start--
		}
		prefix = string(line[start:end])
	}
	here := p.Position
	wordRange := lsp.Range{Start: lsp.Position{Line: here.Line, Character: here.Character - len(prefix)}, End: here}

	fn := func(label, detail string) map[string]any {
		return map[string]any{"label": label, "kind": 3, "detail": detail}
	}
	items := func() []any {
		return []any{
			fn("Println", "func(a ...any) (n int, err error)"),
			fn("Printf", "func(format string, a ...any) (n int, err error)"),
			fn("Print", "func(a ...any) (n int, err error)"),
			fn("Sprint", "func(a ...any) string"),
			map[string]any{"label": "apply", "kind": 6, "detail": "int"},
		}
	}

	var result any
	switch os.Getenv(CompletionEnvVar) {
	case "items":
		result = items()
	case "delay":
		time.Sleep(300 * time.Millisecond)
		result = items()
	case "list":
		result = map[string]any{"isIncomplete": false, "items": items()}
	case "incomplete":
		var kept []any
		for _, it := range items() {
			if strings.HasPrefix(strings.ToLower(it.(map[string]any)["label"].(string)), strings.ToLower(prefix)) {
				kept = append(kept, it)
			}
		}
		result = map[string]any{"isIncomplete": true, "items": kept}
	case "defaults":
		result = map[string]any{
			"isIncomplete": false,
			"itemDefaults": map[string]any{"editRange": wordRange},
			"items":        items(),
		}
	case "textedit":
		start := lsp.Position{Line: here.Line, Character: max(here.Character-4, 0)}
		it := fn("Println", "func(a ...any) (n int, err error)")
		it["textEdit"] = map[string]any{"range": lsp.Range{Start: start, End: here}, "newText": "Println"}
		result = []any{it}
	case "import":
		it := fn("Join", "func(elems []string, sep string) string")
		it["additionalTextEdits"] = []any{importEdit()}
		result = []any{it}
	case "resolve":
		it := fn("Join", "func(elems []string, sep string) string")
		it["data"] = map[string]any{"id": 7}
		result = []any{it}
	case "snippet":
		it := fn("Println", "func(a ...any) (n int, err error)")
		it["insertTextFormat"] = 2
		it["insertText"] = "Println(${1:a})$0"
		result = []any{it}
	case "hostile":
		result = []any{
			map[string]any{"label": "esc\x1b[31mred\x1b[0m", "kind": 3, "detail": "d\x1b]0;title\x07x"},
			map[string]any{"label": "line\nbreak", "kind": 3, "detail": "tab\tdetail\nsecond"},
			map[string]any{"label": strings.Repeat("L", 200), "kind": 3, "detail": strings.Repeat("D", 200)},
			map[string]any{"label": "日本語のラベル", "kind": 3, "detail": "詳細な説明"},
		}
	case "many":
		var all []any
		for i := 1; i <= 15; i++ {
			all = append(all, fn(fmt.Sprintf("Item%02d", i), "func()"))
		}
		result = all
	case "error":
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "boom"}})
		return
	case "slow":
		return // never answers
	}
	send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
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

// answerReferences replies to textDocument/references per RefEnvVar.
func answerReferences(send func(any), m msg) {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Context struct {
			IncludeDeclaration bool `json:"includeDeclaration"`
		} `json:"context"`
	}
	json.Unmarshal(m.Params, &p)
	mode := os.Getenv(RefEnvVar)
	if mode == "slow" {
		return // never answers
	}
	if !p.Context.IncludeDeclaration {
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "includeDeclaration missing"}})
		return
	}
	uri := p.TextDocument.URI
	dir := filepath.Dir(lsp.URIToPath(uri))
	other := lsp.PathToURI(filepath.Join(dir, DefOtherFile))
	at := func(u string, line, char int) map[string]any {
		r := lsp.Range{Start: lsp.Position{Line: line, Character: char}, End: lsp.Position{Line: line, Character: char + 1}}
		return map[string]any{"uri": u, "range": r}
	}
	var result any
	switch mode {
	case "many":
		result = []any{at(uri, 2, 5), at(other, 3, 5), at(uri, 0, 0), at(uri, 2, 5)}
	case "one":
		result = []any{at(uri, 2, 5)}
	case "far":
		result = []any{at(uri, 99, 0)}
	case "missing":
		result = []any{at(uri, 2, 5), at(lsp.PathToURI(filepath.Join(dir, "gone.go")), 0, 0)}
	case "error":
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "boom"}})
		return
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

func answerPrepareRename(send func(any), m msg) {
	var p struct {
		Position lsp.Position `json:"position"`
	}
	json.Unmarshal(m.Params, &p)
	r := lsp.Range{
		Start: lsp.Position{Line: p.Position.Line, Character: p.Position.Character},
		End:   lsp.Position{Line: p.Position.Line, Character: p.Position.Character + 3},
	}
	var result any
	switch os.Getenv(PrepareRenameEnvVar) {
	case "range":
		result = r
	case "default":
		result = map[string]any{"defaultBehavior": true}
	case "null":
		result = nil
	case "error":
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32602, "message": "cannot rename here"}})
		return
	case "slow":
		return
	default:
		result = map[string]any{"range": r, "placeholder": "foo"}
	}
	send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
}

func answerRename(send func(any), m msg) {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Position lsp.Position `json:"position"`
		NewName  string       `json:"newName"`
	}
	json.Unmarshal(m.Params, &p)
	uri := p.TextDocument.URI
	other := lsp.PathToURI(filepath.Join(filepath.Dir(lsp.URIToPath(uri)), DefOtherFile))
	editAt := func(line, start, end int) lsp.TextEdit {
		return lsp.TextEdit{
			Range: lsp.Range{
				Start: lsp.Position{Line: line, Character: start},
				End:   lsp.Position{Line: line, Character: end},
			},
			NewText: p.NewName,
		}
	}
	var result any
	switch os.Getenv(RenameEnvVar) {
	case "changes", "noprepare", "":
		result = map[string]any{
			"changes": map[string]any{
				uri: []lsp.TextEdit{editAt(0, 0, 3), editAt(1, 4, 7)},
			},
		}
	case "docchanges":
		result = map[string]any{
			"documentChanges": []any{
				map[string]any{
					"textDocument": map[string]any{"uri": uri, "version": nil},
					"edits":        []lsp.TextEdit{editAt(0, 0, 3)},
				},
				map[string]any{
					"textDocument": map[string]any{"uri": other, "version": nil},
					"edits":        []lsp.TextEdit{editAt(0, 4, 7)},
				},
			},
		}
	case "empty":
		result = nil
	case "nonfile":
		result = map[string]any{
			"changes": map[string]any{
				"jdt://x/y": []lsp.TextEdit{editAt(0, 0, 3)},
			},
		}
	case "resourceop":
		result = map[string]any{
			"documentChanges": []any{
				map[string]any{"kind": "rename", "oldUri": uri, "newUri": other},
			},
		}
	case "error":
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "rename failed"}})
		return
	case "slow":
		return
	}
	send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
}

func answerSignatureHelp(send func(any), m msg, docs map[string]string) {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Position lsp.Position `json:"position"`
	}
	json.Unmarshal(m.Params, &p)
	// Count commas before cursor on the current line to simulate activeParameter.
	activeParam := 0
	if text, ok := docs[p.TextDocument.URI]; ok {
		lines := strings.Split(text, "\n")
		if p.Position.Line >= 0 && p.Position.Line < len(lines) {
			line := lines[p.Position.Line]
			n := min(p.Position.Character, len(line))
			activeParam = strings.Count(line[:n], ",")
		}
	}
	var result any
	switch os.Getenv(SigEnvVar) {
	case "one":
		result = map[string]any{
			"activeSignature": 0,
			"activeParameter": activeParam,
			"signatures": []any{
				map[string]any{
					"label":         "add(a int, b string) bool",
					"documentation": "adds a and b",
					"parameters": []any{
						map[string]any{"label": "a int"},
						map[string]any{"label": "b string"},
					},
				},
			},
		}
	case "offsets":
		result = map[string]any{
			"activeSignature": 0,
			"activeParameter": activeParam,
			"signatures": []any{
				map[string]any{
					"label": "fn(x int, y int)",
					"parameters": []any{
						map[string]any{"label": []int{3, 8}},
						map[string]any{"label": []int{10, 15}},
					},
				},
			},
		}
	case "overloads":
		result = map[string]any{
			"activeSignature": 0,
			"activeParameter": activeParam,
			"signatures": []any{
				map[string]any{
					"label":      "greet(name string)",
					"parameters": []any{map[string]any{"label": "name string"}},
				},
				map[string]any{
					"label":      "greet(name string, loud bool)",
					"parameters": []any{map[string]any{"label": "name string"}, map[string]any{"label": "loud bool"}},
				},
			},
		}
	case "error":
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "sig boom"}})
		return
	case "slow":
		return
	}
	send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
}

func answerCodeAction(send func(any), m msg) {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	json.Unmarshal(m.Params, &p)
	uri := p.TextDocument.URI
	editAt := func(line, start, end int, text string) lsp.TextEdit {
		return lsp.TextEdit{
			Range: lsp.Range{
				Start: lsp.Position{Line: line, Character: start},
				End:   lsp.Position{Line: line, Character: end},
			},
			NewText: text,
		}
	}
	var result any
	switch os.Getenv(CodeActionEnvVar) {
	case "edits":
		result = []any{
			map[string]any{
				"title": "Refactor foo",
				"kind":  "refactor",
				"edit": map[string]any{
					"changes": map[string]any{
						uri: []lsp.TextEdit{editAt(0, 0, 3, "refactored")},
					},
				},
			},
			map[string]any{
				"title":       "Fix foo to bar",
				"kind":        "quickfix",
				"isPreferred": true,
				"edit": map[string]any{
					"changes": map[string]any{
						uri: []lsp.TextEdit{editAt(0, 0, 3, "bar")},
					},
				},
			},
		}
	case "resolve":
		result = []any{
			map[string]any{
				"title": "Resolve fix",
				"kind":  "quickfix",
				"data":  map[string]any{"uri": uri},
			},
		}
	case "command":
		result = []any{
			map[string]any{
				"title":     "Run server fix",
				"command":   "fake.applyFix",
				"arguments": []any{uri},
			},
		}
	case "error":
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "action boom"}})
		return
	}
	send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
}

func answerCodeActionResolve(send func(any), m msg) {
	var p struct {
		Title string `json:"title"`
		Kind  string `json:"kind"`
		Data  struct {
			URI string `json:"uri"`
		} `json:"data"`
	}
	json.Unmarshal(m.Params, &p)
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      m.ID,
		"result": map[string]any{
			"title": p.Title,
			"kind":  p.Kind,
			"edit": map[string]any{
				"changes": map[string]any{
					p.Data.URI: []lsp.TextEdit{{
						Range:   lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 3}},
						NewText: "resolved",
					}},
				},
			},
		},
	})
}

func answerExecuteCommand(send func(any), m msg) {
	var p struct {
		Command   string   `json:"command"`
		Arguments []string `json:"arguments"`
	}
	json.Unmarshal(m.Params, &p)
	if p.Command == "fake.applyFix" && len(p.Arguments) > 0 {
		send(map[string]any{
			"jsonrpc": "2.0",
			"id":      "apply1",
			"method":  "workspace/applyEdit",
			"params": map[string]any{
				"edit": map[string]any{
					"changes": map[string]any{
						p.Arguments[0]: []lsp.TextEdit{{
							Range:   lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 3}},
							NewText: "applied",
						}},
					},
				},
			},
		})
	}
	send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": nil})
}

func answerFormatting(send func(any), m msg) {
	switch os.Getenv(FormatEnvVar) {
	case "slow":
		return
	case "error":
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32603, "message": "format failed"}})
	case "edits":
		send(map[string]any{
			"jsonrpc": "2.0",
			"id":      m.ID,
			"result": []lsp.TextEdit{
				{
					Range:   lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 3}},
					NewText: "formatted",
				},
			},
		})
	default:
		send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": nil})
	}
}
