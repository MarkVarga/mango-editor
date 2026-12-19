package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// HoverPart is one piece of hover content. Kind is "markdown", "plaintext" or
// "code"; Lang is set only for "code".
type HoverPart struct {
	Kind  string
	Lang  string
	Value string
}

// hoverItem decodes a MarkupContent ({kind, value}) or a MarkedString object
// ({language, value}).
type hoverItem struct {
	Kind     string `json:"kind"`
	Language string `json:"language"`
	Value    string `json:"value"`
}

func (h hoverItem) part() HoverPart {
	if h.Language != "" {
		return HoverPart{Kind: "code", Lang: h.Language, Value: h.Value}
	}
	if h.Kind == "plaintext" {
		return HoverPart{Kind: "plaintext", Value: h.Value}
	}
	return HoverPart{Kind: "markdown", Value: h.Value}
}

// parseHover normalizes a textDocument/hover result (null or a Hover whose
// contents are MarkupContent, a MarkedString or a MarkedString[]) to parts, in
// order, with whitespace-only parts dropped.
func parseHover(raw json.RawMessage) ([]HoverPart, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var h struct {
		Contents json.RawMessage `json:"contents"`
	}
	if err := json.Unmarshal(raw, &h); err != nil {
		return nil, fmt.Errorf("hover result: %w", err)
	}
	contents := bytes.TrimSpace(h.Contents)
	if len(contents) == 0 {
		return nil, nil
	}
	var items []json.RawMessage
	if contents[0] == '[' {
		if err := json.Unmarshal(contents, &items); err != nil {
			return nil, fmt.Errorf("hover contents: %w", err)
		}
	} else {
		items = []json.RawMessage{contents}
	}
	var out []HoverPart
	for _, it := range items {
		var p HoverPart
		if len(it) > 0 && it[0] == '"' {
			var s string
			if err := json.Unmarshal(it, &s); err != nil {
				return nil, fmt.Errorf("hover contents: %w", err)
			}
			p = HoverPart{Kind: "markdown", Value: s}
		} else {
			var obj hoverItem
			if err := json.Unmarshal(it, &obj); err != nil {
				return nil, fmt.Errorf("hover contents: %w", err)
			}
			p = obj.part()
		}
		if strings.TrimSpace(p.Value) == "" {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// Hover asks for the documentation of the symbol at pos in path.
func (c *Client) Hover(ctx context.Context, path string, pos Position) ([]HoverPart, error) {
	raw, err := c.request(ctx, "textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"position":     pos,
	})
	if err != nil {
		return nil, err
	}
	return parseHover(raw)
}

// HoverWithVerbosity sends textDocument/hover with an explicit verbosityLevel
// (supported by TypeScript 5.9+ / vtsls / tsserver expandable hover).
func (c *Client) HoverWithVerbosity(ctx context.Context, path string, pos Position, verbosityLevel int) ([]HoverPart, error) {
	raw, err := c.request(ctx, "textDocument/hover", map[string]any{
		"textDocument":   map[string]any{"uri": PathToURI(Canonical(path))},
		"position":       pos,
		"verbosityLevel": verbosityLevel,
	})
	if err != nil {
		return nil, err
	}
	return parseHover(raw)
}

// HoverPartsEqual reports whether two hover part slices contain the same text.
func HoverPartsEqual(a, b []HoverPart) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].Lang != b[i].Lang || strings.TrimSpace(a[i].Value) != strings.TrimSpace(b[i].Value) {
			return false
		}
	}
	return true
}
