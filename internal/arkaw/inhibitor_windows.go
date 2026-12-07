//go:build windows

package arkaw

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
)

const (
	esContinuous      = 0x80000000
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002
)

// windowsInhibitor runs SetThreadExecutionState on a single locked OS thread
// because Windows tracks thread execution state per-thread.
type windowsInhibitor struct {
	once  sync.Once
	reqCh chan windowsReq
	proc  *syscall.LazyProc
}

type windowsReq struct {
	flags uintptr
	reply chan error
}

func newPlatformInhibitor() Inhibitor {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	proc := kernel32.NewProc("SetThreadExecutionState")
	if err := proc.Find(); err != nil {
		return noopInhibitor{}
	}
	return &windowsInhibitor{proc: proc}
}

func (w *windowsInhibitor) startWorker() {
	w.once.Do(func() {
		w.reqCh = make(chan windowsReq)
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			for req := range w.reqCh {
				r1, _, err := w.proc.Call(req.flags)
				if r1 == 0 {
					req.reply <- fmt.Errorf("SetThreadExecutionState: %w", err)
				} else {
					req.reply <- nil
				}
			}
		}()
	})
}

func (w *windowsInhibitor) call(flags uintptr) error {
	w.startWorker()
	reply := make(chan error, 1)
	w.reqCh <- windowsReq{flags: flags, reply: reply}
	return <-reply
}

func (w *windowsInhibitor) Acquire() error {
	return w.call(esContinuous | esSystemRequired | esDisplayRequired)
}

func (w *windowsInhibitor) Release() error {
	return w.call(esContinuous)
}

func (w *windowsInhibitor) Backend() string {
	return "windows-exec-state"
}
