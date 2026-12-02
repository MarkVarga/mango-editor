package lsp

import (
	"bufio"
	"bytes"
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
