// Package config loads and persists Mango Editor user settings and MRU state
// under os.UserConfigDir()/mango (overridable via MANGO_CONFIG_DIR).
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/MarkVarga/mango-editor/internal/theme"
)

const (
	configFileName = "config.json"
	stateFileName  = "state.json"
)

// LSPServerConfig describes a user-configured language server mapping for a
// file extension (e.g. ".zig" -> zls, ".toml" -> taplo).
type LSPServerConfig struct {
	Name       string   `json:"name"`
	Command    string   `json:"command"`
	Args       []string `json:"args,omitempty"`
	LanguageID string   `json:"languageId,omitempty"`
	Mason      string   `json:"mason,omitempty"`
}

// FormatterConfig describes a user-configured formatter for a file extension.
// Command == "lsp" selects the active language server's formatter; otherwise
// Command + Args is executed as a stdin -> stdout CLI formatter (supporting
// "{file}" placeholder substitution in Args).
type FormatterConfig struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Mason   string   `json:"mason,omitempty"`
}

// LinterConfig describes a user-configured auxiliary linter language server for
// a file extension (e.g. ".py" -> ruff, ".ts" -> biome).
// Command == "none" disables any built-in default linter for that extension.
type LinterConfig struct {
	Name       string   `json:"name"`
	Command    string   `json:"command"`
	Args       []string `json:"args,omitempty"`
	LanguageID string   `json:"languageId,omitempty"`
	Mason      string   `json:"mason,omitempty"`
}

// MentorConfig configures Mango Mentor's inline per-mark chat backend and voice.
type MentorConfig struct {
	Backend string `json:"backend,omitempty"` // "", "auto", "claude", "codex", "opencode", "agy", "openai", "ollama", "anthropic", "custom"
	Command string `json:"command,omitempty"` // custom headless CLI command (when backend == "custom")
	BaseURL string `json:"baseURL,omitempty"` // OpenAI-compatible or Anthropic HTTP base URL (e.g. "http://localhost:11434/v1")
	Model   string `json:"model,omitempty"`   // optional model name (e.g. "qwen2.5-coder:7b", "claude-sonnet-4-5")
	APIKey  string `json:"apiKey,omitempty"`  // optional API key (falls back to OPENAI_API_KEY / ANTHROPIC_API_KEY)
	Persona string `json:"persona,omitempty"` // optional custom mentor tone/personality override
}

// Config holds safe, validated user-configurable editor settings.
// Every field is normalized/clamped on load so invalid or extreme values
// (whether hand-edited or written by an AI agent) can never break the UI.
type Config struct {
	Theme                  string                     `json:"theme,omitempty"`
	TabWidth               int                        `json:"tabWidth"`
	InsertSpaces           *bool                      `json:"insertSpaces,omitempty"`
	TrimTrailingWhitespace bool                       `json:"trimTrailingWhitespace"`
	FormatOnSave           bool                       `json:"formatOnSave"`
	WordWrap               bool                       `json:"wordWrap"`
	InlayHints             bool                       `json:"inlayHints"`
	GitBlame               bool                       `json:"gitBlame"`
	ModalMode              string                     `json:"modalMode,omitempty"`
	RestoreSession         bool                       `json:"restoreSession"`
	ShowFileTree           bool                       `json:"showFileTree"`
	FileTreeWidth          int                        `json:"fileTreeWidth"`
	ShowLineNumbers        bool                       `json:"showLineNumbers"`
	HighlightActiveLine    bool                       `json:"highlightActiveLine"`
	ShowWelcomeLogo        bool                       `json:"showWelcomeLogo"`
	MouseEnabled           bool                       `json:"mouseEnabled"`
	CheckUpdates           bool                       `json:"checkUpdates"`
	ArkawMode              string                     `json:"arkawMode,omitempty"`
	CustomColors           map[string]string          `json:"customColors,omitempty"`
	CustomLSPs             map[string]LSPServerConfig `json:"customLSPs,omitempty"`
	CustomFormatters       map[string]FormatterConfig `json:"customFormatters,omitempty"`
	CustomLinters          map[string]LinterConfig    `json:"customLinters,omitempty"`
	Mentor                 MentorConfig               `json:"mentor,omitempty"`
}

// Default returns the built-in default configuration.
func Default() Config {
	return Config{
		Theme:                  "mango-midnight-dusk",
		TabWidth:               4,
		TrimTrailingWhitespace: false,
		FormatOnSave:           false,
		WordWrap:               false,
		InlayHints:             true,
		GitBlame:               false,
		ModalMode:              "",
		RestoreSession:         true,
		ShowFileTree:           true,
		FileTreeWidth:          30,
		ShowLineNumbers:        true,
		HighlightActiveLine:    true,
		ShowWelcomeLogo:        true,
		MouseEnabled:           true,
		CheckUpdates:           true,
		ArkawMode:              "auto",
	}
}

// allowedColorTokens is the strict allowlist of semantic color tokens that
// CustomColors may override (values must be strict #RRGGBB hex).
var allowedColorTokens = map[string]bool{
	"background":  true,
	"foreground":  true,
	"subtle":      true,
	"activeLine":  true,
	"statusBG":    true,
	"statusFG":    true,
	"popupBG":     true,
	"selectionBG": true,
	"accent":      true,
	"accentFG":    true,
	"keyword":     true,
	"type":        true,
	"function":    true,
	"string":      true,
	"number":      true,
	"comment":     true,
	"error":       true,
	"warning":     true,
}

// IsValidHex reports whether s is a strict 7-character "#RRGGBB" hex color.
func IsValidHex(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// Dir returns the directory where Mango stores config.json and state.json.
// MANGO_CONFIG_DIR overrides the OS default (useful for tests and portable setups).
func Dir() (string, error) {
	if override := os.Getenv("MANGO_CONFIG_DIR"); override != "" {
		return override, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "mango"), nil
}

// ConfigPath returns the full path to config.json.
func ConfigPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFileName), nil
}

// Load reads config.json from Dir(), returning Default() if it does not exist.
func Load() (Config, error) {
	dir, err := Dir()
	if err != nil {
		return Default(), err
	}
	return LoadFrom(dir)
}

// LoadFrom reads config.json from dir, overlaying onto Default() and enforcing
// all safety bounds.
func LoadFrom(dir string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(filepath.Join(dir, configFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), err
	}
	cfg.normalize()
	return cfg, nil
}

func (c *Config) normalize() {
	if p, ok := theme.ByName(c.Theme); ok {
		c.Theme = p.Name
	} else {
		c.Theme = Default().Theme
	}
	if c.TabWidth < 1 {
		c.TabWidth = 4
	} else if c.TabWidth > 16 {
		c.TabWidth = 16
	}
	if c.FileTreeWidth < 15 {
		c.FileTreeWidth = 15
	} else if c.FileTreeWidth > 50 {
		c.FileTreeWidth = 50
	}
	switch strings.ToLower(strings.TrimSpace(c.ArkawMode)) {
	case "on", "always":
		c.ArkawMode = "on"
	case "off", "never":
		c.ArkawMode = "off"
	default:
		c.ArkawMode = "auto"
	}
	switch strings.ToLower(strings.TrimSpace(c.ModalMode)) {
	case "meow":
		c.ModalMode = "meow"
	default:
		c.ModalMode = ""
	}
	if len(c.CustomColors) > 0 {
		clean := make(map[string]string, len(c.CustomColors))
		for k, v := range c.CustomColors {
			v = strings.TrimSpace(v)
			if allowedColorTokens[k] && IsValidHex(v) {
				clean[k] = strings.ToUpper(v)
			}
		}
		if len(clean) == 0 {
			c.CustomColors = nil
		} else {
			c.CustomColors = clean
		}
	}
	if len(c.CustomLSPs) > 0 {
		clean := make(map[string]LSPServerConfig, len(c.CustomLSPs))
		for ext, srv := range c.CustomLSPs {
			ext = strings.ToLower(strings.TrimSpace(ext))
			if ext == "" {
				continue
			}
			if !strings.HasPrefix(ext, ".") {
				ext = "." + ext
			}
			srv.Command = strings.TrimSpace(srv.Command)
			if srv.Command == "" {
				continue
			}
			srv.Name = strings.TrimSpace(srv.Name)
			if srv.Name == "" {
				srv.Name = filepath.Base(srv.Command)
			}
			srv.LanguageID = strings.TrimSpace(srv.LanguageID)
			srv.Mason = strings.TrimSpace(srv.Mason)
			clean[ext] = srv
		}
		if len(clean) == 0 {
			c.CustomLSPs = nil
		} else {
			c.CustomLSPs = clean
		}
	}
	if len(c.CustomFormatters) > 0 {
		clean := make(map[string]FormatterConfig, len(c.CustomFormatters))
		for ext, f := range c.CustomFormatters {
			ext = strings.ToLower(strings.TrimSpace(ext))
			if ext == "" {
				continue
			}
			if !strings.HasPrefix(ext, ".") {
				ext = "." + ext
			}
			f.Command = strings.TrimSpace(f.Command)
			if f.Command == "" {
				continue
			}
			f.Name = strings.TrimSpace(f.Name)
			if f.Name == "" {
				if strings.EqualFold(f.Command, "lsp") {
					f.Name = "LSP"
				} else {
					f.Name = filepath.Base(f.Command)
				}
			}
			f.Mason = strings.TrimSpace(f.Mason)
			clean[ext] = f
		}
		if len(clean) == 0 {
			c.CustomFormatters = nil
		} else {
			c.CustomFormatters = clean
		}
	}
	if len(c.CustomLinters) > 0 {
		clean := make(map[string]LinterConfig, len(c.CustomLinters))
		for ext, l := range c.CustomLinters {
			ext = strings.ToLower(strings.TrimSpace(ext))
			if ext == "" {
				continue
			}
			if !strings.HasPrefix(ext, ".") {
				ext = "." + ext
			}
			l.Command = strings.TrimSpace(l.Command)
			if l.Command == "" {
				continue
			}
			l.Name = strings.TrimSpace(l.Name)
			if l.Name == "" {
				if strings.EqualFold(l.Command, "none") {
					l.Name = "None"
				} else {
					l.Name = filepath.Base(l.Command)
				}
			}
			l.LanguageID = strings.TrimSpace(l.LanguageID)
			l.Mason = strings.TrimSpace(l.Mason)
			clean[ext] = l
		}
		if len(clean) == 0 {
			c.CustomLinters = nil
		} else {
			c.CustomLinters = clean
		}
	}
	c.Mentor.Backend = strings.ToLower(strings.TrimSpace(c.Mentor.Backend))
	switch c.Mentor.Backend {
	case "", "auto", "claude", "codex", "opencode", "agy", "openai", "ollama", "anthropic", "custom":
	default:
		c.Mentor.Backend = "auto"
	}
	c.Mentor.Command = strings.TrimSpace(c.Mentor.Command)
	c.Mentor.BaseURL = strings.TrimRight(strings.TrimSpace(c.Mentor.BaseURL), "/")
	c.Mentor.Model = strings.TrimSpace(c.Mentor.Model)
	c.Mentor.APIKey = strings.TrimSpace(c.Mentor.APIKey)
	c.Mentor.Persona = strings.TrimSpace(c.Mentor.Persona)
}

// Save writes cfg atomically to Dir()/config.json.
func Save(cfg Config) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	return SaveTo(dir, cfg)
}

// SaveTo writes cfg atomically to dir/config.json.
func SaveTo(dir string, cfg Config) error {
	cfg.normalize()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(filepath.Join(dir, configFileName), data)
}

// SchemaJSON returns a machine-readable JSON Schema for config.json so AI
// agents and users can safely inspect valid options, bounds, and blocked settings.
func SchemaJSON() string {
	return `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "Mango Editor (mg) Configuration",
  "description": "Safe user & AI-agent configurable settings for Mango Editor. Out-of-range values are clamped and invalid color strings are ignored so the TUI cannot break.",
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "theme": {
      "type": "string",
      "enum": [
        "mango-midnight-dusk",
        "mango-sunlit-parchment",
        "mango-quietude-slate",
        "mango-quietude-alabaster",
        "mango-clarity-noir",
        "mango-clarity-paper",
        "mango-ink-graphite",
        "mango-ink-vellum",
        "mango-canopy-moss",
        "mango-canopy-oat",
        "mango-optic-obsidian",
        "mango-optic-daylight",
        "dark",
        "light"
      ],
      "default": "mango-midnight-dusk",
      "description": "Color theme for editor, syntax highlighting, and UI chrome."
    },
    "tabWidth": {
      "type": "integer",
      "minimum": 1,
      "maximum": 16,
      "default": 4,
      "description": "Tab stop width for indentation and LSP formatting."
    },
    "insertSpaces": {
      "type": "boolean",
      "description": "Override indentation style (true = spaces, false = tabs). Omit to auto-detect from .editorconfig and file contents."
    },
    "trimTrailingWhitespace": {
      "type": "boolean",
      "default": false,
      "description": "Trim trailing spaces and tabs on save (also honored when set in .editorconfig)."
    },
    "formatOnSave": {
      "type": "boolean",
      "default": false,
      "description": "Run LSP document formatting automatically on Ctrl+S when a formatter is ready."
    },
    "wordWrap": {
      "type": "boolean",
      "default": false,
      "description": "Soft-wrap long lines to the editor viewport width (toggle anytime with Alt+Z or Ctrl+K v z)."
    },
    "inlayHints": {
      "type": "boolean",
      "default": true,
      "description": "Display LSP inlay hints (inferred types and parameter names) inline (toggle with Ctrl+K l i)."
    },
    "gitBlame": {
      "type": "boolean",
      "default": false,
      "description": "Show inline git blame annotation for the cursor line (toggle with Ctrl+K v g)."
    },
    "modalMode": {
      "type": "string",
      "enum": ["", "meow"],
      "default": "",
      "description": "Optional modal editing mode: empty for standard zero-modal editing, or 'meow' for Emacs Meow-style selection-first modal editing."
    },
    "restoreSession": {
      "type": "boolean",
      "default": true,
      "description": "Restore previously open tabs and cursor positions when reopening a workspace folder."
    },
    "showFileTree": {
      "type": "boolean",
      "default": true,
      "description": "Whether the left file tree sidebar starts visible (toggle anytime with Ctrl+K B)."
    },
    "fileTreeWidth": {
      "type": "integer",
      "minimum": 15,
      "maximum": 50,
      "default": 30,
      "description": "Maximum width in terminal columns of the file tree sidebar."
    },
    "showLineNumbers": {
      "type": "boolean",
      "default": true,
      "description": "Show line numbers in the editor gutter."
    },
    "highlightActiveLine": {
      "type": "boolean",
      "default": true,
      "description": "Highlight the current cursor line background in the editor."
    },
    "showWelcomeLogo": {
      "type": "boolean",
      "default": true,
      "description": "Display the TrueColor Unicode half-block Mango logo on the Welcome Screen."
    },
    "mouseEnabled": {
      "type": "boolean",
      "default": true,
      "description": "Enable mouse click, drag selection, and scroll wheel support across all workspaces."
    },
    "checkUpdates": {
      "type": "boolean",
      "default": true,
      "description": "Check GitHub Releases asynchronously on startup (cached 24h) and prompt when a newer version is available."
    },
    "arkawMode": {
      "type": "string",
      "enum": ["auto", "on", "off"],
      "default": "auto",
      "description": "ARKAW Mode (Agents Running Keep AWake): auto keeps system/display awake while agents are running, on forces keep-awake, off disables it."
    },
    "customColors": {
      "type": "object",
      "description": "Optional #RRGGBB hex overrides on top of the selected theme. Only listed semantic tokens with valid #RRGGBB hex are accepted.",
      "additionalProperties": false,
      "properties": {
        "background":  { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "foreground":  { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "subtle":      { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "activeLine":  { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "statusBG":    { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "statusFG":    { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "popupBG":     { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "selectionBG": { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "accent":      { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "accentFG":    { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "keyword":     { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "type":        { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "function":    { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "string":      { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "number":      { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "comment":     { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "error":       { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" },
        "warning":     { "type": "string", "pattern": "^#[0-9A-Fa-f]{6}$" }
      }
    },
    "mentor": {
      "type": "object",
      "description": "Mango Mentor inline chat backend and optional voice override. Defaults to auto (uses configured HTTP/Ollama endpoint if set, otherwise first installed CLI: claude -> codex -> opencode -> agy).",
      "additionalProperties": false,
      "properties": {
        "backend": { "type": "string", "enum": ["", "auto", "claude", "codex", "opencode", "agy", "openai", "ollama", "anthropic", "custom"] },
        "command": { "type": "string", "description": "Custom headless CLI command when backend is 'custom' (prompt passed on stdin)." },
        "baseURL": { "type": "string", "description": "Base URL for OpenAI-compatible / Ollama / Anthropic HTTP streaming API." },
        "model":   { "type": "string", "description": "Optional model identifier for HTTP or CLI backend." },
        "apiKey":  { "type": "string", "description": "Optional API key (falls back to OPENAI_API_KEY / ANTHROPIC_API_KEY)." },
        "persona": { "type": "string", "description": "Optional custom mentor voice/personality override." }
      }
    }
  },
  "x-blocked": {
    "terminalOwned": ["fontFamily", "fontSize", "lineHeight", "windowOpacity", "cursorBlink"],
    "terminalOwnedNote": "Mango is a terminal UI (TUI) editor. Font family, font size, and window chrome are controlled by the user's terminal emulator (e.g. Ghostty, Kitty, WezTerm, Alacritty, Windows Terminal, Termux), not by config.json.",
    "safetyLocked": ["atomicSave", "externalChangeGuard", "unsavedQuitPrompt", "keybindings"],
    "safetyLockedNote": "Core data-safety guards and built-in keybindings cannot be disabled via config.json to prevent data loss or broken navigation."
  }
}
`
}

// writeFileAtomic creates dir if needed and writes data via a temp file in the
// same directory + sync + rename so concurrent instances never see partial JSON.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mango-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
