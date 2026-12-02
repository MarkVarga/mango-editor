package highlight

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"testing"
)

func spanAt(spans []Span, col int) (Span, bool) {
	for _, s := range spans {
		if s.Start <= col && col < s.End {
			return s, true
		}
	}
	return Span{}, false
}

func TestGoKeywordStyled(t *testing.T) {
	lines := Highlight("a.go", "package main")
	s, ok := spanAt(lines[0], 0)
	if !ok || s.End < 7 {
		t.Fatalf("no span covering 'package': %+v", lines[0])
	}
	if _, none := s.Style.GetForeground().(lipgloss.NoColor); none {
		t.Fatal("keyword has no foreground")
	}
}

func TestMultilineCommentSpansLines(t *testing.T) {
	lines := Highlight("a.go", "/* a\nb */")
	if len(lines) != 2 {
		t.Fatalf("lines = %d", len(lines))
	}
	a, ok1 := spanAt(lines[0], 0)
	b, ok2 := spanAt(lines[1], 0)
	if !ok1 || !ok2 {
		t.Fatalf("missing spans: %+v / %+v", lines[0], lines[1])
	}
	if a.Style.GetForeground() != b.Style.GetForeground() || a.Style.GetItalic() != b.Style.GetItalic() {
		t.Fatal("comment continuation styled differently")
	}
}

func TestUnknownExtensionPlain(t *testing.T) {
	lines := Highlight("x.unknownext", "one\ntwo\nthree")
	if len(lines) != 3 {
		t.Fatalf("lines = %d", len(lines))
	}
}

func TestLargeFileSkipped(t *testing.T) {
	if Highlight("a.go", strings.Repeat("a", MaxBytes+1)) != nil {
		t.Fatal("expected nil for large file")
	}
}

func TestSpanColsAreRunes(t *testing.T) {
	for _, s := range Highlight("a.go", "ő := 1")[0] {
		if s.End > 6 {
			t.Fatalf("span end %d exceeds rune length 6", s.End)
		}
	}
}
