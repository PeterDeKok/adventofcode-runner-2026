package vm

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// procAttr puts QEMU in its own process group and kills it with us.
func procAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

// waitExited blocks until pid has exited, without reaping it: the zombie
// keeps the pid (and its process group's number) ours until proc.reap has
// marked it gone (see proc).
func waitExited(pid int) {
	var info unix.Siginfo
	for unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil) == unix.EINTR {
	}
}
