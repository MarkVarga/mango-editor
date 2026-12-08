package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func buildLargeGoFile(lines int) string {
	var sb strings.Builder
	sb.Grow(lines * 42)
	sb.WriteString("package perf\n\n")
	for i := 0; i < lines-2; i++ {
		fmt.Fprintf(&sb, "func fn%05d(x int) int { return x + %d }\n", i, i)
	}
	return sb.String()
}

func TestLargeFileViewportScopedHighlightingAndScrollSlide(t *testing.T) {
	const totalLines = 15000
	src := buildLargeGoFile(totalLines)
	m := openTestBuffer(t, "big.go", src)
	defer func() { m.Close() }()

	if !m.tab.spansWindowed {
		t.Fatalf("expected spansWindowed=true for %d-line file", totalLines)
	}
	if len(m.tab.spans) >= totalLines {
		t.Fatalf("expected windowed spans (< %d), got %d", totalLines, len(m.tab.spans))
	}
	if spans := m.tab.lineSpans(5); len(spans) == 0 {
		t.Fatal("expected syntax spans for visible line 5")
	}

	// Scroll deep into the file (line 12,000) and render -> window must slide automatically.
	m.top = 12000
	m.cur.Line = 12000
	start := time.Now()
	_ = m.renderEditor(30)
	elapsed := time.Since(start)

	if m.tab.spansStart == 0 {
		t.Fatalf("expected spansStart to slide near 12000, still 0")
	}
	if spans := m.tab.lineSpans(12005); len(spans) == 0 {
		t.Fatal("expected syntax spans for line 12005 after scrolling")
	}
	if len(m.tab.spans) >= 500 {
		t.Fatalf("expected sliding window < 500 lines, got %d", len(m.tab.spans))
	}
	if elapsed > 3*time.Second {
		t.Fatalf("viewport-scoped render on %d-line file took too long: %v", totalLines, elapsed)
	}
}
