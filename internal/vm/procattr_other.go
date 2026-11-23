//go:build !linux

package vm

import "syscall"

// procAttr puts QEMU in its own process group (VMs need Linux/KVM anyway).
func procAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// waitExited returns at once: without waitid's WNOWAIT a kill can race the
// reap here, but VMs need Linux/KVM anyway.
func waitExited(int) {}
