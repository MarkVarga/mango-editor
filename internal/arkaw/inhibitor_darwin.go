//go:build darwin

package arkaw

import (
	"os"
	"os/exec"
	"strconv"
	"sync"
)

type darwinInhibitor struct {
	mu   sync.Mutex
	path string
	cmd  *exec.Cmd
}

func newPlatformInhibitor() Inhibitor {
	p, err := exec.LookPath("caffeinate")
	if err != nil {
		return noopInhibitor{}
	}
	return &darwinInhibitor{path: p}
}

func (d *darwinInhibitor) Acquire() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cmd != nil {
		return nil
	}
	// -d prevents display sleep, -i prevents idle system sleep,
	// -w <pid> guarantees caffeinate exits automatically if mg crashes.
	cmd := exec.Command(d.path, "-di", "-w", strconv.Itoa(os.Getpid()))
	if err := cmd.Start(); err != nil {
		return err
	}
	d.cmd = cmd
	go func() { _ = cmd.Wait() }()
	return nil
}

func (d *darwinInhibitor) Release() error {
	d.mu.Lock()
	cmd := d.cmd
	d.cmd = nil
	d.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	_ = cmd.Process.Kill()
	return nil
}

func (d *darwinInhibitor) Backend() string {
	return "caffeinate"
}
