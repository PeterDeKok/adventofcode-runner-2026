package vm

import (
	"fmt"
	"os"
	"testing"
)

// TestMain lets this test binary stand in for `aoc vm proxy-pipe`, which
// QEMU runs per proxied connection: tests name it as their ProxyPipe. Run
// that way, it pipes and exits, and never runs the tests (which would boot
// VMs that start more helpers).
func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Args[1] == "vm" && os.Args[2] == "proxy-pipe" {
		if err := Pipe(os.Args[3], os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// testProxyPipe is this binary as the proxy helper (see TestMain).
func testProxyPipe() []string { return []string{os.Args[0], "vm", "proxy-pipe"} }
