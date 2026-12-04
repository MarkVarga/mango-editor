# Mango: find references

## Intent
See where a name is used, the way VS Code's Shift+F12 does, and jump to one of the places. Mostly for a quick "where is this called?". Built on go-to-definition (`2026-12-02-mango-goto-definition-design.md`): same request flow, stale-reply rules, pick list, jump and Alt+Left/Right history. Behavior reference: VS Code.

## Goals
- Shift+F12 in the editor asks the active file's language server for the references at the cursor and shows them in the pick list; Enter jumps, Alt+Left comes back.
- Each entry shows the code line, so the user can pick without jumping first.
- The editor never freezes while the server works.

## Non-goals
A references panel that stays open, F4/Shift+F4 stepping through results, peek with a code preview, highlighting all occurrences in the file, rename symbol.

## Anti-goals
Same as go-to-definition: typing blocked while waiting, a stale answer yanking the cursor, a file opened twice under two spellings, unsaved text lost.

## Approaches
- **A. Pick list with code text (picked by the user).** Reuses the F12 box; works on narrow terminals. Walking many usages means reopening the list each time.
- B. Results panel under the editor with F4 stepping: best for walking every usage; roughly twice the work (layout, focus).
- C. Peek with a code preview: closest to VS Code, hardest to fit in a terminal.

## Behavior
- **Key:** Shift+F12, editor focus only (does nothing in the tree). Not-ready / no-server status messages as for F12, with `references` in place of `definition`.
- **Request:** `textDocument/references` with `includeDeclaration: true` (VS Code default); position from the cursor as for F12. Advertise `textDocument.references` in initialize. Status `finding references…` while waiting; timeout 10 s -> `references failed: timed out`; error -> `references failed: <message>`.
- **Stale replies:** the F12 rule (`editorMovedFrom`), own sequence number; a newer F12 or hover request cancels a pending references request and vice versa.
- **Reply:**
  - null / empty: status `no references found`.
  - one or more: pick list, even for one entry (it is a lookup, not a jump). Duplicates (same file + start) shown once.
- **Order:** by file (the current file first, then by path), then by position. The entry containing the cursor (or the first one in the current file at or after it) is preselected.
- **List entries:** `<label>:<line>  <code line>`; label from `tabLabels`, line 1-based, code line with leading whitespace trimmed, cut to the box width. Text comes from the open buffer when the file has a tab (unsaved text), otherwise from disk; a file that cannot be read shows the entry without code. Title `N references`.
- **Box:** the existing overlay (max 10 rows, scrolls); it may grow up to the editor width and moves left when it would not fit right of the cursor.
- **Jump:** `jumpToLocation` as for F12: history entry, focus to the editor, non-file URIs reported.

## Constraints
Windows, Linux, macOS, no cgo. Shift+F12 must arrive as a key in Windows Terminal, common Linux terminals and iTerm2 (builder checks what Bubble Tea v2 reports). Reading files for the code text happens outside `Update` (in the command goroutine); only open-buffer text is read in `Update`.

## Decided by the user (2026-12-02)
VS Code behavior; approach A.

## Left to the builder
- Code layout (likely `internal/lsp/references.go` + `Client.References`; `internal/ui/goto.go` or a new `references.go`; `picklist.go` generalized for the title and code column).
- Sharing code with F12 vs a parallel path; names; colors for the code column (dimmer than the label).
- The fake server (`lsptest`) gets a references mode (several / null / error / slow).
- A real-gopls test like `TestGoplsDefinition`.
