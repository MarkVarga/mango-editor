package arkaw

import (
	"errors"
	"testing"
	"time"
)

type fakeInhibitor struct {
	acquires int
	releases int
	acqErr   error
	relErr   error
}

func (f *fakeInhibitor) Acquire() error {
	f.acquires++
	return f.acqErr
}

func (f *fakeInhibitor) Release() error {
	f.releases++
	return f.relErr
}

func (f *fakeInhibitor) Backend() string { return "fake" }

func TestParseMode(t *testing.T) {
	cases := map[string]Mode{
		"":       ModeAuto,
		"auto":   ModeAuto,
		"AUTO":   ModeAuto,
		"on":     ModeOn,
		"always": ModeOn,
		"off":    ModeOff,
		"never":  ModeOff,
		"weird":  ModeAuto,
	}
	for in, want := range cases {
		if got := ParseMode(in); got != want {
			t.Errorf("ParseMode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAutoModeAcquireGraceAndRelease(t *testing.T) {
	inh := &fakeInhibitor{}
	mgr := NewWithInhibitor(ModeAuto, inh)
	mgr.SetGracePeriod(10 * time.Second)

	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	if mgr.Holding() {
		t.Fatal("should not hold initially with 0 agents")
	}

	// Agent starts running -> acquire immediately.
	if err := mgr.SetActiveAgents(1, t0); err != nil {
		t.Fatalf("SetActiveAgents(1): %v", err)
	}
	if !mgr.Holding() || inh.acquires != 1 {
		t.Fatalf("expected holding with 1 acquire, got holding=%v acquires=%d", mgr.Holding(), inh.acquires)
	}

	// Second agent starts -> already holding, no extra acquire.
	_ = mgr.SetActiveAgents(2, t0.Add(time.Second))
	if inh.acquires != 1 {
		t.Fatalf("expected 1 acquire, got %d", inh.acquires)
	}

	// All agents go idle -> stays held during grace period.
	_ = mgr.SetActiveAgents(0, t0.Add(2*time.Second))
	if !mgr.Holding() || inh.releases != 0 {
		t.Fatalf("expected still holding during grace period")
	}

	// Before grace period elapses -> still holding.
	_ = mgr.Tick(t0.Add(11 * time.Second))
	if !mgr.Holding() || inh.releases != 0 {
		t.Fatalf("expected still holding at t+11s (grace ends at t+12s)")
	}

	// At grace expiry -> released.
	_ = mgr.Tick(t0.Add(12 * time.Second))
	if mgr.Holding() || inh.releases != 1 {
		t.Fatalf("expected released at t+12s, holding=%v releases=%d", mgr.Holding(), inh.releases)
	}
}

func TestAutoModeResumeDuringGraceCancelsRelease(t *testing.T) {
	inh := &fakeInhibitor{}
	mgr := NewWithInhibitor(ModeAuto, inh)
	mgr.SetGracePeriod(10 * time.Second)

	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	_ = mgr.SetActiveAgents(1, t0)
	_ = mgr.SetActiveAgents(0, t0.Add(time.Second))
	// Agent resumes before grace ends.
	_ = mgr.SetActiveAgents(1, t0.Add(5*time.Second))
	_ = mgr.Tick(t0.Add(20 * time.Second))

	if !mgr.Holding() || inh.releases != 0 {
		t.Fatalf("expected wake lock to stay held when agent resumed during grace")
	}
}

func TestCycleModeAndClose(t *testing.T) {
	inh := &fakeInhibitor{}
	mgr := NewWithInhibitor(ModeAuto, inh)

	// auto -> on (acquires even with 0 agents)
	mode, err := mgr.CycleMode()
	if err != nil || mode != ModeOn || !mgr.Holding() || inh.acquires != 1 {
		t.Fatalf("CycleMode 1: mode=%q holding=%v acq=%d err=%v", mode, mgr.Holding(), inh.acquires, err)
	}

	// on -> off (releases immediately)
	mode, err = mgr.CycleMode()
	if err != nil || mode != ModeOff || mgr.Holding() || inh.releases != 1 {
		t.Fatalf("CycleMode 2: mode=%q holding=%v rel=%d err=%v", mode, mgr.Holding(), inh.releases, err)
	}

	// off -> auto (stays released with 0 agents)
	mode, err = mgr.CycleMode()
	if err != nil || mode != ModeAuto || mgr.Holding() {
		t.Fatalf("CycleMode 3: mode=%q holding=%v err=%v", mode, mgr.Holding(), err)
	}

	// Set ON then Close twice -> releases once.
	_ = mgr.SetMode(ModeOn)
	if !mgr.Holding() {
		t.Fatal("expected holding in ModeOn")
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if mgr.Holding() || inh.releases != 2 {
		t.Fatalf("expected released after Close, holding=%v releases=%d", mgr.Holding(), inh.releases)
	}
	_ = mgr.Close()
	if inh.releases != 2 {
		t.Fatalf("Close should be idempotent, releases=%d", inh.releases)
	}
}

func TestAcquireErrorDoesNotMarkHolding(t *testing.T) {
	inh := &fakeInhibitor{acqErr: errors.New("no dbus")}
	mgr := NewWithInhibitor(ModeAuto, inh)

	if err := mgr.SetMode(ModeOn); err == nil {
		t.Fatal("expected acquire error")
	}
	if mgr.Holding() {
		t.Fatal("should not report Holding() when Acquire failed")
	}
	if mgr.LastError() == nil {
		t.Fatal("expected LastError to record failure")
	}
}
