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

// TargetLocation is a definition or typeDefinition result that preserves the
// full TargetRange from LocationLink when the server supplies one.
type TargetLocation struct {
	Location
	TargetRange *Range
}

// locationOrLink decodes either a Location or a LocationLink.
type locationOrLink struct {
	URI                  string `json:"uri"`
	Range                *Range `json:"range"`
	TargetURI            string `json:"targetUri"`
	TargetRange          *Range `json:"targetRange"`
	TargetSelectionRange *Range `json:"targetSelectionRange"`
}

func (l locationOrLink) location() (Location, bool) {
	switch {
	case l.TargetURI != "" && l.TargetSelectionRange != nil:
		return Location{URI: l.TargetURI, Range: *l.TargetSelectionRange}, true
	case l.TargetURI != "" && l.TargetRange != nil:
		return Location{URI: l.TargetURI, Range: *l.TargetRange}, true
	case l.URI != "" && l.Range != nil:
		return Location{URI: l.URI, Range: *l.Range}, true
	}
	return Location{}, false
}

func (l locationOrLink) targetLocation() (TargetLocation, bool) {
	loc, ok := l.location()
	if !ok {
		return TargetLocation{}, false
	}
	return TargetLocation{Location: loc, TargetRange: l.TargetRange}, true
}

func parseTargetLocations(what string, raw json.RawMessage) ([]TargetLocation, error) {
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
	var out []TargetLocation
	seen := map[Location]bool{}
	for _, it := range items {
		tl, ok := it.targetLocation()
		if !ok {
			continue
		}
		key := Location{URI: tl.URI, Range: Range{Start: tl.Range.Start}}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tl)
	}
	return out, nil
}

// parseLocations normalizes a textDocument/definition or /references result
// (null, a Location, Location[] or LocationLink[]) to locations, duplicates
// removed. what names the request in error messages.
func parseLocations(what string, raw json.RawMessage) ([]Location, error) {
	tls, err := parseTargetLocations(what, raw)
	if err != nil {
		return nil, err
	}
	if len(tls) == 0 {
		return nil, nil
	}
	out := make([]Location, len(tls))
	for i, tl := range tls {
		out[i] = tl.Location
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

// DefinitionTargets is like Definition but preserves LocationLink.TargetRange.
func (c *Client) DefinitionTargets(ctx context.Context, path string, pos Position) ([]TargetLocation, error) {
	raw, err := c.request(ctx, "textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"position":     pos,
	})
	if err != nil {
		return nil, err
	}
	return parseTargetLocations("definition", raw)
}

// TypeDefinition asks where the type of the symbol at pos in path is defined.
func (c *Client) TypeDefinition(ctx context.Context, path string, pos Position) ([]TargetLocation, error) {
	raw, err := c.request(ctx, "textDocument/typeDefinition", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"position":     pos,
	})
	if err != nil {
		return nil, err
	}
	return parseTargetLocations("typeDefinition", raw)
}
