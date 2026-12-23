package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initBlameStashTestRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@mango.dev")
	runGit("config", "user.name", "Test User")
	return dir
}

func TestBlameLineAndStashLifecycle(t *testing.T) {
	dir := initBlameStashTestRepo(t)
	ctx := context.Background()

	f := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(f, []byte("line one\nline two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := StageFile(ctx, dir, "hello.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, "initial commit", false); err != nil {
		t.Fatal(err)
	}

	// Blame line 1 should return the committed author and summary.
	bl, err := BlameLine(ctx, dir, f, 1)
	if err != nil {
		t.Fatalf("BlameLine: %v", err)
	}
	if bl.Uncommitted || bl.Summary != "initial commit" || bl.Author == "" {
		t.Fatalf("unexpected BlameInfo: %+v", bl)
	}
	if !strings.Contains(bl.Label(), "initial commit") {
		t.Fatalf("BlameInfo.Label() = %q", bl.Label())
	}

	// Modify hello.txt, stash it, verify clean working tree, list, apply, drop, push & pop.
	if err := os.WriteFile(f, []byte("line one\nchanged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := StashPush(ctx, dir, "wip test", true); err != nil {
		t.Fatalf("StashPush: %v", err)
	}
	entries, err := StashList(ctx, dir)
	if err != nil || len(entries) != 1 || !strings.Contains(entries[0].Message, "wip test") {
		t.Fatalf("StashList = %+v, err=%v", entries, err)
	}
	got, _ := os.ReadFile(f)
	if strings.ReplaceAll(string(got), "\r\n", "\n") != "line one\nline two\n" {
		t.Fatalf("file after stash = %q", string(got))
	}

	if _, err := StashApply(ctx, dir, entries[0].Ref); err != nil {
		t.Fatalf("StashApply: %v", err)
	}
	got, _ = os.ReadFile(f)
	if strings.ReplaceAll(string(got), "\r\n", "\n") != "line one\nchanged\n" {
		t.Fatalf("file after apply = %q", string(got))
	}

	if _, err := StashDrop(ctx, dir, entries[0].Ref); err != nil {
		t.Fatalf("StashDrop: %v", err)
	}
	entries, _ = StashList(ctx, dir)
	if len(entries) != 0 {
		t.Fatalf("expected 0 stashes after drop, got %d", len(entries))
	}

	// Push again and pop.
	if _, err := StashPush(ctx, dir, "second", false); err != nil {
		t.Fatalf("second StashPush: %v", err)
	}
	entries, _ = StashList(ctx, dir)
	if _, err := StashPop(ctx, dir, entries[0].Ref); err != nil {
		t.Fatalf("StashPop: %v", err)
	}
	entries, _ = StashList(ctx, dir)
	if len(entries) != 0 {
		t.Fatalf("expected 0 stashes after pop, got %d", len(entries))
	}
}
