package executor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A run made while benchmark mode is on (aoc-bench-mode's state file
// exists: turbo off) is labelled so; a build is not, and neither is a run
// once the mode is off.
func TestNativeRunLabelledInBenchMode(t *testing.T) {
	old := BenchModeState
	t.Cleanup(func() { BenchModeState = old })
	BenchModeState = filepath.Join(t.TempDir(), "aoc-bench-mode.state")
	run := func(phase string) Result {
		return Native{}.Run(context.Background(), Spec{Executor: "go", Dir: t.TempDir(), Command: "echo 1", Phase: phase})
	}
	if r := run("run"); r.Bench != "" {
		t.Fatalf("mode off: %q", r.Bench)
	}
	os.WriteFile(BenchModeState, nil, 0o600)
	if r := run("run"); r.Bench != BenchModeNote || r.Err != nil {
		t.Fatalf("mode on: %q %v", r.Bench, r.Err)
	}
	if r := run("build"); r.Bench != "" {
		t.Fatalf("build: %q", r.Bench)
	}
	if got := WithBenchMode("dev: warm VM, not a benchmark"); got != "dev: warm VM, not a benchmark; turbo off (bench mode)" {
		t.Fatalf("appended: %q", got)
	}
}

// Security invariant 1 (native part): nothing of the tool's environment, and
// in particular no session cookie, reaches a solution's process.
func TestNativeEnvironmentIsAllowlisted(t *testing.T) {
	host := map[string]string{
		"PATH":              "/usr/bin:/bin",
		"HOME":              "/home/x",
		"AOC_SESSION":       "COOKIE-123",
		"AOC_CONFIG_DIR":    "/home/x/.config/aoc",
		"AWS_SECRET":        "nope",
		"GITHUB_TOKEN":      "nope",
		"SOMETHING_COOKIE":  "COOKIE-123",
		"XDG_CONFIG_HOME":   "/home/x/.config",
		"SSH_AUTH_SOCK":     "/tmp/agent",
		"DBUS_SESSION_BUS_": "x",
	}
	n := Native{Getenv: func(k string) string { return host[k] }}
	r := n.Run(context.Background(), Spec{Executor: "go", Dir: t.TempDir(), Command: "env"})
	if r.Err != nil {
		t.Fatal(r.Err, string(r.Stderr))
	}
	// AOC_MODE is the tool's own, chosen per run, never the host's.
	out := strings.Replace(string(r.Stdout), "AOC_MODE=speed\n", "", 1)
	if strings.Contains(out, "COOKIE-123") || strings.Contains(out, "AOC_") || strings.Contains(out, "nope") ||
		strings.Contains(out, "SSH_AUTH_SOCK") || strings.Contains(out, "XDG_CONFIG_HOME") {
		t.Fatalf("leaked into the executor:\n%s", out)
	}
	if !strings.Contains(out, "HOME=/home/x") {
		t.Fatalf("allowlisted variable missing:\n%s", out)
	}
}

// The run mode reaches every phase as AOC_MODE ("" is speed), and the
// contract's Env cannot set it.
func TestNativeModeEnv(t *testing.T) {
	for _, tc := range []struct{ mode, phase, want string }{
		{"", "build", "speed"}, {"debug", "build", "debug"}, {"draw", "run", "draw"}, {"speed", "run", "speed"},
	} {
		r := Native{}.Run(context.Background(), Spec{Executor: "go", Dir: t.TempDir(), Command: `echo "$AOC_MODE"`, Phase: tc.phase, Mode: tc.mode})
		if r.Err != nil || Answer(r.Stdout) != tc.want {
			t.Errorf("mode %q %s: %q %v", tc.mode, tc.phase, r.Stdout, r.Err)
		}
	}
	r := Native{}.Run(context.Background(), Spec{Executor: "go", Dir: t.TempDir(), Command: "true", Env: []string{"AOC_MODE=draw"}})
	if r.Err == nil {
		t.Error("Env must not set AOC_MODE")
	}
}

func TestNativeRunMetricsAndAnswer(t *testing.T) {
	r := Native{}.Run(context.Background(), Spec{
		Executor: "go", Dir: t.TempDir(),
		Command: `echo debug; echo '{"aoc_timing_ns": 1500}' >&2; echo "  42  "`,
	})
	if r.Err != nil || r.ExitCode != 0 {
		t.Fatal(r.Err)
	}
	if Answer(r.Stdout) != "42" {
		t.Fatalf("answer %q", Answer(r.Stdout))
	}
	if !r.HasSelf || r.Self != 1500 {
		t.Fatalf("self timing %v %v", r.Self, r.HasSelf)
	}
	if r.Wall <= 0 || r.PeakRSS <= 0 {
		t.Fatalf("metrics missing: %+v", r)
	}
}

func TestNativeTimeoutKillsProcessGroup(t *testing.T) {
	start := time.Now()
	r := Native{}.Run(context.Background(), Spec{
		Executor: "go", Dir: t.TempDir(), Timeout: 200 * time.Millisecond,
		Command: "sleep 30 & sleep 30; wait",
	})
	if !r.TimedOut || time.Since(start) > 5*time.Second {
		t.Fatalf("timeout not enforced: %+v after %v", r, time.Since(start))
	}
}

func TestUnsupportedExecutor(t *testing.T) {
	r := Native{}.Run(context.Background(), Spec{Executor: "cobol", Command: "true"})
	if !errors.Is(r.Err, ErrUnsupported) {
		t.Fatal(r.Err)
	}
}

func TestFailingCommand(t *testing.T) {
	r := Native{}.Run(context.Background(), Spec{Executor: "node", Dir: t.TempDir(), Command: "echo boom >&2; exit 3"})
	if r.Err == nil || r.ExitCode != 3 || !strings.Contains(string(r.Stderr), "boom") {
		t.Fatalf("%+v", r)
	}
}

// Review item 3: a solution printing in a loop is stopped at the stdout cap
// instead of growing memory until the time limit.
func TestStdoutIsCapped(t *testing.T) {
	start := time.Now()
	r := Native{MaxStdout: 1 << 20}.Run(context.Background(), Spec{
		Executor: "go", Dir: t.TempDir(), Command: "yes 'a line that never ends'", Timeout: 30 * time.Second,
	})
	if !errors.Is(r.Err, ErrStdoutLimit) || r.TimedOut {
		t.Fatalf("want ErrStdoutLimit, got %v (timed out %v)", r.Err, r.TimedOut)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("phase not stopped promptly: %v", took)
	}
	if len(r.Stdout) > 1<<20 {
		t.Fatalf("kept %d bytes of stdout", len(r.Stdout))
	}
	if !strings.Contains(string(r.Stdout), "a line that never ends\n") {
		t.Fatalf("tail lost: %q", r.Stdout[max(0, len(r.Stdout)-100):])
	}
}

func TestTailBufferKeepsTheTail(t *testing.T) {
	b := &tailBuffer{keep: 10, limit: 10}
	for i := range 1000 {
		b.Write([]byte{byte('0' + i%10)})
	}
	if got := string(b.Bytes()); got != "0123456789" {
		t.Fatalf("tail %q", got)
	}
	if !b.overflowed || cap(b.buf) > 64 {
		t.Fatalf("overflowed %v, cap %d", b.overflowed, cap(b.buf))
	}
	// A limit far above what is kept: memory follows keep, the count all.
	big := &tailBuffer{keep: 1 << 10, limit: 64 << 20}
	p := make([]byte, 700)
	for range 100000 {
		big.Write(p)
	}
	if !big.overflowed || len(big.Bytes()) != 1<<10 || cap(big.buf) > 8<<10 {
		t.Fatalf("overflowed %v, kept %d, cap %d", big.overflowed, len(big.Bytes()), cap(big.buf))
	}
	one := &tailBuffer{keep: 4}
	one.Write([]byte("0123456789"))
	one.Write([]byte("ab"))
	if string(one.Bytes()) != "89ab" || one.overflowed {
		t.Fatalf("large write: %q", one.Bytes())
	}
}

// The default stdout limit is 256 MiB: a run printing past the old 16 MiB
// is not stopped, and its answer (stdout's last line) survives.
func TestStdoutPastOldLimit(t *testing.T) {
	if DefaultMaxStdout != 256<<20 {
		t.Fatalf("DefaultMaxStdout %d", DefaultMaxStdout)
	}
	var streamed int
	r := Native{}.Run(context.Background(), Spec{
		Executor: "go", Dir: t.TempDir(), Timeout: 30 * time.Second,
		Command: "head -c 20000000 /dev/zero | tr '\\0' a; echo; echo 42",
		Output:  func(_ Stream, _ time.Duration, p []byte) { streamed += len(p) },
	})
	if r.Err != nil || Answer(r.Stdout) != "42" || len(r.Stdout) > StdoutTail || streamed != 20000004 {
		t.Fatalf("err %v, answer %q, kept %d, streamed %d", r.Err, Answer(r.Stdout), len(r.Stdout), streamed)
	}
}

// Tool-chosen variables reach the phase; AOC_* never does, even explicitly.
func TestSpecEnv(t *testing.T) {
	r := Native{}.Run(context.Background(), Spec{Executor: "go", Dir: t.TempDir(), Command: `echo "$PUZZLE_SAMPLES"`, Env: []string{"PUZZLE_SAMPLES=/x/s.json"}})
	if r.Err != nil || strings.TrimSpace(string(r.Stdout)) != "/x/s.json" {
		t.Fatalf("%q %v", r.Stdout, r.Err)
	}
	r = Native{}.Run(context.Background(), Spec{Executor: "go", Dir: t.TempDir(), Command: "true", Env: []string{"AOC_SESSION=x"}})
	if r.Err == nil {
		t.Fatal("AOC_ variable passed to a phase")
	}
}
