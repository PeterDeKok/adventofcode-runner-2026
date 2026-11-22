package server

import (
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// peerIsUs reports whether the other end of a control-socket connection is
// a process of this user (SO_PEERCRED).
func peerIsUs(c net.Conn) bool {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return false
	}
	var cred *unix.Ucred
	var cerr error
	raw.Control(func(fd uintptr) { cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) })
	return cerr == nil && cred != nil && int(cred.Uid) == os.Getuid()
}

// harden keeps the daemon's memory (and the cookie in it) to itself: not
// dumpable (no core file; other processes of the user cannot ptrace it or
// read /proc/<pid>/mem) and no core dumps at all.
func harden() error {
	if err := unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{Cur: 0, Max: 0}); err != nil {
		return err
	}
	return unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
}
