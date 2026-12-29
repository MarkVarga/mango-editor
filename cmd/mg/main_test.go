package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MarkVarga/mango-editor/internal/mentor"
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

func TestMentorCLIHelpers(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	proj := t.TempDir()
	dir, err := mentor.GuidesDir(proj)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(dir, cfgDir) {
		t.Fatalf("GuidesDir(%q) = %q, expected under %q", proj, dir, cfgDir)
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(mentor.SchemaJSON()), &schema); err != nil {
		t.Fatalf("invalid mentor schema JSON: %v", err)
	}
}
