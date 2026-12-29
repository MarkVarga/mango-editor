# Configuring Mango Editor (`mg`) with AI Agents

Mango Editor is designed to be **safely configurable by AI coding agents** (Claude Code, Antigravity, Cursor, Codex, etc.) as well as by hand.

## Discovery Commands (for AI Agents)

```bash
mg --config-path           # Prints the exact path to config.json for this OS
mg --config-schema         # Prints the machine-readable JSON Schema with bounds & blocked fields
mg --mentor-path           # Prints the local Mentor guides directory for the current project
mg --mentor-schema         # Prints the JSON Schema for Mentor guide files
mg --install-mentor-skill  # Installs the portable mango-mentor SKILL.md for detected AI CLIs
```

When a user asks an agent to customize Mango (e.g., *"switch to light theme"*, *"make the sidebar narrower"*, *"hide line numbers"*, *"enable format on save"*, *"change accent color to #FF8800"*):
1. Run `mg --config-path` to locate `config.json`.
2. Run `mg --config-schema` to verify valid fields, types, and bounds.
3. Merge the requested changes into `config.json` (preserving other keys).

---

## Safe Configurable Options (`config.json`)

Every option is strictly validated and clamped on load so extreme or malformed values can never break the TUI:

| Key | Type | Allowed Values / Bounds | Default | Effect |
| :--- | :--- | :--- | :--- | :--- |
| `theme` | `string` | `"mango-midnight-dusk"`, `"mango-sunlit-parchment"`, `"mango-quietude-slate"`, `"mango-quietude-alabaster"`, `"mango-clarity-noir"`, `"mango-clarity-paper"`, `"mango-ink-graphite"`, `"mango-ink-vellum"`, `"mango-canopy-moss"`, `"mango-canopy-oat"`, `"mango-optic-obsidian"`, `"mango-optic-daylight"` (plus short aliases `"dark"`, `"light"`, `"quietude"`, `"clarity"`, `"ink"`, `"canopy"`, `"optic"`) | `"mango-midnight-dusk"` | Active editor & syntax theme |
| `tabWidth` | `int` | `1` – `16` (clamped) | `4` | Tab stop width & LSP formatting width |
| `formatOnSave` | `bool` | `true` / `false` | `false` | Auto-format with LSP on `Ctrl+S` |
| `showFileTree` | `bool` | `true` / `false` | `true` | Start with file tree visible (`Ctrl+K v b` toggles live) |
| `fileTreeWidth` | `int` | `15` – `50` (clamped) | `30` | Max width (columns) of file tree sidebar |
| `showLineNumbers` | `bool` | `true` / `false` | `true` | Display line numbers in editor gutter |
| `highlightActiveLine` | `bool` | `true` / `false` | `true` | Highlight current cursor line background |
| `showWelcomeLogo` | `bool` | `true` / `false` | `true` | Show TrueColor half-block logo on Welcome Screen |
| `customColors` | `object` | Whitelisted semantic tokens → strict `#RRGGBB` hex | *(none)* | Fine-tune individual theme colors (`accent`, `background`, `foreground`, `keyword`, `type`, `function`, `string`, `number`, `comment`, `error`, `warning`, etc.) |
| `mentor` | `object` | `{ backend, model, baseURL, apiKey, apiKeyEnv, persona }` | auto-detect | Mentor & AI Chat backend configuration (auto-detects `claude`, `codex`, `opencode`, `agy` or Ollama/OpenAI/Anthropic HTTP) |

---

## Intentionally Blocked / Terminal-Owned Settings

AI agents should **not** invent config keys for these — explain clearly to the user instead:

1. **Terminal-owned display settings** (`fontFamily`, `fontSize`, `lineHeight`, `windowOpacity`, `cursorBlink`):
   - Mango is a terminal UI (TUI) editor running inside the user's terminal emulator. Font family, font size, and window styling must be changed in the user's terminal settings (e.g., Ghostty, Kitty, WezTerm, Alacritty, iTerm2, Windows Terminal, or Termux `~/.termux/termux.properties`).
2. **Safety-locked invariants** (`atomicSave`, `externalChangeGuard`, `unsavedQuitPrompt`, core keybindings):
   - Crash-safe atomic saves, external-modification overwrite protection, unsaved-change prompts, and built-in navigation keybindings cannot be disabled via `config.json` so an accidental edit can never cause data loss or leave the editor unusable.
