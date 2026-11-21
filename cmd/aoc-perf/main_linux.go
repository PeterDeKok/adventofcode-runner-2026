// Command aoc-perf is aoc's small privileged helper: installed once with the
// CAP_PERFMON file capability, it opens instruction counters on a QEMU VM
// that the calling aoc just started, passes them back on file descriptor 3,
// and exits. See internal/perfhelper.
package main

import (
	"os"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/perfhelper"
)

func main() { os.Exit(perfhelper.Serve(os.Args[1:])) }
