package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindRegexAndWholeWord(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "foo foobar bar_foo foo123 foo\n",
	})
	m = openFile(t, m, dir, "a.go")

	// Open find and search "foo" -> 5 literal matches.
	m = press(t, m, "ctrl+k", "f")
	m = typeText(t, m, "foo")
	if len(m.find.matches) != 5 {
		t.Fatalf("literal matches = %d, want 5", len(m.find.matches))
	}

	// Toggle Whole Word (Alt+W) -> only 2 standalone "foo" matches.
	m = press(t, m, "alt+w")
	if len(m.find.matches) != 2 {
		t.Fatalf("whole-word matches = %d, want 2: %+v", len(m.find.matches), m.find.matches)
	}
	m = press(t, m, "alt+w") // off

	// Toggle Regex (Alt+R) and search "foo[0-9]+" -> 1 match ("foo123").
	m = press(t, m, "alt+r", "ctrl+a")
	m = typeText(t, m, "foo[0-9]+")
	if len(m.find.matches) != 1 || m.find.matches[0].startCol != 19 {
		t.Fatalf("regex matches = %+v", m.find.matches)
	}

	// Invalid regex sets regexErr cleanly without panicking.
	m = press(t, m, "ctrl+a")
	m = typeText(t, m, "[unclosed")
	if m.find.regexErr == "" || len(m.find.matches) != 0 {
		t.Fatalf("expected regexErr for invalid regex: err=%q matches=%d", m.find.regexErr, len(m.find.matches))
	}
}

func TestProjectSearchGlobRegexAndReplaceAll(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go":      "oldVal := 1\noldValue := 2\n",
		"b.go":      "x := oldVal\n",
		"b_test.go": "y := oldVal\n",
		"notes.txt": "oldVal here\n",
	})
	// Open a.go so we test replacing in BOTH an open buffer and an unopened file on disk.
	m = openFile(t, m, dir, "a.go")

	// Open Project Search, search "oldVal" with whole-word (Alt+W) and glob "*.go, !*_test.go".
	m = press(t, m, "ctrl+k", "/")
	m = typeText(t, m, "oldVal")
	m = press(t, m, "alt+w")
	m = press(t, m, "tab") // focus Files glob field
	m = typeText(t, m, "*.go, !*_test.go")

	// Execute the async search command synchronously via runProjectSearch.
	cmd := m.triggerProjectSearch()
	if cmd == nil {
		t.Fatal("expected search cmd")
	}
	m = update(t, m, cmd())
	if len(m.search.matches) != 2 {
		t.Fatalf("filtered whole-word matches = %d, want 2 (a.go + b.go): %+v", len(m.search.matches), m.search.matches)
	}

	// Open Replace field (Ctrl+H), type "newVal", execute Replace All (Ctrl+R).
	m = press(t, m, "ctrl+h")
	m = typeText(t, m, "newVal")
	m = press(t, m, "ctrl+r")

	// Open buffer a.go updated in place (oldVal -> newVal, oldValue untouched).
	if got := m.buf.Text(); got != "newVal := 1\noldValue := 2\n" {
		t.Fatalf("open buffer a.go = %q", got)
	}
	// Unopened b.go updated on disk.
	bRaw, err := os.ReadFile(filepath.Join(dir, "b.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(bRaw) != "x := newVal\n" {
		t.Fatalf("disk b.go = %q, want %q", string(bRaw), "x := newVal\n")
	}
	// Excluded b_test.go and notes.txt untouched.
	tRaw, _ := os.ReadFile(filepath.Join(dir, "b_test.go"))
	if !strings.Contains(string(tRaw), "oldVal") {
		t.Fatalf("excluded b_test.go should not be modified: %q", string(tRaw))
	}
	nRaw, _ := os.ReadFile(filepath.Join(dir, "notes.txt"))
	if !strings.Contains(string(nRaw), "oldVal") {
		t.Fatalf("excluded notes.txt should not be modified: %q", string(nRaw))
	}
}
