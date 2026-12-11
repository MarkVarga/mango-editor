package lsp

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveShebangCommandMissingEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shebang resolution is Unix-only")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-lsp")
	if err := os.WriteFile(script, []byte("#!/nonexistent/dir/env sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	exe, args := ResolveShebangCommand(script, []string{"--stdio"})
	if filepath.Base(exe) != "sh" {
		t.Fatalf("resolved exe = %q, want sh", exe)
	}
	if len(args) != 2 || args[0] != script || args[1] != "--stdio" {
		t.Fatalf("resolved args = %v, want [%s --stdio]", args, script)
	}
}
