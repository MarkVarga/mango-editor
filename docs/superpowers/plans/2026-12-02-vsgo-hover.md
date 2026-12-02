# Hover Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ctrl+K Ctrl+I (or Tab) shows the language server's hover for the symbol at the cursor in a box next to it, VS Code style, keyboard only.

**Architecture:** `lsp.Client.Hover` sends `textDocument/hover` and normalizes the reply shapes to `[]lsp.HoverPart`. A pure renderer package `internal/mdlite` turns parts into width-fitted, styled lines (light Markdown, code blocks via `internal/highlight`). The UI reuses the F12 pattern: request in a `tea.Cmd`, reply as `hoverMsg` with a sequence number, dropped when stale; the box is drawn by an overlay helper shared with the pick list.

**Tech Stack:** Go 1.27, Bubble Tea v2, Lip Gloss v2, Chroma (already in), stdlib `html`.

**Spec:** `docs/superpowers/specs/2026-12-02-vsgo-hover-design.md`

## Global Constraints
- Windows, Linux, macOS (amd64 + arm64); no cgo; no new dependencies. Before done: six cross-compiles, `go vet`, suite on Windows + Docker `golang:1.27` (`MSYS_NO_PATHCONV=1` in Git Bash), `-race` (`CGO_ENABLED=1`, `C:\msys64\mingw64\bin` on PATH).
- Go at `C:\Program Files\Go\bin`; prepend to PATH in Git Bash. No bare stdin reads in commands; `< /dev/null` on long runs.
- Go source with `…`, `┌`, `─`, `·`: Write/Edit tools only (no heredoc, no sed).
- Every new test must be seen failing: one mutant per test via `.claude/tools/mutate` (the test, not the build, must fail).
- Exact copy from the spec: `Ctrl+K pressed, waiting for the second key…`, `Ctrl+K <key> is not a command`, `loading hover…`, `no hover information`, `no language server for this file`, `no hover: <server> is not ready`, `hover failed: <message>`, `hover failed: timed out`, footer `<first>-<last> of <total>` and ` · Ctrl+K Tab to scroll`, `definition is in <scheme>: (not a file)`.
- Timeout 10 s; box content max 80 cells wide, max 12 rows; tabs expand to 4 spaces.

## Review Focus
1. **Tab as the chord's second key inserting a tab character** (and Ctrl+K then Tab with a selection active). Expected: hover only, buffer unchanged. Test: Task 4 `TestChordTabDoesNotInsert` (with and without a selection).
2. **Hover reply after the user typed or moved** (gopls is slow on first request). Expected: no box, `loading hover…` gone right after the keystroke (not when the reply lands). Test: Task 4 `TestStaleHoverReplyIgnored` + `TestLoadingStatusClearedOnEdit`.
3. **Real gopls doc with indented example code, entities and long lines in a narrow terminal (width 30).** Expected: code kept unwrapped-then-broken, no raw `&lt;`, every view line exactly the terminal width. Test: Task 3 `TestRenderGoplsLikeDoc` (fixture copied from a real gopls `fmt.Println`/`strings.NewReplacer` hover) + Task 5 `TestHoverBoxKeepsLineWidths`.
4. **Global shortcut pressed while the chord is armed or the box focused** (Ctrl+S, Ctrl+Q, F12). Expected: chord/box gone, the shortcut runs. Test: Task 5 `TestGlobalKeysWinOverHover` (table over ctrl+s, ctrl+pgdown, f12, alt+left).
5. **Cursor near the bottom or right edge, short editor (height 5).** Expected: box above or on the roomier side with fewer rows, never past the editor. Test: Task 5 `TestHoverBoxPlacement` (bottom row, right edge, height 5).

---

### Task 1: Folded-in go-to-definition fixes + shared overlay

**Files:**
- Create: `internal/ui/overlay.go`, `internal/ui/overlay_test.go`
- Modify: `internal/ui/picklist.go` (`overlayPick` uses the helper), `internal/ui/goto.go`, `internal/ui/keys.go`, `internal/ui/app.go`
- Test: `internal/ui/goto_test.go`, `internal/ui/picklist_test.go`

**Interfaces:**
- Produces:
  - `func overlayBox(lines, box []string, w, minRow, cursorRow, cursorCol int) []string` — places `box` below `cursorRow` (above if it does not fit), column `cursorCol` shifted left to fit, clipped so it never exceeds `w` cells or rows above `minRow` (the tab bar); every output line exactly `w` cells. `overlayPick` becomes a thin call.
  - `func (m *Model) dropStaleRequests()` — called at the end of every key handling: if a definition request is pending and the active tab, buffer version, cursor or focus differ from `defWant`, bump `defSeq` and clear `looking up definition…` (Task 4 extends it to hover).
  - In `jumpToLocation`: non-`file:` URI → status `definition is in <scheme>: (not a file)`, no jump; a target equal to the current file + cursor → no history entry.
- [ ] **Step 1: Failing tests:** `TestOverlayBoxWidths` (unit: w 17, 18, 19, 30 with a box wider than w → each line exactly w cells, no panic), `TestPickListAtWidth17to19` (model view at those widths with the list open → all lines fit), `TestWaitingStatusClearedOnTyping` (fake mode `slow`, F12, type `x` → status empty immediately), `TestSelfPointingF12NoHistory` (reply = current position → alt+left is a no-op), `TestNonFileURIStatus` (fake reply `jdt://x/y` → status `definition is in jdt: (not a file)`, tabs unchanged). Add a `nonfile` mode to `lsptest` `DefEnvVar` for the last one.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'OverlayBox|Width17|WaitingStatusCleared|SelfPointing|NonFileURI'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` — PASS; mutants for the five tests.
- [ ] **Step 5: Commit** `fix(ui): overlay fits narrow editors, stale F12 status, self-jump and non-file targets`.

### Task 2: `Client.Hover` and the fake server

**Files:**
- Create: `internal/lsp/hover.go`, `internal/lsp/hover_test.go`
- Modify: `internal/lsp/client.go` (initialize capabilities), `internal/lsp/lsptest/fakeserver.go`, `internal/lsp/client_test.go`

**Interfaces:**
- Produces:
  - `type HoverPart struct { Kind string; Lang string; Value string }` — `Kind` is `"markdown"`, `"plaintext"` or `"code"` (`Lang` set only for `"code"`).
  - `func (c *Client) Hover(ctx context.Context, path string, pos Position) ([]HoverPart, error)` — params like `Definition`; `null`/missing contents → `nil, nil`.
  - `func parseHover(raw json.RawMessage) ([]HoverPart, error)` — `MarkupContent` → one part of its kind; string `MarkedString` → markdown; `{language, value}` → code; arrays → one part each, in order; parts whose value is only whitespace dropped; garbage → error.
  - initialize: `textDocument.hover = {"contentFormat": ["markdown", "plaintext"]}`.
- Fake server: `textDocument/hover` per new `lsptest.HoverEnvVar` (`VSGO_FAKE_HOVER`): `markdown` (MarkupContent ```` ```go\nfunc F(a int) string\n```\n\nF does **things**. ````), `plaintext`, `marked` (plain string), `markedlist` (`[{"language":"go","value":"var x int"}, "doc"]`), `null`, `blank` (MarkupContent `"  \n"`), `error` (`boom`), `slow`. Unset = `null`. Export the markdown fixture as `lsptest.HoverMarkdown`.
- [ ] **Step 1: Failing tests:** `TestParseHoverShapes` (table over every shape above), `TestHoverAgainstFakeServer` (modes markdown, markedlist, null, error), `TestInitializeAdvertisesHover` (via `InitParamsFile`).
- [ ] **Step 2: Run** `go test ./internal/lsp -run 'Hover'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` — PASS; mutants.
- [ ] **Step 5: Commit** `feat(lsp): textDocument/hover`.

### Task 3: Light Markdown renderer

**Files:**
- Create: `internal/mdlite/mdlite.go`, `internal/mdlite/mdlite_test.go`, `internal/mdlite/testdata/gopls_*.md`

**Interfaces:**
- Consumes: Task 2 `lsp.HoverPart`; `highlight.Highlight(filename, text)`.
- Produces: `func Render(parts []lsp.HoverPart, maxWidth int, fileLang string) []string` — styled lines (ANSI), each at most `maxWidth` cells, no trailing padding; parts separated by a `─` rule line of the content width; `fileLang` (a file extension like `.go`) colors indented code blocks. Also `func LangExt(lang string) string` (fence language → extension, `""` if unknown).
- Rules (all from the spec's Rendering section): ```` ``` ````/`~~~` fences, indented code blocks (after a blank line, outside a list), code never reflowed but broken at `maxWidth`; links → text; inline code, `**`/`__`/single `*` stripped, single `_` kept; backslash-punctuation unescaped; `html.UnescapeString` outside code; headings bold without `#`; `---`/`***`/`___` → rule; `> ` stripped + 2-cell indent; list items reflow with a hanging indent; paragraphs reflowed; blank runs collapsed, leading/trailing blanks dropped; tabs → 4 spaces; widths via `ansi.StringWidth`.
- [ ] **Step 1: Failing tests** (assert on `ansi.Strip` output; one color test): `TestRenderFenceKeepsCode`, `TestRenderFenceColored` (go fence contains an ANSI escape, unknown lang does not), `TestRenderIndentedCodeUsesFileLang`, `TestRenderLinksAndEmphasis` (`[a](u) **b** *c* \`d\` max_len \_x` → `a b c d max_len _x`), `TestRenderEntities` (`&lt;T&gt;` → `<T>` in prose, unchanged inside code), `TestRenderHeadingAndRule`, `TestRenderBlockquote`, `TestRenderListHangingIndent`, `TestRenderReflowAndBlankLines`, `TestRenderCodeBrokenAtWidth`, `TestRenderPlaintextUntouched` (`**x**` stays), `TestRenderPartsSeparated`, `TestRenderWideRunes` (CJK line at width 10 → every line ≤ 10 cells), `TestRenderGoplsLikeDoc` (testdata fixture at widths 80 and 30: no `&lt;`, no `](`, no ```` ``` ````, all lines ≤ width).
- [ ] **Step 2: Run** `go test ./internal/mdlite` — FAIL.
- [ ] **Step 3: Implement** as two passes: classify lines into blocks (code / paragraph / list item / heading / rule / quote), then lay each block out at the width.
- [ ] **Step 4: Run** `go test ./...` — PASS; mutants.
- [ ] **Step 5: Commit** `feat(mdlite): light Markdown rendering for hovers`.

### Task 4: The chord and the hover request

**Files:**
- Create: `internal/ui/hover.go`, `internal/ui/hover_test.go`
- Modify: `internal/ui/keys.go`, `internal/ui/app.go` (Model fields, `hoverMsg` in update), `internal/ui/goto.go` (F12 also bumps `hoverSeq`), `internal/ui/app_test.go` (`namedKeys`: `ctrl+k`, `ctrl+i` if missing)

**Interfaces:**
- Consumes: Task 1 `dropStaleRequests`; Task 2 `Client.Hover`.
- Produces:
  - Model fields: `chordArmed bool`, `hoverSeq int`, `hoverWant defRequest`, `hoverTimeout time.Duration` (default 10 s), `hover *hoverBox` (nil = closed; Task 5 draws it).
  - `type hoverMsg struct { seq int; parts []lsp.HoverPart; err error }`; `type hoverBox struct { tab *tab; version int; parts []lsp.HoverPart; focused bool; top int }`.
  - `func (m *Model) requestHover() tea.Cmd` — status rules and copy from the spec; bumps `hoverSeq` and `defSeq`.
  - `func (m *Model) applyHover(msg hoverMsg)` — stale rule as F12 (seq, tab, version, cursor, focus); empty → `no hover information`; errors as spec; else `m.hover = &hoverBox{...}`.
  - `func isGlobalKey(stroke string) bool` — `ctrl+q ctrl+s ctrl+w ctrl+b ctrl+tab ctrl+shift+tab ctrl+pgdown ctrl+pgup alt+left alt+right alt+b alt+f f12`.
  - Chord handling in `handleKey` after the pick-list block: armed + global key → disarm, fall through; armed + `ctrl+i`/`tab` → disarm, `requestHover` (or focus an open box — Task 5); armed + `esc` → disarm, clear status; armed + other → disarm, status `Ctrl+K <stroke> is not a command`, return. `ctrl+k` in the editor → arm + status; in the tree → nothing. `dropStaleRequests` also handles hover.
- [ ] **Step 1: Failing tests** (`withFakeServer`, `t.Setenv(lsptest.HoverEnvVar, …)`, `pumpScript`): `TestChordShowsHover` (ctrl+k, ctrl+i → `m.hover` with the markdown parts), `TestChordTabDoesNotInsert` (ctrl+k, tab, with and without selection → text unchanged), `TestChordStatus` (after ctrl+k the exact waiting copy), `TestChordUnknownKeySwallowed` (ctrl+k, `x` → status `Ctrl+K x is not a command`, no `x` typed), `TestChordEscCancels`, `TestCtrlKInTreeDoesNothing`, `TestHoverNoInformation` (null and blank), `TestHoverServerError` (`hover failed: ` + `boom`), `TestHoverTimeout` (slow, 300 ms → `hover failed: timed out`, typing works meanwhile), `TestHoverNoServer` / `TestHoverNotReady` (exact copy), `TestStaleHoverReplyIgnored` (sub-tests: typed, moved, tab switch, F12 after), `TestLoadingStatusClearedOnEdit`.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'Chord|Hover|CtrlKInTree|LoadingStatus'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` — PASS; mutants.
- [ ] **Step 5: Commit** `feat(ui): Ctrl+K Ctrl+I requests hover`.

### Task 5: The hover box, focus and closing

**Files:**
- Modify: `internal/ui/hover.go`, `internal/ui/keys.go`, `internal/ui/app.go` (`View` overlays the box after the pick list check)
- Test: `internal/ui/hover_test.go`

**Interfaces:**
- Consumes: Task 1 `overlayBox`; Task 3 `mdlite.Render`; Task 4 fields.
- Produces:
  - `func (h *hoverBox) lines(editorW, room int, fileExt string) []string` — renders with `mdlite.Render(parts, min(80, editorW-2), fileExt)`, box width = longest line + 2 borders, content rows `min(12, room-2, len)`, footer `<first>-<last> of <total>` (+ ` · Ctrl+K Tab to scroll` when not focused) only when it does not all fit; style `pickBoxStyle`.
  - `func (m Model) overlayHover(lines []string, w int) []string` — room = the larger of the space below and above the cursor row; uses `overlayBox`.
  - `func (h *hoverBox) key(stroke string, rows int) (closed bool)` — focused: up/down ±1, pgup/pgdown ±rows, home/end, esc → closed, other → closed (swallowed).
  - Closing rules in `handleKey`/update per the spec: unfocused + `esc` → close only; unfocused + `ctrl+k` → arm, keep; unfocused + other → close, then handle normally; global keys close then run; chord `ctrl+i`/`tab` with a box open → `focused = true`, no request; close when tab, buffer version or focus changes; resize keeps it.
- [ ] **Step 1: Failing tests:** `TestHoverBoxDrawn` (view contains `func F(a int) string` and `F does things`), `TestHoverBoxKeepsLineWidths` (widths 80, 30, 19 → every view line exactly the width), `TestHoverBoxPlacement` (cursor on last row → box above; at right edge → box shifted left inside; height 5 → fewer rows, footer shown), `TestHoverFooterOnlyWhenLong`, `TestAnyKeyClosesAndActs` (box open, type `x` → closed and `x` typed), `TestEscClosesOnly`, `TestChordAgainFocusesAndScrolls` (long fixture: ctrl+k tab → focused, no new request sent — count requests in the fake via a new `HoverCountFile`; down → `top` 1; footer drops the hint), `TestFocusedOtherKeySwallowed`, `TestGlobalKeysWinOverHover` (table: ctrl+s saves, ctrl+pgdown switches, f12 runs definition, alt+left moves; box closed in each), `TestChordEndedLeavesBoxOpen` (box open, ctrl+k, `x` → box still open), `TestBoxClosesOnTabSwitchAndTreeFocus`, `TestResizeKeepsBox`, `TestNewHoverReplacesBox`.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'HoverBox|AnyKeyCloses|EscClosesOnly|ChordAgain|FocusedOther|GlobalKeysWin|ChordEnded|BoxCloses|ResizeKeeps|NewHover|HoverFooter'` — FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` and the race run — PASS; mutants.
- [ ] **Step 5: Commit** `feat(ui): hover box with scrolling focus`.

### Task 6: Docs, real gopls, platforms

**Files:**
- Modify: `docs/superpowers/specs/2026-12-02-vsgo-design.md` (Keys table: Ctrl+K Ctrl+I / Ctrl+K Tab; "Out of scope" no longer lists hover)
- Modify: `internal/lsp/client_test.go` (add `TestGoplsHover` next to `TestGoplsDefinition`)

- [ ] **Step 1: Add `TestGoplsHover`** (skips without gopls): a module with a documented func; hover on its call → one markdown part whose value contains the signature and the doc sentence. Run it locally; save its raw reply as `internal/mdlite/testdata/gopls_real.md` and add it to `TestRenderGoplsLikeDoc`.
- [ ] **Step 2: Edit** the first-slice spec.
- [ ] **Step 3: Cross-compile** all six; `go vet ./...` — no output.
- [ ] **Step 4: Linux suite** in Docker — all ok.
- [ ] **Step 5: Build** `go build -o vsgo.exe ./cmd/vsgo`; **commit** `docs: hover in the first-slice spec; real gopls hover test`.
