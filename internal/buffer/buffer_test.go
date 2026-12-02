package buffer

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInsertAndText(t *testing.T) {
	b := New("x.txt")
	p := b.Insert(Pos{0, 0}, 'h')
	b.Insert(p, 'i')
	if got := b.Text(); got != "hi" {
		t.Fatalf("Text() = %q, want %q", got, "hi")
	}
	if !b.Dirty {
		t.Fatal("expected Dirty")
	}
	if b.Version != 2 {
		t.Fatalf("Version = %d, want 2", b.Version)
	}
}

func lines(b *Buffer) []string {
	var out []string
	for i := 0; i < b.LineCount(); i++ {
		out = append(out, string(b.Line(i)))
	}
	return out
}

func fromString(s string) *Buffer {
	b := New("x.txt")
	p := Pos{}
	for _, r := range s {
		if r == '\n' {
			p = b.InsertNewline(p)
		} else {
			p = b.Insert(p, r)
		}
	}
	return b
}

func TestNewlineSplitsLine(t *testing.T) {
	b := fromString("abc")
	p := b.InsertNewline(Pos{0, 1})
	if p != (Pos{1, 0}) {
		t.Fatalf("pos = %v", p)
	}
	if got := lines(b); len(got) != 2 || got[0] != "a" || got[1] != "bc" {
		t.Fatalf("lines = %q", got)
	}
}

func TestBackspaceJoinsLines(t *testing.T) {
	b := fromString("a\nbc")
	p := b.Backspace(Pos{1, 0})
	if p != (Pos{0, 1}) || b.Text() != "abc" {
		t.Fatalf("pos=%v text=%q", p, b.Text())
	}
	if p := b.Backspace(Pos{0, 0}); p != (Pos{0, 0}) || b.Text() != "abc" {
		t.Fatalf("backspace at origin: pos=%v text=%q", p, b.Text())
	}
}

func TestDeleteForwardJoinsAtEOL(t *testing.T) {
	b := fromString("a\nb")
	b.DeleteForward(Pos{0, 1})
	if b.Text() != "ab" {
		t.Fatalf("text=%q", b.Text())
	}
}

func TestClamp(t *testing.T) {
	b := fromString("a\nbcd")
	if p := b.Clamp(Pos{99, 99}); p != (Pos{1, 3}) {
		t.Fatalf("clamp = %v", p)
	}
	if p := b.Clamp(Pos{-1, -1}); p != (Pos{0, 0}) {
		t.Fatalf("clamp neg = %v", p)
	}
}

func roundTrip(t *testing.T, content string) *Buffer {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != content {
		t.Fatalf("saved %q, want %q", got, content)
	}
	return b
}

func TestLoadSaveKeepsCRLF(t *testing.T) {
	b := roundTrip(t, "a\r\nb\r\n")
	if string(b.Line(0)) != "a" {
		t.Fatalf("line 0 = %q", string(b.Line(0)))
	}
	if b.LineCount() != 3 {
		t.Fatalf("LineCount = %d", b.LineCount())
	}
}

func TestLoadSaveLF(t *testing.T) {
	roundTrip(t, "a\nb")
}

func TestLoadBinary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bin.dat")
	os.WriteFile(path, []byte("\x00abc"), 0o644)
	if _, err := Load(path); !errors.Is(err, ErrBinary) {
		t.Fatalf("err = %v, want ErrBinary", err)
	}
}

func TestMultibyteRunes(t *testing.T) {
	b := New("x")
	p := b.Insert(Pos{}, 'ő')
	b.Insert(p, '😀')
	if n := len(b.Line(0)); n != 2 {
		t.Fatalf("runes = %d", n)
	}
}

func TestSaveClearsDirty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "n.txt")
	b := New(path)
	b.Insert(Pos{}, 'x')
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if b.Dirty {
		t.Fatal("still dirty")
	}
}

func TestLoadRefusesInvalidUTF8(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.txt")
	os.WriteFile(path, []byte("\xf5r\xfclt\n"), 0o644) // "őrült" in Windows-1250
	if _, err := Load(path); !errors.Is(err, ErrNotUTF8) {
		t.Fatalf("err = %v, want ErrNotUTF8", err)
	}
}

func TestWordRight(t *testing.T) {
	cases := []struct {
		text     string
		from, to Pos
	}{
		{"foo bar", Pos{0, 0}, Pos{0, 3}},
		{"foo bar", Pos{0, 3}, Pos{0, 7}},
		{"foo.bar(x)", Pos{0, 3}, Pos{0, 4}}, // punctuation is its own stop
		{"foo.bar(x)", Pos{0, 4}, Pos{0, 7}},
		{"őrült szó", Pos{0, 0}, Pos{0, 5}}, // accented letters are word characters
		{"snake_case x", Pos{0, 0}, Pos{0, 10}},
		{"a\nb", Pos{0, 1}, Pos{1, 0}}, // end of line -> next line
		{"a", Pos{0, 1}, Pos{0, 1}},    // end of buffer stays
	}
	for _, c := range cases {
		if got := fromString(c.text).WordRight(c.from); got != c.to {
			t.Errorf("WordRight(%q, %v) = %v, want %v", c.text, c.from, got, c.to)
		}
	}
}

func TestWordLeft(t *testing.T) {
	cases := []struct {
		text     string
		from, to Pos
	}{
		{"foo bar", Pos{0, 7}, Pos{0, 4}},
		{"foo bar", Pos{0, 4}, Pos{0, 0}},
		{"foo.bar(x)", Pos{0, 7}, Pos{0, 4}},
		{"foo.bar(x)", Pos{0, 4}, Pos{0, 3}},
		{"x   ", Pos{0, 4}, Pos{0, 0}}, // trailing spaces skipped
		{"a\nb", Pos{1, 0}, Pos{0, 1}}, // start of line -> previous line end
		{"a", Pos{0, 0}, Pos{0, 0}},    // start of buffer stays
	}
	for _, c := range cases {
		if got := fromString(c.text).WordLeft(c.from); got != c.to {
			t.Errorf("WordLeft(%q, %v) = %v, want %v", c.text, c.from, got, c.to)
		}
	}
}
