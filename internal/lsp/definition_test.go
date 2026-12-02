package lsp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestParseDefinitionShapes(t *testing.T) {
	loc := func(uri string, line, char int) Location {
		return Location{URI: uri, Range: Range{Start: Position{line, char}, End: Position{line, char + 1}}}
	}
	cases := []struct {
		name, raw string
		want      []Location
		err       bool
	}{
		{"null", `null`, nil, false},
		{"empty", `[]`, nil, false},
		{"object", `{"uri":"file:///a.go","range":{"start":{"line":1,"character":2},"end":{"line":1,"character":3}}}`,
			[]Location{loc("file:///a.go", 1, 2)}, false},
		{"array", `[{"uri":"file:///a.go","range":{"start":{"line":1,"character":2},"end":{"line":1,"character":3}}},
			{"uri":"file:///b.go","range":{"start":{"line":4,"character":0},"end":{"line":4,"character":1}}}]`,
			[]Location{loc("file:///a.go", 1, 2), loc("file:///b.go", 4, 0)}, false},
		{"links", `[{"targetUri":"file:///b.go","targetRange":{"start":{"line":0,"character":0},"end":{"line":9,"character":0}},
			"targetSelectionRange":{"start":{"line":3,"character":5},"end":{"line":3,"character":6}}}]`,
			[]Location{loc("file:///b.go", 3, 5)}, false},
		{"duplicates", `[{"uri":"file:///a.go","range":{"start":{"line":1,"character":2},"end":{"line":1,"character":3}}},
			{"uri":"file:///a.go","range":{"start":{"line":1,"character":2},"end":{"line":1,"character":3}}}]`,
			[]Location{loc("file:///a.go", 1, 2)}, false},
		{"garbage", `"nope"`, nil, true},
	}
	for _, c := range cases {
		got, err := parseLocations("definition", json.RawMessage(c.raw))
		if (err != nil) != c.err {
			t.Errorf("%s: err = %v", c.name, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestParseLocationsErrorNamesTheRequest(t *testing.T) {
	_, err := parseLocations("references", json.RawMessage(`"nope"`))
	if err == nil || !strings.HasPrefix(err.Error(), "references result:") {
		t.Fatalf("err = %v", err)
	}
}
