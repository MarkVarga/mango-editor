package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/mentor"
)

func writeExternal(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(5 * time.Second)
	_ = os.Chtimes(path, future, future)
}

func TestExternalChangeAutoReloadsCleanBuffer(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "line1\nline2\nline3\n"})
	m = openFile(t, m, dir, "a.go")
	m.cur = buffer.Pos{Line: 2, Col: 5}

	writeExternal(t, filepath.Join(dir, "a.go"), "short")
	next, _ := m.Update(diskCheckMsg{})
	m = next.(Model)

	if got := m.buf.Text(); got != "short" {
		t.Fatalf("expected auto-reload, got %q", got)
	}
	if m.buf.Dirty {
		t.Fatal("reloaded buffer should be clean")
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 5}) {
		t.Fatalf("cursor not clamped after reload: %+v", m.cur)
	}
	if !strings.Contains(m.status, "reloaded") {
		t.Fatalf("expected reloaded status, got %q", m.status)
	}
}

func TestExternalChangeReloadsOnTabSwitch(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "oldA",
		"b.go": "oldB",
	})
	m = openFile(t, m, dir, "a.go")
	m = openFile(t, m, dir, "b.go")

	writeExternal(t, filepath.Join(dir, "a.go"), "newA")
	m = press(t, m, "ctrl+tab")

	if got := m.buf.Text(); got != "newA" {
		t.Fatalf("switching back to clean tab should reload: got %q, want %q", got, "newA")
	}
}

func TestExternalChangeAutoReloadsDirtyBufferWithUndo(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "orig"})
	m = openFile(t, m, dir, "a.go")
	m = press(t, m, "X") // dirty: "Xorig"

	writeExternal(t, filepath.Join(dir, "a.go"), "from-ai")
	next, _ := m.Update(diskCheckMsg{})
	m = next.(Model)

	// Dirty buffer auto-reloads immediately without needing Ctrl+R, and offers Ctrl+Z undo.
	if got := m.buf.Text(); got != "from-ai" {
		t.Fatalf("expected auto-reload on dirty buffer, got %q", got)
	}
	if m.buf.Dirty || m.tab.diskWarned {
		t.Fatalf("expected clean state after auto-reload: dirty=%v warned=%v", m.buf.Dirty, m.tab.diskWarned)
	}
	if !strings.Contains(m.status, "Ctrl+Z to undo") {
		t.Fatalf("expected Ctrl+Z undo hint in status, got %q", m.status)
	}

	// Ctrl+Z recovers the user's unsaved edit and stays preserved across subsequent disk ticks!
	m = press(t, m, "ctrl+z")
	if got := m.buf.Text(); got != "Xorig" {
		t.Fatalf("after Ctrl+Z: got %q, want %q", got, "Xorig")
	}
	if !m.buf.Dirty {
		t.Fatal("expected buffer dirty after undoing external reload")
	}
	next, _ = m.Update(diskCheckMsg{})
	m = next.(Model)
	if got := m.buf.Text(); got != "Xorig" {
		t.Fatalf("subsequent diskCheckMsg must not re-clobber undone reload: got %q", got)
	}

	// Ctrl+Y re-applies the external file cleanly.
	m = press(t, m, "ctrl+y")
	if got := m.buf.Text(); got != "from-ai" || m.buf.Dirty {
		t.Fatalf("after Ctrl+Y: text=%q dirty=%v", got, m.buf.Dirty)
	}
}

func TestExternalChangeAutoReloadsAllOpenTabsAndAfterAIChat(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "oldA",
		"b.go": "oldB",
	})
	m = openFile(t, m, dir, "a.go")
	m = openFile(t, m, dir, "b.go") // b.go is active; a.go is open in background

	// External edit to background tab a.go auto-reloads on diskCheckMsg without switching tabs!
	writeExternal(t, filepath.Join(dir, "a.go"), "updatedA")
	next, _ := m.Update(diskCheckMsg{})
	m = next.(Model)
	if got := m.tabs[0].buf.Text(); got != "updatedA" {
		t.Fatalf("background tab did not auto-reload: got %q, want %q", got, "updatedA")
	}
	if !strings.Contains(m.status, "reloaded a.go") {
		t.Fatalf("expected status to note reloaded background tab, got %q", m.status)
	}

	// Simulate an AI Chat backend editing b.go on disk during its turn:
	// finishing the AI stream must reload b.go immediately without waiting for diskCheckMsg!
	m = press(t, m, "Z") // dirty b.go
	fb := &fakeMentorBackend{
		fn: func(_ mentor.ChatRequest, onDelta func(string)) {
			writeExternal(t, filepath.Join(dir, "b.go"), "fixed-by-ai")
			onDelta("Fixed b.go for you!")
		},
	}
	m.ensureMentorWorkspace().backendFactory = func(config.MentorConfig) (mentor.ChatBackend, error) {
		return fb, nil
	}
	m = press(t, m, "alt+g")
	m = typeText(t, m, "please fix b.go")
	next, cmd := m.Update(key("enter"))
	m = next.(Model)
	m = drainMentorStream(t, m, cmd)

	if got := m.buf.Text(); got != "fixed-by-ai" {
		t.Fatalf("expected b.go auto-reloaded immediately after AI chat finished, got %q", got)
	}
	if m.buf.Dirty {
		t.Fatal("expected clean buffer after AI edit reload")
	}
	// Closing AI Chat and pressing Ctrl+Z recovers the pre-AI unsaved edit!
	m = press(t, m, "q", "ctrl+z")
	if got := m.buf.Text(); got != "ZoldB" {
		t.Fatalf("expected Ctrl+Z to restore pre-AI unsaved edit, got %q", got)
	}
}

func TestExternalReloadHighlightsChangedLinesAndAutoRefreshesTree(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "line0\nline1\nline2\n"})
	m = openFile(t, m, dir, "a.go")

	// Modify only line1 externally -> reloadFlashLines must highlight line 1 (not 0 or 2).
	writeExternal(t, filepath.Join(dir, "a.go"), "line0\nCHANGED\nline2\n")
	next, _ := m.Update(diskCheckMsg{})
	m = next.(Model)

	now := time.Now()
	if m.tab.isReloadFlashed(0, now) || !m.tab.isReloadFlashed(1, now) || m.tab.isReloadFlashed(2, now) {
		t.Fatalf("unexpected reloadFlashLines: %+v", m.tab.reloadFlashLines)
	}
	if !strings.Contains(m.status, "1 line changed") {
		t.Fatalf("expected changed line count in status, got %q", m.status)
	}

	// Editing the buffer immediately clears the reload flash (version mismatch).
	m = press(t, m, "X")
	if m.tab.isReloadFlashed(1, now) {
		t.Fatal("expected reload flash to clear after user edits buffer")
	}

	// Creating a brand-new file externally auto-refreshes the file tree on diskCheckMsg!
	newFile := filepath.Join(dir, "brand_new.go")
	if err := os.WriteFile(newFile, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(5 * time.Second)
	_ = os.Chtimes(dir, future, future)

	next, _ = m.Update(diskCheckMsg{})
	m = next.(Model)
	found := false
	for _, n := range m.tree.Visible() {
		if n.Name == "brand_new.go" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected externally created file brand_new.go to appear in file tree automatically")
	}
}

func TestCtrlSGuardsAgainstExternalOverwrite(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "orig"})
	m = openFile(t, m, dir, "a.go")
	m = press(t, m, "X") // dirty: "Xorig"

	path := filepath.Join(dir, "a.go")
	writeExternal(t, path, "external-edit")

	// First Ctrl+S warns and does NOT overwrite disk.
	m = press(t, m, "ctrl+s")
	if !m.overwriteArmed {
		t.Fatal("expected overwriteArmed on first Ctrl+S")
	}
	disk, _ := os.ReadFile(path)
	if string(disk) != "external-edit" {
		t.Fatalf("first Ctrl+S overwrote external change: %q", string(disk))
	}

	// Esc cancels the overwrite prompt without saving.
	m = press(t, m, "esc")
	if m.overwriteArmed {
		t.Fatal("Esc should clear overwriteArmed")
	}
	disk, _ = os.ReadFile(path)
	if string(disk) != "external-edit" {
		t.Fatalf("Esc saved unexpectedly: %q", string(disk))
	}

	// Ctrl+S twice force-overwrites disk.
	m = press(t, m, "ctrl+s", "ctrl+s")
	if m.overwriteArmed || m.buf.Dirty {
		t.Fatalf("expected clean saved state: armed=%v dirty=%v", m.overwriteArmed, m.buf.Dirty)
	}
	disk, _ = os.ReadFile(path)
	if string(disk) != "Xorig" {
		t.Fatalf("second Ctrl+S did not write buffer: got %q", string(disk))
	}
}

func TestExternalDeleteWarnsAndCtrlSRecreates(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "keep me"})
	m = openFile(t, m, dir, "a.go")
	path := filepath.Join(dir, "a.go")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	next, _ := m.Update(diskCheckMsg{})
	m = next.(Model)
	if !strings.Contains(m.status, "deleted on disk") {
		t.Fatalf("expected deleted warning, got %q", m.status)
	}

	// Ctrl+S recreates the deleted file cleanly.
	m = press(t, m, "ctrl+s")
	disk, err := os.ReadFile(path)
	if err != nil || string(disk) != "keep me" {
		t.Fatalf("recreate failed: err=%v content=%q", err, string(disk))
	}
}
