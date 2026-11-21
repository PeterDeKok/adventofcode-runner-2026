package vm

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

// Platform reports whether VM executors exist for this platform at all:
// they need KVM, and the kernel and images are built for x86-64 Linux. On
// other platforms aoc runs solutions natively; benchmarks need a Linux
// x86-64 machine. (A macOS backend may come if someone asks for it.)
func Platform() error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return fmt.Errorf("VM executors need Linux on x86-64 (KVM); this is %s/%s: runs here are native, and benchmarks need a Linux x86-64 machine", runtime.GOOS, runtime.GOARCH)
	}
	return nil
}

// Check is one host capability.
type Check struct {
	Name   string
	OK     bool
	Status string
}

// HostChecks reports whether this machine can run executor VMs.
func HostChecks() []Check {
	var out []Check
	if err := Platform(); err != nil {
		return []Check{{"platform", false, err.Error()}}
	}
	if f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0); err != nil {
		out = append(out, Check{"kvm", false, "/dev/kvm not usable: " + err.Error()})
	} else {
		f.Close()
		out = append(out, Check{"kvm", true, "ok"})
	}
	if p, err := exec.LookPath(QEMU); err != nil {
		out = append(out, Check{"qemu", false, QEMU + " not installed"})
	} else {
		out = append(out, Check{"qemu", true, p})
	}
	return out
}

// QEMU is the emulator binary.
const QEMU = "qemu-system-x86_64"
