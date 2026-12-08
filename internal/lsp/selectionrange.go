package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// SelectionRange is one node in the nested AST chain returned by
// textDocument/selectionRange (innermost node first, walking up via Parent).
type SelectionRange struct {
	Range  Range           `json:"range"`
	Parent *SelectionRange `json:"parent,omitempty"`
}

// SelectionRangeProvider reports whether the server advertised
// selectionRangeProvider during initialize.
func (c *Client) SelectionRangeProvider() bool {
	return c.selectionRangeProv
}

// SelectionRanges requests the nested syntax-tree selection range chain at pos
// in path, flattened from innermost to outermost (deduplicated).
func (c *Client) SelectionRanges(ctx context.Context, path string, pos Position) ([]Range, error) {
	raw, err := c.request(ctx, "textDocument/selectionRange", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"positions":    []Position{pos},
	})
	if err != nil {
		return nil, err
	}
	return parseSelectionRanges(raw)
}

func parseSelectionRangeProvider(initResult json.RawMessage) bool {
	var init struct {
		Capabilities struct {
			SelectionRangeProvider json.RawMessage `json:"selectionRangeProvider"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(initResult, &init) != nil {
		return false
	}
	raw := bytes.TrimSpace(init.Capabilities.SelectionRangeProvider)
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

func parseSelectionRanges(raw json.RawMessage) ([]Range, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var items []*SelectionRange
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, fmt.Errorf("parse selectionRange: %w", err)
	}
	if len(items) == 0 || items[0] == nil {
		return nil, nil
	}
	var out []Range
	seen := make(map[Range]struct{})
	for cur := items[0]; cur != nil; cur = cur.Parent {
		if _, dup := seen[cur.Range]; dup {
			continue
		}
		seen[cur.Range] = struct{}{}
		out = append(out, cur.Range)
	}
	return out, nil
}
