# Mango Language Server Install Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans. Steps use checkbox (`- [ ]`) syntax.

**Goal:** When a file's language server is missing, Mango offers to install it (Alt+I / Alt+N), installs it from the mason-registry recipe into its own folder, and starts it.

**Architecture:** New package `internal/install`: registry loading (embedded snapshot, refreshed online), a resolver that turns a registry package into a concrete install recipe for this platform, and installers (npm, golang, pypi via external tools; github via HTTP download + extract). Installs go to `<UserCacheDir>/mango/servers/<package>/` with a `receipt.json`; `lsp.Resolve` also looks there. The UI asks once per server, runs the install in a `tea.Cmd`, then starts the server.

**Tech Stack:** Go standard library (`archive/zip`, `archive/tar`, `compress/gzip`, `net/http`), existing Bubble Tea v2 UI.

**Spec:** the user's decisions in the session of 2026-12-02 (ask once per server; mason-registry as the source); this plan states them.

## Global Constraints

- Install root: `filepath.Join(os.UserCacheDir(), "mango", "servers")` (Windows: `%LOCALAPPDATA%\mango\servers`). Nothing is installed globally; no admin rights.
- Registry: `https://github.com/mason-org/mason-registry/releases/latest/download/registry.json.zip`, cached as `<UserCacheDir>/mango/registry.json.zip` for 24 h; an embedded snapshot is the offline fallback.
- Supported source kinds: `pkg:npm`, `pkg:golang`, `pkg:pypi`, `pkg:github`. Anything else → "can't install <kind> packages yet; install manually: <hint>".
- Supported bin forms: `npm:x`, `golang:x`, `pypi:x`, `exec:path`, plain relative path, `{{source.asset.bin}}`. Others (`dotnet:`, `java-jar:` ...) → unsupported.
- Templates: `{{version}}` and `{{ version | strip_prefix "v" }}`; any other template → unsupported (never download a guessed URL).
- Prerequisite missing (npm / go / python) → status names it ("pyright needs npm (Node.js)").
- Downloads: 5 min timeout; archive entries must stay inside the install dir (zip-slip check).
- A failed install leaves no receipt and removes its partial directory; the log goes to `<UserCacheDir>/mango/install-<package>.log`.
- Keys while the prompt is showing: Alt+I installs, Alt+N dismisses for this session. All other keys keep working.

## Review Focus

1. Archive entries with `..` or absolute paths (zip-slip) → rejected, nothing written outside the dir. → Task 3 `TestExtractRejectsPathTraversal`.
2. Network down → embedded registry used, install fails with a readable status, no partial receipt. → Task 2 `TestRegistryFallsBackToEmbedded`, Task 3 `TestFailedInstallLeavesNoReceipt`.
3. Windows bin names: npm shims are `.cmd`, go/pip binaries `.exe`. → Task 3 `TestBinPaths`.
4. Prompt must not steal typing; Alt+I without a prompt does nothing. → Task 5 `TestPromptDoesNotStealKeys`.
5. Template or asset shape not understood → refuse rather than download a wrong URL. → Task 2 `TestUnsupportedTemplateRefused`.

---

### Task 1: Server table knows mason packages and more languages
**Files:** Modify `internal/lsp/registry.go`, test `internal/lsp/client_test.go`.
**Produces:** `ServerSpec.Mason string` (mason package name). Table adds: `.lua` lua-language-server; `.json` vscode-json-language-server `--stdio`; `.css/.scss/.less` vscode-css-language-server `--stdio`; `.html` vscode-html-language-server `--stdio` (mason `html-lsp`, `css-lsp`, `json-lsp`); `.yaml/.yml` yaml-language-server `--stdio`; `.sh/.bash` bash-language-server `start`; `.c/.h/.cpp/.hpp/.cc` clangd.
- [ ] Test `TestForFileTable` extended for the new rows and Mason names; RED → implement → GREEN; commit.

### Task 2: Registry + recipe resolution (`internal/install/registry.go`, `recipe.go`)
**Produces:**
```go
type Package struct { Name string; Source Source; Bin map[string]string }
func LoadRegistry(ctx context.Context, cacheDir string, client *http.Client, url string) ([]Package, error) // cache <24h, else download, else embedded
type Recipe struct { Kind string /* npm|golang|pypi|github */; Package, Version string; Extra []string; URL, File, ExtractTo string; Bin string /* path relative to install dir, or name for npm/golang/pypi */ }
func ResolveRecipe(p Package, binName, goos, goarch string) (Recipe, error)
```
- [ ] Tests from the embedded snapshot: gopls → golang `golang.org/x/tools/gopls@v...`; pyright → npm; typescript-language-server → npm with extra `typescript@...`; rust-analyzer win_x64 → github zip URL `https://github.com/rust-lang/rust-analyzer/releases/download/<v>/rust-analyzer-x86_64-pc-windows-msvc.zip`, bin `rust-analyzer.exe`; lua-language-server win_x64 → version substituted, bin `bin/lua-language-server.exe`; unsupported kind (cargo) → error; `TestUnsupportedTemplateRefused`; `TestRegistryFallsBackToEmbedded` (httptest server returning 500).
- [ ] RED → implement → GREEN; commit.

### Task 3: Installers (`internal/install/install.go`, `extract.go`)
**Produces:**
```go
type Runner func(ctx context.Context, dir string, env []string, name string, args ...string) error // tests fake it
type Installer struct { Root string; HTTP *http.Client; Run Runner; LookPath func(string) (string, error) }
func (in *Installer) Install(ctx context.Context, r Recipe, log io.Writer) (binPath string, err error) // writes receipt.json last
func (in *Installer) Installed(pkg, bin string) (string, bool) // reads receipt
```
- [ ] Tests: npm runs `npm install --prefix <dir> pkg@v extra...`, bin `<dir>/node_modules/.bin/<bin>.cmd` on Windows; golang runs `go install mod@v` with `GOBIN=<dir>/bin`; pypi creates venv and `pip install pkg==v`, bin `<dir>/venv/Scripts/<bin>.exe`; github: httptest serves zip / tar.gz / gz / raw → extracted, bin exists; `TestExtractRejectsPathTraversal`; `TestFailedInstallLeavesNoReceipt`; missing prerequisite → error naming it.
- [ ] RED → implement → GREEN; commit.

### Task 4: `lsp.Resolve` finds installed servers
- [ ] `Resolve` checks PATH, Go bin dirs, then the install receipts (via a package-level hook `InstalledLookup func(spec ServerSpec) (string, bool)` set by the UI). Test with a fake lookup. Commit.

### Task 5: UI prompt and install flow
- [ ] On open of a file whose server is missing and has a Mason name: status `gopls is not installed. Alt+I install · Alt+N not now`. Alt+I → `installing gopls…` → on success the server starts (state `ready`); on failure status `install failed: <reason> (log: <path>)`. Alt+N → hint stays, no prompt again this session.
- [ ] Tests with a fake installer: prompt shown; `TestPromptDoesNotStealKeys` (typing while prompt visible edits text; Alt+I without prompt is a no-op); install success starts the fake server; failure shows status; Alt+N dismisses. Commit.

### Task 6: Real-world check
- [ ] Throwaway program: install lua-language-server (github zip) and pyright (npm) into a temp root for real, start each with `lsp.Start`, confirm `initialize` succeeds. Not committed.

---

## Changes during implementation (2026-12-02)

- **Task 4:** no `lsp.InstalledLookup` global. `ui.lspManager.find` checks PATH and Go's bin folder, then the installer's receipts (same order, no package-level state).
- **Prompt keys:** Ctrl+R installs, Esc dismisses (Alt+I/Alt+N type dead-key characters in macOS terminals by default). Ctrl+R first re-checks whether another window installed the server meanwhile.
- **Install layout:** each install goes to `Root/<name>/<version>-<random>/`; `receipt.json` names that folder and is replaced atomically (with a short retry for Windows sharing violations). Previous folders are never deleted automatically: a running server may still use one, and on Windows a half-deleted folder breaks it.
- **Process trees:** new package `internal/proc`. Cancelling an install or stopping a server stops every child process (Windows `taskkill /T`; Unix process groups).
- **Containment:** unpack folder, executable path and archive entries must pass `filepath.IsLocal` (also rejects Windows device names).
- **Python:** `python3`/`python` (Unix) and `python`/`py -3`/`python3` (Windows), each verified to run as Python 3.
- **Status bar:** install failures are fitted to the width so the log path stays visible.
- **Extra template:** `{{source.asset.file}}`.

### Deferred (from the final review)
- No size cap on downloads/extraction (decompression bomb fills the disk before failing; cleanup frees it).
- `.cmd` argument quoting: a profile path or registry value containing `&`, `%` or `^` is interpreted by cmd.exe when npm runs.
- No retry of a failed install within a session (restart Mango to retry).
- The prompt appears even when no download exists for the platform (e.g. lua/clangd on windows/arm64); Ctrl+R then fails with "no download".
- json-lsp, css-lsp and html-lsp each install vscode-langservers-extracted separately.
- Go ignores the Windows system proxy (PAC); behind such a proxy downloads fail.
