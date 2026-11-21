// Package version identifies the build. Release builds set Version and Commit
// with -ldflags "-X …" (see the Makefile's dist target).
package version

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

var (
	Version = "dev"
	Commit  = ""
	// Channel is "release" for binaries built by `make dist` (they may update
	// themselves) and "source" for everything else.
	Channel = "source"
)

// Release reports whether this binary came from a GitHub release.
func Release() bool { return Channel == "release" }

// Dashboard reports whether the built dashboard is embedded; the server
// package sets it.
var Dashboard = func() bool { return false }

// String is the one-line version.
func String() string {
	commit := Commit
	if commit == "" {
		if bi, ok := debug.ReadBuildInfo(); ok {
			for _, s := range bi.Settings {
				if s.Key == "vcs.revision" && len(s.Value) >= 7 {
					commit = s.Value[:7]
				}
			}
		}
	}
	if commit == "" {
		commit = "unknown"
	}
	dash := "dashboard embedded"
	if !Dashboard() {
		dash = "dashboard not built (make release)"
	}
	src := ""
	if !Release() {
		src = ", built from source"
	}
	return fmt.Sprintf("aoc %s (%s, %s/%s, %s%s)", Version, commit, runtime.GOOS, runtime.GOARCH, dash, src)
}
