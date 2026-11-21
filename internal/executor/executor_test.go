package executor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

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
	out := string(r.Stdout)
	if strings.Contains(out, "COOKIE-123") || strings.Contains(out, "AOC_") || strings.Contains(out, "nope") ||
		strings.Contains(out, "SSH_AUTH_SOCK") || strings.Contains(out, "XDG_CONFIG_HOME") {
		t.Fatalf("leaked into the executor:\n%s", out)
	}
	if !strings.Contains(out, "HOME=/home/x") {
		t.Fatalf("allowlisted variable missing:\n%s", out)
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
