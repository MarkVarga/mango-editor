package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWriteReadRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteMessage(&buf, map[string]any{"jsonrpc": "2.0", "id": 1}); err != nil {
		t.Fatal(err)
	}
	if err := WriteMessage(&buf, map[string]any{"jsonrpc": "2.0", "id": 2}); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(&buf)
	for _, want := range []string{`"id":1`, `"id":2`} {
		body, err := ReadMessage(r)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), want) {
			t.Fatalf("body %s lacks %s", body, want)
		}
	}
}

func TestReadIgnoresContentType(t *testing.T) {
	msg := "Content-Length: 2\r\nContent-Type: application/vscode-jsonrpc; charset=utf-8\r\n\r\n{}"
	body, err := ReadMessage(bufio.NewReader(strings.NewReader(msg)))
	if err != nil || string(body) != "{}" {
		t.Fatalf("body=%q err=%v", body, err)
	}
}

func TestUTF16RoundTrip(t *testing.T) {
	line := []rune("aő😀b")
	if got := RuneColToUTF16(line, 3); got != 4 {
		t.Fatalf("RuneColToUTF16 = %d, want 4", got)
	}
	if got := UTF16ToRuneCol(line, 4); got != 3 {
		t.Fatalf("UTF16ToRuneCol = %d, want 3", got)
	}
	if got := UTF16ToRuneCol(line, 99); got != 4 {
		t.Fatalf("UTF16ToRuneCol clamp = %d, want 4", got)
	}
}

func TestPathToURIWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows paths")
	}
	if got := PathToURI(`C:\Work\a b\x.go`); got != "file:///C:/Work/a%20b/x.go" {
		t.Fatalf("PathToURI = %s", got)
	}
	a := URIToPath("file:///c%3A/Work/x.go")
	b := URIToPath("file:///C:/Work/x.go")
	if !SamePath(a, b) || !SamePath(b, `C:\Work\x.go`) {
		t.Fatalf("not same: %q %q", a, b)
	}
}

func TestSamePathShortName(t *testing.T) {
	short := t.TempDir()
	if runtime.GOOS != "windows" || !strings.Contains(short, "~") {
		t.Skip("needs a Windows 8.3 short temp path")
	}
	long, err := filepath.EvalSymlinks(short)
	if err != nil || long == short {
		t.Skipf("no long form: %v", err)
	}
	if !SamePath(short, long) {
		t.Fatalf("SamePath(%q, %q) = false", short, long)
	}
}

func TestDidChangeCoalescesQueuedChanges(t *testing.T) {
	c := &Client{wake: make(chan struct{}, 1), done: make(chan struct{})} // no writer running
	for v := 1; v <= 3; v++ {
		c.DidChange("a.go", v, "text")
	}
	c.DidSave("a.go")
	c.DidChange("a.go", 4, "text")
	if len(c.queue) != 3 {
		t.Fatalf("queue length = %d, want 3 (change v3, save, change v4)", len(c.queue))
	}
	if got := c.queue[0].v.(map[string]any)["params"].(map[string]any)["textDocument"].(map[string]any)["version"]; got != 3 {
		t.Fatalf("first queued change has version %v, want 3", got)
	}
}

func TestDidChangeCoalescesAcrossCancelAndOtherURI(t *testing.T) {
	c := &Client{wake: make(chan struct{}, 1), done: make(chan struct{})}
	c.DidChange("a.go", 1, "a1")
	c.DidChange("b.go", 1, "b1")
	c.enqueue(outgoing{cancel: true, v: map[string]any{"jsonrpc": "2.0", "method": "$/cancelRequest", "params": map[string]any{"id": 9}}})
	c.DidChange("a.go", 2, "a2")
	if len(c.queue) != 3 {
		t.Fatalf("queue length = %d, want 3 (a.go v2, b.go v1, cancel)", len(c.queue))
	}
	if got := c.queue[0].v.(map[string]any)["params"].(map[string]any)["textDocument"].(map[string]any)["version"]; got != 2 {
		t.Fatalf("coalesced a.go version = %v, want 2", got)
	}
}

func TestRequestCancellationEnqueuesCancelNotification(t *testing.T) {
	c := &Client{
		pending: map[int]chan response{},
		wake:    make(chan struct{}, 1),
		done:    make(chan struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.request(ctx, "textDocument/completion", map[string]any{})
	if err != context.Canceled {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(c.queue) != 2 {
		t.Fatalf("queue length = %d, want 2 (request + $/cancelRequest)", len(c.queue))
	}
	cancelMsg, ok := c.queue[1].v.(map[string]any)
	if !ok || cancelMsg["method"] != "$/cancelRequest" {
		t.Fatalf("second queued message = %#v, want $/cancelRequest", c.queue[1].v)
	}
	params := cancelMsg["params"].(map[string]any)
	if params["id"] != 1 {
		t.Fatalf("cancel id = %v, want 1", params["id"])
	}
}

func TestParseTextDocumentSync(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want int
	}{
		{"default", `{"capabilities":{}}`, SyncFull},
		{"number full", `{"capabilities":{"textDocumentSync":1}}`, SyncFull},
		{"number incremental", `{"capabilities":{"textDocumentSync":2}}`, SyncIncremental},
		{"object incremental", `{"capabilities":{"textDocumentSync":{"openClose":true,"change":2}}}`, SyncIncremental},
		{"object none", `{"capabilities":{"textDocumentSync":{"change":0}}}`, SyncNone},
	}
	for _, tc := range cases {
		if got := parseTextDocumentSync(json.RawMessage(tc.raw)); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestDidChangeIncrementalDoesNotCoalesce(t *testing.T) {
	c := &Client{wake: make(chan struct{}, 1), done: make(chan struct{}), syncKind: SyncIncremental}
	r := Range{Start: Position{Line: 0, Character: 0}, End: Position{Line: 0, Character: 0}}
	c.DidChangeIncremental("a.go", 2, []ContentChange{{Range: &r, Text: "a"}})
	c.DidChangeIncremental("a.go", 3, []ContentChange{{Range: &r, Text: "b"}})
	if len(c.queue) != 2 {
		t.Fatalf("queue length = %d, want 2 (incremental changes must not overwrite each other)", len(c.queue))
	}
}
