# Mango Editor (`mg`)

Terminal code editor in Go (Bubble Tea v2, Lip Gloss v2, Chroma). Roadmap & releases: `docs/ROADMAP.md`. Specs and plans: `docs/superpowers/`.

## Platforms
- Must run on **Windows, Linux and macOS** (amd64 and arm64). No cgo.
- Anything OS-specific (paths, executable names `.exe`/`.cmd`, `python` vs `python3`, venv `Scripts` vs `bin`, clipboard tools, case-insensitive file systems, file permissions) goes through `runtime.GOOS`-aware code with tests for each OS branch.
- Before calling work done: `GOOS=linux`, `GOOS=darwin` (amd64 + arm64) and `GOOS=windows` builds pass, and the suite passes on Windows and on Linux (Docker `golang` image; see below).

## Commands
| What | Command |
|---|---|
| Tests | `go test ./...` |
| Race detector (Windows needs CGO_ENABLED=1 and a gcc, e.g. MSYS2 mingw64) | `go test -race ./...` |
| Build | `go build -o mg ./cmd/mg` |
| Cross-compile check | `GOOS=linux GOARCH=arm64 go build ./...` (repeat per OS/arch) |
| Linux test run | `MSYS_NO_PATHCONV=1 docker run --rm -v <repo>:/src:ro -w /tmp golang:<ver> sh -c "cp -r /src /tmp/w && cd /tmp/w && go test ./..."` (`MSYS_NO_PATHCONV=1` only in Git Bash, which otherwise rewrites `-w /tmp` into a Windows path) |
| Prove a test can fail | `python .claude/tools/mutate/mutate.py <mutants.json> < /dev/null` (see its README) |
