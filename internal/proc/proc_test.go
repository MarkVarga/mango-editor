package proc

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestMain doubles as the helper processes: "parent" starts a "child" that
// writes a heartbeat file every 20 ms until killed.
func TestMain(m *testing.M) {
	switch os.Getenv("MANGO_PROC") {
	case "parent":
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "MANGO_PROC=child")
		child.Start()
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "child":
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); {
			os.WriteFile(os.Getenv("MANGO_HEARTBEAT"), []byte(time.Now().Format(time.RFC3339Nano)), 0o644)
			time.Sleep(20 * time.Millisecond)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func startTree(t *testing.T, ctx context.Context) (*exec.Cmd, string) {
	t.Helper()
	beat := filepath.Join(t.TempDir(), "heartbeat")
	cmd := CommandContext(ctx, os.Args[0])
	cmd.Env = append(os.Environ(), "MANGO_PROC=parent", "MANGO_HEARTBEAT="+beat)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; {
		if _, err := os.Stat(beat); err == nil {
			return cmd, beat
		}
		if time.Now().After(deadline) {
			t.Fatal("child never started")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func assertStopped(t *testing.T, beat string) {
	t.Helper()
	time.Sleep(200 * time.Millisecond) // let a dying child finish its last write
	// Compare modification times: content can read empty mid-write.
	before, err1 := os.Stat(beat)
	time.Sleep(300 * time.Millisecond)
	after, err2 := os.Stat(beat)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("the child process is still running")
	}
}

func TestKillTreeStopsChildren(t *testing.T) {
	cmd, beat := startTree(t, context.Background())
	if err := KillTree(cmd.Process); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
	assertStopped(t, beat)
}

func TestCancelledContextStopsChildren(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd, beat := startTree(t, ctx)
	cancel()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Wait did not return after cancel")
	}
	assertStopped(t, beat)
}
