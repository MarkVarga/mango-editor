package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
)

func TestMeowToggleAndBadges(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.txt": "hello world\n"})
	m = openFile(t, m, dir, "a.txt")

	// Default is zero-modal.
	if m.meowEnabled() {
		t.Fatal("expected Meow mode disabled by default")
	}
	if strings.Contains(viewText(m), "NORMAL") {
		t.Fatalf("unexpected NORMAL badge when Meow disabled:\n%s", viewText(m))
	}

	// Toggle on via Ctrl+K v k.
	m = press(t, m, "ctrl+k", "v", "k")
	if !m.meowEnabled() || !m.meowNormal {
		t.Fatal("expected Meow NORMAL mode active after Ctrl+K v k")
	}
	if !strings.Contains(viewText(m), "NORMAL") {
		t.Fatalf("expected NORMAL badge in status bar:\n%s", viewText(m))
	}

	// Press i -> INSERT, type text, press Esc -> NORMAL.
	m = press(t, m, "i")
	if m.meowNormal {
		t.Fatal("expected INSERT mode after i")
	}
	if !strings.Contains(viewText(m), "INSERT") {
		t.Fatalf("expected INSERT badge in status bar:\n%s", viewText(m))
	}
	m = typeText(t, m, "hi ")
	m = press(t, m, "esc")
	if !m.meowNormal {
		t.Fatal("expected NORMAL mode after Esc")
	}
	if got := m.buf.Text(); got != "hi hello world\n" {
		t.Fatalf("buffer = %q, want %q", got, "hi hello world\n")
	}

	// Space bridges to Ctrl+K Which-Key leader!
	m = press(t, m, "space")
	if !m.chordArmed {
		t.Fatal("expected Space in Meow NORMAL to arm Ctrl+K Which-Key leader")
	}
	m = press(t, m, "esc")

	// Toggle off via Ctrl+K v k.
	m = press(t, m, "ctrl+k", "v", "k")
	if m.meowEnabled() {
		t.Fatal("expected Meow mode disabled after second toggle")
	}
}

func TestMeowSelectionMotionsThingsAndOperators(t *testing.T) {
	src := "alpha beta gamma\nfn(one, \"two\")\nline3\nline4\n"
	m, dir := newTestModel(t, map[string]string{"a.txt": src})
	m = openFile(t, m, dir, "a.txt")
	m.toggleMeowMode()

	// w selects "alpha", then c replaces it with "ALPHA".
	m = press(t, m, "w")
	s, e, ok := m.selection()
	if !ok || s != (buffer.Pos{Line: 0, Col: 0}) || e != (buffer.Pos{Line: 0, Col: 5}) {
		t.Fatalf("after w: sel = (%v, %v, %v)", s, e, ok)
	}
	m = press(t, m, "c")
	m = typeText(t, m, "ALPHA")
	m = press(t, m, "esc")
	if got := string(m.buf.Line(0)); got != "ALPHA beta gamma" {
		t.Fatalf("line 0 after w+c = %q, want %q", got, "ALPHA beta gamma")
	}

	// u undoes typing, second u restores deleted word; U redoes both.
	m = press(t, m, "u", "u")
	if got := string(m.buf.Line(0)); got != "alpha beta gamma" {
		t.Fatalf("line 0 after u u = %q", got)
	}
	m = press(t, m, "U", "U")
	if got := string(m.buf.Line(0)); got != "ALPHA beta gamma" {
		t.Fatalf("line 0 after U U = %q", got)
	}

	// Move to inside quotes on line 1: fn(one, "two") -> col 10 is 'w'.
	m.cur = buffer.Pos{Line: 1, Col: 10}
	m.clearSelection()
	// ," selects inner quotes ("two" -> two).
	m = press(t, m, ",", "\"")
	s, e, ok = m.selection()
	if !ok || string(m.buf.Line(1)[s.Col:e.Col]) != "two" {
		t.Fatalf("after ,\": sel = (%v, %v, %v) text=%q", s, e, ok, string(m.buf.Line(1)[s.Col:e.Col]))
	}
	// .( selects bounds of parens: (one, "two").
	m = press(t, m, ".", "(")
	s, e, ok = m.selection()
	if !ok || string(m.buf.Line(1)[s.Col:e.Col]) != `(one, "two")` {
		t.Fatalf("after .(: sel = (%v, %v, %v)", s, e, ok)
	}

	// x selects whole line, pressing x again extends to next line, d deletes both.
	m.cur = buffer.Pos{Line: 2, Col: 0}
	m.clearSelection()
	m = press(t, m, "x", "x", "d")
	if strings.Contains(m.buf.Text(), "line3") || strings.Contains(m.buf.Text(), "line4") {
		t.Fatalf("expected line3 and line4 deleted by x x d, got:\n%s", m.buf.Text())
	}
}

func TestMeowBeaconMulticursorBatchEdit(t *testing.T) {
	src := "foo = 1\nbar = foo + foo\n"
	m, dir := newTestModel(t, map[string]string{"a.txt": src})
	m = openFile(t, m, dir, "a.txt")
	m.toggleMeowMode()

	// w selects "foo", m enters BEACON (all 3 occurrences), c changes all 3 to "baz".
	m = press(t, m, "w", "m")
	if !m.hasMultiCursor() || len(m.tab.extraCursors) != 2 {
		t.Fatalf("expected 3 cursors in BEACON mode, got %d", 1+len(m.tab.extraCursors))
	}
	if !strings.Contains(viewText(m), "BEACON") {
		t.Fatalf("expected BEACON badge in status bar:\n%s", viewText(m))
	}
	m = press(t, m, "c")
	m = typeText(t, m, "baz")
	m = press(t, m, "esc")
	want := "baz = 1\nbar = baz + baz\n"
	if got := m.buf.Text(); got != want {
		t.Fatalf("after BEACON edit:\ngot:  %q\nwant: %q", got, want)
	}
	// Esc in NORMAL exits BEACON (clears extra cursors).
	m = press(t, m, "esc")
	if m.hasMultiCursor() {
		t.Fatal("expected extra cursors cleared after Esc in NORMAL")
	}
}

func TestMeowNormalBlocksNonOperatorMutatingKeys(t *testing.T) {
	src := "hello world\n"
	m, dir := newTestModel(t, map[string]string{"a.txt": src})
	m = openFile(t, m, dir, "a.txt")
	m.toggleMeowMode()
	m.cur = buffer.Pos{Line: 0, Col: 6}

	for _, k := range []string{"ctrl+h", "ctrl+backspace", "delete", "ctrl+delete", "enter", "ctrl+j", "tab", "shift+tab"} {
		m = press(t, m, k)
		if m.buf.Text() != src {
			t.Fatalf("key %q mutated buffer in Meow NORMAL mode: %q", k, m.buf.Text())
		}
	}
	// Backspace moves left without deleting in NORMAL mode.
	m = press(t, m, "backspace")
	if m.buf.Text() != src || m.cur.Col != 5 {
		t.Fatalf("backspace in NORMAL: text=%q cur=%+v", m.buf.Text(), m.cur)
	}
}

func TestMeowWelcomeAndSwitchProjectStartInNormal(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	cfg := config.Default()
	cfg.ModalMode = "meow"
	if err := config.SaveTo(cfgDir, cfg); err != nil {
		t.Fatal(err)
	}

	proj := t.TempDir()
	f := filepath.Join(proj, "hello.txt")
	if err := os.WriteFile(f, []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := config.RecordProjectIn(cfgDir, proj); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveSessionIn(cfgDir, proj, config.ProjectSession{
		Tabs:   []config.SessionTab{{Path: f, Line: 0, Col: 0}},
		Active: 0,
	}); err != nil {
		t.Fatal(err)
	}

	wm, err := NewWelcomeModel(proj, "v0.13.0")
	if err != nil {
		t.Fatal(err)
	}
	// Open recent project 1 (restores session from isolated cfgDir) -> must start in Meow NORMAL mode!
	m := press(t, wm, "1")
	if m.welcome != nil || m.buf == nil {
		t.Fatalf("expected project session opened from welcome screen")
	}
	if !m.meowEnabled() || !m.meowNormal {
		t.Fatalf("expected Meow NORMAL mode on project open from welcome screen: enabled=%v normal=%v", m.meowEnabled(), m.meowNormal)
	}
	if !strings.Contains(viewText(m), "NORMAL") {
		t.Fatalf("expected NORMAL badge in status bar:\n%s", viewText(m))
	}
}

func TestMeowMulticursorMotionsAndExpand(t *testing.T) {
	src := "alpha beta gamma delta\none two three four\nred green blue yellow\n"
	m, dir := newTestModel(t, map[string]string{"a.txt": src})
	m = openFile(t, m, dir, "a.txt")
	m.toggleMeowMode()

	// Add 2 cursors below (3 cursors total, lines 0, 1, 2 at col 0).
	m = press(t, m, "ctrl+alt+down", "ctrl+alt+down")
	if !m.hasMultiCursor() || len(m.tab.extraCursors) != 2 {
		t.Fatalf("expected 3 cursors, got %d", 1+len(m.tab.extraCursors))
	}

	// Press w twice -> every cursor should advance to the 2nd word on its line!
	m = press(t, m, "w", "w")
	m = press(t, m, "c")
	m = typeText(t, m, "MID")
	m = press(t, m, "esc")
	want := "alpha MID gamma delta\none MID three four\nred MID blue yellow\n"
	if got := m.buf.Text(); got != want {
		t.Fatalf("after multicursor w w c:\ngot:  %q\nwant: %q", got, want)
	}

	// Press 0 -> all 3 cursors move to col 0; press l twice -> col 2; press h -> col 1.
	m = press(t, m, "0", "l", "l", "h")
	for _, c := range m.allCursors() {
		if c.cur.Col != 1 {
			t.Fatalf("expected all cursors at col 1 after 0 l l h, got %+v", m.allCursors())
		}
	}

	// Press $ -> all 3 cursors move to end of their respective lines.
	m = press(t, m, "$")
	for _, c := range m.allCursors() {
		if wantCol := len(m.buf.Line(c.cur.Line)); c.cur.Col != wantCol {
			t.Fatalf("line %d: cursor col=%d, want EOL %d", c.cur.Line, c.cur.Col, wantCol)
		}
	}

	// Press b -> selects last word on every line ("delta", "four", "yellow"),
	// then press 1 (numeric expand) -> extends backward to include previous word too!
	m = press(t, m, "b", "1", "d")
	want = "alpha MID \none MID \nred MID \n"
	if got := m.buf.Text(); got != want {
		t.Fatalf("after multicursor $ b 1 d:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestMeowMulticursorFindThingsAndOperators(t *testing.T) {
	src := "fn(\"aaa\") // c1\nfn(\"bbb\") // c2\nfn(\"ccc\") // c3\n"
	m, dir := newTestModel(t, map[string]string{"a.txt": src})
	m = openFile(t, m, dir, "a.txt")
	m.toggleMeowMode()

	// 3 cursors on lines 0, 1, 2 at col 0.
	m = press(t, m, "ctrl+alt+down", "ctrl+alt+down")

	// f " moves all 3 cursors right after the opening quote; ," selects inner quotes on every line!
	m = press(t, m, "f", "\"", ",", "\"")
	// Yank all 3 selections with y (keeps cursors active), then change all to "X".
	m = press(t, m, "y")
	if len(m.allCursors()) != 3 {
		t.Fatalf("expected y to preserve 3 cursors, got %d", len(m.allCursors()))
	}
	if got := m.localClip; got != "aaa\nbbb\nccc" {
		t.Fatalf("localClip after multicursor y = %q, want %q", got, "aaa\nbbb\nccc")
	}

	// Select inner quotes again and replace with "val".
	m = press(t, m, ",", "\"", "c")
	m = typeText(t, m, "val")
	m = press(t, m, "esc")
	want := "fn(\"val\") // c1\nfn(\"val\") // c2\nfn(\"val\") // c3\n"
	if got := m.buf.Text(); got != want {
		t.Fatalf("after multicursor ,\" c:\ngot:  %q\nwant: %q", got, want)
	}

	// Move to '/' via t / and delete to EOL on all 3 lines with D!
	m = press(t, m, "t", "/", "D")
	want = "fn(\"val\") \nfn(\"val\") \nfn(\"val\") \n"
	if got := m.buf.Text(); got != want {
		t.Fatalf("after multicursor t / D:\ngot:  %q\nwant: %q", got, want)
	}

	// Open a line below every cursor with o, type "// end", return to NORMAL.
	m = press(t, m, "o")
	m = typeText(t, m, "// end")
	m = press(t, m, "esc")
	want = "fn(\"val\") \n// end\nfn(\"val\") \n// end\nfn(\"val\") \n// end\n"
	if got := m.buf.Text(); got != want {
		t.Fatalf("after multicursor o:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestFileTreeHJKLAndFolderCollapseExpandInMeowMode(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"alpha/child1.go": "package alpha\n",
		"alpha/child2.go": "package alpha\n",
		"beta/sub.go":     "package beta\n",
		"root.txt":        "hello\n",
	})
	// Enable Meow mode and focus the file tree.
	m.toggleMeowMode()
	m.focus = focusTree
	m.treeSel = 0 // "alpha" dir (dirs sort before files)

	// j moves down to "beta", k moves back up to "alpha".
	m = press(t, m, "j")
	if got := m.tree.Visible()[m.treeSel].Name; got != "beta" {
		t.Fatalf("after j: selected %q, want beta", got)
	}
	m = press(t, m, "k")
	if got := m.tree.Visible()[m.treeSel].Name; got != "alpha" {
		t.Fatalf("after k: selected %q, want alpha", got)
	}

	// l expands "alpha", second l enters its first child ("child1.go").
	m = press(t, m, "l")
	vis := m.tree.Visible()
	if !vis[0].Expanded || vis[m.treeSel].Name != "alpha" {
		t.Fatalf("after first l: expanded=%v sel=%q", vis[0].Expanded, vis[m.treeSel].Name)
	}
	m = press(t, m, "l")
	if got := m.tree.Visible()[m.treeSel].Name; got != "child1.go" {
		t.Fatalf("after second l: selected %q, want child1.go", got)
	}

	// j moves to child2.go; h jumps to parent "alpha"; second h collapses "alpha".
	m = press(t, m, "j")
	if got := m.tree.Visible()[m.treeSel].Name; got != "child2.go" {
		t.Fatalf("after j inside folder: selected %q, want child2.go", got)
	}
	m = press(t, m, "h")
	if got := m.tree.Visible()[m.treeSel].Name; got != "alpha" || !m.tree.Visible()[m.treeSel].Expanded {
		t.Fatalf("after first h: sel=%q expanded=%v", m.tree.Visible()[m.treeSel].Name, m.tree.Visible()[m.treeSel].Expanded)
	}
	m = press(t, m, "h")
	if m.tree.Visible()[m.treeSel].Expanded {
		t.Fatal("after second h: expected alpha to collapse")
	}

	// Ctrl+N / Ctrl+P + Tab & Ctrl+F / Ctrl+B collapse/expand workflow.
	m = press(t, m, "ctrl+n") // beta
	if got := m.tree.Visible()[m.treeSel].Name; got != "beta" {
		t.Fatalf("after ctrl+n: selected %q, want beta", got)
	}
	m = press(t, m, "tab") // expand beta
	if !m.tree.Visible()[m.treeSel].Expanded {
		t.Fatal("expected Tab to expand beta")
	}
	m = press(t, m, "ctrl+f") // enter sub.go
	if got := m.tree.Visible()[m.treeSel].Name; got != "sub.go" {
		t.Fatalf("after ctrl+f on expanded dir: selected %q, want sub.go", got)
	}
	// Tab on a child file collapses its parent folder and moves selection to parent.
	m = press(t, m, "tab")
	if got := m.tree.Visible()[m.treeSel].Name; got != "beta" || m.tree.Visible()[m.treeSel].Expanded {
		t.Fatalf("after Tab on child file: sel=%q expanded=%v", got, m.tree.Visible()[m.treeSel].Expanded)
	}
	// Ctrl+F expands again, Ctrl+B collapses it.
	m = press(t, m, "ctrl+f")
	if !m.tree.Visible()[m.treeSel].Expanded {
		t.Fatal("expected ctrl+f to expand beta")
	}
	m = press(t, m, "ctrl+b")
	if m.tree.Visible()[m.treeSel].Expanded {
		t.Fatal("expected ctrl+b to collapse beta")
	}

	// G jumps to last entry (root.txt), l opens it in the editor!
	m = press(t, m, "G")
	if got := m.tree.Visible()[m.treeSel].Name; got != "root.txt" {
		t.Fatalf("after G: selected %q, want root.txt", got)
	}
	m = press(t, m, "l")
	if m.focus != focusEditor || m.buf == nil || m.buf.Path != filepath.Join(dir, "root.txt") {
		t.Fatalf("after l on file: focus=%v buf=%v", m.focus, m.buf)
	}

	// Return to tree, g jumps back to first entry ("alpha").
	m.focus = focusTree
	m = press(t, m, "g")
	if got := m.tree.Visible()[m.treeSel].Name; got != "alpha" {
		t.Fatalf("after g: selected %q, want alpha", got)
	}
}

func TestMeowDeleteSingleCharWithoutSelection(t *testing.T) {
	src := "abc\ndef\n"
	m, dir := newTestModel(t, map[string]string{"a.txt": src})
	m = openFile(t, m, dir, "a.txt")
	m.toggleMeowMode()

	// Without selection, d deletes the character under the cursor and yanks it.
	m = press(t, m, "d")
	if got := m.buf.Text(); got != "bc\ndef\n" {
		t.Fatalf("after first d without selection: text=%q, want %q", got, "bc\ndef\n")
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 0}) {
		t.Fatalf("after first d: cur=%+v, want {0 0}", m.cur)
	}
	if m.localClip != "a" {
		t.Fatalf("after first d: localClip=%q, want %q", m.localClip, "a")
	}

	// Pressing d again deletes the next char; each d is its own undo step.
	m = press(t, m, "d")
	if got := m.buf.Text(); got != "c\ndef\n" {
		t.Fatalf("after second d: text=%q, want %q", got, "c\ndef\n")
	}
	m = press(t, m, "u")
	if got := m.buf.Text(); got != "bc\ndef\n" {
		t.Fatalf("after u: text=%q, want %q", got, "bc\ndef\n")
	}

	// d at EOL deletes the newline (joining lines).
	m = press(t, m, "$", "d")
	if got := m.buf.Text(); got != "bcdef\n" {
		t.Fatalf("after $ d at EOL: text=%q, want %q", got, "bcdef\n")
	}

	// d at EOF is a clean no-op.
	m = press(t, m, "G", "d")
	if got := m.buf.Text(); got != "bcdef\n" {
		t.Fatalf("after G d at EOF: text=%q, want %q", got, "bcdef\n")
	}

	// Multi-cursor d without selection deletes char under every cursor and yanks all of them.
	m2, dir2 := newTestModel(t, map[string]string{"b.txt": "1foo\n2bar\n3baz\n"})
	m2 = openFile(t, m2, dir2, "b.txt")
	m2.toggleMeowMode()
	m2 = press(t, m2, "ctrl+alt+down", "ctrl+alt+down", "d")
	if got := m2.buf.Text(); got != "foo\nbar\nbaz\n" {
		t.Fatalf("after multicursor d without selection: text=%q, want %q", got, "foo\nbar\nbaz\n")
	}
	if m2.localClip != "1\n2\n3" {
		t.Fatalf("after multicursor d without selection: localClip=%q, want %q", m2.localClip, "1\n2\n3")
	}
}
