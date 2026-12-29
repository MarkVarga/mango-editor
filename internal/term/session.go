package term

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"
	"github.com/charmbracelet/x/xpty"
)

// Status represents the live lifecycle state of an embedded terminal or agent.
type Status int

const (
	// StatusRunning means the process is alive and has produced output recently
	// (or just received user input).
	StatusRunning Status = iota
	// StatusWaiting means the process is alive but has produced no output for
	// IdleThreshold, indicating it is likely waiting for user input.
	StatusWaiting
	// StatusExited means the process exited cleanly with code 0.
	StatusExited
	// StatusFailed means the process exited with a non-zero status or failed to start.
	StatusFailed
)

// DefaultIdleThreshold is how long a live session stays silent before switching
// from StatusRunning to StatusWaiting.
const DefaultIdleThreshold = 4 * time.Second

// DefaultScrollbackLines is the maximum number of off-screen history lines kept
// per session.
const DefaultScrollbackLines = 2000

// SessionConfig configures a new embedded PTY session.
type SessionConfig struct {
	ID            int
	Name          string
	PresetID      string
	Command       []string
	WorkDir       string
	IsAgent       bool
	Width         int
	Height        int
	IdleThreshold time.Duration
	Theme         Theme
	OnUpdate      func()
}

// Session owns one running (or exited) subprocess attached to a cross-platform
// PTY and backed by a concurrency-safe VT100/ANSI screen emulator.
type Session struct {
	ID       int
	PresetID string
	Command  []string
	WorkDir  string
	IsAgent  bool

	mu            sync.Mutex
	name          string
	width         int
	height        int
	theme         Theme
	idleThreshold time.Duration
	startedAt     time.Time
	lastOutputAt  time.Time
	endedAt       time.Time
	exited        bool
	exitCode      int
	startErr      error
	closed        bool

	pty    xpty.Pty
	emu    *vt.SafeEmulator
	cmd    *exec.Cmd
	cancel context.CancelFunc
	doneCh chan struct{}

	onUpdate func()
}

// StartSession launches cfg.Command inside a new PTY + VT emulator.
func StartSession(cfg SessionConfig) (*Session, error) {
	if len(cfg.Command) == 0 {
		return nil, errors.New("empty command")
	}
	w := max(10, cfg.Width)
	h := max(4, cfg.Height)
	idle := cfg.IdleThreshold
	if idle <= 0 {
		idle = DefaultIdleThreshold
	}

	p, err := xpty.NewPty(w, h)
	if err != nil {
		return nil, fmt.Errorf("create pty: %w", err)
	}

	emu := vt.NewSafeEmulator(w, h)
	emu.SetScrollbackSize(DefaultScrollbackLines)
	applyThemeToEmulator(emu, cfg.Theme)

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.Command(cfg.Command[0], cfg.Command[1:]...)
	if cfg.WorkDir != "" {
		cmd.Dir = cfg.WorkDir
	}
	cmd.Env = buildEnv(os.Environ(), cfg.Theme)
	configurePTYCommand(cmd)

	if err := p.Start(cmd); err != nil {
		cancel()
		_ = p.Close()
		return nil, fmt.Errorf("start %q: %w", cfg.Command[0], err)
	}

	now := time.Now()
	s := &Session{
		ID:            cfg.ID,
		PresetID:      cfg.PresetID,
		Command:       append([]string(nil), cfg.Command...),
		WorkDir:       cfg.WorkDir,
		IsAgent:       cfg.IsAgent,
		name:          cfg.Name,
		width:         w,
		height:        h,
		theme:         cfg.Theme,
		idleThreshold: idle,
		startedAt:     now,
		lastOutputAt:  now,
		pty:           p,
		emu:           emu,
		cmd:           cmd,
		cancel:        cancel,
		doneCh:        make(chan struct{}),
		onUpdate:      cfg.OnUpdate,
	}

	go s.readPTYLoop()
	go s.readVTResponsesLoop()
	go s.waitLoop(ctx)

	return s, nil
}

func applyThemeToEmulator(emu *vt.SafeEmulator, th Theme) {
	if emu == nil || !th.enabled() {
		return
	}
	if th.Foreground != nil {
		emu.SetForegroundColor(th.Foreground)
	}
	if th.Background != nil {
		emu.SetBackgroundColor(th.Background)
	}
	if !th.IsDark {
		for i, c := range lightANSI16 {
			emu.SetIndexedColor(i, c)
		}
	}
}

func buildEnv(base []string, th Theme) []string {
	out := make([]string, 0, len(base)+4)
	hasTerm := false
	hasColorTerm := false
	hasColorFGBG := false
	colorFGBG := ""
	if th.enabled() {
		if th.IsDark {
			colorFGBG = "COLORFGBG=15;0"
		} else {
			colorFGBG = "COLORFGBG=0;15"
		}
	}
	for _, kv := range base {
		switch {
		case strings.HasPrefix(kv, "TERM="):
			out = append(out, "TERM=xterm-256color")
			hasTerm = true
		case strings.HasPrefix(kv, "COLORTERM="):
			out = append(out, "COLORTERM=truecolor")
			hasColorTerm = true
		case colorFGBG != "" && strings.HasPrefix(kv, "COLORFGBG="):
			out = append(out, colorFGBG)
			hasColorFGBG = true
		default:
			out = append(out, kv)
		}
	}
	if !hasTerm {
		out = append(out, "TERM=xterm-256color")
	}
	if !hasColorTerm {
		out = append(out, "COLORTERM=truecolor")
	}
	if colorFGBG != "" && !hasColorFGBG {
		out = append(out, colorFGBG)
	}
	return out
}

func (s *Session) readPTYLoop() {
	buf := make([]byte, 16*1024)
	for {
		n, err := s.pty.Read(buf)
		if n > 0 {
			_, _ = s.emu.Write(buf[:n])
			s.mu.Lock()
			s.lastOutputAt = time.Now()
			cb := s.onUpdate
			s.mu.Unlock()
			if cb != nil {
				cb()
			}
		}
		if err != nil {
			return
		}
	}
}

// readVTResponsesLoop forwards emulator-generated replies (e.g. DSR cursor
// position reports) back into the PTY so interactive TUI agents don't stall.
func (s *Session) readVTResponsesLoop() {
	buf := make([]byte, 1024)
	for {
		n, err := s.emu.Read(buf)
		if n > 0 {
			_, _ = s.pty.Write(buf[:n])
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			return
		}
	}
}

func (s *Session) waitLoop(ctx context.Context) {
	defer close(s.doneCh)
	err := xpty.WaitProcess(ctx, s.cmd)
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else if !errors.Is(err, context.Canceled) {
			code = 1
		}
	}

	s.mu.Lock()
	s.exited = true
	s.exitCode = code
	s.endedAt = time.Now()
	cb := s.onUpdate
	s.mu.Unlock()

	if cb != nil {
		cb()
	}
}

// Name returns the display name of the session.
func (s *Session) Name() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.name
}

// SetName renames the session.
func (s *Session) SetName(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.name = name
}

// Status computes the current lifecycle status at time now.
func (s *Session) Status(now time.Time) Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited {
		if s.exitCode == 0 {
			return StatusExited
		}
		return StatusFailed
	}
	if !s.lastOutputAt.IsZero() && now.Sub(s.lastOutputAt) >= s.idleThreshold {
		return StatusWaiting
	}
	return StatusRunning
}

// ExitCode returns the process exit code (valid when Exited is true).
func (s *Session) ExitCode() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitCode
}

// Elapsed returns the runtime duration of the session.
func (s *Session) Elapsed(now time.Time) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited && !s.endedAt.IsZero() {
		return max(0, s.endedAt.Sub(s.startedAt))
	}
	return max(0, now.Sub(s.startedAt))
}

// Done returns a channel that closes when the subprocess exits.
func (s *Session) Done() <-chan struct{} {
	return s.doneCh
}

// WriteInput sends user keystrokes/bytes to the PTY and marks the session active.
func (s *Session) WriteInput(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	s.mu.Lock()
	if s.exited || s.closed {
		s.mu.Unlock()
		return nil
	}
	s.lastOutputAt = time.Now()
	pty := s.pty
	s.mu.Unlock()
	_, err := pty.Write(p)
	return err
}

// Paste sends pasted text to the embedded terminal, automatically wrapping it
// in bracketed paste sequences if the running program enabled bracketed paste.
func (s *Session) Paste(text string) error {
	if s == nil || text == "" {
		return nil
	}
	s.mu.Lock()
	if s.exited || s.closed {
		s.mu.Unlock()
		return nil
	}
	s.lastOutputAt = time.Now()
	emu := s.emu
	s.mu.Unlock()
	emu.Paste(text)
	return nil
}

// ExtractText returns the plain text selected in the terminal viewport at
// scrollOffset from (startRow, startCol) to (endRow, endCol), inclusive of both
// endpoints. Trailing blank cells on each line are trimmed.
func (s *Session) ExtractText(scrollOffset, startRow, startCol, endRow, endCol int) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	w := s.width
	h := s.height
	emu := s.emu
	s.mu.Unlock()
	if emu == nil || w <= 0 || h <= 0 {
		return ""
	}

	if startRow > endRow || (startRow == endRow && startCol > endCol) {
		startRow, endRow = endRow, startRow
		startCol, endCol = endCol, startCol
	}
	startRow = max(0, min(startRow, h-1))
	endRow = max(0, min(endRow, h-1))
	startCol = max(0, min(startCol, w-1))
	endCol = max(0, min(endCol, w-1))

	sbLen := 0
	if scrollOffset > 0 && !emu.IsAltScreen() {
		sbLen = emu.ScrollbackLen()
		if scrollOffset > sbLen {
			scrollOffset = sbLen
		}
	} else {
		scrollOffset = 0
	}

	cellAt := func(row, col int) *uv.Cell {
		if scrollOffset > 0 && row < scrollOffset {
			return emu.ScrollbackCellAt(col, sbLen-scrollOffset+row)
		}
		return emu.CellAt(col, row-scrollOffset)
	}

	lines := make([]string, 0, endRow-startRow+1)
	for r := startRow; r <= endRow; r++ {
		c0, c1 := 0, w-1
		if r == startRow {
			c0 = startCol
		}
		if r == endRow {
			c1 = endCol
		}
		var sb strings.Builder
		for c := c0; c <= c1; c++ {
			cell := cellAt(r, c)
			if cell == nil {
				sb.WriteByte(' ')
				continue
			}
			if cell.Width == 0 {
				continue
			}
			if cell.Content == "" {
				sb.WriteByte(' ')
			} else {
				sb.WriteString(cell.Content)
			}
		}
		lines = append(lines, strings.TrimRight(sb.String(), " "))
	}
	return strings.Join(lines, "\n")
}

// Resize updates both the PTY window size and the VT emulator dimensions.
func (s *Session) Resize(w, h int) {
	w = max(10, w)
	h = max(4, h)
	s.mu.Lock()
	if s.width == w && s.height == h {
		s.mu.Unlock()
		return
	}
	s.width = w
	s.height = h
	pty := s.pty
	emu := s.emu
	exited := s.exited
	s.mu.Unlock()

	emu.Resize(w, h)
	if !exited && pty != nil {
		_ = pty.Resize(w, h)
	}
}

// ScrollbackLen returns how many lines are currently stored in scrollback.
func (s *Session) ScrollbackLen() int {
	if s.emu.IsAltScreen() {
		return 0
	}
	return s.emu.ScrollbackLen()
}

// SetTheme updates the session's canvas colors and light/dark mode contrast
// handling, updating the VT emulator's OSC 10/11 default colors as well.
func (s *Session) SetTheme(th Theme) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.theme = th
	emu := s.emu
	s.mu.Unlock()
	applyThemeToEmulator(emu, th)
}

// HasTheme reports whether the session renders with explicit theme canvas colors.
func (s *Session) HasTheme() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.theme.enabled()
}

// Render returns the styled ANSI lines for the terminal viewport.
// scrollOffset == 0 renders the live screen; scrollOffset > 0 scrolls up into
// the scrollback history (when not in alternate screen mode).
func (s *Session) Render(scrollOffset int) []string {
	s.mu.Lock()
	w := s.width
	h := s.height
	th := s.theme
	s.mu.Unlock()

	if th.enabled() {
		return s.renderThemed(w, h, scrollOffset, th)
	}

	live := strings.Split(s.emu.Render(), "\n")
	if len(live) > h {
		live = live[:h]
	}
	for len(live) < h {
		live = append(live, "")
	}

	if scrollOffset <= 0 || s.emu.IsAltScreen() {
		return live
	}

	sb := s.emu.Scrollback()
	sbLen := sb.Len()
	if sbLen == 0 {
		return live
	}
	if scrollOffset > sbLen {
		scrollOffset = sbLen
	}

	out := make([]string, 0, h)
	start := sbLen - scrollOffset
	for i := start; i < sbLen && len(out) < h; i++ {
		line := sb.Line(i)
		out = append(out, line.Render())
	}
	for i := 0; i < len(live) && len(out) < h; i++ {
		out = append(out, live[i])
	}
	return out
}

func (s *Session) renderThemed(w, h, scrollOffset int, th Theme) []string {
	out := make([]string, 0, h)
	if scrollOffset > 0 && !s.emu.IsAltScreen() {
		sbLen := s.emu.ScrollbackLen()
		if sbLen > 0 {
			if scrollOffset > sbLen {
				scrollOffset = sbLen
			}
			start := sbLen - scrollOffset
			for i := start; i < sbLen && len(out) < h; i++ {
				rowIdx := i
				out = append(out, renderThemedRow(w, func(x int) *uv.Cell {
					return s.emu.ScrollbackCellAt(x, rowIdx)
				}, th))
			}
		}
	}
	for y := 0; y < h && len(out) < h; y++ {
		rowIdx := y
		out = append(out, renderThemedRow(w, func(x int) *uv.Cell {
			return s.emu.CellAt(x, rowIdx)
		}, th))
	}
	return out
}

// RenderAll returns all scrollback lines followed by all live screen lines so
// callers can freeze a complete snapshot for cursor traversal and selection.
func (s *Session) RenderAll() []string {
	s.mu.Lock()
	w := s.width
	h := s.height
	th := s.theme
	s.mu.Unlock()

	var out []string
	if !s.emu.IsAltScreen() {
		if th.enabled() {
			sbLen := s.emu.ScrollbackLen()
			for i := 0; i < sbLen; i++ {
				rowIdx := i
				out = append(out, renderThemedRow(w, func(x int) *uv.Cell {
					return s.emu.ScrollbackCellAt(x, rowIdx)
				}, th))
			}
		} else {
			sb := s.emu.Scrollback()
			for i := 0; i < sb.Len(); i++ {
				out = append(out, sb.Line(i).Render())
			}
		}
	}
	if th.enabled() {
		for y := 0; y < h; y++ {
			rowIdx := y
			out = append(out, renderThemedRow(w, func(x int) *uv.Cell {
				return s.emu.CellAt(x, rowIdx)
			}, th))
		}
	} else {
		live := strings.Split(s.emu.Render(), "\n")
		if len(live) > h {
			live = live[:h]
		}
		out = append(out, live...)
		for i := len(live); i < h; i++ {
			out = append(out, "")
		}
	}
	return out
}

// CursorState describes the embedded terminal's current cursor position,
// visibility, shape, blink, and optional color.
type CursorState struct {
	X       int
	Y       int
	Visible bool
	Shape   tea.CursorShape
	Blink   bool
	Color   color.Color
}

// Cursor returns the current VT cursor state for the live screen.
func (s *Session) Cursor() CursorState {
	if s == nil {
		return CursorState{}
	}
	s.mu.Lock()
	exited := s.exited || s.closed
	emu := s.emu
	s.mu.Unlock()
	if exited || emu == nil {
		return CursorState{}
	}
	pos := emu.CursorPosition()
	style, blink := emu.CursorStyle()
	return CursorState{
		X:       pos.X,
		Y:       pos.Y,
		Visible: !emu.CursorHidden(),
		Shape:   mapCursorStyle(style),
		Blink:   blink,
		Color:   emu.CursorColor(),
	}
}

func mapCursorStyle(style vt.CursorStyle) tea.CursorShape {
	switch style {
	case vt.CursorUnderline:
		return tea.CursorUnderline
	case vt.CursorBar:
		return tea.CursorBar
	default:
		return tea.CursorBlock
	}
}

// Stop terminates the subprocess and closes the PTY. Safe to call multiple times.
func (s *Session) Stop() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	cancel := s.cancel
	cmd := s.cmd
	pty := s.pty
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if pty != nil {
		_ = pty.Close()
	}
	if s.doneCh != nil {
		select {
		case <-s.doneCh:
		case <-time.After(500 * time.Millisecond):
		}
	}
}
