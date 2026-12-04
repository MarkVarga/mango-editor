# Mango: terminal code editor, first slice

**Date:** 2026-12-02 · **Status:** draft for review

## What it is
A VS Code-like editor that runs in the terminal. `mg [dir]` opens a folder (default: current directory).

## First slice: in scope
1. **File tree** on the left: folders first, then files, case-insensitive; lazy expand/collapse; `.git` hidden.
2. **One editor** on the right (no tabs, no splits): open, edit, save. Line numbers in the gutter.
3. **Syntax highlighting** chosen by file name, using Chroma (pure Go, no cgo).
4. **Language servers started automatically**: the first time a file of a known type opens, its server starts. Diagnostics show as a gutter marker; the message for the cursor line appears in the status bar. If the server isn't installed, the editor still works and the status bar shows the install command.
5. **Status bar**: path, unsaved marker, Ln/Col, language server state, diagnostic message.

## Out of scope (later slices)
Installing servers automatically (planned source: the mason-org/mason-registry data), go-to-definition (done since), tabs (done since), splits, mouse, search, undo/redo, selection and clipboard, config file, tree-sitter.

## Keys
| Key | Action |
|---|---|
| Ctrl+B | switch focus between tree and editor |
| Tree: Up/Down, Enter/Right, Left | move, expand dir or open file (focus goes to editor), collapse |
| Editor: arrows, Home/End, PgUp/PgDn | move cursor |
| Editor: typing, Enter, Backspace, Delete, Tab | edit (Tab inserts a tab character) |
| Ctrl+S | save |
| Ctrl+Q | quit; with unsaved changes the first press warns, the second quits |
| Ctrl+PgDn / Ctrl+PgUp (also Ctrl+Tab / Ctrl+Shift+Tab) | next / previous tab (added by the tabs slice) |
| Ctrl+W | close the tab; with unsaved changes it asks first (added by the tabs slice) |
| Editor: F12 | go to definition; several results open a pick list (added by `2026-12-02-mango-goto-definition-design.md`) |
| Editor: Shift+F12 | find references; pick list (added by `2026-12-02-mango-references-design.md`) |
| Ctrl+K Ctrl+I / Ctrl+K Tab | hover: show the language server's hover for the symbol at the cursor in a box; press again to scroll the box (hover slice) |
| Alt+Left / Alt+Right (also Alt+B / Alt+F) | back / forward through definition jumps |
| Ctrl+Space | completion: open the language server's suggestion list at the cursor; the list also opens at a word start and after a trigger character; Up/Down move, Tab/Enter accept only while the list is shown (a reply applied and at least one match), otherwise they edit as usual; Esc closes (completion slice) |

## Rules
- Files keep their line endings: a CRLF file is saved as CRLF.
- Tabs display as 4 columns.
- Binary files (a NUL byte in the first 8 KiB) don't open. Files over 1 MiB open without highlighting.
- ~~Opening another file while the current one has unsaved changes is refused ("save first").~~ Superseded by tabs: every file opens in its own tab (`2026-12-02-mango-tabs-design.md`).
- Language server stderr goes to a log file, never to the terminal.

## Known server table (first slice)
| Extensions | Server | languageId | Install hint |
|---|---|---|---|
| .go | `gopls` | go | `go install golang.org/x/tools/gopls@latest` |
| .ts .tsx .js .jsx | `typescript-language-server --stdio` | typescript / typescriptreact / javascript / javascriptreact | `npm i -g typescript-language-server typescript` |
| .py | `pyright-langserver --stdio` | python | `npm i -g pyright` |
| .rs | `rust-analyzer` | rust | `rustup component add rust-analyzer` |
