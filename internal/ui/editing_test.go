package ui

import (
	"strings"
	"testing"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func openEditModel(t *testing.T, name, content string) Model {
	t.Helper()
	m, dir := newTestModel(t, map[string]string{name: content})
	return openFile(t, m, dir, name)
}

func TestAutoIndentCarriesWhitespace(t *testing.T) {
	m := openEditModel(t, "main.go", "\t\tx := 1")
	m.cur = buffer.Pos{Line: 0, Col: len("\t\tx := 1")}

	m = press(t, m, "enter")
	if got, want := m.buf.Text(), "\t\tx := 1\n\t\t"; got != want {
		t.Fatalf("after enter: got %q, want %q", got, want)
	}
	if m.cur != (buffer.Pos{Line: 1, Col: 2}) {
		t.Fatalf("cursor = %+v, want {1 2}", m.cur)
	}

	// One Ctrl+Z undoes both the newline and the auto-indent.
	m = press(t, m, "ctrl+z")
	if got, want := m.buf.Text(), "\t\tx := 1"; got != want {
		t.Fatalf("after undo: got %q, want %q", got, want)
	}
	if m.cur != (buffer.Pos{Line: 0, Col: len("\t\tx := 1")}) {
		t.Fatalf("cursor after undo = %+v", m.cur)
	}
}

func TestAutoIndentAtCol0DoesNotDuplicate(t *testing.T) {
	m := openEditModel(t, "a.ts", "    foo")
	m.cur = buffer.Pos{Line: 0, Col: 0}

	m = press(t, m, "enter")
	if got, want := m.buf.Text(), "\n    foo"; got != want {
		t.Fatalf("after enter at col 0: got %q, want %q", got, want)
	}
	if m.cur != (buffer.Pos{Line: 1, Col: 0}) {
		t.Fatalf("cursor = %+v, want {1 0}", m.cur)
	}
}

func TestAutoIndentIncreasesAfterOpener(t *testing.T) {
	cases := []struct {
		name string
		file string
		in   string
		col  int
		want string
		cur  buffer.Pos
	}{
		{
			name: "go brace",
			file: "main.go",
			in:   "func main() {",
			col:  len("func main() {"),
			want: "func main() {\n\t",
			cur:  buffer.Pos{Line: 1, Col: 1},
		},
		{
			name: "ts brace uses 2 spaces",
			file: "app.ts",
			in:   "function f() {",
			col:  len("function f() {"),
			want: "function f() {\n  ",
			cur:  buffer.Pos{Line: 1, Col: 2},
		},
		{
			name: "python colon uses 4 spaces",
			file: "app.py",
			in:   "if x:",
			col:  len("if x:"),
			want: "if x:\n    ",
			cur:  buffer.Pos{Line: 1, Col: 4},
		},
		{
			name: "go colon does not extra-indent",
			file: "main.go",
			in:   "\tlabel:",
			col:  len("\tlabel:"),
			want: "\tlabel:\n\t",
			cur:  buffer.Pos{Line: 1, Col: 1},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := openEditModel(t, tc.file, tc.in)
			m.cur = buffer.Pos{Line: 0, Col: tc.col}
			m = press(t, m, "enter")
			if got := m.buf.Text(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if m.cur != tc.cur {
				t.Fatalf("cursor = %+v, want %+v", m.cur, tc.cur)
			}
		})
	}
}

func TestAutoIndentSplitsMatchingPair(t *testing.T) {
	m := openEditModel(t, "main.go", "\tfunc() {}")
	m.cur = buffer.Pos{Line: 0, Col: len("\tfunc() {")}

	m = press(t, m, "enter")
	want := "\tfunc() {\n\t\t\n\t}"
	if got := m.buf.Text(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if m.cur != (buffer.Pos{Line: 1, Col: 2}) {
		t.Fatalf("cursor = %+v, want {1 2}", m.cur)
	}

	// Single undo restores the original line and cursor.
	m = press(t, m, "ctrl+z")
	if got := m.buf.Text(); got != "\tfunc() {}" {
		t.Fatalf("after undo: got %q", got)
	}
	if m.cur != (buffer.Pos{Line: 0, Col: len("\tfunc() {")}) {
		t.Fatalf("cursor after undo = %+v", m.cur)
	}
}

func TestMultiLineTabIndentAndDedent(t *testing.T) {
	m := openEditModel(t, "app.ts", "one\n\ntwo\nthree")
	// Select from (0,1) down to (3,0): lines 0..2 selected, trailing col-0 line 3 excluded.
	m.anchor = buffer.Pos{Line: 0, Col: 1}
	m.cur = buffer.Pos{Line: 3, Col: 0}
	m.selecting = true

	m = press(t, m, "tab")
	// app.ts defaults to 2 spaces; blank line 1 stays empty; line 3 untouched.
	wantIndented := "  one\n\n  two\nthree"
	if got := m.buf.Text(); got != wantIndented {
		t.Fatalf("after tab: got %q, want %q", got, wantIndented)
	}
	if !m.selecting {
		t.Fatal("expected selection to stay active after multi-line tab")
	}
	if m.anchor != (buffer.Pos{Line: 0, Col: 3}) || m.cur != (buffer.Pos{Line: 3, Col: 0}) {
		t.Fatalf("selection shifted to anchor=%+v cur=%+v", m.anchor, m.cur)
	}

	// Shift+Tab dedents back cleanly.
	m = press(t, m, "shift+tab")
	if got := m.buf.Text(); got != "one\n\ntwo\nthree" {
		t.Fatalf("after shift+tab: got %q", got)
	}
	if m.anchor != (buffer.Pos{Line: 0, Col: 1}) || m.cur != (buffer.Pos{Line: 3, Col: 0}) {
		t.Fatalf("selection after dedent anchor=%+v cur=%+v", m.anchor, m.cur)
	}

	// Undo restores the indented state in one step.
	m = press(t, m, "ctrl+z")
	if got := m.buf.Text(); got != wantIndented {
		t.Fatalf("after undo dedent: got %q, want %q", got, wantIndented)
	}
	// Second undo restores the original state in one step.
	m = press(t, m, "ctrl+z")
	if got := m.buf.Text(); got != "one\n\ntwo\nthree" {
		t.Fatalf("after undo indent: got %q", got)
	}
}

func TestShiftTabSingleLine(t *testing.T) {
	m := openEditModel(t, "main.go", "\t\tfoo")
	m.cur = buffer.Pos{Line: 0, Col: 4}

	m = press(t, m, "shift+tab")
	if got := m.buf.Text(); got != "\tfoo" {
		t.Fatalf("got %q, want %q", got, "\tfoo")
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 3}) {
		t.Fatalf("cursor = %+v, want {0 3}", m.cur)
	}

	// Dedenting an unindented line is a no-op and does not dirty a clean buffer.
	m2 := openEditModel(t, "main.go", "foo")
	m2.cur = buffer.Pos{Line: 0, Col: 2}
	m2 = press(t, m2, "shift+tab")
	if m2.buf.Dirty {
		t.Fatal("dedent on unindented line should not mark buffer dirty")
	}
	if m2.buf.Text() != "foo" {
		t.Fatalf("got %q", m2.buf.Text())
	}
}

func TestToggleLineCommentLanguages(t *testing.T) {
	cases := []struct {
		file      string
		in        string
		commented string
	}{
		{"main.go", "\tx := 1", "\t// x := 1"},
		{"app.py", "    x = 1", "    # x = 1"},
		{"query.sql", "SELECT 1;", "-- SELECT 1;"},
		{"index.html", "  <div>hi</div>", "  <!-- <div>hi</div> -->"},
		{"style.css", "  color: red;", "  /* color: red; */"},
		{"script", "#!/bin/sh\necho hi", "#!/bin/sh\n# echo hi"},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			m := openEditModel(t, tc.file, tc.in)
			if tc.file == "script" {
				m.cur = buffer.Pos{Line: 1, Col: 0}
			}
			m = press(t, m, "ctrl+k", "c")
			if got := m.buf.Text(); got != tc.commented {
				t.Fatalf("comment: got %q, want %q", got, tc.commented)
			}
			// Toggling again restores the original line.
			m = press(t, m, "ctrl+k", "c")
			if got := m.buf.Text(); got != tc.in {
				t.Fatalf("uncomment: got %q, want %q", got, tc.in)
			}
		})
	}
}

func TestToggleLineCommentMultiLineMixedAndUndo(t *testing.T) {
	in := "\t// already\n\n\t\tnotYet()\nuntouched"
	m := openEditModel(t, "main.go", in)
	// Select lines 0..2 (trailing col 0 on line 3 excluded).
	m.anchor = buffer.Pos{Line: 0, Col: 0}
	m.cur = buffer.Pos{Line: 3, Col: 0}
	m.selecting = true

	// Mixed selection -> comments all non-blank lines aligned at minIndent (1 tab).
	m = press(t, m, "ctrl+k", "c")
	wantCommented := "\t// // already\n\n\t// \tnotYet()\nuntouched"
	if got := m.buf.Text(); got != wantCommented {
		t.Fatalf("mixed comment: got %q, want %q", got, wantCommented)
	}

	// Now all non-blank selected lines are commented -> toggles them back.
	m = press(t, m, "ctrl+k", "c")
	if got := m.buf.Text(); got != in {
		t.Fatalf("uncomment all: got %q, want %q", got, in)
	}

	// Single Ctrl+Z reverts the entire multi-line uncomment.
	m = press(t, m, "ctrl+z")
	if got := m.buf.Text(); got != wantCommented {
		t.Fatalf("undo uncomment: got %q, want %q", got, wantCommented)
	}
}

func TestToggleLineCommentNoSpaceAfterPrefix(t *testing.T) {
	m := openEditModel(t, "main.go", "\t//tight")
	m = press(t, m, "ctrl+k", "c")
	if got := m.buf.Text(); got != "\ttight" {
		t.Fatalf("got %q, want %q", got, "\ttight")
	}
}

func TestToggleLineCommentBlankLineAndUnknownExt(t *testing.T) {
	m := openEditModel(t, "main.go", "  ")
	m.cur = buffer.Pos{Line: 0, Col: 2}
	m = press(t, m, "ctrl+k", "c")
	if got := m.buf.Text(); got != "  // " {
		t.Fatalf("blank line comment: got %q, want %q", got, "  // ")
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 5}) {
		t.Fatalf("cursor = %+v, want {0 5}", m.cur)
	}
	m = press(t, m, "ctrl+k", "c")
	if got := m.buf.Text(); got != "  " {
		t.Fatalf("blank line uncomment: got %q, want %q", got, "  ")
	}

	m2 := openEditModel(t, "notes.xyz", "hello")
	m2 = press(t, m2, "ctrl+k", "c")
	if m2.buf.Text() != "hello" {
		t.Fatalf("unknown ext modified buffer: %q", m2.buf.Text())
	}
	if !strings.Contains(m2.status, "no comment syntax") {
		t.Fatalf("expected status message, got %q", m2.status)
	}
}

func TestWhichKeyListsToggleComment(t *testing.T) {
	m := openEditModel(t, "main.go", "package main")
	m = press(t, m, "ctrl+k")
	view := m.View().Content
	if !strings.Contains(view, "Toggle line comment") {
		t.Fatalf("Which-Key popup missing Toggle line comment:\n%s", view)
	}
}

func TestCtrlXDeletesLineWithoutSelection(t *testing.T) {
	m, clip := newSelModel(t, "first\nsecond\nthird")
	clip.text = "keep"
	m.cur = buffer.Pos{Line: 1, Col: 3}

	// Middle line: deletes line + newline without overwriting clipboard, clamps col.
	m = press(t, m, "ctrl+x")
	if got, want := m.buf.Text(), "first\nthird"; got != want {
		t.Fatalf("after middle delete: got %q, want %q", got, want)
	}
	if clip.text != "keep" {
		t.Fatalf("clip = %q, want %q (unchanged)", clip.text, "keep")
	}
	if m.cur != (buffer.Pos{Line: 1, Col: 3}) {
		t.Fatalf("cursor = %+v, want {1 3}", m.cur)
	}

	// Last line: deletes preceding newline + line content.
	m = press(t, m, "ctrl+x")
	if got, want := m.buf.Text(), "first"; got != want {
		t.Fatalf("after last-line delete: got %q, want %q", got, want)
	}
	if clip.text != "keep" {
		t.Fatalf("clip = %q, want %q (unchanged)", clip.text, "keep")
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 3}) {
		t.Fatalf("cursor = %+v, want {0 3}", m.cur)
	}

	// Single remaining line: clears content to empty line.
	m = press(t, m, "ctrl+x")
	if got := m.buf.Text(); got != "" {
		t.Fatalf("after only-line delete: got %q, want empty", got)
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 0}) {
		t.Fatalf("cursor = %+v, want {0 0}", m.cur)
	}

	// Undo restores each deleted line in one step.
	m = press(t, m, "ctrl+z", "ctrl+z", "ctrl+z")
	if got, want := m.buf.Text(), "first\nsecond\nthird"; got != want {
		t.Fatalf("after 3 undos: got %q, want %q", got, want)
	}

	// Empty single-line buffer: no-op and does not dirty buffer.
	m2, _ := newSelModel(t, "")
	m2 = press(t, m2, "ctrl+x")
	if m2.buf.Dirty {
		t.Fatal("ctrl+x on empty buffer should not mark dirty")
	}
}

func TestCtrlEnterInsertLineBelow(t *testing.T) {
	// Cursor in middle of indented line: does not split the line, carries indent.
	m := openEditModel(t, "main.go", "func f() {\n\tx := 1\n}")
	m.cur = buffer.Pos{Line: 1, Col: 3}
	m = press(t, m, "ctrl+enter")
	if got, want := m.buf.Text(), "func f() {\n\tx := 1\n\t\n}"; got != want {
		t.Fatalf("after ctrl+enter: got %q, want %q", got, want)
	}
	if m.cur != (buffer.Pos{Line: 2, Col: 1}) {
		t.Fatalf("cursor = %+v, want {2 1}", m.cur)
	}
	// Single undo removes both newline and indent.
	m = press(t, m, "ctrl+z")
	if got, want := m.buf.Text(), "func f() {\n\tx := 1\n}"; got != want {
		t.Fatalf("after undo: got %q, want %q", got, want)
	}

	// Opening brace adds one extra indent level.
	m.cur = buffer.Pos{Line: 0, Col: 2}
	m = press(t, m, "ctrl+enter")
	if got, want := m.buf.Text(), "func f() {\n\t\n\tx := 1\n}"; got != want {
		t.Fatalf("after ctrl+enter on opener: got %q, want %q", got, want)
	}
	if m.cur != (buffer.Pos{Line: 1, Col: 1}) {
		t.Fatalf("cursor = %+v, want {1 1}", m.cur)
	}

	// Legacy Ctrl+J fallback behaves identically.
	m2 := openEditModel(t, "a.txt", "  hello\nworld")
	m2.cur = buffer.Pos{Line: 0, Col: 4}
	m2 = press(t, m2, "ctrl+j")
	if got, want := m2.buf.Text(), "  hello\n  \nworld"; got != want {
		t.Fatalf("after ctrl+j: got %q, want %q", got, want)
	}
	if m2.cur != (buffer.Pos{Line: 1, Col: 2}) {
		t.Fatalf("cursor = %+v, want {1 2}", m2.cur)
	}
}

func TestCtrlShiftEnterInsertLineAbove(t *testing.T) {
	// Cursor in middle of indented line: inserts indented line above without splitting.
	m := openEditModel(t, "main.go", "func f() {\n\tx := 1\n}")
	m.cur = buffer.Pos{Line: 1, Col: 4}
	m = press(t, m, "ctrl+shift+enter")
	if got, want := m.buf.Text(), "func f() {\n\t\n\tx := 1\n}"; got != want {
		t.Fatalf("after ctrl+shift+enter: got %q, want %q", got, want)
	}
	if m.cur != (buffer.Pos{Line: 1, Col: 1}) {
		t.Fatalf("cursor = %+v, want {1 1}", m.cur)
	}
	// Single undo restores original buffer.
	m = press(t, m, "ctrl+z")
	if got, want := m.buf.Text(), "func f() {\n\tx := 1\n}"; got != want {
		t.Fatalf("after undo: got %q, want %q", got, want)
	}

	// Works cleanly at line 0.
	m.cur = buffer.Pos{Line: 0, Col: 5}
	m = press(t, m, "ctrl+shift+enter")
	if got, want := m.buf.Text(), "\nfunc f() {\n\tx := 1\n}"; got != want {
		t.Fatalf("after ctrl+shift+enter at line 0: got %q, want %q", got, want)
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 0}) {
		t.Fatalf("cursor = %+v, want {0 0}", m.cur)
	}
}

func TestAltUpDownMoveSingleLine(t *testing.T) {
	m := openEditModel(t, "main.go", "alpha\nbeta\ngamma")
	m.cur = buffer.Pos{Line: 1, Col: 2}

	// Move line 1 ("beta") up to line 0, keeping column 2.
	m = press(t, m, "alt+up")
	if got, want := m.buf.Text(), "beta\nalpha\ngamma"; got != want {
		t.Fatalf("after alt+up: got %q, want %q", got, want)
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 2}) {
		t.Fatalf("cursor after alt+up = %+v, want {0 2}", m.cur)
	}

	// Alt+Up at top line is a no-op.
	ver := m.buf.Version
	m = press(t, m, "alt+up")
	if m.buf.Version != ver || m.buf.Text() != "beta\nalpha\ngamma" {
		t.Fatalf("alt+up at top should be no-op, got %q", m.buf.Text())
	}

	// Single undo reverts the move.
	m = press(t, m, "ctrl+z")
	if got, want := m.buf.Text(), "alpha\nbeta\ngamma"; got != want {
		t.Fatalf("after undo: got %q, want %q", got, want)
	}

	// Move line 1 ("beta") down to line 2, keeping column 2.
	m.cur = buffer.Pos{Line: 1, Col: 2}
	m = press(t, m, "alt+down")
	if got, want := m.buf.Text(), "alpha\ngamma\nbeta"; got != want {
		t.Fatalf("after alt+down: got %q, want %q", got, want)
	}
	if m.cur != (buffer.Pos{Line: 2, Col: 2}) {
		t.Fatalf("cursor after alt+down = %+v, want {2 2}", m.cur)
	}

	// Alt+Down at bottom line is a no-op.
	ver = m.buf.Version
	m = press(t, m, "alt+down")
	if m.buf.Version != ver || m.buf.Text() != "alpha\ngamma\nbeta" {
		t.Fatalf("alt+down at bottom should be no-op, got %q", m.buf.Text())
	}

	// Single undo reverts move down.
	m = press(t, m, "ctrl+z")
	if got, want := m.buf.Text(), "alpha\nbeta\ngamma"; got != want {
		t.Fatalf("after undo down: got %q, want %q", got, want)
	}
}

func TestAltUpDownMoveMultiLineSelection(t *testing.T) {
	m := openEditModel(t, "main.go", "one\ntwo\nthree\nfour")
	m.anchor = buffer.Pos{Line: 1, Col: 1}
	m.cur = buffer.Pos{Line: 2, Col: 3}
	m.selecting = true

	// Move lines 1..2 up to 0..1.
	m = press(t, m, "alt+up")
	if got, want := m.buf.Text(), "two\nthree\none\nfour"; got != want {
		t.Fatalf("after multi alt+up: got %q, want %q", got, want)
	}
	if !m.selecting || m.anchor != (buffer.Pos{Line: 0, Col: 1}) || m.cur != (buffer.Pos{Line: 1, Col: 3}) {
		t.Fatalf("selection after up: sel=%v anchor=%+v cur=%+v", m.selecting, m.anchor, m.cur)
	}

	// Move lines 0..1 down twice -> 2..3.
	m = press(t, m, "alt+down")
	m = press(t, m, "alt+down")
	if got, want := m.buf.Text(), "one\nfour\ntwo\nthree"; got != want {
		t.Fatalf("after multi alt+down x2: got %q, want %q", got, want)
	}
	if !m.selecting || m.anchor != (buffer.Pos{Line: 2, Col: 1}) || m.cur != (buffer.Pos{Line: 3, Col: 3}) {
		t.Fatalf("selection after down x2: sel=%v anchor=%+v cur=%+v", m.selecting, m.anchor, m.cur)
	}

	// Trailing col-0 selection hitting bottom clamps cleanly to end of last line.
	m2 := openEditModel(t, "main.go", "a\nb\nc\nd")
	m2.anchor = buffer.Pos{Line: 1, Col: 0}
	m2.cur = buffer.Pos{Line: 3, Col: 0} // selects lines 1..2 ("b", "c")
	m2.selecting = true
	m2 = press(t, m2, "alt+down")
	if got, want := m2.buf.Text(), "a\nd\nb\nc"; got != want {
		t.Fatalf("trailing col-0 down: got %q, want %q", got, want)
	}
	if m2.anchor != (buffer.Pos{Line: 2, Col: 0}) || m2.cur != (buffer.Pos{Line: 3, Col: 1}) {
		t.Fatalf("trailing col-0 selection: anchor=%+v cur=%+v", m2.anchor, m2.cur)
	}

	// No-op at bounds does not dirty a clean buffer.
	m3 := openEditModel(t, "main.go", "only")
	m3 = press(t, m3, "alt+up")
	m3 = press(t, m3, "alt+down")
	if m3.buf.Dirty {
		t.Fatal("clamped alt+up/down should not dirty clean buffer")
	}
}
