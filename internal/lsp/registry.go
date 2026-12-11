package lsp

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// ErrNotInstalled means the server's command was not found.
var ErrNotInstalled = errors.New("language server not installed")

// ServerSpec describes how to start a language server for a file type.
type ServerSpec struct {
	Name, Command string
	Args          []string
	LanguageID    string
	InstallHint   string
	Mason         string // mason-registry package name; empty when Mango can't install it
}

var (
	gopls        = ServerSpec{Name: "gopls", Command: "gopls", Mason: "gopls", InstallHint: "go install golang.org/x/tools/gopls@latest"}
	tsls         = ServerSpec{Name: "typescript-language-server", Command: "typescript-language-server", Args: []string{"--stdio"}, Mason: "typescript-language-server", InstallHint: "npm i -g typescript-language-server typescript"}
	eslint       = ServerSpec{Name: "vscode-eslint-language-server", Command: "vscode-eslint-language-server", Args: []string{"--stdio"}, Mason: "eslint-lsp", InstallHint: "npm i -g vscode-langservers-extracted"}
	pyright      = ServerSpec{Name: "pyright", Command: "pyright-langserver", Args: []string{"--stdio"}, Mason: "pyright", InstallHint: "npm i -g pyright"}
	rustAnalyzer = ServerSpec{Name: "rust-analyzer", Command: "rust-analyzer", Mason: "rust-analyzer", InstallHint: "rustup component add rust-analyzer"}
	luals        = ServerSpec{Name: "lua-language-server", Command: "lua-language-server", Mason: "lua-language-server", InstallHint: "see github.com/LuaLS/lua-language-server/releases"}
	jsonls       = ServerSpec{Name: "vscode-json-language-server", Command: "vscode-json-language-server", Args: []string{"--stdio"}, Mason: "json-lsp", InstallHint: "npm i -g vscode-langservers-extracted"}
	cssls        = ServerSpec{Name: "vscode-css-language-server", Command: "vscode-css-language-server", Args: []string{"--stdio"}, Mason: "css-lsp", InstallHint: "npm i -g vscode-langservers-extracted"}
	htmlls       = ServerSpec{Name: "vscode-html-language-server", Command: "vscode-html-language-server", Args: []string{"--stdio"}, Mason: "html-lsp", InstallHint: "npm i -g vscode-langservers-extracted"}
	yamlls       = ServerSpec{Name: "yaml-language-server", Command: "yaml-language-server", Args: []string{"--stdio"}, Mason: "yaml-language-server", InstallHint: "npm i -g yaml-language-server"}
	bashls       = ServerSpec{Name: "bash-language-server", Command: "bash-language-server", Args: []string{"start"}, Mason: "bash-language-server", InstallHint: "npm i -g bash-language-server"}
	clangd       = ServerSpec{Name: "clangd", Command: "clangd", Mason: "clangd", InstallHint: "see github.com/clangd/clangd/releases"}
)

// byExt maps a lower-case extension to a primary server, optional auxiliary
// servers (such as linters), and the document's languageId.
var byExt = map[string]struct {
	spec ServerSpec
	aux  []ServerSpec
	lang string
}{
	".go":   {spec: gopls, lang: "go"},
	".ts":   {spec: tsls, aux: []ServerSpec{eslint}, lang: "typescript"},
	".tsx":  {spec: tsls, aux: []ServerSpec{eslint}, lang: "typescriptreact"},
	".js":   {spec: tsls, aux: []ServerSpec{eslint}, lang: "javascript"},
	".jsx":  {spec: tsls, aux: []ServerSpec{eslint}, lang: "javascriptreact"},
	".py":   {spec: pyright, lang: "python"},
	".rs":   {spec: rustAnalyzer, lang: "rust"},
	".lua":  {spec: luals, lang: "lua"},
	".json": {spec: jsonls, lang: "json"},
	".css":  {spec: cssls, lang: "css"},
	".scss": {spec: cssls, lang: "scss"},
	".less": {spec: cssls, lang: "less"},
	".html": {spec: htmlls, lang: "html"},
	".htm":  {spec: htmlls, lang: "html"},
	".yaml": {spec: yamlls, lang: "yaml"},
	".yml":  {spec: yamlls, lang: "yaml"},
	".sh":   {spec: bashls, lang: "shellscript"},
	".bash": {spec: bashls, lang: "shellscript"},
	".c":    {spec: clangd, lang: "c"},
	".h":    {spec: clangd, lang: "c"},
	".cpp":  {spec: clangd, lang: "cpp"},
	".cc":   {spec: clangd, lang: "cpp"},
	".hpp":  {spec: clangd, lang: "cpp"},
}

// CatalogEntry describes an available language server in the configure/install
// picker along with the file extensions it commonly handles.
type CatalogEntry struct {
	Spec       ServerSpec
	Extensions []string
	Summary    string
}

var (
	customMu    sync.RWMutex
	customByExt = map[string]ServerSpec{}
)

// SetCustomServers replaces all user-configured extension -> ServerSpec mappings.
func SetCustomServers(m map[string]ServerSpec) {
	customMu.Lock()
	defer customMu.Unlock()
	customByExt = make(map[string]ServerSpec, len(m))
	for ext, spec := range m {
		ext = normalizeExt(ext)
		if ext == "" || strings.TrimSpace(spec.Command) == "" {
			continue
		}
		if spec.Name == "" {
			spec.Name = filepath.Base(spec.Command)
		}
		if spec.LanguageID == "" {
			spec.LanguageID = strings.TrimPrefix(ext, ".")
		}
		spec.Args = append([]string(nil), spec.Args...)
		customByExt[ext] = spec
	}
}

// SetCustomServer registers or updates a single extension -> ServerSpec mapping.
func SetCustomServer(ext string, spec ServerSpec) {
	ext = normalizeExt(ext)
	if ext == "" || strings.TrimSpace(spec.Command) == "" {
		return
	}
	if spec.Name == "" {
		spec.Name = filepath.Base(spec.Command)
	}
	if spec.LanguageID == "" {
		spec.LanguageID = strings.TrimPrefix(ext, ".")
	}
	spec.Args = append([]string(nil), spec.Args...)
	customMu.Lock()
	customByExt[ext] = spec
	customMu.Unlock()
}

func normalizeExt(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext == "" {
		return ""
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return ext
}

// ServerCatalog returns built-in and popular Mason-installable language servers
// that users can bind to any file extension.
func ServerCatalog() []CatalogEntry {
	return []CatalogEntry{
		{Spec: gopls, Extensions: []string{".go"}, Summary: "Go"},
		{Spec: tsls, Extensions: []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"}, Summary: "TypeScript / JavaScript"},
		{Spec: pyright, Extensions: []string{".py", ".pyw"}, Summary: "Python"},
		{Spec: rustAnalyzer, Extensions: []string{".rs"}, Summary: "Rust"},
		{Spec: clangd, Extensions: []string{".c", ".h", ".cpp", ".cc", ".hpp"}, Summary: "C / C++"},
		{Spec: luals, Extensions: []string{".lua"}, Summary: "Lua"},
		{Spec: jsonls, Extensions: []string{".json", ".jsonc"}, Summary: "JSON"},
		{Spec: cssls, Extensions: []string{".css", ".scss", ".less"}, Summary: "CSS / SCSS / Less"},
		{Spec: htmlls, Extensions: []string{".html", ".htm"}, Summary: "HTML"},
		{Spec: yamlls, Extensions: []string{".yaml", ".yml"}, Summary: "YAML"},
		{Spec: bashls, Extensions: []string{".sh", ".bash", ".zsh"}, Summary: "Bash / Shell"},
		{Spec: ServerSpec{Name: "taplo", Command: "taplo", Args: []string{"lsp", "stdio"}, LanguageID: "toml", Mason: "taplo", InstallHint: "cargo install taplo-cli --features lsp"}, Extensions: []string{".toml"}, Summary: "TOML"},
		{Spec: ServerSpec{Name: "marksman", Command: "marksman", Args: []string{"server"}, LanguageID: "markdown", Mason: "marksman", InstallHint: "see github.com/artempyanykh/marksman"}, Extensions: []string{".md", ".markdown"}, Summary: "Markdown"},
		{Spec: ServerSpec{Name: "zls", Command: "zls", LanguageID: "zig", Mason: "zls", InstallHint: "see github.com/zigtools/zls"}, Extensions: []string{".zig"}, Summary: "Zig"},
		{Spec: ServerSpec{Name: "terraform-ls", Command: "terraform-ls", Args: []string{"serve"}, LanguageID: "terraform", Mason: "terraform-ls", InstallHint: "see github.com/hashicorp/terraform-ls"}, Extensions: []string{".tf", ".tfvars"}, Summary: "Terraform"},
		{Spec: ServerSpec{Name: "docker-langserver", Command: "docker-langserver", Args: []string{"--stdio"}, LanguageID: "dockerfile", Mason: "dockerfile-language-server", InstallHint: "npm i -g dockerfile-language-server-nodejs"}, Extensions: []string{".dockerfile"}, Summary: "Dockerfile"},
		{Spec: ServerSpec{Name: "kotlin-language-server", Command: "kotlin-language-server", LanguageID: "kotlin", Mason: "kotlin-language-server", InstallHint: "see github.com/fwcd/kotlin-language-server"}, Extensions: []string{".kt", ".kts"}, Summary: "Kotlin"},
		{Spec: ServerSpec{Name: "jdtls", Command: "jdtls", LanguageID: "java", Mason: "jdtls", InstallHint: "see github.com/eclipse-jdtls/eclipse.jdt.ls"}, Extensions: []string{".java"}, Summary: "Java"},
		{Spec: ServerSpec{Name: "ruby-lsp", Command: "ruby-lsp", LanguageID: "ruby", Mason: "ruby-lsp", InstallHint: "gem install ruby-lsp"}, Extensions: []string{".rb"}, Summary: "Ruby"},
		{Spec: ServerSpec{Name: "intelephense", Command: "intelephense", Args: []string{"--stdio"}, LanguageID: "php", Mason: "intelephense", InstallHint: "npm i -g intelephense"}, Extensions: []string{".php"}, Summary: "PHP"},
		{Spec: ServerSpec{Name: "svelteserver", Command: "svelteserver", Args: []string{"--stdio"}, LanguageID: "svelte", Mason: "svelte-language-server", InstallHint: "npm i -g svelte-language-server"}, Extensions: []string{".svelte"}, Summary: "Svelte"},
		{Spec: ServerSpec{Name: "vue-language-server", Command: "vue-language-server", Args: []string{"--stdio"}, LanguageID: "vue", Mason: "vue-language-server", InstallHint: "npm i -g @vue/language-server"}, Extensions: []string{".vue"}, Summary: "Vue"},
		{Spec: ServerSpec{Name: "sqls", Command: "sqls", LanguageID: "sql", Mason: "sqls", InstallHint: "go install github.com/sqls-server/sqls@latest"}, Extensions: []string{".sql"}, Summary: "SQL"},
		{Spec: ServerSpec{Name: "graphql-lsp", Command: "graphql-lsp", Args: []string{"server", "-m", "stream"}, LanguageID: "graphql", Mason: "graphql-language-service-cli", InstallHint: "npm i -g graphql-language-service-cli"}, Extensions: []string{".graphql", ".gql"}, Summary: "GraphQL"},
	}
}

// ForFile returns the primary server for path's extension, with LanguageID filled in.
func ForFile(path string) (ServerSpec, bool) {
	specs := ServersForFile(path)
	if len(specs) == 0 {
		return ServerSpec{}, false
	}
	return specs[0], true
}

// ServersForFile returns all servers for path's extension (primary first, then
// any auxiliary servers such as linters), each with LanguageID filled in.
// User-configured mappings (SetCustomServer / SetCustomServers) take precedence.
func ServersForFile(path string) []ServerSpec {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != "" {
		customMu.RLock()
		spec, ok := customByExt[ext]
		customMu.RUnlock()
		if ok {
			spec.Args = append([]string(nil), spec.Args...)
			if spec.LanguageID == "" {
				spec.LanguageID = strings.TrimPrefix(ext, ".")
			}
			return []ServerSpec{spec}
		}
	}
	e, ok := byExt[ext]
	if !ok {
		return nil
	}
	out := make([]ServerSpec, 0, 1+len(e.aux))
	clone := func(s ServerSpec) ServerSpec {
		s.Args = append([]string(nil), s.Args...)
		s.LanguageID = e.lang
		return s
	}
	out = append(out, clone(e.spec))
	for _, a := range e.aux {
		out = append(out, clone(a))
	}
	return out
}

// Resolve finds the server executable on PATH, then in the Go bin directory
// (where `go install` puts gopls, often not on PATH).
func Resolve(spec ServerSpec) (string, error) {
	if exe, err := exec.LookPath(spec.Command); err == nil {
		return exe, nil
	}
	name := spec.Command
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, dir := range goBinDirs() {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("%w: %s (install: %s)", ErrNotInstalled, spec.Name, spec.InstallHint)
}

func goBinDirs() []string {
	var dirs []string
	if gb := os.Getenv("GOBIN"); gb != "" {
		dirs = append(dirs, gb)
	}
	if gp := os.Getenv("GOPATH"); gp != "" {
		dirs = append(dirs, filepath.Join(gp, "bin"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, "go", "bin"))
	}
	return dirs
}
