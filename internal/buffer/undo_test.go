package buffer

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// typeText types s at p the way the editor does (one edit per character).
func typeText(b *Buffer, p Pos, s string) Pos {
	for _, r := range s {
		if r == '\n' {
			p = b.InsertNewline(p)
		} else {
			p = b.Insert(p, r)
		}
	}
	return p
}

func mustUndo(t *testing.T, b *Buffer, want string, wantPos Pos) {
	t.Helper()
	p, ok := b.Undo()
	if !ok || b.Text() != want || p != wantPos {
		t.Fatalf("Undo: ok=%v text=%q pos=%v, want %q %v", ok, b.Text(), p, want, wantPos)
	}
}

func mustRedo(t *testing.T, b *Buffer, want string, wantPos Pos) {
	t.Helper()
	p, ok := b.Redo()
	if !ok || b.Text() != want || p != wantPos {
		t.Fatalf("Redo: ok=%v text=%q pos=%v, want %q %v", ok, b.Text(), p, want, wantPos)
	}
}

func TestUndoTypingWordByWord(t *testing.T) {
	b := New("x")
	typeText(b, Pos{}, "hello world")
	mustUndo(t, b, "hello ", Pos{0, 6})
	mustUndo(t, b, "", Pos{0, 0})
	if _, ok := b.Undo(); ok {
		t.Fatal("undo past the beginning")
	}
	mustRedo(t, b, "hello ", Pos{0, 6})
	mustRedo(t, b, "hello world", Pos{0, 11})
	if _, ok := b.Redo(); ok {
		t.Fatal("redo past the end")
	}
}

func TestUndoNewlineIsOwnStep(t *testing.T) {
	b := New("x")
	typeText(b, Pos{}, "ab\ncd")
	mustUndo(t, b, "ab\n", Pos{1, 0})
	mustUndo(t, b, "ab", Pos{0, 2})
	mustUndo(t, b, "", Pos{0, 0})
}

func TestUndoBackspaceRunIsOneStep(t *testing.T) {
	b := fromString("abc\ndef")
	b.BreakUndoGroup()
	p := Pos{1, 3}
	for i := 0; i < 5; i++ { // "def", the line break, "c"
		p = b.Backspace(p)
	}
	if b.Text() != "ab" {
		t.Fatalf("text = %q", b.Text())
	}
	mustUndo(t, b, "abc\ndef", Pos{1, 3})
}

func TestUndoDeleteForwardRunIsOneStep(t *testing.T) {
	b := fromString("abc")
	b.BreakUndoGroup()
	for i := 0; i < 2; i++ {
		b.DeleteForward(Pos{0, 0})
	}
	mustUndo(t, b, "abc", Pos{0, 0})
}

func TestBreakUndoGroupSplitsTyping(t *testing.T) {
	b := New("x")
	p := typeText(b, Pos{}, "ab")
	b.BreakUndoGroup() // e.g. the cursor moved
	typeText(b, p, "cd")
	mustUndo(t, b, "ab", Pos{0, 2})
}

func TestAtomicIsOneStep(t *testing.T) {
	b := fromString("x")
	b.BreakUndoGroup()
	b.Atomic(func() { typeText(b, Pos{0, 1}, " one\ntwo three\n") })
	b.Atomic(func() { typeText(b, Pos{2, 0}, "z") })
	mustUndo(t, b, "x one\ntwo three\n", Pos{2, 0})
	mustUndo(t, b, "x", Pos{0, 1})
	mustRedo(t, b, "x one\ntwo three\n", Pos{2, 0})
}

func TestNewEditClearsRedo(t *testing.T) {
	b := New("x")
	typeText(b, Pos{}, "ab")
	b.Undo()
	typeText(b, Pos{}, "z")
	if _, ok := b.Redo(); ok {
		t.Fatal("redo after a new edit")
	}
}

func TestUndoTracksSavedState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.txt")
	os.WriteFile(path, []byte("ab"), 0o644)
	b, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p := typeText(b, Pos{0, 2}, "c")
	if !b.Dirty {
		t.Fatal("dirty after typing")
	}
	b.Undo()
	if b.Dirty {
		t.Fatal("undo back to the file content should be clean")
	}
	b.Redo()
	if !b.Dirty {
		t.Fatal("redo should be dirty again")
	}
	b.Save()
	typeText(b, p, "d") // must not merge into the saved "c" step
	mustUndo(t, b, "abc", Pos{0, 3})
	if b.Dirty {
		t.Fatal("undo back to the saved state should be clean")
	}
}

func TestUndoBumpsVersion(t *testing.T) {
	b := New("x")
	typeText(b, Pos{}, "a")
	v := b.Version
	b.Undo()
	if b.Version <= v {
		t.Fatalf("version %d after undo, was %d", b.Version, v)
	}
	b.Redo()
	if b.Version <= v+1 {
		t.Fatal("version did not move on redo")
	}
}

func TestUndoRandomEditsRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	path := filepath.Join(t.TempDir(), "f.txt")
	os.WriteFile(path, []byte("start\nőrült 😀\n\tend"), 0o644)
	b, err := Load(path) // loaded text has no history to undo
	if err != nil {
		t.Fatal(err)
	}
	original := b.Text()
	p := Pos{}
	for i := 0; i < 2000; i++ {
		switch rng.Intn(6) {
		case 0:
			p = b.Insert(p, []rune("ab ő😀\t")[rng.Intn(6)])
		case 1:
			p = b.InsertNewline(p)
		case 2:
			p = b.Backspace(p)
		case 3:
			b.DeleteForward(p)
		case 4:
			p = b.Clamp(Pos{rng.Intn(b.LineCount()), rng.Intn(10)})
			b.BreakUndoGroup()
		case 5:
			b.Atomic(func() { p = typeText(b, p, "x\ny") })
		}
	}
	final := b.Text()
	for {
		if _, ok := b.Undo(); !ok {
			break
		}
	}
	if b.Text() != original {
		t.Fatalf("undo all: %q, want %q", b.Text(), original)
	}
	for {
		if _, ok := b.Redo(); !ok {
			break
		}
	}
	if b.Text() != final {
		t.Fatal("redo all did not restore the final text")
	}
}

func TestTextRange(t *testing.T) {
	b := fromString("aőb\ncd😀\nef")
	if got := b.TextRange(Pos{0, 1}, Pos{2, 1}); got != "őb\ncd😀\ne" {
		t.Fatalf("TextRange = %q", got)
	}
	if got := b.TextRange(Pos{2, 1}, Pos{0, 1}); got != "őb\ncd😀\ne" {
		t.Fatalf("reversed TextRange = %q", got)
	}
	if got := b.TextRange(Pos{1, 1}, Pos{1, 1}); got != "" {
		t.Fatalf("empty TextRange = %q", got)
	}
}

func TestDeleteRangeIsUndoable(t *testing.T) {
	b := fromString("abc\ndef\nghi")
	b.BreakUndoGroup()
	if p := b.DeleteRange(Pos{2, 1}, Pos{0, 1}); p != (Pos{0, 1}) { // either order
		t.Fatalf("DeleteRange returned %v", p)
	}
	if b.Text() != "ahi" {
		t.Fatalf("text = %q", b.Text())
	}
	mustUndo(t, b, "abc\ndef\nghi", Pos{2, 1})
}

func TestIncrementalChangesReplayAndReloadReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inc.txt")
	if err := os.WriteFile(path, []byte("a😀b\nsecond"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	v0 := b.Version
	// Insert 'X' after "a😀" (rune col 2 -> UTF-16 col 3 because 😀 is 2 UTF-16 units).
	b.Insert(Pos{0, 2}, 'X')
	deltas, ok := b.ChangesSince(v0)
	if !ok || len(deltas) != 1 {
		t.Fatalf("ChangesSince(%d) = (%+v, %v), want 1 delta", v0, deltas, ok)
	}
	if deltas[0].StartLine != 0 || deltas[0].StartUTF16 != 3 || deltas[0].EndUTF16 != 3 || deltas[0].Text != "X" {
		t.Fatalf("unexpected delta = %+v, want StartUTF16=3 Text=X", deltas[0])
	}
	// Reload resets incremental history so older versions fall back to full sync.
	v1 := b.Version
	if err := b.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.ChangesSince(v1); ok {
		t.Fatal("expected ChangesSince before Reload to return ok=false")
	}
	vReload := b.Version
	b.Insert(Pos{0, 0}, 'Z')
	deltas, ok = b.ChangesSince(vReload)
	if !ok || len(deltas) != 1 || deltas[0].Text != "Z" {
		t.Fatalf("post-reload ChangesSince = (%+v, %v), want 1 delta 'Z'", deltas, ok)
	}
}

func TestUndoHistoryBounded(t *testing.T) {
	b := New("bounded.txt")
	p := Pos{}
	for i := 0; i < maxUndoGroups+50; i++ {
		b.BreakUndoGroup()
		p = b.Insert(p, 'a')
	}
	if len(b.hist.groups) != maxUndoGroups {
		t.Fatalf("len(groups) = %d, want %d", len(b.hist.groups), maxUndoGroups)
	}
	if _, ok := b.Undo(); !ok {
		t.Fatal("Undo failed on capped history")
	}
}
