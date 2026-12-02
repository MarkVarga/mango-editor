package lsp

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseCompletionShapes(t *testing.T) {
	r := func(l, c, l2, c2 int) Range {
		return Range{Start: Position{Line: l, Character: c}, End: Position{Line: l2, Character: c2}}
	}
	cases := []struct {
		name, raw string
		want      CompletionList
		err       bool
	}{
		{"null", `null`, CompletionList{}, false},
		{"empty", ``, CompletionList{}, false},
		{"array", `[{"label":"A","kind":3,"detail":"d","sortText":"1","filterText":"a","insertText":"A()","preselect":true}]`,
			CompletionList{Items: []CompletionItem{{Label: "A", Kind: 3, Detail: "d", SortText: "1", FilterText: "a", InsertText: "A()", Preselect: true}}}, false},
		{"list", `{"isIncomplete":false,"items":[{"label":"A"},{"label":"B"}]}`,
			CompletionList{Items: []CompletionItem{{Label: "A"}, {Label: "B"}}}, false},
		{"incomplete", `{"isIncomplete":true,"items":[]}`, CompletionList{Incomplete: true}, false},
		{"missing kind", `[{"label":"A"}]`, CompletionList{Items: []CompletionItem{{Label: "A", Kind: 0}}}, false},
		{"snippet format", `[{"label":"A","insertTextFormat":2},{"label":"B","insertTextFormat":1}]`,
			CompletionList{Items: []CompletionItem{{Label: "A", Snippet: true}, {Label: "B"}}}, false},
		{"textEdit", `[{"label":"A","textEdit":{"range":{"start":{"line":1,"character":2},"end":{"line":1,"character":4}},"newText":"Abc"}}]`,
			CompletionList{Items: []CompletionItem{{Label: "A", Edit: &TextEdit{Range: r(1, 2, 1, 4), NewText: "Abc"}}}}, false},
		{"InsertReplaceEdit uses insert", `[{"label":"A","textEdit":{"insert":{"start":{"line":1,"character":2},"end":{"line":1,"character":4}},"replace":{"start":{"line":1,"character":2},"end":{"line":1,"character":9}},"newText":"Abc"}}]`,
			CompletionList{Items: []CompletionItem{{Label: "A", Edit: &TextEdit{Range: r(1, 2, 1, 4), NewText: "Abc"}}}}, false},
		{"additionalTextEdits and data", `[{"label":"A","data":{"k":1},"additionalTextEdits":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"x\n"}]}]`,
			CompletionList{Items: []CompletionItem{{Label: "A", Data: json.RawMessage(`{"k":1}`),
				AdditionalEdits: []TextEdit{{Range: r(0, 0, 0, 0), NewText: "x\n"}}}}}, false},
		{"itemDefaults range and format", `{"itemDefaults":{"editRange":{"start":{"line":2,"character":1},"end":{"line":2,"character":3}},"insertTextFormat":2},"items":[{"label":"A"},{"label":"B","insertText":"Bee","insertTextFormat":1}]}`,
			CompletionList{Items: []CompletionItem{
				{Label: "A", Snippet: true, Edit: &TextEdit{Range: r(2, 1, 2, 3), NewText: "A"}},
				{Label: "B", InsertText: "Bee", Edit: &TextEdit{Range: r(2, 1, 2, 3), NewText: "Bee"}},
			}}, false},
		{"itemDefaults insert/replace range and textEditText", `{"itemDefaults":{"editRange":{"insert":{"start":{"line":2,"character":1},"end":{"line":2,"character":3}},"replace":{"start":{"line":2,"character":1},"end":{"line":2,"character":8}}}},"items":[{"label":"A","insertText":"ins","textEditText":"tet"}]}`,
			CompletionList{Items: []CompletionItem{
				{Label: "A", InsertText: "ins", Edit: &TextEdit{Range: r(2, 1, 2, 3), NewText: "tet"}},
			}}, false},
		{"own textEdit beats default", `{"itemDefaults":{"editRange":{"start":{"line":9,"character":9},"end":{"line":9,"character":9}}},"items":[{"label":"A","textEdit":{"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":1}},"newText":"Z"}}]}`,
			CompletionList{Items: []CompletionItem{{Label: "A", Edit: &TextEdit{Range: r(1, 0, 1, 1), NewText: "Z"}}}}, false},
		{"garbage", `{bad`, CompletionList{}, true},
		{"scalar", `5`, CompletionList{}, true},
		{"bad item skipped", `[{"label":5},{"label":"B"}]`, CompletionList{Items: []CompletionItem{{Label: "B"}}}, false},
		{"all items bad", `{"items":[{"label":5}]}`, CompletionList{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseCompletion(json.RawMessage(c.raw))
			if (err != nil) != c.err {
				t.Fatalf("err = %v, want error %v", err, c.err)
			}
			if c.err {
				return
			}
			for i := range got.Items {
				if len(got.Items[i].raw) == 0 {
					t.Fatalf("item %d lost its raw JSON", i)
				}
				got.Items[i].raw = nil
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}
