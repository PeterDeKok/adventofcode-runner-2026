//go:build !linux

// Command aoc-perf is Linux-only (it serves aoc's KVM VMs).
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "aoc-perf is Linux-only")
	os.Exit(2)
}
