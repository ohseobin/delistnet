// Package mobile exposes the engine to Android.
package mobile

import (
	"net"
	"sync"

	"github.com/ohseobin/delistnet/core"
)

var (
	mu       sync.Mutex
	listener net.Listener
)

// Start runs the proxy and returns its loopback port.
func Start() (int, error) {
	mu.Lock()
	defer mu.Unlock()
	if listener == nil {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, err
		}
		listener = l
		p := &core.Proxy{Resolver: core.NewResolver("https://1.1.1.1/dns-query"), Split: true}
		go func() { _ = p.Serve(l) }()
	}
	return listener.Addr().(*net.TCPAddr).Port, nil
}

// Stop closes the listener.
func Stop() {
	mu.Lock()
	defer mu.Unlock()
	if listener != nil {
		_ = listener.Close()
		listener = nil
	}
}
