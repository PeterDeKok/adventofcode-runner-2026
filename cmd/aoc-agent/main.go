//go:build linux

// Command aoc-agent is PID 1 in aoc executor VMs (see internal/guest). aoc
// itself can be the agent too: images built by a linux/amd64 aoc carry aoc.
package main

import "github.com/PeterDeKok/adventofcode-runner-2026/internal/guest"

func main() { guest.Main() }
