package vm

import "syscall"

// procAttr puts QEMU in its own process group and kills it with us.
func procAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}
