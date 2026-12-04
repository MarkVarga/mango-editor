package lsp

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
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
func ServersForFile(path string) []ServerSpec {
	e, ok := byExt[strings.ToLower(filepath.Ext(path))]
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
