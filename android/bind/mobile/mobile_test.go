package mobile

import (
	"strings"
	"sync/atomic"
	"testing"
)

type countingProtector struct {
	calls int32
}

func (p *countingProtector) Protect(fd int) bool {
	if fd <= 0 {
		return false
	}
	atomic.AddInt32(&p.calls, 1)
	return true
}

func TestDefaultsMatchCore(t *testing.T) {
	if Version() == "" {
		t.Fatal("Version() must not be empty")
	}
	if DefaultDoHURL() == "" {
		t.Fatal("DefaultDoHURL() must not be empty")
	}
	if DefaultSplitSize() < 1 {
		t.Fatalf("DefaultSplitSize() = %d", DefaultSplitSize())
	}
	if DefaultSplitDelayMs() < 0 {
		t.Fatalf("DefaultSplitDelayMs() = %d", DefaultSplitDelayMs())
	}
	if DefaultPort() < 1024 || DefaultPort() > 65535 {
		t.Fatalf("DefaultPort() = %d", DefaultPort())
	}
}

func TestStartRejectsInvalidSettings(t *testing.T) {
	if err := Start("bogus", "127.0.0.1:0", DefaultDoHURL(), DefaultSplitSize(), DefaultSplitDelayMs(), nil); err == nil {
		t.Fatal("expected an error for an unknown mode")
	}
	if err := Start("doh", "127.0.0.1:0", "ftp://example.com", DefaultSplitSize(), DefaultSplitDelayMs(), nil); err == nil {
		t.Fatal("expected an error for an invalid DoH URL")
	}
	if err := Start("doh", "not-an-address", DefaultDoHURL(), DefaultSplitSize(), DefaultSplitDelayMs(), nil); err == nil {
		t.Fatal("expected an error for an invalid listen address")
	}
	if err := Start("split", "127.0.0.1:0", DefaultDoHURL(), 1, DefaultSplitDelayMs(), nil); err == nil || !strings.Contains(err.Error(), "split size") {
		t.Fatalf("expected a split size error, got %v", err)
	}
}

func TestStartStopLifecycle(t *testing.T) {
	// Clean up in case a previous failure left the engine running.
	Stop()
	if IsRunning() {
		t.Fatal("engine should not be running before Start")
	}

	protector := &countingProtector{}
	if err := Start("doh", "127.0.0.1:0", DefaultDoHURL(), DefaultSplitSize(), DefaultSplitDelayMs(), protector); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !IsRunning() {
		t.Fatal("engine should be running after Start")
	}
	if err := Start("doh", "127.0.0.1:0", DefaultDoHURL(), DefaultSplitSize(), DefaultSplitDelayMs(), protector); err == nil {
		t.Fatal("expected an error when starting while already running")
	}

	Stop()
	if IsRunning() {
		t.Fatal("engine should not be running after Stop")
	}
	// Stop is idempotent.
	Stop()

	// The engine can be started again after stopping.
	if err := Start("split", "127.0.0.1:0", DefaultDoHURL(), 2, 0, protector); err != nil {
		t.Fatalf("restart: %v", err)
	}
	Stop()
}
