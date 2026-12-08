package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
)

const actionSrc = "foo()\n"

func actionModel(t *testing.T, mode string) (Model, string, tea.Cmd) {
	t.Helper()
	t.Setenv(lsptest.CodeActionEnvVar, mode)
	return defModel(t, "one", map[string]string{"a.go": actionSrc})
}

func hasActions(m Model) bool { return m.actions != nil }

func TestCodeActionDirectEditAndPreferredOrder(t *testing.T) {
	m, _, cmd := actionModel(t, "edits")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "a")},
		step{when: hasActions},
	)
	if len(m.actions.items) != 2 {
		t.Fatalf("got %d actions, want 2", len(m.actions.items))
	}
	// Preferred quickfix must sort first.
	if m.actions.items[0].action.Title != "Fix foo to bar" {
		t.Fatalf("first action = %q, want Fix foo to bar", m.actions.items[0].action.Title)
	}
	if v := viewText(m); !strings.Contains(v, "Code Actions (2)") || !strings.Contains(v, "Fix foo to bar") {
		t.Fatalf("view missing code actions menu:\n%s", v)
	}

	next, _ := m.Update(key("enter"))
	m = next.(Model)
	if m.actions != nil {
		t.Fatalf("menu should close on enter")
	}
	if got := m.buf.Text(); got != "bar()\n" {
		t.Fatalf("buf after action = %q, want %q", got, "bar()\n")
	}
	// Ctrl+Z undoes the code action edit.
	next, _ = m.Update(key("ctrl+z"))
	m = next.(Model)
	if got := m.buf.Text(); got != actionSrc {
		t.Fatalf("buf after undo = %q, want %q", got, actionSrc)
	}
}

func TestCodeActionSecondItemWithDown(t *testing.T) {
	m, _, cmd := actionModel(t, "edits")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "a")},
		step{when: hasActions},
	)
	next, _ := m.Update(key("down"))
	m = next.(Model)
	next, _ = m.Update(key("enter"))
	m = next.(Model)
	if got := m.buf.Text(); got != "refactored()\n" {
		t.Fatalf("buf = %q, want %q", got, "refactored()\n")
	}
}

func TestCodeActionResolve(t *testing.T) {
	m, _, cmd := actionModel(t, "resolve")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "a")},
		step{when: hasActions},
	)
	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: pressAct("enter")},
		step{when: func(m Model) bool { return m.buf.Text() == "resolved()\n" }},
	)
}

func TestCodeActionCommandAppliesServerEdit(t *testing.T) {
	m, _, cmd := actionModel(t, "command")
	// Single pumpScript so serverStartedMsg's waitApplyEdit stays in the same loop.
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "a")},
		step{when: hasActions, act: pressAct("enter")},
		step{when: func(m Model) bool { return m.buf.Text() == "applied()\n" }},
	)
}

func TestCodeActionEmptyAndUnsupported(t *testing.T) {
	m, _, cmd := actionModel(t, "empty")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "a")},
		step{when: func(m Model) bool { return m.status == "no code actions available" }},
	)

	m2, _, cmd2 := actionModel(t, "none")
	m2 = pumpScript(t, m2, cmd2,
		step{when: ready, act: pressAct("ctrl+k", "a")},
	)
	if !strings.Contains(m2.status, "does not offer") {
		t.Fatalf("status = %q", m2.status)
	}
}

func TestCodeActionEscClosesMenu(t *testing.T) {
	m, _, cmd := actionModel(t, "edits")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "a")},
		step{when: hasActions},
	)
	next, _ := m.Update(key("esc"))
	m = next.(Model)
	if m.actions != nil || m.buf.Text() != actionSrc {
		t.Fatalf("actions=%v buf=%q", m.actions, m.buf.Text())
	}
}

func TestCodeActionNarrowTerminalNoOverflow(t *testing.T) {
	m, _, cmd := actionModel(t, "edits")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "a")},
		step{when: hasActions},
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

func TestCodeActionMultiServerUnmodifiedTSX(t *testing.T) {
	t.Setenv(lsptest.CodeActionEnvVar, "edits")
	m, _ := newTestModel(t, map[string]string{"App.tsx": "export const App = () => <div/>;\n"})
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "App.tsx")
	bothReady := func(m Model) bool {
		_, auxOK := m.auxSynced["vscode-eslint-language-server"]
		return m.lspSynced && auxOK &&
			m.lsp.clients["typescript-language-server"] != nil &&
			m.lsp.clients["vscode-eslint-language-server"] != nil
	}
	m = pumpScript(t, m, cmd,
		step{when: bothReady, act: pressAct("ctrl+k", "a")},
		step{when: hasActions},
	)
	if !m.actions.multiServer {
		t.Fatalf("expected multiServer=true for tsx with both servers running, items=%d", len(m.actions.items))
	}
	if len(m.actions.items) != 4 {
		t.Fatalf("got %d actions (want 2 from ts + 2 from eslint)", len(m.actions.items))
	}
	v := viewText(m)
	if !strings.Contains(v, "[ts]") || !strings.Contains(v, "[eslint]") {
		t.Fatalf("view missing server tags [ts]/[eslint]:\n%s", v)
	}
}
