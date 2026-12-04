# Completion Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A VS Code-style suggestion list: opens by itself at a word start or after a server trigger character, opens on Ctrl+Space, narrows locally as you type, Tab/Enter insert plain text plus the server's extra edits (imports).

**Architecture:** `lsp.Client.Completion` sends `textDocument/completion` and normalizes the reply to `lsp.CompletionList`; the client keeps the server's `completionProvider` (trigger characters, resolve). A pure matcher package `internal/fuzzy` scores and orders items against the typed word. The UI keeps one completion session per word (`*completion` on the Model): request in a `tea.Cmd` after `syncLSP` queued the latest `didChange`, reply as `completionMsg` with a sequence number, filtered locally on every keystroke, drawn with the shared `overlayBox`. Accepting applies the main edit and `additionalTextEdits` in one `Atomic` undo step; `completionItem/resolve` fills missing extra edits afterwards.

**Tech Stack:** Go 1.27, Bubble Tea v2, Lip Gloss v2, Chroma (already in). No new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-02-mango-completion-design.md` (read its "Settled after the builder check" section: it overrides nothing but pins the edge cases).

## Global Constraints
- Windows, Linux, macOS (amd64 + arm64); no cgo; no new dependencies. Before done: six cross-compiles, `go vet`, suite on Windows + Docker `golang:1.27` (`MSYS_NO_PATHCONV=1` in Git Bash), `-race` (`CGO_ENABLED=1`, `C:\msys64\mingw64\bin` on PATH).
- Go at `C:\Program Files\Go\bin`; prepend to PATH in Git Bash. No bare stdin reads in commands; `< /dev/null` on long runs.
- Go source with `…`, `┌`, `─`: Write/Edit tools only (no heredoc, no sed).
- Every new test must be seen failing: one mutant per test via `.claude/tools/mutate` (the test, not the build, must fail).
- Exact copy from the spec: `no language server for this file`, `no completion: <server> is not ready`, `no completion: <server> does not offer it`, `completion failed: <message>`, `completion failed: timed out`, `no suggestions`, `import not added: file changed`, footer `<selected> of <total>`.
- Request timeout 10 s; resolve timeout 2 s; box max 10 rows, max 60 cells content width; detail only on the selected row.
- Initialize: `textDocument.completion = {"contextSupport": true, "completionItem": {"snippetSupport": false, "insertReplaceSupport": false, "documentationFormat": ["plaintext"], "resolveSupport": {"properties": ["additionalTextEdits"]}}}`.
- Server text reaching `View` (labels, details): control characters, ESC, tabs, newlines removed or replaced by a space before measuring; widths via `ansi.StringWidth`.

## Review Focus
1. **Enter/Tab while a request is pending or nothing matches.** Expected: newline / tab inserted, nothing accepted. Test: Task 6 `TestEnterTabInsertWhenListNotDrawn` (fake `slow`; and fake `items` with a word matching nothing).
2. **Fast typing past a slow first reply** (gopls cold start). Expected: one request for the word, reply filtered with the word as it is now; reply after leaving the word (space typed) dropped. Test: Task 5 `TestReplyFilteredWithCurrentWord` + `TestReplyAfterWordEndedDropped` + `TestOneRequestPerWord` (count via `CompletionCountFile`).
3. **Hostile server labels/details** (ESC sequences, `\n`, `\t`, 200-cell labels, CJK). Expected: every view line exactly the terminal width, no panic. Test: Task 6 `TestCompletionBoxHostileText` (fake mode `hostile`) at widths 80, 30, 19.
4. **Request order vs. the latest edit.** Expected: the fake server receives `didChange` for version N before the completion request made after edit N. Test: Task 5 `TestCompletionAfterDidChange` (fake logs method+version order to `CompletionCountFile`).
5. **Accept with an import edit above the cursor, then Ctrl+Z.** Expected: import line and word both inserted, cursor after the word on its shifted line; one undo removes both. Test: Task 7 `TestAcceptAppliesImportEdit` + `TestAcceptIsOneUndoStep`.

---

### Task 1: Token category on highlight spans

**Files:**
- Modify: `internal/highlight/highlight.go`
- Test: `internal/highlight/highlight_test.go`

**Interfaces:**
- Produces: `type TokenKind uint8` with `TokenOther`, `TokenComment`, `TokenString`; `Span` gains `Kind TokenKind`. Comment = Chroma `token.InCategory(chroma.Comment)` (includes `CommentPreproc`); string = `token.InSubCategory(chroma.LiteralString)` (raw strings, rune literals, docstrings).
- Also: `func KindAt(spans []Span, col int) TokenKind` — kind of the span covering rune `col`, `TokenOther` if none.
- [ ] **Step 1: Failing tests:** `TestSpanKinds` (Go source ``// c\nx := "s" + `r` + 'q'\n//go:build x`` → comment spans on lines 0 and 2, string spans for `"s"`, `` `r` ``, `'q'`, `x` is other), `TestSpanKindsPython` (`"""doc"""` → string, `# c` → comment), `TestKindAt` (inside, edge, beyond → other).
- [ ] **Step 2: Run** `go test ./internal/highlight` — FAIL.
- [ ] **Step 3: Implement.** Set `Kind` where spans are built; styles unchanged.
- [ ] **Step 4: Run** `go test ./...` — PASS; mutants.
- [ ] **Step 5: Commit** `feat(highlight): token kind on spans`.

### Task 2: `Client.Completion`, resolve and the fake server

**Files:**
- Create: `internal/lsp/completion.go`, `internal/lsp/completion_test.go`
- Modify: `internal/lsp/client.go` (capabilities; keep initialize result), `internal/lsp/lsptest/fakeserver.go`, `internal/lsp/client_test.go`

**Interfaces:**
- Produces:
  - `type TextEdit struct { Range Range; NewText string }` (in `protocol.go` if not there).
  - `type CompletionItem struct { Label, Detail, SortText, FilterText, InsertText string; Kind int; Preselect bool; Snippet bool; Edit *TextEdit; AdditionalEdits []TextEdit; Data json.RawMessage }` — `Snippet` = `insertTextFormat == 2`; `Edit` from `textEdit` (an `InsertReplaceEdit` → its `insert` range) or `itemDefaults.editRange` (plain range or `{insert, replace}` → insert) with `newText` = `textEditText` / `insertText` / `label`; `itemDefaults.insertTextFormat` applies to items without their own.
  - `type CompletionList struct { Incomplete bool; Items []CompletionItem }`.
  - `type CompletionTrigger struct { Kind int; Char string }` — kinds 1, 2, 3 per LSP.
  - `func (c *Client) Completion(ctx context.Context, path string, pos Position, trig CompletionTrigger) (CompletionList, error)`; `func parseCompletion(raw json.RawMessage) (CompletionList, error)` (`null` → empty; array or list; garbage → error).
  - `func (c *Client) ResolveCompletion(ctx context.Context, it CompletionItem) ([]TextEdit, error)` — sends the item back as the server sent it (keep the raw item JSON in an unexported field), returns its `additionalTextEdits`.
  - `func (c *Client) CompletionProvider() (triggers []string, resolve bool, ok bool)` — from the initialize result's `capabilities.completionProvider`; `ok=false` if absent.
  - initialize advertises the Global Constraints capability.
- Fake server: `lsptest.CompletionEnvVar` (`MANGO_FAKE_COMPLETION`): `items` (array: `Println`/fn detail `func(a ...any) (n int, err error)`, `Printf`, `Print`, `Sprint`, `apply`), `list` (same in a `CompletionList`), `incomplete` (`isIncomplete: true`, items filtered by the line text before the cursor), `defaults` (`itemDefaults.editRange` + items without edits), `textedit` (item with a `textEdit` starting 4 columns before the cursor), `import` (item `Join` with `additionalTextEdits` inserting `import "strings"\n` at line 1), `resolve` (item without extra edits; `completionItem/resolve` returns the import edit), `snippet` (`insertTextFormat: 2`, `Println(${1:a})$0`), `hostile` (labels/details with ESC, `\n`, `\t`, a 200-char label, CJK), `null`, `error` (`boom`), `slow` (never answers), `delay` (the `items` answer after 300 ms), `many` (15 fn items `Item01`..`Item15`). Unset = `null`. Initialize result advertises `completionProvider: {triggerCharacters: ["."], resolveProvider: true}` unless `MANGO_FAKE_COMPLETION=none` (no provider). `lsptest.CompletionCountFile` (`MANGO_FAKE_COMPLETION_LOG`): one line per completion request and per didChange (`change <version>` / `completion <line>:<char> <triggerKind>`).
- [ ] **Step 1: Failing tests:** `TestParseCompletionShapes` (table: null, array, list, incomplete, itemDefaults editRange + insertTextFormat, InsertReplaceEdit, textEditText, missing kind, garbage → error), `TestCompletionAgainstFakeServer` (modes list, import, error), `TestResolveCompletion` (mode resolve), `TestCompletionProvider` (fake: `["."]`, resolve true; mode none: ok false), `TestInitializeAdvertisesCompletion` (via `InitParamsFile`, exact capability object).
- [ ] **Step 2: Run** `go test ./internal/lsp -run 'Completion'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` — PASS; mutants.
- [ ] **Step 5: Commit** `feat(lsp): textDocument/completion and resolve`.

### Task 3: Fuzzy matcher

**Files:**
- Create: `internal/fuzzy/fuzzy.go`, `internal/fuzzy/fuzzy_test.go`

**Interfaces:**
- Produces:
  - `func Match(word, target string) (score int, matched []int, ok bool)` — case-insensitive subsequence of `word` in `target`; `matched` = rune indexes in `target` (for bold); empty word → `ok`, score 0, no indexes.
  - `type Candidate struct { Word, Target, SortText, Label string; Preselect bool }` and `func Rank(cands []Candidate) (order []int, matched [][]int)` — indexes of matching candidates, best first; ties by `SortText` (else `Label`), then `Label`; all words empty → server `SortText` order with the first `Preselect` moved to the top. (`Word` is per candidate because the filter word depends on the item's edit range, spec "Settled" 3.)
- Scoring (weights are the builder's; the tests pin the order): bonus for a match at index 0, for matches at word boundaries (start, after `_` or `.`, lower→Upper step), for contiguous runs, for exact case; penalty per skipped rune.
- [ ] **Step 1: Failing tests:** `TestMatchSubsequence` (`fpl`/`fmtPrintln` ok, `xyz`/`Println` not, case-insensitive), `TestMatchIndexes`, `TestRankOrder` (table: `pl` → `Println` before `apply`; `pr` → `Print` before `Sprint`; `Pri` exact case before `pri...` lower; `fb` → `fooBar` before `fabric`; `se` → `set_env`-boundary vs `case`), `TestRankTieBreak` (equal scores → sortText, then label), `TestRankEmptyWordPreselect`, `TestRankUnicode` (`ä` in target, CJK target: no panic, indexes are rune indexes).
- [ ] **Step 2: Run** `go test ./internal/fuzzy` — FAIL.
- [ ] **Step 3: Implement** a greedy left-to-right match with a boundary-preferring look-ahead (try the next boundary occurrence of a rune before the first plain one); score from the chosen indexes.
- [ ] **Step 4: Run** `go test ./...` — PASS; mutants.
- [ ] **Step 5: Commit** `feat(fuzzy): subsequence matcher and ranking`.

### Task 4: Applying a completion to the buffer

**Files:**
- Create: `internal/ui/complete_edit.go`, `internal/ui/complete_edit_test.go`

**Interfaces:**
- Consumes: Task 2 `lsp.CompletionItem`, `lsp.TextEdit`; `buffer.DeleteRange`, `Insert`, `InsertNewline`, `Atomic`; `lsp.UTF16ToRuneCol`.
- Produces:
  - `func plainSnippet(s string) string` — `${1:name}` → `name` (nested placeholders recursively), `${1|a,b|}` → `a`, `$1`/`$0`/`${0}` → ``, `\$` → `$`, `\}` → `}`, `\\` → `\`.
  - `func applyCompletion(b *buffer.Buffer, it lsp.CompletionItem, anchor, cur buffer.Pos) buffer.Pos` — inside one `b.Atomic`: main edit range = `it.Edit.Range` (UTF-16 → rune columns on its lines) with its end extended to `cur` when `cur` is later on the same line, else `anchor..cur`; text = `it.Edit.NewText` / `InsertText` / `Label`, through `plainSnippet` when `it.Snippet`; all edits (main + `AdditionalEdits`) sorted by start, applied bottom-up; returns the cursor = end of the inserted main text after line shifts from extra edits above it. Overlapping edits: drop the additional ones that overlap the main edit.
  - `func applyEdits(b *buffer.Buffer, edits []lsp.TextEdit)` — used by resolve (Task 7), same bottom-up rule, inside one `Atomic`.
- [ ] **Step 1: Failing tests:** `TestPlainSnippet` (table incl. nested and escapes), `TestApplyCompletionInsertText` (`fmt.Pr|` + `Println` → `fmt.Println|`), `TestApplyCompletionTextEditExtended` (edit range ends at request cursor, user typed 2 more chars → range extended, no leftovers), `TestApplyCompletionKeepsSuffix` (`Pr|xx` → `Println|xx`), `TestApplyCompletionImportAbove` (import edit at line 1 → cursor line +1), `TestApplyCompletionUTF16` (line with `😀` before the anchor), `TestApplyCompletionSnippetStripped`, `TestApplyCompletionOneUndoStep`.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'PlainSnippet|ApplyCompletion'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` — PASS; mutants.
- [ ] **Step 5: Commit** `feat(ui): apply completion edits`.

### Task 5: The completion session: triggers, request, stale replies

**Files:**
- Create: `internal/ui/completion.go`, `internal/ui/completion_test.go`
- Modify: `internal/ui/keys.go` (`editorKey` calls the trigger after an edit; `ctrl+space`/`ctrl+@`), `internal/ui/app.go` (Model fields, `completionMsg` in `Update`), `internal/ui/goto.go` (`dropStaleRequests` ends a session whose word was left), `internal/ui/app_test.go` (`namedKeys`: `ctrl+space`, `ctrl+@`)

**Interfaces:**
- Consumes: Tasks 1-3.
- Produces:
  - Model fields: `comp *completion` (nil = no session), `compSeq int`, `compTimeout time.Duration` (default 10 s).
  - `type completion struct { tab *tab; line int; anchor buffer.Pos; manual bool; pending bool; list lsp.CompletionList; shown []int; matched [][]int; sel, top int }` — `shown` = indexes into `list.Items` after `Rank`; drawn ⇔ a reply has been applied to this session and `len(shown) > 0` (spec "Settled" 5): expose as `func (c *completion) visible() bool`.
  - `type completionMsg struct { seq int; list lsp.CompletionList; err error }`.
  - `func (m *Model) maybeTriggerCompletion(typed string) tea.Cmd` — called by `editorKey` after a single typed insert (not paste/undo/backspace): auto rules from the spec "Opening (auto)" + "Settled" 1/8 (word start test on the text after the insert; comment/string via `highlight.KindAt(m.spans[line], anchorCol-1)` on the current spans; trigger chars from `CompletionProvider`); while a session for this word exists, does not request again unless `list.Incomplete` (then triggerKind 3, newest wins).
  - `func (m *Model) requestCompletion(manual bool, trig lsp.CompletionTrigger) tea.Cmd` — status rules (manual only), bumps `compSeq`, returns the request `tea.Cmd`.
  - `func (m *Model) applyCompletionReply(msg completionMsg)` — stale rule (spec "Stale replies" + "Settled" 2); refilter; empty + manual → `no suggestions`; errors manual only.
  - `func (m *Model) refilterCompletion()` — builds `fuzzy.Candidate` per item with `Word` = buffer text from the item's edit start (else anchor) to the cursor; resets `sel` to 0 when the shown set changes.
  - `func (m *Model) endCompletion()` — `comp = nil`, `compSeq++`.
- [ ] **Step 1: Failing tests** (`withFakeServer`, `t.Setenv(lsptest.CompletionEnvVar, …)`, `pumpScript`; reply contents checked on `m.comp`): `TestAutoOpenAtWordStart` (type `P` after a space → session, items arrive), `TestAutoOpenOnTriggerChar` (`fmt.` → request with triggerKind 2 and char `.`), `TestNoAutoOpenMidWord` (cursor before `x` in `ax`, type `b`), `TestNoAutoOpenOnDigitsOnly`, `TestNoAutoOpenOnBackspaceOrPaste`, `TestNoAutoOpenInCommentOrString` (Go `// P` and `"P`), `TestCtrlSpaceOpensAnywhere` (empty spot, mid-word, in a comment; both `ctrl+space` and `ctrl+@`), `TestCtrlSpaceStatus` (no server / not ready / mode none → exact copy), `TestCtrlSpaceNoSuggestions` (mode null), `TestCompletionFailedStatus` (manual: error and timed out; auto: silent), `TestOneRequestPerWord` (type `Prin` → 1 request in the log), `TestIncompleteReasks` (mode incomplete: each char → a new request, kind 3), `TestReplyFilteredWithCurrentWord` (mode delay: type `P`, then `ri` before the reply → shown = `Print`, `Printf`, `Println`, `Sprint` in that order, `apply` not shown), `TestReplyAfterWordEndedDropped` (space typed before reply → `comp == nil`, reply ignored), `TestCompletionAfterDidChange` (log shows `change N` before the `completion` line for the edit that made version N), `TestSessionEndsOnTabSwitchTreeFocusUndo` (also: cursor moved to another line, server exit), `TestCtrlSpaceWithSessionOpenNoNewRequest`.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'AutoOpen|NoAutoOpen|CtrlSpace|CompletionFailed|OneRequest|Incomplete|Reply|CompletionAfter|SessionEnds'` — FAIL.
- [ ] **Step 3: Implement.** If `TestCompletionAfterDidChange` fails because of queue order, fix in `lsp.Client` (request enqueued after a pending change for the same URI), not with a sleep.
- [ ] **Step 4: Run** `go test ./...` and `-race` on `./internal/ui` — PASS; mutants.
- [ ] **Step 5: Commit** `feat(ui): completion session, triggers and requests`.

### Task 6: The box and keys while it is drawn

**Files:**
- Modify: `internal/ui/completion.go`, `internal/ui/keys.go` (handled right after the pick-list / focused-hover blocks in `handleKeyPress`), `internal/ui/app.go` (`View` overlays the box; hover and pick list close a session)
- Test: `internal/ui/completion_test.go`

**Interfaces:**
- Consumes: Task 5 fields; `overlayBox`, `pickBoxStyle`, `visualCol`.
- Produces:
  - `func (c *completion) lines(items []lsp.CompletionItem, editorW int) []string` — row = kind tag (fixed width, dim) + label (matched runes bold) + on the selected row the detail (dim, `…`-truncated); content width capped at 60 and `editorW-2`; max 10 rows, scrolled to keep `sel` visible; footer `<sel+1> of <len(shown)>`; selected row reversed like the pick list. Server text sanitized (Global Constraints).
  - `func kindTag(kind int) string` — LSP kinds → `fn` (Function), `meth` (Method, Constructor), `var` (Variable), `fld` (Field, Property), `type` (Class, Struct, Enum, TypeParameter), `ifc` (Interface), `con` (Constant, EnumMember), `mod` (Module), `kw` (Keyword), `snip` (Snippet), `txt` (Text, unknown); all padded to one width.
  - `func (m *Model) completionKey(stroke, text string) (handled bool, cmd tea.Cmd)` — only when `m.comp.visible()`: up/down (wrap), pgup/pgdown (box height), tab/enter → accept (Task 7; until then: close), esc → end session; global keys → end session, not handled; anything else → not handled (editor runs it; Task 5's triggers then keep, refilter or end the session).
  - The box is positioned at the anchor's screen column (`visualCol` minus the editor's `lft`), via `overlayBox`.
- [ ] **Step 1: Failing tests:** `TestCompletionBoxDrawn` (view contains `fn`, `Println` and, on the selected row only, its detail), `TestCompletionBoxWidths` (80, 30, 19 → each view line exactly the width), `TestCompletionBoxHostileText` (mode hostile, widths 80/30/19, no ESC from the server text in the output except styling, no panic), `TestCompletionBoxPlacement` (cursor on last row → above; anchor near right edge → shifted inside), `TestCompletionUpDownWrap`, `TestCompletionScrollKeepsSelection` (mode many, down ×12 → selected row drawn, footer `13 of 15`), `TestEscEndsSession`, `TestEnterTabInsertWhenListNotDrawn` (Review Focus 1), `TestNonWordKeyClosesAndActs` (space → closed and typed; left → closed and moved; `.` → old session ended, `.` typed, new session with triggerKind 2), `TestGlobalKeysEndCompletion` (ctrl+s saves, f12 runs, ctrl+pgdown switches; session nil), `TestTypingRefilters` (mode items: `P` → 5 shown (`apply` matches as a subsequence), `Pri` → 4: `Print`, `Printf`, `Println`, then `Sprint`; `Prix` → 0 shown and box gone, backspace → the same 4 again), `TestHoverOrPickEndsCompletion`.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'CompletionBox|CompletionUpDown|CompletionScroll|EscEnds|EnterTabInsert|NonWordKey|GlobalKeysEnd|TypingRefilters|HoverOrPick'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` — PASS; mutants.
- [ ] **Step 5: Commit** `feat(ui): completion box and keys`.

### Task 7: Accepting and resolve

**Files:**
- Modify: `internal/ui/completion.go`, `internal/ui/app.go` (`resolveMsg` in `Update`)
- Test: `internal/ui/completion_test.go`

**Interfaces:**
- Consumes: Task 4 `applyCompletion`, `applyEdits`; Task 2 `ResolveCompletion`, `CompletionProvider`.
- Produces:
  - `func (m *Model) acceptCompletion() tea.Cmd` — applies the selected item, ends the session (no reopen even if the text ends with a trigger char), schedules highlight; when the item has no `AdditionalEdits` and the provider has `resolve`, records `version := m.buf.Version` after the accept (spec "Settled" 6) and returns the resolve `tea.Cmd` (2 s, silent on error).
  - `type resolveMsg struct { tab *tab; version int; edits []lsp.TextEdit }`; handling: same tab and `buf.Version == version` → `applyEdits`, else status `import not added: file changed` (only when `edits` is non-empty).
- [ ] **Step 1: Failing tests:** `TestAcceptTabAndEnter` (both accept `Println`, no tab/newline inserted), `TestAcceptAppliesImportEdit` (mode import, Review Focus 5), `TestAcceptIsOneUndoStep`, `TestAcceptSnippetPlain` (mode snippet → `Println(a)` with `${1:...}` gone), `TestAcceptTextEditMode` (mode textedit), `TestAcceptDoesNotReopenOnTriggerChar`, `TestResolveAddsImport` (mode resolve → import appears after the reply, separate undo step), `TestResolveDroppedAfterTyping` (type a char before the resolve reply → no import, status `import not added: file changed`).
- [ ] **Step 2: Run** `go test ./internal/ui -run 'Accept|Resolve'` — FAIL.
- [ ] **Step 3: Implement**; replace Task 6's tab/enter placeholder with `acceptCompletion`.
- [ ] **Step 4: Run** `go test ./...` and `-race` — PASS; mutants.
- [ ] **Step 5: Commit** `feat(ui): accept completions with extra edits and resolve`.

### Task 8: Docs, real gopls, platforms

**Files:**
- Modify: `docs/superpowers/specs/2026-12-02-mango-design.md` (Keys table: Ctrl+Space, Tab/Enter accept while the list is open; out-of-scope list no longer has completion)
- Modify: `internal/lsp/client_test.go` (`TestGoplsCompletion` next to `TestGoplsHover`)

- [ ] **Step 1: Add `TestGoplsCompletion`** (skips without gopls): module with `package main; import "fmt"; func main() { fmt.Pr }` → completion after `fmt.Pr` contains `Println`; second case `strings.Jo` in a file without the import → an item `Join` whose `AdditionalEdits` add `"strings"` (first reply, spec "Settled" 7). Run it locally.
- [ ] **Step 2: Edit** the first-slice spec.
- [ ] **Step 3: Cross-compile** all six; `go vet ./...` — no output.
- [ ] **Step 4: Linux suite** in Docker — all ok; `-race` on Windows — ok.
- [ ] **Step 5: Build** `go build -o mg.exe ./cmd/mg`; **commit** `docs: completion in the first-slice spec; real gopls completion test`.

## Deferred findings (after the final review, 2026-12-02)
Left on purpose; none loses user text. Fix when touching the area.
- Auto-open after string literals (`closesString` heuristic): Python literals with escapes, `%` or f-string parts (`"\n".join`, `"%s".format`, `f"{x}".`) and TS template literals do not auto-open after `.`; Go `"ab\"` and Python `"a""` (still open) do. Suggested fix: mark the lone-quote Error token on the Span and accept any string span whose last rune is the quote at that column.
- The on-demand one-line lex (used while spans are stale) has no context from earlier lines: the closing line of a multi-line raw string/template blocks word-start auto-open while typing fast.
- The lone-quote string rule applies to every Chroma lexer, not only Go.
- A manual session's re-ask for an incomplete list that comes back empty and complete shows `no suggestions` while typing.
- An incomplete reply arriving after the word changed is not re-asked until the next key.
- `ctrl+h` ends a visible list (the repo maps `ctrl+h` to word-delete); recheck if a terminal sends 0x08 for plain Backspace.
- `fitRunes` measures per rune, the rest per string (`StringWidth`): ZWJ / VS16 labels may be cut a cell early or late (lines stay clamped).
- Editors of 3 rows or fewer: the box (min 1 row + borders) may cover the cursor row; hover refuses to open there.
- `shiftCursor` (resolve) computes each edit from the original cursor column: two resolve edits on the cursor line before the cursor shift wrongly (imports never do this).
- A resolve reply after a tab switch is dropped with `import not added: file changed` although only the tab changed; could apply to that tab's buffer when its version matches.
- `Model.insertText` (keys.go) duplicates `cleanInsert`'s newline/control filtering from complete_edit.go.
- Test gaps: extra edit after the main edit; main range ending on another line than the cursor; `shiftCursor` with an edit below the cursor.
