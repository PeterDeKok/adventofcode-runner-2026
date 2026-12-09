package server

import "syscall"

// toolProcAttr puts a web UI tool in its own process group (go tool runs
// the tool as its child: the group is killed) and kills go with us.
func toolProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}
