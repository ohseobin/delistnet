package core

import (
	"errors"
	"syscall"
)

// errProtectRejected is returned when a Config.Protect callback refuses a
// socket file descriptor.
var errProtectRejected = errors.New("netmode: socket protection was rejected")

// protectControl adapts a Config.Protect callback to the Control function used
// by net.Dialer. The callback runs before connect() is called on the socket.
func protectControl(protect func(fd int) bool) func(network, address string, c syscall.RawConn) error {
	if protect == nil {
		return nil
	}
	return func(network, address string, c syscall.RawConn) error {
		var allowed bool
		if err := c.Control(func(fd uintptr) {
			allowed = protect(int(fd))
		}); err != nil {
			return err
		}
		if !allowed {
			return errProtectRejected
		}
		return nil
	}
}
