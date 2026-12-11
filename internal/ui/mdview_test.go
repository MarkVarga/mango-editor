package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestMarkdownPreviewToggleRenderScrollAndExit(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("# Mango Editor\n\n")
	sb.WriteString("- [x] Done task\n- [ ] Todo task\n\n")
	sb.WriteString("```go\nfunc main() {}\n```\n\n")
	for i := 1; i <= 40; i++ {
		sb.WriteString(fmt.Sprintf("Paragraph line %d with **bold** text.\n\n", i))
	}

	m, dir := newTestModel(t, map[string]string{"README.md": sb.String()})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	m = openFile(t, m, dir, "README.md")

	// Toggle Markdown Preview via Ctrl+K v m.
	m = press(t, m, "ctrl+k", "v", "m")
	if !m.tab.mdPreview {
		t.Fatal("expected mdPreview active after Ctrl+K M")
	}
	v := viewText(m)
	if !strings.Contains(v, "MD PREVIEW") || !strings.Contains(v, "Mango Editor") || !strings.Contains(v, "☑ Done task") || !strings.Contains(v, "☐ Todo task") {
		t.Fatalf("markdown preview missing expected rendered content:\n%s", v)
	}

	// Scroll down with j / pgdown and jump to bottom/top with G / g.
	m = press(t, m, "j", "j")
	if m.tab.mdTop != 2 {
		t.Fatalf("mdTop after j x2 = %d, want 2", m.tab.mdTop)
	}
	m = press(t, m, "G")
	if m.tab.mdTop == 0 {
		t.Fatal("expected G to scroll to bottom")
	}
	m = press(t, m, "g")
	if m.tab.mdTop != 0 {
		t.Fatalf("mdTop after g = %d, want 0", m.tab.mdTop)
	}

	// Pressing 'e' exits Markdown Preview back to editor mode without modifying buffer.
	m = press(t, m, "e")
	if m.tab.mdPreview {
		t.Fatal("expected 'e' to exit markdown preview")
	}
	if m.buf.Dirty {
		t.Fatal("preview navigation should not dirty buffer")
	}
}
