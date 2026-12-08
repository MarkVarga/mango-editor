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
