package highlight

import (
	"strings"

	"charm.land/lipgloss/v2"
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

func lineKind(t *testing.T, lines [][]Span, line, col int) TokenKind {
	t.Helper()
	return KindAt(lines[line], col)
}

func TestSpanKinds(t *testing.T) {
	lines := Highlight("a.go", "// c\nx := \"s\" + `r` + 'q'\n//go:build x")
	if len(lines) != 3 {
		t.Fatalf("lines = %d", len(lines))
	}
	cases := []struct {
		name      string
		line, col int
		want      TokenKind
	}{
		{"line comment", 0, 0, TokenComment},
		{"identifier", 1, 0, TokenOther},
		{"interpreted string", 1, 5, TokenString},
		{"raw string", 1, 11, TokenString},
		{"rune literal", 1, 17, TokenString},
		{"operator", 1, 9, TokenOther},
		{"preprocessor comment", 2, 0, TokenComment},
	}
	for _, c := range cases {
		if got := lineKind(t, lines, c.line, c.col); got != c.want {
			t.Errorf("%s: kind at %d:%d = %d, want %d", c.name, c.line, c.col, got, c.want)
		}
	}
}

func TestSpanKindsPython(t *testing.T) {
	lines := Highlight("a.py", "\"\"\"doc\"\"\"\n# c\n")
	if got := lineKind(t, lines, 0, 4); got != TokenString {
		t.Errorf("docstring kind = %d, want string", got)
	}
	if got := lineKind(t, lines, 1, 0); got != TokenComment {
		t.Errorf("hash comment kind = %d, want comment", got)
	}
}

func TestKindAt(t *testing.T) {
	spans := []Span{
		{Start: 2, End: 5, Kind: TokenString},
		{Start: 5, End: 8, Kind: TokenComment},
	}
	cases := []struct {
		col  int
		want TokenKind
	}{
		{1, TokenOther}, {2, TokenString}, {4, TokenString},
		{5, TokenComment}, {7, TokenComment}, {8, TokenOther}, {100, TokenOther},
	}
	for _, c := range cases {
		if got := KindAt(spans, c.col); got != c.want {
			t.Errorf("KindAt(%d) = %d, want %d", c.col, got, c.want)
		}
	}
	if KindAt(nil, 0) != TokenOther {
		t.Error("nil spans must be other")
	}
}

// Completion asks for the kind of the rune before the anchor: at the end of a
// comment line and inside an unterminated string that rune is still inside the
// token, while the cell after the last rune (KindAt is half-open) is not.
func TestKindBeforeCursorAtTokenEnd(t *testing.T) {
	lines := Highlight("a.go", "// note \nvar s = \"abc ")
	if got := lineKind(t, lines, 0, len("// note ")-1); got != TokenComment {
		t.Errorf("last rune of a comment line = %d, want comment", got)
	}
	if got := lineKind(t, lines, 0, len("// note ")); got != TokenOther {
		t.Errorf("cell after the comment = %d, want other (half-open)", got)
	}
	if got := lineKind(t, lines, 1, len("var s = \"abc ")-1); got != TokenString {
		t.Errorf("last rune of an unterminated string = %d, want string", got)
	}
	next := Highlight("a.go", "x := \"abc\n\tfoo()")
	if got := lineKind(t, next, 1, 0); got != TokenOther {
		t.Errorf("indent of the line after an unterminated string = %d, want other", got)
	}
}

func TestLineSpansLexesOneLine(t *testing.T) {
	cases := []struct {
		name, text string
		col        int
		want       TokenKind
	}{
		{"comment", "// P", 3, TokenComment},
		{"open string", "\"P", 1, TokenString},
		{"code", "x = ", 3, TokenOther},
		{"empty", "", 0, TokenOther},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := KindAt(LineSpans("a.go", c.text), c.col); got != c.want {
				t.Fatalf("kind at %d of %q = %v, want %v", c.col, c.text, got, c.want)
			}
		})
	}
}

func TestCompiledStyleCacheInvalidatesOnThemeChange(t *testing.T) {
	defer SetStyle("mango-midnight-dusk")
	SetStyle("mango-midnight-dusk")
	dark := Highlight("a.go", "package main")[0][0].Style.GetForeground()
	SetStyle("mango-sunlit-parchment")
	light := Highlight("a.go", "package main")[0][0].Style.GetForeground()
	if dark == light {
		t.Fatalf("expected keyword color to change when switching themes: both %v", dark)
	}
}
