package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseUnifiedDiffAndHunkPatch(t *testing.T) {
	raw := `diff --git a/app.go b/app.go
index 1111111..2222222 100644
--- a/app.go
+++ b/app.go
@@ -1,4 +1,5 @@ package main
 line1
-old2
+new2
+added3
 line4
@@ -20,3 +21,3 @@ func end()
 a
-b
+B
 c
`
	diffs := ParseUnifiedDiff(raw)
	if len(diffs) != 1 {
		t.Fatalf("len(diffs) = %d, want 1", len(diffs))
	}
	fd := diffs[0]
	if fd.Path != "app.go" {
		t.Fatalf("Path = %q, want app.go", fd.Path)
	}
	if len(fd.Hunks) != 2 {
		t.Fatalf("len(Hunks) = %d, want 2", len(fd.Hunks))
	}
	if fd.Hunks[0].NewStart != 1 || fd.Hunks[1].NewStart != 21 {
		t.Fatalf("hunk starts = (%d, %d), want (1, 21)", fd.Hunks[0].NewStart, fd.Hunks[1].NewStart)
	}
	patch := fd.HunkPatch(1)
	if !strings.Contains(patch, "diff --git a/app.go b/app.go") || !strings.Contains(patch, "@@ -20,3 +21,3 @@") || strings.Contains(patch, "old2") {
		t.Fatalf("unexpected HunkPatch(1):\n%s", patch)
	}
}

func TestGitOpsEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	ctx := context.Background()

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
	gitCmd("config", "user.name", "Test")
	gitCmd("config", "user.email", "test@example.com")

	// Create a file with two widely separated sections so we get 2 distinct hunks.
	orig := "top1\ntop2\n" + strings.Repeat("mid\n", 12) + "bot1\nbot2\n"
	fp := filepath.Join(dir, "demo.txt")
	if err := os.WriteFile(fp, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := StageFile(ctx, dir, "demo.txt"); err != nil {
		t.Fatalf("StageFile: %v", err)
	}
	if _, err := Commit(ctx, dir, "initial commit", false); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	// Modify both top and bottom -> 2 hunks.
	edited := "TOP1\ntop2\n" + strings.Repeat("mid\n", 12) + "bot1\nBOT2\n"
	if err := os.WriteFile(fp, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	fd, err := DiffFile(ctx, dir, "demo.txt", false)
	if err != nil {
		t.Fatalf("DiffFile: %v", err)
	}
	if len(fd.Hunks) != 2 {
		t.Fatalf("len(Hunks) = %d, want 2", len(fd.Hunks))
	}

	// Stage only hunk 0.
	if err := StageHunk(ctx, dir, fd, 0); err != nil {
		t.Fatalf("StageHunk(0): %v", err)
	}
	stagedFD, err := DiffFile(ctx, dir, "demo.txt", true)
	if err != nil || len(stagedFD.Hunks) != 1 {
		t.Fatalf("staged hunks = %d (err=%v), want 1", len(stagedFD.Hunks), err)
	}
	unstagedFD, err := DiffFile(ctx, dir, "demo.txt", false)
	if err != nil || len(unstagedFD.Hunks) != 1 {
		t.Fatalf("unstaged hunks = %d (err=%v), want 1", len(unstagedFD.Hunks), err)
	}

	// Unstage hunk 0.
	if err := UnstageHunk(ctx, dir, stagedFD, 0); err != nil {
		t.Fatalf("UnstageHunk(0): %v", err)
	}
	stagedFD, _ = DiffFile(ctx, dir, "demo.txt", true)
	if len(stagedFD.Hunks) != 0 {
		t.Fatalf("expected 0 staged hunks after UnstageHunk, got %d", len(stagedFD.Hunks))
	}

	// Discard hunk 1, then stage & commit hunk 0.
	fd, _ = DiffFile(ctx, dir, "demo.txt", false)
	if err := DiscardHunk(ctx, dir, fd, 1); err != nil {
		t.Fatalf("DiscardHunk(1): %v", err)
	}
	fd, _ = DiffFile(ctx, dir, "demo.txt", false)
	if len(fd.Hunks) != 1 {
		t.Fatalf("expected 1 hunk remaining after DiscardHunk, got %d", len(fd.Hunks))
	}
	if err := StageFile(ctx, dir, "demo.txt"); err != nil {
		t.Fatalf("StageFile: %v", err)
	}
	if _, err := Commit(ctx, dir, "update top", false); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	commits, err := RecentCommits(ctx, dir, 10)
	if err != nil || len(commits) != 2 || commits[0].Subject != "update top" {
		t.Fatalf("RecentCommits = %+v (err=%v)", commits, err)
	}

	// Branches: create and switch back.
	if _, err := CreateBranch(ctx, dir, "feat/test"); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	branches, err := Branches(ctx, dir)
	if err != nil || len(branches) != 2 {
		t.Fatalf("Branches = %+v (err=%v)", branches, err)
	}
	if _, err := CheckoutBranch(ctx, dir, "main"); err != nil {
		t.Fatalf("CheckoutBranch(main): %v", err)
	}
}

func TestLineLevelStageUnstageAndDiscard(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
	ctx := context.Background()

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
	gitCmd("config", "user.name", "Test")
	gitCmd("config", "user.email", "test@example.com")

	fp := filepath.Join(dir, "lines.txt")
	if err := os.WriteFile(fp, []byte("a\nb\nc\nd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := StageFile(ctx, dir, "lines.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, "init", false); err != nil {
		t.Fatal(err)
	}

	// Add 3 lines in one hunk: +x1, +x2, +x3.
	if err := os.WriteFile(fp, []byte("a\nb\nx1\nx2\nx3\nc\nd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fd, err := DiffFile(ctx, dir, "lines.txt", false)
	if err != nil || len(fd.Hunks) != 1 {
		t.Fatalf("DiffFile = %d hunks (err=%v)", len(fd.Hunks), err)
	}

	// Find indices of +x1 and +x3 in hunk 0.
	sel := map[int]bool{}
	for i, l := range fd.Hunks[0].Lines {
		if l == "+x1" || l == "+x3" {
			sel[i] = true
		}
	}
	if err := StageLines(ctx, dir, fd, 0, sel); err != nil {
		t.Fatalf("StageLines(+x1,+x3): %v", err)
	}

	stagedFD, err := DiffFile(ctx, dir, "lines.txt", true)
	if err != nil || len(stagedFD.Hunks) != 1 {
		t.Fatalf("staged DiffFile = %d hunks (err=%v)", len(stagedFD.Hunks), err)
	}
	stagedPatch := strings.Join(stagedFD.Hunks[0].Lines, "\n")
	if !strings.Contains(stagedPatch, "+x1") || !strings.Contains(stagedPatch, "+x3") || strings.Contains(stagedPatch, "+x2") {
		t.Fatalf("unexpected staged lines:\n%s", stagedPatch)
	}

	// Unstage just +x3.
	unSel := map[int]bool{}
	for i, l := range stagedFD.Hunks[0].Lines {
		if l == "+x3" {
			unSel[i] = true
		}
	}
	if err := UnstageLines(ctx, dir, stagedFD, 0, unSel); err != nil {
		t.Fatalf("UnstageLines(+x3): %v", err)
	}
	stagedFD, _ = DiffFile(ctx, dir, "lines.txt", true)
	stagedPatch = strings.Join(stagedFD.Hunks[0].Lines, "\n")
	if !strings.Contains(stagedPatch, "+x1") || strings.Contains(stagedPatch, "+x3") {
		t.Fatalf("expected only +x1 staged after UnstageLines, got:\n%s", stagedPatch)
	}

	// Discard just +x2 from unstaged diff.
	unstagedFD, _ := DiffFile(ctx, dir, "lines.txt", false)
	disSel := map[int]bool{}
	for i, l := range unstagedFD.Hunks[0].Lines {
		if l == "+x2" {
			disSel[i] = true
		}
	}
	if err := DiscardLines(ctx, dir, unstagedFD, 0, disSel); err != nil {
		t.Fatalf("DiscardLines(+x2): %v", err)
	}
	data, _ := os.ReadFile(fp)
	if strings.Contains(string(data), "x2") || !strings.Contains(string(data), "x3") {
		t.Fatalf("unexpected file after DiscardLines(+x2):\n%s", string(data))
	}
}
