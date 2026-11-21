//go:build !linux

package vm

import "errors"

// guestCounter needs Linux perf events; VMs need Linux/KVM anyway.
type guestCounter struct{}

func openGuestCounter(int) (*guestCounter, error) {
	return nil, errors.New("host-side counting needs Linux")
}

func (g *guestCounter) start()               {}
func (g *guestCounter) stop() (int64, error) { return 0, errors.New("host-side counting needs Linux") }

// Close releases the counters.
func (g *guestCounter) Close() {}

// PerfHelper is the aoc-perf helper's path (Linux only).
var PerfHelper = ""

// PerfHelperStatus describes the aoc-perf helper (Linux only).
func PerfHelperStatus() string { return "Linux only" }

// ParanoidPath is where the host's perf_event_paranoid level is read (Linux).
var ParanoidPath = "/proc/sys/kernel/perf_event_paranoid"
