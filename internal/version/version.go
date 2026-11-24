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

// commit is the build's short commit: the stamped one, else Go's build
// info, else "unknown".
func commit() string {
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
	return commit
}

// Runner is how a commit's Runner trailer names this aoc: "aoc " and the
// version, a release tag or git's description of the source it was built
// from ("aoc 61984d0", "aoc v1.2.0"); an unstamped build gives its commit.
// One word after "aoc", so tools can split it.
func Runner() string {
	v := Version
	if v == "" || v == "dev" {
		v = commit()
	}
	return "aoc " + v
}

// String is the one-line version.
func String() string {
	commit := commit()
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
