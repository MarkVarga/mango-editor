# Mango Editor (`mg`) — Mentor Mode (`Mentor → Marks`) Design Spec

> **Status:** Design spec approved for phased implementation (not yet implemented).
> **Constraints:** Pure Go (`CGO_ENABLED=0`), cross-platform (Linux, macOS, Windows, Termux), zero heavy SDK dependencies, zero startup-time regression, 100% WYSIWYG `Ctrl+K` Which-Key discoverability.

---

## Concept & Tone

**Mentor** is a hands-on guided coding & codebase onboarding mode for writing code **by hand** with an AI teammate at your side — someone who helps, explains trade-offs, and leaves clear **marks** across the codebase without lecturing from a high horse or writing the solution for you.

End-to-end loop:
1. **Plan together (Skill Q&A):** Invoke the `mango-mentor` skill in any AI agent (inside Mango's `Alt+3` Agents tab or an external terminal). You and the model discuss what to build until you agree on a plan.
2. **Place Marks:** The model inspects the codebase **read-only** and places ordered **marks** on the exact files and lines where implementation belongs — without modifying your source files.
3. **Code by hand:** Switch to Mango's Editor (`Alt+1`), jump between marks, open a mark's scrollable popup to read instructions / reveal progressive hints, and (in Phase 2) chat or request live code review strictly scoped to that mark.

---

## Confirmed Product Decisions

1. **Name & Vocabulary:** **Mentor** (feature & skill: `mango-mentor`) leaves **Marks** in files.
2. **Hybrid Storage (Shareable Guides + Private Local State):**
   - **Ad-hoc personal guides (default):** Stored in Mango's config dir (`os.UserConfigDir()/mango/mentor/guides/<project-hash>/<slug>.json`) so normal sessions create zero `git status` noise.
   - **Shareable onboarding/team guides (optional):** Stored in-repo at `.mango-mentor/<slug>.json`, committable to git so teams can share guided onboarding tracks.
   - **Personal progress & per-mark chat history (always local):** Stored in `os.UserConfigDir()/mango/mentor/state/<project-hash>/<guide-id>.json` — never committed to git and never leaks personal Q&A.
3. **Keybindings (100% WYSIWYG):**
   - Dedicated **`Ctrl+K m`** (`+Mentor`) Which-Key submenu:
     - `m` — Open mark popup at cursor (or open marks list if cursor isn't on a mark)
     - `l` — List all marks across files (fuzzy jump picker with progress)
     - `n` / `p` — Next / Previous mark across files
     - `d` — Toggle current mark done / todo
     - `s` — Switch active guide (between local & `.mango-mentor/` guides) or clear
   - **`Alt+M`:** Quick-toggle the mark popup on the current line (or jump/list when none).
4. **Mark Popup Quick-Actions:**
   - Scrollable `mdlite`-rendered Markdown (headings, syntax-highlighted code snippets, tables, math).
   - Quick-actions: **`h`** reveal next progressive hint, **`r`** review my current code (Phase 2), **`d`** toggle done, **`n`/`p`** next/prev mark, **`Esc`** close.
5. **Phase 2 Chat Backend Auto-Detection:**
   - If an HTTP API / local LLM endpoint (`baseURL` such as Ollama `http://localhost:11434/v1` or `apiKey`) is configured in `config.json`, use direct streaming HTTP SSE (`net/http`).
   - Otherwise, automatically pick the first installed headless coding CLI (`claude` → `codex` → `opencode` → `agy`) to reuse the user's existing subscription with zero API key setup.
   - Switchable anytime via a backend picker in `Ctrl+K m` / Command Palette.
6. **Phased Rollout:**
   - **Phase 1 (MVP):** Guide schema & CLI discovery, `mango-mentor` skill (`SKILL.md`), live line-drift tracking, gutter marks, marks list picker, and scrollable instructions/hints popup.
   - **Phase 2 (Inline Chat & Review):** Embedded per-mark streaming chat input inside the mark popup, live unsaved buffer + LSP diagnostic context injection, and pluggable headless CLI + HTTP SSE backends.

---

## Portable Data Model & CLI Contract

### CLI Discovery Commands (matching `docs/AI_CONFIG.md`)
```bash
mg --mentor-path [project-dir]   # Prints the ad-hoc guide directory for project-dir (default: cwd)
mg --mentor-schema               # Prints the JSON Schema for guide files
```

### Guide Spec (`<slug>.json`) — Editor-Agnostic & Shareable
```json
{
  "version": 1,
  "id": "add-rate-limiter",
  "title": "Add token-bucket rate limiter",
  "summary": "Implement a per-IP token bucket middleware and wire it into the HTTP router.",
  "strictness": "balanced",
  "marks": [
    {
      "id": "m1",
      "order": 1,
      "file": "internal/middleware/ratelimit.go",
      "line": 18,
      "endLine": 25,
      "anchorText": "func NewRateLimiter(",
      "title": "Define TokenBucket state & Refill()",
      "instructions": "Track remaining tokens and last refill timestamp per key...",
      "hints": [
        "Guard the bucket map with a sync.Mutex and compute elapsed time since last check.",
        "Clamp refilled tokens at capacity so idle clients don't burst infinitely."
      ],
      "acceptance": "Concurrent callers share one bucket per IP without data races."
    }
  ]
}
```
- `file` is relative to the workspace root (normalized with `/` separators for Windows/Unix portability).
- `line` / `endLine` are 1-based line numbers.
- `strictness` is `"nudge"`, `"balanced"`, or `"detailed"`.

### Personal State (`state/<project-hash>/<guide-id>.json`) — Always Local
```json
{
  "guideId": "add-rate-limiter",
  "updatedAt": "2026-12-29T04:20:00Z",
  "marks": {
    "m1": {
      "status": "todo",
      "line": 22,
      "endLine": 34,
      "hintsRevealed": 1,
      "sessionId": "",
      "messages": [
        { "role": "user", "content": "Should I use time.Now() or inject a clock?" },
        { "role": "assistant", "content": "Injecting a `now func() time.Time` makes unit tests instant and deterministic..." }
      ]
    }
  }
}
```

---

## Agent Skill (`skills/mango-mentor/SKILL.md`)

A portable skill usable in Claude Code, Codex, OpenCode, Antigravity (`agy`), or any skill-compatible agent:
1. **Collaborate first:** Ask what the user wants to implement, preferred hint depth (`nudge` / `balanced` / `detailed`), and whether to save locally (default) or in `.mango-mentor/` for sharing.
2. **Read-only exploration:** Inspect the repo to identify exact files, line numbers, and anchor snippets. **Strict invariant:** never edit project source files or paste complete drop-in solutions unless the user explicitly asks to unlock them.
3. **Confirm plan:** Present the ordered list of proposed marks (`file:line` + goal) and iterate until the user agrees.
4. **Write guide JSON:** Run `mg --mentor-path` / `mg --mentor-schema`, validate paths and 1-based lines, and write the guide atomically.
5. **Hand off to Editor:** Tell the user how many marks were placed and to switch to `Alt+1` and press `Ctrl+K m` (or `Alt+M`).

*(Bonus portability: if invoked in an environment without Mango, the same skill can fall back to writing `.mango-mentor/<slug>.json` as a structured checklist.)*

### Voice & Personality (Shared by Skill & Phase 2 Inline Chat)
Both `skills/mango-mentor/SKILL.md` and the Phase 2 per-mark chat system prompt share the same default **Mentor** voice — warm, peer-level, side-by-side pair programming with zero lecturing:
- **Peer, not professor:** Talk like a helpful senior teammate sitting next to you ("let's wire this up here", "good catch on the edge case"), never condescending or preachy ("you should always remember to…", "as a best practice, students must…").
- **Short, concrete, practical:** Explain the *why* in a sentence or two and keep instructions scannable inside a small terminal popup.
- **Guide without stealing the keyboard:** Give direction, trade-offs, and nudges rather than dumping the finished code — unless the user explicitly asks to see a full example.
- **Honest & encouraging:** Acknowledge what's already working in the user's code before pointing out a bug or sharper alternative.
- **Customizable (Phase 2):** Optional `"mentor": { "persona": "..." }` override in `config.json` (or per-guide `tone` field) so users can tune the personality further if they want.

---

## Phase 1: MVP — Marks, Line-Drift & Scrollable Popup

### 1. Core Package (`internal/mentor`)
- Load/save guides from both local (`os.UserConfigDir()/mango/mentor/guides/<hash>/`) and in-repo (`.mango-mentor/`).
- Load/save personal state atomically (`writeFileAtomic` pattern from `internal/config`).
- **Live Line-Drift Tracking:**
  - On buffer edits, shift mark `line` and `endLine` for marks in that file as lines are inserted/deleted (edits before `line` shift both; edits inside `[line, endLine]` expand/shrink `endLine`).
  - Persist updated line positions lazily on save/state flush.
- **Fuzzy Re-Anchoring:**
  - On file open or disk reload, if `anchorText` is no longer on `line`, scan outward within ±40 lines for the nearest match and re-anchor cleanly.
- **Live Reload:** Check guide directory mtime on the existing `diskwatch.go` 2s tick so marks created in `Alt+3` appear automatically in `Alt+1`.

### 2. Editor UI (`internal/ui/mentor.go`)
- **Gutter Markers:** Show a theme-aware gutter glyph on marked lines (`◆` accent for `todo`, `✓` comment/green for `done`) in `editorview.go`, compatible with line numbers, git gutter signs, and word wrap.
- **Status Bar Pill:** When a guide is active, show compact progress (e.g. `Mentor 2/5`).
- **Marks List Picker (`Ctrl+K m l`):** Fuzzy picklist (reusing `picklist.go` conventions) showing `order`, `status`, `file:line`, and `title`, with `Enter` to open/jump and `d` to toggle done.
- **Mark Popup (`Alt+M` / `Ctrl+K m m`):**
  - Anchored/centered floating rounded box (matching `hoverBox` + `boxFill` styling and theme awareness).
  - Renders mark title, step badge (`Step 2/5 · todo`), Markdown `instructions` via `mdlite.RenderDocument`, `acceptance` criteria, and any revealed `hints[0..hintsRevealed-1]`.
  - Keyboard: `↑/↓/j/k/PgUp/PgDn` scroll, `h` reveal next hint, `d` toggle done, `n`/`p` jump to next/prev mark (opening target file if needed), `Esc` close.
  - Mouse: wheel scroll inside popup; clicking outside closes.
  - Meow mode: popup intercepts keys before `handleMeowKey` (same pattern as `hover` / `find`).

### Planned Phase 1 Files
- `internal/mentor/` (`types.go`, `store.go`, `anchor.go`, `schema.go`, `mentor_test.go`)
- `internal/ui/mentor.go`, `internal/ui/mentor_test.go`
- `internal/ui/editorview.go`, `internal/ui/whichkey.go`, `internal/ui/keys.go`, `internal/ui/statusbar.go`, `internal/ui/diskwatch.go`, `internal/ui/cmdpalette.go`
- `cmd/mg/main.go` (`--mentor-path`, `--mentor-schema`)
- `skills/mango-mentor/SKILL.md`

---

## Phase 2: Per-Mark Streaming Chat & Live Code Review

### 1. Split Mark Popup UI
- **Top region:** Scrollable `mdlite` transcript (instructions + revealed hints + mark-specific chat turns + live streaming assistant reply).
- **Bottom region:** Compact input box (`Tab` switches focus between scrolling transcript and typing; `Enter` sends; `Shift+Enter`/`Alt+Enter` newline; `Esc` cancels active stream or closes popup).
- **One-Key `r` (Review My Code):** Sends a review prompt automatically attaching:
  - Mark instructions, acceptance criteria, and strictness setting.
  - Live unsaved buffer snippet around the mark (`[line-25, endLine+25]`, capped cleanly).
  - Current LSP diagnostics overlapping that range (errors/warnings from `m.tab.diags`).
  - Only this mark's `messages[]` conversation history.

### 2. Pluggable `ChatBackend` (`internal/mentor/chat.go`)
```go
type ChatBackend interface {
    Name() string
    Stream(ctx context.Context, req ChatRequest, onDelta func(string)) (sessionID string, err error)
}
```
- **Headless CLI Backend (default when no API/local endpoint configured):**
  - Auto-detects installed CLIs via `exec.LookPath` (`claude` → `codex` → `opencode` → `agy`), reusing existing user auth/subscriptions.
  - Streams incremental stdout chunks into Bubble Tea via a coalesced event channel (same pattern as `waitAgentEvent` in `agentview.go`).
  - Uses per-mark `sessionId` when supported by the CLI, always falling back cleanly to passing the mark's saved `messages[]` so history is portable across backends.
- **Direct HTTP SSE Backend (local LLMs & API keys):**
  - Pure-Go `net/http` streaming client supporting:
    - OpenAI-compatible `/v1/chat/completions` (covers **Ollama**, LM Studio, vLLM, OpenAI, OpenRouter — API key optional when pointing at localhost).
    - Anthropic `/v1/messages` SSE.
  - Configured under `"mentor"` in `config.json` (with API keys optionally read from env vars like `OPENAI_API_KEY` / `ANTHROPIC_API_KEY` rather than forced into plaintext config).
  - Backend selector modal in `Ctrl+K m` / Command Palette to toggle between CLI and local/API models live.

### Planned Phase 2 Files
- `internal/mentor/chat.go`, `internal/mentor/chat_cli.go`, `internal/mentor/chat_http.go`, `internal/mentor/chat_test.go`
- `internal/ui/mentor_chat.go`, `internal/ui/mentor_chat_test.go`
- `internal/config/config.go` (`MentorConfig` section + schema validation)

---

## Verification Plan
- Unit tests for guide schema validation, hybrid local/repo resolution, atomic state persistence, line-drift math, and fuzzy `anchorText` re-anchoring.
- UI tests for `Ctrl+K m` submenu, `Alt+M` popup toggle, hint reveal, mark-done toggle, cross-file `n`/`p` navigation, Meow compatibility, and streaming mock backend chat.
- Full `go test ./...`, `go vet ./...`, and 6-platform `CGO_ENABLED=0` cross-compile (`linux`/`darwin`/`windows` × `amd64`/`arm64`).
