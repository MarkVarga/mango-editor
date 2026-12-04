package install

import (
	"os"
	"testing"
	"time"
)

// TestMain lets a test run a copy of this binary as a long-running process
// (standing in for a language server that keeps its folder in use).
func TestMain(m *testing.M) {
	if os.Getenv("MANGO_HOLD") == "1" {
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}
