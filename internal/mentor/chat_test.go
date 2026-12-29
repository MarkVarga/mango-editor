package mentor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/MarkVarga/mango-editor/internal/config"
)

func TestResolveBackendPriority(t *testing.T) {
	noEnv := func(string) string { return "" }
	noneInstalled := func(name string) (string, error) { return "", errors.New("not found") }

	// 1. Default auto-detect picks claude -> codex -> opencode -> agy.
	onlyAgy := func(name string) (string, error) {
		if name == "agy" {
			return "/usr/local/bin/agy", nil
		}
		return "", errors.New("not found")
	}
	b, err := resolveBackendWith(config.MentorConfig{}, onlyAgy, noEnv)
	if err != nil || b.ID() != "agy" {
		t.Fatalf("expected agy fallback, got b=%v err=%v", b, err)
	}

	bothClaudeAndAgy := func(name string) (string, error) {
		if name == "claude" || name == "agy" {
			return "/usr/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
	b, err = resolveBackendWith(config.MentorConfig{}, bothClaudeAndAgy, noEnv)
	if err != nil || b.ID() != "claude" {
		t.Fatalf("expected claude prioritized over agy, got b=%v err=%v", b, err)
	}

	// 2. Auto-detect prefers HTTP when BaseURL is configured (e.g. local Ollama).
	b, err = resolveBackendWith(config.MentorConfig{BaseURL: "http://localhost:11434/v1", Model: "qwen2.5-coder:7b"}, bothClaudeAndAgy, noEnv)
	if err != nil || b.ID() != "openai" || !strings.Contains(b.Name(), "Local LLM") {
		t.Fatalf("expected Local LLM HTTP backend when localhost baseURL set, got b=%v (%s) err=%v", b, b.Name(), err)
	}

	// 3. Auto-detect routes Anthropic BaseURL to Anthropic backend.
	b, err = resolveBackendWith(config.MentorConfig{BaseURL: "https://api.anthropic.com", APIKey: "sk-ant"}, noneInstalled, noEnv)
	if err != nil || b.ID() != "anthropic" {
		t.Fatalf("expected anthropic backend, got b=%v err=%v", b, err)
	}

	// 4. No CLI and no HTTP config returns actionable error.
	if _, err := resolveBackendWith(config.MentorConfig{}, noneInstalled, noEnv); err == nil {
		t.Fatal("expected error when no backend is available")
	}
}

func TestBuildPromptsAndCodeSnippet(t *testing.T) {
	lines := []string{
		"package main",
		"",
		"func add(a, b int) int {",
		"\treturn a - b",
		"}",
	}
	snippet := FormatCodeSnippet(lines, 3, 5, 10)
	if !strings.Contains(snippet, ">   3 | func add(a, b int) int {") || !strings.Contains(snippet, "    1 | package main") {
		t.Fatalf("unexpected formatted snippet:\n%s", snippet)
	}

	req := ChatRequest{
		GuideTitle:   "Math Utils",
		GuideSummary: "Implement arithmetic helpers",
		Strictness:   "balanced",
		Mark: ResolvedMark{
			Mark:          Mark{ID: "m1", Order: 1, File: "math.go", Title: "Fix add()", Instructions: "Return sum.", Acceptance: "add(2,3) == 5", Hints: []string{"Check operator", "Second hidden hint"}},
			LiveLine:      3,
			LiveEndLine:   5,
			HintsRevealed: 1,
		},
		CodeSnippet: snippet,
		Diagnostics: []string{"Line 4 [Warning]: suspicious subtraction"},
		History: []Message{
			{Role: "user", Content: "Why is my test failing?"},
			{Role: "assistant", Content: "Take a close look at the operator on line 4."},
		},
		UserPrompt: "Oh, should it be +?",
	}

	prompt := BuildSingleTurnPrompt(req)
	for _, want := range []string{
		"warm, side-by-side coding teammate",
		"Math Utils",
		"Check operator",
		"func add(a, b int) int {",
		"Line 4 [Warning]: suspicious subtraction",
		"Why is my test failing?",
		"Oh, should it be +?",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "Second hidden hint") {
		t.Fatalf("unrevealed hint should not be injected as revealed:\n%s", prompt)
	}
}

func TestOpenAIBackendSSEStreaming(t *testing.T) {
	var gotAuth string
	var gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		var body struct {
			Model    string              `json:"model"`
			Stream   bool                `json:"stream"`
			Messages []map[string]string `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotModel = body.Model
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for _, tok := range []string{"Nice ", "start! ", "Try `+`."} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", tok)
			if flusher != nil {
				flusher.Flush()
			}
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	// Localhost server should work with empty API key (Ollama/LM Studio behavior).
	b := newOpenAIBackend("ollama", "Ollama", srv.URL+"/v1", "qwen2.5-coder:7b", "")
	var chunks []string
	_, err := b.Stream(context.Background(), ChatRequest{UserPrompt: "Review please"}, func(d string) {
		chunks = append(chunks, d)
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if got := strings.Join(chunks, ""); got != "Nice start! Try `+`." {
		t.Fatalf("streamed = %q, want %q", got, "Nice start! Try `+`.")
	}
	if gotModel != "qwen2.5-coder:7b" || gotAuth != "" {
		t.Fatalf("unexpected model=%q auth=%q", gotModel, gotAuth)
	}
}

func TestAnthropicBackendSSEStreaming(t *testing.T) {
	var gotKey, gotVer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		gotKey = r.Header.Get("x-api-key")
		gotVer = r.Header.Get("anthropic-version")
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: content_block_delta\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"Good \"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\n")
		fmt.Fprint(w, "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"catch!\"}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()

	b := newAnthropicBackend(srv.URL, "claude-sonnet-4-5", "sk-ant-test")
	var out strings.Builder
	_, err := b.Stream(context.Background(), ChatRequest{UserPrompt: "Check this"}, func(d string) {
		out.WriteString(d)
	})
	if err != nil {
		t.Fatalf("Anthropic Stream failed: %v", err)
	}
	if out.String() != "Good catch!" {
		t.Fatalf("got %q, want %q", out.String(), "Good catch!")
	}
	if gotKey != "sk-ant-test" || gotVer != "2023-06-01" {
		t.Fatalf("headers: key=%q ver=%q", gotKey, gotVer)
	}
}

// TestMentorCLIHelperProcess acts as a cross-platform mock headless CLI binary.
func TestMentorCLIHelperProcess(t *testing.T) {
	if os.Getenv("MANGO_MENTOR_HELPER") != "1" {
		return
	}
	in, _ := io.ReadAll(os.Stdin)
	if strings.Contains(string(in), "Review my current code") {
		fmt.Fprint(os.Stdout, "Looks solid — check the edge case on empty input.")
	} else {
		fmt.Fprint(os.Stdout, "Echo from custom CLI")
	}
	os.Exit(0)
}

func TestCustomCLIBackendStreaming(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MANGO_MENTOR_HELPER", "1")
	cmd := fmt.Sprintf("%q -test.run=TestMentorCLIHelperProcess", exe)
	b := newCustomCLIBackend(cmd)

	var out strings.Builder
	_, err = b.Stream(context.Background(), ChatRequest{UserPrompt: ReviewPromptText}, func(d string) {
		out.WriteString(d)
	})
	if err != nil {
		t.Fatalf("custom CLI Stream failed: %v", err)
	}
	if got := out.String(); !strings.Contains(got, "Looks solid") {
		t.Fatalf("unexpected CLI output: %q", got)
	}
}

func TestCLIBackendBuildCommand(t *testing.T) {
	agy := newCLIBackend("agy", "/usr/bin/agy", "gemini-pro")
	bin, args, stdin, err := agy.buildCommand("can you give me an example?")
	if err != nil {
		t.Fatal(err)
	}
	if bin != "/usr/bin/agy" || stdin != "" {
		t.Fatalf("agy bin=%q stdin=%q", bin, stdin)
	}
	want := []string{"--disable-slash-commands", "--output-format", "text", "--model", "gemini-pro", "--print=can you give me an example?"}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Fatalf("agy args = %q, want %q", args, want)
	}

	claude := newCLIBackend("claude", "/usr/bin/claude", "")
	_, cargs, cstdin, err := claude.buildCommand("hello")
	if err != nil || cstdin != "hello" || strings.Join(cargs, "|") != "-p|--output-format|text" {
		t.Fatalf("claude args=%q stdin=%q err=%v", cargs, cstdin, err)
	}
}
