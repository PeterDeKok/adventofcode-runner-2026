//go:build linux

// Command aoc-agent is PID 1 in aoc executor VMs (see internal/guest). It
// boots from its own small disk and switches to the executor image.
package main

import "github.com/PeterDeKok/adventofcode-runner-2026/internal/guest"

func main() { guest.Main() }
