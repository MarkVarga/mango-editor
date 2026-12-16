package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConfigDefaultLoadSaveAndNormalize(t *testing.T) {
	dir := t.TempDir()

	// Missing file -> Default() with no error.
	cfg, err := LoadFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("got %+v, want %+v", cfg, Default())
	}

	// Save custom config and reload.
	want := Default()
	want.Theme = "mango-sunlit-parchment"
	want.TabWidth = 2
	want.FormatOnSave = true
	want.ShowFileTree = false
	want.FileTreeWidth = 22
	want.ShowLineNumbers = false
	want.CustomColors = map[string]string{"accent": "#FF8800"}
	if err := SaveTo(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// Guardrails: out-of-range ints clamped, invalid colors/tokens dropped, partial JSON keeps defaults.
	raw := `{"tabWidth": 99, "fileTreeWidth": 500, "customColors": {"accent": "#aabbcc", "badToken": "#112233", "keyword": "\u001b[31m"}}`
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = LoadFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.TabWidth != 16 || got.FileTreeWidth != 50 {
		t.Fatalf("bounds not clamped: tabWidth=%d treeWidth=%d", got.TabWidth, got.FileTreeWidth)
	}
	if !got.ShowFileTree || !got.ShowLineNumbers || !got.HighlightActiveLine || !got.ShowWelcomeLogo {
		t.Fatalf("partial JSON clobbered boolean defaults: %+v", got)
	}
	if !reflect.DeepEqual(got.CustomColors, map[string]string{"accent": "#AABBCC"}) {
		t.Fatalf("customColors not sanitized: %+v", got.CustomColors)
	}

	// SchemaJSON must be valid JSON.
	var schema map[string]any
	if err := json.Unmarshal([]byte(SchemaJSON()), &schema); err != nil {
		t.Fatalf("SchemaJSON invalid JSON: %v", err)
	}

	// No temp files left behind.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".mango-tmp-") {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}
}

func TestConfigDirEnvOverride(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "custom-mango")
	t.Setenv("MANGO_CONFIG_DIR", custom)
	got, err := Dir()
	if err != nil || got != custom {
		t.Fatalf("Dir() = %q, %v; want %q", got, err, custom)
	}
}

func TestConfigCustomLintersSaveLoadNormalize(t *testing.T) {
	dir := t.TempDir()
	want := Default()
	want.CustomLinters = map[string]LinterConfig{
		"PY":    {Command: "ruff", Args: []string{"server"}, Mason: "ruff"},
		".ts":   {Command: "none"},
		".bad":  {Command: "   "},
		"  .go": {Name: "golangci-lint-langserver", Command: "golangci-lint-langserver", Mason: "golangci-lint-langserver"},
	}
	if err := SaveTo(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.CustomLinters) != 3 {
		t.Fatalf("CustomLinters = %+v, want 3 normalized entries", got.CustomLinters)
	}
	if py := got.CustomLinters[".py"]; py.Name != "ruff" || py.Command != "ruff" || py.Mason != "ruff" {
		t.Fatalf(".py linter = %+v", py)
	}
	if ts := got.CustomLinters[".ts"]; ts.Name != "None" || ts.Command != "none" {
		t.Fatalf(".ts linter = %+v", ts)
	}
	if goL := got.CustomLinters[".go"]; goL.Name != "golangci-lint-langserver" || goL.Command != "golangci-lint-langserver" {
		t.Fatalf(".go linter = %+v", goL)
	}
}

func TestStateMRUOrderDedupCapAndPrune(t *testing.T) {
	cfgDir := t.TempDir()
	ws := t.TempDir()
	projA := filepath.Join(ws, "projA")
	projB := filepath.Join(ws, "projB")
	file1 := filepath.Join(projA, "one.go")
	file2 := filepath.Join(projB, "two.go")
	for _, d := range []string{projA, projB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{file1, file2} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := RecordProjectIn(cfgDir, projA); err != nil {
		t.Fatal(err)
	}
	if err := RecordProjectIn(cfgDir, projB); err != nil {
		t.Fatal(err)
	}
	// Re-recording projA moves it to front without duplicating.
	if err := RecordProjectIn(cfgDir, projA); err != nil {
		t.Fatal(err)
	}
	if err := RecordFileIn(cfgDir, file1); err != nil {
		t.Fatal(err)
	}
	if err := RecordFileIn(cfgDir, file2); err != nil {
		t.Fatal(err)
	}

	st, err := LoadStateFrom(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.RecentProjects) != 2 || st.RecentProjects[0] != projA || st.RecentProjects[1] != projB {
		t.Fatalf("RecentProjects = %v, want [%s %s]", st.RecentProjects, projA, projB)
	}
	if len(st.RecentFiles) != 2 || st.RecentFiles[0] != file2 || st.RecentFiles[1] != file1 {
		t.Fatalf("RecentFiles = %v, want [%s %s]", st.RecentFiles, file2, file1)
	}

	// Remove projB (and file2 inside it) -> LoadStateFrom prunes both automatically.
	if err := os.RemoveAll(projB); err != nil {
		t.Fatal(err)
	}
	st, err = LoadStateFrom(cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.RecentProjects) != 1 || st.RecentProjects[0] != projA {
		t.Fatalf("after prune RecentProjects = %v, want [%s]", st.RecentProjects, projA)
	}
	if len(st.RecentFiles) != 1 || st.RecentFiles[0] != file1 {
		t.Fatalf("after prune RecentFiles = %v, want [%s]", st.RecentFiles, file1)
	}
}
