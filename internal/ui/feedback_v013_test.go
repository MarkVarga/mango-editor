package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func TestFindAndProjectSearchLabelsAndGlobSuggestions(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"alpha.go":       "package a\nvar target = 1\n",
		"beta_helper.go": "package a\nvar target = 2\n",
		"notes.txt":      "target line\n",
	})
	m = openFile(t, m, dir, "alpha.go")

	// In-file Find & Replace: explicit Replace label + self-explanatory toggle strip.
	m = press(t, m, "ctrl+k", "h")
	m = press(t, m, "alt+c", "alt+w", "alt+r")
	v := viewText(m)
	if !strings.Contains(v, "Replace ") {
		t.Fatalf("expected 'Replace ' label in find bar:\n%s", v)
	}
	if !strings.Contains(v, "[✓] Alt+C Case") || !strings.Contains(v, "[✓] Alt+W Word") || !strings.Contains(v, "[✓] Alt+R Regex") {
		t.Fatalf("expected checked Alt+C/W/R toggle strip in find bar:\n%s", v)
	}
	m = press(t, m, "esc")

	// Project Search: Replace label, explicit toggle strip, and Files glob suggestions.
	m = press(t, m, "ctrl+k", "/")
	m = typeText(t, m, "target")
	m = press(t, m, "ctrl+h")
	v = viewText(m)
	if !strings.Contains(v, "Replace ") {
		t.Fatalf("expected 'Replace ' label in project search:\n%s", v)
	}
	if !strings.Contains(v, "Alt+C Case") || !strings.Contains(v, "Alt+W Word") || !strings.Contains(v, "Alt+R Regex") {
		t.Fatalf("expected explicit Alt+C/W/R toggle strip in project search:\n%s", v)
	}

	// Switch to Files field (from Replace: Tab wraps to Find, Tab -> Files).
	m = press(t, m, "tab", "tab")
	if m.search.focusField != 1 {
		t.Fatalf("expected Files field focused, got %d", m.search.focusField)
	}
	m = typeText(t, m, "beta")
	if len(m.search.globSugg) == 0 || m.search.globSugg[0] != "beta_helper.go" {
		t.Fatalf("expected 'beta_helper.go' glob suggestion, got %v", m.search.globSugg)
	}
	if !strings.Contains(viewText(m), "beta_helper.go") {
		t.Fatalf("expected suggestion bar in project search view:\n%s", viewText(m))
	}
	// Right arrow at end of Files input accepts the suggestion.
	m = press(t, m, "right")
	if got := string(m.search.glob); got != "beta_helper.go" {
		t.Fatalf("glob after accepting suggestion = %q, want %q", got, "beta_helper.go")
	}
}

func TestMultiCursorUndoCtrlU(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.txt": "foo 1\nfoo 2\nfoo 3\n",
	})
	m = openFile(t, m, dir, "a.txt")
	m.cur = buffer.Pos{Line: 0, Col: 0}

	// Ctrl+D x3 -> 3 cursors selecting all 3 "foo".
	m = press(t, m, "ctrl+d", "ctrl+d", "ctrl+d")
	if got := len(m.allCursors()); got != 3 {
		t.Fatalf("after 3x Ctrl+D: cursors = %d, want 3", got)
	}

	// Ctrl+U deselects the 3rd occurrence -> 2 cursors left!
	m = press(t, m, "ctrl+u")
	if got := len(m.allCursors()); got != 2 {
		t.Fatalf("after 1st Ctrl+U: cursors = %d, want 2", got)
	}

	// Second Ctrl+U -> back to 1 cursor with selection on line 0.
	m = press(t, m, "ctrl+u")
	if got := len(m.allCursors()); got != 1 || !m.selecting {
		t.Fatalf("after 2nd Ctrl+U: cursors = %d, selecting = %v, want 1 & true", got, m.selecting)
	}

	// Third Ctrl+U -> restores original unselected cursor at (0,0).
	m = press(t, m, "ctrl+u")
	if m.selecting || m.cur != (buffer.Pos{Line: 0, Col: 0}) {
		t.Fatalf("after 3rd Ctrl+U: cur=%+v selecting=%v", m.cur, m.selecting)
	}

	// Ctrl+Alt+Down twice (3 cursors) -> Ctrl+U removes only the 3rd cursor.
	m = press(t, m, "ctrl+alt+down", "ctrl+alt+down")
	if got := len(m.allCursors()); got != 3 {
		t.Fatalf("after 2x Ctrl+Alt+Down: cursors = %d, want 3", got)
	}
	m = press(t, m, "ctrl+u")
	if got := len(m.allCursors()); got != 2 {
		t.Fatalf("after Ctrl+U on vertical cursors: cursors = %d, want 2", got)
	}
}

func TestMeowStepIndicatorHintsAndNumericJump(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.txt": "one two three four five\nline2\nline3\nline4\n",
	})
	m = openFile(t, m, dir, "a.txt")
	m.toggleMeowMode()

	// Press 'e' -> selects "one" and displays step hints 1..4 on "two".."five".
	m = press(t, m, "e")
	if len(m.meowHints) < 4 {
		t.Fatalf("expected at least 4 Meow step hints after 'e', got %+v", m.meowHints)
	}
	v := ansi.Strip(m.View().Content)
	if !strings.Contains(v, "two1") || !strings.Contains(v, "three2") || !strings.Contains(v, "four3") {
		t.Fatalf("expected inline numeric step indicators 1/2/3 on words:\n%s", v)
	}

	// Press '3' -> jumps/extends selection straight through "four"!
	m = press(t, m, "3")
	s, e, ok := m.selection()
	if !ok {
		t.Fatal("expected active selection after e + 3")
	}
	got := string(m.buf.Line(0)[s.Col:e.Col])
	if got != "one two three four" {
		t.Fatalf("after e + 3: selected %q, want %q", got, "one two three four")
	}

	// Line mode: 'g' cancels, 'x' selects line 0 with line step hints 1/2/3, '2' extends across 2 more lines.
	m = press(t, m, "g", "x")
	if len(m.meowHints) < 3 {
		t.Fatalf("expected line step hints after x, got %+v", m.meowHints)
	}
	m = press(t, m, "2")
	s, e, ok = m.selection()
	if !ok || s.Line != 0 || e.Line != 3 {
		t.Fatalf("after x + 2: sel = (%+v, %+v, %v), want lines 0..3", s, e, ok)
	}
}

func TestCompactLSPStatusPillAndClickablePopover(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n"})
	m = openFile(t, m, dir, "main.go")
	m.width = 80
	m.height = 20
	m.lsp.state["gopls"] = "ready"
	m.toggleMeowMode()

	// Compact pill ("● gopls") leaves room for both NORMAL badge and Meow status text on an 80-col screen.
	statusLine := ansi.Strip(m.renderStatus())
	if !strings.Contains(statusLine, "NORMAL") || !strings.Contains(statusLine, "Meow: on") || !strings.Contains(statusLine, "● gopls") {
		t.Fatalf("status bar cramped or missing pill: %q", statusLine)
	}
	if w := ansi.StringWidth(statusLine); w != 80 {
		t.Fatalf("status line width = %d, want 80", w)
	}

	// Clicking on the LSP pill at the bottom-right toggles the floating Language Servers popover.
	sx, _, ok := m.lspStatusPillBounds()
	if !ok {
		t.Fatal("expected clickable LSP status pill bounds")
	}
	next, _ := m.Update(tea.MouseClickMsg{X: sx + 1, Y: m.height - 1, Button: tea.MouseLeft})
	m = next.(Model)
	if !m.lspPopOpen {
		t.Fatal("expected LSP status popover to open on pill click")
	}
	v := viewText(m)
	if !strings.Contains(v, "Language Servers") || !strings.Contains(v, "gopls") || !strings.Contains(v, "r restart") {
		t.Fatalf("expected Language Servers popover details:\n%s", v)
	}

	// Esc closes popover; Ctrl+K l ? toggles it via keyboard too.
	m = press(t, m, "esc")
	if m.lspPopOpen {
		t.Fatal("expected Esc to close LSP popover")
	}
	m = press(t, m, "ctrl+k", "l", "?")
	if !m.lspPopOpen {
		t.Fatal("expected Ctrl+K l ? to open LSP popover")
	}

	// Start failures ("failed: ...") show a warning indicator in the popover.
	m.lsp.state["gopls"] = "failed: gopls initialize: context deadline exceeded"
	if pv := viewText(m); !strings.Contains(pv, "⚠") || !strings.Contains(pv, "context deadline exceeded") {
		t.Fatalf("expected warning dot and failure reason in LSP popover:\n%s", pv)
	}
}

func TestProjectSearchGlobSuggestionCycling(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"file_a.go": "package p\nvar hit = 1\n",
		"file_b.go": "package p\nvar hit = 2\n",
		"file_c.go": "package p\nvar hit = 3\n",
	})
	m = openFile(t, m, dir, "file_a.go")

	m = press(t, m, "ctrl+k", "/")
	m = typeText(t, m, "hit")
	// Switch to Files field and type "file_" to get 3 suggestions.
	m = press(t, m, "tab")
	m = typeText(t, m, "file_")
	if len(m.search.globSugg) < 3 {
		t.Fatalf("expected >= 3 glob suggestions, got %v", m.search.globSugg)
	}
	if m.search.globSuggIdx != 0 {
		t.Fatalf("initial globSuggIdx = %d, want 0", m.search.globSuggIdx)
	}

	// Ctrl+N moves to the 2nd suggestion (file_b.go), Ctrl+P moves back, Ctrl+N x2 moves to file_c.go.
	m = press(t, m, "ctrl+n")
	if m.search.globSuggIdx != 1 {
		t.Fatalf("after ctrl+n: globSuggIdx = %d, want 1", m.search.globSuggIdx)
	}
	m = press(t, m, "ctrl+p")
	if m.search.globSuggIdx != 0 {
		t.Fatalf("after ctrl+p: globSuggIdx = %d, want 0", m.search.globSuggIdx)
	}
	m = press(t, m, "ctrl+n", "enter")
	if m.search == nil {
		t.Fatal("Enter on glob suggestion should accept it without closing project search")
	}
	if got := string(m.search.glob); got != "file_b.go" {
		t.Fatalf("after ctrl+n + enter: glob = %q, want file_b.go", got)
	}
}

func TestMeowFindCharMultiLineAndStepHints(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.txt": "alpha (one)\nbeta (two)\ngamma (three)\n",
	})
	m = openFile(t, m, dir, "a.txt")
	m.toggleMeowMode()

	// Press 'f' -> shows pending status prompt; then '(' -> selects through first '('
	// and lights up numeric hints 1 & 2 on the '(' characters on lines 1 and 2!
	m = press(t, m, "f")
	if !strings.Contains(m.status, "find char") {
		t.Fatalf("expected pending find char status, got %q", m.status)
	}
	m = press(t, m, "(")
	if len(m.meowHints) < 2 {
		t.Fatalf("expected multi-line numeric hints for f+(, got %+v", m.meowHints)
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 7}) {
		t.Fatalf("after f+(: cur = %+v, want {0 7}", m.cur)
	}

	// Press '2' -> extends selection directly to the 2nd hinted '(' on line 2!
	m = press(t, m, "2")
	if m.cur != (buffer.Pos{Line: 2, Col: 7}) {
		t.Fatalf("after f+( then 2: cur = %+v, want {2 7}", m.cur)
	}

	// Backward find via F (Shift+F) and via Meow's negative prefix '- f' / '- t':
	// Start at end of line 2 ("gamma (three)"), press F + '(' -> hits '(' on line 2 (col 6),
	// with backward hints 1 (line 1 col 5) and 2 (line 0 col 6).
	m.cur = buffer.Pos{Line: 2, Col: len(m.buf.Line(2))}
	m.clearSelection()
	m = press(t, m, "F", "(")
	if m.cur != (buffer.Pos{Line: 2, Col: 6}) {
		t.Fatalf("after F+(: cur = %+v, want {2 6}", m.cur)
	}
	if len(m.meowHints) < 2 {
		t.Fatalf("expected backward hints for F+(, got %+v", m.meowHints)
	}
	// Press '2' -> extends backward all the way to '(' on line 0 (col 6)!
	m = press(t, m, "2")
	if m.cur != (buffer.Pos{Line: 0, Col: 6}) {
		t.Fatalf("after F+( then 2: cur = %+v, want {0 6}", m.cur)
	}

	// Negative prefix '- t' stops right after '(' (till backward).
	m.cur = buffer.Pos{Line: 1, Col: len(m.buf.Line(1))}
	m.clearSelection()
	m = press(t, m, "-", "t", "(")
	if m.cur != (buffer.Pos{Line: 1, Col: 6}) {
		t.Fatalf("after - t (: cur = %+v, want {1 6}", m.cur)
	}
}

func TestMeowFocusedHoverNavigationAndCtrlNP(t *testing.T) {
	m, _ := boxModel(t, "long", defSrc)
	m.toggleMeowMode()

	// Space i while unfocused hover is open should keep & focus hover (just like Ctrl+K i).
	m = pressNoRun(m, "space", "i")
	if m.hover == nil || !m.hover.focused {
		t.Fatalf("expected Space i in Meow mode to focus hover, got %+v", m.hover)
	}
	if !strings.Contains(viewText(m), "E expand") {
		t.Fatalf("expected 'E expand' hint in Meow focused hover footer:\n%s", viewText(m))
	}

	// Navigate inside focused hover with w, e, b, ctrl+n, ctrl+p, x — buffer cursor must NOT move!
	origBufCur := m.cur
	m = pressNoRun(m, "w")
	if m.hover == nil || !m.hover.focused {
		t.Fatalf("w in focused hover closed hover instead of navigating inside it")
	}
	if !m.hover.sel.selecting || m.hover.sel.cur.Col == 0 {
		t.Fatalf("expected w to select first word inside hover: %+v", m.hover.sel)
	}
	firstWordEnd := m.hover.sel.cur
	// In Meow focused hover, lowercase 'e' navigates to the next word (not colliding with expand, which uses 'E').
	m = pressNoRun(m, "e")
	if m.hover == nil || !m.hover.focused || m.hover.expanded || m.hover.expanding {
		t.Fatalf("lowercase 'e' in Meow focused hover should navigate words, not expand: %+v", m.hover)
	}
	if m.hover.sel.cur == firstWordEnd {
		t.Fatalf("expected 'e' in Meow focused hover to advance cursor past %+v", firstWordEnd)
	}
	if m.cur != origBufCur {
		t.Fatalf("buffer cursor moved while hover was focused: got %+v, want %+v", m.cur, origBufCur)
	}

	// Ctrl+N moves down inside hover, Ctrl+P moves up inside hover.
	m = pressNoRun(m, "g", "ctrl+n", "ctrl+n")
	if m.hover == nil || m.hover.sel.cur.Line != 2 {
		t.Fatalf("after 2x ctrl+n in hover: line = %+v, want 2", m.hover.sel.cur)
	}
	m = pressNoRun(m, "ctrl+p")
	if m.hover == nil || m.hover.sel.cur.Line != 1 {
		t.Fatalf("after ctrl+p in hover: line = %+v, want 1", m.hover.sel.cur)
	}

	// x selects current line inside hover in Meow mode without closing hover.
	m = pressNoRun(m, "x")
	if m.hover == nil || !m.hover.focused || !m.hover.sel.selecting {
		t.Fatalf("expected x in Meow focused hover to select line: %+v", m.hover)
	}
	// Pressing j/k after e/w/x in Meow focused hover clears selection and moves without selecting lines.
	m = pressNoRun(m, "e")
	if !m.hover.sel.selecting {
		t.Fatalf("expected 'e' in Meow focused hover to select word: %+v", m.hover.sel)
	}
	m = pressNoRun(m, "j")
	if m.hover.sel.selecting {
		t.Fatalf("expected 'j' after 'e' in Meow focused hover to clear selection, got %+v", m.hover.sel)
	}
	m = pressNoRun(m, "k")
	if m.hover.sel.selecting {
		t.Fatalf("expected 'k' in Meow focused hover to move without selecting, got %+v", m.hover.sel)
	}
	// Uppercase J still extends selection in Meow focused hover.
	m = pressNoRun(m, "J")
	if !m.hover.sel.selecting {
		t.Fatalf("expected 'J' in Meow focused hover to extend selection, got %+v", m.hover.sel)
	}
	// Explicit visual select mode ('v'): 'e', 'w', 'b', 'j' keep extending from the original anchor.
	m = pressNoRun(m, "g", "0", "v")
	anchor := m.hover.sel.anchor
	m = pressNoRun(m, "e", "e")
	if !m.hover.sel.selecting || !m.hover.sel.visual || m.hover.sel.anchor != anchor {
		t.Fatalf("expected 'e' in visual mode to keep anchor %+v and extend selection, got %+v", anchor, m.hover.sel)
	}
	curAfterE := m.hover.sel.cur
	m = pressNoRun(m, "j")
	if !m.hover.sel.selecting || !m.hover.sel.visual || m.hover.sel.anchor != anchor || m.hover.sel.cur.Line <= curAfterE.Line {
		t.Fatalf("expected 'j' in visual mode to extend selection from %+v, got %+v", anchor, m.hover.sel)
	}
	if m.cur != origBufCur || m.buf.Text() != defSrc {
		t.Fatalf("buffer touched while navigating focused hover")
	}
}

func TestUniversalCtrlNPInCompletionAndPickList(t *testing.T) {
	// PickList Ctrl+N / Ctrl+P
	pl := &pickList{
		title: "Refs",
		items: []pickItem{{label: "a"}, {label: "b"}, {label: "c"}},
	}
	pl.key("ctrl+n")
	if pl.sel != 1 {
		t.Fatalf("pickList ctrl+n: sel = %d, want 1", pl.sel)
	}
	pl.key("ctrl+p")
	if pl.sel != 0 {
		t.Fatalf("pickList ctrl+p: sel = %d, want 0", pl.sel)
	}

	// Code Actions Ctrl+N / Ctrl+P
	am := &actionMenu{
		items: []actionItem{{}, {}},
	}
	am.key("ctrl+n")
	if am.sel != 1 {
		t.Fatalf("actionMenu ctrl+n: sel = %d, want 1", am.sel)
	}
	am.key("ctrl+p")
	if am.sel != 0 {
		t.Fatalf("actionMenu ctrl+p: sel = %d, want 0", am.sel)
	}
}
