package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveEditorConfigHierarchyAndGlobs(t *testing.T) {
	root := t.TempDir()
	// Outer .editorconfig above root = true should be ignored.
	writeTestFile(t, filepath.Join(root, ".editorconfig"), "[*]\nindent_style = tab\nindent_size = 8\n")

	proj := filepath.Join(root, "proj")
	writeTestFile(t, filepath.Join(proj, ".editorconfig"), `
root = true

[*]
indent_style = space
indent_size = 2
end_of_line = lf
trim_trailing_whitespace = true
insert_final_newline = true

[*.go]
indent_style = tab
indent_size = tab
tab_width = 4

[*.{py,pyi}]
indent_size = 4

[src/**/*.ts]
indent_size = 2
end_of_line = crlf
`)
	writeTestFile(t, filepath.Join(proj, "src", ".editorconfig"), `
[special.ts]
indent_size = 4
trim_trailing_whitespace = false
`)

	goProps := ResolveEditorConfig(filepath.Join(proj, "main.go"))
	if goProps.IndentStyle != "tab" || goProps.IndentSize != 4 || goProps.TabWidth != 4 || goProps.EndOfLine != "lf" {
		t.Fatalf("goProps = %+v", goProps)
	}
	if goProps.TrimTrailingWhitespace == nil || !*goProps.TrimTrailingWhitespace {
		t.Fatalf("expected trim_trailing_whitespace=true for goProps: %+v", goProps)
	}
	if goProps.InsertFinalNewline == nil || !*goProps.InsertFinalNewline {
		t.Fatalf("expected insert_final_newline=true for goProps: %+v", goProps)
	}

	pyProps := ResolveEditorConfig(filepath.Join(proj, "pkg", "mod.py"))
	if pyProps.IndentStyle != "space" || pyProps.IndentSize != 4 {
		t.Fatalf("pyProps = %+v", pyProps)
	}

	tsProps := ResolveEditorConfig(filepath.Join(proj, "src", "nested", "app.ts"))
	if tsProps.IndentStyle != "space" || tsProps.IndentSize != 2 || tsProps.EndOfLine != "crlf" {
		t.Fatalf("tsProps = %+v", tsProps)
	}

	specProps := ResolveEditorConfig(filepath.Join(proj, "src", "special.ts"))
	if specProps.IndentSize != 4 || specProps.TrimTrailingWhitespace == nil || *specProps.TrimTrailingWhitespace {
		t.Fatalf("specProps = %+v", specProps)
	}
}

func writeTestFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
