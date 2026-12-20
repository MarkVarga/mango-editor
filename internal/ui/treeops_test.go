package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m = update(t, m, key(string(r)))
	}
	return m
}

func TestTreeNewFileCreatesAndOpens(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"pkg/a.go": "package pkg\n",
		"main.go":  "package main\n",
	})
	// Focus is on tree; index 0 is "pkg" directory.
	m = press(t, m, "a")
	if m.treeOp == nil || m.treeOp.kind != treeOpNewFile {
		t.Fatalf("expected new-file modal, got %+v", m.treeOp)
	}
	if !strings.Contains(m.View().Content, "New File") {
		t.Fatalf("view missing New File modal")
	}
	m = typeText(t, m, "sub/b.go")
	m = press(t, m, "enter")

	wantPath := filepath.Join(dir, "pkg", "sub", "b.go")
	if _, err := os.Stat(wantPath); err != nil {
		t.Fatalf("expected created file at %s: %v", wantPath, err)
	}
	if m.treeOp != nil {
		t.Fatal("modal should close after create")
	}
	if m.focus != focusEditor {
		t.Fatalf("focus = %v, want focusEditor", m.focus)
	}
	if m.buf == nil || m.buf.Path != wantPath {
		t.Fatalf("active buffer = %v, want %s", m.buf, wantPath)
	}
}

func TestTreeNewFileInEmptyWorkspaceAndValidation(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{})
	m = press(t, m, "a")
	if m.treeOp == nil {
		t.Fatal("expected modal even in empty workspace")
	}
	// Path traversal rejected inline; modal stays open.
	m = typeText(t, m, "../escape.go")
	m = press(t, m, "enter")
	if m.treeOp == nil || m.treeOp.errMsg == "" {
		t.Fatalf("expected inline error for path escape, got %+v", m.treeOp)
	}
	// Cancel and create a valid file.
	m = press(t, m, "esc")
	if m.treeOp != nil {
		t.Fatal("esc should close modal")
	}
	m = press(t, m, "a")
	m = typeText(t, m, "hello.txt")
	m = press(t, m, "enter")
	if _, err := os.Stat(filepath.Join(dir, "hello.txt")); err != nil {
		t.Fatalf("expected hello.txt: %v", err)
	}
}

func TestTreeNewFolderNextToSelectedFile(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"main.go": "package main\n",
	})
	// Tree has main.go selected; Shift+A creates folder in root.
	m = update(t, m, tea.KeyPressMsg{Code: 'A', Text: "A", Mod: tea.ModShift})
	if m.treeOp == nil || m.treeOp.kind != treeOpNewDir {
		t.Fatalf("expected new-dir modal, got %+v", m.treeOp)
	}
	m = typeText(t, m, "internal/foo")
	m = press(t, m, "enter")

	wantDir := filepath.Join(dir, "internal", "foo")
	info, err := os.Stat(wantDir)
	if err != nil || !info.IsDir() {
		t.Fatalf("expected directory at %s: %v", wantDir, err)
	}
	if m.focus != focusTree {
		t.Fatalf("expected focus to stay in tree after new folder, got %v", m.focus)
	}
	vis := m.tree.Visible()
	if m.treeSel >= len(vis) || vis[m.treeSel].Path != wantDir {
		t.Fatalf("expected new folder selected, sel=%d vis=%d", m.treeSel, len(vis))
	}
}

func TestTreeRenameUpdatesOpenTabAndDirDescendants(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"pkg/a.go": "package pkg\n",
		"main.go":  "package main\n",
	})
	// Open pkg/a.go and make it dirty.
	m = openFile(t, m, dir, "pkg/a.go")
	m = press(t, m, "x")
	if !m.buf.Dirty {
		t.Fatal("expected dirty buffer")
	}
	// Focus tree (pkg/a.go is already revealed and selected).
	m = press(t, m, "ctrl+k", "b")
	m = press(t, m, "r")
	if m.treeOp == nil || m.treeOp.kind != treeOpRename {
		t.Fatalf("expected rename modal, got %+v", m.treeOp)
	}
	// Initial text is all-selected, so typing replaces it.
	m = typeText(t, m, "b.go")
	m = press(t, m, "enter")

	newFile := filepath.Join(dir, "pkg", "b.go")
	if _, err := os.Stat(newFile); err != nil {
		t.Fatalf("expected renamed file %s: %v", newFile, err)
	}
	if m.tabs[0].buf.Path != newFile || !m.tabs[0].buf.Dirty {
		t.Fatalf("tab not updated: path=%q dirty=%v", m.tabs[0].buf.Path, m.tabs[0].buf.Dirty)
	}

	// Now select parent folder "pkg" (index 0) and rename it to "core".
	m.treeSel = 0
	m = press(t, m, "f2")
	m = typeText(t, m, "core")
	m = press(t, m, "enter")

	wantMoved := filepath.Join(dir, "core", "b.go")
	if _, err := os.Stat(wantMoved); err != nil {
		t.Fatalf("expected moved file %s: %v", wantMoved, err)
	}
	if m.tabs[0].buf.Path != wantMoved {
		t.Fatalf("tab inside renamed dir not updated: got %q, want %q", m.tabs[0].buf.Path, wantMoved)
	}
}

func TestTreeDeleteConfirmCancelAndClosesOpenTabs(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"pkg/a.go": "package pkg\n",
		"main.go":  "package main\n",
	})
	m = openFile(t, m, dir, "pkg/a.go")
	m = press(t, m, "x") // dirty
	m = press(t, m, "ctrl+k", "b")

	// Select folder "pkg" (index 0) and press d.
	m.treeSel = 0
	m = press(t, m, "d")
	if m.treeOp == nil || m.treeOp.kind != treeOpDelete || !m.treeOp.hasDirty {
		t.Fatalf("expected delete modal with dirty warning, got %+v", m.treeOp)
	}
	view := m.View().Content
	if !strings.Contains(view, "unsaved changes") {
		t.Fatalf("expected unsaved changes warning in modal:\n%s", view)
	}

	// Press 'n' to cancel -> nothing deleted.
	m = press(t, m, "n")
	if m.treeOp != nil {
		t.Fatal("n should cancel delete")
	}
	if _, err := os.Stat(filepath.Join(dir, "pkg", "a.go")); err != nil {
		t.Fatal("file should still exist after cancel")
	}

	// Press 'd' then 'y' to confirm -> folder removed and open tab closed.
	m = press(t, m, "d", "y")
	if _, err := os.Stat(filepath.Join(dir, "pkg")); !os.IsNotExist(err) {
		t.Fatalf("expected pkg to be deleted, stat err=%v", err)
	}
	if len(m.tabs) != 0 {
		t.Fatalf("expected open tab inside deleted dir to close, got %d tabs", len(m.tabs))
	}
	if m.focus != focusTree {
		t.Fatalf("focus = %v, want focusTree", m.focus)
	}
}

func TestTreeOpPasteAndHelpModal(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"main.go": "package main\n"})
	m = press(t, m, "a")
	m = update(t, m, tea.PasteMsg{Content: "pasted.go"})
	m = press(t, m, "enter")
	if _, err := os.Stat(filepath.Join(dir, "pasted.go")); err != nil {
		t.Fatalf("expected pasted.go: %v", err)
	}

	m = press(t, m, "ctrl+k", "?")
	view := m.View().Content
	if !strings.Contains(view, "New file / New folder") {
		t.Fatalf("help modal missing file tree shortcuts:\n%s", view)
	}
}

func TestTreeManualRefreshPreservesExpandedAndSelection(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"sub/inside.go": "package sub\n",
		"mid.txt":       "hello\n",
		"zebra.txt":     "z\n",
	})
	m.focus = focusTree

	// Expand "sub" (index 0 since directories sort before files).
	m = press(t, m, "enter")
	nodes := m.tree.Visible()
	if len(nodes) < 4 || !nodes[0].Expanded || nodes[1].Name != "inside.go" {
		t.Fatalf("expected sub expanded with inside.go visible, got %d nodes", len(nodes))
	}

	// Select "mid.txt" (index 2).
	m.treeSel = 2
	if got := m.tree.Visible()[m.treeSel].Name; got != "mid.txt" {
		t.Fatalf("expected mid.txt selected, got %q", got)
	}

	// Externally create files before "mid.txt" in root and inside expanded "sub".
	if err := os.WriteFile(filepath.Join(dir, "aaa.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "added.go"), []byte("package sub\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Refresh via Ctrl+R in tree focus.
	m = press(t, m, "ctrl+r")
	nodes = m.tree.Visible()
	if !nodes[0].Expanded {
		t.Fatal("expected sub directory to remain expanded after refresh")
	}
	var names []string
	for _, n := range nodes {
		names = append(names, n.Name)
	}
	wantNames := []string{"sub", "added.go", "inside.go", "aaa.txt", "mid.txt", "zebra.txt"}
	if strings.Join(names, ",") != strings.Join(wantNames, ",") {
		t.Fatalf("visible nodes = %v, want %v", names, wantNames)
	}
	if got := nodes[m.treeSel].Name; got != "mid.txt" {
		t.Fatalf("selection moved to %q (idx %d), want mid.txt", got, m.treeSel)
	}

	// Delete the currently selected file externally and refresh via Shift+R ("R").
	if err := os.Remove(filepath.Join(dir, "mid.txt")); err != nil {
		t.Fatal(err)
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: 'R', Text: "R"})
	m = next.(Model)
	nodes = m.tree.Visible()
	if m.treeSel < 0 || m.treeSel >= len(nodes) {
		t.Fatalf("treeSel=%d out of range [0,%d)", m.treeSel, len(nodes))
	}
	for _, n := range nodes {
		if n.Name == "mid.txt" {
			t.Fatal("deleted file mid.txt still visible after R refresh")
		}
	}
}

func TestTreeMoveFileAndFolderUpdatesOpenTabs(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"pkg/a.go":    "package pkg\n",
		"dst/keep.go": "package dst\n",
		"main.go":     "package main\n",
	})
	m = openFile(t, m, dir, "pkg/a.go")
	m = press(t, m, "x") // make dirty
	m = press(t, m, "ctrl+k", "b")

	// Move pkg/a.go into existing directory "dst" -> dst/a.go.
	m = press(t, m, "m")
	if m.treeOp == nil || m.treeOp.kind != treeOpMove {
		t.Fatalf("expected move modal, got %+v", m.treeOp)
	}
	if !strings.Contains(viewText(m), "Move") {
		t.Fatal("view missing Move modal")
	}
	// Path escape rejected inline.
	m = typeText(t, m, "../escape.go")
	m = press(t, m, "enter")
	if m.treeOp == nil || m.treeOp.errMsg == "" {
		t.Fatalf("expected inline error for path escape, got %+v", m.treeOp)
	}
	m = press(t, m, "esc")

	// Move into existing directory "dst".
	m = press(t, m, "m")
	m = typeText(t, m, "dst")
	m = press(t, m, "enter")
	wantMoved := filepath.Join(dir, "dst", "a.go")
	if _, err := os.Stat(wantMoved); err != nil {
		t.Fatalf("expected moved file at %s: %v", wantMoved, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pkg", "a.go")); !os.IsNotExist(err) {
		t.Fatal("old file should no longer exist")
	}
	if m.tabs[0].buf.Path != wantMoved || !m.tabs[0].buf.Dirty {
		t.Fatalf("open tab not updated: path=%q dirty=%v", m.tabs[0].buf.Path, m.tabs[0].buf.Dirty)
	}

	// Move dst/a.go to workspace root using ".".
	m = press(t, m, "m")
	m = typeText(t, m, ".")
	m = press(t, m, "enter")
	wantRoot := filepath.Join(dir, "a.go")
	if _, err := os.Stat(wantRoot); err != nil {
		t.Fatalf("expected file moved to root %s: %v", wantRoot, err)
	}
	if m.tabs[0].buf.Path != wantRoot {
		t.Fatalf("tab path = %q, want %q", m.tabs[0].buf.Path, wantRoot)
	}

	// Move a.go into a brand-new nested folder using trailing slash.
	m = press(t, m, "m")
	m = typeText(t, m, "deep/nested/")
	m = press(t, m, "enter")
	wantNested := filepath.Join(dir, "deep", "nested", "a.go")
	if _, err := os.Stat(wantNested); err != nil {
		t.Fatalf("expected file moved to %s: %v", wantNested, err)
	}

	// Select "deep" folder and verify moving a folder into itself is rejected.
	if sel, ok := m.tree.Reveal(filepath.Join(dir, "deep")); ok {
		m.treeSel = sel
	}
	m = press(t, m, "m")
	m = typeText(t, m, "deep/nested/deep")
	m = press(t, m, "enter")
	if m.treeOp == nil || !strings.Contains(m.treeOp.errMsg, "itself") {
		t.Fatalf("expected error moving folder into itself, got %+v", m.treeOp)
	}
	m = press(t, m, "esc")

	// Move folder "deep" to "moved_deep" and verify open descendant tab updates.
	m = press(t, m, "m")
	m = typeText(t, m, "moved_deep")
	m = press(t, m, "enter")
	wantDesc := filepath.Join(dir, "moved_deep", "nested", "a.go")
	if _, err := os.Stat(wantDesc); err != nil {
		t.Fatalf("expected moved folder descendant at %s: %v", wantDesc, err)
	}
	if m.tabs[0].buf.Path != wantDesc {
		t.Fatalf("descendant tab path = %q, want %q", m.tabs[0].buf.Path, wantDesc)
	}
}

func TestTreeMoveTabSuggestionsAndCompletion(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"pkg/a.go":          "package pkg\n",
		"internal/ui/x.go":  "package ui\n",
		"internal/lsp/y.go": "package lsp\n",
		"cmd/mg/main.go":    "package main\n",
	})
	m = openFile(t, m, dir, "pkg/a.go")
	m = press(t, m, "ctrl+k", "b")

	// Open Move modal for pkg/a.go.
	m = press(t, m, "m")
	if m.treeOp == nil || m.treeOp.kind != treeOpMove {
		t.Fatalf("expected move modal, got %+v", m.treeOp)
	}
	v := viewText(m)
	if !strings.Contains(v, "Tab complete") || !strings.Contains(v, "internal/lsp/") {
		t.Fatalf("expected live directory suggestions in Move modal:\n%s", v)
	}

	// Type "int" and press Tab -> completes "internal/".
	m = typeText(t, m, "int")
	m = press(t, m, "tab")
	if got := string(m.treeOp.input.text); got != "internal/" {
		t.Fatalf("first Tab = %q, want %q", got, "internal/")
	}
	// Press Tab again -> cycles to "internal/lsp/", then "internal/ui/".
	m = press(t, m, "tab")
	if got := string(m.treeOp.input.text); got != "internal/lsp/" {
		t.Fatalf("second Tab = %q, want %q", got, "internal/lsp/")
	}
	m = press(t, m, "tab")
	if got := string(m.treeOp.input.text); got != "internal/ui/" {
		t.Fatalf("third Tab = %q, want %q", got, "internal/ui/")
	}
	// Press Enter -> moves pkg/a.go into internal/ui/a.go.
	m = press(t, m, "enter")
	want := filepath.Join(dir, "internal", "ui", "a.go")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("expected moved file at %s: %v", want, err)
	}
	if m.tabs[0].buf.Path != want {
		t.Fatalf("open tab not updated: got %q, want %q", m.tabs[0].buf.Path, want)
	}
}

func TestTreeMarkAndPlaceMultipleItems(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"dst/keep.go": "package dst\n",
		"pkg/sub.go":  "package pkg\n",
		"a.go":        "package main\n",
		"b.go":        "package main\n",
	})
	m = openFile(t, m, dir, "a.go")
	m = press(t, m, "x") // dirty
	m = press(t, m, "ctrl+k", "b")

	// Mark a.go and b.go using Space (Space marks and advances).
	if sel, ok := m.tree.Reveal(filepath.Join(dir, "a.go")); ok {
		m.treeSel = sel
	}
	m = press(t, m, "space")
	m = press(t, m, "space")
	if len(m.treeMarked) != 2 {
		t.Fatalf("expected 2 marked items, got %d", len(m.treeMarked))
	}
	if v := viewText(m); !strings.Contains(v, "marked") || !strings.Contains(v, "»") {
		t.Fatalf("expected marked indicator in file tree:\n%s", v)
	}

	// Navigate to dst folder and press p to place both files into dst/.
	if sel, ok := m.tree.Reveal(filepath.Join(dir, "dst")); ok {
		m.treeSel = sel
	}
	m = press(t, m, "p")
	if len(m.treeMarked) != 0 {
		t.Fatalf("expected marks cleared after place, got %d", len(m.treeMarked))
	}
	for _, name := range []string{"a.go", "b.go"} {
		want := filepath.Join(dir, "dst", name)
		if _, err := os.Stat(want); err != nil {
			t.Fatalf("expected %s moved to dst/: %v", name, err)
		}
	}
	if wantA := filepath.Join(dir, "dst", "a.go"); m.tabs[0].buf.Path != wantA || !m.tabs[0].buf.Dirty {
		t.Fatalf("open tab not updated on place: path=%q dirty=%v", m.tabs[0].buf.Path, m.tabs[0].buf.Dirty)
	}

	// Mark dst/a.go with Space, verify Esc clears marks, then mark again and press P to place into workspace root.
	if sel, ok := m.tree.Reveal(filepath.Join(dir, "dst", "a.go")); ok {
		m.treeSel = sel
	}
	m = press(t, m, "space")
	if len(m.treeMarked) != 1 {
		t.Fatalf("expected 1 marked item after Space, got %d", len(m.treeMarked))
	}
	m = press(t, m, "esc")
	if len(m.treeMarked) != 0 {
		t.Fatalf("expected Esc to clear marks, got %d", len(m.treeMarked))
	}
	if sel, ok := m.tree.Reveal(filepath.Join(dir, "dst", "a.go")); ok {
		m.treeSel = sel
	}
	m = press(t, m, "space")
	m = update(t, m, tea.KeyPressMsg{Code: 'P', Text: "P", Mod: tea.ModShift})
	if _, err := os.Stat(filepath.Join(dir, "a.go")); err != nil {
		t.Fatalf("expected a.go placed back in workspace root: %v", err)
	}

	// Mark both a.go and dst/b.go and move both into pkg/ via m modal + Tab completion.
	if sel, ok := m.tree.Reveal(filepath.Join(dir, "a.go")); ok {
		m.treeSel = sel
	}
	m = press(t, m, "space")
	if sel, ok := m.tree.Reveal(filepath.Join(dir, "dst", "b.go")); ok {
		m.treeSel = sel
	}
	m = press(t, m, "space")
	m = press(t, m, "m")
	if m.treeOp == nil || len(m.treeOp.markedTargets) != 2 {
		t.Fatalf("expected batch Move modal with 2 targets, got %+v", m.treeOp)
	}
	m = typeText(t, m, "pk")
	m = press(t, m, "tab", "enter")
	for _, name := range []string{"a.go", "b.go"} {
		if _, err := os.Stat(filepath.Join(dir, "pkg", name)); err != nil {
			t.Fatalf("expected %s moved into pkg/: %v", name, err)
		}
	}
}
