package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/git"
)

func TestWorkspaceBarAndSwitching(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "main.go")
	if err := os.WriteFile(fp, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.width, m.height = 100, 24
	m.gitSeq = 1
	m.applyGitStatus(gitStatusMsg{
		seq:  1,
		ok:   true,
		root: dir,
		status: git.RepoStatus{
			Root:   dir,
			Branch: "main",
			OID:    "abc1234",
			Files: map[string]git.FileStatus{
				"main.go": {Path: "main.go", Index: '.', Worktree: 'M'},
			},
		},
	})

	// Editor workspace shows top workspace bar with 1 Editor and 2 Git (1).
	bar := ansi.Strip(m.renderWorkspaceBar())
	if !strings.Contains(bar, "1 Editor") || !strings.Contains(bar, "2 Git (1)") {
		t.Fatalf("workspace bar = %q, want 1 Editor and 2 Git (1)", bar)
	}

	// Alt+2 switches to Git workspace.
	next, _ := m.Update(tea.KeyPressMsg{Code: '2', Mod: tea.ModAlt})
	m = next.(Model)
	if m.workspace != wsGit {
		t.Fatalf("workspace = %v, want wsGit after Alt+2", m.workspace)
	}

	// Rendered Git view fits exact terminal dimensions (100x24).
	view := m.render()
	lines := strings.Split(view, "\n")
	if len(lines) != 24 {
		t.Fatalf("git view has %d lines, want 24", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 100 {
			t.Fatalf("git view line %d width = %d, want 100", i, w)
		}
	}

	// Alt+1 switches back to Editor workspace.
	next, _ = m.Update(tea.KeyPressMsg{Code: '1', Mod: tea.ModAlt})
	m = next.(Model)
	if m.workspace != wsEditor {
		t.Fatalf("workspace = %v, want wsEditor after Alt+1", m.workspace)
	}
}

func TestGitWorkspaceSectionsExpandAndModals(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "app.go")
	if err := os.WriteFile(fp, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.width, m.height = 100, 28
	m.gitSeq = 1
	m.applyGitStatus(gitStatusMsg{
		seq:  1,
		ok:   true,
		root: dir,
		status: git.RepoStatus{
			Root:     dir,
			Branch:   "feat/magit",
			OID:      "deadbee",
			Upstream: "origin/feat/magit",
			Ahead:    1,
			Files: map[string]git.FileStatus{
				"app.go":     {Path: "app.go", Index: '.', Worktree: 'M'},
				"staged.go":  {Path: "staged.go", Index: 'A', Worktree: '.'},
				"scratch.md": {Path: "scratch.md", Index: '?', Worktree: '?'},
			},
		},
	})
	m.switchWorkspace(wsGit)
	m.applyGitCommits(gitCommitsMsg{
		commits: []git.CommitInfo{
			{Hash: "deadbee", Subject: "add magit ui", RelDate: "2m ago", Author: "Mark"},
		},
	})

	rendered := ansi.Strip(m.render())
	for _, want := range []string{"Untracked files (1)", "Unstaged changes (1)", "Staged changes (1)", "Recent commits (1)", "deadbee", "add magit ui"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("git view missing %q", want)
		}
	}

	// Expand diff for app.go and verify hunk renders inline.
	m.gitView.expandedFiles[diffKey(false, "app.go")] = true
	m.applyGitFileDiff(gitFileDiffMsg{
		key: diffKey(false, "app.go"),
		diff: git.FileDiff{
			Path: "app.go",
			Hunks: []git.Hunk{
				{Header: "@@ -1,2 +1,3 @@", OldStart: 1, NewStart: 2, Lines: []string{" line1", "+added line"}},
			},
		},
	})
	rendered = ansi.Strip(m.render())
	if !strings.Contains(rendered, "@@ -1,2 +1,3 @@") || !strings.Contains(rendered, "+added line") {
		t.Fatalf("expected expanded inline hunk in git view")
	}

	// Press 'c' to open commit modal, then Esc to close.
	next, _ := m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	m = next.(Model)
	if m.gitView.commit == nil {
		t.Fatalf("expected commit modal to open on 'c'")
	}
	if !strings.Contains(ansi.Strip(m.render()), "Git Commit") {
		t.Fatalf("expected Git Commit modal in view")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if m.gitView.commit != nil {
		t.Fatalf("expected commit modal to close on Esc")
	}

	// Simulate Enter on app.go hunk -> opens app.go at line 2 in Editor workspace.
	rows := m.gitRows()
	for i, r := range rows {
		if r.kind == gitRowHunk && r.path == "app.go" {
			m.gitView.sel = i
			break
		}
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.workspace != wsEditor {
		t.Fatalf("expected Enter on hunk to return to wsEditor, got %v", m.workspace)
	}
	if m.buf == nil || filepath.Base(m.buf.Path) != "app.go" || m.cur.Line != 1 {
		t.Fatalf("expected app.go open at line 2 (0-based 1), got buf=%v line=%d", m.buf, m.cur.Line)
	}
}

func TestGitVisualLineSelection(t *testing.T) {
	dir := t.TempDir()
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.width, m.height = 100, 24
	m.gitSeq = 1
	m.applyGitStatus(gitStatusMsg{
		seq:  1,
		ok:   true,
		root: dir,
		status: git.RepoStatus{
			Root:   dir,
			Branch: "main",
			Files:  map[string]git.FileStatus{"a.go": {Path: "a.go", Index: '.', Worktree: 'M'}},
		},
	})
	m.switchWorkspace(wsGit)
	m.gitView.expandedFiles[diffKey(false, "a.go")] = true
	m.applyGitFileDiff(gitFileDiffMsg{
		key: diffKey(false, "a.go"),
		diff: git.FileDiff{
			Path: "a.go",
			Hunks: []git.Hunk{
				{Header: "@@ -1,2 +1,4 @@", OldStart: 1, NewStart: 1, Lines: []string{" ctx", "+one", "+two", " end"}},
			},
		},
	})

	rows := m.gitRows()
	// Move to "+one" diff line.
	for i, r := range rows {
		if r.kind == gitRowDiffLine && r.diffLine == "+one" {
			m.gitView.sel = i
			break
		}
	}

	// Single-line selection without visual mode picks only diffLineIdx 1.
	picked := m.selectedDiffLines(rows, &rows[m.gitView.sel])
	if len(picked) != 1 || !picked[1] {
		t.Fatalf("single-line picked = %v, want {1: true}", picked)
	}

	// Press 'v' to start visual line selection, move down 1 to include "+two".
	next, _ := m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	if !m.gitView.selActive {
		t.Fatalf("expected selActive=true")
	}
	picked = m.selectedDiffLines(rows, &rows[m.gitView.sel])
	if len(picked) != 2 || !picked[1] || !picked[2] {
		t.Fatalf("multi-line picked = %v, want {1: true, 2: true}", picked)
	}
	if !strings.Contains(ansi.Strip(m.render()), "▌") {
		t.Fatalf("expected ▌ selection indicator in rendered diff")
	}

	// Esc cancels visual selection without leaving Git workspace.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if m.gitView.selActive || m.workspace != wsGit {
		t.Fatalf("expected Esc to clear selActive and stay in wsGit, got selActive=%v ws=%v", m.gitView.selActive, m.workspace)
	}

	// Pressing 'x' on a diff line opens the centered Discard confirmation popup.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = next.(Model)
	if m.gitView.discard == nil {
		t.Fatalf("expected discard confirmation modal to open on 'x'")
	}
	popupView := ansi.Strip(m.render())
	if !strings.Contains(popupView, "Confirm Discard") || !strings.Contains(popupView, "Confirm") {
		t.Fatalf("expected Confirm Discard popup in view:\n%s", popupView)
	}
	// Esc cancels the discard popup.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if m.gitView.discard != nil {
		t.Fatalf("expected discard modal to close on Esc")
	}
}
