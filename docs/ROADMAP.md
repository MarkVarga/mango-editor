# Mango Editor (`mg`) — Release & Feature Roadmap

## Workflow (Gitflow)
- Every feature, fix, or docs update lives on its own branch (`feat/<name>`, `fix/<name>`, `docs/<name>`).
- Verify before merging: `go test ./...`, `go vet ./...`, 6-platform `CGO_ENABLED=0` cross-compile (`linux`, `darwin`, `windows` × `amd64`, `arm64`), and test `./mg` in a real terminal.
- Merge into `main` with `--no-ff`, delete the merged branch, and tag releases (`vX.Y.Z`) on `main`.

---

## `v0.2.0` — Core IDE & Editing Fundamentals *(released)*
- [x] **Core editing**: UTF-8 buffer, CRLF/LF preservation, smart undo/redo + atomic edits, selection, word jump/delete, copy/cut/paste (with in-editor + OSC 52 fallback), auto-indent & pair splitting, multi-line `Tab`/`Shift+Tab`, toggle line comment (`Ctrl+K c`), `Ctrl+X` delete line (without clobbering clipboard).
- [x] **Navigation & Search**: Tabs, Quick Open (`Ctrl+K p`, `:line`), Go to Line (`Ctrl+K g`), in-file Find & Replace (`Ctrl+K f` / `Ctrl+K h`), Project-wide Search (`Ctrl+K /`) with live preview.
- [x] **File Tree**: lazy expand/collapse, create file (`a`), create folder (`A`), rename (`r`/`F2`, syncs open tabs & LSP), delete (`d`/`Del`, confirmation + dirty-tab warning).
- [x] **LSP & IntelliSense**: multi-server per file (e.g. `tsserver` + `eslint` pull diagnostics), automatic Mason server install, completion + snippet tabstops, hover (`Ctrl+K i`, 2× focus to scroll), go-to-definition (`Ctrl+K d`) + history (`Alt+←/→`), find references (`Ctrl+K r`), rename symbol (`Ctrl+K n`), code actions (`Ctrl+K a`), signature help (`Ctrl+K s`).
- [x] **Discoverability**: declarative `Ctrl+K` Which-Key popup and `Ctrl+K ?` shortcuts modal.

---

## `v0.3.0` — Daily-Driver Essentials *(released)*
- [x] **External file change detection & atomic save**: detect files modified on disk outside `mg` (reload clean buffers, warn before overwriting dirty ones); write via temp file + rename so crashes never corrupt files.
- [x] **LSP Formatting (`textDocument/formatting`)**: format document (`Ctrl+K =`) — optional format-on-save will hook into the config file.
- [x] **Diagnostics navigation**: File Errors transient mode (`Ctrl+K e` with `n`/`p` & floating hover-style popup) and Project Diagnostics preview modal (`Ctrl+K E`).
- [x] **Config & State persistence** (`os.UserConfigDir()/mango/`):
  - `config.json`: `tabWidth`, `formatOnSave` (atomic save, `MANGO_CONFIG_DIR` override).
  - `state.json`: MRU list of recently opened projects (folders) and files, automatically pruning missing paths.
- [x] **CLI ergonomics**: `mg` (no args → Welcome Screen), `mg <dir>` (open folder), `mg <file>[:line]` (open file directly), and `mg --version`.
- [x] **Welcome Screen (Home Dashboard)**: shown when launching `mg` with no arguments:
  - Mango header & version.
  - Recent Projects & Recent Files lists (navigate with `Up`/`Down`/`Enter` or quick `1`–`9` hotkeys).
  - Quick actions: Open current directory (`.`), Shortcuts (`?`), Quit (`q` / `Ctrl+Q`).
- [x] **Jump Mode (`Ctrl+K j`)**: Leap/Jumpy-style 2-letter word labels over visible text with `j` (jump) and `s` (select inclusively through the end of the target word) suffix actions.

---

## `v0.4.0` — Git Workspace & Daily-Driver Power *(released)*
*Introduces Mango's zero-clutter top-level workspace tab model (**1: Editor** · **2: Git**, with **3: Agents & Terminals** planned for `v0.5.0+`).*

- [x] **Split panes**: vertical (`Ctrl+K v`) and horizontal (`Ctrl+K -`) splits, switch pane (`Ctrl+K o` / `Ctrl+K ←→↑↓`), close split (`Ctrl+K x`).
- [x] **Git Awareness (Tier 1, pure Go via `git` CLI)**: status bar branch + ahead/behind, file tree status badges (`M`/`A`/`D`/`?`, dimmed ignored), and live editor gutter diff signs (`│`/`~`/`▾`) against `HEAD`, refreshed asynchronously.
- [x] **Magit-Inspired Git Workspace Tab (Tier 2)**: dedicated full-bleed Git tab (`Alt+2` / `Ctrl+K G`) with 1-line top workspace bar (`1 Editor` · `2 Git`), collapsible Untracked / Unstaged / Staged / Recent Commits sections, `Tab`-expandable inline diffs, single-key Which-Key actions (`s`/`u` file, hunk & single/multi-line `v` stage/unstage, `x` discard modal, `c`/`C` commit/amend, `P`/`F` push/pull, `b` branch switcher, `Enter` jump to editor or commit diff viewer).
- [x] **In-app Project / Workspace Switcher (`Ctrl+K P`)**: jump between recent projects without restarting `mg` (guards unsaved tabs, restarts LSPs cleanly, reloads tree & git state).
- [x] **Auto-closing pairs & matching bracket highlight**: `()`, `{}`, `[]`, `""`, `''` (with smart skip-over and pair-backspace).
- [x] **Built-in snippets**: TS/TSX/React, Go, and optional VS Code snippet JSON loading (`~/.config/mango/snippets/<lang>.json` & `.mango/snippets/<lang>.json`) merged into `Ctrl+Space` completion.

---

## `v0.5.0` — Agents & Terminals Workspace *(released)*
- [x] **Agents & Terminals Tab (`Alt+3` / `Ctrl+K A`)**: dedicated zero-clutter workspace tab with pure-Go (`CGO_ENABLED=0`) embedded PTY + VT100/ANSI terminals (`xpty` + `vt`), left terminal pane + right File-Tree-style session sidebar, auto-detected agent presets (Claude Code, Codex, OpenCode, Antigravity, Aider, Shell, custom command), `Ctrl+\` focus/sidebar toggle, and live Running / Waiting-for-input (`◉ wait!` + top-bar `K!`) / Exited / Failed indicators.
- [x] **ARKAW Mode (Agents Running Keep AWake)**: keeps the screen and system awake while agents are actively running using pure-Go OS-native sleep inhibitors (`SetThreadExecutionState` on Windows, `caffeinate -di -w` on macOS, `systemd-inhibit` on Linux, `termux-wake-lock` on Termux) with 15s grace auto-release, top-bar `⚡ ARKAW` badge, `Ctrl+K W` / `w` cycle (`auto`/`on`/`off`), and `arkawMode` config persistence.
- [x] **Mouse support**: click to place cursor, drag-select, click tabs, workspace bar, file tree, git rows, and agent sessions, plus scroll wheel across all 3 workspaces (`mouseEnabled` in `config.json`).

---

## `v0.9.0` (Release Candidate) — Hardening & Polish *(released)*
- [x] **Syntax-Tree Smart Expand/Shrink Selection (`Ctrl+K S` / `Alt+Shift+Right`)**: transient `SELECT` mode (`→`/`l`/`+` expand, `←`/`h`/`-` shrink, `Enter` keep, `Esc` restore, `Ctrl+C`/`Ctrl+X` pass-through) powered by LSP `textDocument/selectionRange` (true AST) with a zero-latency pure-Go structural fallback.
- [x] **Large-file performance**: viewport-scoped syntax highlighting (`HighlightWindow` above 2,000 lines with sliding ±120-line context window) for smooth editing on 10k–50k+ line files.
- [x] **Sticky visual column & wide-rune polish**: sticky `desiredCol` preserved across consecutive `Up`/`Down`/`PgUp`/`PgDn` moves over empty lines, tabs, and CJK/emoji runes, plus unclipped wide-rune horizontal scrolling.
- [x] **Packaging & `go install`**: canonical `github.com/MarkVarga/mango-editor` module path (`go install github.com/MarkVarga/mango-editor/cmd/mg@latest`), `README.md` polish, and automated 6-platform release builds.

---

## `v0.10.0` — Daily-Driver Polish, Markdown Preview & WYSIWYG Which-Key *(released)*
- [x] **100% WYSIWYG `Ctrl+K` Which-Key sub-menus**: decluttered root `Ctrl+K` popup to daily drivers plus two sub-menus (`+LSP & Tools` under `Ctrl+K l`, `+View & Splits` under `Ctrl+K v`) with `Backspace` navigation, removing hidden aliases.
- [x] **Markdown Preview (`Ctrl+K v m`)**: per-tab Markdown Preview mode backed by `mdlite.RenderDocument` with syntax-highlighted code blocks, task checkboxes, scroll/mouse navigation, and live split-pane preview.
- [x] **Inline Git Hunk Diff & Atomic Revert (`Ctrl+K v h`)**: anchored in-editor Git hunk diff popup with one-key atomic hunk revert.
- [x] **LSP & Formatter Pickers**: Configure/Install LSP modal (`Ctrl+K l c`, auto-prompt on missing LSP, `CustomLSPs` persistence, Termux shebang resolution), Select Formatter modal (`Ctrl+K l f`, `CustomFormatters` persistence, async stdin/stdout CLI runner), and Restart LSPs (`Ctrl+K l r`).
- [x] **Filterable Open Tabs (`Ctrl+K Tab`) & Unsaved-Changes Confirmation**: fuzzy filter input in the open-tabs switcher (preserving `1`–`9` hotkeys) and a confirmation popup when closing dirty tabs or quitting with unsaved changes.
- [x] **Hover & Error Popup Highlight & Copy**: cursor navigation, text selection, and clipboard copy inside focused Hover (`Ctrl+K i`) and File Error (`Ctrl+K e`) popups.
- [x] **Daily-Driver Editing & Terminal Fixes**: `Alt+Up`/`Alt+Down` line moving with atomic undo, `Ctrl+Enter`/`Ctrl+Shift+Enter` line insertion, manual file tree refresh, Termux completion keybinding fallback, light-mode terminal contrast, Unix PTY controlling terminal (`Setsid`/`Setctty`) so `Ctrl+C` delivers `SIGINT`, and live VT cursor forwarding (`View.Cursor`) in Agents & Terminals.

---

## `v0.11.0` — Linter Picker & Multi-Extension LSP/Formatter/Linter Scope *(released)*
- [x] **Select Linter Picker (`Ctrl+K l l`)**: interactive fuzzy linter selector matching the LSP and formatter pickers, with Mason auto-install support (`eslint-lsp`, `biome`, `oxlint`, `quick-lint-js`, `ruff`, `golangci-lint-langserver`, `stylelint-lsp`, `tflint`, `buf`, `typos-lsp`, `harper-ls`, `vale-ls`), custom LSP linter command entry, `None (disable)` option, live status-bar updates, stale diagnostic cleanup on switch/disable, and `customLinters` persistence in `config.json`.
- [x] **Multi-Extension Scope (`Ctrl+A`)**: LSP (`Ctrl+K l c`), Formatter (`Ctrl+K l f`), and Linter (`Ctrl+K l l`) pickers now apply to all related language-family extensions by default (e.g. `.ts`/`.tsx`/`.js`/`.jsx`/`.mjs`/`.cjs`, `.py`/`.pyw`, `.css`/`.scss`/`.less`, `.c`/`.h`/`.cpp`/`.cc`/`.hpp`) with per-extension `languageId` mapping and a `Ctrl+A` toggle for single-extension scope.

---

## `v0.12.0` — Terminal Copy/Paste & WSL Clipboard, Expandable Hover, File Tree Move, Parameter Hints & Keymap Polish *(released)*
- [x] **Agents / Terminal Mouse Selection & Native Clipboard**: left-click drag selection in the embedded terminal pane (`Alt+3`), `Ctrl+C` (copies active selection without sending `SIGINT`; otherwise sends `SIGINT` as normal), `Ctrl+Shift+C` / right-click copy, `Esc` to clear selection, `Ctrl+Shift+V` / right-click / bracketed paste directly into the active PTY, plus native **WSL** (`clip.exe` / `powershell.exe`), **Wayland** (`wl-copy` / `wl-paste`), and **Termux** clipboard backends.
- [x] **Expandable Hover Info (`Ctrl+K i` → `e`)**: toggle type/interface/struct/class internals directly from any hover popup (unfocused or focused) via LSP `textDocument/typeDefinition` / `definition` and TypeScript `verbosityLevel` hover, with multi-language declaration block extraction and syntax highlighting.
- [x] **Cursor-First Hover & Error Popups**: press `Enter` (or repeat `Ctrl+K i` / `Ctrl+K e`) to enter cursor-only mode without auto-selecting text, preserving ANSI highlighting on non-cursor lines; press `v`, `Shift+arrows`, or `Ctrl+A` to select and `Ctrl+C`/`y` to copy.
- [x] **File Tree Move (`m`) & Mark-and-Place (`Space` / `p` / `P`)**: move files and folders via the `m` modal with live workspace directory suggestions and `Tab`/`Shift+Tab` completion, or mark one or more items with `Space` and place them into the selected folder (`p`) or workspace root (`P`), automatically updating open tabs, syntax highlighting, and LSP sync.
- [x] **On-Demand Parameter Hints (`Ctrl+P` / `Ctrl+K l s`)**: invoke signature help on demand anywhere inside a function call with active parameter documentation and live updates while moving horizontally across arguments.
- [x] **Unified Confirmation Popups & Streamlined WYSIWYG Keymaps**: unified rounded centered `Ctrl+Q` confirmation modals across Editor, Git, and Agents without status-bar or footer duplication; removed redundant workspace-switching, split, hover, file-tree, and hidden Agents `Ctrl+K` aliases so both Editor and Agents Which-Key menus are 100% WYSIWYG.

---

## `v0.13.0` — Multicursor, Command Palette, Symbols, Regex/Project Replace, Word Wrap, Inlay Hints, `.editorconfig`, Git Blame/Stash & Opt-in Meow Mode *(released)*
- [x] **Multicursor Editing (`Ctrl+D` / `Ctrl+Alt+↑↓` / `Alt+Click`)**: add next occurrence, select all occurrences (Command Palette / Meow `m`), add cursors vertically, `Alt+Click` cursor toggle, simultaneous reverse-order editing inside a single atomic undo group, N-to-N copy/paste, and status-bar cursor count.
- [x] **Fuzzy Command Palette (`Ctrl+K Space`) & Go to Symbol (`Ctrl+K o` / `Ctrl+K l o`)**: search and invoke any editor, LSP, or view command dynamically; jump to file outline symbols (`textDocument/documentSymbol` with structural regex fallback) and workspace symbols (`workspace/symbol`).
- [x] **Regex, Whole-Word, File-Glob Filter & Project-Wide Search & Replace**: `Alt+R` regex toggle (with inline error feedback) and `Alt+W` whole-word toggle in both in-file Find (`Ctrl+K f`/`h`) and Project Search (`Ctrl+K /`), comma-separated file-glob filters with `!` negation (`*.go, !*_test.go`), and project-wide Replace All (`Ctrl+H` → `Ctrl+R`/`Alt+Enter`) across open buffers (atomic undo) and disk files.
- [x] **Soft Word Wrap (`Alt+Z` / `Ctrl+K v z`) & LSP Inlay Hints (`Ctrl+K l i`)**: wide-rune-safe soft line wrapping with accurate vertical scrolling and mouse hit-testing; inline virtual LSP type & parameter hints (`textDocument/inlayHint`) rendered without shifting buffer columns.
- [x] **`.editorconfig`, Spaces vs. Tabs & Save Hygiene**: pure-Go upward `.editorconfig` resolver (`indent_style`, `indent_size`, `tab_width`, `end_of_line`, `trim_trailing_whitespace`, `insert_final_newline`), per-file Spaces/Tabs auto-detection (`insertSpaces`), and optional `trimTrailingWhitespace` on save.
- [x] **Session Restore, Inline Git Blame & Git Stash**: per-workspace tab & cursor session restore (`restoreSession` in `state.json`), inline cursor-line `git blame` annotation (`Ctrl+K v g`), and Git Stash modal (`z` in `Alt+2`: push/pop/apply/drop).
- [x] **Daily-Driver Editing**: Duplicate Line / Selection (`Alt+Shift+↓`) and Jump to Matching Bracket (`Ctrl+]`).
- [x] **Opt-in Meow Modal Editing (`"modalMode": "meow"` / `Ctrl+K v k`)**: selection-first modal editing with `NORMAL` / `INSERT` / `BEACON` status badges, `Space` → `Ctrl+K` leader bridge, `w`/`b`/`e`/`x`/`f`/`t`/`;`/`1`–`9` selection motions, `,`/`.` text objects (parens, brackets, braces, quotes, word, line, defun), and `m` Beacon multicursor batch editing — while keeping Mango's zero-modal default untouched.

---

## `v0.14.0` — Mentor Mode, Floating AI Chat & Live Agent Popups, Undoable Auto-Reload, Markdown Math & Tables & 10 New Themes *(released)*
- [x] **Mentor Mode (`Mentor → Marks`, `Alt+M` / `Ctrl+K m`)**: hands-on guided coding and codebase onboarding with ordered Marks, gutter glyphs (`◆`/`✓`), anchored & off-screen connector wires, live line-drift tracking & fuzzy re-anchoring, progressive hints (`h`), per-mark isolated streaming chat (`i`), one-key code review (`r` with live unsaved buffer + LSP diagnostics), split cleanup (`Ctrl+K m c` / `x` / `R`), and embedded portable Agent Skill installer (`mg --install-mentor-skill` + Command Palette).
- [x] **Floating AI Chat (`Alt+G` / `Ctrl+K A`) & Live Agent Sessions Popup (`Alt+Shift+G` / `Ctrl+K S`)**: ephemeral AI Chat reusing installed CLI subscriptions (`claude`, `codex`, `opencode`, `agy`) or HTTP APIs (Ollama, OpenAI, Anthropic) with `t` handoff to Tab 3, plus floating/pinnable in-editor PTY popups for running Tab 3 agent sessions; supports background streaming on `Esc`, unfocused scrolling (`Alt+J`/`Alt+K` + hover wheel), `z` expand (auto-compacts on unfocus), smart copy (`y` reply / `Y` code block), multi-line paste, `Up`/`Down` prompt history, and frozen output browse/select (`v`/`f` with arrows & Meow mode).
- [x] **Undoable Auto-Reload, Changed-Line Highlight & File Tree Auto-Refresh**: automatic external reload across all open tabs (including unsaved buffers) as a single atomic `Ctrl+Z`-recoverable undo step with a 3-second changed-line highlight and automatic file tree refresh when files are created, renamed, or deleted outside Mango.
- [x] **Markdown Preview LaTeX Math & Unicode Tables (`Ctrl+K v m`)**: pure-Go recursive-descent LaTeX-to-Unicode math renderer (`$...$` / `$$...$$`) and aligned Unicode tables.
- [x] **10 New Curated Dark & Light Themes (12 Total)**: Quietude, Clarity, Ink, Canopy, and Optic Dark/Light pairs alongside Midnight Dusk and Sunlit Parchment (`Ctrl+K t`).
- [x] **Editor Polish**: Vim-style thin bar cursor (`│`) in standard & Meow `INSERT` mode with block cursor only in Meow `NORMAL`/`BEACON` mode, Meow single-char `d` delete fix, and strict two-stage `Ctrl+Q` quit order (unsaved files → running agents).

---

## `v1.0.0` — Stable Daily-Driver Release
- Zero known data-loss bugs (atomic save, external-modification guard, unsaved-change protection everywhere).
- Stable `Ctrl+K` keymap and stable config schema (SemVer compatibility promise for `1.x`).
- Prebuilt binaries for Linux, macOS, and Windows (`amd64` + `arm64`).
