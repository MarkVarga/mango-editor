package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/git"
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
		seq:  0,
		ok:   true,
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

func TestGitInitAndImmediateGutterOnEdit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := t.TempDir()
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
	fp := filepath.Join(dir, "main.go")
	if err := os.WriteFile(fp, []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd("add", "main.go")
	gitCmd("commit", "-m", "init")

	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.OpenFile(fp); err != nil {
		t.Fatal(err)
	}

	// Simulate Bubble Tea calling value-receiver Init() and delivering its status msg.
	statusMsg := m.initGitStatusCmd()()
	next, cmd := m.Update(statusMsg)
	m = next.(Model)
	if m.gitRoot == "" || m.gitStatus.Branch != "main" {
		t.Fatalf("Init gitStatusMsg not applied: root=%q branch=%q", m.gitRoot, m.gitStatus.Branch)
	}
	if cmd == nil {
		t.Fatalf("expected syncGit to schedule gitHeadMsg for open tab")
	}

	// Deliver gitHeadMsg from the batch returned by syncGit.
	var deliver func(c tea.Cmd)
	deliver = func(c tea.Cmd) {
		if c == nil {
			return
		}
		msg := c()
		switch v := msg.(type) {
		case tea.BatchMsg:
			for _, sub := range v {
				deliver(sub)
			}
		case gitHeadMsg:
			n, _ := m.Update(v)
			m = n.(Model)
		}
	}
	deliver(cmd)
	if !m.tab.gitTracked {
		t.Fatalf("expected main.go to be tracked in HEAD")
	}

	// Edit line 0 directly and verify gutter updates immediately on Update().
	m.focus = focusEditor
	next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = next.(Model)
	if m.tab.gitGutter[0] != git.LineModified {
		t.Fatalf("expected line 0 to be LineModified immediately after edit, got %v", m.tab.gitGutter[0])
	}
}

func TestMaybePollGitStatusThrottlesAndAvoidsOverlap(t *testing.T) {
	dir := t.TempDir()
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	// First poll starts a refresh and marks gitStatusPending.
	if cmd := m.maybePollGitStatus(); cmd == nil || !m.gitStatusPending {
		t.Fatalf("expected initial poll to start refresh: cmd=%v pending=%v", cmd != nil, m.gitStatusPending)
	}
	// While pending, another poll must not overlap.
	if cmd := m.maybePollGitStatus(); cmd != nil {
		t.Fatal("expected nil cmd while git status refresh is already pending")
	}
	// After reply arrives, poll within gitStatusPollInterval is throttled.
	m.applyGitStatus(gitStatusMsg{seq: m.gitSeq, ok: false})
	if m.gitStatusPending {
		t.Fatal("expected gitStatusPending cleared after applyGitStatus")
	}
	if cmd := m.maybePollGitStatus(); cmd != nil {
		t.Fatal("expected poll within gitStatusPollInterval to be throttled")
	}
	// Once interval elapses, polling resumes.
	m.gitStatusLast = time.Now().Add(-gitStatusPollInterval - time.Second)
	if cmd := m.maybePollGitStatus(); cmd == nil {
		t.Fatal("expected poll after gitStatusPollInterval to start refresh")
	}
}

func TestGitRelPathFastPathMatchesGitRelPath(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "pkg")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	fp := filepath.Join(sub, "util.go")
	if err := os.WriteFile(fp, []byte("package pkg\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.applyGitStatus(gitStatusMsg{seq: 1, ok: true, root: dir, status: git.RepoStatus{Root: dir, Branch: "main"}})
	got, ok := m.gitRelPath(fp)
	want, wantOK := git.RelPath(dir, fp)
	if ok != wantOK || got != want {
		t.Fatalf("gitRelPath = (%q, %v), want (%q, %v)", got, ok, want, wantOK)
	}
}
