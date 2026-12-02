package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"vsgo/internal/buffer"
	"vsgo/internal/lsp"
)

// openManyPick opens a.go with the fake server in "many" mode and presses
// F12 until the pick list is open.
func openManyPick(t *testing.T) Model {
	t.Helper()
	m, _, cmd := defModel(t, "many", nil)
	return pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("f12")},
		step{when: func(m Model) bool { return m.pick != nil }},
	)
}

func TestManyResultsOpenPickList(t *testing.T) {
	m := openManyPick(t)
	if len(m.pick.items) != 2 || m.pick.title != "2 definitions" {
		t.Fatalf("pick = %+v", m.pick)
	}
	v := viewText(m)
	for _, want := range []string{"2 definitions", "a.go:1", "other.go:4"} {
		if !strings.Contains(v, want) {
			t.Fatalf("view lacks %q:\n%s", want, v)
		}
	}
	if m.cur != (buffer.Pos{}) {
		t.Fatalf("jumped before choosing: %v", m.cur)
	}
}

func TestPickListEnterJumps(t *testing.T) {
	m := openManyPick(t)
	m = press(t, m, "down", "enter")
	if m.pick != nil || activeName(m) != "other.go" || m.cur.Line != 3 {
		t.Fatalf("pick=%v active=%s cur=%v", m.pick != nil, activeName(m), m.cur)
	}
}

func TestPickListEscCloses(t *testing.T) {
	m := openManyPick(t)
	m = press(t, m, "down", "esc")
	if m.pick != nil || activeName(m) != "a.go" || m.cur != (buffer.Pos{}) {
		t.Fatalf("pick=%v active=%s cur=%v", m.pick != nil, activeName(m), m.cur)
	}
}

func TestPickListOtherKeyClosesOnly(t *testing.T) {
	m := openManyPick(t)
	before := m.buf.Text()
	m = update(t, m, runes("x"))
	if m.pick != nil || m.buf.Text() != before {
		t.Fatalf("pick=%v text=%q", m.pick != nil, m.buf.Text())
	}
}

func TestPickListScrollsPast10(t *testing.T) {
	p := &pickList{title: "15 definitions"}
	for i := 0; i < 15; i++ {
		p.items = append(p.items, pickItem{label: fmt.Sprintf("f.go:%d", i+1)})
	}
	for i := 0; i < 12; i++ {
		if _, closed := p.key("down"); closed {
			t.Fatal("down closed the list")
		}
	}
	if p.sel != 12 || p.top == 0 || p.sel < p.top || p.sel >= p.top+pickMaxRows {
		t.Fatalf("sel=%d top=%d", p.sel, p.top)
	}
	for i := 0; i < 20; i++ {
		p.key("down")
	}
	if p.sel != 14 {
		t.Fatalf("no wrap expected: sel=%d", p.sel)
	}
}

func TestPickListKeepsLineWidths(t *testing.T) {
	for _, w := range []int{80, 30} {
		m := openManyPick(t)
		m = update(t, m, windowSize(w))
		if m.pick == nil {
			t.Fatal("resize closed the list")
		}
		for i, l := range strings.Split(viewText(m), "\n") {
			if got := ansi.StringWidth(l); got != w {
				t.Fatalf("width %d: line %d is %d cells: %q", w, i, got, l)
			}
		}
	}
}

func TestPickListIgnoresOtherReplies(t *testing.T) {
	m := openManyPick(t)
	next, _ := m.Update(definitionMsg{seq: m.defSeq, locs: []lsp.Location{{URI: lsp.PathToURI(m.buf.Path), Range: lsp.Range{Start: lsp.Position{Line: 2, Character: 1}}}}})
	m = next.(Model)
	if m.pick == nil || m.cur != (buffer.Pos{}) {
		t.Fatalf("stray reply: pick=%v cur=%v", m.pick != nil, m.cur)
	}
}

func TestPickListKeepsWidthOverWideRunes(t *testing.T) {
	wide := strings.Repeat("世界", 30) // 2-cell runes: the box edges cut some in half
	for _, line1 := range []string{wide, "x" + wide} {
		m, _, cmd := defModel(t, "many", map[string]string{"a.go": "package a\n" + line1 + "\n" + line1 + "\n", "other.go": otherSrc})
		m = pumpScript(t, m, cmd,
			step{when: ready, act: pressAct("f12")},
			step{when: func(m Model) bool { return m.pick != nil }},
		)
		for i, l := range strings.Split(viewText(m), "\n") {
			if got := ansi.StringWidth(l); got != 80 {
				t.Fatalf("line %d is %d cells: %q", i, got, l)
			}
		}
	}
}

func TestPickListBlocksPaste(t *testing.T) {
	m := openManyPick(t)
	before := m.buf.Text()
	next, _ := m.Update(tea.PasteMsg{Content: "ZZZ"})
	m = next.(Model)
	if m.buf.Text() != before || m.pick != nil {
		t.Fatalf("paste with list open: pick=%v text=%q", m.pick != nil, m.buf.Text())
	}
}

func TestPickListCancelsPendingClipboard(t *testing.T) {
	// Ctrl+V asked the terminal for its clipboard; F12 supersedes it. The
	// late answer must not paste, whether it arrives while the list is open
	// or after it was closed.
	for _, closeFirst := range []bool{false, true} {
		m, _, cmd := defModel(t, "many", nil)
		m = pumpScript(t, m, cmd,
			step{when: ready, act: func(m Model) (Model, tea.Cmd) {
				m.awaitingPaste = true
				return pressAct("f12")(m)
			}},
			step{when: func(m Model) bool { return m.pick != nil }},
		)
		before := m.buf.Text()
		if closeFirst {
			m = press(t, m, "esc")
		}
		m = update(t, m, tea.ClipboardMsg{Content: "late", Selection: 'c'})
		if m.buf.Text() != before {
			t.Fatalf("closeFirst=%v: late clipboard pasted: %q", closeFirst, m.buf.Text())
		}
	}
}

func TestPickListAtWidth17to19(t *testing.T) {
	for _, w := range []int{17, 18, 19} { // the editor column is 1 to 3 cells wide
		m := openManyPick(t)
		m = update(t, m, tea.WindowSizeMsg{Width: w, Height: 24})
		for i, l := range strings.Split(m.View().Content, "\n") {
			if got := ansi.StringWidth(l); got > w {
				t.Fatalf("width %d: line %d is %d cells: %q", w, i, got, ansi.Strip(l))
			}
		}
	}
}

func TestPickListFitsShortEditor(t *testing.T) {
	m := openManyPick(t)
	m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 5})
	v := viewText(m)
	if !strings.Contains(v, "┌") || !strings.Contains(v, "└") {
		t.Fatalf("box cut off:\n%s", v)
	}
	m = press(t, m, "down")
	if !strings.Contains(viewText(m), "> other.go:4") {
		t.Fatalf("selected item not visible:\n%s", viewText(m))
	}
}
