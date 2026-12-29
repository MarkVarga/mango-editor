package buffer

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAtomicSavePreservesModeAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "script.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	b.Insert(Pos{1, 0}, '#')
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "#!/bin/sh\n#echo hi\n" {
		t.Fatalf("saved content = %q", string(got))
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o100 == 0 {
			t.Fatalf("expected executable bit preserved, got %v", info.Mode().Perm())
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".mango-save-") {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}
	if st, err := b.CheckDisk(); err != nil || st != DiskUnchanged {
		t.Fatalf("after save: status=%v err=%v, want DiskUnchanged", st, err)
	}
}

func TestCheckDiskModifiedSameContentAndDeleted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	if err := os.WriteFile(path, []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	// Unchanged initially.
	if st, err := b.CheckDisk(); err != nil || st != DiskUnchanged {
		t.Fatalf("initial: status=%v err=%v", st, err)
	}

	// Same bytes with bumped mtime -> still DiskUnchanged (no false positive).
	future := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
	if st, err := b.CheckDisk(); err != nil || st != DiskUnchanged {
		t.Fatalf("touch only: status=%v err=%v, want DiskUnchanged", st, err)
	}

	// External modification with different content -> DiskModified.
	if err := os.WriteFile(path, []byte("package b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future2 := future.Add(5 * time.Second)
	_ = os.Chtimes(path, future2, future2)
	if st, err := b.CheckDisk(); err != nil || st != DiskModified {
		t.Fatalf("modified: status=%v err=%v, want DiskModified", st, err)
	}

	// Deleted on disk -> DiskDeleted.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if st, err := b.CheckDisk(); err != nil || st != DiskDeleted {
		t.Fatalf("deleted: status=%v err=%v, want DiskDeleted", st, err)
	}
}

func TestReloadUpdatesContentResetsDirtyAndRejectsInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	b.Insert(Pos{0, 0}, '!')
	vBefore := b.Version

	if err := os.WriteFile(path, []byte("new\nline2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.Reload(); err != nil {
		t.Fatal(err)
	}
	if b.Text() != "new\nline2" {
		t.Fatalf("text = %q, want %q", b.Text(), "new\nline2")
	}
	if b.Dirty {
		t.Fatal("expected clean buffer after Reload")
	}
	if b.Version <= vBefore {
		t.Fatalf("version did not advance: before=%d after=%d", vBefore, b.Version)
	}
	if _, ok := b.Undo(); ok {
		t.Fatal("undo history should be cleared after Reload")
	}
	if st, err := b.CheckDisk(); err != nil || st != DiskUnchanged {
		t.Fatalf("after reload: status=%v err=%v, want DiskUnchanged", st, err)
	}

	// Binary replacement on disk: Reload returns ErrBinary and preserves buffer.
	if err := os.WriteFile(path, []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.Reload(); !errors.Is(err, ErrBinary) {
		t.Fatalf("err = %v, want ErrBinary", err)
	}
	if b.Text() != "new\nline2" {
		t.Fatalf("buffer corrupted after failed Reload: %q", b.Text())
	}
}

func TestReloadUndoablePreservesUndoForDirtyEdits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("orig\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cur := b.Insert(Pos{0, 0}, 'X') // dirty: "Xorig\n"
	if !b.Dirty {
		t.Fatal("expected dirty buffer")
	}

	if err := os.WriteFile(path, []byte("from-ai\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := b.ReloadUndoable(cur)
	if err != nil || !changed {
		t.Fatalf("ReloadUndoable: changed=%v err=%v", changed, err)
	}
	if b.Text() != "from-ai\n" || b.Dirty {
		t.Fatalf("after ReloadUndoable: text=%q dirty=%v", b.Text(), b.Dirty)
	}
	if st, err := b.CheckDisk(); err != nil || st != DiskUnchanged {
		t.Fatalf("after ReloadUndoable: status=%v err=%v", st, err)
	}

	// Undo restores the user's unsaved edit and marks buffer dirty without making disk stale.
	pos, ok := b.Undo()
	if !ok {
		t.Fatal("expected Undo to restore unsaved edits")
	}
	if b.Text() != "Xorig\n" || !b.Dirty || pos != cur {
		t.Fatalf("after Undo: text=%q dirty=%v pos=%+v (want %+v)", b.Text(), b.Dirty, pos, cur)
	}
	if st, err := b.CheckDisk(); err != nil || st != DiskUnchanged {
		t.Fatalf("after Undo, CheckDisk should remain DiskUnchanged so auto-reload won't re-clobber: status=%v err=%v", st, err)
	}

	// Redo brings back the external file cleanly.
	if _, ok := b.Redo(); !ok {
		t.Fatal("expected Redo to re-apply reloaded content")
	}
	if b.Text() != "from-ai\n" || b.Dirty {
		t.Fatalf("after Redo: text=%q dirty=%v", b.Text(), b.Dirty)
	}
}
