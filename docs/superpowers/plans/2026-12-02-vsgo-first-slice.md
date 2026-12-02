# VsGo First Slice Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A terminal editor that opens a folder, shows a file tree, edits and saves one file with syntax highlighting, and shows diagnostics from an automatically started language server.

**Architecture:** Four UI-free packages (`buffer`, `filetree`, `highlight`, `lsp`), each unit-tested on its own, plus one Bubble Tea root model in `internal/ui` that wires them together. The LSP client is hand-written (Content-Length framing + the handful of messages used) instead of pulling in a full protocol library. Server output reaches the UI as `tea.Msg` values through a channel-reading `tea.Cmd`.

**Tech Stack:** Go (version installed by winget on 2026-12-02; `go.mod` uses it), `github.com/charmbracelet/bubbletea` v1, `github.com/charmbracelet/lipgloss` v1, `github.com/alecthomas/chroma/v2`. Standard library for everything else.

**Spec:** `docs/superpowers/specs/2026-12-02-vsgo-design.md`

## Global Constraints

- Module path `vsgo`; binary `cmd/vsgo`; all packages under `internal/`.
- No cgo (must build on Windows without a C compiler).
- Runs in Windows Terminal and PowerShell; paths go through `path/filepath`, never string concatenation with `/`.
- Cursor columns are rune indices everywhere inside the app; conversion to UTF-16 happens only at the LSP boundary.
- Language server stderr goes to `filepath.Join(os.TempDir(), "vsgo-lsp-<name>.log")`; nothing a server prints may reach the terminal.
- Tabs display as 4 columns. Binary = NUL byte in the first 8 KiB. Highlighting off above 1 MiB.
- Every package has `go vet ./...` clean and `go test ./...` green before commit.

## Review Focus

1. **Non-ASCII text** (Hungarian accents, emoji): LSP positions are UTF-16, so a diagnostic after `ő` or `😀` must land on the right rune. → Task 4 `TestUTF16RoundTrip`, Task 5 `TestDiagnosticsColumnsConverted`.
2. **CRLF files**: no `\r` visible in the editor, and saving keeps CRLF. → Task 1 `TestLoadSaveKeepsCRLF`.
3. **Server-to-client requests** (`workspace/configuration`, `client/registerCapability`, `window/workDoneProgress/create`): unanswered, gopls stalls. → Task 5 `TestAnswersServerRequests`.
4. **Missing or crashing server**: editing and saving must keep working; status shows the install hint or "exited". → Task 7 `TestMissingServerShowsHint`, Task 5 `TestServerExitClosesChannel`.
5. **Tabs and long lines**: cursor drawn at the visual column, and horizontal scroll follows the cursor. → Task 6 `TestCursorVisualColumnWithTabs`, `TestHorizontalScrollFollowsCursor`.

---

### Task 1: Scaffold + text buffer

**Files:**
- Create: `go.mod`, `.gitignore` (`/vsgo.exe`, `/dist/`), `internal/buffer/buffer.go`
- Test: `internal/buffer/buffer_test.go`

**Interfaces:**
- Produces:
  ```go
  type Pos struct{ Line, Col int } // 0-based, Col in runes
  type Buffer struct { Path string; Dirty bool; Version int /* +1 per edit */ }
  func New(path string) *Buffer                 // one empty line
  func Load(path string) (*Buffer, error)       // ErrBinary if NUL in first 8 KiB
  var ErrBinary = errors.New("binary file")
  func (b *Buffer) Save() error                 // clears Dirty
  func (b *Buffer) Text() string                // "\n" joined, no CR
  func (b *Buffer) LineCount() int
  func (b *Buffer) Line(i int) []rune
  func (b *Buffer) Clamp(p Pos) Pos
  func (b *Buffer) Insert(p Pos, r rune) Pos
  func (b *Buffer) InsertNewline(p Pos) Pos
  func (b *Buffer) Backspace(p Pos) Pos         // joins lines at Col 0
  func (b *Buffer) DeleteForward(p Pos)         // joins next line at EOL
  ```

- [ ] **Step 1:** `git init` (already done if the folder exists), `go mod init vsgo`, add `.gitignore`.
- [ ] **Step 2: Write failing tests** in `buffer_test.go`:
  - `TestInsertAndText`: New, insert `h`,`i` at (0,0),(0,1) → `Text()=="hi"`, `Dirty`, `Version==2`.
  - `TestNewlineSplitsLine`: "abc", newline at (0,1) → lines `a`,`bc`, returned Pos `(1,0)`.
  - `TestBackspaceJoinsLines`: lines `a`,`bc`, backspace at (1,0) → `abc`, returns `(0,1)`; backspace at (0,0) is a no-op returning `(0,0)`.
  - `TestDeleteForwardJoinsAtEOL`: `a`,`b`, delete at (0,1) → `ab`.
  - `TestClamp`: (99,99) on 2-line buffer → last line, its length.
  - `TestLoadSaveKeepsCRLF`: write `"a\r\nb\r\n"`, Load → `Line(0)=="a"`, `LineCount()==3`; Save → bytes equal original.
  - `TestLoadSaveLF`: same with `"a\nb"` (no trailing newline) round-trips byte-for-byte.
  - `TestLoadBinary`: file with `"\x00abc"` → `errors.Is(err, ErrBinary)`.
  - `TestMultibyteRunes`: insert `ő` then `😀` → `Line(0)` has 2 runes.
- [ ] **Step 3:** Run `go test ./internal/buffer/` → FAIL (undefined).
- [ ] **Step 4: Implement.** Store `[][]rune`; detect CRLF if the file contains `"\r\n"`; split on `\n`, strip trailing `\r`; Save writes with the detected separator (0644).
- [ ] **Step 5:** `go test ./internal/buffer/ && go vet ./...` → PASS.
- [ ] **Step 6:** Commit `feat(buffer): rune-line text buffer with CRLF-preserving load/save`.

---

### Task 2: File tree model

**Files:**
- Create: `internal/filetree/tree.go`
- Test: `internal/filetree/tree_test.go`

**Interfaces:**
- Produces:
  ```go
  type Node struct { Name, Path string; IsDir, Expanded bool; Depth int; Children []*Node }
  type Tree struct { Root *Node }
  func New(root string) (*Tree, error)   // root expanded, children loaded
  func (t *Tree) Visible() []*Node       // depth-first, expanded dirs only; root itself excluded
  func (t *Tree) Toggle(n *Node) error   // dir: expand (lazy load) / collapse; file: no-op
  ```

- [ ] **Step 1: Write failing tests** (build dirs with `t.TempDir()`):
  - `TestSortsDirsFirstCaseInsensitive`: entries `b.go`, `A.go`, `zdir/`, `Cdir/` → `Cdir, zdir, A.go, b.go`.
  - `TestHidesDotGit`: `.git/` absent from `Visible()`; `.github/` present.
  - `TestToggleExpandsLazily`: `sub/x.go`; before toggle `sub` has no children loaded and Visible has 1 node; after `Toggle` Visible = `sub, x.go` with `x.go.Depth==1`; second Toggle collapses.
  - `TestToggleUnreadableDirReturnsError`: dir removed after `New` → `Toggle` returns error, tree unchanged.
- [ ] **Step 2:** `go test ./internal/filetree/` → FAIL.
- [ ] **Step 3: Implement** with `os.ReadDir`; sort by `(!IsDir, strings.ToLower(Name))`.
- [ ] **Step 4:** `go test ./internal/filetree/` → PASS.
- [ ] **Step 5:** Commit `feat(filetree): lazy, sorted file tree model`.

---

### Task 3: Syntax highlighting

**Files:**
- Create: `internal/highlight/highlight.go`
- Test: `internal/highlight/highlight_test.go`

**Interfaces:**
- Produces:
  ```go
  type Span struct { Start, End int; Style lipgloss.Style } // rune cols within one line, End exclusive
  const MaxBytes = 1 << 20
  func Highlight(filename, text string) [][]Span // one slice per line; nil if len(text)>MaxBytes
  ```

- [ ] **Step 1: Write failing tests:**
  - `TestGoKeywordStyled`: `Highlight("a.go","package main")` → line 0 has a span covering cols 0–7 whose foreground is not empty.
  - `TestMultilineCommentSpansLines`: `"/* a\nb */"` in `.go` → line 1 col 0 is inside a span with the same style as line 0 col 0 (proves whole-document tokenizing).
  - `TestUnknownExtensionPlain`: `"x.unknownext"` → no error, line count matches, no panic.
  - `TestLargeFileSkipped`: text of `MaxBytes+1` bytes → `nil`.
  - `TestSpanColsAreRunes`: `s := "ő := 1"` in `.go` → no span `End` exceeds 6.
- [ ] **Step 2:** `go test ./internal/highlight/` → FAIL.
- [ ] **Step 3: Implement.** `lexers.Match(filename)` falling back to `lexers.Fallback`, wrapped with `chroma.Coalesce`; style `styles.Get("monokai")`; tokenize the whole text, split token values on `\n` and advance a (line, runeCol) cursor; map `style.Get(tokenType).Colour` to `lipgloss.Color(c.String())` (skip when `!c.IsSet()`), plus `Bold`/`Italic`.
- [ ] **Step 4:** `go test ./internal/highlight/` → PASS.
- [ ] **Step 5:** Commit `feat(highlight): chroma-based per-line spans`.

---

### Task 4: LSP transport, types, positions, URIs

**Files:**
- Create: `internal/lsp/conn.go`, `internal/lsp/protocol.go`, `internal/lsp/position.go`, `internal/lsp/uri.go`
- Test: `internal/lsp/conn_test.go`, `internal/lsp/position_test.go`, `internal/lsp/uri_test.go`

**Interfaces:**
- Produces:
  ```go
  func WriteMessage(w io.Writer, v any) error           // "Content-Length: N\r\n\r\n" + JSON
  func ReadMessage(r *bufio.Reader) ([]byte, error)     // ignores other headers (Content-Type)
  type Position struct { Line int `json:"line"`; Character int `json:"character"` }
  type Range struct { Start Position `json:"start"`; End Position `json:"end"` }
  type Diagnostic struct { Range Range `json:"range"`; Severity int `json:"severity"`; Message string `json:"message"`; Source string `json:"source"` }
  type PublishDiagnosticsParams struct { URI string `json:"uri"`; Diagnostics []Diagnostic `json:"diagnostics"` }
  func RuneColToUTF16(line []rune, col int) int
  func UTF16ToRuneCol(line []rune, u int) int           // clamps to len(line)
  func PathToURI(path string) string                    // C:\a b\x.go -> file:///C:/a%20b/x.go
  func URIToPath(uri string) string                     // handles file:///c%3A/... too
  func SamePath(a, b string) bool                       // Clean + EqualFold on Windows
  ```

- [ ] **Step 1: Write failing tests:**
  - `TestWriteReadRoundTrip`: write `{"jsonrpc":"2.0","id":1}` then a second message into one buffer → `ReadMessage` returns both in order.
  - `TestReadIgnoresContentType`: header block with `Content-Type: application/vscode-jsonrpc; charset=utf-8` → body read correctly.
  - `TestUTF16RoundTrip`: line `"aő😀b"` → `RuneColToUTF16(line,3)==4`, `UTF16ToRuneCol(line,4)==3`, `UTF16ToRuneCol(line,99)==4`.
  - `TestPathToURIWindows` (skip unless `runtime.GOOS=="windows"`): `C:\Work\a b\x.go` → `file:///C:/Work/a%20b/x.go`; `URIToPath("file:///c%3A/Work/x.go")` and the uppercase form are `SamePath`.
- [ ] **Step 2:** `go test ./internal/lsp/` → FAIL.
- [ ] **Step 3: Implement** using `net/url` (`url.URL{Scheme:"file", Path:"/"+filepath.ToSlash(p)}`).
- [ ] **Step 4:** `go test ./internal/lsp/` → PASS.
- [ ] **Step 5:** Commit `feat(lsp): framing, protocol types, utf16 and uri helpers`.

---

### Task 5: LSP client + server registry

**Files:**
- Create: `internal/lsp/client.go`, `internal/lsp/registry.go`
- Test: `internal/lsp/client_test.go`, `internal/lsp/registry_test.go`, `internal/lsp/fakeserver_test.go`

**Interfaces:**
- Consumes: Task 4.
- Produces:
  ```go
  type ServerSpec struct { Name, Command string; Args []string; LanguageID, InstallHint string }
  func ForFile(path string) (ServerSpec, bool)          // table from the spec; languageId per extension
  func Resolve(spec ServerSpec) (string, error)         // exec.LookPath, then ~/go/bin (gopls) ; error wraps ErrNotInstalled
  var ErrNotInstalled = errors.New("language server not installed")
  type Client struct { Name string }
  func Start(ctx context.Context, exe string, spec ServerSpec, rootDir string) (*Client, error) // spawns, initialize + initialized
  func (c *Client) DidOpen(path, languageID string, version int, text string) error
  func (c *Client) DidChange(path string, version int, text string) error // full-document sync
  func (c *Client) DidSave(path string) error
  func (c *Client) Diagnostics() <-chan PublishDiagnosticsParams           // closed when the server exits
  func (c *Client) Shutdown(ctx context.Context) error                     // shutdown, exit, kill after 2s
  ```

- [ ] **Step 1: Fake server.** In `fakeserver_test.go`, `TestMain` checks `os.Getenv("VSGO_FAKE_LSP")`; when set, run a loop over stdin with `ReadMessage` that: answers `initialize` with `{"capabilities":{"textDocumentSync":1}}`; on `initialized` sends a `workspace/configuration` request (id `"cfg1"`, 2 items) and records the reply; on `didOpen` publishes one diagnostic at UTF-16 char 4 for the opened URI; answers `shutdown` with null; exits on `exit`; mode `crash` exits right after `initialize`. Tests start it via `Start(ctx, os.Args[0], spec, dir)` with the env var set.
- [ ] **Step 2: Write failing tests:**
  - `TestInitializeAndDiagnostics`: Start, DidOpen → one `PublishDiagnosticsParams` arrives within 5s with `SamePath(URIToPath(p.URI), path)`.
  - `TestAnswersServerRequests`: the fake server's recorded `workspace/configuration` reply is an array of length 2 (`[null,null]`).
  - `TestServerExitClosesChannel`: crash mode → `Diagnostics()` closes within 5s, no panic.
  - `TestShutdownStopsProcess`: Shutdown returns nil within 3s and the process has exited.
  - `TestForFileTable`: `.go`→gopls/go, `.tsx`→typescript-language-server/typescriptreact with `--stdio`, `.txt`→false.
  - `TestResolveMissing`: spec with Command `vsgo-no-such-server` → `errors.Is(err, ErrNotInstalled)`.
  - `TestGoplsIntegration` (skip if `Resolve` of gopls fails): temp module with `package main\nfunc main(){ x := 1 }` → a diagnostic mentioning `x` arrives within 20s.
- [ ] **Step 3:** `go test ./internal/lsp/` → FAIL.
- [ ] **Step 4: Implement.** One reader goroutine dispatching: responses by id to a `map[int]chan json.RawMessage`; `textDocument/publishDiagnostics` → buffered channel (size 64, drop oldest when full); server requests answered: `workspace/configuration` → array of `null` sized to `params.items`, everything else → `null` result. Writes guarded by a mutex. stderr → the log file from Global Constraints. `initialize` sends `rootUri`, `workspaceFolders`, `capabilities.textDocument.publishDiagnostics: {}`, `capabilities.workspace.configuration: true`, `processId: os.Getpid()`.
- [ ] **Step 5:** `go test ./internal/lsp/ -race` → PASS (the `-race` flag needs cgo; if unavailable on Windows run without it and note it).
- [ ] **Step 6:** Commit `feat(lsp): stdio client with auto-answered server requests and server table`.

---

### Task 6: UI: layout, tree, editor, save, quit

**Files:**
- Create: `cmd/vsgo/main.go`, `internal/ui/app.go`, `internal/ui/treeview.go`, `internal/ui/editorview.go`, `internal/ui/statusbar.go`, `internal/ui/keys.go`
- Test: `internal/ui/app_test.go`, `internal/ui/editorview_test.go`

**Interfaces:**
- Consumes: Tasks 1–3.
- Produces:
  ```go
  type Model struct{ /* tree, buf, cursor buffer.Pos, focus, scroll, status string, width, height */ }
  func NewModel(root string) (Model, error)
  func (m Model) Init() tea.Cmd
  func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd)
  func (m Model) View() string
  func (m *Model) OpenFile(path string) error   // refuses when m.buf.Dirty ("save first (Ctrl+S)"), ErrBinary -> status "binary file"
  func visualCol(line []rune, col int) int      // tabs = 4
  ```
- Layout: tree pane 30 columns (or `width/4` if narrower terminal, min 15), editor fills the rest, status bar 1 row. Gutter = line numbers right-aligned + 1 column for the diagnostic marker. Keys exactly as the spec table.

- [ ] **Step 1: Write failing tests** (drive `Update` with `tea.KeyMsg` and `tea.WindowSizeMsg{80,24}` directly; no real terminal):
  - `TestOpenFileFromTree`: temp dir with `a.go`; Down to it, Enter → `m.buf.Path` ends with `a.go`, focus is editor.
  - `TestTypeAndSave`: open `a.go` (content `x`), type `y`, Ctrl+S → file on disk is `yx`, status contains `saved`.
  - `TestQuitNeedsSecondPressWhenDirty`: dirty buffer, Ctrl+Q → returned cmd is nil and status warns; Ctrl+Q again → cmd yields `tea.QuitMsg`.
  - `TestOpenRefusedWhenDirty`: dirty `a.go`, try to open `b.go` → still `a.go`, status contains `save first`.
  - `TestBinaryFileNotOpened`: `bin.dat` with NUL → status contains `binary file`.
  - `TestCursorVisualColumnWithTabs`: `visualCol([]rune("\tab"), 2) == 5`.
  - `TestHorizontalScrollFollowsCursor`: 200-char line, End → `View()` contains the last 10 chars of the line.
  - `TestCtrlBTogglesFocus`.
- [ ] **Step 2:** `go test ./internal/ui/` → FAIL.
- [ ] **Step 3: Implement.** Render highlighted spans per visible line with lipgloss; re-run `highlight.Highlight` on every edit for now (TODO comment: debounce if slow). Cursor drawn as reverse-video cell. `main.go`: `vsgo [dir]` → `tea.NewProgram(m, tea.WithAltScreen()).Run()`.
- [ ] **Step 4:** `go test ./internal/ui/ && go vet ./...` → PASS.
- [ ] **Step 5:** `go build -o vsgo.exe ./cmd/vsgo` succeeds.
- [ ] **Step 6:** Commit `feat(ui): file tree, highlighted editor, save and quit`.

---

### Task 7: Wire language servers into the UI

**Files:**
- Create: `internal/ui/lspmanager.go`
- Modify: `internal/ui/app.go`, `internal/ui/editorview.go`, `internal/ui/statusbar.go`
- Test: `internal/ui/lsp_test.go`

**Interfaces:**
- Consumes: Task 5 (`ForFile`, `Resolve`, `Start`, `Client`), Task 6 (`Model`, `OpenFile`).
- Produces:
  ```go
  type lspManager struct{ /* clients map[string]*lsp.Client keyed by spec.Name; resolve func(lsp.ServerSpec)(string,error) for tests */ }
  type diagnosticsMsg lsp.PublishDiagnosticsParams
  type serverStateMsg struct{ Name, State string } // "starting", "ready", "not installed: <hint>", "exited"
  func waitDiagnostics(c *lsp.Client) tea.Cmd      // reads one value, re-armed after each diagnosticsMsg
  ```
- Behaviour: `OpenFile` → `ForFile`; unknown → no server. Known → start once per server name (async `tea.Cmd`, root = the opened folder) then `DidOpen`. Edits → `DidChange` with `buf.Version`. Save → `DidSave`. Quit → `Shutdown` on all clients (2s total budget). Diagnostics stored per path (`SamePath`), columns converted with `UTF16ToRuneCol`. Gutter marker `●` red for severity 1, yellow for 2, none otherwise. Status bar shows the first message on the cursor line, then the server state.

- [ ] **Step 1: Write failing tests** (inject `resolve` and use the Task 5 fake server via `os.Args[0]` + env var; copy its `TestMain` hook into the `ui` package test file):
  - `TestMissingServerShowsHint`: resolve returns `ErrNotInstalled`; open `a.go` → status contains `go install golang.org/x/tools/gopls@latest`; typing and Ctrl+S still work.
  - `TestDiagnosticsShowInGutter`: fake server; open `a.go`; feed the resulting cmds back into `Update` until a `diagnosticsMsg` is processed (max 5s) → `View()` contains `●` and the status (cursor on that line) contains the fake message.
  - `TestDiagnosticsColumnsConverted`: fake diagnostic at UTF-16 char 4 on line `"aő😀b"` → stored rune col 3.
  - `TestServerExitShowsState`: crash mode → status contains `exited`; editing still works.
- [ ] **Step 2:** `go test ./internal/ui/` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `go test ./... && go vet ./...` → PASS.
- [ ] **Step 5: Smoke test (manual, needs a person at the terminal).** `go install golang.org/x/tools/gopls@latest`; `go build -o vsgo.exe ./cmd/vsgo`; `.\vsgo.exe .`; open `internal/buffer/buffer.go`; type `zz` inside a function → red `●` appears within a few seconds; Backspace twice → it disappears; Ctrl+S; Ctrl+Q. Also open a `.py` file with pyright absent → hint in the status bar.
- [ ] **Step 6:** Commit `feat(ui): auto-started language servers with gutter diagnostics`.
