# Find References Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Shift+F12 in the editor lists the references at the cursor in the existing pick list, each entry with its code line; Enter jumps (with history).

**Architecture:** Same shape as F12: `Client.References` in `internal/lsp`, an async `tea.Cmd` returning a `referencesMsg`, applied in `Update` under the F12 stale rule. The command goroutine also reads the code lines of files from disk; `Update` overrides them with open-tab buffer text, sorts, and opens a generalized `pickList`.

**Tech Stack:** Go 1.27, Bubble Tea v2, Lip Gloss v2, the `lsptest` fake server.

**Spec:** `docs/superpowers/specs/2026-12-02-mango-references-design.md` (read it; this plan argues from it). Model it on F12: `internal/ui/goto.go`, `internal/ui/picklist.go`, `internal/lsp/definition.go`.

## Global Constraints
- Windows, Linux, macOS (amd64 + arm64); no cgo. Gates before done: `go vet ./...`; `go test ./...` on Windows; `go test -race ./...` (Windows: `CGO_ENABLED=1`, `C:\msys64\mingw64\bin` on PATH); cross-compile `GOOS={windows,linux,darwin} GOARCH={amd64,arm64} go build ./...`; Linux suite in Docker `golang:1.27` (repo `CLAUDE.md`).
- Go is at `C:\Program Files\Go\bin` (prepend to PATH in Git Bash).
- Exact copy: `finding references…`, `no references found`, `references failed: timed out`, `references failed: <message>`, `no references: <server> is not ready`, `no language server for this file`, title `N references` (`1 reference` for one).
- Timeout 10 s (`defaultRefTimeout`), request `textDocument/references` with `context.includeDeclaration: true`.
- Go source with special characters (`…`, box drawing, `\u` escapes): write with the Write/Edit tools only, never heredoc/sed/perl (memory: escapes mangled).
- New tests must be shown to fail: a mutant per behavior via `.claude/tools/mutate` (`python .claude/tools/mutate/mutate.py <mutants.json> < /dev/null`); "build failed" does not count as caught.

## Review Focus
1. Code lines with tabs, escape sequences or control characters (server text and file text reaching `View`): must be neutralized with `cleanText` before measuring; box lines stay exactly the box width. Test in Task 2.
2. A reference into a file that is open with unsaved edits: the entry shows the buffer's text, not the disk text. Test in Task 3.
3. A reference whose line is past the end of the file (file shrank since the server indexed it) or a file that cannot be read: entry without code, no panic. Tests in Tasks 2/3.
4. F12 / hover / history move while references are pending (and vice versa): the older answer never opens a list or jumps. Test in Task 3.
5. Very long code lines and narrow terminals: box never wider than the editor; the selected row stays visible. Test in Task 2.

---

### Task 1: LSP `References`, capability and fake server

**Files:**
- Modify: `internal/lsp/definition.go` (rename `parseDefinition` -> `parseLocations(what string, raw json.RawMessage) ([]Location, error)`, error text `"<what> result: %w"`)
- Create: `internal/lsp/references.go`
- Modify: `internal/lsp/client.go:116-130` (initialize capabilities: `"references": map[string]any{}`)
- Modify: `internal/lsp/lsptest/fakeserver.go` (new mode env var + `answerReferences`)
- Test: `internal/lsp/definition_test.go`, `internal/lsp/client_test.go`

**Interfaces:**
- Produces: `func (c *Client) References(ctx context.Context, path string, pos Position) ([]Location, error)`; `lsptest.RefEnvVar = "MANGO_FAKE_REFS"` with modes:
  - `"many"`: `[a.go 2:5, other.go 3:5, a.go 0:0, a.go 2:5 (duplicate)]` (`a.go` = the requested file, `other.go` = `DefOtherFile` next to it)
  - `"one"`: `[a.go 2:5]`
  - `"far"`: `[a.go 99:0]` (past the end)
  - `"missing"`: `[a.go 2:5, gone.go 0:0]` (gone.go does not exist)
  - `"null"` (default), `"error"` (code -32603, message `boom`), `"slow"` (never answers)
  - every mode except slow answers error `includeDeclaration missing` unless params carry `context.includeDeclaration == true`.

- [ ] **Step 1: Tests.** In `definition_test.go` rename calls to `parseLocations("definition", …)` and add a case asserting the garbage error text starts with `references result:` when called with `"references"`. In `client_test.go`: `TestReferencesFakeServer` (start the fake server like the existing definition client tests, mode `many`, expect 3 locations in server order with the duplicate dropped; mode `null` -> nil, nil; mode `error` -> error containing `boom`); `TestInitializeAdvertisesReferences` (via `lsptest.InitParamsFile`, like the existing capability tests, assert `capabilities.textDocument.references` is present); `TestGoplsReferences` modeled on `TestGoplsDefinition` (skip without gopls; `helper` declared in helper.go and called from main.go; request on the call; loop until the result holds both `main.go` 2:14 and `helper.go` 2:5, compared with `lsp.SamePath`).
- [ ] **Step 2:** `go test ./internal/lsp/ -run "References|ParseDefinition|Advertises"` -> FAIL (undefined `References` / `parseLocations`).
- [ ] **Step 3:** Implement `parseLocations`, `References` (params: `textDocument.uri` as `PathToURI(Canonical(path))`, `position`, `context: {includeDeclaration: true}`), the capability, the fake server mode.
- [ ] **Step 4:** Same command -> PASS; whole `go test ./internal/lsp/...` green.
- [ ] **Step 5:** Mutants: drop `includeDeclaration` (fake server must make a test fail), drop the capability line, error prefix `"definition"` for both. Each must name a failing test.
- [ ] **Step 6:** Commit `feat(lsp): textDocument/references client and fake server mode`.

### Task 2: Pick list with title noun, code column and preselection

**Files:**
- Modify: `internal/ui/picklist.go`, `internal/ui/goto.go:85` (call site)
- Test: `internal/ui/picklist_test.go`

**Interfaces:**
- Produces: `func newPickList(noun string, locs []lsp.Location, code []string, sel int) *pickList` — title `fmt.Sprintf("%d %s", n, noun)` with `noun` singular when n == 1 (callers pass `"definition"` / `"reference"`; plural adds `s`); `code` nil or same length as `locs` (`""` = no code); `sel` is the preselected index, scrolled into view. `pickItem` gains `code string`. F12 calls `newPickList("definition", locs, nil, 0)`.
- Rendering: each row `mark + label padded to the widest label + "  " + code`, code drawn in a dimmer style (`pickCodeStyle`, Foreground 244; selected row keeps `pickSelStyle`). Code is passed through `cleanText` and `strings.TrimLeft(…, " ")` at construction. Box inner width = widest row + 2, capped at `maxW-2` as today (rows cut by `truncate`).

- [ ] **Step 1: Tests (pure, no server):** `TestPickTitleSingularPlural` (1 -> `1 reference`, 3 -> `3 references`, F12's `2 definitions` unchanged); `TestPickCodeColumnAligned` (labels `a.go:1`, `other.go:12` -> code starts at the same cell in both rows of `lines(80)` after `ansi.Strip`); `TestPickCodeNeutralized` (code `"\tx\t:= \x1b[31mred\x07"` -> row contains `x := red`, no ESC except the style's own: compare `ansi.Strip(row)`; every row `ansi.StringWidth` equal); `TestPickLongCodeFitsWidth` (code of 300 `x`, `lines(30)` -> every row width 30); `TestPickPreselectVisible` (15 items, `sel` 12 -> row `> ` holds item 12 in `lines`); `TestPickNoCode` (nil code -> rows as before, `TestManyResultsOpenPickList` still passes).
- [ ] **Step 2:** `go test ./internal/ui/ -run Pick` -> FAIL (signature).
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./internal/ui/` -> PASS.
- [ ] **Step 5:** Mutants: skip `cleanText`; drop label padding; ignore `sel`; always plural.
- [ ] **Step 6:** Commit `feat(ui): pick list title noun, code column, preselection`.

### Task 3: Shift+F12 find references

**Files:**
- Create: `internal/ui/references.go`, `internal/ui/references_test.go`
- Modify: `internal/ui/app.go` (fields `refTimeout time.Duration`, `refSeq int`, `refWant defRequest`; default `refTimeout: defaultRefTimeout`; `case referencesMsg:` in `Update`), `internal/ui/keys.go:192` (`shift+f12` before `shiftMovement`), `internal/ui/goto.go` (`dropStaleRequests` gets the refs case; `gotoDefinition` bumps `refSeq`), `internal/ui/hover.go` (`requestHover` bumps `refSeq`; `globalKeys` adds `"shift+f12"`), `internal/ui/history.go` (`travel` bumps `refSeq`), `docs/superpowers/specs/2026-12-02-mango-design.md:29` (keys row `Editor: Shift+F12 | find references; pick list (added by …references-design.md)`)

**Interfaces:**
- Consumes: `Client.References`, `lsptest.RefEnvVar` (Task 1); `newPickList("reference", locs, code, sel)` (Task 2); `editorMovedFrom`, `jumpToLocation` (existing).
- Produces: `func (m *Model) findReferences() tea.Cmd`; `type referencesMsg struct { seq int; locs []lsp.Location; disk map[string][]string; err error }` (`disk`: path -> file lines, `\r` trimmed, for every distinct file path in `locs` that could be read; absent = unreadable); `func (m *Model) applyReferences(msg referencesMsg)`; `const refWaiting = "finding references…"`, `defaultRefTimeout = 10 * time.Second`.
- Order (in `applyReferences`): locations in the active file first, then by `lsp.URIToPath` string, then by start line, then character. Preselect: the first entry in the active file whose range contains the cursor, end inclusive so a cursor right after the word counts (UTF-16 via `lsp.RuneColToUTF16`), else the first in the active file starting at or after it, else 0.
- Code text per entry: if a tab is open on that path (`lsp.SamePath`), the buffer line; else `disk[path]` line; line out of range or file unreadable -> `""`.
- Not ready / no server / error / timeout / empty: status copy from Global Constraints; non-empty: `m.endCompletion()`, `m.awaitingPaste = false`, `m.pick = newPickList(...)`, `m.fitPick()`, status cleared.

- [ ] **Step 1: Tests** (helpers like `defModel`, with `lsptest.RefEnvVar`; files `a.go` = `defSrc`, `other.go` = `"package a\n\n\nfunc other() { main() }\n"`): `TestShiftF12OpensList` (many -> title `3 references`, order `a.go:1`, `a.go:3`, `other.go:4`, code `func main() {}` on `a.go:3`, `func other() { main() }` on `other.go:4`, cursor unmoved); `TestShiftF12SingleStillLists` (one -> list with `1 reference`, no jump); `TestShiftF12EnterJumpsWithHistory` (`down`, `down`, `enter` -> other.go tab at 3:5, then `alt+left` back to a.go 0:0); `TestShiftF12Preselect` (cursor moved to line 2 col 6 before pressing -> selected entry `a.go:3`); `TestShiftF12UsesUnsavedText` (open other.go, type `X` at line start, switch back to a.go, Shift+F12 many -> other.go entry code starts `Xfunc other`); `TestShiftF12FarAndMissing` (far -> entry `a.go:100` without code; missing -> `gone.go:1` without code; no panic); `TestShiftF12NoResult` / `Error` / `Timeout` (status copy; timeout with `refTimeout` set to 50 ms and mode slow); `TestShiftF12NotReady` and `TestShiftF12NoServerForFile` (like the F12 ones); `TestShiftF12InTreeDoesNothing`; `TestShiftF12StaleReplyIgnored` (slow-free variant: build the reply msg by hand like `f12Reply`, type a char, deliver -> no list); `TestRefsCancelledByF12AndHover` (deliver a refs msg after `f12` was pressed -> dropped; deliver a definition msg after `shift+f12` -> dropped; same after `alt+left`); `TestRefsWaitingClearedOnTyping`; `TestShiftF12ClosesHoverBox` (open hover, Shift+F12 runs).
- [ ] **Step 2:** `go test ./internal/ui/ -run "ShiftF12|Refs"` -> FAIL.
- [ ] **Step 3:** Implement; disk reads only inside the returned command (never in `Update`). Check what Bubble Tea v2 reports for Shift+F12 (`Keystroke()` of the parsed `ESC[24;2~`) and note it in the commit message; add no alias unless a common terminal sends something else.
- [ ] **Step 4:** `go test ./internal/ui/` -> PASS; then all gates from Global Constraints, output pasted per gate.
- [ ] **Step 5:** Mutants: no sort; buffer text ignored (disk always); `refSeq` bump removed from `gotoDefinition`; `includeDeclaration`-free path (covered in Task 1); preselect ignored; dropStaleRequests refs case removed.
- [ ] **Step 6:** Commit `feat(ui): Shift+F12 find references`.

### Final
- [ ] Whole-branch review (Opus): point it at "file/server text reaching View" and at the interaction of the three request sequences.
- [ ] Merge `feat/references` into `main` with `--no-ff`, suite green after merge, rebuild `mg.exe`, delete the branch.
- [ ] Deferred findings appended at the end of this plan.

## Outcome and deferred findings (2026-12-02)
Commits: e4fa9f6 (lsp), 9c14157 (pick list), de5522b (Shift+F12), d8b4842 (final-review fixes). Final Opus review found 1 Critical (repeated `Canonical` inside Update: 300 refs froze the editor ~5.6 s on Windows; now once per distinct path via `lsp.PathKey` memo), 2 Important (file-name escapes reaching View through the label; PgUp/PgDn/Home/End closed the list), 3 Minor (code capped at 512 runes, canonical case-folded sort key, neutral `target is in <scheme>: (not a file)` copy) — all fixed in d8b4842; re-review clean. Deviations from the plan: newPickList labels for several entries in one file (tabLabels widened equal paths) fixed in de5522b; tab `activate` also bumps `refSeq`.

Deferred (not fixed):
- Shift+F12 checked only through Bubble Tea's decoder (`ESC[24;2~` -> `shift+f12`); not tried in real terminals (Windows Terminal, Linux terminals, iTerm2; rxvt's `ESC[24$` likeliest gap).
- `lsp.Canonical` expands Windows 8.3 names only for files that exist: a reference to a deleted file can sort slightly out of place.
- `PathKey` folds with `strings.ToLower`, `SamePath` with `EqualFold`: differ only on exotic Unicode (U+0130).
- `tabLabels` disambiguates by raw path, not canonical; `renderTabBar` draws labels without `cleanText` (pre-existing; only files the user opened).
- No cap on the number of files read for code lines (goroutine; memory/time unbounded for huge result sets).
- Server error text in the status bar not passed through `cleanText` (truncate already neutralizes control chars; cosmetic).
- `TestGoplsReferences` ignores `os.WriteFile` errors (same as `TestGoplsDefinition`).
