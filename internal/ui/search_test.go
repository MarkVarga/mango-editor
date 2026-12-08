package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func typeSearch(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m = update(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func TestProjectSearchFindsAcrossFilesAndJumpsWithHistory(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go":                "package a\nfunc Alpha() {}\n",
		"sub/b.go":            "package sub\n// call\nfunc Beta() { Alpha() }\n",
		"node_modules/x/a.js": "Alpha()\n",
		".git/COMMIT_EDITMSG": "Alpha\n",
		"bin.dat":             "Alpha\x00binary\n",
	})
	m = openFile(t, m, dir, "a.go")

	// Open project search via Ctrl+K /
	m = press(t, m, "ctrl+k", "/")
	if m.search == nil {
		t.Fatalf("expected project search open")
	}
	m = typeSearch(t, m, "alpha")
	if len(m.search.matches) != 2 || m.search.fileCount != 2 {
		t.Fatalf("matches=%d files=%d, want 2 in 2 files", len(m.search.matches), m.search.fileCount)
	}
	v := viewText(m)
	if !strings.Contains(v, "Search in Project (2 in 2 files)") || !strings.Contains(v, "sub/b.go:3") {
		t.Fatalf("view missing expected search output:\n%s", v)
	}

	// Move down to sub/b.go:3 and press Enter -> opens b.go at {Line: 2, Col: 14}.
	m = press(t, m, "down", "enter")
	if m.search != nil {
		t.Fatalf("search should close on enter")
	}
	if filepath.Base(m.buf.Path) != "b.go" || m.cur != (buffer.Pos{Line: 2, Col: 14}) {
		t.Fatalf("after enter: file=%s cur=%v, want b.go {2 14}", m.buf.Path, m.cur)
	}

	// Alt+Left returns to a.go via jump history.
	m = press(t, m, "alt+left")
	if filepath.Base(m.buf.Path) != "a.go" {
		t.Fatalf("after alt+left: file=%s, want a.go", m.buf.Path)
	}
}

func TestProjectSearchSearchesUnsavedOpenBuffer(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.txt": "original\n",
	})
	m = openFile(t, m, dir, "a.txt")
	// Type unsaved text into buffer.
	m = typeStr(m, "unwrittenToken ")
	if !m.buf.Dirty {
		t.Fatalf("expected dirty buffer")
	}
	m = press(t, m, "ctrl+k", "/")
	m = typeSearch(t, m, "unwrittenToken")
	if len(m.search.matches) != 1 || m.search.matches[0].rel != "a.txt" {
		t.Fatalf("unsaved buffer not searched: matches=%+v", m.search.matches)
	}
}

func TestProjectSearchCaseSensitiveAndRemembersQuery(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{
		"a.txt": "Needle\nneedle\n",
	})
	m = press(t, m, "ctrl+k", "/")
	m = typeSearch(t, m, "Needle")
	if len(m.search.matches) != 2 {
		t.Fatalf("case-insensitive matches = %d, want 2", len(m.search.matches))
	}
	m = press(t, m, "alt+c")
	if !m.search.caseSensitive || len(m.search.matches) != 1 {
		t.Fatalf("case-sensitive=%v matches=%d, want true / 1", m.search.caseSensitive, len(m.search.matches))
	}
	// Close and re-open: remembers query & case sensitivity.
	m = press(t, m, "esc")
	m = press(t, m, "ctrl+k", "/")
	if string(m.search.query) != "Needle" || !m.search.caseSensitive || len(m.search.matches) != 1 {
		t.Fatalf("re-opened search: query=%q case=%v matches=%d", string(m.search.query), m.search.caseSensitive, len(m.search.matches))
	}
}

func TestProjectSearchNarrowAndShortTerminalNoOverflow(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{
		"src/components/LongComponentName.tsx": "const x = 1\nconst targetValue = 42\nreturn targetValue\n",
	})
	m = press(t, m, "ctrl+k", "/")
	m = typeSearch(t, m, "targetValue")
	for _, sz := range [][2]int{{12, 10}, {20, 10}, {40, 14}, {80, 24}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		m = next.(Model)
		out := m.render()
		wantW := m.treeWidth() + 1 + m.editorWidth()
		for _, line := range strings.Split(out, "\n") {
			if ansi.StringWidth(line) > wantW {
				t.Fatalf("size=%v: line overflowed (%d > %d cells): %q", sz, ansi.StringWidth(line), wantW, line)
			}
		}
	}
}
