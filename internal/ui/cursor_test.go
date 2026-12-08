package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

func TestStickyVisualColumnAcrossEmptyLinesTabsAndWideRunes(t *testing.T) {
	src := "0123456789abcdef\n\n\t\txyz\n日本語abcdef\n0123456789abcdef\n"
	m := openTestBuffer(t, "sticky.txt", src)
	defer func() { m.Close() }()

	// Start at col 10 on line 0.
	m.cur = buffer.Pos{Line: 0, Col: 10}

	// Down onto empty line 1 -> Col becomes 0, desiredCol stays 10.
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	if m.cur != (buffer.Pos{Line: 1, Col: 0}) {
		t.Fatalf("line 1 cur = %+v, want (1,0)", m.cur)
	}

	// Down onto tabbed line 2 ("\t\txyz"): visual col 10 is 'z' (rune col 4: 4+4+1+1 = 10).
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	if m.cur != (buffer.Pos{Line: 2, Col: 4}) {
		t.Fatalf("line 2 cur = %+v, want (2,4) [visual col 10]", m.cur)
	}

	// Down onto wide-rune line 3 ("日本語abcdef"): visual col 10 is 'e' (rune col 7: 2+2+2+4 = 10).
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	if m.cur != (buffer.Pos{Line: 3, Col: 7}) {
		t.Fatalf("line 3 cur = %+v, want (3,7) [visual col 10]", m.cur)
	}

	// Down onto line 4 ("0123456789abcdef") -> returns cleanly to col 10!
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	if m.cur != (buffer.Pos{Line: 4, Col: 10}) {
		t.Fatalf("line 4 cur = %+v, want (4,10)", m.cur)
	}

	// Horizontal move resets desiredCol.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = next.(Model)
	if m.hasDesiredCol {
		t.Fatal("expected horizontal move to reset hasDesiredCol")
	}
	if m.cur != (buffer.Pos{Line: 4, Col: 9}) {
		t.Fatalf("after Left cur = %+v, want (4,9)", m.cur)
	}
}

func TestScrollToCursorKeepsWideRuneFullyVisible(t *testing.T) {
	src := "123456789日\n"
	m := openTestBuffer(t, "wide.txt", src)
	defer func() { m.Close() }()

	// Narrow terminal so textWidth() == 10 (visual cols 0..9).
	// '日' starts at visual col 9 and occupies cells 9..10 -> must scroll lft to 1.
	m.treeVisible = false
	m.width = m.gutterWidth() + 10
	m.cur = buffer.Pos{Line: 0, Col: 9}
	m.lft = 0
	m.scrollToCursor()
	if m.lft != 1 {
		t.Fatalf("expected lft=1 so double-width rune at col 9..10 is not clipped, got lft=%d", m.lft)
	}
}
