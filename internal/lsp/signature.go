package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// SignatureHelpTriggerKind values from LSP 3.16+.
const (
	SigTriggerInvoked       = 1
	SigTriggerChar          = 2
	SigTriggerContentChange = 3
)

type signatureHelpProvider struct {
	supported           bool
	triggerCharacters   []string
	retriggerCharacters []string
}

// SignatureHelpContext describes why textDocument/signatureHelp was sent.
type SignatureHelpContext struct {
	TriggerKind      int
	TriggerCharacter string
	IsRetrigger      bool
}

// ParameterInfo is one parameter of a SignatureInfo.
type ParameterInfo struct {
	Label         string // non-empty when the server sent a string label
	Documentation string // optional parameter-specific documentation
	Start, End    int    // UTF-16 offsets into SignatureInfo.Label when HasOffsets is true
	HasOffsets    bool
}

// SignatureInfo is one function overload returned by textDocument/signatureHelp.
type SignatureInfo struct {
	Label           string
	Documentation   string
	Parameters      []ParameterInfo
	ActiveParameter *int
}

// SignatureHelp is the server's answer to textDocument/signatureHelp.
type SignatureHelp struct {
	Signatures      []SignatureInfo
	ActiveSignature int
	ActiveParameter int
}

// SignatureHelpProvider reports the server's trigger/retrigger characters and
// whether it advertised signatureHelpProvider.
func (c *Client) SignatureHelpProvider() (triggers, retriggers []string, ok bool) {
	return c.sigProv.triggerCharacters, c.sigProv.retriggerCharacters, c.sigProv.supported
}

// SignatureHelp asks the server for call signature help at pos in path.
func (c *Client) SignatureHelp(ctx context.Context, path string, pos Position, trig SignatureHelpContext) (SignatureHelp, error) {
	ctxMap := map[string]any{
		"triggerKind": trig.TriggerKind,
		"isRetrigger": trig.IsRetrigger,
	}
	if trig.TriggerCharacter != "" {
		ctxMap["triggerCharacter"] = trig.TriggerCharacter
	}
	raw, err := c.request(ctx, "textDocument/signatureHelp", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"position":     pos,
		"context":      ctxMap,
	})
	if err != nil {
		return SignatureHelp{}, err
	}
	return parseSignatureHelp(raw)
}

func parseSignatureHelpProvider(initResult json.RawMessage) signatureHelpProvider {
	var env struct {
		Capabilities struct {
			SignatureHelpProvider json.RawMessage `json:"signatureHelpProvider"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(initResult, &env) != nil {
		return signatureHelpProvider{}
	}
	raw := bytes.TrimSpace(env.Capabilities.SignatureHelpProvider)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return signatureHelpProvider{}
	}
	var opts struct {
		TriggerCharacters   []string `json:"triggerCharacters"`
		RetriggerCharacters []string `json:"retriggerCharacters"`
	}
	if json.Unmarshal(raw, &opts) != nil {
		return signatureHelpProvider{}
	}
	return signatureHelpProvider{
		supported:           true,
		triggerCharacters:   opts.TriggerCharacters,
		retriggerCharacters: opts.RetriggerCharacters,
	}
}

func parseSignatureHelp(raw json.RawMessage) (SignatureHelp, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return SignatureHelp{}, nil
	}
	var env struct {
		Signatures []struct {
			Label         string          `json:"label"`
			Documentation json.RawMessage `json:"documentation"`
			Parameters    []struct {
				Label         json.RawMessage `json:"label"`
				Documentation json.RawMessage `json:"documentation"`
			} `json:"parameters"`
			ActiveParameter *int `json:"activeParameter"`
		} `json:"signatures"`
		ActiveSignature int `json:"activeSignature"`
		ActiveParameter int `json:"activeParameter"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return SignatureHelp{}, fmt.Errorf("signatureHelp: %w", err)
	}
	out := SignatureHelp{
		ActiveSignature: max(0, env.ActiveSignature),
		ActiveParameter: max(0, env.ActiveParameter),
	}
	for _, s := range env.Signatures {
		if s.Label == "" {
			continue
		}
		info := SignatureInfo{
			Label:           s.Label,
			Documentation:   parseDoc(s.Documentation),
			ActiveParameter: s.ActiveParameter,
		}
		for _, p := range s.Parameters {
			pi := parseParamInfo(p.Label)
			pi.Documentation = parseDoc(p.Documentation)
			info.Parameters = append(info.Parameters, pi)
		}
		out.Signatures = append(out.Signatures, info)
	}
	if len(out.Signatures) > 0 && out.ActiveSignature >= len(out.Signatures) {
		out.ActiveSignature = 0
	}
	return out, nil
}

func parseParamInfo(raw json.RawMessage) ParameterInfo {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return ParameterInfo{}
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return ParameterInfo{Label: s}
	}
	var pair [2]int
	if json.Unmarshal(raw, &pair) == nil {
		return ParameterInfo{Start: pair[0], End: pair[1], HasOffsets: true}
	}
	return ParameterInfo{}
}

func parseDoc(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var mc struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &mc) == nil {
		return mc.Value
	}
	return ""
}
