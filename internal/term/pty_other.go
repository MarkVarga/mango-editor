//go:build !unix

package term

import "os/exec"

func configurePTYCommand(cmd *exec.Cmd) {}
