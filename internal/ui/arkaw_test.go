package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/arkaw"
)

type stubArkawInhibitor struct {
	acquires int
	releases int
}

func (s *stubArkawInhibitor) Acquire() error  { s.acquires++; return nil }
func (s *stubArkawInhibitor) Release() error  { s.releases++; return nil }
func (s *stubArkawInhibitor) Backend() string { return "stub" }

func TestArkawCycleAndWorkspaceBadge(t *testing.T) {
	dir := t.TempDir()
	m, err := NewModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.recordState = false
	m.width, m.height = 100, 30
	inh := &stubArkawInhibitor{}
	m.arkaw = arkaw.NewWithInhibitor(arkaw.ModeAuto, inh)
	defer func() { m.Close() }()

	// Initially auto with 0 agents -> no ARKAW badge in top bar.
	bar := m.renderWorkspaceBar()
	if strings.Contains(bar, "ARKAW") {
		t.Fatalf("did not expect ARKAW badge when idle, got: %q", bar)
	}

	send := func(msg tea.KeyPressMsg) {
		next, _ := m.Update(msg)
		m = next.(Model)
	}

	// Cycle via Ctrl+K v w -> ON -> badge appears.
	send(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	send(tea.KeyPressMsg{Code: 'v', Text: "v"})
	send(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if !m.arkaw.Holding() {
		t.Fatal("expected ARKAW to be holding after Ctrl+K v w (auto -> on)")
	}
	bar = m.renderWorkspaceBar()
	if !strings.Contains(bar, "ARKAW") {
		t.Fatalf("expected ARKAW badge when holding, got: %q", bar)
	}

	// Cycle again -> OFF -> badge disappears.
	send(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	send(tea.KeyPressMsg{Code: 'v', Text: "v"})
	send(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if m.arkaw.Holding() {
		t.Fatal("expected ARKAW to release after second Ctrl+K v w (on -> off)")
	}
	bar = m.renderWorkspaceBar()
	if strings.Contains(bar, "ARKAW") {
		t.Fatalf("did not expect ARKAW badge when off, got: %q", bar)
	}
}
