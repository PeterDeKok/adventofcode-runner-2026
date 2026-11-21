package vm

import (
	"os"
	"os/exec"
)

// Check is one host capability.
type Check struct {
	Name   string
	OK     bool
	Status string
}

// HostChecks reports whether this machine can run executor VMs.
func HostChecks() []Check {
	var out []Check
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
