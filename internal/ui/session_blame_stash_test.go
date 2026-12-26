package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/git"
)

func TestSessionSaveAndRestoreTabsAndCursors(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	m, dir := newTestModel(t, map[string]string{
		"a.go": "package a\nline2\nline3\n",
		"b.go": "package b\nhello world\n",
	})
	m.recordState = true
	m.cfg.RestoreSession = true

	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 2, Col: 3}
	m = openFile(t, m, dir, "b.go")
	m.cur = buffer.Pos{Line: 1, Col: 6}

	// Closing saves session.
	m.Close()

	// Reopening the same workspace restores both tabs, active tab, and cursors.
	m2, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m2.RestoreWorkspaceSession()
	if len(m2.tabs) != 2 {
		t.Fatalf("restored %d tabs, want 2", len(m2.tabs))
	}
	if activeName(m2) != "b.go" || m2.cur != (buffer.Pos{Line: 1, Col: 6}) {
		t.Fatalf("active=%s cur=%+v, want b.go {1,6}", activeName(m2), m2.cur)
	}
	if m2.tabs[0].cur != (buffer.Pos{Line: 2, Col: 3}) {
		t.Fatalf("tab 0 cur=%+v, want {2,3}", m2.tabs[0].cur)
	}
}

func TestInlineGitBlameToggleAndRender(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\nfunc main() {}\n"})
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "mark@mango.dev")
	runGit("config", "user.name", "Mark Varga")
	runGit("add", "main.go")
	runGit("commit", "-m", "init main")

	m.gitRoot = dir
	m = openFile(t, m, dir, "main.go")

	// Toggle inline blame on via Ctrl+K v g.
	next, cmd := m.Update(key("ctrl+k"))
	next, cmd = next.(Model).Update(key("v"))
	next, cmd = next.(Model).Update(key("g"))
	m = next.(Model)
	if !m.cfg.GitBlame {
		t.Fatal("expected GitBlame enabled after Ctrl+K v g")
	}
	// Run blame command directly if returned, or via syncBlame.
	if cmd == nil {
		cmd = m.syncBlame()
	}
	if cmd != nil {
		m = update(t, m, cmd())
	}
	// Also verify applying blameMsg renders inline annotation on cursor line.
	m.blameSeq++
	m.applyBlame(blameMsg{
		seq:  m.blameSeq,
		path: m.buf.Path,
		line: m.cur.Line,
		info: git.BlameInfo{Author: "Mark Varga", RelTime: "just now", Summary: "init main"},
	})
	if v := viewText(m); !strings.Contains(v, "Mark Varga") || !strings.Contains(v, "init main") {
		t.Fatalf("expected inline git blame in view:\n%s", v)
	}
}

func TestGitStashModalOpenAndPush(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	m, dir := newTestModel(t, map[string]string{"a.txt": "hello\n"})
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "mark@mango.dev")
	runGit("config", "user.name", "Mark Varga")
	runGit("add", "a.txt")
	runGit("commit", "-m", "init")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m.gitRoot = dir
	m.workspace = wsGit
	m.gitView = newGitWorkspace()

	// Press z to fetch stashes, deliver result, then press n -> type message -> Enter to stash.
	next, cmd := m.Update(key("z"))
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected stash list cmd on z")
	}
	m = update(t, m, cmd())
	if m.gitView.stash == nil || !strings.Contains(viewText(m), "Git Stashes") {
		t.Fatalf("expected Git Stashes modal:\n%s", viewText(m))
	}
	m = press(t, m, "n")
	m = typeText(t, m, "wip-save")
	next, cmd = m.Update(key("enter"))
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected stash push cmd on Enter")
	}
	res := cmd()
	m = update(t, m, res)
	raw, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if strings.ReplaceAll(string(raw), "\r\n", "\n") != "hello\n" {
		t.Fatalf("expected a.txt restored after stash push, got %q", string(raw))
	}
}

func TestSyncBlameDebouncesSubsequentLineMoves(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "line1\nline2\nline3\n"})
	m.gitRoot = dir
	m.cfg.GitBlame = true
	m = openFile(t, m, dir, "a.go")

	// Pretend line 0 was already blamed; moving to line 1 should return a
	// debounced blameDebounceMsg rather than immediately running git blame.
	m.blame = blameState{path: m.buf.Path, line: 0}
	m.cur.Line = 1
	cmd := m.syncBlame()
	if cmd == nil {
		t.Fatal("expected debounced blame cmd on line move")
	}
	msg := cmd()
	deb, ok := msg.(blameDebounceMsg)
	if !ok || deb.line != 1 || deb.seq != m.blameSeq {
		t.Fatalf("expected blameDebounceMsg{line:1 seq:%d}, got %#v", m.blameSeq, msg)
	}
}
