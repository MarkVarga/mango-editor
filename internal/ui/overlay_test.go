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

func TestOverlayBoxInPaneVerticalAndHorizontal(t *testing.T) {
	t.Run("right split pane keeps box inside right pane", func(t *testing.T) {
		// totalW = 21: left [0..9], divider [10], right [11..20] (paneW=10)
		lines := make([]string, 6)
		lines[0] = "LLLLLLLLLL│RRRRRRRRRR" // headers
		for i := 1; i < len(lines); i++ {
			lines[i] = "aaaaaaaaaa│bbbbbbbbbb"
		}
		box := []string{"┌────┐", "│item│", "└────┘"} // bw = 6
		out := overlayBoxInPane(lines, box, 21, 11, 1, 10, 5, 0, 2, false)
		// Box must start at paneX(11) + cursorCol(2) = 13, rows 2..4.
		for r := 2; r <= 4; r++ {
			got := []rune(ansi.Strip(out[r]))
			if string(got[:11]) != "aaaaaaaaaa│" {
				t.Fatalf("row %d: left pane/divider modified: %q", r, string(got))
			}
			if ansi.StringWidth(string(got)) != 21 {
				t.Fatalf("row %d: width = %d, want 21", r, ansi.StringWidth(string(got)))
			}
		}
		if got := []rune(ansi.Strip(out[2])); string(got[11:]) != "bb┌────┐bb" {
			t.Fatalf("row 2 right pane = %q, want %q", string(got[11:]), "bb┌────┐bb")
		}
	})

	t.Run("left split pane clamps before divider", func(t *testing.T) {
		lines := make([]string, 6)
		lines[0] = "LLLLLLLLLL│RRRRRRRRRR"
		for i := 1; i < len(lines); i++ {
			lines[i] = "aaaaaaaaaa│bbbbbbbbbb"
		}
		box := []string{"┌────┐", "│item│", "└────┘"} // bw = 6
		// cursorCol = 8 in paneW = 10 -> shifted left to 10-6 = 4.
		out := overlayBoxInPane(lines, box, 21, 0, 1, 10, 5, 0, 8, false)
		if got := ansi.Strip(out[2]); got != "aaaa┌────┐│bbbbbbbbbb" {
			t.Fatalf("row 2 = %q, want %q", got, "aaaa┌────┐│bbbbbbbbbb")
		}
	})

	t.Run("horizontal bottom pane stays below header and divider", func(t *testing.T) {
		lines := []string{
			"TOP_HDR   ", // 0
			"top1      ", // 1
			"top2      ", // 2
			"──────────", // 3 divider
			"BOT_HDR   ", // 4
			"bot1      ", // 5 (paneY=5, paneH=4)
			"bot2      ", // 6
			"bot3      ", // 7
			"bot4      ", // 8
		}
		box := []string{"┌──┐", "│hi│", "└──┘"}
		// Cursor on last row of bottom pane (local row 3 -> absRow 8): must flip above to rows 5..7.
		out := overlayBoxInPane(lines, box, 10, 0, 5, 10, 4, 3, 2, false)
		for r := 0; r <= 4; r++ {
			if out[r] != lines[r] {
				t.Fatalf("row %d above bottom pane modified: %q", r, out[r])
			}
		}
		if got := ansi.Strip(out[5]); got != "bo┌──┐    " {
			t.Fatalf("row 5 = %q, want %q", got, "bo┌──┐    ")
		}
	})
}
