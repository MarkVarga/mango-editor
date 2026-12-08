package term

import (
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
)

func TestEncodeKey(t *testing.T) {
	cases := []struct {
		name string
		msg  tea.KeyPressMsg
		want string
	}{
		{"enter", tea.KeyPressMsg{Code: tea.KeyEnter}, "\r"},
		{"backspace", tea.KeyPressMsg{Code: tea.KeyBackspace}, "\x7f"},
		{"tab", tea.KeyPressMsg{Code: tea.KeyTab}, "\t"},
		{"shift+tab", tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, "\x1b[Z"},
		{"esc", tea.KeyPressMsg{Code: tea.KeyEscape}, "\x1b"},
		{"up", tea.KeyPressMsg{Code: tea.KeyUp}, "\x1b[A"},
		{"ctrl+right", tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl}, "\x1b[1;5C"},
		{"ctrl+c", tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, "\x03"},
		{"ctrl+backslash", tea.KeyPressMsg{Code: '\\', Mod: tea.ModCtrl}, "\x1c"},
		{"alt+x", tea.KeyPressMsg{Code: 'x', Mod: tea.ModAlt}, "\x1bx"},
		{"text", tea.KeyPressMsg{Code: 'a', Text: "a"}, "a"},
		{"utf8", tea.KeyPressMsg{Code: 'é', Text: "é"}, "é"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := string(EncodeKey(tc.msg))
			if got != tc.want {
				t.Fatalf("EncodeKey(%s) = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

func TestDetectPresetsAndParseCustomCommand(t *testing.T) {
	presets := DetectPresets()
	foundShell := false
	for _, p := range presets {
		if p.ID == "shell" && p.Installed && p.Binary != "" {
			foundShell = true
		}
	}
	if !foundShell {
		t.Fatalf("expected installed shell preset in %+v", presets)
	}

	argv := ParseCustomCommand(`claude --model "claude-sonnet" 'hello world'`)
	want := []string{"claude", "--model", "claude-sonnet", "hello world"}
	if len(argv) != len(want) {
		t.Fatalf("ParseCustomCommand len=%d, want %d: %#v", len(argv), len(want), argv)
	}
	for i := range want {
		if argv[i] != want[i] {
			t.Fatalf("argv[%d] = %q, want %q", i, argv[i], want[i])
		}
	}
}

func shellCmd(script string) []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd.exe", "/c", script}
	}
	return []string{"sh", "-c", script}
}

func TestSessionOutputAndExitZero(t *testing.T) {
	s, err := StartSession(SessionConfig{
		ID:      1,
		Name:    "echo",
		Command: shellCmd("echo MANGO_PTY_HELLO"),
		Width:   80,
		Height:  24,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer s.Stop()

	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for echo session to exit")
	}

	// Give the PTY reader goroutine a moment to drain the final bytes into VT.
	deadline := time.Now().Add(2 * time.Second)
	found := false
	for time.Now().Before(deadline) {
		rendered := ansi.Strip(strings.Join(s.Render(0), "\n"))
		if strings.Contains(rendered, "MANGO_PTY_HELLO") {
			found = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !found {
		t.Fatalf("expected MANGO_PTY_HELLO in rendered output:\n%s", ansi.Strip(strings.Join(s.Render(0), "\n")))
	}

	if got := s.Status(time.Now()); got != StatusExited {
		t.Fatalf("Status = %v, want StatusExited", got)
	}
}

func TestSessionNonZeroExitIsFailed(t *testing.T) {
	s, err := StartSession(SessionConfig{
		ID:      2,
		Name:    "fail",
		Command: shellCmd("exit 7"),
		Width:   40,
		Height:  10,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer s.Stop()

	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for failing session")
	}
	if got := s.Status(time.Now()); got != StatusFailed {
		t.Fatalf("Status = %v, want StatusFailed", got)
	}
	if s.ExitCode() == 0 {
		t.Fatal("expected non-zero exit code")
	}
}

func TestSessionRunningToWaitingTransitionAndResize(t *testing.T) {
	cmd := shellCmd("echo ready; sleep 5")
	if runtime.GOOS == "windows" {
		cmd = []string{"cmd.exe", "/c", "echo ready & ping -n 6 127.0.0.1 >nul"}
	}
	s, err := StartSession(SessionConfig{
		ID:            3,
		Name:          "sleeper",
		Command:       cmd,
		Width:         60,
		Height:        15,
		IdleThreshold: 120 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer s.Stop()

	s.Resize(100, 30)
	if lines := s.Render(0); len(lines) != 30 {
		t.Fatalf("expected 30 rendered lines after Resize, got %d", len(lines))
	}

	// After IdleThreshold with no output, status should transition to StatusWaiting.
	time.Sleep(250 * time.Millisecond)
	if got := s.Status(time.Now()); got != StatusWaiting {
		t.Fatalf("Status = %v, want StatusWaiting after idle threshold", got)
	}

	// Sending input flips it immediately back to StatusRunning.
	_ = s.WriteInput([]byte("\r"))
	if got := s.Status(time.Now()); got != StatusRunning {
		t.Fatalf("Status = %v, want StatusRunning right after WriteInput", got)
	}
}

func TestSessionCursorState(t *testing.T) {
	emu := vt.NewSafeEmulator(80, 24)
	s := &Session{width: 80, height: 24, emu: emu}

	// Default cursor is visible blinking block at (0, 0).
	cur := s.Cursor()
	if !cur.Visible || cur.X != 0 || cur.Y != 0 || cur.Shape != tea.CursorBlock || !cur.Blink {
		t.Fatalf("initial cursor = %+v, want visible blinking block at (0,0)", cur)
	}

	// Writing text advances the cursor position.
	_, _ = emu.Write([]byte("hello\r\nabc"))
	cur = s.Cursor()
	if !cur.Visible || cur.X != 3 || cur.Y != 1 {
		t.Fatalf("after text cursor = %+v, want visible at (3,1)", cur)
	}

	// DECSCUSR steady bar (\x1b[6 q).
	_, _ = emu.Write([]byte("\x1b[6 q"))
	cur = s.Cursor()
	if cur.Shape != tea.CursorBar || cur.Blink {
		t.Fatalf("after DECSCUSR 6 cursor = %+v, want steady bar", cur)
	}

	// DECTCEM hide (\x1b[?25l) and show (\x1b[?25h).
	_, _ = emu.Write([]byte("\x1b[?25l"))
	if s.Cursor().Visible {
		t.Fatal("expected cursor hidden after CSI ?25l")
	}
	_, _ = emu.Write([]byte("\x1b[?25h"))
	if !s.Cursor().Visible {
		t.Fatal("expected cursor visible after CSI ?25h")
	}

	// Exited session hides cursor.
	s.exited = true
	if s.Cursor().Visible {
		t.Fatal("expected cursor hidden after session exits")
	}
}
