# Tabs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Several files open at once in VS Code-style tabs, each keeping its own editor and language-server state.

**Architecture:** The per-file fields of `ui.Model` move into a `tab` struct. `Model` keeps `tabs []*tab`, `active int` and an embedded `*tab` that always points at the active tab (or at an empty `tab{}` when none is open), so the existing `m.buf`, `m.cur`, ... code keeps compiling and stays correct. New code: tab switching/closing in `tabs.go`, the tab bar in `tabbar.go`, `Tree.Reveal` in `filetree`, `Client.DidClose` in `lsp`.

**Tech Stack:** Go 1.27, Bubble Tea v2 (`charm.land/bubbletea/v2`), Lip Gloss v2.

**Spec:** `docs/superpowers/specs/2026-12-02-mango-tabs-design.md`

## Global Constraints
- Windows, Linux, macOS (amd64 + arm64); no cgo. Before done: cross-compile for all six, suite green on Windows and in Docker `golang:1.27` (commands in repo `CLAUDE.md`).
- Go is at `C:\Program Files\Go\bin`: in Git Bash, `export PATH="/c/Program Files/Go/bin:$PATH"` first.
- Go source with special characters (`●`, `‹`, `›`, `│`): write them with the Write/Edit tools only, never via heredoc/sed/perl (they mangled source before).
- New tests must be shown to fail first; for each new test, break the code it covers once and confirm the test (not just the build) fails.
- Exact copy from the spec:
  - close prompt: `unsaved changes: Ctrl+S save and close · Ctrl+W discard · Esc cancel`
  - quit warning: `N unsaved files: Ctrl+Q again to quit, Ctrl+S to save` (N = count of dirty tabs; same format also for N == 1)
  - dirty marker `●`, overflow markers `‹` / `›`.

## Review Focus
1. **Stale highlight for another tab:** a `highlightMsg` scheduled for tab A arrives while tab B is active with the same `Version` number. Expected: B is not rehighlighted with A's request, and A is rehighlighted (or left for later) correctly. Test: Task 1 `TestHighlightMsgTargetsItsOwnTab`.
2. **Same file opened twice by different spelling** (`a.go` vs `./A.go` on Windows). Expected: one tab. Test: Task 1 `TestReopenSwitchesToExistingTab` uses a differently cased path on Windows (skip the case part elsewhere).
3. **Closing the active tab while the close prompt is armed for it, then any other key.** Expected: prompt cancelled, key handled normally, tab still open with its text. Test: Task 2 `TestOtherKeyCancelsClosePrompt`.
4. **Editor height with the tab bar:** PgUp/PgDn and scroll-to-cursor must use the editor's real height (one line less with tabs) so the cursor never lands under the status bar. Test: Task 3 `TestCursorStaysVisibleBelowTabBar`.
5. **A tab whose server starts late:** two files of the same language opened before the server is ready; both must receive `didOpen`. Test: Task 5 `TestLateServerSyncsAllTabs`.

---

### Task 1: Per-tab state

**Files:**
- Create: `internal/ui/tabs.go`
- Modify: `internal/ui/app.go` (Model, `OpenFile`, `highlightMsg`, `scheduleHighlight`, `update`), every caller of `scheduleHighlight`
- Test: `internal/ui/tabs_test.go`; delete `TestOpenRefusedWhenDirty` in `app_test.go`; adjust `TestHighlightIsDebounced` to the new message shape

**Interfaces:**
- Produces:
  - `type tab struct { buf *buffer.Buffer; cur buffer.Pos; top, lft int; spans [][]highlight.Span; spansVersion int; anchor buffer.Pos; selecting bool; bufKey string; lspSynced bool; lspVersion int }` (exactly the per-file fields now in `Model`).
  - `Model` fields: `tabs []*tab`, `active int`, embedded `*tab` (never nil: `&tab{}` when `len(tabs) == 0`).
  - `func (m *Model) activate(i int)` — sets `active` and the embedded pointer; with `i < 0` or no tabs points at an empty `tab{}`.
  - `func (m Model) findTab(path string) int` — index of the tab whose file is `path` per `lsp.SamePath`, or -1.
  - `type highlightMsg struct{ buf *buffer.Buffer; version int }`; `func scheduleHighlight(b *buffer.Buffer, version int) tea.Cmd`.
  - `OpenFile(path string) error`: existing tab -> `activate` it; otherwise load, insert a new tab at `active+1`, `activate` it. No "save first" refusal; errors still go to the status bar and add no tab.

- [ ] **Step 1: Write the failing tests** in `tabs_test.go`:
  - `TestOpenSecondFileKeepsFirst`: open a.go, type `z`, open b.go -> `len(m.tabs) == 2`, active buffer is b.go; `activate(0)` -> buffer text `zx`, `Dirty` true.
  - `TestReopenSwitchesToExistingTab`: open a.go, b.go, then a.go again -> `len(m.tabs) == 2`, `m.active == 0`. On Windows also open `strings.ToUpper("A.go")` path -> still 2 tabs.
  - `TestNewTabOpensAfterActive`: open a, b, c; `activate(0)`; open d -> order of base names `a, d, b, c`.
  - `TestTabKeepsCursorScrollSelectionUndo`: in a.go move cursor to (1,2), select with shift+right, type; switch to b.go and back -> `cur`, `top`, `anchor`, `selecting` as left; ctrl+z undoes a.go's edit.
  - `TestFailedOpenAddsNoTab`: binary file -> `len(m.tabs)` unchanged, status set.
  - `TestHighlightMsgTargetsItsOwnTab`: open a and b with equal `Version`; send `highlightMsg{buf: a's buffer, version: v}` while b is active -> b's `spansVersion` unchanged.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'Tab|SecondFile|Highlight'` — expected: build failure or FAIL.
- [ ] **Step 3: Implement** the `tab` struct and `activate`/`findTab` in `tabs.go`; move the fields out of `Model`; rewrite `OpenFile`; `highlightMsg` handling rehighlights the tab owning `msg.buf` only if `msg.version == buf.Version` (rehighlighting a background tab is fine; `rehighlight` must take the tab, not use the embedded one). `NewModel` calls `activate(-1)`.
- [ ] **Step 4: Run** `go test ./...` — expected: all PASS (old tests keep using `m.buf`, `m.cur` via the embedded pointer).
- [ ] **Step 5: Commit** `feat(ui): per-tab editor state`.

### Task 2: Switch, close and quit keys

**Files:**
- Modify: `internal/ui/tabs.go`, `internal/ui/keys.go` (`handleKey`), `internal/ui/app.go` (Model: `closeArmed bool`)
- Test: `internal/ui/tabs_test.go`, update `TestQuitNeedsSecondPressWhenDirty` for the new wording

**Interfaces:**
- Consumes: Task 1 `activate`, `tabs`, `active`.
- Produces:
  - `func (m *Model) nextTab(delta int)` — wraps around; no-op with < 2 tabs.
  - `func (m *Model) closeTab(i int) tea.Cmd` — removes tab i, activates `i-1` (or 0), returns the didClose cmd from Task 5 (return nil until then); `closeArmed = false`.
  - `func (m Model) dirtyCount() int`.
- Keys (any focus): `ctrl+pgdown`, `ctrl+tab` -> `nextTab(1)`; `ctrl+pgup`, `ctrl+shift+tab` -> `nextTab(-1)`; `ctrl+w` -> close or arm. While `closeArmed`: `ctrl+s` saves then closes only if the save succeeded (status shows the error otherwise and the tab stays); `ctrl+w` closes without saving; `esc` cancels; any other key cancels and is handled normally. `closeArmed` is checked before the install-prompt `esc` handling.

- [ ] **Step 1: Write the failing tests:** `TestCtrlPgDnPgUpWrap` (3 tabs, pgdown from last -> first, pgup from first -> last), `TestCtrlTabSwitches`, `TestCtrlWClosesCleanTabActivatesLeft` (close middle of 3 -> left one active; close first -> new first), `TestCloseLastTabShowsEmptyEditor` (view contains the existing "Open a file from the tree" hint), `TestCtrlWDirtyArmsPrompt` (status == the exact prompt copy, tab still open), `TestCtrlWTwiceDiscards` (file on disk unchanged, tab gone), `TestCtrlSInPromptSavesAndCloses` (disk has new text, tab gone), `TestCtrlSInPromptKeepsTabWhenSaveFails` (make the file read-only or its dir removed; tab stays, status starts `save failed`), `TestEscCancelsClosePrompt`, `TestOtherKeyCancelsClosePrompt` (arm, type `q` -> `q` inserted, tab open, `closeArmed` false), `TestQuitCountsDirtyTabs` (2 dirty tabs -> status `2 unsaved files: Ctrl+Q again to quit, Ctrl+S to save`; second press quits), `TestTabKeysWorkFromTree`.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'Ctrl|Close|Quit|TabKeys'` — expected FAIL.
- [ ] **Step 3: Implement** `nextTab`, `closeTab`, `dirtyCount`, the key cases and the prompt state.
- [ ] **Step 4: Run** `go test ./...` — expected PASS.
- [ ] **Step 5: Commit** `feat(ui): switch and close tabs`.

### Task 3: Tab bar

**Files:**
- Create: `internal/ui/tabbar.go`, `internal/ui/tabbar_test.go`
- Modify: `internal/ui/app.go` (layout: `editorHeight()`), `internal/ui/editorview.go` (`scrollToCursor`, `renderEditor` caller), `internal/ui/keys.go:243-245` (editor PgUp/PgDn use `editorHeight()`; tree keeps `bodyHeight()`)

**Interfaces:**
- Produces:
  - `func tabLabels(paths []string) []string` — base name; for names shared by several paths, the shortest trailing path (`/`-separated, OS-independent) that is unique among them.
  - `func (m Model) editorHeight() int` — `bodyHeight()-1` when `len(m.tabs) > 0`, else `bodyHeight()`; min 1.
  - `func (m Model) renderTabBar(w int) string` — exactly `w` cells.
- Rendering rules: each tab ` label ` plus ` ●` when dirty; tabs separated by `│`; active tab highlighted (background like `statusStyle`); label foreground red (`lipgloss.Color("1")`-family, match the gutter error color in `editorview.go`) when the file has a severity-1 diagnostic, yellow (match the warning color) when only severity-2; when the tabs exceed `w`, choose the visible window so the active tab is fully shown, prefix `‹` / suffix `›` when tabs are hidden on that side.

- [ ] **Step 1: Write the failing tests:** `TestTabLabelsDisambiguate` (`ui/app.go`, `cmd/app.go`, `x/main.go` -> `ui/app.go`, `cmd/app.go`, `main.go`; also `a/x/app.go` vs `b/x/app.go` -> `a/x/app.go`, `b/x/app.go`), `TestTabBarShowsDirtyMarker`, `TestTabBarHiddenWithoutTabs` (first editor line is the hint), `TestTabBarKeepsActiveVisible` (20 tabs, width 40, last active -> bar contains its label and starts with `‹`), `TestTabBarExactWidth` (`ansi.StringWidth == w` for widths 10, 40, 80 with and without overflow), `TestTabBarDiagnosticColor` (set `m.lsp.diags[key]` to one error -> the label is rendered with the error style; compare with `lipgloss` style render), `TestCursorStaysVisibleBelowTabBar` (100-line file, height 10, pgdown x3 -> cursor line is within the rendered editor lines), `TestViewFitsWindow` still passes with tabs open.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'TabBar|TabLabels|BelowTabBar|ViewFits'` — expected FAIL.
- [ ] **Step 3: Implement** `tabLabels`, `editorHeight`, `renderTabBar`; `render()` puts the bar as the editor column's first line when tabs exist.
- [ ] **Step 4: Run** `go test ./...` — expected PASS.
- [ ] **Step 5: Commit** `feat(ui): tab bar`.

### Task 4: Tree follows the active tab

**Files:**
- Modify: `internal/filetree/tree.go`, `internal/ui/tabs.go` (`activate`)
- Test: `internal/filetree/tree_test.go`, `internal/ui/tabs_test.go`

**Interfaces:**
- Produces: `func (t *Tree) Reveal(path string) (int, bool)` — expands (loading as needed) every directory between the root and `path`, returns the index of `path` in `Visible()`; `false` (and no change) for a path outside the root or not found. Path comparison case-insensitive on Windows and macOS (match `lsp.SamePath` semantics; do not import `lsp` into `filetree`, copy the rule with a comment).
- `activate` sets `m.treeSel` from `Reveal` when found and calls `scrollTree`; leaves it unchanged otherwise.

- [ ] **Step 1: Write the failing tests:** `TestRevealExpandsParents` (`a/b/c.go`, collapsed -> index of c.go, `a` and `b` expanded), `TestRevealOutsideRoot` (returns false, nothing expanded), `TestSwitchingTabSelectsTreeNode` (open `x/a.go` and `y/b.go`, switch -> `m.tree.Visible()[m.treeSel].Path` is the active file).
- [ ] **Step 2: Run** `go test ./internal/filetree ./internal/ui -run 'Reveal|SelectsTreeNode'` — expected FAIL.
- [ ] **Step 3: Implement** `Reveal` and the `activate` hook.
- [ ] **Step 4: Run** `go test ./...` — expected PASS.
- [ ] **Step 5: Commit** `feat(ui): tree follows the active tab`.

### Task 5: Language servers see every tab

**Files:**
- Modify: `internal/lsp/client.go` (add `DidClose`), `internal/lsp/lsptest/fakeserver.go` (on `textDocument/didClose` publish empty diagnostics for that URI), `internal/ui/lspmanager.go` (`syncLSP` loops over all tabs; `closeTab` sends didClose), `internal/ui/tabs.go`
- Test: `internal/lsp/client_test.go`, `internal/ui/lsp_test.go`

**Interfaces:**
- Produces: `func (c *Client) DidClose(path string) error` — notification `textDocument/didClose` with `{"textDocument":{"uri": PathToURI(Canonical(path))}}`.
- `syncLSP` keeps its signature; it starts/syncs servers for every tab (didOpen once per tab, didChange when that tab's version moved). `closeTab` sends `DidClose` only when the tab's `lspSynced` is true and the client is alive, and deletes `m.lsp.diags[tab.bufKey]`.

- [ ] **Step 1: Write the failing tests:** `TestDidCloseSent` in `client_test.go` (fake server answers didClose with empty diagnostics; the client's diagnostics channel delivers an empty list for that URI), `TestCloseTabSendsDidClose` (ui: open a.go with fake server, wait for its diagnostic, ctrl+w -> `m.lsp.diags` has no entry for a.go), `TestLateServerSyncsAllTabs` (fake server mode `slowinit`; open a.go and b.go before it is ready; pump until both have diagnostics), `TestBackgroundTabStaysSynced` (edit a.go, switch to b.go, run an update -> a's `lspVersion == a.buf.Version`).
- [ ] **Step 2: Run** `go test ./internal/lsp ./internal/ui -run 'DidClose|CloseTab|LateServer|BackgroundTab'` — expected FAIL.
- [ ] **Step 3: Implement** `DidClose`, the fake-server case, the `syncLSP` loop and the `closeTab` hook.
- [ ] **Step 4: Run** `go test ./...` and `CGO_ENABLED=1 PATH="/c/msys64/mingw64/bin:$PATH" go test -race ./...` — expected PASS.
- [ ] **Step 5: Commit** `feat(lsp): sync every open tab, didClose on close`.

### Task 6: Docs and platform check

**Files:**
- Modify: `docs/superpowers/specs/2026-12-02-mango-design.md` (Keys table: add the tab keys; Rules: replace the "Opening another file ... is refused" line with a pointer to the tabs spec)

- [ ] **Step 1: Edit** the first-slice spec as above.
- [ ] **Step 2: Cross-compile:** `for os in windows linux darwin; do for a in amd64 arm64; do GOOS=$os GOARCH=$a go build ./... || echo FAIL $os/$a; done; done` — expected: no FAIL lines; `go vet ./...` clean.
- [ ] **Step 3: Linux suite:** `docker run --rm -v C:/Work/Mango:/src:ro -w /tmp golang:1.27 sh -c "cp -r /src /tmp/w && cd /tmp/w && go test ./..."` — expected: all ok.
- [ ] **Step 4: Build** `go build -o mg.exe ./cmd/mg`.
- [ ] **Step 5: Commit** `docs: tabs in the first-slice spec`.
