package lsp

import (
	"encoding/json"
	"testing"
)

func TestParseInlayHintProvider(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"bool true", `{"capabilities":{"inlayHintProvider":true}}`, true},
		{"bool false", `{"capabilities":{"inlayHintProvider":false}}`, false},
		{"options obj", `{"capabilities":{"inlayHintProvider":{"resolveProvider":true}}}`, true},
		{"null", `{"capabilities":{"inlayHintProvider":null}}`, false},
		{"absent", `{"capabilities":{}}`, false},
	}
	for _, tc := range cases {
		if got := parseInlayHintProvider(json.RawMessage(tc.raw)); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestParseInlayHints(t *testing.T) {
	raw := `[
		{"position":{"line":2,"character":10},"label":": int","kind":1,"paddingLeft":false,"paddingRight":false},
		{"position":{"line":5,"character":4},"label":[{"value":"ctx"},{"value":":"}],"kind":2,"paddingRight":true}
	]`
	hints, err := parseInlayHints(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("parseInlayHints: %v", err)
	}
	if len(hints) != 2 {
		t.Fatalf("got %d hints, want 2", len(hints))
	}
	if hints[0].Line != 2 || hints[0].Character != 10 || hints[0].DisplayText() != ": int" {
		t.Fatalf("hint 0 = %+v", hints[0])
	}
	if hints[1].Line != 5 || hints[1].Character != 4 || hints[1].DisplayText() != "ctx: " {
		t.Fatalf("hint 1 = %+v, display=%q", hints[1], hints[1].DisplayText())
	}
}
