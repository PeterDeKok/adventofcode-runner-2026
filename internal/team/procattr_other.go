//go:build !linux

package team

import "syscall"

// procAttr starts git in a new session (no controlling terminal, so ssh
// cannot prompt).
func procAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
