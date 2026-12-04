package lsp

import (
	"encoding/json"
	"testing"
)

func TestParseDocumentFormattingProvider(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"missing", `{"capabilities":{}}`, false},
		{"null", `{"capabilities":{"documentFormattingProvider":null}}`, false},
		{"false", `{"capabilities":{"documentFormattingProvider":false}}`, false},
		{"true", `{"capabilities":{"documentFormattingProvider":true}}`, true},
		{"object", `{"capabilities":{"documentFormattingProvider":{"workDoneProgress":true}}}`, true},
	}
	for _, tc := range cases {
		if got := parseDocumentFormattingProvider(json.RawMessage(tc.raw)); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestParseFormatEdits(t *testing.T) {
	edits, err := parseFormatEdits(json.RawMessage(`null`))
	if err != nil || len(edits) != 0 {
		t.Fatalf("null: edits=%v err=%v", edits, err)
	}
	raw := `[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":3}},"newText":"fmt"}]`
	edits, err = parseFormatEdits(json.RawMessage(raw))
	if err != nil || len(edits) != 1 || edits[0].NewText != "fmt" {
		t.Fatalf("edits=%+v err=%v", edits, err)
	}
}
