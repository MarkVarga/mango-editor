package lsp

import "testing"

func TestSamePathRulePerOS(t *testing.T) {
	for goos, want := range map[string]bool{"windows": true, "darwin": true, "linux": false} {
		if got := samePathRule(goos, "/a/B.go", "/a/b.go"); got != want {
			t.Errorf("%s: samePathRule = %v, want %v", goos, got, want)
		}
		if !samePathRule(goos, "/a/b.go", "/a/b.go") {
			t.Errorf("%s: identical paths differ", goos)
		}
	}
}
