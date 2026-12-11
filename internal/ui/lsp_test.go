package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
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
			t.Fatalf("condition not met within 5s; status=%q view:\n%s", m.status, viewText(m))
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
	next, cmd := m.Update(key("enter"))
	return next.(Model), cmd
}

func TestMissingServerShowsHint(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	m = update(t, m, tea.WindowSizeMsg{Width: 200, Height: 24})
	m, cmd := openViaTree(t, m, "a.go")
	m = runCmds(t, m, cmd, 0)
	if v := viewText(m); !strings.Contains(v, "go install golang.org/x/tools/gopls@latest") {
		t.Fatalf("no install hint in view:\n%s", v)
	}
	m = update(t, m, runes("y"))
	m = update(t, m, key("ctrl+s"))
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
	v := viewText(m)
	if !strings.Contains(v, "●") {
		t.Fatalf("no gutter marker:\n%s", v)
	}
	// Diagnostics are shown in the floating popup (Ctrl+K e), not dumped into the status bar.
	if strings.Contains(v, lsptest.DiagnosticMessage) {
		t.Fatalf("diagnostic should not crowd status bar before Ctrl+K e:\n%s", v)
	}
	m = press(t, m, "ctrl+k", "e")
	if !strings.Contains(viewText(m), lsptest.DiagnosticMessage) {
		t.Fatalf("diagnostic popup missing message:\n%s", viewText(m))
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
	m = pumpUntil(t, m, cmd, func(m Model) bool { return strings.Contains(viewText(m), "exited") })
	m = update(t, m, runes("y"))
	m = update(t, m, key("ctrl+s"))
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

func TestHungServerDoesNotBlockEditing(t *testing.T) {
	big := strings.Repeat("// a long comment line to make the file big enough\n", 3000) // ~150 KB
	m, dir := newTestModel(t, map[string]string{"a.go": big})
	withFakeServer(t, m, "hang")
	m, cmd := openViaTree(t, m, "a.go")
	m = pumpUntil(t, m, cmd, func(m Model) bool { return m.lsp.state["gopls"] == "ready" })
	done := make(chan Model)
	go func() {
		mm := update(t, m, runes("abc"))
		done <- update(t, mm, key("ctrl+s"))
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("editor blocked by a server that stopped reading")
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.go")); !strings.HasPrefix(string(got), "abc//") {
		t.Fatal("save did not reach the disk")
	}
}

func TestMultilineDiagnosticKeepsLayout(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	m = openFile(t, m, dir, "a.go")
	m.lsp.diags[m.bufKey] = []lsp.Diagnostic{{Message: "not enough arguments in call to f\n\thave ()\n\twant (int)", Severity: 1}}
	m = press(t, m, "ctrl+k", "e")
	v := viewText(m)
	if n := len(strings.Split(v, "\n")); n != 24 {
		t.Fatalf("view has %d lines, want 24", n)
	}
	if !strings.Contains(v, "not enough arguments in call to f") || !strings.Contains(v, "want (int)") {
		t.Fatalf("multiline diagnostic popup missing content:\n%s", v)
	}
}

// Ctrl+Q while a server is still starting must not leave it running:
// on Windows a child process outlives the editor.
func TestQuitWhileServerStartingStopsIt(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	withFakeServer(t, m, "slowinit")
	m = openFile(t, m, dir, "a.go")
	start := m.syncLSP()
	if start == nil {
		t.Fatal("no start command")
	}
	started := make(chan tea.Msg, 1)
	go func() { started <- start() }()
	time.Sleep(150 * time.Millisecond) // server is inside its slow initialize
	_, quit := m.Update(key("ctrl+q"))
	quitDone := make(chan tea.Msg, 1)
	go func() { quitDone <- quit() }()
	select {
	case msg := <-quitDone:
		if _, ok := msg.(tea.QuitMsg); !ok {
			t.Fatalf("quit returned %T", msg)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("quit took longer than 4s")
	}
	select {
	case msg := <-started:
		s := msg.(serverStartedMsg)
		if s.client != nil && !s.client.Exited() {
			t.Fatal("server that finished starting during quit is still running")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("start never returned")
	}
}

// Run with -race: the quit command must not read the clients map while
// Update writes it (a server finishing its start during quit).
func TestQuitDoesNotShareClientMap(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "x"})
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	m = pumpUntil(t, m, cmd, func(m Model) bool { return m.lsp.state["gopls"] == "ready" })
	_, quit := m.Update(key("ctrl+q"))
	done := make(chan struct{})
	go func() { quit(); close(done) }()
	for i := 0; i < 50; i++ {
		m.Update(serverStartedMsg{name: fmt.Sprint("other", i), client: m.lsp.clients["gopls"]})
	}
	<-done
}

// step is one stage of pumpScript: once when holds, act runs on the model.
type step struct {
	when func(Model) bool
	act  func(Model) (Model, tea.Cmd)
}

// pumpScript is pumpUntil with actions in between, all in ONE message loop,
// so no command started earlier is orphaned (its message would be lost).
func pumpScript(t *testing.T, m Model, cmd tea.Cmd, steps ...step) Model {
	t.Helper()
	msgs := make(chan tea.Msg, 64)
	launch := func(c tea.Cmd) {
		if c != nil {
			go func() { msgs <- c() }()
		}
	}
	launch(cmd)
	deadline := time.After(5 * time.Second)
	for len(steps) > 0 {
		if steps[0].when(m) {
			var c tea.Cmd
			if steps[0].act != nil {
				m, c = steps[0].act(m)
			}
			launch(c)
			steps = steps[1:]
			continue
		}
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
			t.Fatalf("step %d not reached within 5s; status=%q", len(steps), m.status)
		}
	}
	return m
}

func TestCloseTabSendsDidClose(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "x"})
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	key_ := m.bufKey
	m = pumpScript(t, m, cmd,
		step{when: func(m Model) bool { return len(m.lsp.diags[key_]) > 0 }, act: func(m Model) (Model, tea.Cmd) {
			next, c := chordUpdate(m, "ctrl+k", "w")
			return next.(Model), c
		}},
		step{when: func(m Model) bool {
			d, ok := m.lsp.diags[key_]
			return len(m.tabs) == 0 && ok && len(d) == 0 // the fake server answers didClose with empty diagnostics
		}},
	)
}

func TestLateServerSyncsAllTabs(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x", "b.go": "y"})
	withFakeServer(t, m, "slowinit")
	m, cmd := openViaTree(t, m, "a.go")                            // starts the server
	if err := m.OpenFile(filepath.Join(dir, "b.go")); err != nil { // opened before the server is ready
		t.Fatal(err)
	}
	m = pumpUntil(t, m, cmd, func(m Model) bool {
		return len(m.lsp.diags[m.tabs[0].bufKey]) > 0 && len(m.lsp.diags[m.tabs[1].bufKey]) > 0
	})
}

func TestTSXStartsESLintAndMergesDiagnostics(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"App.tsx": "export const App = () => <div />;\n"})
	withFakeServer(t, m, "ok")
	m, cmd := openViaTree(t, m, "App.tsx")
	key_ := m.bufKey
	m = pumpUntil(t, m, cmd, func(m Model) bool {
		return m.lsp.clients["typescript-language-server"] != nil &&
			m.lsp.clients["vscode-eslint-language-server"] != nil &&
			len(m.lsp.diags[key_]) == 2
	})
	if st := m.serverStatus(120); !strings.Contains(st, "typescript-language-server: ready") || !strings.Contains(st, "eslint: ready") {
		t.Fatalf("serverStatus = %q, want both servers ready", st)
	}
}

func TestRestartLSPs(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{
		"a.go": "package a\n",
		"b.go": "package b\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})
	withFakeServer(t, m, "ok")

	m, cmd := openViaTree(t, m, "a.go")
	if err := m.OpenFile(filepath.Join(dir, "b.go")); err != nil {
		t.Fatal(err)
	}
	m = pumpUntil(t, m, cmd, func(m Model) bool {
		return m.lsp.clients["gopls"] != nil &&
			len(m.lsp.diags[m.tabs[0].bufKey]) > 0 &&
			len(m.lsp.diags[m.tabs[1].bufKey]) > 0
	})
	oldClient := m.lsp.clients["gopls"]

	// Trigger Ctrl+K l r to restart LSPs.
	next, _ := m.Update(key("ctrl+k"))
	m = next.(Model)
	next, _ = m.Update(runes("l"))
	m = next.(Model)
	next, restartCmd := m.Update(runes("r"))
	m = next.(Model)

	// Stale diagnostics and client references are cleared immediately, and status bar shows stopping.
	if len(m.lsp.diags) != 0 {
		t.Fatalf("expected stale diagnostics cleared on restart, got %+v", m.lsp.diags)
	}
	if m.lsp.clients["gopls"] != nil {
		t.Fatal("expected old client removed immediately on restart")
	}
	if m.lsp.state["gopls"] != "stopping" {
		t.Fatalf("expected gopls state 'stopping' after restart, got %q", m.lsp.state["gopls"])
	}
	if st := m.serverStatus(120); !strings.Contains(st, "gopls: stopping") {
		t.Fatalf("serverStatus = %q, want 'gopls: stopping'", st)
	}
	if !strings.Contains(m.status, "stopping") {
		t.Fatalf("status = %q, want stopping message", m.status)
	}

	// Stale exit/diagnostic messages from the previous client must be ignored.
	next, _ = m.Update(serverExitedMsg{name: "gopls", client: oldClient})
	m = next.(Model)
	if m.lsp.state["gopls"] != "stopping" {
		t.Fatalf("stale exit overwrote state: %q", m.lsp.state["gopls"])
	}
	next, _ = m.Update(diagnosticsMsg{
		name:   "gopls",
		client: oldClient,
		params: lsp.PublishDiagnosticsParams{
			URI:         lsp.PathToURI(m.tabs[0].buf.Path),
			Diagnostics: []lsp.Diagnostic{{Message: "stale"}},
		},
	})
	m = next.(Model)
	if len(m.lsp.diags) != 0 {
		t.Fatalf("stale diagnostics from old client should be ignored: %+v", m.lsp.diags)
	}

	// Pump restart commands: old client shuts down -> starting -> new client ready & re-syncs both tabs.
	m = pumpUntil(t, m, restartCmd, func(m Model) bool {
		c := m.lsp.clients["gopls"]
		return c != nil && c != oldClient &&
			oldClient.Exited() &&
			len(m.lsp.diags[m.tabs[0].bufKey]) > 0 &&
			len(m.lsp.diags[m.tabs[1].bufKey]) > 0
	})
	if st := m.serverStatus(120); !strings.Contains(st, "gopls: ready") {
		t.Fatalf("serverStatus after restart = %q, want 'gopls: ready'", st)
	}
	if m.status != "gopls restarted" {
		t.Fatalf("status after restart = %q, want 'gopls restarted'", m.status)
	}

	// Restarting with no open LSP-backed tabs reports a clear status.
	m2, _ := newTestModel(t, map[string]string{"notes.txt": "hello\n"})
	m2 = press(t, m2, "ctrl+k", "l", "r")
	if !strings.Contains(m2.status, "no active language servers") {
		t.Fatalf("empty restart status = %q", m2.status)
	}
}
