package main

import (
	"path/filepath"
	"testing"
)

func TestParseTarget(t *testing.T) {
	cases := []struct {
		in       string
		wantPath string
		wantLine int
	}{
		{"main.go", "main.go", 0},
		{"main.go:42", "main.go", 42},
		{"dir/sub/a.go:7", "dir/sub/a.go", 7},
		{`C:\work\a.go:15`, `C:\work\a.go`, 15},
		{"C:", "C:", 0},
		{"main.go:0", "main.go:0", 0},
		{"main.go:abc", "main.go:abc", 0},
		{filepath.Join("a", "b.ts") + ":123", filepath.Join("a", "b.ts"), 123},
	}
	for _, tc := range cases {
		p, l := parseTarget(tc.in)
		if p != tc.wantPath || l != tc.wantLine {
			t.Errorf("parseTarget(%q) = (%q, %d), want (%q, %d)", tc.in, p, l, tc.wantPath, tc.wantLine)
		}
	}
}
