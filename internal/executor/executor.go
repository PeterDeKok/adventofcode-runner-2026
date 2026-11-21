// Package executor runs solution phases. There is one interface with two
// implementations: Native (local processes, for development and most tests)
// and, from milestone 5, a VM executor for benchmark-grade and untrusted runs.
//
// Security invariant 1: an executor receives code and input files and nothing
// else. Native passes an allowlisted environment, never AOC_* variables, never
// the tool's configuration or credentials.
package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Spec describes one phase (build or run).
type Spec struct {
	Executor string        // declared executor name (go, node)
	Dir      string        // working directory: the solution repo
	Command  string        // shell command
	Timeout  time.Duration // 0: no limit
}

// Result of one phase. Metrics that are unavailable are zero and flagged.
type Result struct {
	Stdout   []byte
	Stderr   []byte // tail only
	ExitCode int
	TimedOut bool
	Err      error // the phase could not run or did not exit cleanly

	Wall, User, Sys time.Duration
	PeakRSS         int64 // bytes; 0 if unavailable
	Self            time.Duration
	HasSelf         bool // the solution reported its own timing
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
}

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
	if s.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", s.Command)
	cmd.Dir = s.Dir
	cmd.Env = n.Env()
	cmd.Stdin = nil
	var stdout bytes.Buffer
	stderr := &tailBuffer{max: stderrTail}
	cmd.Stdout, cmd.Stderr = &stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		// Kill the whole process group: builds and `make` spawn children.
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second

	start := time.Now()
	err := cmd.Run()
	r := Result{Wall: time.Since(start), Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if st := cmd.ProcessState; st != nil {
		r.ExitCode = st.ExitCode()
		r.User, r.Sys = st.UserTime(), st.SystemTime()
		if ru, ok := st.SysUsage().(*syscall.Rusage); ok {
			r.PeakRSS = ru.Maxrss * 1024 // Linux reports KiB
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		r.TimedOut = true
		r.Err = fmt.Errorf("timed out after %s", s.Timeout)
	} else if err != nil {
		r.Err = err
	}
	r.Self, r.HasSelf = SelfTiming(r.Stderr)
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

// tailBuffer keeps the last max bytes written.
type tailBuffer struct {
	buf []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) Bytes() []byte { return t.buf }
