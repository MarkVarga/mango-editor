package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"mango-editor/internal/git"
)

func TestGitStatusBarAndTreeBadges(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "pkg")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "util.go"), []byte("package pkg\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.width, m.height = 100, 24
	m.gitSeq = 1

	// Stale seq must be ignored.
	m.applyGitStatus(gitStatusMsg{
		seq: 0,
		ok:  true,
		root: dir,
		status: git.RepoStatus{
			Branch: "stale-branch",
		},
	})
	if m.gitStatus.Branch != "" {
		t.Fatalf("stale gitStatusMsg was applied: %q", m.gitStatus.Branch)
	}

	// Current seq populates status bar branch + ahead/behind and tree badges.
	m.applyGitStatus(gitStatusMsg{
		seq:  1,
		ok:   true,
		root: dir,
		status: git.RepoStatus{
			Root:   dir,
			Branch: "feat/git",
			OID:    "abc1234",
			Ahead:  2,
			Behind: 1,
			Files: map[string]git.FileStatus{
				"main.go":     {Path: "main.go", Index: '.', Worktree: 'M'},
				"pkg/util.go": {Path: "pkg/util.go", Index: '?', Worktree: '?'},
			},
			DirState: map[string]git.FileState{
				"pkg": git.StateUntracked,
			},
		},
	})

	statusLine := ansi.Strip(m.renderStatus())
	if !strings.Contains(statusLine, "⎇ feat/git ↑2 ↓1") {
		t.Fatalf("status bar missing branch/ab: %q", statusLine)
	}

	treeLines := m.renderTree(10)
	foundFileBadge := false
	foundDirDot := false
	for _, raw := range treeLines {
		plain := ansi.Strip(raw)
		if strings.Contains(plain, "main.go") && strings.Contains(plain, "M") {
			foundFileBadge = true
		}
		if strings.Contains(plain, "pkg") && strings.Contains(plain, "•") {
			foundDirDot = true
		}
	}
	if !foundFileBadge {
		t.Fatalf("expected M badge next to main.go in tree")
	}
	if !foundDirDot {
		t.Fatalf("expected • indicator next to dirty pkg dir in tree")
	}
}

func TestGitGutterMarkersAndHeadInvalidation(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "app.go")
	if err := os.WriteFile(fp, []byte("line1\nchanged\nadded\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.width, m.height = 80, 20
	if err := m.OpenFile(fp); err != nil {
		t.Fatal(err)
	}

	m.gitSeq = 1
	m.applyGitStatus(gitStatusMsg{
		seq:  1,
		ok:   true,
		root: dir,
		status: git.RepoStatus{
			Root:   dir,
			Branch: "main",
			OID:    "1111111",
		},
	})
	m.applyGitHead(gitHeadMsg{
		buf:       m.buf,
		tracked:   true,
		headLines: []string{"line1", "original"},
	})

	if m.tab.gitGutter[0] != git.LineUnchanged {
		t.Fatalf("line 0 = %v, want LineUnchanged", m.tab.gitGutter[0])
	}
	if m.tab.gitGutter[1] != git.LineModified {
		t.Fatalf("line 1 = %v, want LineModified", m.tab.gitGutter[1])
	}
	if m.tab.gitGutter[2] != git.LineAdded {
		t.Fatalf("line 2 = %v, want LineAdded", m.tab.gitGutter[2])
	}

	rendered := m.renderEditor(5)
	if !strings.Contains(ansi.Strip(rendered[1]), "│") {
		t.Fatalf("expected │ gutter mark on modified line 2, got %q", ansi.Strip(rendered[1]))
	}
	if !strings.Contains(ansi.Strip(rendered[2]), "│") {
		t.Fatalf("expected │ gutter mark on added line 3, got %q", ansi.Strip(rendered[2]))
	}

	// Simulate HEAD moving to a new commit: cached HEAD lines must be invalidated.
	m.gitSeq = 2
	m.applyGitStatus(gitStatusMsg{
		seq:  2,
		ok:   true,
		root: dir,
		status: git.RepoStatus{
			Root:   dir,
			Branch: "main",
			OID:    "2222222",
		},
	})
	if m.tab.gitHeadLoaded {
		t.Fatalf("expected gitHeadLoaded=false after HEAD OID changed")
	}
}
