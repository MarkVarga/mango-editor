package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
)

func formatModel(t *testing.T, mode string) (Model, string, tea.Cmd) {
	t.Helper()
	t.Setenv(lsptest.FormatEnvVar, mode)
	return defModel(t, "one", map[string]string{"a.go": "foo()\n"})
}

func TestFormatAppliesEditsAndUndoesAtomically(t *testing.T) {
	m, _, cmd := formatModel(t, "edits")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "=")},
		step{when: func(m Model) bool { return m.status == "formatted" }},
	)
	if got := m.buf.Text(); got != "formatted()\n" {
		t.Fatalf("buf after format = %q, want %q", got, "formatted()\n")
	}
	// Single Ctrl+Z reverts the formatting edit.
	m = press(t, m, "ctrl+z")
	if got := m.buf.Text(); got != "foo()\n" {
		t.Fatalf("buf after undo = %q, want %q", got, "foo()\n")
	}
}

func TestFormatAlreadyFormattedAndUnsupportedAndError(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		m, _, cmd := formatModel(t, "empty")
		m = pumpScript(t, m, cmd,
			step{when: ready, act: pressAct("ctrl+k", "=")},
			step{when: func(m Model) bool { return m.status == "already formatted" }},
		)
		if m.buf.Dirty {
			t.Fatal("already-formatted document should stay clean")
		}
	})

	t.Run("unsupported", func(t *testing.T) {
		m, _, cmd := formatModel(t, "none")
		m = pumpScript(t, m, cmd,
			step{when: ready, act: pressAct("ctrl+k", "=")},
			step{when: func(m Model) bool { return strings.Contains(m.status, "does not support formatting") }},
		)
	})

	t.Run("error", func(t *testing.T) {
		m, _, cmd := formatModel(t, "error")
		m = pumpScript(t, m, cmd,
			step{when: ready, act: pressAct("ctrl+k", "=")},
			step{when: func(m Model) bool { return strings.Contains(m.status, "format failed") }},
		)
	})

	t.Run("timeout", func(t *testing.T) {
		m, _, cmd := formatModel(t, "slow")
		m.formatTimeout = 150 * time.Millisecond
		m = pumpScript(t, m, cmd,
			step{when: ready, act: pressAct("ctrl+k", "=")},
			step{when: func(m Model) bool { return m.status == "format timed out" }},
		)
	})
}

func TestFormatDropsStaleReplyAfterEdit(t *testing.T) {
	m, _, cmd := formatModel(t, "edits")
	m = pumpScript(t, m, cmd, step{when: ready})
	// Trigger format, then edit the buffer before applying the reply.
	next, fmtCmd := m.Update(key("ctrl+k"))
	m = next.(Model)
	next, fmtCmd = m.Update(key("="))
	m = next.(Model)
	if fmtCmd == nil {
		t.Fatal("expected format cmd")
	}
	// User types while format is in flight.
	m = press(t, m, "X")
	want := m.buf.Text()

	// Late reply arrives -> must be dropped because version changed.
	msg := fmtCmd()
	next, _ = m.Update(msg)
	m = next.(Model)
	if got := m.buf.Text(); got != want {
		t.Fatalf("stale format reply applied: got %q, want %q", got, want)
	}
}

func TestFormatOnSaveFormatsAndSaves(t *testing.T) {
	m, dir, cmd := formatModel(t, "edits")
	m.cfg.FormatOnSave = true
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+s")},
		step{when: func(m Model) bool { return strings.HasPrefix(m.status, "saved ") }},
	)
	if got := m.buf.Text(); got != "formatted()\n" {
		t.Fatalf("buf after format-on-save = %q, want %q", got, "formatted()\n")
	}
	if m.buf.Dirty {
		t.Fatal("expected clean buffer after format-on-save")
	}
	disk, err := os.ReadFile(filepath.Join(dir, "a.go"))
	if err != nil || string(disk) != "formatted()\n" {
		t.Fatalf("disk = %q err=%v, want %q", string(disk), err, "formatted()\n")
	}
}

func TestFormatOnSaveStillSavesWhenFormatterErrors(t *testing.T) {
	m, dir, cmd := formatModel(t, "error")
	m.cfg.FormatOnSave = true
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("X", "ctrl+s")},
		step{when: func(m Model) bool { return strings.HasPrefix(m.status, "saved ") }},
	)
	if m.buf.Dirty {
		t.Fatal("expected save to succeed even when formatter errors")
	}
	disk, err := os.ReadFile(filepath.Join(dir, "a.go"))
	if err != nil || string(disk) != "Xfoo()\n" {
		t.Fatalf("disk = %q err=%v, want %q", string(disk), err, "Xfoo()\n")
	}
}
