//go:build !windows

package proc

import (
	"os"
	"os/exec"
	"syscall"
)

// configure starts the program in its own process group, so the group can
// be killed as a whole.
func configure(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

func killTree(p *os.Process) error {
	return syscall.Kill(-p.Pid, syscall.SIGKILL)
}
