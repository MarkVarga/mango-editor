package lsp

import (
	"encoding/json"
	"testing"
)

func TestParseCodeActionProvider(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		supported bool
		resolve   bool
	}{
		{"missing", `{"capabilities":{}}`, false, false},
		{"false", `{"capabilities":{"codeActionProvider":false}}`, false, false},
		{"true", `{"capabilities":{"codeActionProvider":true}}`, true, false},
		{"obj resolve", `{"capabilities":{"codeActionProvider":{"resolveProvider":true}}}`, true, true},
		{"obj no resolve", `{"capabilities":{"codeActionProvider":{"codeActionKinds":["quickfix"]}}}`, true, false},
	}
	for _, tc := range cases {
		got := parseCodeActionProvider(json.RawMessage(tc.raw))
		if got.supported != tc.supported || got.resolve != tc.resolve {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}

func TestParseCodeActions(t *testing.T) {
	raw := `[
		{"title": "Direct edit", "kind": "quickfix", "isPreferred": true,
		 "edit": {"changes": {"file:///a.go": [{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"newText":"x"}]}}},
		{"title": "Bare command", "command": "eslint.fix", "arguments": ["a"]},
		{"title": "Action with command", "kind": "source", "command": {"title": "Organize", "command": "ts.organize"}},
		{"title": "Disabled action", "kind": "quickfix", "disabled": {"reason": "no"}}
	]`
	acts, err := parseCodeActions(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(acts) != 3 {
		t.Fatalf("got %d actions, want 3 (disabled skipped): %+v", len(acts), acts)
	}
	if acts[0].Title != "Direct edit" || !acts[0].IsPreferred || acts[0].Edit == nil || len(acts[0].Edit.Changes["file:///a.go"]) != 1 {
		t.Fatalf("acts[0] = %+v", acts[0])
	}
	if acts[1].Title != "Bare command" || acts[1].Command == nil || acts[1].Command.Command != "eslint.fix" || acts[1].Raw != nil {
		t.Fatalf("acts[1] = %+v", acts[1])
	}
	if acts[2].Title != "Action with command" || acts[2].Command == nil || acts[2].Command.Command != "ts.organize" {
		t.Fatalf("acts[2] = %+v", acts[2])
	}
}

func TestDiagnosticPreservesCodeAndData(t *testing.T) {
	in := `{"range":{"start":{"line":1,"character":2},"end":{"line":1,"character":5}},"severity":2,"code":"react-hooks/exhaustive-deps","source":"eslint","message":"missing dep","data":{"rule":"deps"}}`
	var d Diagnostic
	if err := json.Unmarshal([]byte(in), &d); err != nil {
		t.Fatal(err)
	}
	if string(d.Code) != `"react-hooks/exhaustive-deps"` {
		t.Fatalf("Code = %s", d.Code)
	}
	if string(d.Data) != `{"rule":"deps"}` {
		t.Fatalf("Data = %s", d.Data)
	}
	out, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != in {
		t.Fatalf("round-trip mismatch:\ngot:  %s\nwant: %s", out, in)
	}
}
