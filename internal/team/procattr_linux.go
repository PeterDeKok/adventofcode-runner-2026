package team

import "syscall"

// procAttr starts git in a new session (no controlling terminal, so ssh
// cannot prompt) and kills it with us.
func procAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true, Pdeathsig: syscall.SIGKILL}
}
