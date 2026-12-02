package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestOverlayBoxWidths(t *testing.T) {
	for _, w := range []int{17, 18, 19, 30} {
		lines := make([]string, 6)
		for i := range lines {
			lines[i] = strings.Repeat(".", w)
		}
		box := []string{"┌" + strings.Repeat("─", 24) + "┐", "│" + strings.Repeat("x", 24) + "│", "└" + strings.Repeat("─", 24) + "┘"}
		for _, col := range []int{0, 5, w - 1, w + 10} {
			out := overlayBox(lines, box, w, 1, 2, col)
			if len(out) != len(lines) {
				t.Fatalf("w=%d col=%d: %d lines, want %d", w, col, len(out), len(lines))
			}
			for i, l := range out {
				if got := ansi.StringWidth(l); got != w {
					t.Fatalf("w=%d col=%d line %d is %d cells: %q", w, col, i, got, l)
				}
			}
			if out[0] != lines[0] {
				t.Fatalf("w=%d: row above minRow changed: %q", w, out[0])
			}
		}
	}
}

func TestOverlayBoxAboveStaysBelowMinRow(t *testing.T) {
	lines := []string{"TAB", "aaa", "bbb", "ccc"}
	box := []string{"111", "222", "333"}
	out := overlayBox(lines, box, 3, 1, 3, 0) // no room below row 3, too tall to fit above
	if out[0] != "TAB" {
		t.Fatalf("tab bar overwritten: %v", out)
	}
	if out[1] != "111" {
		t.Fatalf("box not pinned at minRow: %v", out)
	}
}
