package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func TestAutoClosingPairsAndSkipOver(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": ""})
	m = openFile(t, m, dir, "a.go")
	m.focus = focusEditor

	// Typing '(' inserts '()' with cursor between them.
	next, _ := m.Update(tea.KeyPressMsg{Code: '(', Text: "("})
	m = next.(Model)
	if got := m.buf.Text(); got != "()" || m.cur.Col != 1 {
		t.Fatalf("after '(': text=%q col=%d, want () col 1", got, m.cur.Col)
	}

	// Typing ')' skips over the existing ')' instead of inserting a duplicate.
	next, _ = m.Update(tea.KeyPressMsg{Code: ')', Text: ")"})
	m = next.(Model)
	if got := m.buf.Text(); got != "()" || m.cur.Col != 2 {
		t.Fatalf("after ')': text=%q col=%d, want () col 2", got, m.cur.Col)
	}

	// Typing '{' then Backspace deletes both '{' and '}'.
	next, _ = m.Update(tea.KeyPressMsg{Code: '{', Text: "{"})
	m = next.(Model)
	if got := m.buf.Text(); got != "(){}" {
		t.Fatalf("after '{': text=%q, want (){}", got)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = next.(Model)
	if got := m.buf.Text(); got != "()" {
		t.Fatalf("after pair backspace: text=%q, want ()", got)
	}

	// Apostrophe after word rune ("don't") must NOT auto-close.
	for _, r := range "don't" {
		next, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = next.(Model)
	}
	if got := m.buf.Text(); got != "()don't" {
		t.Fatalf("after don't: text=%q, want ()don't", got)
	}
}

func TestMatchingBracketScan(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"b.go": "func f() {\n\tif (a[0] == 1) {\n\t}\n}\n"})
	m = openFile(t, m, dir, "b.go")
	b := m.buf

	// Cursor on outer '{' at (0, 9) matches '}' at (3, 0).
	a, bp, ok := matchingBracket(b, buffer.Pos{Line: 0, Col: 9})
	if !ok || a != (buffer.Pos{Line: 0, Col: 9}) || bp != (buffer.Pos{Line: 3, Col: 0}) {
		t.Fatalf("outer brace match = (%v, %v, %v), want (0,9)-(3,0)", a, bp, ok)
	}

	// Cursor right after ']' at (1, 9) matches '[' at (1, 6).
	a, bp, ok = matchingBracket(b, buffer.Pos{Line: 1, Col: 9})
	if !ok || a != (buffer.Pos{Line: 1, Col: 8}) || bp != (buffer.Pos{Line: 1, Col: 6}) {
		t.Fatalf("inner bracket match = (%v, %v, %v), want (1,8)-(1,6)", a, bp, ok)
	}
}
