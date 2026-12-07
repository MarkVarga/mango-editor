// Package term provides a pure-Go (CGO_ENABLED=0) cross-platform embedded PTY
// and VT100/ANSI terminal session engine for Mango Editor's Agents & Terminals
// workspace.
package term

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Preset describes a launchable terminal or AI coding agent command.
type Preset struct {
	ID        string
	Name      string
	Binary    string
	Args      []string
	IsAgent   bool
	Installed bool
}

// Command returns the full argv slice for launching the preset.
func (p Preset) Command() []string {
	if p.Binary == "" {
		return nil
	}
	out := make([]string, 0, 1+len(p.Args))
	out = append(out, p.Binary)
	out = append(out, p.Args...)
	return out
}

// DefaultShell returns the user's preferred interactive shell command.
func DefaultShell() (binary string, args []string) {
	if runtime.GOOS == "windows" {
		for _, cand := range []string{"pwsh.exe", "powershell.exe", "cmd.exe"} {
			if p, err := exec.LookPath(cand); err == nil {
				return p, nil
			}
		}
		return "cmd.exe", nil
	}
	if sh := strings.TrimSpace(os.Getenv("SHELL")); sh != "" {
		if _, err := os.Stat(sh); err == nil {
			return sh, nil
		}
	}
	for _, cand := range []string{"zsh", "bash", "sh"} {
		if p, err := exec.LookPath(cand); err == nil {
			return p, nil
		}
	}
	return "/bin/sh", nil
}

// DetectPresets returns the built-in agent and shell presets with Installed
// populated via exec.LookPath on the current system.
func DetectPresets() []Preset {
	shellBin, shellArgs := DefaultShell()
	raw := []Preset{
		{ID: "claude", Name: "Claude Code", Binary: "claude", IsAgent: true},
		{ID: "codex", Name: "Codex", Binary: "codex", IsAgent: true},
		{ID: "opencode", Name: "OpenCode", Binary: "opencode", IsAgent: true},
		{ID: "agy", Name: "Antigravity (agy)", Binary: "agy", IsAgent: true},
		{ID: "aider", Name: "Aider", Binary: "aider", IsAgent: true},
		{ID: "shell", Name: "Shell", Binary: shellBin, Args: shellArgs, IsAgent: false, Installed: true},
	}

	var installed, missing []Preset
	for _, p := range raw {
		if p.ID != "shell" {
			if full, err := exec.LookPath(p.Binary); err == nil {
				p.Binary = full
				p.Installed = true
			}
		}
		if p.Installed {
			installed = append(installed, p)
		} else {
			missing = append(missing, p)
		}
	}
	return append(installed, missing...)
}

// ParseCustomCommand splits a user-entered command string into argv tokens,
// supporting simple single and double quotes.
func ParseCustomCommand(input string) []string {
	var args []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	hasToken := false

	for i := 0; i < len(input); i++ {
		c := input[i]
		switch {
		case c == '\'' && !inDouble:
			inSingle = !inSingle
			hasToken = true
		case c == '"' && !inSingle:
			inDouble = !inDouble
			hasToken = true
		case (c == ' ' || c == '\t') && !inSingle && !inDouble:
			if hasToken {
				args = append(args, cur.String())
				cur.Reset()
				hasToken = false
			}
		default:
			cur.WriteByte(c)
			hasToken = true
		}
	}
	if hasToken {
		args = append(args, cur.String())
	}
	return args
}
