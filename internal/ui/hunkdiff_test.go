package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/git"
)

func TestComputeHunksAndEditorRevert(t *testing.T) {
	// Untracked file shows status.
	m, dir := newTestModel(t, map[string]string{"a.go": "line1\nline2\nline3\nline4\nline5\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 28})
	m = openFile(t, m, dir, "a.go")

	m = press(t, m, "ctrl+k", "v", "h")
	if m.hunkPop != nil || m.status != "no git diff for this file" {
		t.Fatalf("untracked: pop=%v status=%q", m.hunkPop, m.status)
	}

	// Simulate HEAD matching the file (no changes).
	m.applyGitHead(gitHeadMsg{
		buf:       m.buf,
		tracked:   true,
		headLines: []string{"line1", "line2", "line3", "line4", "line5"},
	})
	m = press(t, m, "ctrl+k", "v", "h")
	if m.hunkPop != nil || m.status != "no changes from HEAD" {
		t.Fatalf("clean: pop=%v status=%q", m.hunkPop, m.status)
	}

	// Modify line 1 ("line2" -> "CHANGED") and add a line after line 4 ("EXTRA").
	m.buf.DeleteRange(buffer.Pos{Line: 1, Col: 0}, buffer.Pos{Line: 1, Col: len("line2")})
	insertTextAt(m.buf, buffer.Pos{Line: 1, Col: 0}, "CHANGED")
	insertTextAt(m.buf, buffer.Pos{Line: 4, Col: len("line5")}, "\nEXTRA")
	m.tab.recomputeGitGutter()

	// Open hunk diff popup with Ctrl+K H.
	m.cur = buffer.Pos{Line: 1, Col: 0}
	m = press(t, m, "ctrl+k", "v", "h")
	if m.hunkPop == nil || len(m.hunkPop.hunks) != 2 {
		t.Fatalf("expected 2 hunks, got pop=%+v", m.hunkPop)
	}
	v := viewText(m)
	if !strings.Contains(v, "Git Hunk 1/2") || !strings.Contains(v, "- line2") || !strings.Contains(v, "+ CHANGED") {
		t.Fatalf("hunk 1 view missing expected diff:\n%s", v)
	}

	// Press 'n' to jump to hunk 2 ("+ EXTRA").
	m = press(t, m, "n")
	if m.hunkPop.idx != 1 {
		t.Fatalf("idx after 'n' = %d, want 1", m.hunkPop.idx)
	}
	if !strings.Contains(viewText(m), "+ EXTRA") {
		t.Fatalf("hunk 2 view missing '+ EXTRA':\n%s", viewText(m))
	}

	// Press 'u' to revert hunk 2 (pure addition).
	m = press(t, m, "u")
	if strings.Contains(m.buf.Text(), "EXTRA") {
		t.Fatalf("hunk 2 not reverted: %q", m.buf.Text())
	}
	if m.hunkPop == nil || len(m.hunkPop.hunks) != 1 {
		t.Fatalf("expected 1 remaining hunk, got %+v", m.hunkPop)
	}

	// Press 'u' again to revert hunk 1 (modification).
	m = press(t, m, "u")
	if m.hunkPop != nil {
		t.Fatalf("expected popup closed after reverting last hunk, got %+v", m.hunkPop)
	}
	if got := strings.TrimSuffix(m.buf.Text(), "\n"); got != "line1\nline2\nline3\nline4\nline5" {
		t.Fatalf("after reverting both hunks: got %q", got)
	}

	// Single Ctrl+Z undoes the last hunk revert cleanly.
	m = press(t, m, "ctrl+z")
	if !strings.Contains(m.buf.Text(), "CHANGED") {
		t.Fatalf("ctrl+z should restore reverted hunk: got %q", m.buf.Text())
	}
}

func TestRevertPureDeletionHunk(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"b.go": "one\nthree\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})
	m = openFile(t, m, dir, "b.go")
	m.applyGitHead(gitHeadMsg{
		buf:       m.buf,
		tracked:   true,
		headLines: []string{"one", "two", "three"},
	})

	hunks := git.ComputeLineHunks(m.tab.gitHeadLines, bufferLinesForDiff(m.buf))
	if len(hunks) != 1 || len(hunks[0].OldLines) != 1 || hunks[0].OldLines[0] != "two" || len(hunks[0].NewLines) != 0 {
		t.Fatalf("unexpected hunks: %+v", hunks)
	}

	m = press(t, m, "ctrl+k", "v", "h")
	if m.hunkPop == nil {
		t.Fatal("expected hunk popup open")
	}
	m = press(t, m, "u")
	if got := strings.TrimSuffix(m.buf.Text(), "\n"); got != "one\ntwo\nthree" {
		t.Fatalf("after reverting deletion hunk: got %q", got)
	}
}
