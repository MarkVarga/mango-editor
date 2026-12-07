package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

type codeActionProvider struct {
	supported bool
	resolve   bool
}

// Command is an LSP command that can be executed via workspace/executeCommand.
type Command struct {
	Title     string            `json:"title"`
	Command   string            `json:"command"`
	Arguments []json.RawMessage `json:"arguments,omitempty"`
}

// CodeAction is one quick fix, refactor, or source action returned by textDocument/codeAction.
type CodeAction struct {
	Title       string
	Kind        string
	IsPreferred bool
	Edit        *WorkspaceEdit
	Command     *Command
	Raw         json.RawMessage // original JSON object for codeAction/resolve
}

// CodeActionProvider reports whether the server advertised codeActionProvider
// and whether it also supports codeAction/resolve.
func (c *Client) CodeActionProvider() (supported, resolve bool) {
	return c.codeActionProv.supported, c.codeActionProv.resolve
}

// ApplyEdits returns a channel of WorkspaceEdits sent by the server via
// workspace/applyEdit (closed when the server exits).
func (c *Client) ApplyEdits() <-chan WorkspaceEdit { return c.applyEdits }

// CodeAction asks the server for code actions at r in path, passing any
// overlapping diagnostics from this server.
func (c *Client) CodeAction(ctx context.Context, path string, r Range, diags []Diagnostic) ([]CodeAction, error) {
	if diags == nil {
		diags = []Diagnostic{}
	}
	raw, err := c.request(ctx, "textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"range":        r,
		"context":      map[string]any{"diagnostics": diags},
	})
	if err != nil {
		return nil, err
	}
	return parseCodeActions(raw)
}

// ResolveCodeAction asks the server to resolve a lazily-computed CodeAction
// (filling in Edit or Command).
func (c *Client) ResolveCodeAction(ctx context.Context, action CodeAction) (CodeAction, error) {
	if len(action.Raw) == 0 {
		return action, nil
	}
	raw, err := c.request(ctx, "codeAction/resolve", action.Raw)
	if err != nil {
		return CodeAction{}, err
	}
	return parseOneCodeAction(raw)
}

// ExecuteCommand runs an LSP command on the server via workspace/executeCommand.
func (c *Client) ExecuteCommand(ctx context.Context, cmd Command) error {
	params := map[string]any{"command": cmd.Command}
	if len(cmd.Arguments) > 0 {
		params["arguments"] = cmd.Arguments
	}
	_, err := c.request(ctx, "workspace/executeCommand", params)
	return err
}

func parseCodeActionProvider(initResult json.RawMessage) codeActionProvider {
	var env struct {
		Capabilities struct {
			CodeActionProvider json.RawMessage `json:"codeActionProvider"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(initResult, &env) != nil {
		return codeActionProvider{}
	}
	raw := bytes.TrimSpace(env.Capabilities.CodeActionProvider)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return codeActionProvider{}
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return codeActionProvider{supported: b}
	}
	var opts struct {
		ResolveProvider bool `json:"resolveProvider"`
	}
	if json.Unmarshal(raw, &opts) == nil {
		return codeActionProvider{supported: true, resolve: opts.ResolveProvider}
	}
	return codeActionProvider{}
}

func parseCodeActions(raw json.RawMessage) ([]CodeAction, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("codeAction: %w", err)
	}
	out := make([]CodeAction, 0, len(items))
	for _, item := range items {
		act, err := parseOneCodeAction(item)
		if err != nil {
			continue
		}
		if act.Title != "" {
			out = append(out, act)
		}
	}
	return out, nil
}

func parseOneCodeAction(raw json.RawMessage) (CodeAction, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return CodeAction{}, nil
	}
	var env struct {
		Title       string            `json:"title"`
		Kind        string            `json:"kind"`
		IsPreferred bool              `json:"isPreferred"`
		Disabled    json.RawMessage   `json:"disabled"`
		Edit        json.RawMessage   `json:"edit"`
		Command     json.RawMessage   `json:"command"`
		Arguments   []json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return CodeAction{}, fmt.Errorf("codeAction item: %w", err)
	}
	if len(bytes.TrimSpace(env.Disabled)) > 0 && !bytes.Equal(bytes.TrimSpace(env.Disabled), []byte("null")) {
		return CodeAction{}, nil // disabled actions are not offered
	}
	act := CodeAction{
		Title:       env.Title,
		Kind:        env.Kind,
		IsPreferred: env.IsPreferred,
		Raw:         append(json.RawMessage(nil), raw...),
	}
	if editRaw := bytes.TrimSpace(env.Edit); len(editRaw) > 0 && !bytes.Equal(editRaw, []byte("null")) {
		we, err := parseWorkspaceEdit(editRaw)
		if err != nil {
			return CodeAction{}, err
		}
		if len(we.Changes) > 0 {
			act.Edit = &we
		}
	}
	if cmdRaw := bytes.TrimSpace(env.Command); len(cmdRaw) > 0 && !bytes.Equal(cmdRaw, []byte("null")) {
		// Bare Command has "command": "string"; CodeAction has "command": {title, command, arguments}.
		var cmdStr string
		if json.Unmarshal(cmdRaw, &cmdStr) == nil {
			act.Command = &Command{
				Title:     env.Title,
				Command:   cmdStr,
				Arguments: env.Arguments,
			}
			act.Raw = nil // bare Commands cannot be sent to codeAction/resolve
		} else {
			var cmd Command
			if json.Unmarshal(cmdRaw, &cmd) == nil && cmd.Command != "" {
				act.Command = &cmd
			}
		}
	}
	return act, nil
}
