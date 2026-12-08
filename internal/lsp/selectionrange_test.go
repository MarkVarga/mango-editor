package lsp

import (
	"encoding/json"
	"testing"
)

func TestParseSelectionRangeProvider(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"bool true", `{"capabilities":{"selectionRangeProvider":true}}`, true},
		{"bool false", `{"capabilities":{"selectionRangeProvider":false}}`, false},
		{"options obj", `{"capabilities":{"selectionRangeProvider":{"workDoneProgress":true}}}`, true},
		{"missing", `{"capabilities":{}}`, false},
		{"null", `{"capabilities":{"selectionRangeProvider":null}}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseSelectionRangeProvider(json.RawMessage(tc.raw)); got != tc.want {
				t.Fatalf("parseSelectionRangeProvider(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestParseSelectionRanges(t *testing.T) {
	raw := `[
		{
			"range": {"start":{"line":2,"character":4},"end":{"line":2,"character":8}},
			"parent": {
				"range": {"start":{"line":2,"character":4},"end":{"line":2,"character":8}},
				"parent": {
					"range": {"start":{"line":2,"character":0},"end":{"line":2,"character":15}},
					"parent": {
						"range": {"start":{"line":0,"character":0},"end":{"line":5,"character":1}}
					}
				}
			}
		}
	]`
	got, err := parseSelectionRanges(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("parseSelectionRanges: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 deduplicated ranges, got %d: %+v", len(got), got)
	}
	if got[0].Start.Line != 2 || got[0].Start.Character != 4 || got[0].End.Character != 8 {
		t.Fatalf("unexpected innermost range: %+v", got[0])
	}
	if got[2].Start.Line != 0 || got[2].End.Line != 5 {
		t.Fatalf("unexpected outermost range: %+v", got[2])
	}
}
