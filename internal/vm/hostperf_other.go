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
