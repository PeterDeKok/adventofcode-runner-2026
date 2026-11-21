//go:build !linux

package vm

import "syscall"

// procAttr puts QEMU in its own process group (VMs need Linux/KVM anyway).
func procAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }
