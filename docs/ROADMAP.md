# Mango Editor (`mg`) — Release & Feature Roadmap

## Workflow (Gitflow)
- Every feature, fix, or docs update lives on its own branch (`feat/<name>`, `fix/<name>`, `docs/<name>`).
- Verify before merging: `go test ./...`, `go vet ./...`, 6-platform `CGO_ENABLED=0` cross-compile (`linux`, `darwin`, `windows` × `amd64`, `arm64`), and test `./mg` in a real terminal.
- Merge into `main` with `--no-ff`, delete the merged branch, and tag releases (`vX.Y.Z`) on `main`.

---

## `v0.2.0` — Core IDE & Editing Fundamentals *(current)*
- [x] **Core editing**: UTF-8 buffer, CRLF/LF preservation, smart undo/redo + atomic edits, selection, word jump/delete, copy/cut/paste (with in-editor + OSC 52 fallback), auto-indent & pair splitting, multi-line `Tab`/`Shift+Tab`, toggle line comment (`Ctrl+K c`), `Ctrl+X` delete line (without clobbering clipboard).
- [x] **Navigation & Search**: Tabs, Quick Open (`Ctrl+K p`, `:line`), Go to Line (`Ctrl+K g`), in-file Find & Replace (`Ctrl+K f` / `Ctrl+K h`), Project-wide Search (`Ctrl+K /`) with live preview.
- [x] **File Tree**: lazy expand/collapse, create file (`a`), create folder (`A`), rename (`r`/`F2`, syncs open tabs & LSP), delete (`d`/`Del`, confirmation + dirty-tab warning).
- [x] **LSP & IntelliSense**: multi-server per file (e.g. `tsserver` + `eslint` pull diagnostics), automatic Mason server install, completion + snippet tabstops, hover (`Ctrl+K i`, 2× focus to scroll), go-to-definition (`Ctrl+K d`) + history (`Alt+←/→`), find references (`Ctrl+K r`), rename symbol (`Ctrl+K n`), code actions (`Ctrl+K a`), signature help (`Ctrl+K s`).
- [x] **Discoverability**: declarative `Ctrl+K` Which-Key popup and `Ctrl+K ?` shortcuts modal.

---

## `v0.3.0` — Daily-Driver Essentials *(target: reliable daily coding)*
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

---

## `v0.4.0` — Workspace Power & Ergonomics
- [ ] **In-app Project / Workspace Switcher (`Ctrl+K o`)**: jump between recent projects without restarting `mg` (guards unsaved tabs, restarts LSPs cleanly, reloads tree).
- [x] **Split panes**: vertical (`Ctrl+K v`) and horizontal (`Ctrl+K -`) splits, switch pane (`Ctrl+K o`), close split (`Ctrl+K x`).
- [ ] **Jump Mode (`Ctrl+K j`)**: Leap/Jumpy-style 2-letter word labels over visible text with `j` (jump) and `s` (select inclusively through the end of the target word) suffix actions.
- [ ] **Mouse support**: click to place cursor, click tabs & tree entries, scroll wheel.
- [ ] **Auto-closing pairs & matching bracket highlight**: `()`, `{}`, `[]`, `""`, `''`.
- [ ] **Git gutter signs**: added/modified/deleted line indicators against `HEAD`.
- [ ] **Built-in snippets**: TS/TSX/React, Go, and optional VS Code snippet JSON loading merged into completion.

---

## `v0.9.0` (Release Candidate) — Hardening & Polish
- [ ] Large-file performance (smooth editing on 10k+ line files, viewport-scoped highlighting).
- [ ] Sticky visual column on `Up`/`Down`, wide-rune edge cases, and deferred polish items in `docs/superpowers/`.
- [ ] Real-terminal soak testing across Linux, macOS, Windows Terminal, and Termux.
- [ ] Packaging: `README.md`, install instructions (`go install`), and automated 6-platform release builds.

---

## `v1.0.0` — Stable Daily-Driver Release
- Zero known data-loss bugs (atomic save, external-modification guard, unsaved-change protection everywhere).
- Stable `Ctrl+K` keymap and stable config schema (SemVer compatibility promise for `1.x`).
- Prebuilt binaries for Linux, macOS, and Windows (`amd64` + `arm64`).
