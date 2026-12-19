package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
)

const sigSrc = "package a\n\nfunc main() {\n\tadd\n}\n"

func sigModel(t *testing.T, mode string) (Model, string, tea.Cmd) {
	t.Helper()
	t.Setenv(lsptest.SigEnvVar, mode)
	t.Setenv(lsptest.CompletionEnvVar, "null")
	return defModel(t, "one", map[string]string{"a.go": sigSrc})
}

func hasSig(m Model) bool { return m.sig != nil }

func typeTextAct(s string) func(Model) (Model, tea.Cmd) {
	return func(m Model) (Model, tea.Cmd) {
		var cmds []tea.Cmd
		for _, r := range s {
			next, c := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			m = next.(Model)
			cmds = append(cmds, c)
		}
		return m, tea.Batch(cmds...)
	}
}

func TestSigTriggerOnOpenParenAndCommaAdvancesParam(t *testing.T) {
	m, _, cmd := sigModel(t, "one")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: func(m Model) (Model, tea.Cmd) {
			// Move to end of "\tadd" on line 3.
			m.cur.Line, m.cur.Col = 3, 4
			return typeTextAct("(")(m)
		}},
		step{when: hasSig},
	)
	if m.sig.help.ActiveParameter != 0 {
		t.Fatalf("activeParameter = %d, want 0", m.sig.help.ActiveParameter)
	}
	if v := viewText(m); !strings.Contains(v, "add(a int, b string) bool") || !strings.Contains(v, "adds a and b") {
		t.Fatalf("view missing signature help:\n%s", v)
	}

	// Typing "1," updates activeParameter to 1.
	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: typeTextAct("1,")},
		step{when: func(m Model) bool { return m.sig != nil && m.sig.help.ActiveParameter == 1 }},
	)

	// Typing ")" closes signature help.
	next, _ := m.Update(tea.KeyPressMsg{Code: ')', Text: ")"})
	m = next.(Model)
	if m.sig != nil {
		t.Fatalf("expected signature help to close on ')'")
	}
}

func TestSigManualChordAndEscCloses(t *testing.T) {
	m, _, cmd := sigModel(t, "one")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
		step{when: hasSig},
	)
	next, _ := m.Update(key("esc"))
	m = next.(Model)
	if m.sig != nil {
		t.Fatalf("expected Esc to close signature help")
	}
}

func TestSigDirectKeybindsOnDemand(t *testing.T) {
	for _, stroke := range []string{"ctrl+shift+space", "alt+shift+space", "alt+p"} {
		t.Run(stroke, func(t *testing.T) {
			m, _, cmd := sigModel(t, "one")
			m = pumpScript(t, m, cmd,
				step{when: ready, act: pressAct(stroke)},
				step{when: hasSig},
			)
			if v := viewText(m); !strings.Contains(v, "add(a int, b string) bool") {
				t.Fatalf("%s: view missing signature help:\n%s", stroke, v)
			}
		})
	}
}

func TestSigOverloadsCycleWithAltUpDown(t *testing.T) {
	m, _, cmd := sigModel(t, "overloads")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
		step{when: hasSig},
	)
	if m.sig.active != 0 || !strings.Contains(viewText(m), "1/2") {
		t.Fatalf("initial active=%d view:\n%s", m.sig.active, viewText(m))
	}
	next, _ := m.Update(key("alt+down"))
	m = next.(Model)
	if m.sig.active != 1 || !strings.Contains(viewText(m), "2/2") || !strings.Contains(viewText(m), "loud bool") {
		t.Fatalf("after alt+down: active=%d view:\n%s", m.sig.active, viewText(m))
	}
	next, _ = m.Update(key("alt+up"))
	m = next.(Model)
	if m.sig.active != 0 {
		t.Fatalf("after alt+up: active=%d, want 0", m.sig.active)
	}
}

func TestSigOffsetParameterHighlight(t *testing.T) {
	m, _, cmd := sigModel(t, "offsets")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
		step{when: hasSig},
	)
	if v := viewText(m); !strings.Contains(v, "fn(x int, y int)") {
		t.Fatalf("view missing offset signature:\n%s", v)
	}
}

func TestSigUnsupportedServer(t *testing.T) {
	m, _, cmd := sigModel(t, "none")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
	)
	if m.sig != nil || !strings.Contains(m.status, "does not offer it") {
		t.Fatalf("sig=%v status=%q", m.sig, m.status)
	}
}

func TestSigClosesOnLineChange(t *testing.T) {
	m, _, cmd := sigModel(t, "one")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
		step{when: hasSig},
	)
	next, _ := m.Update(key("down"))
	m = next.(Model)
	if m.sig != nil {
		t.Fatalf("expected signature help to close when moving to another line")
	}
}

func TestSigNarrowTerminalNoOverflow(t *testing.T) {
	m, _, cmd := sigModel(t, "overloads")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
		step{when: hasSig},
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
