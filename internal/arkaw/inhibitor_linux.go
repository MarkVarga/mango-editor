//go:build linux || android

package arkaw

import (
	"io"
	"os"
	"os/exec"
	"sync"
)

func newPlatformInhibitor() Inhibitor {
	if os.Getenv("TERMUX_VERSION") != "" {
		if lockPath, err := exec.LookPath("termux-wake-lock"); err == nil {
			unlockPath, _ := exec.LookPath("termux-wake-unlock")
			return &termuxInhibitor{lockPath: lockPath, unlockPath: unlockPath}
		}
	}
	if p, err := exec.LookPath("systemd-inhibit"); err == nil {
		return &systemdInhibitor{path: p}
	}
	return noopInhibitor{}
}

type termuxInhibitor struct {
	lockPath   string
	unlockPath string
}

func (t *termuxInhibitor) Acquire() error {
	return exec.Command(t.lockPath).Run()
}

func (t *termuxInhibitor) Release() error {
	if t.unlockPath == "" {
		return nil
	}
	return exec.Command(t.unlockPath).Run()
}

func (t *termuxInhibitor) Backend() string {
	return "termux-wake-lock"
}

type systemdInhibitor struct {
	mu    sync.Mutex
	path  string
	cmd   *exec.Cmd
	stdin io.WriteCloser
}

func (s *systemdInhibitor) Acquire() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != nil {
		return nil
	}
	// Run `cat` under systemd-inhibit with an open stdin pipe: closing stdin
	// (or crashing mg) sends EOF to cat so systemd releases the lock cleanly.
	cmd := exec.Command(
		s.path,
		"--what=idle:sleep",
		"--who=Mango Editor",
		"--why=ARKAW: Agents running",
		"--mode=block",
		"cat",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}
	s.cmd = cmd
	s.stdin = stdin
	go func() { _ = cmd.Wait() }()
	return nil
}

func (s *systemdInhibitor) Release() error {
	s.mu.Lock()
	cmd := s.cmd
	stdin := s.stdin
	s.cmd = nil
	s.stdin = nil
	s.mu.Unlock()
	if stdin != nil {
		_ = stdin.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	return nil
}

func (s *systemdInhibitor) Backend() string {
	return "systemd-inhibit"
}
