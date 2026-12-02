package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"vsgo/internal/lsp"
	"vsgo/internal/lsp/lsptest"
)

func TestMain(m *testing.M) {
	lsptest.MaybeRun()
	os.Exit(m.Run())
}

// withFakeServer makes every known file type start the fake server in mode.
func withFakeServer(t *testing.T, m Model, mode string) {
	t.Helper()
	t.Setenv(lsptest.EnvVar, mode)
	m.lsp.resolve = func(lsp.ServerSpec) (string, error) { return os.Args[0], nil }
	t.Cleanup(m.lsp.shutdownAll)
}

// pumpUntil runs cmd and every command that follows from it, feeding their
// messages into the model, until cond holds or 5s pass.
func pumpUntil(t *testing.T, m Model, cmd tea.Cmd, cond func(Model) bool) Model {
	t.Helper()
	msgs := make(chan tea.Msg, 64)
	launch := func(c tea.Cmd) {
		if c != nil {
			go func() { msgs <- c() }()
		}
	}
	launch(cmd)
	deadline := time.After(5 * time.Second)
	for !cond(m) {
		select {
		case msg := <-msgs:
			switch msg := msg.(type) {
			case nil, tea.QuitMsg:
			case tea.BatchMsg:
				for _, c := range msg {
					launch(c)
				}
			default:
				next, c := m.Update(msg)
				m = next.(Model)
				launch(c)
			}
		case <-deadline:
			t.Fatalf("condition not met within 5s; status=%q view:\n%s", m.status, m.View())
		}
	}
	return m
}

// openViaTree selects name in the tree and presses Enter, returning the cmd.
func openViaTree(t *testing.T, m Model, name string) (Model, tea.Cmd) {
	t.Helper()
	for i, n := range m.tree.Visible() {
		if n.Name == name {
			m.treeSel = i
		}
	}
	next, cmd := m.Update(key(tea.KeyEnter))
	return next.(Model), cmd
}

func TestMissingServerShowsHint(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	m = update(t, m, tea.WindowSizeMsg{Width: 200, Height: 24})
	m, cmd := openViaTree(t, m, "a.go")
	m = runCmds(t, m, cmd, 0)
	if v := m.View(); !strings.Contains(v, "go install golang.org/x/tools/gopls@latest") {
		t.Fatalf("no install hint in view:\n%s", v)
	}
	m = update(t, m, runes("y"))
	m = update(t, m, key(tea.KeyCtrlS))
	if got, _ := os.ReadFile(filepath.Join(dir, "a.go")); string(got) != "yx" {
		t.Fatalf("disk = %q", got)
	}
}

func TestDiagnosticsShowInGutter(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "package a\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	m = pumpUntil(t, m, cmd, func(m Model) bool { return len(m.diagnosticsAt(0)) > 0 })
	v := m.View()
	if !strings.Contains(v, "●") {
		t.Fatalf("no gutter marker:\n%s", v)
	}
	if !strings.Contains(v, lsptest.DiagnosticMessage) {
		t.Fatalf("cursor-line diagnostic not in status:\n%s", v)
	}
}

func TestDiagnosticsColumnsConverted(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "aő😀b"})
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	m = pumpUntil(t, m, cmd, func(m Model) bool { return len(m.diagnosticsAt(0)) > 0 })
	if d := m.diagnosticsAt(0)[0]; d.col != 3 {
		t.Fatalf("col = %d, want 3 (UTF-16 %d)", d.col, lsptest.DiagnosticChar)
	}
}

func TestServerExitShowsState(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	m = update(t, m, tea.WindowSizeMsg{Width: 160, Height: 24})
	withFakeServer(t, m, "crash")
	m, cmd := openViaTree(t, m, "a.go")
	m = pumpUntil(t, m, cmd, func(m Model) bool { return strings.Contains(m.View(), "exited") })
	m = update(t, m, runes("y"))
	m = update(t, m, key(tea.KeyCtrlS))
	if got, _ := os.ReadFile(filepath.Join(dir, "a.go")); string(got) != "yx" {
		t.Fatalf("disk = %q", got)
	}
}

func TestEditsReachServer(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "x"})
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	m = pumpUntil(t, m, cmd, func(m Model) bool { return len(m.diagnosticsAt(0)) > 0 })
	m = update(t, m, runes("y"))
	if m.lspVersion != m.buf.Version {
		t.Fatalf("server has version %d, buffer %d", m.lspVersion, m.buf.Version)
	}
}
