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

func makeSymlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable on Windows: %v", err)
		}
		t.Fatal(err)
	}
}

func TestSaveThroughSymlinkPreservesLinkAndUpdatesTarget(t *testing.T) {
	root := t.TempDir()
	targetDir := filepath.Join(root, "real")
	linkDir := filepath.Join(root, "links")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}

	targetPath := filepath.Join(targetDir, "target.txt")
	if err := os.WriteFile(targetPath, []byte("hello\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Cross-directory relative symlink, plus a chained symlink pointing to it.
	relTarget := filepath.Join("..", "real", "target.txt")
	linkPath := filepath.Join(linkDir, "link.txt")
	makeSymlinkOrSkip(t, relTarget, linkPath)

	chainPath := filepath.Join(linkDir, "chain.txt")
	makeSymlinkOrSkip(t, "link.txt", chainPath)

	for _, tc := range []struct {
		name     string
		openPath string
		wantDest string
		insert   rune
		wantText string
	}{
		{
			name:     "direct relative symlink",
			openPath: linkPath,
			wantDest: relTarget,
			insert:   'A',
			wantText: "Ahello\n",
		},
		{
			name:     "chained symlink",
			openPath: chainPath,
			wantDest: "link.txt",
			insert:   'B',
			wantText: "BAhello\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := Load(tc.openPath)
			if err != nil {
				t.Fatal(err)
			}
			b.Insert(Pos{0, 0}, tc.insert)
			if err := b.Save(); err != nil {
				t.Fatal(err)
			}

			// Symlink must still be a symlink pointing to its original destination.
			linfo, err := os.Lstat(tc.openPath)
			if err != nil {
				t.Fatal(err)
			}
			if linfo.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("%s was replaced with a regular file", tc.openPath)
			}
			dest, err := os.Readlink(tc.openPath)
			if err != nil {
				t.Fatal(err)
			}
			if dest != tc.wantDest {
				t.Fatalf("symlink target = %q, want %q", dest, tc.wantDest)
			}

			// Target file must have the updated content and preserved permissions.
			got, err := os.ReadFile(targetPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.wantText {
				t.Fatalf("target content = %q, want %q", string(got), tc.wantText)
			}
			if runtime.GOOS != "windows" {
				info, err := os.Stat(targetPath)
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm()&0o100 == 0 {
					t.Fatalf("expected executable bit preserved on target, got %v", info.Mode().Perm())
				}
			}

			// No leftover temp files in either directory.
			for _, d := range []string{targetDir, linkDir} {
				entries, err := os.ReadDir(d)
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range entries {
					if strings.HasPrefix(e.Name(), ".mango-save-") {
						t.Fatalf("leftover temp file in %s: %s", d, e.Name())
					}
				}
			}

			// Disk tracking remains clean right after save.
			if st, err := b.CheckDisk(); err != nil || st != DiskUnchanged {
				t.Fatalf("after save: status=%v err=%v, want DiskUnchanged", st, err)
			}
		})
	}
}

func TestSaveThroughDanglingSymlinkRecreatesTarget(t *testing.T) {
	dir := t.TempDir()
	targetPath := filepath.Join(dir, "target.txt")
	linkPath := filepath.Join(dir, "link.txt")
	if err := os.WriteFile(targetPath, []byte("orig\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	makeSymlinkOrSkip(t, "target.txt", linkPath)

	b, err := Load(linkPath)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the target being deleted externally while the buffer is open.
	if err := os.Remove(targetPath); err != nil {
		t.Fatal(err)
	}
	b.Insert(Pos{0, 0}, '!')
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}

	linfo, err := os.Lstat(linkPath)
	if err != nil {
		t.Fatal(err)
	}
	if linfo.Mode()&os.ModeSymlink == 0 {
		t.Fatal("dangling symlink was replaced with a regular file")
	}
	got, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "!orig\n" {
		t.Fatalf("recreated target content = %q, want %q", string(got), "!orig\n")
	}
	if st, err := b.CheckDisk(); err != nil || st != DiskUnchanged {
		t.Fatalf("after save: status=%v err=%v, want DiskUnchanged", st, err)
	}
}

func TestSaveThroughSymlinkLoopReturnsErrorWithoutClobbering(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	bPath := filepath.Join(dir, "b")
	makeSymlinkOrSkip(t, "b", a)
	makeSymlinkOrSkip(t, "a", bPath)

	buf := New(a)
	buf.Insert(Pos{0, 0}, 'x')
	if err := buf.Save(); err == nil {
		t.Fatal("expected error saving through symlink loop")
	}
	linfo, err := os.Lstat(a)
	if err != nil {
		t.Fatal(err)
	}
	if linfo.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink loop entry was overwritten")
	}
}
