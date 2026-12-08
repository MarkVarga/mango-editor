package lsp_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
)

func TestMain(m *testing.M) {
	lsptest.MaybeRun()
	os.Exit(m.Run())
}

var fakeSpec = lsp.ServerSpec{Name: "fake", Command: "fake", LanguageID: "go"}

func startFake(t *testing.T, mode string) (*lsp.Client, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(lsptest.EnvVar, mode)
	t.Setenv(lsptest.ConfigReplyFile, filepath.Join(dir, "cfg.json"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := lsp.Start(ctx, os.Args[0], fakeSpec, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c.Shutdown(ctx)
	})
	return c, dir
}

func TestInitializeAndDiagnostics(t *testing.T) {
	c, dir := startFake(t, "ok")
	path := filepath.Join(dir, "a.go")
	if err := c.DidOpen(path, "go", 1, "package a"); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-c.Diagnostics():
		if !lsp.SamePath(lsp.URIToPath(p.URI), path) {
			t.Fatalf("uri %s is not %s", p.URI, path)
		}
		if len(p.Diagnostics) != 1 || p.Diagnostics[0].Message != lsptest.DiagnosticMessage {
			t.Fatalf("diagnostics = %+v", p.Diagnostics)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no diagnostics")
	}
}

func TestAnswersServerRequests(t *testing.T) {
	_, dir := startFake(t, "ok")
	// The server sends workspace/configuration after "initialized" and records
	// our reply in cfg.json; wait for it (nothing else orders the two).
	var got []byte
	deadline := time.Now().Add(5 * time.Second)
	for {
		var err error
		if got, err = os.ReadFile(filepath.Join(dir, "cfg.json")); err == nil && len(got) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no reply to workspace/configuration within 5s: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if strings.ReplaceAll(string(got), " ", "") != "[null,null]" {
		t.Fatalf("configuration reply = %s", got)
	}
}

func TestServerExitClosesChannel(t *testing.T) {
	c, _ := startFake(t, "crash")
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-c.Diagnostics():
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("channel not closed after server exit")
		}
	}
}

func TestShutdownStopsProcess(t *testing.T) {
	c, _ := startFake(t, "ok")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	if err := c.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("shutdown too slow")
	}
	if !c.Exited() {
		t.Fatal("process still running")
	}
}

func TestForFileTable(t *testing.T) {
	s, ok := lsp.ForFile("x/a.go")
	if !ok || s.Command != "gopls" || s.LanguageID != "go" {
		t.Fatalf(".go -> %+v %v", s, ok)
	}
	s, ok = lsp.ForFile("App.TSX")
	if !ok || s.Command != "typescript-language-server" || s.LanguageID != "typescriptreact" ||
		len(s.Args) != 1 || s.Args[0] != "--stdio" {
		t.Fatalf(".tsx -> %+v %v", s, ok)
	}
	if _, ok := lsp.ForFile("notes.txt"); ok {
		t.Fatal(".txt should have no server")
	}
}

func TestResolveMissing(t *testing.T) {
	_, err := lsp.Resolve(lsp.ServerSpec{Name: "x", Command: "mango-no-such-server"})
	if !errors.Is(err, lsp.ErrNotInstalled) {
		t.Fatalf("err = %v", err)
	}
}

func TestGoplsIntegration(t *testing.T) {
	spec, _ := lsp.ForFile("a.go")
	exe, err := lsp.Resolve(spec)
	if err != nil {
		t.Skip("gopls not installed")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.22\n"), 0o644)
	src := "package main\n\nfunc main() { x := 1 }\n"
	path := filepath.Join(dir, "main.go")
	os.WriteFile(path, []byte(src), 0o644)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := lsp.Start(ctx, exe, spec, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())
	if err := c.DidOpen(path, "go", 1, src); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case p, ok := <-c.Diagnostics():
			if !ok {
				t.Fatal("gopls exited")
			}
			for _, d := range p.Diagnostics {
				if strings.Contains(d.Message, "x") {
					return
				}
			}
		case <-ctx.Done():
			t.Fatal("no diagnostic about x within 20s")
		}
	}
}

func TestGoplsDefinition(t *testing.T) {
	spec, _ := lsp.ForFile("a.go")
	exe, err := lsp.Resolve(spec)
	if err != nil {
		t.Skip("gopls not installed")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m"+string(rune(10))+string(rune(10))+"go 1.22"+string(rune(10))), 0o644)
	nl := string(rune(10))
	mainSrc := "package main" + nl + nl + "func main() { helper() }" + nl
	helperSrc := "package main" + nl + nl + "func helper() {}" + nl
	mainPath, helperPath := filepath.Join(dir, "main.go"), filepath.Join(dir, "helper.go")
	os.WriteFile(mainPath, []byte(mainSrc), 0o644)
	os.WriteFile(helperPath, []byte(helperSrc), 0o644)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := lsp.Start(ctx, exe, spec, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())
	if err := c.DidOpen(mainPath, "go", 1, mainSrc); err != nil {
		t.Fatal(err)
	}
	for {
		locs, err := c.Definition(ctx, mainPath, lsp.Position{Line: 2, Character: 15}) // on "helper"
		if err != nil {
			t.Fatal(err)
		}
		if len(locs) == 1 && lsp.SamePath(lsp.URIToPath(locs[0].URI), helperPath) && locs[0].Range.Start == (lsp.Position{Line: 2, Character: 5}) {
			return
		}
		select { // gopls may answer empty while it is still loading the module
		case <-ctx.Done():
			t.Fatalf("definition = %+v", locs)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func TestGoplsHover(t *testing.T) {
	spec, _ := lsp.ForFile("a.go")
	exe, err := lsp.Resolve(spec)
	if err != nil {
		t.Skip("gopls not installed")
	}
	dir := t.TempDir()
	nl := string(rune(10))
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m"+nl+nl+"go 1.22"+nl), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "package main" + nl + nl +
		"// Add returns the sum of a and b." + nl +
		"func Add(a, b int) int { return a + b }" + nl + nl +
		"func main() { Add(1, 2) }" + nl
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := lsp.Start(ctx, exe, spec, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())
	if err := c.DidOpen(path, "go", 1, src); err != nil {
		t.Fatal(err)
	}
	var parts []lsp.HoverPart
	for {
		parts, err = c.Hover(ctx, path, lsp.Position{Line: 5, Character: 15}) // on "Add" in main
		if err != nil {
			t.Fatal(err)
		}
		if len(parts) == 1 && parts[0].Kind == "markdown" &&
			strings.Contains(parts[0].Value, "func Add(a int, b int) int") &&
			strings.Contains(parts[0].Value, "Add returns the sum of a and b.") {
			return
		}
		select { // gopls may answer empty while it is still loading the module
		case <-ctx.Done():
			t.Fatalf("hover = %+v", parts)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func TestWritesDoNotBlockOnHungServer(t *testing.T) {
	c, dir := startFake(t, "hang")
	path := filepath.Join(dir, "big.go")
	text := strings.Repeat("// padding line that is long enough\n", 4000) // ~150 KB
	done := make(chan struct{})
	go func() {
		c.DidOpen(path, "go", 1, text)
		for v := 2; v < 10; v++ {
			c.DidChange(path, v, text)
		}
		c.DidSave(path)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("notifications blocked on a server that stopped reading")
	}
}

func TestForFileMasonPackages(t *testing.T) {
	cases := []struct {
		file, command, mason, lang string
		args                       []string
	}{
		{"a.go", "gopls", "gopls", "go", nil},
		{"a.ts", "typescript-language-server", "typescript-language-server", "typescript", []string{"--stdio"}},
		{"a.py", "pyright-langserver", "pyright", "python", []string{"--stdio"}},
		{"a.rs", "rust-analyzer", "rust-analyzer", "rust", nil},
		{"a.lua", "lua-language-server", "lua-language-server", "lua", nil},
		{"a.json", "vscode-json-language-server", "json-lsp", "json", []string{"--stdio"}},
		{"a.scss", "vscode-css-language-server", "css-lsp", "scss", []string{"--stdio"}},
		{"a.html", "vscode-html-language-server", "html-lsp", "html", []string{"--stdio"}},
		{"a.yml", "yaml-language-server", "yaml-language-server", "yaml", []string{"--stdio"}},
		{"a.sh", "bash-language-server", "bash-language-server", "shellscript", []string{"start"}},
		{"a.cpp", "clangd", "clangd", "cpp", nil},
		{"a.h", "clangd", "clangd", "c", nil},
	}
	for _, c := range cases {
		s, ok := lsp.ForFile(c.file)
		if !ok || s.Command != c.command || s.Mason != c.mason || s.LanguageID != c.lang || strings.Join(s.Args, " ") != strings.Join(c.args, " ") {
			t.Errorf("%s -> %+v (ok=%v)", c.file, s, ok)
		}
	}
}

func TestDidCloseSent(t *testing.T) {
	c, dir := startFake(t, "ok")
	path := filepath.Join(dir, "a.go")
	if err := c.DidOpen(path, "go", 1, "package a"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.Diagnostics():
	case <-time.After(5 * time.Second):
		t.Fatal("no diagnostics after didOpen")
	}
	if err := c.DidClose(path); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-c.Diagnostics(): // the fake server clears a closed file's diagnostics
		if !lsp.SamePath(lsp.URIToPath(p.URI), path) || len(p.Diagnostics) != 0 {
			t.Fatalf("after didClose: %s %+v", p.URI, p.Diagnostics)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server never saw didClose")
	}
}

func TestDefinitionAgainstFakeServer(t *testing.T) {
	for _, mode := range []string{"one", "other", "many", "link", "null", "error"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv(lsptest.DefEnvVar, mode)
			c, dir := startFake(t, "ok")
			path := filepath.Join(dir, "a.go")
			c.DidOpen(path, "go", 1, "package a")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			locs, err := c.Definition(ctx, path, lsp.Position{Line: 0, Character: 3})
			lines := func() (out []int) {
				for _, l := range locs {
					out = append(out, l.Range.Start.Line)
				}
				return
			}
			switch mode {
			case "one":
				if err != nil || len(locs) != 1 || !lsp.SamePath(lsp.URIToPath(locs[0].URI), path) || locs[0].Range.Start != (lsp.Position{Line: 2, Character: 5}) {
					t.Fatalf("one: %+v %v", locs, err)
				}
			case "other":
				if err != nil || len(locs) != 1 || filepath.Base(lsp.URIToPath(locs[0].URI)) != lsptest.DefOtherFile || locs[0].Range.Start != (lsp.Position{Line: 3, Character: 1}) {
					t.Fatalf("other: %+v %v", locs, err)
				}
			case "many":
				if err != nil || len(locs) != 2 || filepath.Base(lsp.URIToPath(locs[1].URI)) != lsptest.DefOtherFile {
					t.Fatalf("many (duplicate removed): %+v %v lines %v", locs, err, lines())
				}
			case "link":
				if err != nil || len(locs) != 1 || locs[0].Range.Start != (lsp.Position{Line: 1, Character: 2}) {
					t.Fatalf("link: %+v %v", locs, err)
				}
			case "null":
				if err != nil || len(locs) != 0 {
					t.Fatalf("null: %+v %v", locs, err)
				}
			case "error":
				if err == nil || !strings.Contains(err.Error(), "boom") {
					t.Fatalf("error: %v", err)
				}
			}
		})
	}
}

func TestHoverAgainstFakeServer(t *testing.T) {
	for _, mode := range []string{"markdown", "markedlist", "null", "error"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv(lsptest.HoverEnvVar, mode)
			c, dir := startFake(t, "ok")
			path := filepath.Join(dir, "a.go")
			c.DidOpen(path, "go", 1, "package a")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			parts, err := c.Hover(ctx, path, lsp.Position{Line: 0, Character: 3})
			switch mode {
			case "markdown":
				want := []lsp.HoverPart{{Kind: "markdown", Value: lsptest.HoverMarkdown}}
				if err != nil || !reflect.DeepEqual(parts, want) {
					t.Fatalf("markdown: %+v %v", parts, err)
				}
			case "markedlist":
				want := []lsp.HoverPart{{Kind: "code", Lang: "go", Value: "var x int"}, {Kind: "markdown", Value: "doc"}}
				if err != nil || !reflect.DeepEqual(parts, want) {
					t.Fatalf("markedlist: %+v %v", parts, err)
				}
			case "null":
				if err != nil || len(parts) != 0 {
					t.Fatalf("null: %+v %v", parts, err)
				}
			case "error":
				if err == nil || !strings.Contains(err.Error(), "boom") {
					t.Fatalf("error: %v", err)
				}
			}
		})
	}
}

func TestInitializeAdvertisesHover(t *testing.T) {
	out := filepath.Join(t.TempDir(), "init.json")
	t.Setenv(lsptest.InitParamsFile, out)
	startFake(t, "ok")
	var p struct {
		Capabilities struct {
			TextDocument struct {
				Hover *struct {
					ContentFormat []string `json:"contentFormat"`
				} `json:"hover"`
			} `json:"textDocument"`
		} `json:"capabilities"`
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	if h := p.Capabilities.TextDocument.Hover; h == nil || !reflect.DeepEqual(h.ContentFormat, []string{"markdown", "plaintext"}) {
		t.Fatalf("initialize capabilities: %s", raw)
	}
}

func TestInitializeAdvertisesDefinition(t *testing.T) {
	out := filepath.Join(t.TempDir(), "init.json")
	t.Setenv(lsptest.InitParamsFile, out)
	startFake(t, "ok")
	var p struct {
		Capabilities struct {
			TextDocument struct {
				Definition *struct {
					LinkSupport bool `json:"linkSupport"`
				} `json:"definition"`
			} `json:"textDocument"`
		} `json:"capabilities"`
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	if d := p.Capabilities.TextDocument.Definition; d == nil || !d.LinkSupport {
		t.Fatalf("initialize capabilities: %s", raw)
	}
}

func TestReferencesFakeServer(t *testing.T) {
	ask := func(t *testing.T, mode string) ([]lsp.Location, string, error) {
		t.Setenv(lsptest.RefEnvVar, mode)
		c, dir := startFake(t, "ok")
		path := filepath.Join(dir, "a.go")
		c.DidOpen(path, "go", 1, "package a")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		locs, err := c.References(ctx, path, lsp.Position{Line: 0, Character: 3})
		return locs, path, err
	}
	t.Run("many", func(t *testing.T) {
		locs, path, err := ask(t, "many")
		if err != nil || len(locs) != 3 {
			t.Fatalf("many (duplicate dropped): %+v %v", locs, err)
		}
		want := []struct {
			file string
			pos  lsp.Position
		}{
			{path, lsp.Position{Line: 2, Character: 5}},
			{filepath.Join(filepath.Dir(path), lsptest.DefOtherFile), lsp.Position{Line: 3, Character: 5}},
			{path, lsp.Position{Line: 0, Character: 0}},
		}
		for i, w := range want {
			if !lsp.SamePath(lsp.URIToPath(locs[i].URI), w.file) || locs[i].Range.Start != w.pos {
				t.Errorf("locs[%d] = %+v, want %s %+v", i, locs[i], w.file, w.pos)
			}
		}
	})
	t.Run("null", func(t *testing.T) {
		locs, _, err := ask(t, "null")
		if err != nil || locs != nil {
			t.Fatalf("null: %+v %v", locs, err)
		}
	})
	t.Run("error", func(t *testing.T) {
		_, _, err := ask(t, "error")
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("error: %v", err)
		}
	})
}

func TestInitializeAdvertisesReferences(t *testing.T) {
	out := filepath.Join(t.TempDir(), "init.json")
	t.Setenv(lsptest.InitParamsFile, out)
	startFake(t, "ok")
	var p struct {
		Capabilities struct {
			TextDocument struct {
				References *struct{} `json:"references"`
			} `json:"textDocument"`
		} `json:"capabilities"`
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	if p.Capabilities.TextDocument.References == nil {
		t.Fatalf("initialize capabilities: %s", raw)
	}
}

func TestGoplsReferences(t *testing.T) {
	spec, _ := lsp.ForFile("a.go")
	exe, err := lsp.Resolve(spec)
	if err != nil {
		t.Skip("gopls not installed")
	}
	dir := t.TempDir()
	nl := "\n"
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m"+nl+nl+"go 1.22"+nl), 0o644)
	mainSrc := "package main" + nl + nl + "func main() { helper() }" + nl
	helperSrc := "package main" + nl + nl + "func helper() {}" + nl
	mainPath, helperPath := filepath.Join(dir, "main.go"), filepath.Join(dir, "helper.go")
	os.WriteFile(mainPath, []byte(mainSrc), 0o644)
	os.WriteFile(helperPath, []byte(helperSrc), 0o644)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := lsp.Start(ctx, exe, spec, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())
	if err := c.DidOpen(mainPath, "go", 1, mainSrc); err != nil {
		t.Fatal(err)
	}
	has := func(locs []lsp.Location, file string, pos lsp.Position) bool {
		for _, l := range locs {
			if lsp.SamePath(lsp.URIToPath(l.URI), file) && l.Range.Start == pos {
				return true
			}
		}
		return false
	}
	for {
		locs, err := c.References(ctx, mainPath, lsp.Position{Line: 2, Character: 15}) // on the call "helper"
		if err != nil {
			t.Fatal(err)
		}
		if has(locs, mainPath, lsp.Position{Line: 2, Character: 14}) && has(locs, helperPath, lsp.Position{Line: 2, Character: 5}) {
			return
		}
		select { // gopls may answer empty while it is still loading the module
		case <-ctx.Done():
			t.Fatalf("references = %+v", locs)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func TestCompletionAgainstFakeServer(t *testing.T) {
	for _, mode := range []string{"list", "import", "error"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv(lsptest.CompletionEnvVar, mode)
			logFile := filepath.Join(t.TempDir(), "log")
			t.Setenv(lsptest.CompletionCountFile, logFile)
			c, dir := startFake(t, "ok")
			path := filepath.Join(dir, "a.go")
			c.DidOpen(path, "go", 1, "package a")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			list, err := c.Completion(ctx, path, lsp.Position{Line: 3, Character: 5}, lsp.CompletionTrigger{Kind: 2, Char: "."})
			switch mode {
			case "list":
				if err != nil || list.Incomplete || len(list.Items) != 5 {
					t.Fatalf("list: %+v %v", list, err)
				}
				if it := list.Items[0]; it.Label != "Println" || it.Detail != "func(a ...any) (n int, err error)" || it.Kind != 3 {
					t.Fatalf("first item: %+v", it)
				}
				log, _ := os.ReadFile(logFile)
				if string(log) != "completion 3:5 2 .\n" {
					t.Fatalf("server saw %q", log)
				}
			case "import":
				want := []lsp.TextEdit{{
					Range:   lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1}},
					NewText: "import \"strings\"\n",
				}}
				if err != nil || len(list.Items) != 1 || list.Items[0].Label != "Join" ||
					!reflect.DeepEqual(list.Items[0].AdditionalEdits, want) {
					t.Fatalf("import: %+v %v", list, err)
				}
			case "error":
				if err == nil || !strings.Contains(err.Error(), "boom") {
					t.Fatalf("error: %v", err)
				}
			}
		})
	}
}

func TestResolveCompletion(t *testing.T) {
	t.Setenv(lsptest.CompletionEnvVar, "resolve")
	c, dir := startFake(t, "ok")
	path := filepath.Join(dir, "a.go")
	c.DidOpen(path, "go", 1, "package a")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	list, err := c.Completion(ctx, path, lsp.Position{}, lsp.CompletionTrigger{Kind: 1})
	if err != nil || len(list.Items) != 1 || len(list.Items[0].AdditionalEdits) != 0 {
		t.Fatalf("completion: %+v %v", list, err)
	}
	edits, err := c.ResolveCompletion(ctx, list.Items[0])
	want := []lsp.TextEdit{{
		Range:   lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1}},
		NewText: "import \"strings\"\n",
	}}
	if err != nil || !reflect.DeepEqual(edits, want) {
		t.Fatalf("resolve: %+v %v", edits, err)
	}
	// An item that was not built from a server answer has nothing to send back.
	if _, err := c.ResolveCompletion(ctx, lsp.CompletionItem{Label: "x"}); err == nil {
		t.Fatal("resolving a synthetic item succeeded")
	}
}

func TestCompletionProvider(t *testing.T) {
	t.Setenv(lsptest.CompletionEnvVar, "items")
	c, _ := startFake(t, "ok")
	triggers, resolve, ok := c.CompletionProvider()
	if !ok || !resolve || !reflect.DeepEqual(triggers, []string{"."}) {
		t.Fatalf("provider = %v %v %v", triggers, resolve, ok)
	}
	t.Setenv(lsptest.CompletionEnvVar, "none")
	c, _ = startFake(t, "ok")
	if _, _, ok := c.CompletionProvider(); ok {
		t.Fatal("mode none still advertises completionProvider")
	}
}

func TestCompletionLogOrdersChangeBeforeRequest(t *testing.T) {
	t.Setenv(lsptest.CompletionEnvVar, "incomplete")
	logFile := filepath.Join(t.TempDir(), "log")
	t.Setenv(lsptest.CompletionCountFile, logFile)
	c, dir := startFake(t, "ok")
	path := filepath.Join(dir, "a.go")
	c.DidOpen(path, "go", 1, "pri")
	c.DidChange(path, 2, "prin")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	list, err := c.Completion(ctx, path, lsp.Position{Line: 0, Character: 4}, lsp.CompletionTrigger{Kind: 1})
	if err != nil || !list.Incomplete {
		t.Fatalf("completion: %+v %v", list, err)
	}
	var labels []string
	for _, it := range list.Items {
		labels = append(labels, it.Label)
	}
	// Filtered by "prin" (the text after didChange 2), case-insensitively.
	if !reflect.DeepEqual(labels, []string{"Println", "Printf", "Print"}) {
		t.Fatalf("labels = %v", labels)
	}
	if log, _ := os.ReadFile(logFile); string(log) != "change 2\ncompletion 0:4 1\n" {
		t.Fatalf("log = %q", log)
	}
}

func TestInitializeAdvertisesCompletion(t *testing.T) {
	out := filepath.Join(t.TempDir(), "init.json")
	t.Setenv(lsptest.InitParamsFile, out)
	startFake(t, "ok")
	var p struct {
		Capabilities struct {
			TextDocument struct {
				Completion json.RawMessage `json:"completion"`
			} `json:"textDocument"`
		} `json:"capabilities"`
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	var got, want any
	json.Unmarshal(p.Capabilities.TextDocument.Completion, &got)
	json.Unmarshal([]byte(`{"contextSupport":true,"completionItem":{"snippetSupport":true,"insertReplaceSupport":false,"documentationFormat":["plaintext"],"resolveSupport":{"properties":["additionalTextEdits"]}}}`), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("completion capability: %s", p.Capabilities.TextDocument.Completion)
	}
}

func TestGoplsCompletion(t *testing.T) {
	spec, _ := lsp.ForFile("a.go")
	exe, err := lsp.Resolve(spec)
	if err != nil {
		t.Skip("gopls not installed")
	}
	nl := string(rune(10))
	cases := []struct {
		name, src, prefix, label string
		wantImport               bool
	}{
		{"member", "package main" + nl + nl + "import \"fmt\"" + nl + nl + "func main() { fmt.Pr }" + nl, "fmt.Pr", "Println", false},
		{"unimported", "package main" + nl + nl + "func main() { strings.Jo }" + nl, "strings.Jo", "Join", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m"+nl+nl+"go 1.22"+nl), 0o644); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "main.go")
			if err := os.WriteFile(path, []byte(tc.src), 0o644); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			c, err := lsp.Start(ctx, exe, spec, dir)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Shutdown(context.Background())
			if err := c.DidOpen(path, "go", 1, tc.src); err != nil {
				t.Fatal(err)
			}
			line := 0
			for i, l := range strings.Split(tc.src, nl) {
				if strings.Contains(l, tc.prefix) {
					line = i
					break
				}
			}
			col := strings.Index(strings.Split(tc.src, nl)[line], tc.prefix) + len(tc.prefix)
			pos := lsp.Position{Line: line, Character: col}
			var last lsp.CompletionList
			for attempt := 0; ; attempt++ {
				last, err = c.Completion(ctx, path, pos, lsp.CompletionTrigger{Kind: lsp.TriggerInvoked})
				if err != nil {
					t.Fatal(err)
				}
				for _, it := range last.Items {
					if it.Label != tc.label {
						continue
					}
					if !tc.wantImport {
						return
					}
					for _, e := range it.AdditionalEdits {
						if strings.Contains(e.NewText, `"strings"`) {
							return
						}
					}
				}
				if tc.wantImport && attempt == 0 { // the first reply must already carry the import edit
					t.Fatalf("first reply has no %s with a strings import edit (%d items)", tc.label, len(last.Items))
				}
				select { // gopls may answer empty while it is still loading the module
				case <-ctx.Done():
					t.Fatalf("no %s (import=%v) in %d items; first reply incomplete=%v", tc.label, tc.wantImport, len(last.Items), last.Incomplete)
				case <-time.After(200 * time.Millisecond):
				}
			}
		})
	}
}

func TestServersForFileIncludesESLint(t *testing.T) {
	for _, tc := range []struct {
		file string
		lang string
	}{
		{"App.tsx", "typescriptreact"},
		{"index.ts", "typescript"},
		{"App.jsx", "javascriptreact"},
		{"index.js", "javascript"},
	} {
		specs := lsp.ServersForFile(tc.file)
		if len(specs) != 2 {
			t.Fatalf("%s: got %d servers (%+v), want 2", tc.file, len(specs), specs)
		}
		if specs[0].Name != "typescript-language-server" || specs[0].LanguageID != tc.lang {
			t.Errorf("%s primary: got %+v", tc.file, specs[0])
		}
		if specs[1].Name != "vscode-eslint-language-server" || specs[1].LanguageID != tc.lang || specs[1].Mason != "eslint-lsp" {
			t.Errorf("%s aux: got %+v", tc.file, specs[1])
		}
	}
	if specs := lsp.ServersForFile("main.go"); len(specs) != 1 || specs[0].Name != "gopls" {
		t.Errorf("main.go: got %+v, want [gopls]", specs)
	}
	if specs := lsp.ServersForFile("notes.txt"); len(specs) != 0 {
		t.Errorf("notes.txt: got %+v, want empty", specs)
	}
}

func TestPullDiagnosticsAndESLintConfig(t *testing.T) {
	dir := t.TempDir()
	cfgFile := filepath.Join(dir, "cfg.json")
	t.Setenv(lsptest.EnvVar, "pulldiag")
	t.Setenv(lsptest.ConfigReplyFile, cfgFile)

	specs := lsp.ServersForFile("App.tsx")
	eslintSpec := specs[1]

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := lsp.Start(ctx, os.Args[0], eslintSpec, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown(context.Background())

	if !c.SupportsPullDiagnostics() {
		t.Fatal("expected SupportsPullDiagnostics() == true in pulldiag mode")
	}
	path := filepath.Join(dir, "App.tsx")
	if err := c.DidOpen(path, "typescriptreact", 1, "const x = 1"); err != nil {
		t.Fatal(err)
	}
	items, err := c.PullDiagnostics(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Message != lsptest.PullDiagnosticMessage {
		t.Fatalf("PullDiagnostics = %+v, want [%q]", items, lsptest.PullDiagnosticMessage)
	}

	// Verify ESLint workspace/configuration response contains validate="on".
	deadline := time.Now().Add(2 * time.Second)
	for {
		raw, err := os.ReadFile(cfgFile)
		if err == nil && len(raw) > 0 {
			var cfgs []map[string]any
			if err := json.Unmarshal(raw, &cfgs); err != nil {
				t.Fatalf("invalid config json %s: %v", raw, err)
			}
			if len(cfgs) != 2 || cfgs[0]["validate"] != "on" {
				t.Fatalf("unexpected eslint config reply: %s", raw)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("config reply not written to %s", cfgFile)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
