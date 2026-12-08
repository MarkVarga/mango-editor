package ui

import (
	"testing"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

// bufFrom builds a buffer holding text, typed in one undo step.
func bufFrom(text string) *buffer.Buffer {
	b := buffer.New("x.go")
	b.Atomic(func() { insertRunes(b, buffer.Pos{}, []rune(text)) })
	b.BreakUndoGroup()
	return b
}

func pos(l, c int) buffer.Pos { return buffer.Pos{Line: l, Col: c} }

func rng(l1, c1, l2, c2 int) lsp.Range {
	return lsp.Range{
		Start: lsp.Position{Line: l1, Character: c1},
		End:   lsp.Position{Line: l2, Character: c2},
	}
}

func TestPlainSnippet(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Println", "Println"},
		{"f(${1:name})", "f(name)"},
		{"${1:a ${2:b}} end", "a b end"},
		{"${1|x,y|} z", "x z"},
		{"a$1b$0c${0}d", "abcd"},
		{`cost \$5`, "cost $5"},
		{`a\}b`, "a}b"},
		{`a\\b`, `a\b`},
		{"${1:\\}}", "}"},
		{"a${b", "a${b"},
		{"${12:x}", "x"},
	}
	for _, c := range cases {
		if got := plainSnippet(c.in); got != c.want {
			t.Errorf("plainSnippet(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestApplyCompletionInsertText(t *testing.T) {
	b := bufFrom("fmt.Pr")
	got := applyCompletion(b, lsp.CompletionItem{Label: "Println", InsertText: "Println"}, pos(0, 4), pos(0, 6), 6)
	if b.Text() != "fmt.Println" || got != pos(0, 11) {
		t.Fatalf("text %q cursor %v", b.Text(), got)
	}
}

func TestApplyCompletionLabelFallback(t *testing.T) {
	b := bufFrom("Pr")
	applyCompletion(b, lsp.CompletionItem{Label: "Print"}, pos(0, 0), pos(0, 2), 2)
	if b.Text() != "Print" {
		t.Fatalf("text %q", b.Text())
	}
}

func TestApplyCompletionTextEditExtended(t *testing.T) {
	b := bufFrom("fmt.Prin")
	it := lsp.CompletionItem{Label: "Println", Edit: &lsp.TextEdit{Range: rng(0, 4, 0, 6), NewText: "Println"}}
	got := applyCompletion(b, it, pos(0, 4), pos(0, 8), 6)
	if b.Text() != "fmt.Println" || got != pos(0, 11) {
		t.Fatalf("text %q cursor %v", b.Text(), got)
	}
}

func TestApplyCompletionKeepsSuffix(t *testing.T) {
	b := bufFrom("Prxx")
	got := applyCompletion(b, lsp.CompletionItem{Label: "Println"}, pos(0, 0), pos(0, 2), 2)
	if b.Text() != "Printlnxx" || got != pos(0, 7) {
		t.Fatalf("text %q cursor %v", b.Text(), got)
	}
}

func TestApplyCompletionImportAbove(t *testing.T) {
	b := bufFrom("package main\n\nfunc main() {\n\tfmt.Pr\n}\n")
	it := lsp.CompletionItem{
		Label:           "Println",
		AdditionalEdits: []lsp.TextEdit{{Range: rng(1, 0, 1, 0), NewText: "import \"fmt\"\n"}},
	}
	got := applyCompletion(b, it, pos(3, 5), pos(3, 7), 7)
	want := "package main\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println\n}\n"
	if b.Text() != want || got != pos(4, 12) {
		t.Fatalf("text %q cursor %v", b.Text(), got)
	}
}

func TestApplyCompletionSameLineEditShiftsColumn(t *testing.T) {
	b := bufFrom("ab Pr")
	it := lsp.CompletionItem{
		Label:           "Print",
		AdditionalEdits: []lsp.TextEdit{{Range: rng(0, 0, 0, 0), NewText: "x\ny"}},
	}
	got := applyCompletion(b, it, pos(0, 3), pos(0, 5), 5)
	if b.Text() != "x\nyab Print" || got != pos(1, 9) {
		t.Fatalf("text %q cursor %v", b.Text(), got)
	}
}

func TestApplyCompletionOverlappingExtraDropped(t *testing.T) {
	b := bufFrom("fmt.Pr")
	it := lsp.CompletionItem{
		Label:           "Println",
		AdditionalEdits: []lsp.TextEdit{{Range: rng(0, 3, 0, 6), NewText: "ZZZ"}},
	}
	applyCompletion(b, it, pos(0, 4), pos(0, 6), 6)
	if b.Text() != "fmt.Println" {
		t.Fatalf("text %q", b.Text())
	}
}

func TestApplyCompletionUTF16(t *testing.T) {
	b := bufFrom("😀 x.Pr")
	// The emoji is 2 UTF-16 units: "x." ends at unit 5, anchor rune col 4.
	it := lsp.CompletionItem{Label: "Println", Edit: &lsp.TextEdit{Range: rng(0, 5, 0, 7), NewText: "Println"}}
	got := applyCompletion(b, it, pos(0, 4), pos(0, 6), 6)
	if b.Text() != "😀 x.Println" || got != pos(0, 11) {
		t.Fatalf("text %q cursor %v", b.Text(), got)
	}
}

func TestApplyCompletionOutOfRangeClamped(t *testing.T) {
	b := bufFrom("ab\ncd")
	it := lsp.CompletionItem{
		Label:           "X",
		AdditionalEdits: []lsp.TextEdit{{Range: rng(9, 0, 9, 5), NewText: "!"}},
	}
	got := applyCompletion(b, it, pos(0, 2), pos(0, 2), 2)
	if b.Text() != "abX\ncd!" || got != pos(0, 3) {
		t.Fatalf("text %q cursor %v", b.Text(), got)
	}
	applyEdits(b, []lsp.TextEdit{{Range: rng(0, 99, 0, 100), NewText: "?"}})
	if b.Text() != "abX?\ncd!" {
		t.Fatalf("text %q", b.Text())
	}
}

func TestApplyCompletionCRLFIsOneNewline(t *testing.T) {
	b := bufFrom("a")
	applyCompletion(b, lsp.CompletionItem{Label: "x", InsertText: "x\r\ny"}, pos(0, 1), pos(0, 1), 1)
	if b.Text() != "ax\ny" || b.LineCount() != 2 {
		t.Fatalf("text %q lines %d", b.Text(), b.LineCount())
	}
}

func TestApplyCompletionSnippetStripped(t *testing.T) {
	b := bufFrom("Pr")
	it := lsp.CompletionItem{Label: "Println", InsertText: "Println(${1:a})$0", Snippet: true}
	got := applyCompletion(b, it, pos(0, 0), pos(0, 2), 2)
	if b.Text() != "Println(a)" || got != pos(0, 10) {
		t.Fatalf("text %q cursor %v", b.Text(), got)
	}
}

func TestApplyCompletionOneUndoStep(t *testing.T) {
	b := bufFrom("a\nPr")
	it := lsp.CompletionItem{
		Label:           "Print",
		AdditionalEdits: []lsp.TextEdit{{Range: rng(0, 0, 0, 0), NewText: "import\n"}},
	}
	applyCompletion(b, it, pos(1, 0), pos(1, 2), 2)
	if b.Text() != "import\na\nPrint" {
		t.Fatalf("text %q", b.Text())
	}
	if _, ok := b.Undo(); !ok || b.Text() != "a\nPr" {
		t.Fatalf("after one undo: %q", b.Text())
	}
}

func TestApplyEditsBottomUpOneUndo(t *testing.T) {
	b := bufFrom("one\ntwo\nthree")
	applyEdits(b, []lsp.TextEdit{
		{Range: rng(0, 0, 0, 3), NewText: "1\n1"},
		{Range: rng(2, 0, 2, 5), NewText: "3"},
		{Range: rng(1, 0, 1, 0), NewText: ">"},
	})
	if b.Text() != "1\n1\n>two\n3" {
		t.Fatalf("text %q", b.Text())
	}
	b.Undo()
	if b.Text() != "one\ntwo\nthree" {
		t.Fatalf("after undo %q", b.Text())
	}
}

func TestApplyCompletionInsertAtAnchorKept(t *testing.T) {
	b := bufFrom("Pr")
	it := lsp.CompletionItem{
		Label:           "Print",
		AdditionalEdits: []lsp.TextEdit{{Range: rng(0, 0, 0, 0), NewText: "from x import y\n"}},
	}
	got := applyCompletion(b, it, pos(0, 0), pos(0, 2), 2)
	if b.Text() != "from x import y\nPrint" || got != pos(1, 5) {
		t.Fatalf("text %q cursor %v", b.Text(), got)
	}
}

func TestApplyCompletionExtraCoveringZeroWidthMainDropped(t *testing.T) {
	b := bufFrom("abc")
	it := lsp.CompletionItem{
		Label:           "X",
		AdditionalEdits: []lsp.TextEdit{{Range: rng(0, 0, 0, 2), NewText: "ZZ"}},
	}
	applyCompletion(b, it, pos(0, 0), pos(0, 0), 0)
	if b.Text() != "Xabc" {
		t.Fatalf("text %q", b.Text())
	}
}

func TestApplyCompletionTextEditEndFollowsCursor(t *testing.T) {
	edit := func(c1, c2 int) lsp.CompletionItem {
		return lsp.CompletionItem{Label: "Println", Edit: &lsp.TextEdit{Range: rng(0, c1, 0, c2), NewText: "Println"}}
	}
	cases := []struct {
		name, text string
		it         lsp.CompletionItem
		cur        buffer.Pos
		reqCol     int
		want       string
		wantCur    buffer.Pos
	}{
		// Requested at "(Prin|)", then a backspace: the range still ends at the
		// request column, the ")" after the cursor must stay.
		{"backspace-shrunk word", "x = (Pri)", edit(5, 9), pos(0, 8), 9, "x = (Println)", pos(0, 12)},
		// Typed on after the request: the range grows to the cursor.
		{"forward-typed word", "x = (Print)", edit(5, 8), pos(0, 10), 8, "x = (Println)", pos(0, 12)},
		// A range reaching 2 past the request cursor (mid-word) keeps that overshoot.
		{"range past the request cursor", "x = (Prixy)", edit(5, 9), pos(0, 8), 7, "x = (Println)", pos(0, 12)},
		{"unchanged cursor", "x = (Prin)", edit(5, 9), pos(0, 9), 9, "x = (Println)", pos(0, 12)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := bufFrom(c.text)
			got := applyCompletion(b, c.it, pos(0, 5), c.cur, c.reqCol)
			if b.Text() != c.want || got != c.wantCur {
				t.Fatalf("text %q cursor %v, want %q %v", b.Text(), got, c.want, c.wantCur)
			}
		})
	}
}
