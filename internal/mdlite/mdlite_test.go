package mdlite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

func md(s string) []lsp.HoverPart { return []lsp.HoverPart{{Kind: "markdown", Value: s}} }

func plain(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ansi.Strip(l)
	}
	return out
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestRenderFenceKeepsCode(t *testing.T) {
	got := plain(Render(md("```go\nfunc main() {\n\tx := 1\n}\n```"), 80, ".go"))
	eq(t, got, []string{"func main() {", "    x := 1", "}"})
}

func TestRenderFenceColored(t *testing.T) {
	got := Render(md("```go\nfunc main() {}\n```"), 80, "")
	if !strings.Contains(strings.Join(got, "\n"), "\x1b") {
		t.Fatalf("go fence not colored: %q", got)
	}
	got = Render(md("```nolang\nfoo bar\n```"), 80, ".go")
	if strings.Contains(strings.Join(got, "\n"), "\x1b") {
		t.Fatalf("unknown fence colored: %q", got)
	}
	got = Render(md("~~~go\nfunc main() {}\n~~~"), 80, "")
	eq(t, plain(got), []string{"func main() {}"})
}

func TestRenderIndentedCodeUsesFileLang(t *testing.T) {
	src := "Example:\n\n    x := 1\n    return x\n\nafter"
	got := Render(md(src), 80, ".go")
	eq(t, plain(got), []string{"Example:", "", "    x := 1", "    return x", "", "after"})
	if !strings.Contains(got[2], "\x1b") {
		t.Fatalf("indented code not colored with file lang: %q", got[2])
	}
	if strings.Contains(got[0], "\x1b") || strings.Contains(got[5], "\x1b") {
		t.Fatalf("prose colored: %q", got)
	}
	got = Render(md(src), 80, "")
	if strings.Contains(strings.Join(got, "\n"), "\x1b") {
		t.Fatalf("colored without file lang: %q", got)
	}
}

func TestRenderIndentedAfterListIsNotCode(t *testing.T) {
	got := Render(md("- item\n\n    more words"), 80, ".go")
	if strings.Contains(strings.Join(got, "\n"), "\x1b") {
		t.Fatalf("list continuation treated as code: %q", got)
	}
}

func TestRenderLinksAndEmphasis(t *testing.T) {
	got := plain(Render(md("[a](u) **b** *c* `d` max_len \\_x"), 80, ""))
	eq(t, got, []string{"a b c d max_len _x"})
	got = plain(Render(md("__b__ and 2 * 3 * 4 and **`x`**"), 80, ""))
	eq(t, got, []string{"b and 2 * 3 * 4 and x"})
}

func TestRenderEntities(t *testing.T) {
	got := plain(Render(md("List&lt;T&gt; and `a &lt; b`"), 80, ""))
	eq(t, got, []string{"List<T> and a &lt; b"})
	got = plain(Render(md("```\n&lt;T&gt;\n```"), 80, ""))
	eq(t, got, []string{"&lt;T&gt;"})
}

func TestRenderHeadingAndRule(t *testing.T) {
	got := Render(md("# Title\n\ntext\n\n---\n\nmore"), 80, "")
	eq(t, plain(got), []string{"Title", "", "text", "", "─────", "", "more"})
	if got[0] == "Title" {
		t.Fatalf("heading not styled: %q", got[0])
	}
	got = plain(Render(md("a\n\n***\n\nb\n\n___\n\nc"), 80, ""))
	eq(t, got, []string{"a", "", "─", "", "b", "", "─", "", "c"})
}

func TestRenderBlockquote(t *testing.T) {
	got := plain(Render(md("> quoted text\n> more"), 80, ""))
	eq(t, got, []string{"  quoted text more"})
	got = plain(Render(md("> quoted text more"), 10, ""))
	eq(t, got, []string{"  quoted", "  text", "  more"})
}

func TestRenderListHangingIndent(t *testing.T) {
	got := plain(Render(md("- alpha beta gamma delta\n- second"), 14, ""))
	eq(t, got, []string{"- alpha beta", "  gamma delta", "- second"})
	got = plain(Render(md("1. one two three"), 10, ""))
	eq(t, got, []string{"1. one two", "   three"})
}

func TestRenderReflowAndBlankLines(t *testing.T) {
	got := plain(Render(md("\n\nfoo\nbar\n\n\n\nbaz qux\n\n"), 80, ""))
	eq(t, got, []string{"foo bar", "", "baz qux"})
	got = plain(Render(md("foo bar"), 5, ""))
	eq(t, got, []string{"foo", "bar"})
}

func TestRenderCodeBrokenAtWidth(t *testing.T) {
	got := plain(Render(md("```\nabcdefghij\n```"), 4, ""))
	eq(t, got, []string{"abcd", "efgh", "ij"})
}

func TestRenderPlaintextUntouched(t *testing.T) {
	got := plain(Render([]lsp.HoverPart{{Kind: "plaintext", Value: "**x** &lt; [a](u) `c`"}}, 80, ""))
	eq(t, got, []string{"**x** &lt; [a](u) `c`"})
}

func TestRenderCodePart(t *testing.T) {
	got := Render([]lsp.HoverPart{{Kind: "code", Lang: "go", Value: "var x int"}}, 80, "")
	eq(t, plain(got), []string{"var x int"})
	if !strings.Contains(got[0], "\x1b") {
		t.Fatalf("code part not colored: %q", got[0])
	}
}

func TestRenderPartsSeparated(t *testing.T) {
	got := plain(Render([]lsp.HoverPart{
		{Kind: "markdown", Value: "one"},
		{Kind: "markdown", Value: "  \n"},
		{Kind: "markdown", Value: "two"},
	}, 80, ""))
	eq(t, got, []string{"one", "───", "two"})
}

func TestRenderWideRunes(t *testing.T) {
	spaced := strings.Repeat("日本語 ", 8)
	run := strings.Repeat("日本語", 8)
	for _, src := range []string{spaced, run} {
		for _, l := range Render(md(src), 10, "") {
			if w := ansi.StringWidth(l); w > 10 {
				t.Fatalf("line %q is %d cells", l, w)
			}
		}
		for _, l := range Render(md("```\n"+run+"\n```"), 10, "") {
			if w := ansi.StringWidth(l); w > 10 {
				t.Fatalf("code line %q is %d cells", l, w)
			}
		}
	}
	got := strings.Join(plain(Render(md(run), 10, "")), "")
	if got != run {
		t.Fatalf("runes lost: %q", got)
	}
}

func TestRenderGoplsLikeDoc(t *testing.T) {
	files, _ := filepath.Glob("testdata/gopls_*.md")
	if len(files) < 2 {
		t.Fatalf("fixtures missing: %v", files)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, width := range []int{80, 30} {
			lines := plain(Render(md(string(b)), width, ".go"))
			if len(lines) == 0 {
				t.Fatalf("%s: no lines", f)
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > width {
					t.Fatalf("%s@%d: line too wide: %q", f, width, l)
				}
				for _, bad := range []string{"&lt;", "&gt;", "](", "```"} {
					if strings.Contains(l, bad) {
						t.Fatalf("%s@%d: %q in %q", f, width, bad, l)
					}
				}
			}
		}
	}
}

func TestLangExt(t *testing.T) {
	for in, want := range map[string]string{"go": ".go", "Go": ".go", "ts": ".ts", "typescript": ".ts", "bash": ".sh", "c++": ".cpp", "nope": "", "": ""} {
		if got := LangExt(in); got != want {
			t.Errorf("LangExt(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRenderPlaceholderLookalikesDoNotPanic(t *testing.T) {
	lo, hi := string(rune(0xE000)), string(rune(0xE001))
	for name, src := range map[string]string{
		"raw private-use": lo + "9" + hi,
		"raw with code":   "`x` " + lo + "0" + hi + lo + "7" + hi,
		"entities":        "&#xE000;7&#xE001;",
		"entities, code":  "`x` &#xE000;5&#xE001;",
	} {
		t.Run(name, func(t *testing.T) {
			got := strings.Join(plain(Render(md(src), 80, "")), "\n")
			if strings.ContainsAny(got, lo+hi) {
				t.Fatalf("placeholder runes leaked: %q", got)
			}
		})
	}
	// a real held span still comes back
	eq(t, plain(Render(md("a `b` c"), 80, "")), []string{"a b c"})
}

func TestRenderControlCharactersNeutralized(t *testing.T) {
	esc, cr, bel := string(rune(27)), string(rune(13)), string(rune(7))
	for _, kind := range []string{"markdown", "plaintext", "code"} {
		for _, in := range []string{"a" + esc + "[2Jb", "a" + cr + "b", "a" + bel + "b"} {
			got := strings.Join(Render([]lsp.HoverPart{{Kind: kind, Value: in}}, 80, ""), "\n")
			if strings.ContainsAny(got, esc+cr+bel) {
				t.Fatalf("%s: control character reached the output: %q", kind, got)
			}
			if !strings.Contains(got, "a") || !strings.Contains(got, "·") {
				t.Fatalf("%s: want a placeholder dot in %q", kind, got)
			}
		}
	}
	got := strings.Join(Render(md("x\r\ny\tz"), 80, ""), "\n")
	if strings.Contains(got, "·") {
		t.Fatalf("CRLF and tab must not become placeholders: %q", got)
	}
}

func TestRenderPythonProseKeepsCharacters(t *testing.T) {
	eq(t, plain(Render(md("call a__init__b and 2*x*y"), 80, "")), []string{"call a__init__b and 2*x*y"})
	eq(t, plain(Render(md("**b** and *c* and __d__ and _e_"), 80, "")), []string{"b and c and d and _e_"})
	eq(t, plain(Render(md("[a](https://x/f(y))"), 80, "")), []string{"a"})
	eq(t, plain(Render(md("see [a](https://x/y) now"), 80, "")), []string{"see a now"})
}

func TestRenderTableBasicAndAlignments(t *testing.T) {
	src := strings.Join([]string{
		"| Name | Role | Score |",
		"| :--- | :---: | ---: |",
		"| Alice | Admin | 100 |",
		"| Bob | Editor | 9 |",
	}, "\n")
	raw := Render(md(src), 80, "")
	got := plain(raw)
	want := []string{
		"┌───────┬────────┬───────┐",
		"│ Name  │  Role  │ Score │",
		"├───────┼────────┼───────┤",
		"│ Alice │ Admin  │   100 │",
		"│ Bob   │ Editor │     9 │",
		"└───────┴────────┴───────┘",
	}
	eq(t, got, want)
	// Header row should be styled (bold).
	if !strings.Contains(raw[1], "\x1b") {
		t.Fatalf("expected styled header row, got %q", raw[1])
	}
}

func TestRenderTableWrappingAndWaterFill(t *testing.T) {
	src := strings.Join([]string{
		"| Metric | Measurement |",
		"| :--- | :--- |",
		"| **Binary size** | **14 MB** stripped (`-ldflags=\"-s -w\"`), zero deps |",
		"| **Startup** | ~10-25 ms desktop |",
	}, "\n")
	got := plain(Render(md(src), 44, ""))
	for _, l := range got {
		if w := ansi.StringWidth(l); w > 44 {
			t.Fatalf("table line exceeds width 44 (%d): %q", w, l)
		}
	}
	joined := strings.Join(got, "\n")
	// Short column "Binary size" should stay unwrapped on a single line.
	if !strings.Contains(joined, "│ Binary size │") {
		t.Fatalf("expected narrow column to keep natural width without wrapping:\n%s", joined)
	}
	// Multi-line body rows should be separated by a horizontal divider.
	if strings.Count(joined, "├") < 2 {
		t.Fatalf("expected row separator between wrapped body rows:\n%s", joined)
	}
}

func TestRenderTableEscapesCodeSpansBRAndEdgeCases(t *testing.T) {
	// Outer pipes omitted, escaped pipe, pipe inside code span, <br> break, short & extra cells.
	src := strings.Join([]string{
		"Col A | Col B",
		"---|---",
		"a \\| b | `x | y`",
		"line1<br>line2 | only1 | ignored_extra",
		"short_row",
	}, "\n")
	got := plain(Render(md(src), 80, ""))
	joined := strings.Join(got, "\n")
	if !strings.Contains(joined, "a | b") || !strings.Contains(joined, "x | y") {
		t.Fatalf("expected escaped pipe and code-span pipe preserved:\n%s", joined)
	}
	if !strings.Contains(joined, "line1") || !strings.Contains(joined, "line2") {
		t.Fatalf("expected <br> split across cell lines:\n%s", joined)
	}
	if strings.Contains(joined, "ignored_extra") {
		t.Fatalf("extra cell beyond header column count should be dropped:\n%s", joined)
	}
	// Non-table line "short_row" has no pipe, so it ends the table and becomes a paragraph below.
	if !strings.HasSuffix(joined, "\nshort_row") {
		t.Fatalf("expected non-pipe line to end table cleanly:\n%s", joined)
	}

	// Header-only table (no body rows) should not render an empty separator divider.
	hdrOnly := plain(Render(md("| Solo |\n| --- |"), 40, ""))
	eq(t, hdrOnly, []string{
		"┌──────┐",
		"│ Solo │",
		"└──────┘",
	})
}

func TestRenderTableNarrowAndWideRunesWidthInvariant(t *testing.T) {
	src := "| 名前 | 説明 | 値 |\n|---|---|---|\n| 日本語 | とても長いテキスト | 123 |"
	for _, width := range []int{60, 24, 16, 10, 6} {
		lines := Render(md(src), width, "")
		if len(lines) == 0 {
			t.Fatalf("width %d: empty output", width)
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > width {
				t.Fatalf("width %d: line exceeds maxWidth (%d): %q", width, w, ansi.Strip(l))
			}
		}
	}
}

func TestRenderMathInlineAndBlock(t *testing.T) {
	// Exact review-log blockquote with inline LaTeX math and bullet items.
	reviewSrc := strings.Join([]string{
		"- **Sharpened Round 2 Answer:**",
		`  > Let $N$ be text length and $\text{step} = \text{max\_chars} - \text{overlap}$. There are roughly $N / \text{step}$ chunks, and because Python strings are immutable, each slice copies up to ` + "`max_chars`" + ` characters. So both time and space complexity are $O\!\left(\frac{N \cdot \text{max\_chars}}{\text{max\_chars} - \text{overlap}}\right)$.`,
		"  > - In normal RAG usage (10–20% overlap), that factor is a small constant → **$O(N)$** time and space.",
		`  > - In the worst case (` + "`overlap = max_chars - 1`" + `, so ` + "`step = 1`" + `), it degrades to **$O(N \cdot \text{max\_chars})$** and bloats the vector index.`,
	}, "\n")
	got := strings.Join(plain(RenderDocument(reviewSrc, 200)), "\n")
	for _, want := range []string{
		"Let N be text length and step = max_chars - overlap.",
		"roughly N / step chunks",
		"O((N · max_chars) / (max_chars - overlap)).",
		"  - In normal RAG usage (10–20% overlap), that factor is a small constant → O(N) time and space.",
		"  - In the worst case (overlap = max_chars - 1, so step = 1), it degrades to O(N · max_chars)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("rendered review math missing %q:\n%s", want, got)
		}
	}
	for _, bad := range []string{`\text`, `\frac`, `\cdot`, `\left`, `\right`, `$N$`, `$O(N)$`} {
		if strings.Contains(got, bad) {
			t.Fatalf("raw LaTeX %q leaked into rendered output:\n%s", bad, got)
		}
	}

	// Greek letters, superscripts, subscripts, roots, blackboard bold, sums, \(...\), and display blocks.
	cases := []struct {
		in, want string
	}{
		{`$E = mc^2$`, "E = mc²"},
		{`$x_i + y_{n+1} \le \infty$`, "xᵢ + yₙ₊₁ ≤ ∞"},
		{`$\alpha + \beta \to \gamma$`, "α + β → γ"},
		{`$\sqrt{a^2 + b^2} \in \mathbb{R}$`, "√(a² + b²) ∈ ℝ"},
		{`$\sum_{i=1}^{n} i = \frac{n(n+1)}{2}$`, "∑ᵢ₌₁ⁿ i = (n(n + 1)) / 2"},
		{`\(\frac{1}{2} \neq \frac{2}{3}\)`, "1/2 ≠ 2/3"},
		{`\[a^2 + b^2 = c^2\]`, "  a² + b² = c²"},
	}
	for _, tc := range cases {
		res := strings.Join(plain(Render(md(tc.in), 80, "")), "\n")
		if res != tc.want {
			t.Errorf("Render(%q) = %q, want %q", tc.in, res, tc.want)
		}
	}

	// Multi-line $$...$$ display math block with \\ line break.
	blockSrc := "Formula:\n\n$$\n\\begin{aligned}\n\\Delta x &= x_2 - x_1 \\\\\ny &= \\frac{1}{1 + e^{-x}}\n\\end{aligned}\n$$\n\nDone."
	rawBlock := RenderDocument(blockSrc, 80)
	plainBlock := plain(rawBlock)
	eq(t, plainBlock, []string{
		"Formula:",
		"",
		"  Δ x = x₂ - x₁",
		"  y = 1 / (1 + e^(-x))",
		"",
		"Done.",
	})
	if !strings.Contains(rawBlock[2], "\x1b") {
		t.Fatalf("expected display math block to be styled, got %q", rawBlock[2])
	}
}

func TestRenderMathPreservesCurrencyShellAndCodeSpans(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{`Costs $5 and $10 today.`, "Costs $5 and $10 today."},
		{`Range is $5-$10 per seat.`, "Range is $5-$10 per seat."},
		{`Export $PATH:$HOME in shell.`, "Export $PATH:$HOME in shell."},
		{"Literal `$N$` stays raw.", "Literal $N$ stays raw."},
		{`Escaped \$N\$ stays raw.`, "Escaped $N$ stays raw."},
		{`Unclosed $$ stays text`, "Unclosed $$ stays text"},
	}
	for _, tc := range cases {
		res := strings.Join(plain(Render(md(tc.in), 80, "")), "\n")
		if res != tc.want {
			t.Errorf("Render(%q) = %q, want %q", tc.in, res, tc.want)
		}
	}

	// Math inside GFM table cells and narrow-width invariant.
	tbl := "| Metric | Complexity |\n| --- | --- |\n| Chunking | $O(N \\cdot K)$ |\n"
	lines := RenderDocument(tbl, 40)
	joined := strings.Join(plain(lines), "\n")
	if !strings.Contains(joined, "O(N · K)") {
		t.Fatalf("expected math rendered inside table cell:\n%s", joined)
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 40 {
			t.Fatalf("line exceeds width 40 (%d): %q", w, ansi.Strip(l))
		}
	}
}
