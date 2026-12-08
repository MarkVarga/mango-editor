package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func TestQuickOpenSkipsIgnoredAndFuzzyOpens(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{
		"main.go":                 "package main\n",
		"src/ui/app.go":           "package ui\n",
		"src/ui/util.go":          "package ui\n",
		"node_modules/pkg/app.js": "ignored\n",
		".git/HEAD":               "ref: refs/heads/main\n",
	})
	m = press(t, m, "ctrl+k", "p")
	if m.quick == nil || m.quick.loading {
		t.Fatalf("quick=%+v (expected loaded)", m.quick)
	}
	if len(m.quick.files) != 3 {
		t.Fatalf("scanned %d files, want 3 (node_modules and .git skipped): %+v", len(m.quick.files), m.quick.files)
	}
	m = typeStr(m, "uapp")
	if len(m.quick.shown) == 0 || m.quick.files[m.quick.shown[0].fileIdx].rel != "src/ui/app.go" {
		t.Fatalf("top match = %+v", m.quick.shown)
	}
	if v := viewText(m); !strings.Contains(v, "Quick Open") || !strings.Contains(v, "src/ui/app.go") {
		t.Fatalf("view missing Quick Open:\n%s", v)
	}
	m = press(t, m, "enter")
	if m.quick != nil || m.buf == nil || filepath.Base(m.buf.Path) != "app.go" || m.focus != focusEditor {
		t.Fatalf("after enter: quick=%v buf=%v focus=%v", m.quick, m.buf, m.focus)
	}
}

func TestQuickOpenFileWithLine(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{
		"main.go": "line1\nline2\nline3\nline4\n",
	})
	m = press(t, m, "ctrl+k", "p")
	m = typeStr(m, "main.go:3")
	m = press(t, m, "enter")
	if m.buf == nil || filepath.Base(m.buf.Path) != "main.go" || m.cur != (buffer.Pos{Line: 2, Col: 0}) {
		t.Fatalf("buf=%v cur=%v, want main.go line 2", m.buf, m.cur)
	}
}

func TestCtrlGGoToLine(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.txt": "other1\nother2\n",
		"b.txt": "l1\nl2\nl3\nl4\nl5\n",
	})
	m = openFile(t, m, dir, "b.txt")
	m = press(t, m, "ctrl+k", "g")
	if m.quick == nil || !m.quick.isGoToLine() || len(m.quick.shown) != 0 {
		t.Fatalf("ctrl+g quick=%+v", m.quick)
	}
	if v := viewText(m); !strings.Contains(v, "Go to Line") || strings.Contains(v, "Quick Open") {
		t.Fatalf("expected Go to Line box, got:\n%s", v)
	}
	m = typeStr(m, "4")
	m = press(t, m, "enter")
	if m.quick != nil || filepath.Base(m.buf.Path) != "b.txt" || m.cur != (buffer.Pos{Line: 3, Col: 0}) {
		t.Fatalf("after ctrl+g 4: quick=%v file=%s cur=%v", m.quick, m.buf.Path, m.cur)
	}
}

func TestQuickOpenEscCancels(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.txt": "hi\n"})
	m = press(t, m, "ctrl+k", "p")
	m = press(t, m, "esc")
	if m.quick != nil || m.buf != nil {
		t.Fatalf("quick=%v buf=%v", m.quick, m.buf)
	}
}

func TestQuickOpenNarrowTerminalNoOverflow(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"src/very/long/path/component.tsx": "x\n"})
	m = press(t, m, "ctrl+k", "p")
	for _, w := range []int{10, 20, 40, 80} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 10})
		m = next.(Model)
		out := m.render()
		wantW := m.treeWidth() + 1 + m.editorWidth()
		for _, line := range strings.Split(out, "\n") {
			if ansi.StringWidth(line) > wantW {
				t.Fatalf("width=%d: line overflowed (%d > %d cells): %q", w, ansi.StringWidth(line), wantW, line)
			}
		}
	}
}
