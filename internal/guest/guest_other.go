//go:build !linux

package guest

// IsInit reports whether this process is an image's init: never off Linux.
func IsInit() bool { return false }

// Main is the guest agent, which runs on Linux only.
func Main() { panic("the aoc guest agent runs on Linux only") }
