# Go-to-Definition Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** F12 jumps to the definition at the cursor (VS Code style), with a pick list for several results and Alt+Left/Alt+Right history.

**Architecture:** `lsp.Client.Definition` sends `textDocument/definition` and normalizes the three reply shapes to `[]lsp.Location`. The UI runs it in a `tea.Cmd`; the reply arrives as `definitionMsg` carrying a request token, and is applied only if the token is still current. Jumps go through one `jumpTo(path, pos)` that uses `OpenFile` (tabs) and records history. The pick list is a small modal overlay drawn over the editor lines.

**Tech Stack:** Go 1.27, Bubble Tea v2, Lip Gloss v2.

**Spec:** `docs/superpowers/specs/2026-12-02-mango-goto-definition-design.md`

## Global Constraints
- Windows, Linux, macOS (amd64 + arm64); no cgo. Before done: six cross-compiles, `go vet`, suite on Windows + Docker `golang:1.27` (`MSYS_NO_PATHCONV=1` in Git Bash), `-race` (`CGO_ENABLED=1`, `C:\msys64\mingw64\bin` on PATH).
- Go at `C:\Program Files\Go\bin`; prepend to PATH in Git Bash. Never leave a bare `cat` reading stdin in a command (it hangs); pass `< /dev/null` to long test runs.
- Go source with `…`, `┌`, `─` etc.: Write/Edit tools only.
- Every new test must be seen failing (mutant per test: break the code, the test — not the build — must fail).
- Exact copy from the spec: `looking up definition…`, `no definition found`, `no language server for this file`, `no definition: <server> is not ready`, `definition failed: <message>`; pick-list title `<N> definitions`; entries `<label>:<line>` (1-based line).
- Timeout 10 s; history cap 50 per direction; pick list max 10 visible rows.

## Review Focus
1. **Stale reply after the user moved on** (typed, moved the cursor, switched tab, pressed F12 again). Expected: reply ignored, no jump, status cleared. Test: Task 3 `TestStaleDefinitionReplyIgnored` (three sub-cases: typed, cursor moved, newer F12).
2. **Target path spelled differently from the open tab** (case on Windows/macOS, `file://` URI with percent-encoding). Expected: switches to the existing tab. Test: Task 3 `TestJumpReusesTabForDifferentSpelling`.
3. **Target column past the end of a line edited since** (unsaved edits shortened the line, or a history entry points past EOF). Expected: clamped, no panic. Test: Task 5 `TestHistoryClampsToCurrentFile` and Task 3 `TestJumpClampsPosition`.
4. **Server dies or hangs mid-request.** Expected: status `definition failed: …` within the timeout, editing works meanwhile. Test: Task 3 `TestDefinitionTimeoutKeepsEditing` (fake mode `defslow`, timeout injected as 300 ms).
5. **Pick list open while another message arrives** (diagnostics, a second definition reply). Expected: list stays, keys still go to it, no jump from the stray reply. Test: Task 4 `TestPickListIgnoresOtherReplies`.

---

### Task 1: Folded-in fixes from the tabs review

**Files:**
- Modify: `internal/lsp/uri.go` (`SamePath`), `internal/ui/tabs.go` (`activate`)
- Test: `internal/lsp/uri_test.go` (create if missing, else add), `internal/ui/tabs_test.go`

**Interfaces:**
- Produces: `func samePathRule(goos, a, b string) bool` in `lsp` (unexported, testable per OS); `SamePath` calls it with `runtime.GOOS`. Folds case for `windows` and `darwin`.
- `activate` clears `m.status` and `m.awaitingPaste` when the active tab actually changes (not when re-activating the same tab).

- [ ] **Step 1: Failing tests:** `TestSamePathRulePerOS` (`/a/B.go` vs `/a/b.go`: windows true, darwin true, linux false); `TestSwitchClearsStatus` (save a → status `saved a`; ctrl+pgdown → status empty); `TestSwitchCancelsPendingPaste` (ctrl+v with a failing fake clipboard so `awaitingPaste` is set — see `selection_test.go` for the OSC 52 path; switch tab; then `tea.ClipboardMsg{Content: "zz"}` → no tab contains `zz`).
- [ ] **Step 2: Run** `go test ./internal/lsp ./internal/ui -run 'SamePathRule|SwitchClears|SwitchCancels'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` — PASS.
- [ ] **Step 5: Commit** `fix: path case on macOS, status and paste follow the active tab`.

### Task 2: `Client.Definition` and the fake server

**Files:**
- Create: `internal/lsp/definition.go`, `internal/lsp/definition_test.go`
- Modify: `internal/lsp/client.go` (initialize capabilities), `internal/lsp/lsptest/fakeserver.go`

**Interfaces:**
- Produces:
  - `type Location struct { URI string \`json:"uri"\`; Range Range \`json:"range"\` }`
  - `func (c *Client) Definition(ctx context.Context, path string, pos Position) ([]Location, error)` — params `{"textDocument":{"uri":PathToURI(Canonical(path))},"position":pos}`; result `null` → `nil, nil`; a single `Location` object, `[]Location`, or `[]LocationLink` (`targetUri` + `targetSelectionRange`) → `[]Location`; duplicates (same URI + start) removed, order kept.
  - `func parseDefinition(raw json.RawMessage) ([]Location, error)` (unit-testable without a server).
  - initialize capabilities gain `"definition": {"linkSupport": true}` under `textDocument`.
- Fake server: `textDocument/definition` answers depend on env `MANGO_FAKE_DEF` (new const `lsptest.DefEnvVar`): `one` (Location at line 2 char 5 in the same URI), `many` (two Locations: same URI line 0 and a second file `other.go` line 3, plus a duplicate of the first), `other` (one Location in `other.go` line 3 char 1, a file next to the requested one), `link` (one LocationLink, `targetSelectionRange` line 1 char 2, `targetRange` line 0), `null`, `error` (JSON-RPC error message `boom`), `slow` (never answers). Unset = `null`. Export the second file name as `lsptest.DefOtherFile`.

- [ ] **Step 1: Failing tests:** `TestParseDefinitionShapes` (table: null, object, array, links, duplicates, garbage → error); `TestDefinitionAgainstFakeServer` (modes one, many, link, null, error via `startFake`; `error` returns an error containing `boom`); `TestInitializeAdvertisesDefinition` (fake server writes the received initialize capabilities to a file like `ConfigReplyFile`; assert `textDocument.definition.linkSupport == true`).
- [ ] **Step 2: Run** `go test ./internal/lsp -run 'Definition|Advertises'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` — PASS.
- [ ] **Step 5: Commit** `feat(lsp): textDocument/definition`.

### Task 3: F12 and the jump

**Files:**
- Create: `internal/ui/goto.go`, `internal/ui/goto_test.go`
- Modify: `internal/ui/keys.go` (F12 in `editorKey` / `handleKey`), `internal/ui/app.go` (Model fields, `update` handles `definitionMsg`), `internal/ui/app_test.go` (`namedKeys` gains `"f12": tea.KeyF12`)

**Interfaces:**
- Consumes: Task 2 `Client.Definition`, `Location`.
- Produces:
  - Model fields: `defSeq int` (incremented per F12 and whenever the request becomes stale), `defWant defRequest` (`tab *tab`, `version int`, `cur buffer.Pos`, `seq int`), `defTimeout time.Duration` (default 10 s; tests set it).
  - `type definitionMsg struct { seq int; locs []lsp.Location; err error }`.
  - `func (m *Model) gotoDefinition() tea.Cmd` — status rules from the spec; returns the request cmd.
  - `func (m *Model) jumpTo(path string, pos buffer.Pos) bool` — `OpenFile` + cursor (clamped via `buf.Clamp`) + clear selection + `scrollToCursor` + focus editor; false (status from `OpenFile`) when the file cannot be opened. Records history via the hook Task 5 fills (`m.pushBack(place)` — a no-op stub in this task).
  - `func locToPos(b *buffer.Buffer, r lsp.Range) buffer.Pos` — UTF-16 → rune column, line clamped.
  - Applying a reply: ignore unless `msg.seq == m.defSeq` and the active tab/version/cursor equal `defWant`; one location → `jumpTo`; several → Task 4 opens the pick list (in this task: jump to the first, with a TODO removed by Task 4); none → `no definition found`; err → `definition failed: <err>` (context deadline → `definition failed: timed out`).

- [ ] **Step 1: Failing tests** (fake server via `withFakeServer`, mode via `t.Setenv(lsptest.DefEnvVar, ...)`, multi-step flows with `pumpScript` from `lsp_test.go`): `TestF12JumpsInSameFile` (mode one → cursor (2,5)), `TestF12OpensOtherFileTab` (mode other → new tab `other.go` active, cursor (3,1)), `TestF12LinkUsesSelectionRange` (cursor (1,2)), `TestF12NoResult` (status `no definition found`), `TestF12ServerError` (status starts `definition failed: ` and contains `boom`), `TestF12NoServerForFile` (`.txt` → `no language server for this file`), `TestF12ServerNotReady` (press F12 before the server is ready → `no definition: gopls is not ready`), `TestF12InTreeDoesNothing`, `TestStaleDefinitionReplyIgnored` (sub-tests: typed, moved cursor, second F12 — the first reply applies nothing), `TestJumpReusesTabForDifferentSpelling` (open `a.go`; reply URI for `A.GO` on Windows / same path percent-encoded elsewhere → still one tab), `TestJumpClampsPosition` (reply line 99 char 99 on a 2-line file → cursor on last line end), `TestDefinitionTimeoutKeepsEditing` (mode slow, `m.defTimeout = 300ms`; type while waiting → text changes; then status `definition failed: timed out`), `TestWaitingStatusShown` (`looking up definition…` right after F12).
- [ ] **Step 2: Run** `go test ./internal/ui -run 'F12|Stale|JumpReuses|JumpClamps|Timeout|WaitingStatus'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` — PASS.
- [ ] **Step 5: Commit** `feat(ui): F12 go to definition`.

### Task 4: Pick list

**Files:**
- Create: `internal/ui/picklist.go`, `internal/ui/picklist_test.go`
- Modify: `internal/ui/goto.go` (several results open the list), `internal/ui/keys.go` (list takes keys first), `internal/ui/app.go` (`render` overlays it)

**Interfaces:**
- Produces: `type pickList struct { title string; items []pickItem; sel, top int }`, `type pickItem struct { label string; path string; pos buffer.Pos }`; Model field `pick *pickList` (nil = closed); `func (p *pickList) key(stroke string) (chosen *pickItem, closed bool)`; `func (m Model) overlayPick(lines []string) []string` — draws a bordered box (title `<N> definitions`, entries `<label>:<line>` from `tabLabels` over the result paths, selected row marked `>`, max 10 rows, scrolls) onto the editor lines below the cursor row (above if no room), clipped to the editor width; every output line keeps its exact cell width.
- Keys while open: up/down move (no wrap), enter → close + `jumpTo`, any other key → close only (the key is NOT handled further).

- [ ] **Step 1: Failing tests:** `TestManyResultsOpenPickList` (mode many → `m.pick` with 2 items after dedupe, title `2 definitions`, view contains `a.go:1` and `other.go:4`), `TestPickListEnterJumps` (down, enter → active file `other.go`, cursor line 3), `TestPickListEscCloses` (no jump, cursor unchanged), `TestPickListOtherKeyClosesOnly` (type `x` → list closed, buffer text unchanged), `TestPickListScrollsPast10` (unit: 15 items, down x12 → visible window contains item 12, `top > 0`), `TestPickListKeepsLineWidths` (view lines all 80 cells with the list open, also at width 30), `TestPickListIgnoresOtherReplies` (list open; deliver a `definitionMsg` with the current seq and one location → list still open, no jump).
- [ ] **Step 2: Run** `go test ./internal/ui -run 'PickList|ManyResults'` — FAIL.
- [ ] **Step 3: Implement** (while `m.pick != nil`, `handleKey` sends every key to it before anything else; `definitionMsg` is ignored while it is open).
- [ ] **Step 4: Run** `go test ./...` — PASS.
- [ ] **Step 5: Commit** `feat(ui): pick list for several definitions`.

### Task 5: History

**Files:**
- Create: `internal/ui/history.go`, `internal/ui/history_test.go`
- Modify: `internal/ui/goto.go` (`pushBack` real), `internal/ui/keys.go` (`alt+left`, `alt+right`, any focus)

**Interfaces:**
- Produces: `type place struct { path string; pos buffer.Pos }`; Model fields `back, fwd []place`; `func (m *Model) pushBack(p place)` (appends, clears `fwd`, caps at 50 dropping the oldest); `func (m *Model) goBack()` / `goForward()` — push current place onto the other stack, pop and `jumpToPlace` (which does not record history); an entry whose file cannot be opened is dropped and the next one tried, status `skipped <label>: <reason>`; positions clamped.
- Builder check from the spec: in this Bubble Tea version, confirm the keystroke names for Option+Left/Right on macOS Terminal.app with "Use Option as Meta" (look at how the parser maps `ESC b` / `ESC f`); if they arrive as `alt+b` / `alt+f`, bind those too and note it in the commit message; otherwise ledger a ruling.

- [ ] **Step 1: Failing tests:** `TestAltLeftReturnsAfterJump` (F12 to other.go, alt+left → back in a.go at the original cursor), `TestAltRightRedoes`, `TestNewJumpClearsForward`, `TestHistoryCappedAt50` (unit on pushBack), `TestHistoryReopensClosedFile` (jump, ctrl+w the original tab, alt+left → reopened), `TestHistorySkipsUnopenableFile` (delete the file from disk, alt+left → skipped, status starts `skipped`), `TestHistoryClampsToCurrentFile` (entry at line 9 of a file now 2 lines long → cursor on last line), `TestHistoryEmptyIsNoop`, `TestTabSwitchAddsNoHistory`.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'Alt|History|NewJump|TabSwitchAdds'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` and the race run — PASS.
- [ ] **Step 5: Commit** `feat(ui): Alt+Left/Alt+Right navigation history`.

### Task 6: Docs and platform check

**Files:**
- Modify: `docs/superpowers/specs/2026-12-02-mango-design.md` (Keys table: F12, Alt+Left/Right; the "Out of scope" line no longer lists go-to-definition)

- [ ] **Step 1: Edit** the first-slice spec.
- [ ] **Step 2: Cross-compile** all six; `go vet ./...` — no failures.
- [ ] **Step 3: Linux suite** in Docker — all ok.
- [ ] **Step 4: Real-server smoke test:** `go test ./internal/lsp -run TestGoplsIntegration` style — add `TestGoplsDefinition` (skips when gopls is not installed): a two-file Go module, definition of a function call lands in the other file. Run it locally (gopls is installed under `%LOCALAPPDATA%\mango\servers`; point `PATH` at it if `lsp.Resolve` does not find it).
- [ ] **Step 5: Build** `go build -o mg.exe ./cmd/mg`; **commit** `docs: go-to-definition in the first-slice spec` (+ the gopls test).
