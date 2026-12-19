# Mango Editor — Feedback Round Notes (`feat/v0.12.0-feedback`)

Branch to test: `feat/v0.12.0-feedback` (base: `v0.11.0` / `main`)

> This notes file lives outside `feat/v0.12.0-feedback` (on `notes/v0.12.0-feedback` and excluded locally via `.git/info/exclude`), so merging `feat/v0.12.0-feedback` into `main` will **never** add this file to the repository.

---

## What Changed & How to Test

### 1. Agents / Terminal View — Mouse Selection & WSL Copy/Paste
- **Mouse drag selection**: Left-click and drag inside the terminal pane (`Alt+3`) to highlight text across single or multiple lines. Header shows `selected · Ctrl+C / Right-click copy`.
- **Copy**:
  - `Ctrl+C` copies when terminal text is selected (and clears selection without sending SIGINT); when nothing is selected, `Ctrl+C` still sends SIGINT (`0x03`) to the PTY as normal.
  - `Ctrl+Shift+C` or **Right-click** (when selection is active) also copies.
  - `Esc` clears an active selection without forwarding `Esc` to the PTY.
- **Paste**:
  - `Ctrl+Shift+V`, **Right-click** (when nothing is selected), or terminal bracketed paste (`tea.PasteMsg` / `tea.ClipboardMsg`) pastes directly into the active PTY (automatically bracketed when the subprocess enables `?2004h`), and no longer leaks into the hidden editor buffer.
- **Native WSL / Wayland / Termux clipboard** (`internal/ui/clipboard.go`):
  - On WSL (`WSL_DISTRO_NAME` / `WSL_INTEROP` / `/proc/version`), writes via `clip.exe` (ASCII) or `powershell.exe Set-Clipboard` (UTF-8) and reads via `powershell.exe Get-Clipboard -Raw`.
  - On Wayland uses `wl-copy` / `wl-paste`; on Termux uses `termux-clipboard-set` / `termux-clipboard-get`; falls back to X11 (`atotto/clipboard`) and OSC 52.

### 2. Unified `Ctrl+Q` Quit Confirmation Popup Styling
- Both **`Unsaved Changes`** (`internal/ui/app.go`) and **`Active Agents Running`** (`internal/ui/agentview.go`) now share the exact same rounded `pickBoxStyle` centered modal (`overlayCenteredModal`) with matching key-action layout and dim sub-hints.
- The `Unsaved Changes` confirmation popup now renders across **all** workspaces (**Editor**, **Git**, and **Agents**), and pressing `Esc` cancels cleanly without leaving the current workspace.

### 3. Dropped Which-Key Workspace Switching Keybinds
- Removed `Ctrl+K G` and `Ctrl+K A` from Editor Which-Key (`internal/ui/whichkey.go`).
- Removed `Ctrl+K 1`, `Ctrl+K 2`, and `Ctrl+K G` from Agents Which-Key (`internal/ui/agentview.go`).
- Workspace switching is now exclusively **`Alt+1` / `Alt+2` / `Alt+3`** (plus clicking the top workspace bar).

### 4. Cursor-First Entry for Error & Hover Popups (No Auto-Selection)
- **Error popup (`Ctrl+K e`)**: Press **`Enter`** (or `Ctrl+K e` a second time) to enter the popup in **cursor-only mode** (`selecting = false`).
- **Hover popup (`Ctrl+K i`)**: Press **`Ctrl+K i` a second time** to enter the popup in **cursor-only mode** (`selecting = false`).
- Inside either popup:
  - Move freely with `↑/↓/←/→`, `h/j/k/l`, `Home`/`End`, `PgUp`/`PgDn` without selecting anything.
  - Press **`v`** (toggle visual selection), **`Shift+arrows`**, or **`Ctrl+A`** when you want to select text.
  - Press **`Ctrl+C`** or **`y`** to copy selected text (or all text if nothing is selected).
  - Press **`Esc`** to clear selection first (staying in cursor mode), then exit cursor mode / close popup.
- Lines without the cursor or selection keep their original ANSI syntax highlighting and severity badge colors.

### 5. File Tree Move Operation (`m`)
- While focused in the File Tree, press **`m`** to open the **Move** modal (`internal/ui/treeops.go`).
- Supports moving files and folders to:
  - an existing directory (e.g. `dst` → `dst/file.go`),
  - a new nested directory with trailing `/` (e.g. `pkg/sub/` → auto-creates folders),
  - workspace root (`.`),
  - or a new relative path/name (e.g. `pkg/renamed.go`).
- Rejects workspace escapes (`..`), moving a folder into itself, and overwriting existing files; automatically updates open tab paths, syntax highlighting, and LSP sync.

### 6. Expandable Hover Info (Type / Interface Internals)
- Open hover (`Ctrl+K i`), focus it (2nd `Ctrl+K i`), then press **`+`**, **`=`**, or **`e`** to expand type internals (interface fields, struct fields, type aliases, classes, unions, etc.). Press **`-`** (or **`e`**) to collapse back.
- Backed by LSP `textDocument/typeDefinition` (with `LocationLink.TargetRange` support and automatic `textDocument/definition` fallback) plus incremental `verbosityLevel` hover for TypeScript servers (`typescript-language-server` / `vtsls` / `ts_ls`).
- Includes a multi-language declaration block extractor handling brace-delimited blocks (TS/JS/Go/Rust/C/C++/Java), indentation-delimited blocks (Python), and multi-line union/alias types, rendered with Chroma syntax highlighting in an expanded popup box.

### 7. On-Demand Parameter Hints / Signature Help
- Press **`Ctrl+Shift+Space`** (or **`Alt+Shift+Space`** / **`Alt+P`** on terminals that don't distinguish `Ctrl+Shift+Space`) anywhere inside a function call to open/refresh signature help on demand.
- Now also parses and displays active parameter documentation when provided by the LSP server, and automatically refreshes the highlighted active parameter as you move the cursor left/right across arguments on the same line.

### 8. Smart Select (Kept as-is)
- `Alt+Shift+Right` / `Alt+Shift+Left` direct smart selection preserved untouched.

---

## Ideas Noted for Next Round
- **Auto-focus Hover & Error popups on open**: Automatically place the cursor inside Hover / Error popups immediately when they appear, so you can move around / press `+` or `v` right away and `Esc` closes directly (deferred so you can try Round 1 first).

---

## Verification Performed
- `go test -count=1 ./...` — all packages passed (including new tests for WSL/Wayland/Termux clipboard selection, terminal mouse drag/copy/paste, file tree move, expandable hover & block extraction, cursor-first popups, signature help keybinds, and cross-workspace quit confirmation).
- Cross-compiled (`CGO_ENABLED=0`) cleanly for `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, and `windows/arm64`.
