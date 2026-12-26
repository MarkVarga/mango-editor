package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

// codeSnippet is one built-in or user-loaded snippet definition.
type codeSnippet struct {
	Prefix      string
	Body        string
	Description string
}

// vsCodeSnippetEntry matches the standard VS Code snippet JSON schema where
// both "prefix" and "body" may be either a single string or an array of strings.
type vsCodeSnippetEntry struct {
	Prefix      json.RawMessage `json:"prefix"`
	Body        json.RawMessage `json:"body"`
	Description string          `json:"description"`
}

// parseVSCodeSnippetsJSON parses a VS Code `.json` / `.code-snippets` payload
// (supporting `//` and `/* */` JSONC comments).
func parseVSCodeSnippetsJSON(data []byte) ([]codeSnippet, error) {
	cleaned := stripJSONComments(data)
	var raw map[string]vsCodeSnippetEntry
	if err := json.Unmarshal(cleaned, &raw); err != nil {
		return nil, err
	}
	var out []codeSnippet
	for name, entry := range raw {
		prefixes := parseStringOrSlice(entry.Prefix)
		bodyLines := parseStringOrSlice(entry.Body)
		if len(prefixes) == 0 || len(bodyLines) == 0 {
			continue
		}
		body := strings.Join(bodyLines, "\n")
		desc := entry.Description
		if desc == "" {
			desc = name
		}
		for _, p := range prefixes {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			out = append(out, codeSnippet{
				Prefix:      p,
				Body:        body,
				Description: desc,
			})
		}
	}
	return out, nil
}

func parseStringOrSlice(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return []string{single}
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		return many
	}
	return nil
}

// stripJSONComments strips // line comments and /* */ block comments outside
// JSON string literals so VS Code JSONC snippet files parse cleanly.
func stripJSONComments(in []byte) []byte {
	out := make([]byte, 0, len(in))
	inStr := false
	escaped := false
	for i := 0; i < len(in); i++ {
		c := in[i]
		if inStr {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out = append(out, c)
			continue
		}
		if c == '/' && i+1 < len(in) && in[i+1] == '/' {
			for i < len(in) && in[i] != '\n' {
				i++
			}
			if i < len(in) {
				out = append(out, '\n')
			}
			continue
		}
		if c == '/' && i+1 < len(in) && in[i+1] == '*' {
			i += 2
			for i+1 < len(in) && !(in[i] == '*' && in[i+1] == '/') {
				i++
			}
			i++ // skip '/'
			continue
		}
		out = append(out, c)
	}
	return out
}

func snippetLangForFile(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "typescriptreact"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".jsx":
		return "javascriptreact"
	default:
		return ""
	}
}

func builtinSnippetsForLang(lang string) []codeSnippet {
	switch lang {
	case "go":
		return []codeSnippet{
			{Prefix: "iferr", Body: "if err != nil {\n\treturn ${1:err}\n}$0", Description: "if err != nil return"},
			{Prefix: "func", Body: "func ${1:name}(${2:params}) ${3:error} {\n\t$0\n}", Description: "function declaration"},
			{Prefix: "meth", Body: "func (${1:r} *${2:Type}) ${3:Name}(${4:params}) ${5:error} {\n\t$0\n}", Description: "method declaration"},
			{Prefix: "forr", Body: "for ${1:i}, ${2:v} := range ${3:items} {\n\t$0\n}", Description: "for range loop"},
			{Prefix: "testf", Body: "func Test${1:Name}(t *testing.T) {\n\t$0\n}", Description: "Go unit test"},
			{Prefix: "tstruct", Body: "type ${1:Name} struct {\n\t$0\n}", Description: "struct type"},
			{Prefix: "fmtp", Body: "fmt.Println(${1:val})$0", Description: "fmt.Println"},
		}
	case "typescript":
		return append(jsCommonSnippets(),
			codeSnippet{Prefix: "iface", Body: "interface ${1:Name} {\n\t$0\n}", Description: "TypeScript interface"},
			codeSnippet{Prefix: "type", Body: "type ${1:Name} = ${2:unknown};$0", Description: "TypeScript type alias"},
		)
	case "typescriptreact":
		s := append(jsCommonSnippets(), reactSnippets()...)
		s = append(s,
			codeSnippet{Prefix: "iface", Body: "interface ${1:Props} {\n\t$0\n}", Description: "TypeScript interface"},
		)
		return s
	case "javascript":
		return jsCommonSnippets()
	case "javascriptreact":
		return append(jsCommonSnippets(), reactSnippets()...)
	default:
		return nil
	}
}

func jsCommonSnippets() []codeSnippet {
	return []codeSnippet{
		{Prefix: "clg", Body: "console.log(${1:val});$0", Description: "console.log"},
		{Prefix: "afn", Body: "const ${1:name} = (${2:params}) => {\n\t$0\n};", Description: "arrow function"},
		{Prefix: "imp", Body: "import { ${2:name} } from '${1:module}';$0", Description: "named import"},
		{Prefix: "tryc", Body: "try {\n\t$1\n} catch (${2:err}) {\n\t$0\n}", Description: "try / catch block"},
	}
}

func reactSnippets() []codeSnippet {
	return []codeSnippet{
		{Prefix: "rfc", Body: "export function ${1:Component}(${2:props}) {\n\treturn (\n\t\t<div>$0</div>\n\t);\n}", Description: "React function component"},
		{Prefix: "us", Body: "const [${1:state}, set${2:State}] = useState(${3:initial});$0", Description: "React useState hook"},
		{Prefix: "ue", Body: "useEffect(() => {\n\t$1\n}, [${2:deps}]);$0", Description: "React useEffect hook"},
		{Prefix: "um", Body: "const ${1:value} = useMemo(() => ${2:compute}, [${3:deps}]);$0", Description: "React useMemo hook"},
		{Prefix: "ucb", Body: "const ${1:fn} = useCallback((${2:args}) => {\n\t$3\n}, [${4:deps}]);$0", Description: "React useCallback hook"},
	}
}

const userSnippetCacheTTL = 5 * time.Second

type snippetFileStamp struct {
	exists  bool
	modTime time.Time
	size    int64
}

type snippetCacheEntry struct {
	checkedAt time.Time
	stamps    []snippetFileStamp
	snippets  []codeSnippet
}

var (
	userSnippetCacheMu sync.RWMutex
	userSnippetCache   = map[string]snippetCacheEntry{}
)

func statSnippetFiles(files []string) []snippetFileStamp {
	stamps := make([]snippetFileStamp, len(files))
	for i, f := range files {
		if info, err := os.Stat(f); err == nil && !info.IsDir() {
			stamps[i] = snippetFileStamp{exists: true, modTime: info.ModTime(), size: info.Size()}
		}
	}
	return stamps
}

func snippetStampsEqual(a, b []snippetFileStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].exists != b[i].exists || a[i].size != b[i].size || !a[i].modTime.Equal(b[i].modTime) {
			return false
		}
	}
	return true
}

// loadUserSnippetsFromDir reads optional `<lang>.json` and `global.json` VS Code
// snippet files from dir, caching parsed snippets to avoid repeated synchronous
// disk reads on every completion response. Missing files or directories are
// silently ignored.
func loadUserSnippetsFromDir(dir, lang string) []codeSnippet {
	if dir == "" {
		return nil
	}
	var files []string
	if lang != "" {
		files = append(files, filepath.Join(dir, lang+".json"))
	}
	files = append(files, filepath.Join(dir, "global.json"))

	key := dir + "\x00" + lang
	now := time.Now()

	userSnippetCacheMu.RLock()
	entry, ok := userSnippetCache[key]
	userSnippetCacheMu.RUnlock()
	if ok && now.Sub(entry.checkedAt) < userSnippetCacheTTL {
		return entry.snippets
	}

	stamps := statSnippetFiles(files)
	if ok && snippetStampsEqual(entry.stamps, stamps) {
		userSnippetCacheMu.Lock()
		entry.checkedAt = now
		userSnippetCache[key] = entry
		userSnippetCacheMu.Unlock()
		return entry.snippets
	}

	var out []codeSnippet
	for i, f := range files {
		if !stamps[i].exists {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if parsed, err := parseVSCodeSnippetsJSON(data); err == nil {
			out = append(out, parsed...)
		}
	}

	userSnippetCacheMu.Lock()
	userSnippetCache[key] = snippetCacheEntry{
		checkedAt: now,
		stamps:    stamps,
		snippets:  out,
	}
	userSnippetCacheMu.Unlock()
	return out
}

// snippetCompletionItems returns built-in + user VS Code snippets for filePath
// converted to lsp.CompletionItem values.
func (m Model) snippetCompletionItems(filePath string) []lsp.CompletionItem {
	lang := snippetLangForFile(filePath)
	snips := builtinSnippetsForLang(lang)

	if cfgDir, err := config.Dir(); err == nil {
		snips = append(snips, loadUserSnippetsFromDir(filepath.Join(cfgDir, "snippets"), lang)...)
	}
	if m.root != "" {
		snips = append(snips, loadUserSnippetsFromDir(filepath.Join(m.root, ".mango", "snippets"), lang)...)
	}
	if len(snips) == 0 {
		return nil
	}
	items := make([]lsp.CompletionItem, 0, len(snips))
	for _, s := range snips {
		items = append(items, lsp.CompletionItem{
			Label:      s.Prefix,
			Kind:       15, // LSP CompletionItemKind Snippet
			Detail:     "snippet · " + s.Description,
			InsertText: s.Body,
			Snippet:    true,
			SortText:   "zzz_" + s.Prefix,
		})
	}
	return items
}

// mergeSnippetCompletions appends non-duplicate snippet items whose prefix
// matches the typed word (when non-empty, or all snippets for standalone snippet mode).
func mergeSnippetCompletions(existing []lsp.CompletionItem, snippets []lsp.CompletionItem, word string, includeAllWhenEmpty bool) []lsp.CompletionItem {
	if len(snippets) == 0 {
		return existing
	}
	seen := make(map[string]bool, len(existing))
	for _, it := range existing {
		seen[it.Label] = true
	}
	lw := strings.ToLower(word)
	out := existing
	for _, sn := range snippets {
		if seen[sn.Label] {
			continue
		}
		if lw == "" && !includeAllWhenEmpty {
			continue
		}
		if lw != "" && !strings.HasPrefix(strings.ToLower(sn.Label), lw) {
			continue
		}
		out = append(out, sn)
		seen[sn.Label] = true
	}
	return out
}
