package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// FormattingOptions carries the indentation preferences for
// textDocument/formatting.
type FormattingOptions struct {
	TabSize      int  `json:"tabSize"`
	InsertSpaces bool `json:"insertSpaces"`
}

// DocumentFormattingProvider reports whether the server advertised
// documentFormattingProvider during initialize.
func (c *Client) DocumentFormattingProvider() bool {
	return c.formatProv
}

// Format requests whole-document formatting edits for path.
func (c *Client) Format(ctx context.Context, path string, opts FormattingOptions) ([]TextEdit, error) {
	raw, err := c.request(ctx, "textDocument/formatting", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"options":      opts,
	})
	if err != nil {
		return nil, err
	}
	return parseFormatEdits(raw)
}

func parseDocumentFormattingProvider(initResult json.RawMessage) bool {
	var init struct {
		Capabilities struct {
			DocumentFormattingProvider json.RawMessage `json:"documentFormattingProvider"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(initResult, &init) != nil {
		return false
	}
	raw := bytes.TrimSpace(init.Capabilities.DocumentFormattingProvider)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return false
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	// Object form (DocumentFormattingOptions) means supported.
	var obj map[string]any
	return json.Unmarshal(raw, &obj) == nil
}

func parseFormatEdits(raw json.RawMessage) ([]TextEdit, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var edits []TextEdit
	if err := json.Unmarshal(trimmed, &edits); err != nil {
		return nil, fmt.Errorf("parse formatting edits: %w", err)
	}
	return edits, nil
}
