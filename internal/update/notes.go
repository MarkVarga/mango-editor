package update

import "strings"

// EmbeddedNotes returns built-in Markdown release notes for the current version
// so "What's New" always works offline even after `go install` upgrades.
func EmbeddedNotes(version string) string {
	v := strings.TrimSpace(version)
	if v == "" {
		v = "v0.14.2"
	}
	lines := []string{
		"## What's New in Mango Editor " + v,
		"",
		"### New in " + v,
		"- **Startup Update Check & Self-Updater:** Mango now checks GitHub Releases asynchronously (cached 24h, zero startup delay, opt-out via `\"checkUpdates\": false` in `config.json`), prompts when a newer release is available, verifies SHA-256 checksums, and updates `mg` in place (also via `mg --update` or **Command Palette → Check for Updates**).",
		"- **Post-Update Release Notes Modal:** Automatically shows what changed on the first launch after upgrading (reopen anytime via **Command Palette → What's New**).",
		"",
		"### Recent Fixes & Highlights (v0.14.x)",
		"- **Popup Auto-Hide / Restore:** AI Chat & Mentor popups automatically yield when another popup or modal opens (Quick Open, Command Palette, Find, Which-Key, etc.) and reappear intact once it closes.",
		"- **Faster Manual `Ctrl+P` Parameter Hints:** Preempts competing background LSP requests (`inlayHint`, `pullDiagnostics`), caches replies per `(tab, version, cursor)`, and displays immediate status feedback.",
		"- **Mentor Mode (`Alt+M` / `Ctrl+K m`), Floating AI Chat (`Alt+G`) & Live Agent Popups (`Alt+Shift+G`):** Guided coding marks, background streaming on `Esc`, smart copy (`y`/`Y`), expand (`z`), output browse/select (`v`), undoable auto-reload with changed-line highlight, file tree auto-refresh, Markdown LaTeX math & tables, Vim-style bar/block cursor, and 12 curated themes.",
	}
	return strings.Join(lines, "\n")
}
