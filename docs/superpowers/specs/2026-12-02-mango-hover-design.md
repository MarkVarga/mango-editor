# Mango: hover

## Intent
Show what the symbol under the cursor is (its type or signature and its doc comment) without leaving the file, the way VS Code's hover does. Keyboard only: Mango has no mouse support and this feature does not add it. Built on go-to-definition (`2026-12-02-mango-goto-definition-design.md`): same async request pattern, same stale-reply rules, same overlay drawing. The user's behavior reference is VS Code.

## Goals
- Ctrl+K then Ctrl+I (or Tab) in the editor asks the active file's language server for hover information at the cursor and shows it in a box next to the cursor.
- Code blocks in the hover (the signature) are colored like the editor; the rest is readable text without Markdown markup.
- Long docs can be scrolled: the same shortcut pressed while the box is open moves focus into it.
- The editor never freezes while the server works; a reply that arrives after the user moved on is dropped.

## Non-goals
Mouse hover and mouse support in general; signature help (parameter hints while typing); completion (next feature); clickable or followable links in the hover; hover in the file tree; hover on diagnostics (showing the error message under the cursor); a Markdown library.

## Anti-goals
- Typing blocked while a hover request is pending.
- A stale hover: the box pops up for a place the cursor already left, or over a different tab.
- Raw Markdown in the box (`**`, `[text](url)`, ``` fences, `\_` escapes).
- A Tab press that was meant as the chord's second key also inserting a tab character.
- The box drawn outside the editor area or breaking the line layout (wide runes, narrow terminals).

## Behavior

### The chord
- Ctrl+K in the editor (focus on editor, a tab open) arms the chord. Status: `Ctrl+K pressed, waiting for the second key…`.
- The next key:
  - `ctrl+i` or `tab` (terminals deliver Ctrl+I as Tab): hover. Disarms, the key does nothing else.
  - `esc`: disarms, clears the status, nothing else.
  - anything else: disarms, status `Ctrl+K <key> is not a command`, and the key does nothing else (VS Code swallows it too).
- Ctrl+K in the tree does nothing. The chord is cancelled by anything that changes the active tab or focus.
- Global shortcuts win over the chord and the box: Ctrl+Q, Ctrl+S, Ctrl+W, Ctrl+B, Ctrl+Tab/Ctrl+PgUp/PgDn (and their aliases), Alt+Left/Right and F12 pressed while the chord is armed or the box is open (focused or not) disarm the chord, close the box and then run as usual. "Swallowed" below applies only to editor keys (text, arrows, editing keys). Esc answering the install prompt keeps its existing meaning when no chord is armed and no box is open.
- A chord ended by Esc or a non-command key leaves an open, unfocused box open (only the chord is disarmed). Chord and box are independent states.

### Request
- Uses the active tab's buffer as currently synced (unsaved text included). Position = cursor line + rune column converted to UTF-16 (`lsp.RuneColToUTF16`), as F12 does.
- No server for the file type / server not ready: status `no language server for this file` / `no hover: <server> is not ready`.
- Status while waiting: `loading hover…`.
- Initialize advertises `textDocument.hover` with `contentFormat: ["markdown", "plaintext"]`.
- Reply forms accepted: `null`, `Hover` whose `contents` is `MarkupContent` (`{kind, value}`), a `MarkedString` (plain string = Markdown, or `{language, value}` = a code block in that language) or `MarkedString[]` (parts joined with a rule line between them). `range` is ignored.
- null / empty / only whitespace: status `no hover information`.
- Server error or timeout (10 s): status `hover failed: <message>` (`hover failed: timed out`).
- Stale replies are dropped, with the same rule as F12: applied only if the active tab, its buffer version, the cursor and editor focus are what they were when the chord finished, and no newer hover or F12 was sent. When a reply is dropped, the `loading hover…` status goes away.

### Rendering (light Markdown, picked approach)
- Fenced code blocks (```` ```lang ````): colored with `internal/highlight` using the fence language (map `go`, `python`, `typescript`/`ts`, `javascript`/`js`, `rust`, `lua`, `json`, `c`, `cpp`, `java`, `csharp`, `sh`/`bash` and the languages Mango installs servers for to a file extension; unknown or missing language = uncolored). `kind: plaintext` content and `{language, value}` parts follow the same rule (plaintext = no Markdown processing at all).
- `~~~` fences are treated like ```` ``` ```` fences.
- Indented code blocks (lines indented by a tab or 4+ spaces after a blank line, outside a list item): code, not reflowed, colored with the active file's language (Go doc comments put example code there). The indent is kept.
- Outside code blocks:
  - HTML entities (`&lt;`, `&amp;`, `&#39;`, ...) are decoded (stdlib `html.UnescapeString`).
  - Blockquote markers `> ` are stripped; the text is indented 2 cells.
  - List items reflow with a hanging indent (continuation lines line up under the item's text).
  - `[text](url)` -> `text`; bare URLs stay as they are.
  - Inline code `` `x` `` -> `x`; `**x**` / `__x__` -> `x`; single `*x*` emphasis -> `x`. Single `_` is left alone (identifiers like `max_len`).
  - Backslash escapes of ASCII punctuation (`\_`, `\[`, `\*`) -> the character.
  - Headings `# x` -> `x` (bold). A line of `---` / `***` / `___` -> a rule line `─` across the box.
  - List items keep their `- ` / `1. ` marker.
  - Paragraphs (consecutive non-blank lines) are reflowed to the box width; blank lines between paragraphs stay as one blank line. Leading and trailing blank lines are dropped.
- Code lines are not reflowed: a code line wider than the box is broken at the box width and continues on the next row (no horizontal scrolling).
- Tabs expand to 4 spaces. Wide runes count as 2 cells (use the same width functions as the editor).

### The box
```
│ fmt.Println(x)
│ ┌──────────────────────────────────────────┐
│ │func Println(a ...any) (n int, err error) │
│ │──────────────────────────────────────────│
│ │Println formats using the default formats │
│ │for its operands and writes to standard   │
│ │output. Spaces are always added between   │
│ └ 1-8 of 14 · Ctrl+K Tab to scroll ────────┘
```
- Drawn over the editor column like the F12 pick list: below the cursor row, or above it when it does not fit below; if it fits on neither side, on the side with more room, with fewer rows. Horizontal position starts at the cursor column, shifted left to stay inside the editor; never wider than the editor.
- Content width: the longest rendered line, capped at 80 cells and at the editor width minus the border. Paragraphs reflow to that width.
- Height: content rows capped at 12 and at the room available.
- When the content does not fit, the bottom border shows `<first>-<last> of <total>` and, while not focused, ` · Ctrl+K Tab to scroll`.
- Colors: border and text as the pick list (`pickBoxStyle`); code colored by Chroma.

### Closing and focus (VS Code behavior)
- Not focused (just opened): any key closes the box and is then handled normally (typing types, arrows move). Exceptions: Ctrl+K arms the chord and keeps the box open; Esc closes it and does nothing else.
- Ctrl+K Ctrl+I (or Tab) while the box is open and not focused: focuses it (no new request). Focused box is modal like the pick list: Up/Down scroll one row, PgUp/PgDn one box height, Home/End to the top/bottom, Esc closes; any other key closes it and does nothing else.
- The box also closes when the active tab changes, the buffer changes (version bump), focus moves to the tree, or F12 is pressed (F12 then runs). A terminal resize keeps it open and lays it out again.
- Opening a new hover replaces the open box.

### Folded-in fixes (deferred from the go-to-definition review)
- Pick list / overlay at terminal widths 17-19: the box must never be wider than the editor column or draw outside it (shared overlay code now serves both boxes).
- `looking up definition…` (and now `loading hover…`) is cleared as soon as the request becomes stale (typing, cursor move, tab change), not only when the dropped reply arrives.
- F12 on a definition that points at the cursor's own position does not record a history entry.
- Definition targets with a non-`file:` URI scheme: status `definition is in <scheme>: (not a file)` instead of the raw `file not found`.

## Constraints
- Windows, Linux, macOS; no cgo (repo `CLAUDE.md`).
- Keys must be ones terminals deliver: Ctrl+K arrives everywhere (0x0B); Ctrl+I arrives as Tab in legacy terminals, so `tab` is accepted as the second key. Do not depend on the kitty keyboard protocol.
- Requests run in a `tea.Cmd` goroutine; the reply comes back as a message (no blocking in Update).
- No new dependencies.

## Approaches considered
- **Light Markdown rendering with the existing Chroma highlighter (picked by the user).** No new dependency, the signature looks like the editor, covers what gopls and most servers send (code block + prose + links).
- A Markdown library (glamour): full rendering (tables, nested lists), but many dependencies, its own look, and unverified Lip Gloss v2 compatibility.
- Ask the server for plain text: least work, but the signature is not colored and servers differ in how they degrade.
- (Trigger) Keyboard only, mouse deferred (user). Mouse hover would need mouse mode, which takes over the terminal's own text selection: a separate project.

## Decided by the user
Hover next (planned after go-to-definition); keyboard only, mouse ignored for now; the VS Code shortcut Ctrl+K Ctrl+I; light Markdown rendering (approach A). 2026-12-02.

## Calls made by Claude (user can override)
Tab accepted as the chord's second key; any-key-closes plus Ctrl+K Ctrl+I-again-to-focus scrolling; 80-cell / 12-row caps; non-command chord keys swallowed (editor keys only; global shortcuts cancel and run); a chord ended without focusing leaves the box open; indented blocks are code in the file's language, entities decoded, blockquotes stripped, hanging indent for list items; the four deferred go-to-definition minors folded in.

## Left to the builder
- Where the code lives (likely `internal/lsp/hover.go` for `Client.Hover` and reply parsing, `internal/ui/hover.go` for the chord, request and box, a small renderer such as `internal/ui/markdown.go` or `internal/hover`), names, how the overlay code is shared with the pick list.
- The fence-language-to-extension map details.
- The fake server (`lsptest`) gets a hover answer mode for tests (MarkupContent markdown / plaintext, MarkedString, MarkedString[], null, error, slow), plus a real-gopls test like `TestGoplsDefinition`.
