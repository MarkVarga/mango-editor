package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParsePorcelainV2Z(t *testing.T) {
	raw := []byte(
		"# branch.oid 1234567890abcdef1234567890abcdef12345678\x00" +
			"# branch.head feat/git-awareness\x00" +
			"# branch.upstream origin/feat/git-awareness\x00" +
			"# branch.ab +2 -1\x00" +
			"1 .M N... 100644 100644 100644 aaa bbb internal/ui/app.go\x00" +
			"1 A. N... 000000 100644 100644 000 ccc internal/git/repo.go\x00" +
			"2 R. N... 100644 100644 100644 aaa bbb R100 docs/NEW.md\x00docs/OLD.md\x00" +
			"u UU N... 100644 100644 100644 100644 a b c conflict.txt\x00" +
			"? scratch/notes.txt\x00" +
			"! node_modules/\x00" +
			"! dist/app.js\x00",
	)

	st := ParsePorcelainV2Z(raw)
	if st.Branch != "feat/git-awareness" {
		t.Fatalf("Branch = %q, want feat/git-awareness", st.Branch)
	}
	if st.OID != "1234567" {
		t.Fatalf("OID = %q, want 1234567", st.OID)
	}
	if st.Upstream != "origin/feat/git-awareness" || st.Ahead != 2 || st.Behind != 1 {
		t.Fatalf("upstream/ab = %q +%d -%d, want origin/feat/git-awareness +2 -1", st.Upstream, st.Ahead, st.Behind)
	}
	if st.Detached {
		t.Fatalf("Detached = true, want false")
	}

	checkBadge := func(p, wantBadge string, wantState FileState) {
		t.Helper()
		fs, ok := st.Files[p]
		if !ok {
			t.Fatalf("missing file %q in Files", p)
		}
		b, s := fs.Badge()
		if b != wantBadge || s != wantState {
			t.Fatalf("file %q: badge=(%q,%v), want (%q,%v)", p, b, s, wantBadge, wantState)
		}
	}
	checkBadge("internal/ui/app.go", "M", StateModified)
	checkBadge("internal/git/repo.go", "A", StateAdded)
	checkBadge("docs/NEW.md", "R", StateRenamed)
	checkBadge("conflict.txt", "U", StateConflict)
	checkBadge("scratch/notes.txt", "?", StateUntracked)

	if st.Files["docs/NEW.md"].OrigPath != "docs/OLD.md" {
		t.Fatalf("rename OrigPath = %q, want docs/OLD.md", st.Files["docs/NEW.md"].OrigPath)
	}
	// Directory rollup: internal has both Modified (ui) and Added (git); Modified wins.
	if st.DirState["internal"] != StateModified {
		t.Fatalf("DirState[internal] = %v, want StateModified", st.DirState["internal"])
	}
	if st.DirState["internal/git"] != StateAdded {
		t.Fatalf("DirState[internal/git] = %v, want StateAdded", st.DirState["internal/git"])
	}
	if st.DirState["scratch"] != StateUntracked {
		t.Fatalf("DirState[scratch] = %v, want StateUntracked", st.DirState["scratch"])
	}
	if !st.IsIgnored("node_modules") || !st.IsIgnored("node_modules/pkg/index.js") {
		t.Fatalf("expected node_modules and its children to be ignored")
	}
	if !st.IsIgnored("dist/app.js") || st.IsIgnored("internal/ui/app.go") {
		t.Fatalf("unexpected IsIgnored result")
	}
}

func TestParsePorcelainV2ZDetached(t *testing.T) {
	raw := []byte("# branch.oid abcdef1234567890\x00# branch.head (detached)\x00")
	st := ParsePorcelainV2Z(raw)
	if !st.Detached || st.Branch != "abcdef1" {
		t.Fatalf("detached = %v, branch = %q, want true, abcdef1", st.Detached, st.Branch)
	}
}

func TestComputeGutter(t *testing.T) {
	t.Run("unchanged", func(t *testing.T) {
		lines := []string{"a", "b", "c"}
		if got := ComputeGutter(lines, lines); got != nil {
			t.Fatalf("got %v, want nil", got)
		}
	})

	t.Run("pure insertion", func(t *testing.T) {
		head := []string{"a", "d"}
		cur := []string{"a", "b", "c", "d"}
		got := ComputeGutter(head, cur)
		if len(got) != 2 || got[1] != LineAdded || got[2] != LineAdded {
			t.Fatalf("got %v, want lines 1,2 LineAdded", got)
		}
	})

	t.Run("pure deletion middle", func(t *testing.T) {
		head := []string{"a", "b", "c", "d"}
		cur := []string{"a", "d"}
		got := ComputeGutter(head, cur)
		if len(got) != 1 || got[1] != LineDeleted {
			t.Fatalf("got %v, want line 1 LineDeleted", got)
		}
	})

	t.Run("pure deletion at EOF", func(t *testing.T) {
		head := []string{"a", "b", "c"}
		cur := []string{"a", "b"}
		got := ComputeGutter(head, cur)
		if len(got) != 1 || got[1] != LineDeleted {
			t.Fatalf("got %v, want line 1 LineDeleted", got)
		}
	})

	t.Run("modify and add", func(t *testing.T) {
		head := []string{"a", "old", "z"}
		cur := []string{"a", "new1", "new2", "z"}
		got := ComputeGutter(head, cur)
		if len(got) != 2 || got[1] != LineModified || got[2] != LineAdded {
			t.Fatalf("got %v, want 1=Modified, 2=Added", got)
		}
	})

	t.Run("split lines CRLF", func(t *testing.T) {
		got := SplitLines("one\r\ntwo\r\n")
		if len(got) != 2 || got[0] != "one" || got[1] != "two" {
			t.Fatalf("SplitLines = %#v, want [one two]", got)
		}
	})
}

func TestRealGitRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	ctx := context.Background()

	// Not a repo yet.
	if _, err := DetectRoot(ctx, dir); err == nil {
		t.Fatalf("expected ErrNotRepo for non-git dir")
	}

	gitCmd := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}

	gitCmd("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd("add", "hello.txt")
	gitCmd("commit", "-m", "initial")

	root, err := DetectRoot(ctx, dir)
	if err != nil {
		t.Fatalf("DetectRoot: %v", err)
	}
	// Resolve symlinks on both sides for macOS/Termux /tmp comparison.
	evalDir, _ := filepath.EvalSymlinks(dir)
	evalRoot, _ := filepath.EvalSymlinks(root)
	if evalDir != evalRoot {
		t.Fatalf("DetectRoot = %q, want %q", evalRoot, evalDir)
	}

	// Modify hello.txt and add an untracked file.
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("line1\nchanged\nadded\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("untracked\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := Status(ctx, root)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.Branch != "main" {
		t.Fatalf("Branch = %q, want main", st.Branch)
	}
	if b, _ := st.Files["hello.txt"].Badge(); b != "M" {
		t.Fatalf("hello.txt badge = %q, want M", b)
	}
	if b, _ := st.Files["new.txt"].Badge(); b != "?" {
		t.Fatalf("new.txt badge = %q, want ?", b)
	}

	headText, ok, err := HeadFile(ctx, root, "hello.txt")
	if err != nil || !ok {
		t.Fatalf("HeadFile(hello.txt) = %q, %v, %v", headText, ok, err)
	}
	gutter := ComputeGutter(SplitLines(headText), []string{"line1", "changed", "added"})
	if gutter[1] != LineModified || gutter[2] != LineAdded {
		t.Fatalf("gutter = %v, want 1=Modified, 2=Added", gutter)
	}
	if _, ok, _ := HeadFile(ctx, root, "new.txt"); ok {
		t.Fatalf("expected untracked new.txt to return ok=false")
	}
}
