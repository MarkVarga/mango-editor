package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

func TestParseSnippetStopsAndOrder(t *testing.T) {
	p := parseSnippet("f(${2:second}, ${1:first})$0")
	if p.text != "f(second, first)" {
		t.Fatalf("text = %q", p.text)
	}
	if len(p.stops) != 3 {
		t.Fatalf("stops = %+v, want 3", p.stops)
	}
	// Ordered: 1, 2, 0.
	if p.stops[0].index != 1 || p.text[p.stops[0].start:p.stops[0].end] != "first" {
		t.Fatalf("stop[0] = %+v", p.stops[0])
	}
	if p.stops[1].index != 2 || p.text[p.stops[1].start:p.stops[1].end] != "second" {
		t.Fatalf("stop[1] = %+v", p.stops[1])
	}
	if p.stops[2].index != 0 || p.stops[2].start != len(p.text) {
		t.Fatalf("stop[2] = %+v", p.stops[2])
	}
}

func TestIndentSnippetMultiline(t *testing.T) {
	p := parseSnippet("if ${1:cond} {\n\t$0\n}")
	p = indentSnippet(p, "\t\t")
	want := "if cond {\n\t\t\t\n\t\t}"
	if p.text != want {
		t.Fatalf("text = %q, want %q", p.text, want)
	}
	if p.stops[0].index != 1 || string([]rune(p.text)[p.stops[0].start:p.stops[0].end]) != "cond" {
		t.Fatalf("stop[0] = %+v", p.stops[0])
	}
	// $0 should be after "\t\t\t" on line 1.
	pos0 := advancePos(buffer.Pos{Line: 0, Col: 2}, []rune(p.text), p.stops[1].start)
	if pos0 != (buffer.Pos{Line: 1, Col: 3}) {
		t.Fatalf("pos0 = %v, want {1 3}", pos0)
	}
}

func TestSnippetAcceptAndTabNavigation(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "f\n"})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 0, Col: 1}
	// Simulate an open completion session with a snippet item.
	m.comp = &completion{
		tab:     m.tab,
		line:    0,
		anchor:  buffer.Pos{Line: 0, Col: 0},
		applied: true,
		reqCol:  1,
		list: lsp.CompletionList{
			Items: []lsp.CompletionItem{{
				Label:      "foo",
				InsertText: "foo(${1:name}, ${2:val})$0",
				Snippet:    true,
			}},
		},
		shown: []int{0},
	}
	m.acceptCompletion()
	if m.buf.Text() != "foo(name, val)\n" {
		t.Fatalf("buf = %q", m.buf.Text())
	}
	if m.snip == nil || !m.selecting {
		t.Fatalf("expected active snippet session with placeholder selected; snip=%+v sel=%v", m.snip, m.selecting)
	}

	// Typing "hello" replaces "name".
	for _, r := range "hello" {
		next, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = next.(Model)
	}
	if m.buf.Text() != "foo(hello, val)\n" {
		t.Fatalf("after typing stop 1: buf = %q", m.buf.Text())
	}

	// Tab jumps to stop 2 ("val") and selects it.
	next, _ := m.Update(key("tab"))
	m = next.(Model)
	if !m.selecting {
		t.Fatalf("expected stop 2 placeholder selected")
	}
	for _, r := range "42" {
		next, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = next.(Model)
	}
	if m.buf.Text() != "foo(hello, 42)\n" {
		t.Fatalf("after typing stop 2: buf = %q", m.buf.Text())
	}

	// Shift+Tab jumps back to stop 1 ("hello").
	next, _ = m.Update(key("shift+tab"))
	m = next.(Model)
	if m.snip == nil || m.snip.cur != 0 || !m.selecting {
		t.Fatalf("after shift+tab: snip=%+v sel=%v", m.snip, m.selecting)
	}

	// Tab -> stop 2, Tab -> $0 (ends session, cursor at end of call).
	next, _ = m.Update(key("tab"))
	m = next.(Model)
	next, _ = m.Update(key("tab"))
	m = next.(Model)
	if m.snip != nil {
		t.Fatalf("expected snippet session to end at $0")
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 14}) {
		t.Fatalf("cur at $0 = %v, want {0 14}", m.cur)
	}
}

func TestSnippetOnlyDollarZeroPositionsCursor(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "f\n"})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 0, Col: 1}
	m.comp = &completion{
		tab:     m.tab,
		line:    0,
		anchor:  buffer.Pos{Line: 0, Col: 0},
		applied: true,
		reqCol:  1,
		list: lsp.CompletionList{
			Items: []lsp.CompletionItem{{
				Label:      "foo",
				InsertText: "foo($0)",
				Snippet:    true,
			}},
		},
		shown: []int{0},
	}
	m.acceptCompletion()
	if m.buf.Text() != "foo()\n" || m.snip != nil || m.cur != (buffer.Pos{Line: 0, Col: 4}) {
		t.Fatalf("buf=%q snip=%v cur=%v", m.buf.Text(), m.snip, m.cur)
	}
}

func TestSnippetEscExitsSession(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "f\n"})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 0, Col: 1}
	m.comp = &completion{
		tab:     m.tab,
		line:    0,
		anchor:  buffer.Pos{Line: 0, Col: 0},
		applied: true,
		reqCol:  1,
		list: lsp.CompletionList{
			Items: []lsp.CompletionItem{{
				Label:      "foo",
				InsertText: "foo(${1:x}, ${2:y})",
				Snippet:    true,
			}},
		},
		shown: []int{0},
	}
	m.acceptCompletion()
	if m.snip == nil {
		t.Fatalf("expected active snippet session")
	}
	next, _ := m.Update(key("esc"))
	m = next.(Model)
	if m.snip != nil || m.selecting {
		t.Fatalf("expected Esc to exit snippet session; snip=%v sel=%v", m.snip, m.selecting)
	}
}
