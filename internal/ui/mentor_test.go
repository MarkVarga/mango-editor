package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/mentor"
)

func TestMentorEndToEndMarksPopupHintsDriftAndPicker(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	m, dir := newTestModel(t, map[string]string{
		"a.go": "package main\n\nfunc first() {\n\t// step 1\n}\n\nfunc second() {\n\t// step 2\n}\n",
		"b.go": "package main\n\nfunc wire() {\n\t// step 3\n}\n",
	})
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})

	// Write a Mentor guide into the local ad-hoc directory (as the mango-mentor skill does).
	guideDir, err := mentor.GuidesDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := mentor.Guide{
		Version: 1,
		ID:      "demo-guide",
		Title:   "Implement Demo Flow",
		Summary: "Practice wiring three small steps",
		Marks: []mentor.Mark{
			{
				ID:           "m1",
				Order:        1,
				File:         "a.go",
				Line:         3,
				EndLine:      5,
				AnchorText:   "func first()",
				Title:        "Build first()",
				Instructions: "Return the initial **token** value and verify $O(1)$ lookup.",
				Hints:        []string{"Start with a small struct.", "Guard with a mutex if shared."},
				Acceptance:   "first() compiles and handles empty input.",
			},
			{
				ID:           "m2",
				Order:        2,
				File:         "a.go",
				Line:         7,
				EndLine:      9,
				AnchorText:   "func second()",
				Title:        "Build second()",
				Instructions: "Call `first()` and combine the result.",
			},
			{
				ID:           "m3",
				Order:        3,
				File:         "b.go",
				Line:         3,
				EndLine:      5,
				AnchorText:   "func wire()",
				Title:        "Wire everything in b.go",
				Instructions: "Connect `first` and `second`.",
			},
		},
	}
	if err := mentor.SaveGuide(filepath.Join(guideDir, "demo-guide.json"), g); err != nil {
		t.Fatal(err)
	}

	// Simulate the 2s disk-check poll picking up the newly created guide automatically.
	m = update(t, m, diskCheckMsg{})
	if m.mentor == nil || m.mentor.activeIdx < 0 || len(m.mentor.marks) != 3 {
		t.Fatalf("expected Mentor guide auto-loaded on diskCheckMsg: %+v", m.mentor)
	}

	// Open a.go -> gutter shows ◆ on marked lines and status bar shows ◆ 0/3.
	m = openFile(t, m, dir, "a.go")
	v := viewText(m)
	if !strings.Contains(v, "◆ 0/3") {
		t.Fatalf("expected Mentor progress badge in status bar:\n%s", v)
	}
	if !strings.Contains(v, "◆") {
		t.Fatalf("expected ◆ gutter mark in editor:\n%s", v)
	}

	// Move cursor onto line 3 (0-based 2, inside mark m1) and press Alt+M -> opens popup!
	m.cur = buffer.Pos{Line: 2, Col: 0}
	m = press(t, m, "alt+m")
	if m.mentorPop == nil || m.mentorPop.markID != "m1" {
		t.Fatalf("expected mentorPop open on m1 after Alt+M, got %+v", m.mentorPop)
	}
	pv := viewText(m)
	for _, want := range []string{"Mentor [1/3] Build first()", "Return the initial token value", "O(1)", "Done when:", "2 more hints available"} {
		if !strings.Contains(pv, want) {
			t.Fatalf("mentor popup missing %q:\n%s", want, pv)
		}
	}

	// Reveal hint 1 with 'h', mark done with 'd'.
	m = press(t, m, "h")
	pv = viewText(m)
	if !strings.Contains(pv, "Hint 1/2:") || !strings.Contains(pv, "Start with a small struct.") {
		t.Fatalf("expected Hint 1/2 revealed after 'h':\n%s", pv)
	}
	m = press(t, m, "d")
	if m.mentor.marks[0].Status != mentor.StatusDone {
		t.Fatal("expected m1 marked done after 'd'")
	}
	if !strings.Contains(viewText(m), "d undo") {
		t.Fatalf("expected footer to show 'd undo' once mark is done:\n%s", viewText(m))
	}

	// Press 'n' twice inside popup -> jumps across files to b.go (m3) while keeping popup open!
	m = press(t, m, "n", "n")
	if m.buf == nil || filepath.Base(m.buf.Path) != "b.go" {
		t.Fatalf("expected jump to b.go after n n, got %v", m.buf)
	}
	if m.mentorPop == nil || m.mentorPop.markID != "m3" {
		t.Fatalf("expected popup on m3, got %+v", m.mentorPop)
	}
	// Esc unfocuses popup (keeping it pinned/visible) and returns cursor to origin (a.go line 3).
	m = press(t, m, "esc")
	if m.mentorPop == nil || m.mentorPop.focused {
		t.Fatalf("expected Esc to unfocus (pin) mentor popup, got %+v", m.mentorPop)
	}
	if m.buf == nil || filepath.Base(m.buf.Path) != "a.go" || m.cur.Line != 2 {
		t.Fatalf("expected Esc to restore origin a.go:3, got %v line %d", m.buf, m.cur.Line+1)
	}

	// While popup is pinned/unfocused, typing edits the buffer normally AND marks drift live!
	m.cur = buffer.Pos{Line: 0, Col: 0}
	m = press(t, m, "enter", "enter")
	if m.mentor.marks[0].LiveLine != 5 || m.mentor.marks[1].LiveLine != 9 {
		t.Fatalf("expected marks to drift +2 lines while popup pinned, got m1=%d m2=%d", m.mentor.marks[0].LiveLine, m.mentor.marks[1].LiveLine)
	}
	if m.mentorPop == nil {
		t.Fatal("expected Mentor popup to stay visible while editing in editor")
	}

	// Ctrl+K m l opens the Marks List picker; typing "wire" filters to m3 and Enter jumps to it!
	m = press(t, m, "ctrl+k", "m", "l")
	if m.mentorPick == nil || m.mentorPick.mode != mentorPickMarks {
		t.Fatalf("expected Ctrl+K m l to open marks picker, got %+v", m.mentorPick)
	}
	m = typeText(t, m, "wire")
	m = press(t, m, "enter")
	if m.mentorPick != nil || m.mentorPop == nil || m.mentorPop.markID != "m3" {
		t.Fatalf("expected picker Enter to jump to m3 and open popup: pick=%v pop=%+v", m.mentorPick, m.mentorPop)
	}
	// Pressing Enter inside popup keeps cursor at m3 (b.go) and unfocuses popup (pinned while coding).
	m = press(t, m, "enter")
	if m.mentorPop == nil || m.mentorPop.focused || m.buf == nil || filepath.Base(m.buf.Path) != "b.go" {
		t.Fatalf("expected Enter inside popup to stay at b.go with pinned popup: pop=%+v buf=%v", m.mentorPop, m.buf)
	}
	// Explicitly close pinned popup via Ctrl+K m q.
	m = press(t, m, "ctrl+k", "m", "q")
	if m.mentorPop != nil {
		t.Fatal("expected Ctrl+K m q to explicitly close mentor popup")
	}

	// Meow NORMAL mode compatibility: focused popup intercepts d/q cleanly without mutating buffer.
	m.toggleMeowMode()
	beforeText := m.buf.Text()
	m = press(t, m, "alt+m", "d", "q")
	if m.buf.Text() != beforeText {
		t.Fatalf("expected Mentor popup in Meow mode not to mutate buffer: got %q", m.buf.Text())
	}
	if m.mentorPop != nil {
		t.Fatal("expected 'q' in focused Mentor popup to close it")
	}
	if m.mentor.marks[2].Status != mentor.StatusDone {
		t.Fatal("expected 'd' in Mentor popup under Meow mode to toggle m3 done")
	}

	// Ctrl+K m s opens guide switcher; selecting "Clear active Mentor guide" clears it.
	m = press(t, m, "ctrl+k", "m", "s")
	if m.mentorPick == nil || m.mentorPick.mode != mentorPickGuides {
		t.Fatalf("expected Ctrl+K m s to open guide switcher, got %+v", m.mentorPick)
	}
	m = press(t, m, "down", "enter")
	if m.mentor.activeIdx != -1 {
		t.Fatalf("expected active guide cleared, got activeIdx=%d", m.mentor.activeIdx)
	}
}

func TestMentorAltMOffMarkOpensMarksPicker(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	m, dir := newTestModel(t, map[string]string{"main.go": "line1\nline2\nline3\nline4\nline5\n"})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	g := mentor.Guide{
		Version: 1,
		ID:      "repo-track",
		Title:   "Onboarding Track",
		Marks: []mentor.Mark{
			{ID: "m1", Order: 1, File: "main.go", Line: 5, Title: "Last line", Instructions: "Edit line 5."},
		},
	}
	if err := mentor.SaveGuide(filepath.Join(mentor.RepoGuidesPath(dir), "repo-track.json"), g); err != nil {
		t.Fatal(err)
	}
	m = openFile(t, m, dir, "main.go")
	m.cur = buffer.Pos{Line: 0, Col: 0} // line 1 (not on mark line 5)

	// Alt+M off a mark opens the marks picker immediately (and discovers the .mango-mentor/ guide).
	m = press(t, m, "alt+m")
	if m.mentorPick == nil || m.mentorPick.mode != mentorPickMarks {
		t.Fatalf("expected Alt+M off a marked line to open marks picker, got pick=%v pop=%v", m.mentorPick, m.mentorPop)
	}

	// Picking the mark opens its popup; Esc unfocuses (pins) and restores exact pre-popup cursor (line 1, col 3).
	m.mentorPick = nil
	m.cur = buffer.Pos{Line: 0, Col: 3}
	m = press(t, m, "ctrl+k", "m", "m", "enter")
	if m.mentorPop == nil || !m.mentorPop.focused || m.cur.Line != 4 {
		t.Fatalf("expected focused popup open at mark line 5, got pop=%+v cur=%+v", m.mentorPop, m.cur)
	}
	m = press(t, m, "esc")
	if m.mentorPop == nil || m.mentorPop.focused || m.cur != (buffer.Pos{Line: 0, Col: 3}) {
		t.Fatalf("expected Esc to unfocus popup and restore cursor to {0 3}, got pop=%+v cur=%+v", m.mentorPop, m.cur)
	}
	// Explicitly close with Ctrl+K m q.
	m = press(t, m, "ctrl+k", "m", "q")
	if m.mentorPop != nil {
		t.Fatal("expected Ctrl+K m q to close popup")
	}

	// Picking the mark and pressing Enter inside popup stays at the mark (pinned) and records origin in Alt+Left history.
	m = press(t, m, "ctrl+k", "m", "m", "enter", "enter")
	if m.mentorPop == nil || m.mentorPop.focused || m.cur.Line != 4 {
		t.Fatalf("expected Enter in popup to stay at line 5 with pinned popup, got pop=%+v cur=%+v", m.mentorPop, m.cur)
	}
	m = press(t, m, "ctrl+k", "m", "q", "alt+left")
	if m.cur != (buffer.Pos{Line: 0, Col: 3}) {
		t.Fatalf("expected Alt+Left to return to {0 3}, got %+v", m.cur)
	}

	// Reopen last mark via Ctrl+K m r opens m1 focused in-place without moving cursor; Alt+Shift+M unfocuses (pins); Ctrl+K m q closes.
	m = press(t, m, "ctrl+k", "m", "r")
	if m.mentorPop == nil || !m.mentorPop.focused || m.mentorPop.markID != "m1" {
		t.Fatalf("expected Ctrl+K m r to reopen m1 focused, got %+v", m.mentorPop)
	}
	if m.cur != (buffer.Pos{Line: 0, Col: 3}) {
		t.Fatalf("expected reopen last mark not to move cursor, got %+v", m.cur)
	}
	m = press(t, m, "alt+shift+m")
	if m.mentorPop == nil || m.mentorPop.focused || m.cur != (buffer.Pos{Line: 0, Col: 3}) {
		t.Fatalf("expected Alt+Shift+M to unfocus popup at {0 3}, got pop=%+v cur=%+v", m.mentorPop, m.cur)
	}
	// Pressing Alt+Shift+M again re-focuses it; pressing Enter jumps straight to the mark (line 5) and unfocuses!
	m = press(t, m, "alt+shift+m")
	if !strings.Contains(viewText(m), "Enter go") {
		t.Fatalf("expected footer to advertise 'Enter go' when reopening last mark off-mark:\n%s", viewText(m))
	}
	m = press(t, m, "enter")
	if m.mentorPop == nil || m.mentorPop.focused || m.cur.Line != 4 {
		t.Fatalf("expected Enter in reopened off-mark popup to jump to line 5 and pin popup, got pop=%+v cur=%+v", m.mentorPop, m.cur)
	}
	m = press(t, m, "ctrl+k", "m", "q", "alt+left")
	if m.cur != (buffer.Pos{Line: 0, Col: 3}) {
		t.Fatalf("expected Alt+Left after Enter go to return to {0 3}, got %+v", m.cur)
	}
}

func TestMentorPopupAnchorWireVisualFlair(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("MANGO_CONFIG_DIR", cfgDir)

	var sb strings.Builder
	for i := 1; i <= 60; i++ {
		sb.WriteString("line content here\n")
	}
	m, dir := newTestModel(t, map[string]string{"wire.go": sb.String()})
	m = update(t, m, tea.WindowSizeMsg{Width: 110, Height: 28})
	g := mentor.Guide{
		Version: 1,
		ID:      "wire-guide",
		Title:   "Wire Test",
		Marks: []mentor.Mark{
			{ID: "top", Order: 1, File: "wire.go", Line: 2, Title: "Top mark", Instructions: "Near top."},
			{ID: "bot", Order: 2, File: "wire.go", Line: 24, Title: "Bottom mark", Instructions: "Near bottom."},
			{ID: "far", Order: 3, File: "wire.go", Line: 55, Title: "Far mark", Instructions: "Way below."},
		},
	}
	if err := mentor.SaveGuide(filepath.Join(mentor.RepoGuidesPath(dir), "wire-guide.json"), g); err != nil {
		t.Fatal(err)
	}
	m = openFile(t, m, dir, "wire.go")

	// Top mark: popup opens below mark -> connector draws ╰──...──┤.
	m.cur = buffer.Pos{Line: 1, Col: 0}
	m = press(t, m, "alt+m")
	vTop := viewText(m)
	if !strings.Contains(vTop, "╰") || !strings.Contains(vTop, "┤") {
		t.Fatalf("expected downward anchor wire (╰...┤) for top mark:\n%s", vTop)
	}
	m = press(t, m, "q")

	// Scrolled way down so "top" (line 2) is ABOVE viewport -> reopen last mark shows ▲ upward wire!
	m.cur = buffer.Pos{Line: 50, Col: 0}
	m.scrollToCursor()
	m = press(t, m, "alt+shift+m")
	vAbove := viewText(m)
	if !strings.Contains(vAbove, "▲") || !strings.Contains(vAbove, "┤") {
		t.Fatalf("expected off-screen above arrow wire (▲...┤):\n%s", vAbove)
	}
	m = press(t, m, "q")

	// Scrolled to top while reopening "far" (line 55, BELOW viewport) -> shows ▼ downward wire!
	m.mentor.lastMarkID = "far"
	m.cur = buffer.Pos{Line: 0, Col: 0}
	m.top = 0
	m = press(t, m, "alt+shift+m")
	vBelow := viewText(m)
	if !strings.Contains(vBelow, "▼") || !strings.Contains(vBelow, "┤") {
		t.Fatalf("expected off-screen below arrow wire (▼...┤):\n%s", vBelow)
	}
	m = press(t, m, "q")

	// Bottom mark visible on screen: popup opens above mark -> connector draws ╭──...──┤.
	m.cur = buffer.Pos{Line: 23, Col: 0}
	m.top = 0
	m = press(t, m, "alt+m")
	vBot := viewText(m)
	if !strings.Contains(vBot, "╭") || !strings.Contains(vBot, "┤") {
		t.Fatalf("expected upward anchor wire (╭...┤) for bottom mark:\n%s", vBot)
	}
}
