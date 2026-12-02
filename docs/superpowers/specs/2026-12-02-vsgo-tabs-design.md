# VsGo: tabs

## Intent
Several files open at once, switchable like VS Code tabs. This is the groundwork for go-to-definition (next slice): F12 must be able to open the target file in its own tab while the current file keeps its unsaved changes, and back/forward must move between files. The user's reference for behavior is VS Code.

## Goals
- Open any number of files, each in its own tab, with a one-line tab bar above the editor.
- Every tab keeps its own state: cursor, scroll (top/left), selection, undo/redo history, highlighting, unsaved changes, language-server sync.
- Switching tabs never loses anything; opening a file no longer requires saving the current one.
- Closing a tab with unsaved changes asks first.

## Non-goals (this slice)
Reopen closed tab, restore tabs on the next start, reorder tabs, split views, preview tabs (they come with mouse support), detecting files changed on disk, mouse clicks on tabs.

## Anti-goals
- Losing unsaved text in any path (switch, close, quit, file opened twice).
- A key that only works in some terminals being the *only* way to do something.

## Behavior

### Tab bar
```
 main.go ● │ buffer.go │ undo.go
───────────────────────────────
  1 package main
```
- One line at the top of the editor area (the editor gets one line less). Shown only while at least one tab is open.
- Active tab highlighted. `●` after the name = unsaved changes.
- Name colored red when the file has error diagnostics, yellow when it has warnings only (from the existing per-file diagnostics map).
- Two open files with the same base name: show the shortest distinguishing parent path, e.g. `ui/app.go` and `cmd/app.go`.
- When the tabs do not fit, the bar scrolls so the active tab is always fully visible; show a marker (`‹` / `›`) for hidden tabs on either side.

### Opening
- Tree Enter/Right on a file: if the file is already open (same path per `lsp.SamePath`), switch to that tab; otherwise open it in a new tab placed right after the active tab, and make it active. Focus goes to the editor (as today).
- The "save first" refusal in `OpenFile` is removed.
- A file that fails to open (binary, not UTF-8, read error) opens no tab; the reason goes to the status bar (as today).

### Keys
| Key | Action |
|---|---|
| Ctrl+PgDn / Ctrl+PgUp | next / previous tab (wraps around) |
| Ctrl+Tab / Ctrl+Shift+Tab | same, in terminals that send them |
| Ctrl+W | close the active tab |

These work with focus in the tree or the editor.

### Closing
- Ctrl+W on a saved tab closes it. The tab to the left becomes active (VS Code picks the most recently used; leftmost neighbor is simpler and fine here); if it was the first, the new first tab. Closing the last tab leaves the empty editor, as at startup.
- Ctrl+W on a tab with unsaved changes: the status bar shows `unsaved changes: Ctrl+S save and close · Ctrl+W close without saving · Esc cancel`. Any other key cancels the prompt and is handled normally (same pattern as the existing quit warning). If the save fails, the tab stays open and the error shows.

### Quitting
Ctrl+Q as today, counting all tabs: if any tab has unsaved changes, the first press warns `N unsaved files: Ctrl+Q again to quit, Ctrl+S to save`, the second quits. (Ctrl+S saves only the active tab, as today.)

### Tree
The tree selection follows the active tab: switching tabs selects that file's node, expanding its parent directories. A file outside the root (possible once go-to-definition lands) leaves the tree selection unchanged.

### Status bar
Unchanged: file path, `[+]`, position, messages, diagnostics and server status, all for the active tab.

### Language servers
- Each open file is sent `didOpen` once (when it first syncs) and kept up to date with `didChange`, as today, per tab.
- Closing a tab sends `textDocument/didClose` (new `Client.DidClose`) if that file was opened on the server.
- Diagnostics keep arriving for all open files; the map is already keyed by file.
- A server that starts after several tabs are open syncs all of them, not only the active one.

## Constraints
- Must work on Windows, Linux and macOS (repo `CLAUDE.md`); keys must be ones terminals deliver (hence Ctrl+PgUp/PgDn as the main switch keys).
- Bubble Tea v2 `Model` is a value type; the existing pointer fields (`buf`, `tree`) rely on only the latest copy being kept.

## Approaches considered
How tabs fit with go-to-definition:
- **A. Tabs first, then go-to-definition (picked by the user).** Two slices; tabs settle per-file state once, go-to-definition builds on it.
- B. In-memory buffer list without a tab bar first: F12 sooner, but builds most of tabs invisibly and decides switching rules twice.
- C. Go-to-definition now with "save first": fastest, unlike VS Code, reworked later.

## Decided by the user
VS Code as the behavior reference; tabs before go-to-definition; the behavior described above (approved 2026-12-02).

## Left to the builder
- How per-tab state is structured (likely a `tab` struct holding what is per-buffer in `Model` today: `buf`, `cur`, `top`, `lft`, `spans`, `spansVersion`, `anchor`, `selecting`, `bufKey`, `lspSynced`, `lspVersion`, and a slice of `*tab` plus an active index in `Model`).
- Tab bar styling (colors in line with the existing statusbar/tree styles).
- Update the first-slice spec's Keys and Rules ("Opening another file ... is refused") or note that this spec supersedes them.
