package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
)

const (
	renameSrc      = "foo()\nbar(foo)\n"
	renameOtherSrc = "var foo = 1\n"
)

func renameModel(t *testing.T, mode, prepMode string) (Model, string, tea.Cmd) {
	t.Helper()
	t.Setenv(lsptest.RenameEnvVar, mode)
	t.Setenv(lsptest.PrepareRenameEnvVar, prepMode)
	return defModel(t, "one", map[string]string{"a.go": renameSrc, "other.go": renameOtherSrc})
}

func hasRenameBox(m Model) bool { return m.rename != nil }

func TestF2SingleFileRenameAndUndo(t *testing.T) {
	m, _, cmd := renameModel(t, "changes", "")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "n")},
		step{when: hasRenameBox},
	)
	if string(m.rename.text) != "foo" || !m.rename.allSel {
		t.Fatalf("rename box = %+v, want text=foo allSel=true", m.rename)
	}
	if v := viewText(m); !strings.Contains(v, "Rename") || !strings.Contains(v, "foo") {
		t.Fatalf("view missing rename box:\n%s", v)
	}

	// Typing replaces pre-selected text ("foo" -> "baz").
	for _, ch := range "baz" {
		next, _ := m.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m = next.(Model)
	}
	if string(m.rename.text) != "baz" || m.rename.allSel {
		t.Fatalf("after typing: text=%q allSel=%v", string(m.rename.text), m.rename.allSel)
	}

	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: pressAct("enter")},
		step{when: func(m Model) bool { return strings.HasPrefix(m.status, "renamed to baz") }},
	)
	if got := m.buf.Text(); got != "baz()\nbar(baz)\n" {
		t.Fatalf("buf after rename = %q, want %q", got, "baz()\nbar(baz)\n")
	}
	if !strings.Contains(m.status, "2 edits in 1 file") {
		t.Fatalf("status = %q", m.status)
	}

	// Single Ctrl+Z undoes both edits atomically.
	next, _ := m.Update(key("ctrl+z"))
	m = next.(Model)
	if got := m.buf.Text(); got != renameSrc {
		t.Fatalf("buf after undo = %q, want %q", got, renameSrc)
	}
}

func TestF2MultiFileDocumentChanges(t *testing.T) {
	m, _, cmd := renameModel(t, "docchanges", "")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "n")},
		step{when: hasRenameBox},
	)
	for _, ch := range "qux" {
		next, _ := m.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
		m = next.(Model)
	}
	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: pressAct("enter")},
		step{when: func(m Model) bool { return strings.HasPrefix(m.status, "renamed to qux") }},
	)
	if len(m.tabs) != 2 {
		t.Fatalf("tabs = %d, want 2 (active + modified closed file)", len(m.tabs))
	}
	if m.active != 0 {
		t.Fatalf("active tab = %d, want 0 (stay on active file)", m.active)
	}
	if got := m.tabs[0].buf.Text(); got != "qux()\nbar(foo)\n" {
		t.Fatalf("a.go = %q", got)
	}
	if got := m.tabs[1].buf.Text(); got != "var qux = 1\n" {
		t.Fatalf("other.go = %q", got)
	}
	if !m.tabs[1].buf.Dirty {
		t.Fatalf("other.go tab should be dirty (unsaved)")
	}
	if !strings.Contains(m.status, "2 edits in 2 files") {
		t.Fatalf("status = %q", m.status)
	}
}

func TestF2NoPrepareProviderUsesWordAtCursor(t *testing.T) {
	m, _, cmd := renameModel(t, "noprepare", "")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "n")},
		step{when: hasRenameBox},
	)
	if string(m.rename.text) != "foo" || !m.rename.allSel {
		t.Fatalf("rename box = %+v", m.rename)
	}
}

func TestF2UnsupportedServer(t *testing.T) {
	m, _, cmd := renameModel(t, "none", "")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "n")},
	)
	if m.rename != nil || !strings.Contains(m.status, "does not offer it") {
		t.Fatalf("rename=%v status=%q", m.rename, m.status)
	}
}

func TestF2PrepareNullCannotRename(t *testing.T) {
	m, _, cmd := renameModel(t, "changes", "null")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "n")},
		step{when: func(m Model) bool { return strings.Contains(m.status, "cannot rename") }},
	)
	if m.rename != nil {
		t.Fatalf("rename box should stay closed on prepare=null")
	}
}

func TestF2EscCancelsAndPasteInsertsIntoBox(t *testing.T) {
	m, _, cmd := renameModel(t, "noprepare", "")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "n")},
		step{when: hasRenameBox},
	)
	// Paste goes into the rename box (newlines stripped), not the buffer.
	next, _ := m.Update(tea.PasteMsg{Content: "pasted\nName"})
	m = next.(Model)
	if string(m.rename.text) != "pastedName" {
		t.Fatalf("rename text after paste = %q, want %q", string(m.rename.text), "pastedName")
	}
	if m.buf.Text() != renameSrc {
		t.Fatalf("buffer was modified by paste while rename box was open: %q", m.buf.Text())
	}
	// Esc closes without renaming.
	next, _ = m.Update(key("esc"))
	m = next.(Model)
	if m.rename != nil || m.buf.Text() != renameSrc {
		t.Fatalf("rename=%v buf=%q", m.rename, m.buf.Text())
	}
}

func TestF2EditingKeysInRenameBox(t *testing.T) {
	r := newRenameBox("alpha")
	// Right clears selection and puts cursor at end.
	r.key("right", "")
	if r.allSel || r.cur != 5 {
		t.Fatalf("after right: allSel=%v cur=%d", r.allSel, r.cur)
	}
	r.key("left", "")
	r.key("backspace", "") // deletes 'h' -> "alpa"
	if string(r.text) != "alpa" || r.cur != 3 {
		t.Fatalf("after left+bs: text=%q cur=%d", string(r.text), r.cur)
	}
	r.key("home", "")
	r.key("delete", "") // deletes 'a' -> "lpa"
	if string(r.text) != "lpa" || r.cur != 0 {
		t.Fatalf("after home+del: text=%q cur=%d", string(r.text), r.cur)
	}
	r.key("ctrl+a", "")
	if !r.allSel {
		t.Fatalf("ctrl+a should select all")
	}
	r.key("backspace", "")
	if len(r.text) != 0 || r.cur != 0 || r.allSel {
		t.Fatalf("bs on allSel: text=%q cur=%d allSel=%v", string(r.text), r.cur, r.allSel)
	}
}

func TestF2NonFileAndResourceOpRejected(t *testing.T) {
	for _, mode := range []string{"nonfile", "resourceop"} {
		t.Run(mode, func(t *testing.T) {
			m, _, cmd := renameModel(t, mode, "")
			m = pumpScript(t, m, cmd,
				step{when: ready, act: pressAct("ctrl+k", "n")},
				step{when: hasRenameBox},
			)
			next, _ := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
			m = next.(Model)
			m = pumpScript(t, m, nil,
				step{when: func(Model) bool { return true }, act: pressAct("enter")},
				step{when: func(m Model) bool { return strings.HasPrefix(m.status, "rename failed:") }},
			)
			if m.buf.Text() != renameSrc {
				t.Fatalf("%s mutated buffer: %q", mode, m.buf.Text())
			}
		})
	}
}

func TestF2StaleReplyDroppedAfterMove(t *testing.T) {
	m, _, cmd := renameModel(t, "changes", "")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "n")},
		step{when: hasRenameBox},
	)
	next, _ := m.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	m = next.(Model)
	// Submit rename and capture the async command without delivering it yet.
	next, renameCmd := m.Update(key("enter"))
	m = next.(Model)
	if renameCmd == nil {
		t.Fatalf("expected rename command, status=%q", m.status)
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- renameCmd() }()
	var reply tea.Msg
	select {
	case reply = <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for rename reply")
	}
	// Move cursor before reply arrives -> stale reply must be dropped.
	next, _ = m.Update(key("right"))
	m = next.(Model)
	next, _ = m.Update(reply)
	m = next.(Model)
	if m.buf.Text() != renameSrc {
		t.Fatalf("stale rename reply mutated buffer: %q", m.buf.Text())
	}
}

func TestF2NarrowTerminalNoPanic(t *testing.T) {
	m, _, cmd := renameModel(t, "noprepare", "")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "n")},
		step{when: hasRenameBox},
	)
	for _, w := range []int{10, 20, 40, 80} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 10})
		m = next.(Model)
		out := m.render()
		wantW := m.treeWidth() + 1 + m.editorWidth()
		for _, line := range strings.Split(out, "\n") {
			if ansi.StringWidth(line) > wantW {
				t.Fatalf("width=%d: line overflowed (%d > %d cells): %q", w, ansi.StringWidth(line), wantW, line)
			}
		}
	}
}
