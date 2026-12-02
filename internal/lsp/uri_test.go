package lsp

import (
	"path/filepath"
	"testing"
)

func TestPathKeyRulePerOS(t *testing.T) {
	for goos, want := range map[string]string{"windows": "/a/b.go", "darwin": "/a/b.go", "linux": "/a/B.go"} {
		if got := pathKeyRule(goos, "/a/B.go"); got != want {
			t.Errorf("%s: pathKeyRule = %q, want %q", goos, got, want)
		}
	}
}

func TestPathKeyAgreesWithSamePath(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "x.go"), filepath.Join(dir, "sub", "..", "x.go")
	if (PathKey(a) == PathKey(b)) != SamePath(a, b) || PathKey(a) != PathKey(b) {
		t.Errorf("PathKey(%q) = %q, PathKey(%q) = %q", a, PathKey(a), b, PathKey(b))
	}
}

func TestSamePathRulePerOS(t *testing.T) {
	for goos, want := range map[string]bool{"windows": true, "darwin": true, "linux": false} {
		if got := samePathRule(goos, "/a/B.go", "/a/b.go"); got != want {
			t.Errorf("%s: samePathRule = %v, want %v", goos, got, want)
		}
		if !samePathRule(goos, "/a/b.go", "/a/b.go") {
			t.Errorf("%s: identical paths differ", goos)
		}
	}
}
