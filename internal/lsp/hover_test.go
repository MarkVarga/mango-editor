package lsp

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseHoverShapes(t *testing.T) {
	cases := []struct {
		name, raw string
		want      []HoverPart
		err       bool
	}{
		{"null", `null`, nil, false},
		{"empty", ``, nil, false},
		{"markup markdown", `{"contents":{"kind":"markdown","value":"**hi**"}}`,
			[]HoverPart{{Kind: "markdown", Value: "**hi**"}}, false},
		{"markup plaintext", `{"contents":{"kind":"plaintext","value":"hi"}}`,
			[]HoverPart{{Kind: "plaintext", Value: "hi"}}, false},
		{"marked string", `{"contents":"some *doc*"}`,
			[]HoverPart{{Kind: "markdown", Value: "some *doc*"}}, false},
		{"marked code", `{"contents":{"language":"go","value":"var x int"}}`,
			[]HoverPart{{Kind: "code", Lang: "go", Value: "var x int"}}, false},
		{"marked list", `{"contents":[{"language":"go","value":"var x int"},"doc"]}`,
			[]HoverPart{{Kind: "code", Lang: "go", Value: "var x int"}, {Kind: "markdown", Value: "doc"}}, false},
		{"blank dropped", `{"contents":{"kind":"markdown","value":"  \n"}}`, nil, false},
		{"blank in list dropped", `{"contents":["  ","doc",{"language":"go","value":"\t"}]}`,
			[]HoverPart{{Kind: "markdown", Value: "doc"}}, false},
		{"missing contents", `{}`, nil, false},
		{"null contents", `{"contents":null}`, nil, false},
		{"garbage", `"nope"`, nil, true},
		{"garbage contents", `{"contents":5}`, nil, true},
	}
	for _, c := range cases {
		got, err := parseHover(json.RawMessage(c.raw))
		if (err != nil) != c.err {
			t.Errorf("%s: err = %v", c.name, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}
