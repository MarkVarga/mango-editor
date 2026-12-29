package mentor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/MarkVarga/mango-editor/internal/config"
)

// DefaultPersona defines Mentor's default warm, peer-level, side-by-side voice.
const DefaultPersona = `You are Mentor — a warm, side-by-side coding teammate helping the user write code by hand.
Speak like a helpful senior peer pairing right next to them, never lecturing or condescending.
Keep replies concise, concrete, and scannable for a compact terminal popup.
Acknowledge what already works in the user's code before pointing out bugs or sharper alternatives.
Guide with direction, trade-offs, and concrete nudges — never dump a complete drop-in solution unless the user explicitly asks to see full code.`

// ReviewPromptText is the default user message sent by the one-key 'r' Review action.
const ReviewPromptText = "Review my current code around this mark. What's working, and what (if anything) needs fixing or sharpening?"

// GenericSystemPrompt is the neutral, concise system prompt used by Generic AI Chat (Alt+G).
const GenericSystemPrompt = `You are a helpful AI assistant. Give clear, direct, concise answers formatted in Markdown suitable for a compact terminal popup.`

// ChatRequest holds the full isolated context for one per-mark or standalone chat turn.
type ChatRequest struct {
	Generic      bool // true for plain general-purpose chat (no Mentor persona or code context)
	ProjectRoot  string
	GuideTitle   string
	GuideSummary string
	Strictness   string
	Persona      string
	Mark         ResolvedMark
	CodeSnippet  string   // live unsaved buffer snippet with 1-based line numbers
	Diagnostics  []string // live LSP diagnostics overlapping the snippet
	History      []Message
	UserPrompt   string
	SessionID    string
}

// ChatBackend streams an assistant reply for one mark-scoped ChatRequest.
type ChatBackend interface {
	ID() string
	Name() string
	Stream(ctx context.Context, req ChatRequest, onDelta func(string)) (sessionID string, err error)
}

// BackendOption describes a selectable backend in the Ctrl+K m b switcher modal.
type BackendOption struct {
	ID        string
	Label     string
	Detail    string
	Available bool
	CfgPatch  func(*config.MentorConfig)
}

// BuildSystemPrompt builds the mark-scoped system prompt (or a neutral
// assistant prompt when req.Generic is true).
func BuildSystemPrompt(req ChatRequest) string {
	if req.Generic {
		return GenericSystemPrompt
	}
	persona := strings.TrimSpace(req.Persona)
	if persona == "" {
		persona = DefaultPersona
	}
	var sb strings.Builder
	sb.WriteString(persona)
	sb.WriteString("\n\n## Active Mentor Mark Context\n")
	if req.GuideTitle != "" {
		sb.WriteString("- **Guide:** " + req.GuideTitle + "\n")
	}
	if req.GuideSummary != "" {
		sb.WriteString("- **Goal:** " + req.GuideSummary + "\n")
	}
	strict := req.Strictness
	if strict == "" {
		strict = "balanced"
	}
	sb.WriteString("- **Hint depth:** " + strict + "\n")
	sb.WriteString(fmt.Sprintf("- **Mark [%d]:** %s (`%s:%d`)\n", req.Mark.Order, req.Mark.Title, req.Mark.File, req.Mark.LiveLine))
	if ins := strings.TrimSpace(req.Mark.Instructions); ins != "" {
		sb.WriteString("\n### Mark Instructions\n")
		sb.WriteString(ins)
		sb.WriteByte('\n')
	}
	if acc := strings.TrimSpace(req.Mark.Acceptance); acc != "" {
		sb.WriteString("\n### Done When\n")
		sb.WriteString(acc)
		sb.WriteByte('\n')
	}
	if len(req.Mark.Hints) > 0 && req.Mark.HintsRevealed > 0 {
		limit := min(req.Mark.HintsRevealed, len(req.Mark.Hints))
		sb.WriteString("\n### Hints Already Revealed\n")
		for i := 0; i < limit; i++ {
			sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, req.Mark.Hints[i]))
		}
	}
	if code := strings.TrimSpace(req.CodeSnippet); code != "" {
		sb.WriteString("\n### Current Live Buffer Around Mark (unsaved edits included; `>` marks target lines)\n```\n")
		sb.WriteString(code)
		sb.WriteString("\n```\n")
	}
	if len(req.Diagnostics) > 0 {
		sb.WriteString("\n### Live LSP Diagnostics Near Mark\n")
		for _, d := range req.Diagnostics {
			sb.WriteString("- " + d + "\n")
		}
	}
	sb.WriteString("\nStay strictly scoped to this mark and the user's current code. Do NOT edit files.")
	return sb.String()
}

const maxChatHistoryMsgs = 12

func recentHistory(history []Message, limit int) []Message {
	if limit <= 0 || len(history) <= limit {
		return history
	}
	return history[len(history)-limit:]
}

// BuildSingleTurnPrompt flattens system context + conversation history +
// latest user prompt into a single clean prompt for headless CLI tools.
func BuildSingleTurnPrompt(req ChatRequest) string {
	var sb strings.Builder
	sb.WriteString(BuildSystemPrompt(req))
	if hist := recentHistory(req.History, maxChatHistoryMsgs); len(hist) > 0 {
		if req.Generic {
			sb.WriteString("\n\n## Conversation So Far\n")
		} else {
			sb.WriteString("\n\n## Conversation So Far (This Mark Only)\n")
		}
		for _, msg := range hist {
			role := "User"
			if msg.Role == "assistant" {
				if req.Generic {
					role = "Assistant"
				} else {
					role = "Mentor"
				}
			}
			sb.WriteString(fmt.Sprintf("\n**%s:** %s\n", role, strings.TrimSpace(msg.Content)))
		}
	}
	sb.WriteString("\n\n## Latest Question From User\n")
	sb.WriteString(strings.TrimSpace(req.UserPrompt))
	if req.Generic {
		sb.WriteString("\n\nRespond directly in concise Markdown:")
	} else {
		sb.WriteString("\n\nRespond directly as Mentor (plain Markdown, concise, no meta-commentary about reading prompts):")
	}
	return sb.String()
}

// FormatCodeSnippet renders a 1-based line-numbered window around [markStart, markEnd]
// (1-based inclusive) from buffer lines, prefixing lines inside the mark with '>'.
func FormatCodeSnippet(lines []string, markStart, markEnd, radius int) string {
	if len(lines) == 0 {
		return ""
	}
	if radius <= 0 {
		radius = 25
	}
	s1 := max(1, min(markStart, len(lines)))
	e1 := max(s1, min(markEnd, len(lines)))
	lo := max(1, s1-radius)
	hi := min(len(lines), e1+radius)
	var sb strings.Builder
	for ln := lo; ln <= hi; ln++ {
		marker := " "
		if ln >= s1 && ln <= e1 {
			marker = ">"
		}
		if ln > lo {
			sb.WriteByte('\n')
		}
		sb.WriteString(fmt.Sprintf("%s%4d | %s", marker, ln, lines[ln-1]))
	}
	return sb.String()
}

// ResolveBackend picks the active ChatBackend using Mango's auto-detect policy:
//   - Explicit cfg.Backend selects that backend.
//   - Default ("", "auto"): uses configured HTTP endpoint (BaseURL or APIKey)
//     if set, otherwise picks the first installed headless CLI in order:
//     claude -> codex -> opencode -> agy.
func ResolveBackend(cfg config.MentorConfig) (ChatBackend, error) {
	return resolveBackendWith(cfg, exec.LookPath, os.Getenv)
}

func resolveBackendWith(cfg config.MentorConfig, lookPath func(string) (string, error), getenv func(string) string) (ChatBackend, error) {
	b := strings.ToLower(strings.TrimSpace(cfg.Backend))
	switch b {
	case "claude", "codex", "opencode", "agy":
		bin, err := lookPath(b)
		if err != nil {
			return nil, fmt.Errorf("mentor backend %q not found in PATH", b)
		}
		return newCLIBackend(b, bin, cfg.Model), nil
	case "custom":
		if strings.TrimSpace(cfg.Command) == "" {
			return nil, errors.New("mentor backend 'custom' requires mentor.command in config.json")
		}
		return newCustomCLIBackend(cfg.Command), nil
	case "ollama":
		baseURL := cfg.BaseURL
		if baseURL == "" {
			baseURL = defaultOllamaBaseURL
		}
		model := cfg.Model
		if model == "" {
			model = defaultOllamaModel
		}
		return newOpenAIBackend("ollama", "Ollama ("+model+")", baseURL, model, cfg.APIKey), nil
	case "openai":
		baseURL := cfg.BaseURL
		if baseURL == "" {
			baseURL = defaultOpenAIBaseURL
		}
		key := cfg.APIKey
		if key == "" {
			key = strings.TrimSpace(getenv("OPENAI_API_KEY"))
		}
		model := cfg.Model
		if model == "" {
			model = defaultOpenAIModel
		}
		return newOpenAIBackend("openai", "OpenAI API ("+model+")", baseURL, model, key), nil
	case "anthropic":
		baseURL := cfg.BaseURL
		if baseURL == "" {
			baseURL = defaultAnthropicBaseURL
		}
		key := cfg.APIKey
		if key == "" {
			key = strings.TrimSpace(getenv("ANTHROPIC_API_KEY"))
		}
		model := cfg.Model
		if model == "" {
			model = defaultAnthropicModel
		}
		return newAnthropicBackend(baseURL, model, key), nil
	}

	// Auto mode: if HTTP baseURL or APIKey is explicitly configured in config.json, use HTTP.
	if cfg.BaseURL != "" || cfg.APIKey != "" {
		if strings.Contains(strings.ToLower(cfg.BaseURL), "anthropic") {
			model := cfg.Model
			if model == "" {
				model = defaultAnthropicModel
			}
			key := cfg.APIKey
			if key == "" {
				key = strings.TrimSpace(getenv("ANTHROPIC_API_KEY"))
			}
			return newAnthropicBackend(cfg.BaseURL, model, key), nil
		}
		baseURL := cfg.BaseURL
		if baseURL == "" {
			baseURL = defaultOpenAIBaseURL
		}
		model := cfg.Model
		if model == "" {
			if isLocalhostURL(baseURL) {
				model = defaultOllamaModel
			} else {
				model = defaultOpenAIModel
			}
		}
		label := "HTTP API (" + model + ")"
		if isLocalhostURL(baseURL) {
			label = "Local LLM (" + model + ")"
		}
		return newOpenAIBackend("openai", label, baseURL, model, cfg.APIKey), nil
	}

	// Default headless CLI auto-detection order.
	for _, cli := range []string{"claude", "codex", "opencode", "agy"} {
		if bin, err := lookPath(cli); err == nil {
			return newCLIBackend(cli, bin, cfg.Model), nil
		}
	}
	return nil, errors.New("no Mentor chat backend found (install claude/codex/opencode/agy, or configure mentor.baseURL for Ollama/API in config.json)")
}

// ListBackendOptions returns selectable backend options for Ctrl+K m b.
func ListBackendOptions(cfg config.MentorConfig) []BackendOption {
	return listBackendOptionsWith(cfg, exec.LookPath, os.Getenv)
}

func listBackendOptionsWith(cfg config.MentorConfig, lookPath func(string) (string, error), getenv func(string) string) []BackendOption {
	autoDetail := "HTTP if configured, else claude → codex → opencode → agy"
	if b, err := resolveBackendWith(config.MentorConfig{BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, Model: cfg.Model}, lookPath, getenv); err == nil {
		autoDetail = "currently → " + b.Name()
	}
	opts := []BackendOption{
		{
			ID:        "auto",
			Label:     "Auto-detect",
			Detail:    autoDetail,
			Available: true,
			CfgPatch:  func(c *config.MentorConfig) { c.Backend = "auto" },
		},
	}
	cliSpecs := []struct {
		id, label string
	}{
		{"claude", "Claude Code (headless CLI)"},
		{"codex", "Codex (headless CLI)"},
		{"opencode", "OpenCode (headless CLI)"},
		{"agy", "Antigravity / agy (headless CLI)"},
	}
	for _, cs := range cliSpecs {
		_, err := lookPath(cs.id)
		avail := err == nil
		detail := "not found in PATH"
		if avail {
			detail = "installed · reuses CLI auth"
		}
		id := cs.id
		opts = append(opts, BackendOption{
			ID:        id,
			Label:     cs.label,
			Detail:    detail,
			Available: avail,
			CfgPatch:  func(c *config.MentorConfig) { c.Backend = id },
		})
	}

	ollamaURL := cfg.BaseURL
	if !isLocalhostURL(ollamaURL) {
		ollamaURL = defaultOllamaBaseURL
	}
	ollamaModel := cfg.Model
	if ollamaModel == "" {
		ollamaModel = defaultOllamaModel
	}
	opts = append(opts,
		BackendOption{
			ID:        "ollama",
			Label:     "Ollama / Local LLM (HTTP SSE)",
			Detail:    ollamaURL + " · " + ollamaModel,
			Available: true,
			CfgPatch: func(c *config.MentorConfig) {
				c.Backend = "ollama"
				if c.BaseURL == "" {
					c.BaseURL = defaultOllamaBaseURL
				}
			},
		},
		BackendOption{
			ID:        "openai",
			Label:     "OpenAI-compatible API (HTTP SSE)",
			Detail:    "uses mentor.apiKey or OPENAI_API_KEY",
			Available: cfg.APIKey != "" || getenv("OPENAI_API_KEY") != "",
			CfgPatch:  func(c *config.MentorConfig) { c.Backend = "openai" },
		},
		BackendOption{
			ID:        "anthropic",
			Label:     "Anthropic Messages API (HTTP SSE)",
			Detail:    "uses mentor.apiKey or ANTHROPIC_API_KEY",
			Available: cfg.APIKey != "" || getenv("ANTHROPIC_API_KEY") != "",
			CfgPatch:  func(c *config.MentorConfig) { c.Backend = "anthropic" },
		},
	)
	return opts
}
