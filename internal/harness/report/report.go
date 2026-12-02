// Package report is the private channel the timing harness reports its
// solve time on. The executor opens a file for the run and hands it to the
// process as file descriptor FD, and names it in the environment with a
// per-run token: Env=FD:TOKEN. The harness writes one line, TOKEN:NS, after
// its single solve call. Not stdout (the answer) and not stderr (where the
// solution's own {"aoc_timing_ns": N} line goes): a solution that writes to
// descriptor 3 by accident does not know the token, and its lines are
// ignored.
//
// The file is an unlinked temporary file rather than a pipe, so nothing a
// run writes there can block it, and it is read once the run has exited.
// Both the host (native runs) and the VM guest agent use this package.
package report

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"time"
)

// Env names the report channel in the run's environment: "FD:TOKEN".
const Env = "AOC_HARNESS_REPORT"

// FD is the descriptor the run gets the report file on (the first of
// exec.Cmd.ExtraFiles).
const FD = 3

// Max is how much of the report file is read: one line is a few dozen bytes.
const Max = 4 << 10

// NewToken is a fresh random token for one run.
func NewToken() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// EnvVar is the variable a run with this token gets.
func EnvVar(token string) string { return Env + "=" + strconv.Itoa(FD) + ":" + token }

// Open creates the report file for one run: a temporary file, unlinked at
// once, so it disappears with its last descriptor.
func Open() (*os.File, error) {
	f, err := os.CreateTemp("", "aoc-report-")
	if err != nil {
		return nil, err
	}
	os.Remove(f.Name())
	return f, nil
}

// Read returns what the run wrote to the report file, at most Max bytes.
func Read(f *os.File) []byte {
	b := make([]byte, Max)
	n, _ := f.ReadAt(b, 0)
	return b[:n]
}

// Parse finds the solve time in a report: exactly one line "TOKEN:NS" with
// this run's token and a non-negative integer. Lines with another token,
// or none, are ignored; two lines with the token make the report invalid
// (one solve call per process).
func Parse(raw []byte, token string) (time.Duration, bool) {
	if token == "" {
		return 0, false
	}
	var got []int64
	for _, l := range strings.Split(string(raw), "\n") {
		t, v, ok := strings.Cut(strings.TrimSpace(l), ":")
		if !ok || t != token {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			continue
		}
		got = append(got, n)
	}
	if len(got) != 1 {
		return 0, false
	}
	return time.Duration(got[0]), true
}
