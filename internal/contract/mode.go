package contract

import (
	"fmt"
	"strings"
)

// Run modes. aoc picks one per run and passes it to both the build and the
// run: as {tags} and {mode} in the commands, and as AOC_MODE in their
// environment. Each mode has its own output channel, so they never compete
// for one: speed prints only the answer (stdout), debug adds debug output
// on stderr, and draw adds drawings (frames files in $AOC_OUT) to debug's.
const (
	ModeSpeed = "speed"
	ModeDebug = "debug"
	ModeDraw  = "draw"
	// ModeAuto is a choice, never a run's mode: samples in debug, your
	// input in speed (ModeFor).
	ModeAuto = "auto"
)

// Modes are the choices -mode and the dashboard's switch take, in the
// order the switch cycles through them.
var Modes = []string{ModeAuto, ModeSpeed, ModeDebug, ModeDraw}

// CheckMode validates a mode choice ("" is auto).
func CheckMode(m string) error {
	switch m {
	case "", ModeAuto, ModeSpeed, ModeDebug, ModeDraw:
		return nil
	}
	return fmt.Errorf("mode %q: use %s", m, strings.Join(Modes, ", "))
}

// ModeFor is the mode a run gets under a choice: an explicit mode for
// every run; auto (or "") debug for samples, where debug output helps and
// costs nothing, and speed for real inputs, where it could cost a lot.
func ModeFor(choice string, sample bool) string {
	switch choice {
	case ModeSpeed, ModeDebug, ModeDraw:
		return choice
	}
	if sample {
		return ModeDebug
	}
	return ModeSpeed
}

// RunMode is a recorded mode as a mode: runs from before modes have none,
// and ran without debug code, as speed does.
func RunMode(m string) string {
	if m == "" {
		return ModeSpeed
	}
	return m
}

// Tags is what {tags} expands to: Go build tags, comma-separated, for
// `go build -tags "{tags}"`. draw includes debug, so code behind DEBUG
// alone is in a draw build too.
func Tags(mode string) string {
	switch mode {
	case ModeDebug:
		return "DEBUG"
	case ModeDraw:
		return "DEBUG,DRAW"
	}
	return ""
}

// UsesMode reports whether a command takes the mode through a placeholder
// ({tags} or {mode}); without one, only AOC_MODE carries it.
func UsesMode(cmd string) bool {
	return strings.Contains(cmd, "{tags}") || strings.Contains(cmd, "{mode}")
}
