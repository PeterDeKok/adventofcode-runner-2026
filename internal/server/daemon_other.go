//go:build !linux

package server

import (
	"net"
	"syscall"
)

// peerIsUs: the control socket lives in a directory only the user can open
// (0700); there is no portable peer-credential check here.
func peerIsUs(c net.Conn) bool { _, ok := c.(*net.UnixConn); return ok }

// harden disables core dumps.
func harden() error {
	return syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{Cur: 0, Max: 0})
}
