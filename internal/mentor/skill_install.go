package mentor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	mangomentorskill "github.com/MarkVarga/mango-editor/skills/mango-mentor"
)

// SkillTarget describes one installed mango-mentor SKILL.md destination.
type SkillTarget struct {
	Agent string
	Path  string
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func hasBinary(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// DefaultSkillTargets returns the detected agent CLI skill paths under home.
// If no known agent CLI or config directory is detected yet, it returns the
// standard Antigravity and Claude Code locations as sensible defaults.
func DefaultSkillTargets(home string) []SkillTarget {
	candidates := []struct {
		agent    string
		detect   string
		binary   string
		skillRel string
	}{
		{"Antigravity", filepath.Join(home, ".gemini"), "agy", filepath.Join(".gemini", "config", "skills", "mango-mentor", "SKILL.md")},
		{"Claude Code", filepath.Join(home, ".claude"), "claude", filepath.Join(".claude", "skills", "mango-mentor", "SKILL.md")},
		{"Codex", filepath.Join(home, ".codex"), "codex", filepath.Join(".codex", "skills", "mango-mentor", "SKILL.md")},
		{"OpenCode", filepath.Join(home, ".config", "opencode"), "opencode", filepath.Join(".config", "opencode", "skills", "mango-mentor", "SKILL.md")},
	}

	var targets []SkillTarget
	for _, c := range candidates {
		if dirExists(c.detect) || hasBinary(c.binary) {
			targets = append(targets, SkillTarget{
				Agent: c.agent,
				Path:  filepath.Join(home, c.skillRel),
			})
		}
	}
	if len(targets) == 0 {
		targets = []SkillTarget{
			{Agent: "Antigravity", Path: filepath.Join(home, ".gemini", "config", "skills", "mango-mentor", "SKILL.md")},
			{Agent: "Claude Code", Path: filepath.Join(home, ".claude", "skills", "mango-mentor", "SKILL.md")},
		}
	}
	return targets
}

// InstallSkill writes the embedded mango-mentor SKILL.md into customDir (if
// non-empty) or into all detected agent CLI global skill directories.
func InstallSkill(customDir string) ([]SkillTarget, error) {
	var targets []SkillTarget
	if customDir != "" {
		abs, err := filepath.Abs(customDir)
		if err != nil {
			return nil, err
		}
		dest := filepath.Join(abs, "mango-mentor", "SKILL.md")
		if filepath.Base(abs) == "mango-mentor" {
			dest = filepath.Join(abs, "SKILL.md")
		}
		targets = []SkillTarget{{Agent: "Custom", Path: dest}}
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("cannot resolve home directory: %w", err)
		}
		targets = DefaultSkillTargets(home)
	}

	content := []byte(mangomentorskill.SkillMD)
	installed := make([]SkillTarget, 0, len(targets))
	for _, tgt := range targets {
		if err := os.MkdirAll(filepath.Dir(tgt.Path), 0o755); err != nil {
			return installed, fmt.Errorf("create skill dir for %s: %w", tgt.Agent, err)
		}
		if err := os.WriteFile(tgt.Path, content, 0o644); err != nil {
			return installed, fmt.Errorf("write skill for %s: %w", tgt.Agent, err)
		}
		installed = append(installed, tgt)
	}
	return installed, nil
}
