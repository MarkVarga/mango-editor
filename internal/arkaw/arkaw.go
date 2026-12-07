// Package arkaw implements ARKAW Mode ("Agents Running Keep AWake") using
// pure-Go OS-native sleep and display inhibitors with zero CGO dependencies.
package arkaw

import (
	"strings"
	"sync"
	"time"
)

// Mode controls when ARKAW holds an OS sleep/display inhibitor.
type Mode string

const (
	// ModeAuto acquires the inhibitor whenever at least one agent session is
	// actively running, and releases it after GracePeriod once all are idle/exited.
	ModeAuto Mode = "auto"
	// ModeOn forces the inhibitor to stay active regardless of agent activity.
	ModeOn Mode = "on"
	// ModeOff disables keep-awake completely.
	ModeOff Mode = "off"
)

// DefaultGracePeriod is how long ModeAuto waits after the last running agent
// goes idle or exits before releasing the OS wake lock, avoiding rapid flapping
// between agent turns.
const DefaultGracePeriod = 15 * time.Second

// ParseMode normalizes a string into a valid Mode, defaulting to ModeAuto.
func ParseMode(s string) Mode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "on", "always", "true":
		return ModeOn
	case "off", "never", "false":
		return ModeOff
	default:
		return ModeAuto
	}
}

// String returns the canonical config value for m.
func (m Mode) String() string {
	switch m {
	case ModeOn, ModeOff:
		return string(m)
	default:
		return string(ModeAuto)
	}
}

// Label returns a concise human-readable label for UI status messages.
func (m Mode) Label() string {
	switch m {
	case ModeOn:
		return "ON"
	case ModeOff:
		return "OFF"
	default:
		return "AUTO"
	}
}

// Inhibitor is implemented by OS-specific sleep/display wake-lock backends.
type Inhibitor interface {
	Acquire() error
	Release() error
	Backend() string
}

type noopInhibitor struct{}

func (noopInhibitor) Acquire() error  { return nil }
func (noopInhibitor) Release() error  { return nil }
func (noopInhibitor) Backend() string { return "noop" }

// Manager coordinates ARKAW state transitions and owns the OS inhibitor.
type Manager struct {
	mu           sync.Mutex
	mode         Mode
	inh          Inhibitor
	gracePeriod  time.Duration
	activeAgents int
	holding      bool
	releaseAt    time.Time // non-zero while waiting out grace period
	lastErr      error
	closed       bool
}

// New creates a Manager backed by the current platform's native inhibitor.
func New(mode Mode) *Manager {
	return NewWithInhibitor(mode, newPlatformInhibitor())
}

// NewWithInhibitor creates a Manager with a custom Inhibitor (useful for tests).
func NewWithInhibitor(mode Mode, inh Inhibitor) *Manager {
	if inh == nil {
		inh = noopInhibitor{}
	}
	m := &Manager{
		mode:        ParseMode(string(mode)),
		inh:         inh,
		gracePeriod: DefaultGracePeriod,
	}
	if m.mode == ModeOn {
		_ = m.syncLocked(time.Now())
	}
	return m
}

// SetGracePeriod overrides the idle release grace period (mainly for tests).
func (m *Manager) SetGracePeriod(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d < 0 {
		d = 0
	}
	m.gracePeriod = d
}

// Mode returns the current ARKAW mode.
func (m *Manager) Mode() Mode {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mode
}

// Holding reports whether an OS wake lock is currently acquired.
func (m *Manager) Holding() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.holding
}

// ActiveAgents returns the last reported running-agent count.
func (m *Manager) ActiveAgents() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeAgents
}

// Backend returns the name of the active OS inhibitor backend.
func (m *Manager) Backend() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inh.Backend()
}

// LastError returns the most recent error from Acquire/Release, if any.
func (m *Manager) LastError() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastErr
}

// SetMode changes the ARKAW mode and reconciles the OS inhibitor immediately.
func (m *Manager) SetMode(mode Mode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.mode = ParseMode(string(mode))
	m.releaseAt = time.Time{}
	return m.syncLocked(time.Now())
}

// CycleMode cycles ModeAuto -> ModeOn -> ModeOff -> ModeAuto.
func (m *Manager) CycleMode() (Mode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return m.mode, nil
	}
	switch m.mode {
	case ModeAuto:
		m.mode = ModeOn
	case ModeOn:
		m.mode = ModeOff
	default:
		m.mode = ModeAuto
	}
	m.releaseAt = time.Time{}
	err := m.syncLocked(time.Now())
	return m.mode, err
}

// SetActiveAgents updates the number of currently running agents and reconciles
// the inhibitor according to the current mode and grace period.
func (m *Manager) SetActiveAgents(n int, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	if n < 0 {
		n = 0
	}
	prev := m.activeAgents
	m.activeAgents = n
	if n > 0 {
		m.releaseAt = time.Time{}
	} else if prev > 0 && m.mode == ModeAuto && m.holding && m.gracePeriod > 0 {
		m.releaseAt = now.Add(m.gracePeriod)
		return nil
	}
	return m.syncLocked(now)
}

// Tick checks whether an active grace period has elapsed and releases the lock.
func (m *Manager) Tick(now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.releaseAt.IsZero() {
		return nil
	}
	if !now.Before(m.releaseAt) {
		m.releaseAt = time.Time{}
		return m.syncLocked(now)
	}
	return nil
}

// Close releases any held wake lock and marks the manager closed. Safe to call
// multiple times.
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	m.releaseAt = time.Time{}
	if !m.holding {
		return nil
	}
	err := m.inh.Release()
	m.holding = false
	m.lastErr = err
	return err
}

func (m *Manager) syncLocked(now time.Time) error {
	want := false
	switch m.mode {
	case ModeOn:
		want = true
	case ModeOff:
		want = false
	case ModeAuto:
		if m.activeAgents > 0 {
			want = true
		} else if !m.releaseAt.IsZero() && now.Before(m.releaseAt) {
			want = true
		}
	}

	if want == m.holding {
		return nil
	}
	if want {
		if err := m.inh.Acquire(); err != nil {
			m.lastErr = err
			return err
		}
		m.holding = true
		m.lastErr = nil
		return nil
	}
	if err := m.inh.Release(); err != nil {
		m.lastErr = err
		m.holding = false
		return err
	}
	m.holding = false
	m.lastErr = nil
	return nil
}
