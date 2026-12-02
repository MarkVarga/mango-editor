// Package proc starts and stops external programs together with every
// process they start (npm.cmd -> node.exe, shells, language servers).
package proc

import (
	"context"
	"os"
	"os/exec"
	"time"
)

// Configure prepares cmd so that KillTree(cmd.Process) stops its whole
// process tree. Call before Start.
func Configure(cmd *exec.Cmd) {
	configure(cmd)
	// A grandchild that inherited the output pipes could keep Wait waiting.
	cmd.WaitDelay = 3 * time.Second
}

// CommandContext is exec.CommandContext whose cancellation stops the whole
// process tree, not just the direct child.
func CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	Configure(cmd)
	cmd.Cancel = func() error { return KillTree(cmd.Process) }
	return cmd
}

// KillTree stops p and every process it started.
func KillTree(p *os.Process) error {
	if p == nil {
		return nil
	}
	err := killTree(p)
	p.Kill() // in case the tree kill missed the root
	return err
}
