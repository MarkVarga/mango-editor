package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MarkVarga/mango-editor/internal/buffer"
)

// jumpedToOther opens a.go, moves the cursor to (1,0), presses F12 (fake
// mode "other") and waits until other.go is active.
func jumpedToOther(t *testing.T) (Model, string) {
	t.Helper()
	m, dir, cmd := defModel(t, "other", nil)
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("down", "ctrl+k", "d")},
		step{when: func(m Model) bool { return activeName(m) == "other.go" }},
	)
	return m, dir
}

func TestAltLeftReturnsAfterJump(t *testing.T) {
	m, _ := jumpedToOther(t)
	m = press(t, m, "alt+left")
	if activeName(m) != "a.go" || m.cur != (buffer.Pos{Line: 1}) {
		t.Fatalf("active=%s cur=%v", activeName(m), m.cur)
	}
	if len(m.back) != 0 || len(m.fwd) != 1 || m.fwd[0].pos != (buffer.Pos{Line: 3, Col: 1}) {
		t.Fatalf("history after going back: back=%v fwd=%v", m.back, m.fwd)
	}
}

func TestAltRightRedoes(t *testing.T) {
	m, _ := jumpedToOther(t)
	m = press(t, m, "alt+left", "alt+right")
	if activeName(m) != "other.go" || m.cur != (buffer.Pos{Line: 3, Col: 1}) {
		t.Fatalf("active=%s cur=%v", activeName(m), m.cur)
	}
}

func TestOptionArrowAliases(t *testing.T) {
	m, _ := jumpedToOther(t)
	m = press(t, m, "alt+b") // macOS Terminal.app sends ESC b for Option+Left
	if activeName(m) != "a.go" {
		t.Fatalf("alt+b: active=%s", activeName(m))
	}
	m = press(t, m, "alt+f")
	if activeName(m) != "other.go" {
		t.Fatalf("alt+f: active=%s", activeName(m))
	}
}

func TestNewJumpClearsForward(t *testing.T) {
	m, _ := jumpedToOther(t)
	m = press(t, m, "alt+left")
	if len(m.fwd) != 1 {
		t.Fatalf("setup: fwd=%v", m.fwd)
	}
	m.pushBack(place{path: m.buf.Path})
	if len(m.fwd) != 0 {
		t.Fatalf("fwd not cleared: %v", m.fwd)
	}
}

func TestHistoryCappedAt50(t *testing.T) {
	m, _ := newTestModel(t, nil)
	for i := 0; i < 60; i++ {
		m.pushBack(place{path: fmt.Sprint(i)})
	}
	if len(m.back) != 50 || m.back[0].path != "10" || m.back[49].path != "59" {
		t.Fatalf("len=%d first=%s last=%s", len(m.back), m.back[0].path, m.back[len(m.back)-1].path)
	}
}

func TestHistoryReopensClosedFile(t *testing.T) {
	m, _ := jumpedToOther(t)
	m = press(t, m, "ctrl+pgup", "ctrl+k", "w") // close a.go
	if len(m.tabs) != 1 || activeName(m) != "other.go" {
		t.Fatalf("setup: tabs=%v", tabNames(m))
	}
	m = press(t, m, "alt+left")
	if activeName(m) != "a.go" || len(m.tabs) != 2 || m.cur != (buffer.Pos{Line: 1}) {
		t.Fatalf("active=%s tabs=%v cur=%v", activeName(m), tabNames(m), m.cur)
	}
}

func TestHistorySkipsUnopenableFile(t *testing.T) {
	m, dir := jumpedToOther(t)
	m = press(t, m, "ctrl+pgup", "ctrl+k", "w")
	if err := os.Remove(filepath.Join(dir, "a.go")); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, "alt+left")
	if activeName(m) != "other.go" || !strings.HasPrefix(m.status, "skipped a.go") || len(m.back) != 0 {
		t.Fatalf("active=%s status=%q back=%v", activeName(m), m.status, m.back)
	}
}

func TestHistoryClampsToCurrentFile(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "one\ntwo", "b.go": "x"})
	m = openFile(t, m, dir, "b.go")
	m.back = []place{{path: filepath.Join(dir, "a.go"), pos: buffer.Pos{Line: 9, Col: 9}}}
	m = press(t, m, "alt+left")
	if activeName(m) != "a.go" || m.cur != (buffer.Pos{Line: 1, Col: 3}) {
		t.Fatalf("active=%s cur=%v", activeName(m), m.cur)
	}
}

func TestHistoryEmptyIsNoop(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "x"})
	m = openFile(t, m, dir, "a.go")
	m = press(t, m, "alt+left", "alt+right")
	if activeName(m) != "a.go" || m.status != "" || len(m.tabs) != 1 {
		t.Fatalf("active=%s status=%q", activeName(m), m.status)
	}
}

func TestTabSwitchAddsNoHistory(t *testing.T) {
	m, _ := threeTabs(t)
	m = press(t, m, "ctrl+pgup", "ctrl+pgdown", "down")
	if len(m.back) != 0 {
		t.Fatalf("back = %v", m.back)
	}
}

func TestHistorySkipReportedWhenNextEntryOpens(t *testing.T) {
	m, dir := newTestModel(t, map[string]string{"a.go": "one", "b.go": "x"})
	m = openFile(t, m, dir, "b.go")
	m.back = []place{{path: filepath.Join(dir, "a.go")}, {path: filepath.Join(dir, "gone.go")}}
	m = press(t, m, "alt+left")
	if activeName(m) != "a.go" || !strings.HasPrefix(m.status, "skipped gone.go") {
		t.Fatalf("active=%s status=%q", activeName(m), m.status)
	}
}
