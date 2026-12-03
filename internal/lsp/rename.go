package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

type renameProvider struct {
	supported bool
	prepare   bool
}

// PrepareRenameResult is the server's answer to textDocument/prepareRename.
type PrepareRenameResult struct {
	Range       Range
	Placeholder string
	HasRange    bool
}

// WorkspaceEdit is the normalized set of text edits returned by textDocument/rename.
// Changes maps document URI to its text edits.
type WorkspaceEdit struct {
	Changes map[string][]TextEdit
}

// RenameProvider reports whether the server advertised renameProvider and
// whether it also supports textDocument/prepareRename.
func (c *Client) RenameProvider() (supported, prepare bool) {
	return c.renameProv.supported, c.renameProv.prepare
}

// PrepareRename asks whether the symbol at pos in path can be renamed, and if
// so its range and placeholder text. A nil result with nil error means the
// server declined to rename at pos.
func (c *Client) PrepareRename(ctx context.Context, path string, pos Position) (*PrepareRenameResult, error) {
	raw, err := c.request(ctx, "textDocument/prepareRename", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"position":     pos,
	})
	if err != nil {
		return nil, err
	}
	return parsePrepareRename(raw)
}

// Rename asks the server for the workspace edits to rename the symbol at pos
// in path to newName.
func (c *Client) Rename(ctx context.Context, path string, pos Position, newName string) (WorkspaceEdit, error) {
	raw, err := c.request(ctx, "textDocument/rename", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"position":     pos,
		"newName":      newName,
	})
	if err != nil {
		return WorkspaceEdit{}, err
	}
	return parseWorkspaceEdit(raw)
}

func parseRenameProvider(initResult json.RawMessage) renameProvider {
	var env struct {
		Capabilities struct {
			RenameProvider json.RawMessage `json:"renameProvider"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(initResult, &env) != nil {
		return renameProvider{}
	}
	raw := bytes.TrimSpace(env.Capabilities.RenameProvider)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return renameProvider{}
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return renameProvider{supported: b}
	}
	var opts struct {
		PrepareProvider bool `json:"prepareProvider"`
	}
	if json.Unmarshal(raw, &opts) == nil {
		return renameProvider{supported: true, prepare: opts.PrepareProvider}
	}
	return renameProvider{}
}

func parsePrepareRename(raw json.RawMessage) (*PrepareRenameResult, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	var env struct {
		Range           *Range    `json:"range"`
		Placeholder     string    `json:"placeholder"`
		DefaultBehavior bool      `json:"defaultBehavior"`
		Start           *Position `json:"start"`
		End             *Position `json:"end"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("prepareRename: %w", err)
	}
	switch {
	case env.Range != nil:
		return &PrepareRenameResult{Range: *env.Range, Placeholder: env.Placeholder, HasRange: true}, nil
	case env.Start != nil && env.End != nil:
		return &PrepareRenameResult{Range: Range{Start: *env.Start, End: *env.End}, HasRange: true}, nil
	case env.DefaultBehavior:
		return &PrepareRenameResult{HasRange: false}, nil
	default:
		return nil, fmt.Errorf("prepareRename: unexpected result")
	}
}

func parseWorkspaceEdit(raw json.RawMessage) (WorkspaceEdit, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return WorkspaceEdit{}, nil
	}
	var env struct {
		Changes         map[string][]TextEdit `json:"changes"`
		DocumentChanges []json.RawMessage     `json:"documentChanges"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return WorkspaceEdit{}, fmt.Errorf("rename: %w", err)
	}
	if len(env.DocumentChanges) > 0 {
		changes := map[string][]TextEdit{}
		for _, item := range env.DocumentChanges {
			var dc struct {
				Kind         string `json:"kind"`
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
				Edits []TextEdit `json:"edits"`
			}
			if err := json.Unmarshal(item, &dc); err != nil {
				return WorkspaceEdit{}, fmt.Errorf("rename documentChanges: %w", err)
			}
			if dc.Kind != "" {
				return WorkspaceEdit{}, fmt.Errorf("unsupported workspace edit operation %q", dc.Kind)
			}
			if dc.TextDocument.URI != "" && len(dc.Edits) > 0 {
				changes[dc.TextDocument.URI] = append(changes[dc.TextDocument.URI], dc.Edits...)
			}
		}
		return WorkspaceEdit{Changes: changes}, nil
	}
	if len(env.Changes) > 0 {
		changes := make(map[string][]TextEdit, len(env.Changes))
		for uri, edits := range env.Changes {
			if len(edits) > 0 {
				changes[uri] = edits
			}
		}
		return WorkspaceEdit{Changes: changes}, nil
	}
	return WorkspaceEdit{}, nil
}
