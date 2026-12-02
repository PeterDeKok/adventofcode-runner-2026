// Package executor runs solution phases. There is one interface with two
// implementations: Native (local processes, for development and most tests)
// and, from milestone 5, a VM executor for benchmark-grade and untrusted runs.
//
// Security invariant 1: an executor receives code and input files and nothing
// else. Native passes an allowlisted environment, never AOC_* variables, never
// the tool's configuration or credentials.
package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/harness/report"
)

// Spec describes one phase (build or run).
type Spec struct {
	Executor string        // declared executor name (go, node)
	Dir      string        // working directory: the solution repo
	Command  string        // shell command
	Timeout  time.Duration // 0: no limit
	// Env adds variables chosen by the tool for this phase (e.g. the sample
	// file for aoc test), as KEY=VALUE. Never AOC_* and never credentials.
	Env []string
	// Phase is "build" or "run". BuildKey ties a run to the build it uses.
	Phase, BuildKey string
	// Input is the host path of the input file a run reads. Native runs use
	// it in place; a VM gets a copy at its GuestInput path.
	Input string
	// Output, when set, receives the phase's stdout and stderr as they are
	// written, with the time since the phase started (logs, redrawn
	// screens). Benchmarks never set it.
	Output OutputFunc
	// Files, when set, is a host directory for what the run writes to
	// AOC_OUT (images, pages, data), within MaxFiles and MaxFilesBytes.
	// Benchmarks never set it.
	Files string
	// Mode is the run mode (speed, debug, draw; "" is speed), passed to
	// every phase as AOC_MODE: the build too, so a build script can pick
	// its flags, and natively as in a VM.
	Mode string
	// Report, when set, is a run's token for the timing harness's report
	// channel (package harness/report): the run gets a report file as
	// descriptor 3, named in its environment with the token, and the
	// result's Solve is the one line with that token it wrote there.
	Report string
	// Aux are files the tool adds to a build's workspace for that build
	// (the timing harness's sources), by path relative to the workspace.
	// Only executors that work in a copy of the repo (Workspace) take
	// them; Native refuses them: its workspace is the repo itself, which
	// the tool never writes to.
	Aux map[string][]byte
}

// Workspace is implemented by executors that build and run in a copy of
// the repo elsewhere (VMs): where the copy is, as the phase sees it. They
// put Spec.Aux into that copy.
type Workspace interface {
	WorkDir() string
}

// ModeEnv is the AOC_MODE variable for a mode ("" is speed). Like AOC_OUT
// it is chosen by the tool, never by the contract's Env.
func ModeEnv(mode string) string {
	if mode == "" {
		mode = "speed"
	}
	return "AOC_MODE=" + mode
}

// Stream names an output stream.
type Stream byte

const (
	Stdout Stream = 1
	Stderr Stream = 2
)

// OutputFunc receives output as it is written. Calls for one phase never
// overlap.
type OutputFunc func(s Stream, at time.Duration, p []byte)

// liveWriter passes writes to an OutputFunc, stamped with the time since
// start, one call at a time.
type liveWriter struct {
	mu    *sync.Mutex
	fn    OutputFunc
	s     Stream
	start *time.Time
}

func (w liveWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fn(w.s, time.Since(*w.start), append([]byte(nil), p...))
	return len(p), nil
}

// GuestPaths is implemented by executors that run code elsewhere (VMs): the
// command line must name the input by the guest's path.
type GuestPaths interface {
	GuestInput() string
}

// Result of one phase. Metrics that are unavailable are zero and flagged.
type Result struct {
	Stdout []byte
	Stderr []byte // tail only
	// Files counts what the run left in AOC_OUT (Spec.Files); Dropped is
	// what was not kept (limits, links).
	Files   int
	Dropped Dropped
	// OutputCut: a VM sent only the first agent.StreamMax bytes of a
	// stream, so what the run printed is more than Output received.
	OutputCut bool
	ExitCode  int
	TimedOut  bool
	Err       error // the phase could not run or did not exit cleanly

	Wall, User, Sys time.Duration
	// ProcWall is the process's own wall time, measured next to it (VM
	// agent): without the transport and copying that Wall includes. 0 when
	// not measured.
	ProcWall time.Duration
	PeakRSS  int64 // bytes; 0 if unavailable
	Self     time.Duration
	HasSelf  bool // the solution reported its own timing
	// Solve is the solve time the timing harness reported on its private
	// channel (Spec.Report); HasSolve says it did.
	Solve    time.Duration
	HasSolve bool
	// SolveNote says why a run that asked for a solve time (Spec.Report)
	// got none, when the executor knows: a VM guest agent whose hello
	// lacks the report capability. "" otherwise.
	SolveNote    string
	Instructions *int64 // user-space instructions (VM executors with a working PMU)
	// MetricsNote says why a metric is missing, when that is worth showing.
	MetricsNote string
	// Bench is "canonical" when a VM run passed the benchmark gate, else
	// "non-canonical: <why>"; empty for native runs.
	Bench string
}

// Executor runs phases.
type Executor interface {
	Name() string
	// Supports reports whether this executor can run the declared executor.
	Supports(name string) bool
	Run(ctx context.Context, s Spec) Result
}

// Known executors (milestone 2: native only).
var Known = []string{"go", "node"}

// ErrUnsupported is the "failed (no executor)" reason.
var ErrUnsupported = errors.New("no executor can run this")

// Native runs phases as local processes.
type Native struct {
	// Getenv reads the host environment for the allowlist (default os.Getenv).
	Getenv func(string) string
	// MaxStdout caps a phase's stdout (default DefaultMaxStdout). A phase
	// that prints more is stopped and fails with ErrStdoutLimit.
	MaxStdout int
}

// DefaultMaxStdout is the stdout cap: far more than any answer needs, small
// enough that a solution printing in a loop cannot exhaust memory.
const DefaultMaxStdout = 16 << 20

// ErrStdoutLimit is the "failed" reason for a phase that printed too much.
var ErrStdoutLimit = errors.New("stdout limit exceeded")

func (Native) Name() string { return "native" }

func (Native) Supports(name string) bool {
	for _, k := range Known {
		if k == name {
			return true
		}
	}
	return false
}

// envAllow are the only host variables a native phase sees. Toolchains need
// PATH, HOME and their own cache settings; nothing of the tool's leaks in.
var envAllow = []string{
	"PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "TMPDIR", "TZ",
	"GOPATH", "GOCACHE", "GOMODCACHE", "GOROOT", "GOFLAGS", "GOTOOLCHAIN", "GOPROXY", "GOPRIVATE", "GONOSUMDB",
	"NODE_OPTIONS", "NODE_PATH", "NVM_DIR", "NVM_BIN", "npm_config_cache",
	"XDG_CACHE_HOME",
}

// Env returns the environment a native phase gets.
func (n Native) Env() []string {
	get := n.Getenv
	if get == nil {
		get = os.Getenv
	}
	var env []string
	for _, k := range envAllow {
		if v := get(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

const stderrTail = 64 << 10

func (n Native) Run(ctx context.Context, s Spec) Result {
	if !n.Supports(s.Executor) {
		return Result{Err: fmt.Errorf("%w: executor %q", ErrUnsupported, s.Executor), ExitCode: -1}
	}
	tctx := ctx
	if s.Timeout > 0 {
		var cancel context.CancelFunc
		tctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}
	ctx, stop := context.WithCancelCause(tctx)
	defer stop(nil)
	maxOut := n.MaxStdout
	if maxOut <= 0 {
		maxOut = DefaultMaxStdout
	}
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", s.Command)
	cmd.Dir = s.Dir
	cmd.Env = n.Env()
	for _, kv := range s.Env {
		if strings.HasPrefix(kv, "AOC_") || !strings.Contains(kv, "=") {
			return Result{Err: fmt.Errorf("executor: refusing variable %q", strings.SplitN(kv, "=", 2)[0]), ExitCode: -1}
		}
		cmd.Env = append(cmd.Env, kv)
	}
	cmd.Env = append(cmd.Env, ModeEnv(s.Mode))
	if s.Files != "" {
		if err := os.MkdirAll(s.Files, 0o700); err != nil {
			return Result{Err: fmt.Errorf("AOC_OUT: %w", err), ExitCode: -1}
		}
		cmd.Env = append(cmd.Env, "AOC_OUT="+s.Files) // chosen by the tool, not the contract
	}
	if len(s.Aux) > 0 {
		return Result{Err: errors.New("executor: native phases take no aux files (the workspace is the repo)"), ExitCode: -1}
	}
	var rep *os.File
	if s.Report != "" {
		f, err := report.Open()
		if err != nil {
			return Result{Err: fmt.Errorf("report file: %w", err), ExitCode: -1}
		}
		defer f.Close()
		rep = f
		cmd.ExtraFiles = []*os.File{f}
		cmd.Env = append(cmd.Env, report.EnvVar(s.Report))
	}
	cmd.Stdin = nil
	// stdout keeps its tail (the answer is the last line); going over the cap
	// stops the phase instead of growing memory until the time limit.
	stdout := &tailBuffer{max: maxOut, onOverflow: func() { stop(ErrStdoutLimit) }}
	stderr := &tailBuffer{max: stderrTail}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	start := time.Now()
	if s.Output != nil {
		var mu sync.Mutex
		cmd.Stdout = io.MultiWriter(stdout, liveWriter{&mu, s.Output, Stdout, &start})
		cmd.Stderr = io.MultiWriter(stderr, liveWriter{&mu, s.Output, Stderr, &start})
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		// Kill the whole process group: builds and `make` spawn children.
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second

	start = time.Now()
	err := cmd.Run()
	r := Result{Wall: time.Since(start), Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if st := cmd.ProcessState; st != nil {
		r.ExitCode = st.ExitCode()
		r.User, r.Sys = st.UserTime(), st.SystemTime()
		if ru, ok := st.SysUsage().(*syscall.Rusage); ok {
			r.PeakRSS = ru.Maxrss * maxrssUnit
		}
	}
	if stdout.overflowed {
		r.Err = fmt.Errorf("%w: printed more than %d MiB; the phase was stopped", ErrStdoutLimit, maxOut>>20)
	} else if tctx.Err() == context.DeadlineExceeded {
		r.TimedOut = true
		r.Err = fmt.Errorf("timed out after %s", s.Timeout)
	} else if tctx.Err() != nil {
		r.Err = fmt.Errorf("cancelled: %w", tctx.Err())
	} else if err != nil {
		r.Err = err
	}
	r.Self, r.HasSelf = SelfTiming(r.Stderr)
	if rep != nil {
		r.Solve, r.HasSolve = report.Parse(report.Read(rep), s.Report)
	}
	if s.Files != "" {
		r.Files, r.Dropped = TrimFiles(s.Files)
	}
	return r
}

// SelfTiming finds the optional structured timing line on stderr:
//
//	{"aoc_timing_ns": 123456}
//
// The last such line wins.
func SelfTiming(stderr []byte) (time.Duration, bool) {
	lines := strings.Split(string(stderr), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "{") || !strings.Contains(l, "aoc_timing_ns") {
			continue
		}
		var v struct {
			NS *int64 `json:"aoc_timing_ns"`
		}
		if json.Unmarshal([]byte(l), &v) == nil && v.NS != nil && *v.NS >= 0 {
			return time.Duration(*v.NS), true
		}
	}
	return 0, false
}

// Answer extracts the answer from stdout: the last non-empty line, trimmed.
func Answer(stdout []byte) string {
	lines := strings.Split(strings.TrimRight(string(stdout), "\r\n\t "), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

// tailBuffer keeps the last max bytes written. The first write past max
// calls onOverflow (if set).
type tailBuffer struct {
	buf        []byte
	max        int
	overflowed bool
	onOverflow func()
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max && !t.overflowed {
		t.overflowed = true
		if t.onOverflow != nil {
			t.onOverflow()
		}
	}
	// Trim lazily, at twice the cap, so a stream of small writes costs
	// amortised O(1) per byte instead of a copy of the whole tail each time.
	if len(t.buf) > 2*t.max {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) Bytes() []byte {
	if len(t.buf) > t.max {
		return t.buf[len(t.buf)-t.max:]
	}
	return t.buf
}
