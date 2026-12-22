package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// InlayHintKind classifies an LSP inlay hint (1 = Type, 2 = Parameter).
const (
	InlayHintType      = 1
	InlayHintParameter = 2
)

// InlayHint is one inline annotation returned by textDocument/inlayHint.
type InlayHint struct {
	Line         int
	Character    int // UTF-16 column on Line
	Label        string
	Kind         int
	PaddingLeft  bool
	PaddingRight bool
}

// DisplayText returns the rendered text of the hint including optional padding.
func (h InlayHint) DisplayText() string {
	if h.Label == "" {
		return ""
	}
	var sb strings.Builder
	if h.PaddingLeft {
		sb.WriteByte(' ')
	}
	sb.WriteString(h.Label)
	if h.PaddingRight {
		sb.WriteByte(' ')
	}
	return sb.String()
}

// InlayHintProvider reports whether the server advertised inlayHintProvider
// during initialize.
func (c *Client) InlayHintProvider() bool {
	return c.inlayHintProv
}

// InlayHints requests inlay hints for [startLine, endLine] (0-based) in path.
func (c *Client) InlayHints(ctx context.Context, path string, startLine, endLine int) ([]InlayHint, error) {
	if startLine < 0 {
		startLine = 0
	}
	if endLine < startLine {
		endLine = startLine
	}
	raw, err := c.request(ctx, "textDocument/inlayHint", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"range": map[string]any{
			"start": Position{Line: startLine, Character: 0},
			"end":   Position{Line: endLine, Character: 0},
		},
	})
	if err != nil {
		return nil, err
	}
	return parseInlayHints(raw)
}

func parseInlayHintProvider(initResult json.RawMessage) bool {
	var init struct {
		Capabilities struct {
			InlayHintProvider json.RawMessage `json:"inlayHintProvider"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(initResult, &init) != nil {
		return false
	}
	raw := bytes.TrimSpace(init.Capabilities.InlayHintProvider)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return false
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	var obj map[string]any
	return json.Unmarshal(raw, &obj) == nil
}

func parseInlayHints(raw json.RawMessage) ([]InlayHint, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var wire []struct {
		Position     Position        `json:"position"`
		Label        json.RawMessage `json:"label"`
		Kind         int             `json:"kind"`
		PaddingLeft  bool            `json:"paddingLeft"`
		PaddingRight bool            `json:"paddingRight"`
	}
	if err := json.Unmarshal(trimmed, &wire); err != nil {
		return nil, fmt.Errorf("parse inlayHint: %w", err)
	}
	out := make([]InlayHint, 0, len(wire))
	for _, w := range wire {
		label := parseInlayHintLabel(w.Label)
		if label == "" {
			continue
		}
		out = append(out, InlayHint{
			Line:         w.Position.Line,
			Character:    w.Position.Character,
			Label:        label,
			Kind:         w.Kind,
			PaddingLeft:  w.PaddingLeft,
			PaddingRight: w.PaddingRight,
		})
	}
	return out, nil
}

func parseInlayHintLabel(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return s
	}
	var parts []struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(trimmed, &parts) == nil {
		var sb strings.Builder
		for _, p := range parts {
			sb.WriteString(p.Value)
		}
		return sb.String()
	}
	return ""
}
