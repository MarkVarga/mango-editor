package ui

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/MarkVarga/mango-editor/internal/lsp"
)

type fakeServerInstaller struct {
	mu        sync.Mutex
	installed map[string]string // mason name -> exe
	exe       string            // what Install produces
	err       error
	calls     []string
}

func (f *fakeServerInstaller) Installed(name string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	exe, ok := f.installed[name]
	return exe, ok
}

func (f *fakeServerInstaller) Install(ctx context.Context, spec lsp.ServerSpec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, spec.Mason)
	if f.err != nil {
		return "", f.err
	}
	if f.installed == nil {
		f.installed = map[string]string{}
	}
	f.installed[spec.Mason] = f.exe
	return f.exe, nil
}

func (f *fakeServerInstaller) LogPath(name string) string { return "C:/logs/install-" + name + ".log" }

func withInstaller(t *testing.T, m Model, f *fakeServerInstaller, fakeMode string) {
	t.Helper()
	if fakeMode != "" {
		t.Setenv("MANGO_FAKE_LSP", fakeMode)
	}
	m.lsp.installer = f
	t.Cleanup(m.lsp.shutdownAll)
}

func TestMissingServerOffersInstall(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "x"})
	withInstaller(t, m, &fakeServerInstaller{}, "")
	m, cmd := openViaTree(t, m, "a.go")
	m = runCmds(t, m, cmd, 0)
	m = update(t, m, windowSize(160))
	if v := viewText(m); !strings.Contains(v, "gopls is not installed") || !strings.Contains(v, "Ctrl+R install") {
		t.Fatalf("no install prompt:\n%s", v)
	}
}

func TestCtrlRInstallsAndStartsServer(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "package a\n"})
	f := &fakeServerInstaller{exe: os.Args[0]}
	withInstaller(t, m, f, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	m = runCmds(t, m, cmd, 0)
	next, cmd := m.Update(key("ctrl+r"))
	m = pumpUntil(t, next.(Model), cmd, func(m Model) bool { return len(m.diagnosticsAt(0)) > 0 })
	if len(f.calls) != 1 || f.calls[0] != "gopls" {
		t.Fatalf("installer calls: %v", f.calls)
	}
	if m.lsp.state["gopls"] != "ready" {
		t.Fatalf("state = %q", m.lsp.state["gopls"])
	}
}

func TestInstallFailureShowsReason(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "x"})
	withInstaller(t, m, &fakeServerInstaller{err: errors.New("gopls needs go (the Go toolchain), which is not installed")}, "")
	m, cmd := openViaTree(t, m, "a.go")
	m = runCmds(t, m, cmd, 0)
	next, cmd := m.Update(key("ctrl+r"))
	m = pumpUntil(t, next.(Model), cmd, func(m Model) bool { return strings.HasPrefix(m.lsp.state["gopls"], "install failed") })
	m = update(t, m, windowSize(220))
	if v := viewText(m); !strings.Contains(v, "needs go") || !strings.Contains(v, "install-gopls.log") {
		t.Fatalf("failure reason or log missing:\n%s", v)
	}
	m = update(t, m, runes("y")) // editing still works
	if m.buf.Text() != "yx" {
		t.Fatalf("text = %q", m.buf.Text())
	}
}

func TestEscDismissesPrompt(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x", "b.go": "y"})
	f := &fakeServerInstaller{}
	withInstaller(t, m, f, "")
	m, cmd := openViaTree(t, m, "a.go")
	m = runCmds(t, m, cmd, 0)
	m = update(t, m, key("esc"))
	m = update(t, m, windowSize(160))
	if v := viewText(m); strings.Contains(v, "Ctrl+R install") {
		t.Fatalf("prompt still shown:\n%s", v)
	}
	m = openFile(t, m, dir, "b.go")
	m = update(t, m, windowSize(160))
	if v := viewText(m); strings.Contains(v, "Ctrl+R install") {
		t.Fatal("prompt came back for another file of the same language")
	}
	m = update(t, m, key("ctrl+r"))
	if len(f.calls) != 0 {
		t.Fatal("Ctrl+R installed after the prompt was dismissed")
	}
}

func TestPromptDoesNotStealKeys(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x", "n.txt": "t"})
	f := &fakeServerInstaller{}
	withInstaller(t, m, f, "")
	m, cmd := openViaTree(t, m, "a.go")
	m = runCmds(t, m, cmd, 0)
	m = update(t, m, runes("q"))
	if m.buf.Text() != "qx" {
		t.Fatalf("typing with the prompt showing: %q", m.buf.Text())
	}
	m = update(t, m, key("ctrl+s"))
	m = openFile(t, m, dir, "n.txt") // no server for .txt
	m = update(t, m, key("ctrl+r"))
	if len(f.calls) != 0 || m.buf.Text() != "t" {
		t.Fatalf("Ctrl+R without a prompt: calls %v text %q", f.calls, m.buf.Text())
	}
}

func TestInstalledServerIsUsedWithoutPrompt(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "package a\n"})
	withInstaller(t, m, &fakeServerInstaller{installed: map[string]string{"gopls": os.Args[0]}}, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	m = pumpUntil(t, m, cmd, func(m Model) bool { return m.lsp.state["gopls"] == "ready" })
	if strings.Contains(viewText(m), "Ctrl+R install") {
		t.Fatal("prompt shown for an installed server")
	}
}

func TestInstallFailureKeepsLogPathVisible(t *testing.T) {
	for _, width := range []int{80, 120} {
		m, _ := newTestModel(t, map[string]string{"a.go": "x"})
		long := "unlinkat C:/Users/someone/AppData/Local/mango/servers/gopls/v0.24.0-123/bin/gopls.exe: Access is denied. " + strings.Repeat("more detail ", 8)
		withInstaller(t, m, &fakeServerInstaller{err: errors.New(long)}, "")
		m, cmd := openViaTree(t, m, "a.go")
		m = runCmds(t, m, cmd, 0)
		next, cmd := m.Update(key("ctrl+r"))
		m = pumpUntil(t, next.(Model), cmd, func(m Model) bool { return strings.HasPrefix(m.lsp.state["gopls"], "install failed") })
		m = update(t, m, windowSize(width))
		v := viewText(m)
		if !strings.Contains(v, "install-gopls.log") || !strings.Contains(v, "install failed") {
			t.Fatalf("width %d: log path not visible:\n%s", width, v)
		}
	}
}

// Another Mango window may have installed the server since the prompt
// appeared: Ctrl+R then just starts it.
func TestCtrlRStartsServerInstalledMeanwhile(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "package a\n"})
	f := &fakeServerInstaller{}
	withInstaller(t, m, f, "ok")
	m, cmd := openViaTree(t, m, "a.go")
	m = runCmds(t, m, cmd, 0)
	f.mu.Lock()
	f.installed = map[string]string{"gopls": os.Args[0]}
	f.mu.Unlock()
	next, cmd := m.Update(key("ctrl+r"))
	m = pumpUntil(t, next.(Model), cmd, func(m Model) bool { return m.lsp.state["gopls"] == "ready" })
	if len(f.calls) != 0 {
		t.Fatalf("installed again: %v", f.calls)
	}
}

func TestEscWithPromptKeepsWorkingAsEscAfterwards(t *testing.T) {
	m, _ := newTestModel(t, map[string]string{"a.go": "abc"})
	withInstaller(t, m, &fakeServerInstaller{}, "")
	m, cmd := openViaTree(t, m, "a.go")
	m = runCmds(t, m, cmd, 0)
	m = update(t, m, key("esc")) // dismisses the prompt
	m = update(t, m, key("shift+right"))
	m = update(t, m, key("esc")) // now clears the selection
	if m.selectedText() != "" {
		t.Fatalf("Esc did not clear the selection: %q", m.selectedText())
	}
}

func TestFitFailureAlwaysKeepsTheLogFile(t *testing.T) {
	log := "C:/Users/someone/AppData/Local/mango/install-lua-language-server.log"
	reason := "download https://github.com/LuaLS/lua-language-server/releases/download/3.19.2/x.zip: 404 Not Found"
	for _, width := range []int{200, 100, 70, 40} {
		got := fitFailure("lua-language-server", reason, log, width)
		if w := len([]rune(got)); w > width {
			t.Errorf("width %d: %d runes: %q", width, w, got)
		}
		if !strings.Contains(got, "install-lua-language-server.log") {
			t.Errorf("width %d: log file missing: %q", width, got)
		}
	}
}
