package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEditorConfigIndentTrimAndFinalNewlineOnSave(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		".editorconfig": "root = true\n\n[*.py]\nindent_style = space\nindent_size = 4\ntrim_trailing_whitespace = true\ninsert_final_newline = true\nend_of_line = lf\n",
		"app.py":        "def f():\n",
	})
	m = openFile(t, m, dir, "app.py")
	m = press(t, m, "down")
	m = press(t, m, "tab")
	m = typeText(t, m, "return 1   ")
	if got := string(m.buf.Line(1)); got != "    return 1   " {
		t.Fatalf("after Tab on .py = %q, want 4 spaces", got)
	}

	m = press(t, m, "ctrl+s")
	raw, err := os.ReadFile(filepath.Join(dir, "app.py"))
	if err != nil {
		t.Fatal(err)
	}
	want := "def f():\n    return 1\n"
	if string(raw) != want {
		t.Fatalf("saved file = %q, want %q", string(raw), want)
	}
}

func TestConfigInsertSpacesOverrideAndTrimOnSave(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"note.txt": "hi"})
	yes := true
	m.cfg.InsertSpaces = &yes
	m.cfg.TabWidth = 3
	m.cfg.TrimTrailingWhitespace = true
	m = openFile(t, m, dir, "note.txt")
	m = press(t, m, "home", "tab", "end")
	m = typeText(t, m, "   ")
	if got := string(m.buf.Line(0)); got != "   hi   " {
		t.Fatalf("line = %q, want 3 spaces prefix", got)
	}
	m = press(t, m, "ctrl+s")
	raw, err := os.ReadFile(filepath.Join(dir, "note.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "   hi" {
		t.Fatalf("saved = %q, want %q", string(raw), "   hi")
	}
}
