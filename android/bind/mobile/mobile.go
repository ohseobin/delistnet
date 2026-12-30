// Package mobile exposes the NetMode proxy engine to the Android app through
// gomobile bind. It wraps the same core proxy and the same three modes
// (doh, split, ech) that the Windows build runs.
//
// The Android app starts a VpnService whose HTTP proxy points at the local
// listener started here (127.0.0.1:<port>). Every outbound socket the engine
// opens is passed to the Protector so the app can call VpnService.protect(fd)
// and keep the engine's own traffic outside the VPN.
package mobile

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/ohseobin/delistnet/core"
)

// Protector receives the file descriptor of every outbound socket the engine
// creates before it connects. Returning false aborts that connection. On
// Android the app implements Protect by calling VpnService.protect(fd).
type Protector interface {
	Protect(fd int) bool
}

var (
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	running bool
)

// Version returns the NetMode core version string.
func Version() string {
	return core.Version
}

// DefaultDoHURL returns the DoH endpoint NetMode uses unless the user sets a
// different one in Settings.
func DefaultDoHURL() string {
	return core.DefaultDoHURL
}

// DefaultSplitSize returns the default number of ClientHello segments.
func DefaultSplitSize() int {
	return core.DefaultSplitSize
}

// DefaultSplitDelayMs returns the default delay between split segments, in
// milliseconds.
func DefaultSplitDelayMs() int {
	return int(core.DefaultSplitDelay / time.Millisecond)
}

// DefaultPort returns the default local proxy port.
func DefaultPort() int {
	return 8080
}

// Start launches the local HTTP CONNECT proxy on listen (for example
// "127.0.0.1:8080") with the given mode ("doh", "split" or "ech"). It returns
// once the listener is bound, so a busy port or an invalid setting is reported
// immediately as an error. Stop shuts the proxy down again.
func Start(mode, listen, dohURL string, splitSize, splitDelayMs int, protector Protector) error {
	mu.Lock()
	defer mu.Unlock()
	if running {
		return errors.New("NetMode engine is already running")
	}

	parsedMode, err := core.ParseMode(mode)
	if err != nil {
		return err
	}
	cfg := core.Config{
		Mode:       parsedMode,
		Listen:     listen,
		DoHURL:     dohURL,
		SplitSize:  splitSize,
		SplitDelay: time.Duration(splitDelayMs) * time.Millisecond,
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return err
	}
	if protector != nil {
		cfg.Protect = protector.Protect
	}

	p, err := core.NewProxy(cfg, nil)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.Listen, err)
	}

	ctx, stop := context.WithCancel(context.Background())
	finished := make(chan struct{})
	cancel, done, running = stop, finished, true
	go func() {
		defer close(finished)
		_ = p.Serve(ctx, ln)
	}()
	return nil
}

// Stop shuts the running proxy down and waits for its listener to close. It is
// safe to call when the engine is not running.
func Stop() {
	mu.Lock()
	if !running {
		mu.Unlock()
		return
	}
	stop, finished := cancel, done
	cancel, done, running = nil, nil, false
	mu.Unlock()

	stop()
	<-finished
}

// IsRunning reports whether the proxy is currently serving.
func IsRunning() bool {
	mu.Lock()
	defer mu.Unlock()
	return running
}
