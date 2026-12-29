package mentor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultOllamaBaseURL    = "http://localhost:11434/v1"
	defaultOllamaModel      = "qwen2.5-coder:7b"
	defaultOpenAIBaseURL    = "https://api.openai.com/v1"
	defaultOpenAIModel      = "gpt-4o-mini"
	defaultAnthropicBaseURL = "https://api.anthropic.com"
	defaultAnthropicModel   = "claude-sonnet-4-5"
)

func isLocalhostURL(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(u, "http://localhost") ||
		strings.HasPrefix(u, "http://127.0.0.1") ||
		strings.HasPrefix(u, "http://[::1]")
}

type openAIBackend struct {
	id      string
	name    string
	baseURL string
	model   string
	apiKey  string
	client  *http.Client
}

func newOpenAIBackend(id, name, baseURL, model, apiKey string) *openAIBackend {
	return &openAIBackend{
		id:      id,
		name:    name,
		baseURL: strings.TrimRight(baseURL, "/"),
		model:   model,
		apiKey:  apiKey,
		client:  &http.Client{Timeout: 0}, // cancellation controlled by ctx
	}
}

func (b *openAIBackend) ID() string   { return b.id }
func (b *openAIBackend) Name() string { return b.name }

func (b *openAIBackend) Stream(ctx context.Context, req ChatRequest, onDelta func(string)) (string, error) {
	if b.apiKey == "" && !isLocalhostURL(b.baseURL) {
		return "", fmt.Errorf("%s requires mentor.apiKey or OPENAI_API_KEY", b.name)
	}
	hist := recentHistory(req.History, maxChatHistoryMsgs)
	msgs := make([]map[string]string, 0, len(hist)+2)
	msgs = append(msgs, map[string]string{
		"role":    "system",
		"content": BuildSystemPrompt(req),
	})
	for _, h := range hist {
		role := h.Role
		if role != "assistant" {
			role = "user"
		}
		msgs = append(msgs, map[string]string{"role": role, "content": h.Content})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": req.UserPrompt})

	payload, err := json.Marshal(map[string]any{
		"model":    b.model,
		"messages": msgs,
		"stream":   true,
	})
	if err != nil {
		return "", err
	}

	endpoint := b.baseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if b.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+b.apiKey)
	}

	resp, err := b.client.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, firstLine(strings.TrimSpace(string(body))))
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") && !strings.Contains(ct, "event-stream") {
		// Non-streaming JSON fallback.
		var out struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			return "", err
		}
		if len(out.Choices) > 0 && out.Choices[0].Message.Content != "" && onDelta != nil {
			onDelta(out.Choices[0].Message.Content)
		}
		return "", nil
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	emitted := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Content != "" {
				emitted = true
				if onDelta != nil {
					onDelta(ch.Delta.Content)
				}
			}
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return "", err
	}
	if !emitted && ctx.Err() == nil {
		return "", fmt.Errorf("%s returned an empty stream", b.name)
	}
	return "", ctx.Err()
}

type anthropicBackend struct {
	name    string
	baseURL string
	model   string
	apiKey  string
	client  *http.Client
}

func newAnthropicBackend(baseURL, model, apiKey string) *anthropicBackend {
	return &anthropicBackend{
		name:    "Anthropic (" + model + ")",
		baseURL: strings.TrimRight(baseURL, "/"),
		model:   model,
		apiKey:  apiKey,
		client:  &http.Client{Timeout: 0},
	}
}

func (b *anthropicBackend) ID() string   { return "anthropic" }
func (b *anthropicBackend) Name() string { return b.name }

func (b *anthropicBackend) Stream(ctx context.Context, req ChatRequest, onDelta func(string)) (string, error) {
	if b.apiKey == "" {
		return "", fmt.Errorf("%s requires mentor.apiKey or ANTHROPIC_API_KEY", b.name)
	}
	hist := recentHistory(req.History, maxChatHistoryMsgs)
	msgs := make([]map[string]string, 0, len(hist)+1)
	for _, h := range hist {
		role := h.Role
		if role != "assistant" {
			role = "user"
		}
		msgs = append(msgs, map[string]string{"role": role, "content": h.Content})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": req.UserPrompt})

	payload, err := json.Marshal(map[string]any{
		"model":      b.model,
		"max_tokens": 1024,
		"system":     BuildSystemPrompt(req),
		"messages":   msgs,
		"stream":     true,
	})
	if err != nil {
		return "", err
	}

	endpoint := b.baseURL + "/v1/messages"
	if strings.HasSuffix(b.baseURL, "/v1") {
		endpoint = b.baseURL + "/messages"
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("x-api-key", b.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := b.client.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, firstLine(strings.TrimSpace(string(body))))
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	emitted := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		var ev struct {
			Type  string `json:"type"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}
		if ev.Type == "content_block_delta" && ev.Delta.Text != "" {
			emitted = true
			if onDelta != nil {
				onDelta(ev.Delta.Text)
			}
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return "", err
	}
	if !emitted && ctx.Err() == nil {
		return "", fmt.Errorf("%s returned an empty stream", b.name)
	}
	return "", ctx.Err()
}

// suppress unused time import if needed in future retry logic
var _ = time.Second
