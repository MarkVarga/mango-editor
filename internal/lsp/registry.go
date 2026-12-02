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
	Mason         string // mason-registry package name; empty when VsGo can't install it
}

var (
	gopls        = ServerSpec{Name: "gopls", Command: "gopls", Mason: "gopls", InstallHint: "go install golang.org/x/tools/gopls@latest"}
	tsls         = ServerSpec{Name: "typescript-language-server", Command: "typescript-language-server", Args: []string{"--stdio"}, Mason: "typescript-language-server", InstallHint: "npm i -g typescript-language-server typescript"}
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

// byExt maps a lower-case extension to a server and the document's languageId.
var byExt = map[string]struct {
	spec ServerSpec
	lang string
}{
	".go":   {gopls, "go"},
	".ts":   {tsls, "typescript"},
	".tsx":  {tsls, "typescriptreact"},
	".js":   {tsls, "javascript"},
	".jsx":  {tsls, "javascriptreact"},
	".py":   {pyright, "python"},
	".rs":   {rustAnalyzer, "rust"},
	".lua":  {luals, "lua"},
	".json": {jsonls, "json"},
	".css":  {cssls, "css"},
	".scss": {cssls, "scss"},
	".less": {cssls, "less"},
	".html": {htmlls, "html"},
	".htm":  {htmlls, "html"},
	".yaml": {yamlls, "yaml"},
	".yml":  {yamlls, "yaml"},
	".sh":   {bashls, "shellscript"},
	".bash": {bashls, "shellscript"},
	".c":    {clangd, "c"},
	".h":    {clangd, "c"},
	".cpp":  {clangd, "cpp"},
	".cc":   {clangd, "cpp"},
	".hpp":  {clangd, "cpp"},
}

// ForFile returns the server for path's extension, with LanguageID filled in.
func ForFile(path string) (ServerSpec, bool) {
	e, ok := byExt[strings.ToLower(filepath.Ext(path))]
	if !ok {
		return ServerSpec{}, false
	}
	s := e.spec
	s.Args = append([]string(nil), s.Args...)
	s.LanguageID = e.lang
	return s, true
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
