package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Completion trigger kinds (LSP CompletionTriggerKind).
const (
	TriggerInvoked           = 1
	TriggerCharacter         = 2
	TriggerIncompleteReissue = 3
)

// CompletionItem is one suggestion, normalized from the wire shapes. Edit is
// the edit the server wants applied (nil when it gave none).
type CompletionItem struct {
	Label, Detail, SortText, FilterText, InsertText string
	Kind                                            int
	Preselect                                       bool
	Snippet                                         bool
	Edit                                            *TextEdit
	AdditionalEdits                                 []TextEdit
	Data                                            json.RawMessage

	raw json.RawMessage // the item as the server sent it, for completionItem/resolve
}

// CompletionList is a completion result; Incomplete asks for a new request as
// the word changes.
type CompletionList struct {
	Incomplete bool
	Items      []CompletionItem
}

// CompletionTrigger says why completion was requested (Kind 1, 2 or 3); Char
// is the trigger character for kind 2.
type CompletionTrigger struct {
	Kind int
	Char string
}

type editRangeJSON struct {
	Range  *Range `json:"range"`
	Insert *Range `json:"insert"`
}

// insertRange is the range of a plain range or of an {insert, replace} pair.
func (e editRangeJSON) insertRange() *Range {
	if e.Insert != nil {
		return e.Insert
	}
	return e.Range
}

type itemJSON struct {
	Label               string          `json:"label"`
	Detail              string          `json:"detail"`
	SortText            string          `json:"sortText"`
	FilterText          string          `json:"filterText"`
	InsertText          string          `json:"insertText"`
	Kind                int             `json:"kind"`
	Preselect           bool            `json:"preselect"`
	InsertTextFormat    int             `json:"insertTextFormat"`
	TextEdit            json.RawMessage `json:"textEdit"`
	TextEditText        string          `json:"textEditText"`
	AdditionalTextEdits []TextEdit      `json:"additionalTextEdits"`
	Data                json.RawMessage `json:"data"`
}

type defaultsJSON struct {
	EditRange        json.RawMessage `json:"editRange"`
	InsertTextFormat int             `json:"insertTextFormat"`
}

func isNull(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) == 0 || string(raw) == "null"
}

func (d defaultsJSON) item(raw json.RawMessage) (CompletionItem, error) {
	var j itemJSON
	if err := json.Unmarshal(raw, &j); err != nil {
		return CompletionItem{}, err
	}
	it := CompletionItem{
		Label: j.Label, Detail: j.Detail, SortText: j.SortText, FilterText: j.FilterText,
		InsertText: j.InsertText, Kind: j.Kind, Preselect: j.Preselect,
		AdditionalEdits: j.AdditionalTextEdits, Data: j.Data, raw: raw,
	}
	format := j.InsertTextFormat
	if format == 0 {
		format = d.InsertTextFormat
	}
	it.Snippet = format == 2
	switch {
	case !isNull(j.TextEdit):
		var te struct {
			editRangeJSON
			NewText string `json:"newText"`
		}
		if err := json.Unmarshal(j.TextEdit, &te); err != nil {
			return CompletionItem{}, err
		}
		if r := te.insertRange(); r != nil {
			it.Edit = &TextEdit{Range: *r, NewText: te.NewText}
		}
	case !isNull(d.EditRange):
		// itemDefaults.editRange is a plain Range or an {insert, replace} pair.
		var er struct {
			Start  *Position `json:"start"`
			End    *Position `json:"end"`
			Insert *Range    `json:"insert"`
		}
		if err := json.Unmarshal(d.EditRange, &er); err != nil {
			return CompletionItem{}, err
		}
		r := er.Insert
		if r == nil && er.Start != nil && er.End != nil {
			r = &Range{Start: *er.Start, End: *er.End}
		}
		if r != nil {
			text := j.TextEditText
			if text == "" {
				text = j.InsertText
			}
			if text == "" {
				text = j.Label
			}
			it.Edit = &TextEdit{Range: *r, NewText: text}
		}
	}
	return it, nil
}

// parseCompletion normalizes a textDocument/completion result: null, an item
// array or a CompletionList.
func parseCompletion(raw json.RawMessage) (CompletionList, error) {
	raw = bytes.TrimSpace(raw)
	if isNull(raw) {
		return CompletionList{}, nil
	}
	var rawItems []json.RawMessage
	var defaults defaultsJSON
	var out CompletionList
	switch raw[0] {
	case '[':
		if err := json.Unmarshal(raw, &rawItems); err != nil {
			return CompletionList{}, fmt.Errorf("completion result: %w", err)
		}
	case '{':
		var l struct {
			IsIncomplete bool              `json:"isIncomplete"`
			ItemDefaults defaultsJSON      `json:"itemDefaults"`
			Items        []json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(raw, &l); err != nil {
			return CompletionList{}, fmt.Errorf("completion result: %w", err)
		}
		out.Incomplete, defaults, rawItems = l.IsIncomplete, l.ItemDefaults, l.Items
	default:
		return CompletionList{}, errors.New("completion result: unexpected shape")
	}
	for _, ri := range rawItems {
		it, err := defaults.item(ri)
		if err != nil {
			continue // one bad item must not drop the list
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

// Completion asks for the completions at pos in path.
func (c *Client) Completion(ctx context.Context, path string, pos Position, trig CompletionTrigger) (CompletionList, error) {
	cctx := map[string]any{"triggerKind": trig.Kind}
	if trig.Char != "" {
		cctx["triggerCharacter"] = trig.Char
	}
	raw, err := c.request(ctx, "textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": PathToURI(Canonical(path))},
		"position":     pos,
		"context":      cctx,
	})
	if err != nil {
		return CompletionList{}, err
	}
	return parseCompletion(raw)
}

// ResolveCompletion sends it back to the server as the server sent it and
// returns the additionalTextEdits of the resolved item.
func (c *Client) ResolveCompletion(ctx context.Context, it CompletionItem) ([]TextEdit, error) {
	if len(it.raw) == 0 {
		return nil, errors.New("completion item has no server original")
	}
	raw, err := c.request(ctx, "completionItem/resolve", it.raw)
	if err != nil {
		return nil, err
	}
	if isNull(raw) {
		return nil, nil
	}
	var r struct {
		AdditionalTextEdits []TextEdit `json:"additionalTextEdits"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("completion resolve result: %w", err)
	}
	return r.AdditionalTextEdits, nil
}

// completionProvider is the completionProvider capability, parsed once from
// the initialize result.
type completionProvider struct {
	triggers []string
	resolve  bool
	ok       bool
}

func parseCompletionProvider(initResult json.RawMessage) completionProvider {
	var r struct {
		Capabilities struct {
			CompletionProvider *struct {
				TriggerCharacters []string `json:"triggerCharacters"`
				ResolveProvider   bool     `json:"resolveProvider"`
			} `json:"completionProvider"`
		} `json:"capabilities"`
	}
	if json.Unmarshal(initResult, &r) != nil || r.Capabilities.CompletionProvider == nil {
		return completionProvider{}
	}
	p := r.Capabilities.CompletionProvider
	return completionProvider{triggers: p.TriggerCharacters, resolve: p.ResolveProvider, ok: true}
}

// CompletionProvider reports the completionProvider the server advertised in
// its initialize result; ok is false when it advertised none.
func (c *Client) CompletionProvider() (triggers []string, resolve bool, ok bool) {
	return c.compProv.triggers, c.compProv.resolve, c.compProv.ok
}
