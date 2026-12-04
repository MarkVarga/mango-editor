package config

import (
	"os"
	"path/filepath"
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
	if cfg != Default() {
		t.Fatalf("got %+v, want %+v", cfg, Default())
	}

	// Save custom config and reload.
	want := Config{Theme: "mango-sunlit-parchment", TabWidth: 2, FormatOnSave: true}
	if err := SaveTo(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// Out-of-range TabWidth clamped/normalized on load.
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(`{"tabWidth": 99}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = LoadFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.TabWidth != 16 {
		t.Fatalf("TabWidth = %d, want 16", got.TabWidth)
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
