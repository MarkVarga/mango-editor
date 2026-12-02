package lsp

import "context"

// References asks where the symbol at pos in path is used, its declaration
// included.
func (c *Client) References(ctx context.Context, path string, pos Position) ([]Location, error) {
	raw, err := c.request(ctx, "textDocument/references", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"position":     pos,
		"context":      map[string]any{"includeDeclaration": true},
	})
	if err != nil {
		return nil, err
	}
	return parseLocations("references", raw)
}
