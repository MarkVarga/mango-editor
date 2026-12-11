//go:build unix

package term

import (
	"os/exec"
	"syscall"
)

// configurePTYCommand puts the child process in its own session with the PTY
// slave (fd 0 / stdin) as its controlling terminal so the kernel PTY line
// discipline delivers Ctrl+C (SIGINT), Ctrl+\ (SIGQUIT), and Ctrl+Z (SIGTSTP)
// to the foreground process group and interactive shells have full job control.
func configurePTYCommand(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
	cmd.SysProcAttr.Setctty = true
	cmd.SysProcAttr.Ctty = 0
}
