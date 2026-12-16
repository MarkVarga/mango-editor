package lsp

import "testing"

func TestCustomLintersRegistry(t *testing.T) {
	t.Cleanup(func() {
		SetCustomServers(nil)
		SetCustomLinters(nil)
	})

	// Built-in default for .ts includes eslint as auxiliary server.
	def, ok := DefaultLinterForExt(".ts")
	if !ok || def.Name != "vscode-eslint-language-server" {
		t.Fatalf("DefaultLinterForExt(.ts) = %+v, ok=%v", def, ok)
	}
	active, ok := LinterForExt(".ts")
	if !ok || active.Name != "vscode-eslint-language-server" {
		t.Fatalf("LinterForExt(.ts) = %+v, ok=%v", active, ok)
	}

	// Override .ts linter with biome -> replaces eslint alongside tsserver.
	SetCustomLinter(".ts", ServerSpec{Name: "biome", Command: "biome", Args: []string{"lsp-proxy"}, Mason: "biome"})
	specs := ServersForFile("index.ts")
	if len(specs) != 2 || specs[0].Name != "typescript-language-server" || specs[1].Name != "biome" || specs[1].LanguageID != "typescript" {
		t.Fatalf("ServersForFile(index.ts) with biome = %+v", specs)
	}

	// Disable .ts linter with Command == "none" -> only tsserver remains.
	SetCustomLinter(".ts", ServerSpec{Name: "None", Command: "none"})
	if _, ok := LinterForExt(".ts"); ok {
		t.Fatal("expected LinterForExt(.ts) == false when disabled")
	}
	specs = ServersForFile("index.ts")
	if len(specs) != 1 || specs[0].Name != "typescript-language-server" {
		t.Fatalf("ServersForFile(index.ts) when disabled = %+v", specs)
	}

	// Clear override -> restores built-in eslint.
	ClearCustomLinter(".ts")
	specs = ServersForFile("index.ts")
	if len(specs) != 2 || specs[1].Name != "vscode-eslint-language-server" {
		t.Fatalf("ServersForFile(index.ts) after clear = %+v", specs)
	}

	// Add linter to extension with no default linter (.py -> pyright + ruff).
	SetCustomLinter(".py", ServerSpec{Name: "ruff", Command: "ruff", Args: []string{"server"}, Mason: "ruff"})
	specs = ServersForFile("app.py")
	if len(specs) != 2 || specs[0].Name != "pyright" || specs[1].Name != "ruff" || specs[1].LanguageID != "python" {
		t.Fatalf("ServersForFile(app.py) with ruff = %+v", specs)
	}

	// Add linter to extension with no primary LSP (.md -> harper-ls).
	SetCustomLinter(".md", ServerSpec{Name: "harper-ls", Command: "harper-ls", Args: []string{"--stdio"}})
	specs = ServersForFile("README.md")
	if len(specs) != 1 || specs[0].Name != "harper-ls" || specs[0].LanguageID != "md" {
		t.Fatalf("ServersForFile(README.md) with harper-ls = %+v", specs)
	}
}
