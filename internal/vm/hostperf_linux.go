package vm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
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
// Opening a counter on another process needs kernel.perf_event_paranoid at 2
// or lower (user-space-only counting of one's own processes); Ubuntu's
// default is 4, which allows no unprivileged counting at all.
type guestCounter struct{ fds []int }

// ParanoidPath is where the host's perf_event_paranoid level is read.
var ParanoidPath = "/proc/sys/kernel/perf_event_paranoid"

// errParanoid explains a refused counter.
func errParanoid() error {
	level := "unknown"
	if b, err := os.ReadFile(ParanoidPath); err == nil {
		level = strings.TrimSpace(string(b))
	}
	return fmt.Errorf("host-side counting needs kernel.perf_event_paranoid ≤ 2 (it is %s): sudo sysctl kernel.perf_event_paranoid=2", level)
}

func openGuestCounter(qemuPid int) (*guestCounter, error) {
	tids, err := vcpuThreads(qemuPid)
	if err != nil {
		return nil, err
	}
	g := &guestCounter{}
	for _, tid := range tids {
		for _, ext := range hostPMUs() {
			attr := unix.PerfEventAttr{
				Type:   unix.PERF_TYPE_HARDWARE,
				Config: ext | unix.PERF_COUNT_HW_INSTRUCTIONS,
				Size:   uint32(unsafe.Sizeof(unix.PerfEventAttr{})),
				Bits:   unix.PerfBitDisabled | unix.PerfBitExcludeKernel | unix.PerfBitExcludeHv | unix.PerfBitExcludeHost,
			}
			fd, err := unix.PerfEventOpen(&attr, tid, -1, -1, unix.PERF_FLAG_FD_CLOEXEC)
			if err != nil {
				g.Close()
				if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
					return nil, errParanoid()
				}
				return nil, fmt.Errorf("host-side counting: %w", err)
			}
			g.fds = append(g.fds, fd)
		}
	}
	return g, nil
}

// vcpuThreads lists QEMU's vCPU threads (named "CPU <n>/KVM").
func vcpuThreads(pid int) ([]int, error) {
	dirs, err := filepath.Glob(fmt.Sprintf("/proc/%d/task/*", pid))
	if err != nil {
		return nil, err
	}
	var tids []int
	for _, d := range dirs {
		comm, err := os.ReadFile(filepath.Join(d, "comm"))
		if err != nil {
			continue
		}
		c := strings.TrimSpace(string(comm))
		if strings.HasPrefix(c, "CPU ") && strings.HasSuffix(c, "/KVM") {
			if tid, err := strconv.Atoi(filepath.Base(d)); err == nil {
				tids = append(tids, tid)
			}
		}
	}
	if len(tids) == 0 {
		return nil, errors.New("host-side counting: no QEMU vCPU threads found")
	}
	return tids, nil
}

// hostPMUs returns the config extension for each host CPU PMU: the PMU type
// in the upper bits on hybrid CPUs, else just the generic event.
func hostPMUs() []uint64 {
	var out []uint64
	dirs, _ := filepath.Glob("/sys/bus/event_source/devices/cpu_*")
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "type"))
		if err != nil {
			continue
		}
		if t, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32); err == nil {
			out = append(out, t<<32)
		}
	}
	if len(out) == 0 {
		out = []uint64{0}
	}
	return out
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
