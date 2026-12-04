# Mango: completion

## Intent
Suggest code while typing, the way VS Code's IntelliSense does: a list of the language server's suggestions pops up next to the cursor as you type a name or after `.`, narrows as you keep typing, and Tab/Enter puts the chosen one in. Ctrl+Space opens it on demand. The user's behavior reference is VS Code. Builds on go-to-definition and hover (`2026-12-02-mango-goto-definition-design.md`, `2026-12-02-mango-hover-design.md`): same async request pattern, same stale-reply idea, same overlay drawing.

## Goals
- The list opens by itself while typing (word start or a server trigger character) and on Ctrl+Space.
- Typing is never slowed down: one request per word, the list narrows locally as you type.
- Accepting a suggestion inserts its text and the server's extra edits (the missing `import` line for gopls unimported-package suggestions).
- Works with every server Mango starts (gopls, pyright, typescript-language-server, lua-language-server, ...), not only gopls.

## Non-goals
- Snippets / tab stops: accepting `Println` inserts `Println`, not `Println(|)` with placeholders (user picked option B; a later feature).
- A documentation side panel for the selected item (hover covers docs).
- Signature help (parameter hints while typing the arguments).
- Mouse; completion in the file tree; word-based completion from the buffer when no server runs.
- Commit characters (accepting by typing `.` or `(`), `InsertReplaceEdit` replace mode, `completionItem/resolve` beyond what "Accepting" needs.

## Anti-goals
- A keystroke lost, delayed or doubled because the list was open or a request was pending.
- The list showing suggestions for a place the cursor already left, or over a different tab.
- Suggestions computed by the server for older text than what is on screen (request sent before the latest edit reached the server).
- Tab or Enter inserting a tab/newline AND accepting, or accepting when the list is not visible.
- The list popping up while typing prose in comments and strings.
- Raw snippet syntax (`${1:name}`, `$0`) ending up in the file.

## Behavior

### Opening (auto)
The list opens by itself when, in the editor (focus on editor, a tab open, no pick list, no focused hover box, no chord armed), the user types:
- an identifier character (letter, digit, `_`; Unicode letters count) that starts a word: the character before it is not an identifier character. Digits alone do not open it (a number literal): the word must contain a non-digit;
- a server trigger character (from the server's `completionProvider.triggerCharacters`, e.g. `.` for gopls).

It does not open on: typing in the middle of an existing word (the character after the cursor is an identifier character), backspace/delete, paste, undo/redo, whitespace or other punctuation.

Inside comments and strings (Chroma token at the cursor is a comment or string kind) the list does not open by itself (VS Code's default). Ctrl+Space still works there.

### Opening (manual)
Ctrl+Space (`ctrl+space`; also `ctrl+@`, which some terminals deliver for NUL) opens the list at the cursor: on an empty spot, in the middle of a word, in comments and strings. With the list already open it does nothing new (VS Code's Ctrl+Space toggles details; out of scope).

### The word and the request
- The "word" is the run of identifier characters before the cursor on the cursor line; its start is the anchor. After a trigger character the word is empty and the anchor is the cursor.
- Request: `textDocument/completion` with the cursor position (rune column -> UTF-16, `lsp.RuneColToUTF16`) and `context`: `triggerKind` 1 (invoked: Ctrl+Space or word start) or 2 (trigger character, with `triggerCharacter`), or 3 when re-asking for an incomplete list.
- Sent only after the latest edit: the request must reach the server after the `didChange` carrying the text it is about. (Today `syncLSP` runs at the end of `Update` and commands run after `Update` returns, so a request sent from a command goroutine is queued after the change; the builder confirms this with a test that fails if the order breaks.)
- No server for the file / server not ready / server without `completionProvider`: auto-open does nothing silently; Ctrl+Space shows `no language server for this file` / `no completion: <server> is not ready` / `no completion: <server> does not offer it`.
- No status message while waiting (completion is frequent; a status line flashing on every word would be noise). Timeout 10 s; on error or timeout auto-open fails silently, Ctrl+Space shows `completion failed: <message>`.
- Empty reply: auto-open shows nothing; Ctrl+Space shows status `no suggestions`.

### Initialize capabilities
`textDocument.completion`: `completionItem.snippetSupport: false`, `insertReplaceSupport: false`, `documentationFormat: ["plaintext"]` (not shown, keep payloads small), `contextSupport: true`, `completionItem.resolveSupport.properties: ["additionalTextEdits"]`. The client keeps the server's `completionProvider` from the initialize result (today the result is discarded): trigger characters and `resolveProvider`.

### Reply
Accepted forms: `null`, `CompletionItem[]`, `CompletionList` (`isIncomplete`, `items`, `itemDefaults` for `editRange`/`insertTextFormat` where items lack their own). Per item used: `label`, `kind`, `detail`, `sortText`, `filterText`, `preselect`, `insertText`, `insertTextFormat`, `textEdit` (a `TextEdit`; an `InsertReplaceEdit` uses its `insert` range), `additionalTextEdits`, and `data` (kept opaque for resolve).

### Narrowing and order (local, approach A)
- While the list is open, each keystroke that changes the word re-filters the items the client already has: no new request, unless the server marked the list `isIncomplete`, in which case every word change re-asks (triggerKind 3) and the list keeps showing the old filtered items until the new reply.
- Match: the word (case-insensitive) must appear as a subsequence of the item's `filterText` (else `label`). Score: higher for a match at position 0, for matches at word boundaries (start, after `_`, lower->Upper camel step, after `.`), for contiguous runs, and for exact-case matches; lower for skipped characters. Ties: `sortText` (else `label`), then `label`. Empty word: server order by `sortText`.
- Selection: the first item after sorting; with an empty word, the first `preselect` item if any.
- No match left: the list hides; it comes back if backspace makes matches reappear while the cursor is still inside the word (the session stays alive until a close rule below fires).

### The box
```
│ fmt.Pr|
│   ┌────────────────────────────────────────────────┐
│   │fn   Print                                      │
│   │fn   Printf                                     │
│   │fn   Println  func(a ...any) (n int, err error) │
│   └ 3 of 3 ────────────────────────────────────────┘
```
- Drawn with the shared overlay code (`overlayBox`): below the cursor row, above when it does not fit; left edge at the anchor column, shifted left to stay inside the editor.
- Each row: a kind tag (short ASCII, dim: `fn`, `meth`, `var`, `fld`, `type`, `ifc`, `con`, `mod`, `kw`, `snip`, `txt`, ...; one width for all), the label, and on the selected row only the `detail` (dim, truncated with `…` to the box).
- Matched characters of the label are bold.
- Width: longest kind+label, plus the selected row's detail, capped at 60 cells and at the editor width minus the border. Labels too long are truncated with `…`.
- Height: up to 10 rows; the list scrolls to keep the selection visible. Bottom border: `<selected> of <total>`.
- Colors: same as the pick list (`pickBoxStyle`); selected row reversed like the pick list.

### Keys while the list is visible
- Up/Down: move selection (wrap around at the ends, VS Code). PgUp/PgDn: one box height.
- Tab or Enter: accept. The key does nothing else.
- Esc: close. Nothing else.
- Typing identifier characters: typed, list re-filters. Backspace: deletes, list re-filters (closes if the cursor moves before the anchor).
- Any other key closes the list and is then handled normally: Left/Right/Home/End, typing a non-identifier character (space, `(`, `.`), Ctrl+K, Ctrl+Z, Ctrl+V, clicks... A typed trigger character closes the list and then opens a new one (e.g. `fmt.` then `.` on the selection).
- Global shortcuts (Ctrl+Q/S/W/B, tab switching, Alt+Left/Right, F12) close the list and run as usual (the `globalKeys` set from hover).
- While a request is pending and no list is visible, every key behaves normally; Tab and Enter insert as usual.

### Closing
The list (and any pending request for it) also goes away when: the cursor leaves the word (moves before the anchor, or to another line), the active tab changes, focus moves to the tree, the pick list or hover box opens, the buffer changes in a way other than typing/backspace inside the word (undo, paste, cut), the server for the file exits.

### Stale replies
A reply is applied only if: it is the newest completion request (sequence number), the active tab and editor focus are unchanged, and the cursor is still on the request's line at or after the anchor with only identifier characters between anchor and cursor. The buffer version may have moved (the user kept typing): the client then filters with the current word. A reply for a closed session is dropped.

### Accepting
- The main edit: the item's `textEdit` if present (range replaced by `newText`), else replace anchor..cursor with `insertText` (else `label`). When the user typed past the request (word grew), a `textEdit` range ending at the request's cursor is extended to the current cursor on the same line (VS Code does the same). Characters after the cursor are kept (insert mode).
- `insertTextFormat` 2 (snippet) despite `snippetSupport: false`: placeholders are reduced to their text (`${1:name}` -> `name`, `${1|a,b|}` -> `a`, `$1`/`$0`/`${0}` -> nothing, `\$` -> `$`), cursor at the end.
- `additionalTextEdits` (e.g. gopls adds the import): applied together with the main edit, all ranges in the pre-accept text, applied bottom-up so earlier ranges stay valid; the cursor ends after the inserted main text, shifted by lines the extra edits added above it.
- Item without `additionalTextEdits` and server with `resolveProvider`: the main edit is applied at once; then `completionItem/resolve` is sent; returned `additionalTextEdits` are applied only if the buffer version is still the one right after the accept (otherwise dropped, status `import not added: file changed`). Timeout 2 s, silent.
- Undo: the main edit plus its extra edits are one undo step (a resolve edit applied later is its own step).
- After accepting, the list closes. If the accepted text ends with a trigger character the list does not reopen (VS Code).

## Constraints
- Windows, Linux, macOS; no cgo (repo `CLAUDE.md`).
- Keys that terminals deliver: Ctrl+Space arrives as NUL (Bubble Tea v2 `ctrl+space`, some setups `ctrl+@`); no kitty keyboard protocol dependency.
- Requests in a `tea.Cmd`; no blocking in `Update`.
- No new dependencies.
- Server-supplied text (labels, details, edits) reaches the View: control characters, ANSI escapes, tabs, newlines and wide runes in labels/details must be neutralized (the hover review's Critical finding was a server-text panic in View; final review must look at this path).

## Approaches considered
- **A. One request per word, narrowed and sorted locally; re-ask only on `isIncomplete` (picked by the user).** VS Code's model; instant typing, no flicker, few stale replies; costs a small fuzzy matcher with tests.
- B. New request on every key, server filters: less code, but each key waits a round trip (50-200 ms gopls, more for pyright/tsserver), list lags or flickers, a stale reply per key.
- Local narrowing plus timed re-requests: more work than A without fixing anything A leaves open; dropped.
- (Insertion) Snippets with tab stops (A) vs plain text (B): user picked plain text for now.

## Decided by the user (2026-12-02)
Completion is the next feature; list pops up automatically while typing and also opens with Ctrl+Space; plain text insertion, no snippets (option B); local narrowing (approach A); the trigger/keys/box proposals in the conversation accepted as proposed.

## Calls made by Claude (user can override)
Word-start and trigger-character auto-open, not in mid-word, not on backspace; no auto-open in comments/strings (Ctrl+Space works there); Up/Down wrap; Tab and Enter both accept; non-identifier keys close and then act; no "loading" status; silent failures for auto-open, status messages for Ctrl+Space; 10 rows / 60 cells caps; ASCII kind tags; detail only on the selected row; snippet text stripped to plain if a server ignores `snippetSupport: false`; resolve-after-accept for extra edits with a version check; one undo step per accept.

## Settled after the builder check (Claude's calls)
1. **Hook point.** The open decision is made after the key's edit is applied, in the editor key path; the "word start" test looks at the text after the insert (the character before the new character). The request runs in the returned `tea.Cmd`, so it is queued after `syncLSP`'s `didChange` for that edit.
2. **Pending requests.** Newest wins (sequence number); an older pending request is not cancelled on the wire, its reply is ignored. A session is only one word: any key that closes the list (non-identifier character, cursor leaving the word, ...) also ends the session, so a reply arriving after it is dropped even if the cursor is still on the line. While a request for the current word is pending, typing more identifier characters does not send another one (one request per word); the reply is filtered with the word as it is when it arrives.
3. **Anchor vs server range.** The box position and the session's lifetime use Mango's anchor (identifier run). Filtering uses, per item, the text from the item's edit-range start (its `textEdit` range, else `itemDefaults.editRange`, else the anchor) to the cursor, as VS Code does; accepting replaces that same range (end extended to the current cursor). So preview, filter and result agree per item.
4. **Matcher input.** Follows from 3: the item's `filterText` (else `label`) is matched against that per-item word; no prefix stripping.
5. **"Visible".** Tab/Enter/Up/Down/PgUp/PgDn/Esc are taken by the list only while it is drawn: a reply applied and at least one item matching. A live session with no matches, or a pending request, leaves every key to the editor (Enter inserts a newline, Tab a tab).
6. **Resolve snapshot.** `Atomic` groups the accept into one undo step, but `Buffer.Version` is bumped per op; the snapshot is `Buffer.Version` read after the whole accept finished. A later resolve edit is applied in its own `Atomic` call (own undo step) only if `Version` still equals that snapshot.
7. **Resolve ordering and testing.** Resolve is sent from a `tea.Cmd` after the accept, so it is queued after the accept's `didChange`. The real-gopls test asserts the import via `additionalTextEdits` in the first reply (what gopls does); the resolve path is covered with the fake server only.
8. **Comment/string check.** `highlight.Span` carries only a style today; it gains a token category (comment / string / other) set from Chroma's token type: every `Comment*` type (including `CommentPreproc`, so `//go:` directives) and every `LiteralString*` type (raw strings, rune literals, docstrings). The check uses the latest spans the editor has (highlighting is async, spans can be one edit behind) and looks at the span covering the character before the anchor (for a trigger character, before the trigger): text left of the cursor does not change while typing a word, so stale spans give the right answer there. No re-lexing on demand.
9. **Box column.** The anchor's screen column comes from the editor's existing `visualCol` (tabs and wide runes), as the cursor does.
10. **Always-incomplete servers.** Literal VS Code behavior: re-ask on every word change while `isIncomplete`, newest wins, the old filtered list stays on screen meanwhile. No debounce; if a real server makes this noticeable, a debounce is a later fix.

## Left to the builder
- Where the code lives (likely `internal/lsp/completion.go` for `Client.Completion`, reply parsing, resolve; `internal/ui/completion.go` for the session, keys and box; the matcher as its own small file or package with table tests), names, how the box shares the pick list's row rendering.
- The exact scoring weights (tests define the expected order on cases such as `pl` -> `Println` before `apply`, `fpl` -> `fmt.Println`-style camel matches, exact prefix beats subsequence).
- How the comment/string check reads the Chroma token at the cursor (`internal/highlight` spans).
- The fake server (`lsptest`) gets a completion mode (items array, `CompletionList` with `isIncomplete`, `itemDefaults`, `textEdit`, `additionalTextEdits`, snippet text, resolve, null, error, slow) plus a real-gopls test (completion after `fmt.` and an unimported-package suggestion adding the import).
- Bubble Tea v2's exact keystroke name for Ctrl+Space on each OS (verify; accept both names above).
