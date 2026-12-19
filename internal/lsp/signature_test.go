package lsp

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseSignatureHelpProvider(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		ok         bool
		triggers   []string
		retriggers []string
	}{
		{"missing", `{"capabilities":{}}`, false, nil, nil},
		{"null", `{"capabilities":{"signatureHelpProvider":null}}`, false, nil, nil},
		{"empty", `{"capabilities":{"signatureHelpProvider":{}}}`, true, nil, nil},
		{"triggers", `{"capabilities":{"signatureHelpProvider":{"triggerCharacters":["(",","],"retriggerCharacters":[","]}}}`,
			true, []string{"(", ","}, []string{","}},
	}
	for _, tc := range cases {
		got := parseSignatureHelpProvider(json.RawMessage(tc.raw))
		if got.supported != tc.ok || !reflect.DeepEqual(got.triggerCharacters, tc.triggers) || !reflect.DeepEqual(got.retriggerCharacters, tc.retriggers) {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}

func TestParseSignatureHelp(t *testing.T) {
	p1 := 1
	cases := []struct {
		name string
		raw  string
		want SignatureHelp
		err  bool
	}{
		{"null", `null`, SignatureHelp{}, false},
		{"empty", `{"signatures":[]}`, SignatureHelp{}, false},
		{"string params and markup doc", `{
			"activeSignature": 0,
			"activeParameter": 1,
			"signatures": [{
				"label": "f(a int, b int)",
				"documentation": {"kind": "plaintext", "value": "does f"},
				"parameters": [{"label": "a int", "documentation": "first arg"}, {"label": "b int"}]
			}]
		}`, SignatureHelp{
			ActiveSignature: 0,
			ActiveParameter: 1,
			Signatures: []SignatureInfo{{
				Label:         "f(a int, b int)",
				Documentation: "does f",
				Parameters:    []ParameterInfo{{Label: "a int", Documentation: "first arg"}, {Label: "b int"}},
			}},
		}, false},
		{"offset params and per-sig activeParameter", `{
			"activeSignature": 5,
			"activeParameter": 0,
			"signatures": [{
				"label": "g(x, y)",
				"documentation": "plain doc",
				"activeParameter": 1,
				"parameters": [{"label": [2, 3]}, {"label": [5, 6]}]
			}]
		}`, SignatureHelp{
			ActiveSignature: 0, // clamped
			ActiveParameter: 0,
			Signatures: []SignatureInfo{{
				Label:           "g(x, y)",
				Documentation:   "plain doc",
				ActiveParameter: &p1,
				Parameters:      []ParameterInfo{{Start: 2, End: 3, HasOffsets: true}, {Start: 5, End: 6, HasOffsets: true}},
			}},
		}, false},
		{"garbage", `123`, SignatureHelp{}, true},
	}
	for _, tc := range cases {
		got, err := parseSignatureHelp(json.RawMessage(tc.raw))
		if (err != nil) != tc.err {
			t.Errorf("%s: err = %v", tc.name, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
