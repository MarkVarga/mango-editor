package proc

import (
	"os"
	"os/exec"
	"strconv"
)

func configure(cmd *exec.Cmd) {}

// killTree uses taskkill /T, which follows the parent links Windows keeps
// for every process (cmd.exe -> node.exe ...).
func killTree(p *os.Process) error {
	return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run()
}
