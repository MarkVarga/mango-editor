<div align="center">
  <img src="docs/assets/logo.png" alt="Mango Editor Logo" width="180" />
  <h1>Mango Editor (<code>mg</code>)</h1>
  <p>
    <strong>A fast, keyboard-first terminal IDE in pure Go (<code>CGO_ENABLED=0</code>)</strong><br/>
    Mentor Mode &amp; AI Chat · Embedded PTY Agents · Multi-server LSP · Magit-style Git · Opt-in Meow Mode · 12 Curated Themes
  </p>

  <p>
    <a href="https://github.com/MarkVarga/mango-editor/actions/workflows/ci.yml"><img src="https://github.com/MarkVarga/mango-editor/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go" />
    <img src="https://img.shields.io/badge/CGO-0%20(Pure%20Go)-8AB17D?style=flat-square&logo=go&logoColor=white" alt="Pure Go" />
    <img src="https://img.shields.io/badge/Platforms-Linux%20%7C%20macOS%20%7C%20Windows%20%7C%20Termux-F2A65A?style=flat-square" alt="Platforms" />
    <img src="https://img.shields.io/badge/License-MIT-E07A5F?style=flat-square" alt="MIT License" />
  </p>

  <img src="docs/assets/preview-themes.png" alt="Mango Editor — Midnight Dusk (Dark) &amp; Sunlit Parchment (Light)" width="960" />
</div>

---

## Demo

<div align="center">
  <img src="docs/assets/demo.gif" alt="Mango Editor Interactive Demo — Multi-Server LSP &amp; Linter Picker, WYSIWYG Which-Key, Markdown Preview, Magit-Inspired Git Workspace, Embedded PTY Agents, and Live Dark/Light Themes" width="900" />
</div>

### What's New in `v0.14.0`

<div align="center">
  <img src="docs/assets/v0.14.0-features.gif" alt="Mango Editor v0.14.0 Feature Demo — Mentor Mode Marks &amp; Anchored Wires, Ephemeral AI Chat &amp; Live Agent Popups, Undoable Auto-Reload with Changed-Line Highlight, Markdown Preview LaTeX Math &amp; Unicode Tables, and 12 Curated Themes" width="920" />
</div>

<details>
<summary><strong>Preview the 10 New Curated Dark &amp; Light Themes (v0.14.0)</strong></summary>
<br/>
<div align="center">
  <img src="docs/assets/v0.14.0-themes.png" alt="Mango Editor v0.14.0 — 10 New Curated Dark and Light Themes" width="920" />
</div>
</details>

<details>
<summary><strong>Earlier Release Demos (v0.13.0)</strong></summary>
<br/>
<div align="center">
  <img src="docs/assets/v0.13.0-features.gif" alt="Mango Editor v0.13.0 Feature Demo — Typographic Welcome Screen, Multicursor &amp; Inlay Hints, Opt-in Meow Mode with 1-9 Step Hints, Fuzzy Command Palette, Go to Symbol, Regex/Glob/Project Replace, Soft Word Wrap, Inline Git Blame, Clickable LSP Pill &amp; Git Stash" width="900" />
</div>
</details>

---

## Why Mango?

**Mango (`mg`)** brings modern IDE ergonomics — multi-server LSP intelligence, a Magit-inspired Git workspace, embedded PTY coding agents, guided **Mentor Mode**, pinnable **AI Chat**, and a discoverable `Ctrl+K` Which-Key menu — into a single, dependency-free Go binary (`CGO_ENABLED=0`) that launches in milliseconds on Linux, macOS, Windows, and Android/Termux. Use familiar shortcuts out of the box or flip on **Meow modal editing** (`Ctrl+K v k`) with Vim-style bar/block cursors.

### Footprint & Performance

| Metric | Measurement |
| :--- | :--- |
| **Binary size** | **14 MB** stripped (`-ldflags="-s -w"`), **18 MB** default — single static binary (`CGO_ENABLED=0`), zero runtime deps |
| **Memory (RAM)** | **~15–30 MB** RSS for the editor *(LSP servers run as separate OS processes and shut down cleanly on exit)* |
| **Startup time** | **~10–25 ms** desktop · **~32–48 ms** warm / **~64 ms** cold on Android ARM64 (Termux) |
| **File open speed** | **< 5 ms** for typical source files; **viewport-scoped highlighting** keeps 10k–50k+ line files instant on every edit and scroll |

---

## Highlights

- **3-Tab Zero-Clutter Workspace (`1 Editor` · `2 Git` · `3 Agents`)**:
  - **Agents & Terminals (`Alt+3`)**: Pure-Go (`CGO_ENABLED=0`) cross-platform embedded PTY + VT100/ANSI terminals (`xpty` + `vt`), left terminal pane + right session sidebar, mouse drag-selection & copy/paste (`Ctrl+C`/`Ctrl+Shift+C`/right-click copy, `Ctrl+Shift+V`/right-click/bracketed paste, native WSL `clip.exe`/`powershell.exe` & Wayland clipboard support), auto-detected launcher presets (**Claude Code**, **Codex**, **OpenCode**, **Antigravity (`agy`)**, **Aider**, **Shell**, and custom commands), `Ctrl+K b` Terminal Focus / Sidebar toggle, and live **Running / Waiting for input** indicators (`◉ wait!` in the sidebar and `K!` on the `3 Agents` tab).
  - **ARKAW Mode (Agents Running Keep AWake)**: Pure-Go OS-native sleep & display inhibitors (`SetThreadExecutionState` on Windows, `caffeinate -di -w` on macOS, `systemd-inhibit` on Linux, `termux-wake-lock` on Termux) that automatically keep your machine awake while agents are running, auto-release after idle/exit, and show an `⚡ ARKAW` badge in the top bar (`Ctrl+K v w` to cycle `auto`/`on`/`off`).
  - **Magit-Inspired Git Workspace, Stash & Inline Blame (`Alt+2`)**: Pure-Go `git` CLI integration, status bar branch + `↑↓` counts, file tree status badges (`M`/`A`/`D`/`?` + dirty folder dots), live editor gutter diff signs (`│`/`▾`), in-editor anchored Git hunk diff & atomic hunk revert (`Ctrl+K v h`), inline cursor-line Git blame (`Ctrl+K v g`), Git Stash modal (`z` in `Alt+2`: push/pop/apply/drop), collapsible Untracked / Unstaged / Staged / Recent Commits sections, `Tab`-expandable inline diffs, file/hunk/single-line & `v` multi-line stage/unstage/discard, Commit/Amend & Branch modals, async Push/Pull, and Commit Diff Viewer.
- **Mentor Mode (`Mentor → Marks`), AI Chat & Live Agent Popups**:
  - **Mentor Mode (`Ctrl+K m` / `Alt+M`)**: Guided, hands-on coding and codebase onboarding powered by the portable `mango-mentor` Agent Skill (`mg --install-mentor-skill`). Leaves ordered **Marks** with gutter glyphs (`◆`/`✓`), live line-drift tracking & fuzzy re-anchoring, anchored/off-screen connector wires, progressive hints (`h`), per-mark isolated streaming chat (`i`), one-key code review (`r`), and split chat cleanup (`Ctrl+K m c` / `Ctrl+K m x` / `Ctrl+K m R`). Auto-detects headless CLI subscriptions (`claude`, `codex`, `opencode`, `agy`) or local/remote HTTP APIs (Ollama, OpenAI-compatible, Anthropic).
  - **Ephemeral AI Chat (`Alt+G` / `Ctrl+K A`) & Live Agent Sessions Popup (`Alt+Shift+G` / `Ctrl+K S`)**: Quick floating AI Chat with `t` handoff into a full Tab 3 interactive agent session, plus on-demand floating/pinnable PTY popups for running Tab 3 agents right inside the Editor. Supports cursor-dodging pinned mode while editing (`Esc` even while streaming), unfocused scrolling (`Alt+J`/`Alt+K` + hover mouse wheel), multi-line paste, `Up`/`Down` prompt history, smart copy (`y` last reply / `Y` last code block), popup size toggle (`z`), and frozen output traversal & selection (`v`/`f` with arrows and full Meow mode).
- **Undoable Auto-Reload, File Tree Auto-Refresh & Vim-Style Cursor**: External file modifications (from AI chat, agents, git, or formatters) automatically reload across all open tabs as a single undoable edit (`Ctrl+Z` recovers unsaved edits) with a 3-second changed-line highlight; the file tree auto-refreshes when files are created, renamed, or deleted outside Mango; thin vertical bar cursor (`│`) in standard & Meow `INSERT` mode with solid block cursor in Meow `NORMAL`/`BEACON` mode.
- **WYSIWYG `Ctrl+K` Which-Key, Command Palette & Markdown Preview**: Decluttered root `Ctrl+K` popup with daily drivers, fuzzy **Command Palette (`Ctrl+K Space`)**, and discoverable sub-menus — **`+LSP & Tools` (`Ctrl+K l`)**, **`+View & Splits` (`Ctrl+K v`)**, and **`+Mentor` (`Ctrl+K m`)** — alongside per-tab **Markdown Preview (`Ctrl+K v m`)** with LaTeX math rendering, Unicode tables, syntax-highlighted code blocks, task checkboxes, and live split-pane preview.
- **Cross-Workspace Mouse Support**: Click workspace tabs, file tree entries, editor tabs (middle-click to close), `Alt+Click` to place multiple cursors, click & drag-select text across both Editor and Terminal panes, right-click copy/paste in Terminal, and scroll wheel across Editor / Git / Terminal scrollback (`mouseEnabled` in `config.json`).
- **Multi-Server LSP Intelligence, Inlay Hints, Symbol Outline & Built-in Snippets**: Run multiple language servers per file (e.g. `typescript-language-server` + `vscode-eslint-language-server` with LSP 3.17 pull diagnostics), inline **LSP Inlay Hints** (`Ctrl+K l i`), **Go to Symbol** in file (`Ctrl+K o`, with structural fallback) & workspace (`Ctrl+K l o`), automatic Mason server installation & interactive **Configure/Install LSP (`Ctrl+K l c`)**, **Select Formatter (`Ctrl+K l f`)**, **Select Linter (`Ctrl+K l l`)**, and **Restart LSPs (`Ctrl+K l r`)** modals, completion + built-in Go & TS/TSX/React snippets + optional VS Code JSON snippet loading (`~/.config/mango/snippets/` & `.mango/snippets/`) with tabstops, expandable hover (`Ctrl+K i`, press `e` directly or while focused to expand/collapse type & interface internals, `Enter` to enter cursor mode, `v`/`Shift+arrows` to select & copy), go-to-definition (`Ctrl+K d`) + history (`Alt+←/→`), find references (`Ctrl+K r`), multi-file rename (`Ctrl+K n`), code actions (`Ctrl+K a` + `workspace/applyEdit`), on-demand parameter hints / signature help (`Ctrl+P` / `Ctrl+K l s`), and document formatting (`Ctrl+K =` + optional format-on-save).
- **Diagnostics Workflow**: Spacemacs-style File Errors transient mode (`Ctrl+K e` → `n`/`p`, `Enter` to focus popup cursor, `v`/`Shift+arrows` to select & copy) and a Project Diagnostics palette (`Ctrl+K l e`) with live ±2-line code previews.
- **Smart Expand / Shrink Selection (`Ctrl+K l S` / `Alt+Shift+Right`)**: Syntax-tree selection expansion and shrinking in a transient `SELECT` mode (`→`/`+` expand, `←`/`-` shrink, `Enter` keep, `Esc` restore, `Ctrl+C`/`Ctrl+X` pass-through) backed by LSP `textDocument/selectionRange` with a zero-latency pure-Go structural fallback.
- **Multicursor, Soft Word Wrap, `.editorconfig` & Opt-in Meow Modal Mode**: True **Multicursor editing** (`Ctrl+D` add next occurrence, `Ctrl+Alt+↑/↓` vertical cursors, `Alt+Click`, Select All Occurrences, N-to-N copy/paste, atomic undo), **Soft Word Wrap** (`Alt+Z` / `Ctrl+K v z`), **`.editorconfig`** auto-resolution + Spaces/Tabs auto-detection + `trimTrailingWhitespace` on save, **Opt-in Meow Mode** (`"modalMode": "meow"` or `Ctrl+K v k` with selection-first motions, `,`/`.` text objects, `Space` leader bridge, and `m` Beacon multicursor batch editing), duplicate line/selection (`Alt+Shift+↓`), jump to matching bracket (`Ctrl+]`), `Alt+Up`/`Alt+Down` line moving, `Ctrl+Enter`/`Ctrl+Shift+Enter` line insertion, auto-closing pairs, matching bracket highlight, toggle line comments (`Ctrl+K c`), crash-safe atomic saves, unsaved-changes confirmation popup, and external file change detection.
- **Navigation, Search & Session Restore**: Automatic per-workspace **Session Restore** (reopens tabs and cursor positions on launch), Welcome Screen dashboard with TrueColor Unicode half-block logo and MRU Recent Projects/Files, In-app Project Switcher (`Ctrl+K P`), Filterable Open Tabs switcher (`Ctrl+K Tab`), Quick Open (`Ctrl+K p`, supports `:line`), **Regex (`Alt+R`), Whole-Word (`Alt+W`), File-Glob Filter & Project-Wide Search & Replace** (`Ctrl+K /` with `Ctrl+H` replace mode), In-file Find & Replace (`Ctrl+K f` / `Ctrl+K h`), and File Tree operations (`a` new file, `A` new folder, `r`/`F2` rename, `m` move with `Tab` path suggestions, `Space` mark & `p`/`P` place, `d`/`Del` delete).
- **Handcrafted Themes (`Ctrl+K t`)**: Instant live-preview switching across 12 curated Dark & Light themes — including **Mango Midnight Dusk**, **Sunlit Parchment**, **Quietude**, **Clarity**, **Ink**, **Canopy**, and **Optic** pairs — persisted in `config.json`.

---

## Themes

Press **`Ctrl+K t`** (or **`t`** on the Welcome Screen) to preview and switch themes live:

<details>
<summary><strong>Mango Midnight Dusk (Dark)</strong> — Low-glare plum charcoal for late-night coding</summary>
<br/>
<img src="docs/assets/palette-dark.svg" alt="Mango Midnight Dusk" width="760" />
</details>

<details>
<summary><strong>Mango Sunlit Parchment (Light)</strong> — Warm high-contrast paper for daylight coding</summary>
<br/>
<img src="docs/assets/palette-light.svg" alt="Mango Sunlit Parchment" width="760" />
</details>

---

## Installation & Usage

### Install with Go

```bash
go install github.com/MarkVarga/mango-editor/cmd/mg@latest
```

### Build from source

```bash
git clone https://github.com/MarkVarga/mango-editor.git
cd mango-editor
go build -o mg ./cmd/mg
```

### CLI

```bash
mg                  # Open the Welcome Screen (Recent Projects & Recent Files)
mg .                # Open the current directory
mg path/to/project  # Open a workspace folder
mg main.go:42       # Open a file directly at line 42
mg --install-mentor-skill  # Install the mango-mentor Agent Skill for detected AI CLIs
mg --mentor-path           # Print local Mentor guides directory for cwd
mg --mentor-schema         # Print JSON Schema for Mentor guide files
mg --version               # Print version
```

---

## Keybindings

All IDE commands live under the discoverable **`Ctrl+K`** Which-Key leader menu (press **`Ctrl+K ?`** anytime for the full cheatsheet):

| Shortcut | Action |
| :--- | :--- |
| **`Alt+1` / `Alt+2` / `Alt+3`** | Switch top-level workspace (**1 Editor** · **2 Git** · **3 Agents**) |
| **`Alt+M` / `Ctrl+K m`** | Mentor Mode: toggle Mark popup/list & open `+Mentor` submenu (`Alt+C` Ask Mentor) |
| **`Alt+G` / `Ctrl+K A`** | Ephemeral AI Chat popup (`Esc` pin while streaming, `t` → Agents, `y`/`Y` copy, `v` browse, `z` size) |
| **`Alt+Shift+G` / `Ctrl+K S`** | Agent Sessions & AI Chat picker (open live Tab 3 agents inside Editor popup) |
| **`Ctrl+K P`** | Switch Project (MRU fuzzy picker with dirty-tab guard) |
| **`Ctrl+K Space`** | Fuzzy Command Palette (search & run any editor/LSP/view action) |
| **`Ctrl+K p`** | Quick Open file (supports `file:line` & `:line`) |
| **`Ctrl+K /`** | Project-wide Search & Replace (`Alt+R` regex, `Alt+W` whole-word, `Tab` file glob, `Ctrl+H` replace) |
| **`Ctrl+K f` / `h`** | Find / Find & Replace in file (`Alt+R` regex, `Alt+W` whole-word) |
| **`Ctrl+K o` / `l o`** | Go to Symbol in file / Workspace Symbols |
| **`Ctrl+K g`** | Go to Line |
| **`Ctrl+K j`** | Jump Mode (2-letter word labels: `j` jump / `s` select inclusive) |
| **`Ctrl+K b`** | Focus file tree |
| **`Ctrl+K Tab`** | Filterable Open Tabs switcher (fuzzy filter + `1`–`9`, `↑`/`↓`, `Enter`) |
| **`Ctrl+K w`** | Close tab (with unsaved-changes confirmation popup) |
| **`Ctrl+K i`** | Hover info (`Enter` focus cursor, `e` expand/collapse types, `v`/Shift select) |
| **`Ctrl+K d` / `r`** | Go to Definition / Find References |
| **`Ctrl+K n` / `a`** | Rename Symbol / Code Actions |
| **`Ctrl+K c` / `=`** | Toggle Line Comment / Format Document |
| **`Ctrl+K e`** | File Errors transient (`n`/`p`, `Enter` focus cursor, `v`/Shift select & copy) |
| **`Ctrl+K l r` / `c` / `f` / `l`** | Restart LSPs / Configure & Install LSP / Select Formatter / Select Linter (`Ctrl+A` related-extension scope) |
| **`Ctrl+K l e` / `i` / `s` / `S`** | Project Diagnostics / Toggle Inlay Hints / Signature Help / Smart Expand/Shrink Selection |
| **`Ctrl+K v v` / `-` / `x`** | Split vertical / horizontal / Close split pane |
| **`Ctrl+K ←/→/↑/↓`** | Switch split pane |
| **`Ctrl+K v b` / `m` / `h` / `g`** | Show-Hide file tree / Markdown Preview / Git Hunk Diff / Inline Git Blame |
| **`Ctrl+K v z` / `k` / `w`** | Toggle Word Wrap (`Alt+Z`) / Toggle Meow Mode / Cycle ARKAW |
| **`Ctrl+K t`** | Theme Selector (live preview) |
| **`Ctrl+D` / `Ctrl+U` / `Ctrl+Alt+↑↓` / `Alt+Click`** | Multicursor: Add next occurrence / Undo last cursor / vertical / click |
| **`Alt+Shift+↓` / `Ctrl+]`** | Duplicate Line or Selection / Jump to Matching Bracket |
| **`Alt+Z`** | Toggle Soft Word Wrap |
| **`Ctrl+S` / `Ctrl+Q`** | Save / Quit |
| **`Ctrl+Z` / `Ctrl+Y`** | Undo / Redo |
| **`Ctrl+X`** | Cut selection (or delete line when nothing selected) |
| **`Ctrl+Space`** | Code Completion |
| **`Ctrl+P`** | Parameter Hints / Signature Help (or `Ctrl+K l s`) |
| **`Alt+←` / `Alt+→`** | Navigate jump history back / forward |

**File Tree (when focused):** `?` Tree shortcuts · `a` New file · `A` New folder · `r` / `F2` Rename · `m` Move (with `Tab` path suggestions) · `Space` Mark to move · `p` / `P` Place marked here / root · `d` / `Del` Delete · `R` / `Ctrl+R` Refresh

---

## Configuration (Human & AI-Agent Friendly)

Stored at `os.UserConfigDir()/mango/config.json` (inspect with `mg --config-path` and `mg --config-schema`; see [docs/AI_CONFIG.md](docs/AI_CONFIG.md) for the full AI-agent configuration guide & guardrails):

```json
{
  "theme": "mango-midnight-dusk",
  "tabWidth": 4,
  "insertSpaces": null,
  "trimTrailingWhitespace": false,
  "wordWrap": false,
  "inlayHints": true,
  "gitBlame": false,
  "modalMode": "",
  "restoreSession": true,
  "formatOnSave": false,
  "showFileTree": true,
  "fileTreeWidth": 30,
  "showLineNumbers": true,
  "highlightActiveLine": true,
  "showWelcomeLogo": true
}
```

---

## Architecture

```text
cmd/mg/                 CLI entrypoint (Welcome Screen, file[:line], --version)
internal/
  buffer/               UTF-8/CRLF text buffer, atomic undo/redo, atomic save & disk watcher
  config/               Cross-platform config.json & MRU state.json persistence
  filetree/             Lazy directory tree with state-preserving refresh
  fuzzy/                Fuzzy matcher for Quick Open
  git/                  Pure-Go git CLI wrapper (status, Myers gutter diff, hunk/line patches, ops)
  highlight/            Chroma syntax highlighter with Mango themes & token enrichment
  install/              Automatic language server installer (Mason registry)
  lsp/                  JSON-RPC 2.0 stdio LSP client (multi-server, pull diagnostics, applyEdit)
  mdlite/               Lightweight Markdown renderer for hover popups
  proc/                 Cross-platform process-tree termination
  theme/                Mango Midnight Dusk & Sunlit Parchment palettes
  ui/                   Bubble Tea v2 Elm-architecture TUI
```

---

## Roadmap

See [docs/ROADMAP.md](docs/ROADMAP.md) for the release roadmap toward `v1.0.0`.

## License

[MIT](LICENSE)
