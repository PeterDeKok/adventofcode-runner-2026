//go:build !linux

package guest

// Main is the guest agent, which runs on Linux only.
func Main() { panic("the aoc guest agent runs on Linux only") }
