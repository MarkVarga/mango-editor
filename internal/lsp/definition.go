package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// Location is a range in a document.
type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

// locationOrLink decodes either a Location or a LocationLink.
type locationOrLink struct {
	URI                  string `json:"uri"`
	Range                *Range `json:"range"`
	TargetURI            string `json:"targetUri"`
	TargetSelectionRange *Range `json:"targetSelectionRange"`
}

func (l locationOrLink) location() (Location, bool) {
	switch {
	case l.TargetURI != "" && l.TargetSelectionRange != nil:
		return Location{URI: l.TargetURI, Range: *l.TargetSelectionRange}, true
	case l.URI != "" && l.Range != nil:
		return Location{URI: l.URI, Range: *l.Range}, true
	}
	return Location{}, false
}

// parseLocations normalizes a textDocument/definition or /references result
// (null, a Location, Location[] or LocationLink[]) to locations, duplicates
// removed. what names the request in error messages.
func parseLocations(what string, raw json.RawMessage) ([]Location, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []locationOrLink
	if raw[0] == '{' {
		var one locationOrLink
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, fmt.Errorf("%s result: %w", what, err)
		}
		items = []locationOrLink{one}
	} else if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("%s result: %w", what, err)
	}
	var out []Location
	seen := map[Location]bool{}
	for _, it := range items {
		l, ok := it.location()
		if !ok {
			continue
		}
		key := Location{URI: l.URI, Range: Range{Start: l.Range.Start}}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, l)
	}
	return out, nil
}

// Definition asks where the symbol at pos in path is defined.
func (c *Client) Definition(ctx context.Context, path string, pos Position) ([]Location, error) {
	raw, err := c.request(ctx, "textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"position":     pos,
	})
	if err != nil {
		return nil, err
	}
	return parseLocations("definition", raw)
}
