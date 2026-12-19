package term

import (
	"image/color"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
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

func TestLightModeTerminalContrast(t *testing.T) {
	lightBg := color.RGBA{R: 0xF5, G: 0xF2, B: 0xEA, A: 0xFF} // Mango Sunlit Parchment
	lightFg := color.RGBA{R: 0x1C, G: 0x1B, B: 0x18, A: 0xFF}
	lightTheme := Theme{IsDark: false, Foreground: lightFg, Background: lightBg}

	// 1. Default unstyled text uses theme fg/bg.
	st := adaptCellStyle(uv.Style{}, lightTheme)
	if toRGBA(st.Fg) != lightFg || toRGBA(st.Bg) != lightBg {
		t.Fatalf("default cell = (%v, %v), want (%v, %v)", st.Fg, st.Bg, lightFg, lightBg)
	}

	// 2. Every ANSI 16 color (including white=7, bright white=15, yellow=3, bright gray=8)
	// achieves readable contrast (>= 4.0) on light parchment background.
	for i := 0; i < 16; i++ {
		got := adaptCellStyle(uv.Style{Fg: ansi.BasicColor(i)}, lightTheme)
		ratio := contrastRatio(toRGBA(got.Fg), lightBg)
		if ratio < 4.0 {
			t.Fatalf("ANSI color %d contrast = %.2f (fg=%v on bg=%v), want >= 4.0", i, ratio, got.Fg, lightBg)
		}
	}

	// 3. Low-contrast TrueColor (e.g. near-white #EEEEEE or pale yellow #FFFFAA from a dark-assuming CLI)
	// is darkened to >= 4.5 contrast against lightBg.
	for _, c := range []color.RGBA{
		{R: 0xEE, G: 0xEE, B: 0xEE, A: 0xFF},
		{R: 0xFF, G: 0xFF, B: 0xAA, A: 0xFF},
		{R: 0xA0, G: 0xE0, B: 0xFF, A: 0xFF},
	} {
		got := adaptCellStyle(uv.Style{Fg: c}, lightTheme)
		ratio := contrastRatio(toRGBA(got.Fg), lightBg)
		if ratio < 4.5 {
			t.Fatalf("TrueColor %v contrast = %.2f (adapted=%v), want >= 4.5", c, ratio, got.Fg)
		}
	}

	// 4. White text on an explicit dark blue background stays light and readable.
	darkBlue := color.RGBA{R: 0x10, G: 0x20, B: 0x80, A: 0xFF}
	white := color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	gotExplicit := adaptCellStyle(uv.Style{Fg: white, Bg: darkBlue}, lightTheme)
	if toRGBA(gotExplicit.Fg) != white || toRGBA(gotExplicit.Bg) != darkBlue {
		t.Fatalf("explicit dark-bg badge modified: fg=%v bg=%v", gotExplicit.Fg, gotExplicit.Bg)
	}

	// 5. Reverse video on default fg/bg swaps to light text on dark ink.
	gotRev := adaptCellStyle(uv.Style{Attrs: uv.AttrReverse}, lightTheme)
	if toRGBA(gotRev.Bg) != lightFg || toRGBA(gotRev.Fg) != lightBg {
		t.Fatalf("reverse cell = (fg=%v, bg=%v), want (fg=%v, bg=%v)", gotRev.Fg, gotRev.Bg, lightBg, lightFg)
	}

	// 6. Dark mode leaves explicit bright colors untouched.
	darkTheme := Theme{
		IsDark:     true,
		Foreground: color.RGBA{R: 0xED, G: 0xE6, B: 0xDC, A: 0xFF},
		Background: color.RGBA{R: 0x19, G: 0x16, B: 0x1D, A: 0xFF},
	}
	gotDark := adaptCellStyle(uv.Style{Fg: ansi.BasicColor(15)}, darkTheme)
	if gotDark.Fg != ansi.BasicColor(15) {
		t.Fatalf("dark mode altered bright white: got %v", gotDark.Fg)
	}

	// 7. End-to-end Session.Render with light theme emits themed ANSI output and sets emulator colors.
	emu := vt.NewSafeEmulator(20, 4)
	s := &Session{width: 20, height: 4, emu: emu}
	s.SetTheme(lightTheme)
	if toRGBA(emu.BackgroundColor()) != lightBg || toRGBA(emu.ForegroundColor()) != lightFg {
		t.Fatalf("emulator colors not updated: fg=%v bg=%v", emu.ForegroundColor(), emu.BackgroundColor())
	}
	_, _ = emu.Write([]byte("\x1b[97mBRIGHT\x1b[39m DEF"))
	lines := s.Render(0)
	if len(lines) != 4 {
		t.Fatalf("Render len = %d, want 4", len(lines))
	}
	plain := ansi.Strip(lines[0])
	if !strings.HasPrefix(plain, "BRIGHT DEF") {
		t.Fatalf("rendered text = %q, want prefix 'BRIGHT DEF'", plain)
	}
	// Must contain the light background RGB (245;242;234) and dark ink foreground (28;27;24),
	// and must not contain raw bright-white SGR 97.
	if !strings.Contains(lines[0], "48;2;245;242;234") {
		t.Fatalf("expected light canvas background in %q", lines[0])
	}
	if !strings.Contains(lines[0], "38;2;28;27;24") {
		t.Fatalf("expected dark ink foreground in %q", lines[0])
	}
	if strings.Contains(lines[0], "\x1b[97m") {
		t.Fatalf("unexpected unadapted bright white SGR 97 in %q", lines[0])
	}
}

func TestSessionCtrlCInterruptsChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix PTY controlling-terminal SIGINT test")
	}
	sh, _ := DefaultShell()
	s, err := StartSession(SessionConfig{
		ID:      1,
		Name:    "Shell",
		Command: []string{sh, "-c", "sleep 30"},
		Width:   80,
		Height:  24,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer s.Stop()

	// Give the child shell + sleep a moment to start in the PTY foreground group.
	time.Sleep(150 * time.Millisecond)

	// Send Ctrl+C (0x03) through the PTY master; the kernel line discipline
	// must deliver SIGINT to the foreground process group and terminate sleep.
	if err := s.WriteInput(EncodeKey(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})); err != nil {
		t.Fatalf("WriteInput Ctrl+C: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if st := s.Status(time.Now()); st == StatusExited || st == StatusFailed {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("child did not exit after Ctrl+C (status=%v)", s.Status(time.Now()))
}

func TestSessionExtractTextAndPaste(t *testing.T) {
	emu := vt.NewSafeEmulator(40, 6)
	s := &Session{width: 40, height: 6, emu: emu}
	_, _ = emu.Write([]byte("hello world\r\nsecond line here\r\nthird"))

	// Single-line extraction.
	if got := s.ExtractText(0, 0, 6, 0, 10); got != "world" {
		t.Fatalf("single-line ExtractText = %q, want %q", got, "world")
	}
	// Reversed endpoints produce the same text.
	if got := s.ExtractText(0, 0, 10, 0, 6); got != "world" {
		t.Fatalf("reversed ExtractText = %q, want %q", got, "world")
	}
	// Multi-line extraction trims trailing empty cells.
	if got := s.ExtractText(0, 0, 6, 1, 5); got != "world\nsecond" {
		t.Fatalf("multi-line ExtractText = %q, want %q", got, "world\nsecond")
	}

	// Paste forwards bytes through the emulator response pipe (and wraps when
	// bracketed paste mode ?2004h is enabled).
	_, _ = emu.Write([]byte("\x1b[?2004h"))
	gotCh := make(chan string, 1)
	go func() {
		buf := make([]byte, 256)
		n, _ := emu.Read(buf)
		gotCh <- string(buf[:n])
	}()
	if err := s.Paste("pasted text"); err != nil {
		t.Fatalf("Paste: %v", err)
	}
	select {
	case got := <-gotCh:
		if got != "\x1b[200~pasted text\x1b[201~" {
			t.Fatalf("bracketed paste = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for emulator paste output")
	}
}
