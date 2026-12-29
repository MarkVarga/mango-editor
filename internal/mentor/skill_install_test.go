package mentor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallSkillCustomDirAndDefaultTargets(t *testing.T) {
	// 1) Custom destination directory installs mango-mentor/SKILL.md cleanly.
	dir := t.TempDir()
	targets, err := InstallSkill(dir)
	if err != nil {
		t.Fatalf("InstallSkill(custom): %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("expected 1 target, got %+v", targets)
	}
	wantPath := filepath.Join(dir, "mango-mentor", "SKILL.md")
	if targets[0].Path != wantPath {
		t.Fatalf("installed path = %q, want %q", targets[0].Path, wantPath)
	}
	data, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read installed skill: %v", err)
	}
	if !strings.Contains(string(data), "name: mango-mentor") {
		t.Fatalf("installed SKILL.md missing frontmatter:\n%s", string(data))
	}

	// 2) DefaultSkillTargets detects existing CLI config directories under home.
	fakeHome := t.TempDir()
	if err := os.MkdirAll(filepath.Join(fakeHome, ".gemini"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fakeHome, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	def := DefaultSkillTargets(fakeHome)
	hasAgy, hasClaude := false, false
	for _, tgt := range def {
		if tgt.Agent == "Antigravity" && strings.HasPrefix(tgt.Path, filepath.Join(fakeHome, ".gemini")) {
			hasAgy = true
		}
		if tgt.Agent == "Claude Code" && strings.HasPrefix(tgt.Path, filepath.Join(fakeHome, ".claude")) {
			hasClaude = true
		}
	}
	if !hasAgy || !hasClaude {
		t.Fatalf("expected Antigravity and Claude Code detected, got %+v", def)
	}
}
