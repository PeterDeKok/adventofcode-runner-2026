package vm

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/perfhelper"
)

// guestCounter counts, from the host, the user-mode instructions a VM's
// vCPUs execute while in the guest. It is the fallback when the VM has no
// usable PMU of its own (KVM offers none on hybrid Intel CPUs).
//
// Each QEMU vCPU thread ("CPU n/KVM") gets one counter per host PMU (on
// hybrid CPUs the P- and E-cores have separate PMUs; a thread's counter on a
// PMU counts only while it runs on that PMU's cores, so the sum is complete).
// exclude_host leaves out QEMU's own work on those threads; exclude_kernel
// leaves out the guest kernel, as the in-guest counter does.
//
// aoc opens the counters itself when kernel.perf_event_paranoid ≤ 2. Above
// that (Ubuntu's default is 4) the aoc-perf helper opens them, if installed
// with CAP_PERFMON; aoc itself never holds a capability.
type guestCounter struct{ fds []int }

// ParanoidPath is where the host's perf_event_paranoid level is read.
var ParanoidPath = "/proc/sys/kernel/perf_event_paranoid"

// PerfHelper is the aoc-perf helper's path (AOC_PERF_HELPER overrides it).
var PerfHelper = perfhelper.DefaultPath

func openGuestCounter(qemuPid int) (*guestCounter, error) {
	g, err := openDirect(qemuPid)
	if !errors.Is(err, unix.EACCES) && !errors.Is(err, unix.EPERM) {
		return g, err
	}
	fds, herr := perfhelper.Request(PerfHelper, qemuPid)
	if herr == nil {
		return &guestCounter{fds: fds}, nil
	}
	level := "unknown"
	if b, err := os.ReadFile(ParanoidPath); err == nil {
		level = strings.TrimSpace(string(b))
	}
	why := herr.Error()
	if st := perfhelper.Status(PerfHelper); st != "" {
		why = "aoc-perf " + st
	}
	return nil, fmt.Errorf("host-side counting: kernel.perf_event_paranoid is %s and %s (see aoc vm perf-helper)", level, why)
}

func openDirect(qemuPid int) (*guestCounter, error) {
	tids, err := perfhelper.VCPUThreads(qemuPid)
	if err != nil {
		return nil, fmt.Errorf("host-side counting: %w", err)
	}
	g := &guestCounter{}
	for _, tid := range tids {
		for _, ext := range perfhelper.PMUs() {
			fd, err := perfhelper.OpenCounter(tid, ext)
			if err != nil {
				g.Close()
				return nil, fmt.Errorf("host-side counting: %w", err)
			}
			g.fds = append(g.fds, fd)
		}
	}
	return g, nil
}

func (g *guestCounter) start() {
	for _, fd := range g.fds {
		unix.IoctlSetInt(fd, unix.PERF_EVENT_IOC_RESET, 0)
		unix.IoctlSetInt(fd, unix.PERF_EVENT_IOC_ENABLE, 0)
	}
}

// stop disables the counters and returns the total.
func (g *guestCounter) stop() (int64, error) {
	var total int64
	for _, fd := range g.fds {
		unix.IoctlSetInt(fd, unix.PERF_EVENT_IOC_DISABLE, 0)
	}
	for _, fd := range g.fds {
		var buf [8]byte
		if n, err := unix.Read(fd, buf[:]); err != nil || n != 8 {
			return 0, fmt.Errorf("host-side counting: read: %v", err)
		}
		total += int64(*(*uint64)(unsafe.Pointer(&buf[0])))
	}
	return total, nil
}

// Close releases the counters.
func (g *guestCounter) Close() {
	for _, fd := range g.fds {
		unix.Close(fd)
	}
	g.fds = nil
}

// PerfHelperStatus describes the aoc-perf helper ("" when it looks usable).
func PerfHelperStatus() string { return perfhelper.Status(PerfHelper) }
