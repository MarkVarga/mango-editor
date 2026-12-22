package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// SymbolItem is a flattened symbol returned by textDocument/documentSymbol or
// workspace/symbol.
type SymbolItem struct {
	Name      string
	Detail    string
	Container string
	Kind      int
	Path      string // filesystem path (may be empty for same-file documentSymbol)
	Line      int    // 0-based
	Col       int    // 0-based UTF-16 character offset
}

// SymbolKindShort returns a short, readable badge for an LSP SymbolKind.
func SymbolKindShort(kind int) string {
	switch kind {
	case 1:
		return "file"
	case 2:
		return "mod"
	case 3:
		return "ns"
	case 4:
		return "pkg"
	case 5:
		return "class"
	case 6:
		return "method"
	case 7:
		return "prop"
	case 8:
		return "field"
	case 9:
		return "ctor"
	case 10:
		return "enum"
	case 11:
		return "iface"
	case 12:
		return "fn"
	case 13:
		return "var"
	case 14:
		return "const"
	case 15:
		return "str"
	case 16:
		return "num"
	case 17:
		return "bool"
	case 18:
		return "arr"
	case 19:
		return "obj"
	case 20:
		return "key"
	case 22:
		return "member"
	case 23:
		return "struct"
	case 24:
		return "event"
	case 25:
		return "op"
	case 26:
		return "tparam"
	default:
		return "sym"
	}
}

type rawDocSymbol struct {
	Name           string         `json:"name"`
	Detail         string         `json:"detail"`
	Kind           int            `json:"kind"`
	Range          Range          `json:"range"`
	SelectionRange Range          `json:"selectionRange"`
	Children       []rawDocSymbol `json:"children"`
	// SymbolInformation fields (flat legacy format):
	ContainerName string    `json:"containerName"`
	Location      *Location `json:"location"`
}

func flattenDocSymbols(items []rawDocSymbol, parent, defaultPath string, out *[]SymbolItem) {
	for _, s := range items {
		if s.Name == "" {
			continue
		}
		if s.Location != nil {
			p := defaultPath
			if s.Location.URI != "" {
				p = URIToPath(s.Location.URI)
			}
			*out = append(*out, SymbolItem{
				Name:      s.Name,
				Detail:    s.Detail,
				Container: s.ContainerName,
				Kind:      s.Kind,
				Path:      p,
				Line:      s.Location.Range.Start.Line,
				Col:       s.Location.Range.Start.Character,
			})
			continue
		}
		pos := s.SelectionRange.Start
		if pos.Line == 0 && pos.Character == 0 && (s.Range.Start.Line != 0 || s.Range.Start.Character != 0) {
			pos = s.Range.Start
		}
		*out = append(*out, SymbolItem{
			Name:      s.Name,
			Detail:    s.Detail,
			Container: parent,
			Kind:      s.Kind,
			Path:      defaultPath,
			Line:      pos.Line,
			Col:       pos.Character,
		})
		if len(s.Children) > 0 {
			nextParent := s.Name
			if parent != "" {
				nextParent = parent + "." + s.Name
			}
			flattenDocSymbols(s.Children, nextParent, defaultPath, out)
		}
	}
}

func parseSymbols(what string, raw json.RawMessage, defaultPath string) ([]SymbolItem, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []rawDocSymbol
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("%s result: %w", what, err)
	}
	var out []SymbolItem
	flattenDocSymbols(items, "", defaultPath, &out)
	return out, nil
}

// DocumentSymbols asks the language server for symbols in path.
func (c *Client) DocumentSymbols(ctx context.Context, path string) ([]SymbolItem, error) {
	raw, err := c.request(ctx, "textDocument/documentSymbol", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
	})
	if err != nil {
		return nil, err
	}
	return parseSymbols("documentSymbol", raw, path)
}

// WorkspaceSymbols searches symbols across the workspace matching query.
func (c *Client) WorkspaceSymbols(ctx context.Context, query string) ([]SymbolItem, error) {
	raw, err := c.request(ctx, "workspace/symbol", map[string]any{
		"query": query,
	})
	if err != nil {
		return nil, err
	}
	return parseSymbols("workspace/symbol", raw, "")
}
