# Mango: go-to-definition

## Intent
Jump from a name to where it is defined, the way VS Code does: F12 opens the definition in its file's tab, Alt+Left/Alt+Right move back and forward through the jumps. Built on tabs (`2026-12-02-mango-tabs-design.md`). The user's behavior reference is VS Code.

## Goals
- F12 in the editor asks the active file's language server for the definition at the cursor and jumps there: opens or switches to the target file's tab, puts the cursor on the target position, scrolls it into view.
- Several results: a pick list over the editor; Up/Down choose, Enter jumps, Esc cancels.
- Navigation history: Alt+Left goes back, Alt+Right goes forward, across files.
- The editor never freezes while the server works.

## Non-goals
Ctrl+click (needs mouse support), peek definition (Alt+F12), find references, go to type definition / implementation, hover, completion, a read-only mode for files outside the project.

## Anti-goals
- Typing blocked while a definition request is pending.
- Jumping on a stale answer: the user moved on (switched tab, pressed F12 again, typed) and an old reply yanks the cursor away.
- The same file opened in two tabs because the server spells its path differently.
- Unsaved text lost by any jump or history move.

## Behavior

### F12
- Only in the editor (focus on editor, a tab open). In the tree, F12 does nothing.
- The request uses the active tab's buffer as currently synced (every Update syncs it, so the server sees the unsaved text). Position = cursor line + rune column converted to UTF-16 (`lsp.RuneColToUTF16`).
- No server for the file type, server not ready (starting, missing, failed, exited): status `no definition: <server> is not ready` (or `no language server for this file`).
- Status while waiting: `looking up definition…` (cleared when the answer arrives).
- Server replies:
  - null / empty: status `no definition found`.
  - one location: jump to it.
  - several: pick list (below). Duplicates (same file + same start) are shown once.
- Server error or timeout (10 s): status `definition failed: <message>`.
- Stale replies are dropped: a reply is applied only if, when it arrives, the active tab, its buffer version and the cursor are what they were when F12 was pressed, and no newer F12 was sent.

### Jump
- Target in an open tab: switch to it. Otherwise open it in a new tab (normal `OpenFile` rules: after the active tab; binary / not UTF-8 / unreadable -> status message, no jump, no history entry).
- Cursor goes to the target range's start (UTF-16 -> rune column with `lsp.UTF16ToRuneCol`, line clamped to the buffer), selection cleared, scrolled into view. Focus goes to the editor.
- Files outside the project root open as normal, editable tabs; the tree selection does not move.
- Before the jump, the current place (file + cursor) is pushed onto the back stack and the forward stack is cleared (browser-style).

### Pick list
```
│ func main() {
│     http.ListenAndServe(...)   ┌ 2 definitions ─────────────┐
│                                │ > server.go:3012           │
│                                │   server_test.go:88        │
│                                └────────────────────────────┘
```
- Overlay box near the cursor, inside the editor area, never wider than the editor; entries `<label>:<line>` with labels from `tabLabels` (shortest distinguishing path), line 1-based. Long lists scroll inside the box (max 10 rows).
- While open, it takes all keys: Up/Down move, Enter jumps, Esc (or any other key) closes without jumping. Switching tabs, closing tabs, quitting still need the list closed first (Esc).

### History
- Entries are (path, line, rune column). Back stack and forward stack, each capped at 50 entries (oldest dropped).
- Alt+Left: push the current place on the forward stack, pop the back stack and go there; Alt+Right symmetric. Nothing to go to: no-op.
- Going to an entry whose file is no longer open reopens it in a new tab; a file that can no longer be opened is skipped (the next entry is tried) and the status says so.
- Positions are clamped to the file's current size (the file may have been edited since).
- Only F12 jumps and history moves create entries (not cursor movement, tab switching or tree opens). Keys work in the editor and the tree.

### Folded-in fixes from the tabs review
- Path identity: `lsp.SamePath` folds case on macOS as well as Windows (matching `filetree`), so a server path differing only in case never opens a second tab.
- `status` is cleared when the active tab changes (switch, close, jump), so a message about one file does not sit next to another file's name.
- A pending Ctrl+V clipboard read (`awaitingPaste`) is cancelled when the active tab changes, so the text never lands in a different tab.

### Status bar
Unchanged layout; the messages above go into `m.status`.

## Constraints
- Windows, Linux, macOS; no cgo (repo `CLAUDE.md`).
- Keys must be ones terminals deliver: F12 and Alt+Left/Right arrive in Windows Terminal, common Linux terminals and iTerm2; in macOS Terminal.app Option+arrows arrive only with "Use Option as Meta key" on. Accept `alt+b` / `alt+f` as aliases for Alt+Left / Alt+Right only if Bubble Tea reports Option+arrows that way (builder checks).
- LSP: advertise `textDocument.definition` (with `linkSupport: true`) in initialize; accept `Location`, `Location[]` and `LocationLink[]` replies (for links use `targetSelectionRange`).
- Requests run in a `tea.Cmd` goroutine; the reply comes back as a message (no blocking in Update).

## Approaches considered
- **Async request + reply message (picked).** Matches how server starts and diagnostics already work; never blocks typing.
- Blocking request inside Update: simplest, but freezes the editor for slow servers (gopls cold start takes seconds); ruled out by the anti-goal.
- (Feature order) tabs first, then go-to-definition: decided by the user earlier.

## Decided by the user
VS Code behavior; tabs before go-to-definition; this design (F12, Alt+Left/Right history, pick list for several results, outside-project files as normal tabs, the non-goals above) approved 2026-12-02.

## Left to the builder
- Where the code lives (likely `internal/lsp/definition.go` for the request/response types and `Client.Definition`, `internal/ui/goto.go` for F12/history, `internal/ui/picklist.go` for the overlay), names, the stale-reply token.
- Pick-list colors (match existing styles).
- The fake server (`lsptest`) gets a definition answer mode for tests (one / several / link / null / error / slow).
