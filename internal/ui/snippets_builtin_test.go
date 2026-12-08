package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

func TestParseVSCodeSnippetsJSON(t *testing.T) {
	raw := []byte(`{
		// Single-line comment
		"Console Log": {
			"prefix": ["log", "cl"],
			"body": [
				"console.log($1);",
				"$0"
			],
			"description": "Log to console"
		},
		/* Block comment */
		"Simple": {
			"prefix": "hi",
			"body": "hello ${1:world}"
		}
	}`)
	snips, err := parseVSCodeSnippetsJSON(raw)
	if err != nil {
		t.Fatalf("parseVSCodeSnippetsJSON: %v", err)
	}
	if len(snips) != 3 {
		t.Fatalf("len(snips) = %d, want 3", len(snips))
	}
}

func TestBuiltinAndProjectSnippetsInCompletion(t *testing.T) {
	dir := t.TempDir()
	// Add a custom project-level VS Code snippet JSON file.
	snipDir := filepath.Join(dir, ".mango", "snippets")
	if err := os.MkdirAll(snipDir, 0o755); err != nil {
		t.Fatal(err)
	}
	custom := `{"Custom Greeting": {"prefix": "mghello", "body": ["// hello ${1:mango}$0"], "description": "Custom"}}`
	if err := os.WriteFile(filepath.Join(snipDir, "go.json"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	fp := filepath.Join(dir, "main.go")
	if err := os.WriteFile(fp, []byte("package main\n\niferr"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.OpenFile(fp); err != nil {
		t.Fatal(err)
	}
	m.focus = focusEditor
	m.cur.Line = 2
	m.cur.Col = 5 // right after "iferr"

	// Without any LSP server running, Ctrl+Space offers the built-in Go "iferr" snippet.
	m.requestCompletion(true, lsp.CompletionTrigger{Kind: lsp.TriggerInvoked})
	if m.comp == nil || !m.comp.visible() {
		t.Fatalf("expected snippet completion popup to open")
	}
	if got := m.comp.list.Items[m.comp.shown[0]].Label; got != "iferr" {
		t.Fatalf("first snippet = %q, want iferr", got)
	}

	// Accept with Enter -> expands snippet with tabstop!
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if !strings.Contains(m.buf.Text(), "if err != nil {") {
		t.Fatalf("expected expanded iferr snippet, got:\n%s", m.buf.Text())
	}

	// Verify custom project VS Code JSON snippet is also loaded for Go files.
	items := m.snippetCompletionItems(fp)
	foundCustom := false
	for _, it := range items {
		if it.Label == "mghello" {
			foundCustom = true
			break
		}
	}
	if !foundCustom {
		t.Fatalf("expected custom .mango/snippets/go.json snippet 'mghello' to be loaded")
	}
}
