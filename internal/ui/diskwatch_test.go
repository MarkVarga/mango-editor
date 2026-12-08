package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MarkVarga/mango-editor/internal/buffer"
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

func TestExternalChangeWarnsDirtyAndReloadsOnCtrlR(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "orig"})
	m = openFile(t, m, dir, "a.go")
	m = press(t, m, "X") // dirty: "Xorig"

	writeExternal(t, filepath.Join(dir, "a.go"), "from-git")
	next, _ := m.Update(diskCheckMsg{})
	m = next.(Model)

	// Dirty buffer must NOT be clobbered automatically.
	if got := m.buf.Text(); got != "Xorig" {
		t.Fatalf("dirty buffer clobbered: got %q", got)
	}
	if !m.tab.diskWarned || !strings.Contains(m.status, "changed on disk") {
		t.Fatalf("expected disk warning, warned=%v status=%q", m.tab.diskWarned, m.status)
	}

	// Pressing Ctrl+R reloads from disk and clears dirty.
	m = press(t, m, "ctrl+r")
	if got := m.buf.Text(); got != "from-git" {
		t.Fatalf("after Ctrl+R: got %q, want %q", got, "from-git")
	}
	if m.buf.Dirty || m.tab.diskWarned {
		t.Fatalf("expected clean state after reload: dirty=%v warned=%v", m.buf.Dirty, m.tab.diskWarned)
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
