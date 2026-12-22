package lsp

import (
	"encoding/json"
	"testing"
)

func TestParseSymbolsHierarchicalAndFlat(t *testing.T) {
	hier := json.RawMessage(`[
		{
			"name": "Server",
			"kind": 23,
			"range": {"start": {"line": 5, "character": 0}, "end": {"line": 20, "character": 1}},
			"selectionRange": {"start": {"line": 5, "character": 5}, "end": {"line": 5, "character": 11}},
			"children": [
				{
					"name": "Start",
					"kind": 6,
					"range": {"start": {"line": 10, "character": 0}, "end": {"line": 15, "character": 1}},
					"selectionRange": {"start": {"line": 10, "character": 18}, "end": {"line": 10, "character": 23}}
				}
			]
		}
	]`)
	got, err := parseSymbols("documentSymbol", hier, "/tmp/a.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2: %+v", len(got), got)
	}
	if got[0].Name != "Server" || got[0].Line != 5 || got[0].Col != 5 || SymbolKindShort(got[0].Kind) != "struct" {
		t.Fatalf("got[0] = %+v", got[0])
	}
	if got[1].Name != "Start" || got[1].Container != "Server" || got[1].Line != 10 || SymbolKindShort(got[1].Kind) != "method" {
		t.Fatalf("got[1] = %+v", got[1])
	}

	flat := json.RawMessage(`[
		{
			"name": "Handle",
			"kind": 12,
			"containerName": "pkg",
			"location": {"uri": "file:///tmp/b.go", "range": {"start": {"line": 3, "character": 2}, "end": {"line": 3, "character": 8}}}
		}
	]`)
	gotFlat, err := parseSymbols("workspace/symbol", flat, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(gotFlat) != 1 || gotFlat[0].Name != "Handle" || gotFlat[0].Container != "pkg" || gotFlat[0].Line != 3 {
		t.Fatalf("gotFlat = %+v", gotFlat)
	}
}
