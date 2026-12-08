package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
)

// openManyPick opens a.go with the fake server in "many" mode and presses
// F12 until the pick list is open.
func openManyPick(t *testing.T) Model {
	t.Helper()
	m, _, cmd := defModel(t, "many", nil)
	return pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "d")},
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
			step{when: ready, act: pressAct("ctrl+k", "d")},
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
				return pressAct("ctrl+k", "d")(m)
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
	m = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 6})
	v := viewText(m)
	if !strings.Contains(v, "┌") || !strings.Contains(v, "└") {
		t.Fatalf("box cut off:\n%s", v)
	}
	m = press(t, m, "down")
	if !strings.Contains(viewText(m), "> other.go:4") {
		t.Fatalf("selected item not visible:\n%s", viewText(m))
	}
}

// pickLocs returns n locations in files named names[i%len(names)], line i.
func pickLocs(n int, names ...string) []lsp.Location {
	locs := make([]lsp.Location, n)
	for i := range locs {
		path := filepath.Join(os.TempDir(), "pk", names[i%len(names)])
		locs[i] = lsp.Location{URI: lsp.PathToURI(path), Range: lsp.Range{Start: lsp.Position{Line: i}}}
	}
	return locs
}

func TestPickTitleSingularPlural(t *testing.T) {
	for _, c := range []struct {
		noun string
		n    int
		want string
	}{
		{"reference", 1, "1 reference"},
		{"reference", 3, "3 references"},
		{"definition", 2, "2 definitions"},
	} {
		if got := newPickList(c.noun, pickLocs(c.n, "a.go"), nil, 0).title; got != c.want {
			t.Errorf("%s x%d: title %q, want %q", c.noun, c.n, got, c.want)
		}
	}
}

func TestPickCodeColumnAligned(t *testing.T) {
	p := newPickList("reference", pickLocs(2, "a.go", "other.go"), []string{"first", "second"}, 0)
	p.items[0].label, p.items[1].label = "a.go:1", "other.go:12"
	rows := p.lines(80)
	var cols []int
	for _, want := range []string{"first", "second"} {
		found := false
		for _, r := range rows {
			if s := ansi.Strip(r); strings.Contains(s, want) {
				cols = append(cols, ansi.StringWidth(s[:strings.Index(s, want)]))
				found = true
			}
		}
		if !found {
			t.Fatalf("no row with %q: %q", want, rows)
		}
	}
	if cols[0] != cols[1] {
		t.Fatalf("code columns differ: %v in %q", cols, rows)
	}
	if !strings.Contains(ansi.Strip(rows[1]), "a.go:1       first") { // label padded to other.go:12, two-space gap
		t.Fatalf("row 1 = %q", ansi.Strip(rows[1]))
	}
}

func TestPickCodeNeutralized(t *testing.T) {
	p := newPickList("reference", pickLocs(2, "a.go"), []string{"\tx\t:= \x1b[31mred\x07", "  indented"}, 0)
	rows := p.lines(80)
	if !strings.Contains(ansi.Strip(rows[1]), "x := red") {
		t.Fatalf("row = %q", ansi.Strip(rows[1]))
	}
	if !strings.Contains(ansi.Strip(rows[2]), "  indented") || strings.Contains(ansi.Strip(rows[2]), "   indented") {
		t.Fatalf("leading blanks not trimmed: %q", ansi.Strip(rows[2]))
	}
	for i, r := range rows {
		s := ansi.Strip(r)
		if strings.ContainsAny(s, "\x1b\x07\t") {
			t.Fatalf("row %d keeps a control character: %q", i, s)
		}
		if ansi.StringWidth(r) != ansi.StringWidth(rows[0]) {
			t.Fatalf("row %d is %d cells, title row %d", i, ansi.StringWidth(r), ansi.StringWidth(rows[0]))
		}
	}
}

func TestPickLabelNeutralized(t *testing.T) {
	for _, code := range [][]string{{"x := 1"}, nil} {
		p := newPickList("reference", pickLocs(1, "a\x1b[2J.go"), code, 0)
		if strings.ContainsAny(p.items[0].label, "\x1b\x07") {
			t.Fatalf("label keeps a control character: %q", p.items[0].label)
		}
		rows := p.lines(80)
		for i, r := range rows {
			if strings.Contains(r, "\x1b[2J") {
				t.Fatalf("code=%v row %d carries the label's escape: %q", code != nil, i, r)
			}
			if ansi.StringWidth(r) != ansi.StringWidth(rows[0]) {
				t.Fatalf("row %d is %d cells, title row %d", i, ansi.StringWidth(r), ansi.StringWidth(rows[0]))
			}
		}
	}
}

func TestPickCodeCapped(t *testing.T) {
	long := strings.Repeat("世", 5000)
	p := newPickList("reference", pickLocs(1, "a.go"), []string{"  " + long}, 0)
	if got := len([]rune(p.items[0].code)); got != 512 {
		t.Fatalf("code is %d runes, want 512", got)
	}
	short := strings.Repeat("x", 512)
	p = newPickList("reference", pickLocs(1, "a.go"), []string{short}, 0)
	if p.items[0].code != short {
		t.Fatalf("a 512-rune line was cut to %d runes", len(p.items[0].code))
	}
}

func TestPickListPagingKeys(t *testing.T) {
	p := &pickList{title: "30 references"}
	for i := 0; i < 30; i++ {
		p.items = append(p.items, pickItem{label: fmt.Sprintf("f.go:%d", i+1)})
	}
	p.rows = 7
	for _, c := range []struct {
		key  string
		want int
	}{{"pgdown", 7}, {"pgdown", 14}, {"pgup", 7}, {"end", 29}, {"pgdown", 29}, {"pgup", 22}, {"home", 0}, {"pgup", 0}} {
		item, closed := p.key(c.key)
		if closed || item != nil || p.sel != c.want {
			t.Fatalf("%s: closed=%v item=%v sel=%d, want %d", c.key, closed, item != nil, p.sel, c.want)
		}
		if p.sel < p.top || p.sel >= p.top+p.maxRows() {
			t.Fatalf("%s: sel %d outside the window %d+%d", c.key, p.sel, p.top, p.maxRows())
		}
	}
}

func TestPickListPagingKeysStayOpenInEditor(t *testing.T) {
	m := openManyPick(t)
	m = press(t, m, "end")
	if m.pick == nil || m.pick.sel != 1 {
		t.Fatalf("end: pick open=%v", m.pick != nil)
	}
	m = press(t, m, "pgup", "home", "pgdown")
	if m.pick == nil || m.pick.sel != 1 {
		t.Fatalf("paging closed the list or lost the selection")
	}
}

func TestPickLongCodeFitsWidth(t *testing.T) {
	p := newPickList("reference", pickLocs(3, "a.go", "b.go"), []string{strings.Repeat("x", 300), "", strings.Repeat("世", 100)}, 1)
	for i := range p.items {
		p.items[i].label = fmt.Sprintf("a.go:%d", i+1) // short, so the code has room
	}
	if !strings.Contains(ansi.Strip(p.lines(30)[1]), "xxxx") {
		t.Fatalf("no code shown at width 30: %q", ansi.Strip(p.lines(30)[1]))
	}
	for i, r := range p.lines(30) {
		if got := ansi.StringWidth(r); got != 30 {
			t.Fatalf("row %d is %d cells, want 30: %q", i, got, ansi.Strip(r))
		}
	}
	for _, w := range []int{12, 5} {
		for i, r := range p.lines(w) {
			if got := ansi.StringWidth(r); got > w {
				t.Fatalf("width %d: row %d is %d cells: %q", w, i, got, ansi.Strip(r))
			}
		}
	}
}

func TestPickPreselectVisible(t *testing.T) {
	p := newPickList("reference", pickLocs(15, "f.go"), nil, 12)
	if p.sel != 12 {
		t.Fatalf("sel = %d", p.sel)
	}
	found := false
	for _, r := range p.lines(80) {
		if s := ansi.Strip(r); strings.Contains(s, "> ") && strings.Contains(s, "f.go:13") {
			found = true
		}
	}
	if !found {
		t.Fatalf("selected row not visible: %q", p.lines(80))
	}
}

func TestPickNoCode(t *testing.T) {
	p := newPickList("definition", pickLocs(2, "a.go", "other.go"), nil, 0)
	rows := p.lines(80)
	want := []string{"> a.go:1", "  other.go:2"}
	for i, w := range want {
		if s := ansi.Strip(rows[i+1]); !strings.HasPrefix(s, "│"+w) {
			t.Fatalf("row %d = %q, want prefix %q", i+1, s, w)
		}
	}
	// an empty code entry (line past the end of the file) is a row without code
	q := newPickList("reference", pickLocs(2, "a.go", "other.go"), []string{"", "x"}, 0)
	if s := ansi.Strip(q.lines(80)[1]); !strings.HasPrefix(s, "│> a.go:1 ") || strings.Contains(s, "x") {
		t.Fatalf("row = %q", s)
	}
}

func TestPickLabelsSameFileShareBaseName(t *testing.T) {
	p := newPickList("reference", pickLocs(3, "a.go", "a.go", "b.go"), nil, 0)
	var got []string
	for _, it := range p.items {
		got = append(got, it.label)
	}
	if strings.Join(got, " ") != "a.go:1 a.go:2 b.go:3" {
		t.Fatalf("labels = %q", got)
	}
}
