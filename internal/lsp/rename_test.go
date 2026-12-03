package lsp

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseRenameProvider(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		supported bool
		prepare   bool
	}{
		{"missing", `{"capabilities":{}}`, false, false},
		{"null", `{"capabilities":{"renameProvider":null}}`, false, false},
		{"false", `{"capabilities":{"renameProvider":false}}`, false, false},
		{"true", `{"capabilities":{"renameProvider":true}}`, true, false},
		{"obj false", `{"capabilities":{"renameProvider":{"prepareProvider":false}}}`, true, false},
		{"obj true", `{"capabilities":{"renameProvider":{"prepareProvider":true}}}`, true, true},
		{"empty obj", `{"capabilities":{"renameProvider":{}}}`, true, false},
	}
	for _, tc := range cases {
		got := parseRenameProvider(json.RawMessage(tc.raw))
		if got.supported != tc.supported || got.prepare != tc.prepare {
			t.Errorf("%s: got %+v, want supported=%v prepare=%v", tc.name, got, tc.supported, tc.prepare)
		}
	}
}

func TestParsePrepareRename(t *testing.T) {
	r := Range{Start: Position{Line: 1, Character: 2}, End: Position{Line: 1, Character: 5}}
	cases := []struct {
		name string
		raw  string
		want *PrepareRenameResult
		err  bool
	}{
		{"null", `null`, nil, false},
		{"empty", ``, nil, false},
		{"range and placeholder", `{"range":{"start":{"line":1,"character":2},"end":{"line":1,"character":5}},"placeholder":"foo"}`,
			&PrepareRenameResult{Range: r, Placeholder: "foo", HasRange: true}, false},
		{"bare range", `{"start":{"line":1,"character":2},"end":{"line":1,"character":5}}`,
			&PrepareRenameResult{Range: r, HasRange: true}, false},
		{"default behavior", `{"defaultBehavior":true}`,
			&PrepareRenameResult{HasRange: false}, false},
		{"empty object", `{}`, nil, true},
		{"garbage", `"nope"`, nil, true},
	}
	for _, tc := range cases {
		got, err := parsePrepareRename(json.RawMessage(tc.raw))
		if (err != nil) != tc.err {
			t.Errorf("%s: err = %v", tc.name, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestParseWorkspaceEdit(t *testing.T) {
	e1 := TextEdit{Range: Range{Start: Position{0, 0}, End: Position{0, 3}}, NewText: "bar"}
	e2 := TextEdit{Range: Range{Start: Position{1, 4}, End: Position{1, 7}}, NewText: "bar"}
	cases := []struct {
		name string
		raw  string
		want WorkspaceEdit
		err  bool
	}{
		{"null", `null`, WorkspaceEdit{}, false},
		{"empty", `{}`, WorkspaceEdit{}, false},
		{"changes", `{"changes":{"file:///a.go":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":3}},"newText":"bar"}]}}`,
			WorkspaceEdit{Changes: map[string][]TextEdit{"file:///a.go": {e1}}}, false},
		{"documentChanges", `{"documentChanges":[{"textDocument":{"uri":"file:///a.go","version":1},"edits":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":3}},"newText":"bar"}]},{"textDocument":{"uri":"file:///a.go","version":1},"edits":[{"range":{"start":{"line":1,"character":4},"end":{"line":1,"character":7}},"newText":"bar"}]}]}`,
			WorkspaceEdit{Changes: map[string][]TextEdit{"file:///a.go": {e1, e2}}}, false},
		{"resource op rejected", `{"documentChanges":[{"kind":"rename","oldUri":"file:///a.go","newUri":"file:///b.go"}]}`,
			WorkspaceEdit{}, true},
		{"garbage", `123`, WorkspaceEdit{}, true},
	}
	for _, tc := range cases {
		got, err := parseWorkspaceEdit(json.RawMessage(tc.raw))
		if (err != nil) != tc.err {
			t.Errorf("%s: err = %v", tc.name, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
