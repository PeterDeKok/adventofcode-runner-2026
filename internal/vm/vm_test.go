package vm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
)

// assetsDir returns built VM assets ($AOC_VM_ASSETS, from `make vm`) or
// skips: VM tests need KVM, QEMU and the images.
func assetsDir(t *testing.T) string {
	t.Helper()
	d := os.Getenv("AOC_VM_ASSETS")
	if d == "" {
		t.Skip("set AOC_VM_ASSETS to built VM assets (make vm) to run VM tests")
	}
	for _, c := range HostChecks() {
		if !c.OK {
			t.Skipf("host cannot run VMs: %s %s", c.Name, c.Status)
		}
	}
	abs, _ := filepath.Abs(d)
	return abs
}

// A VM boots with the pinned kernel, the agent answers, a phase runs in its
// own cgroup with memory.peak, and the root filesystem is read-only.
func TestBootAndExec(t *testing.T) {
	dir := assetsDir(t)
	ctx := context.Background()
	start := time.Now()
	s, err := Start(ctx, SessionOptions{Assets: dir, Executor: "node", CPUs: 2, MemoryMB: 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	t.Logf("boot %v; %+v", time.Since(start), s.Hello)
	if s.Hello.Kernel != pinnedKernel(t) || s.Hello.CPUs != 2 || (!s.Hello.Perf && s.Hello.PerfErr == "") {
		t.Fatalf("hello: %+v", s.Hello)
	}
	r, _, err := s.Exec(ctx, agent.Exec{Command: "node --version; touch /usr/x 2>&1 || echo ro; echo ok > /work/w && cat /work/w", Dir: "/work"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := string(r.Stdout)
	if r.ExitCode != 0 || !strings.HasPrefix(out, "v24.") || !strings.Contains(out, "Read-only file system") || !strings.Contains(out, "ok") {
		t.Fatalf("exec: %+v %q", r, out)
	}
	if r.PeakMemory == nil || *r.PeakMemory == 0 || r.UserNS == nil {
		t.Fatalf("metrics: %+v", r)
	}
	if (s.Counting != "") != (r.Instructions != nil) {
		t.Fatalf("instructions %v with counting %q (%s)", r.Instructions, s.Counting, s.CountNote)
	}
}

// A VM streams each stream up to its agent's limit: 256 MiB for an agent
// with stream256, so 20 MiB of each arrives whole and stdout is not over
// its limit; an older agent stops at 16 MiB and says the rest was cut.
// Either way only stdout's end comes back in the result.
func TestStreamsPastOldLimitInVM(t *testing.T) {
	dir := assetsDir(t)
	ctx := context.Background()
	s, err := Start(ctx, SessionOptions{Assets: dir, Executor: "node", CPUs: 2, MemoryMB: 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const n = 20 << 20
	cmd := fmt.Sprintf("head -c %d /dev/zero | tr '\\0' a; echo; echo 42; head -c %d /dev/zero | tr '\\0' b >&2", n, n)
	var sent [3]int
	r, _, err := s.Exec(ctx, agent.Exec{Command: cmd, Dir: "/work"}, func(st executor.Stream, _ time.Duration, p []byte) { sent[st] += len(p) })
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("agent %s caps %v: sent %v, cut %v, overflow %v", s.Hello.BuildName(), s.Hello.Caps, sent, r.OutputCut, r.StdoutOverflow)
	if len(r.Stdout) > agent.ResultStdoutMax {
		t.Fatalf("result stdout %d bytes", len(r.Stdout))
	}
	if !s.Hello.Has(agent.CapStream256) {
		if !r.StdoutOverflow || !r.OutputCut || sent[executor.Stdout] > agent.StreamMaxOld {
			t.Fatalf("older agent: %+v sent %v", r, sent)
		}
		return
	}
	if r.ExitCode != 0 || r.StdoutOverflow || r.OutputCut || sent[executor.Stdout] != n+4 || sent[executor.Stderr] != n || !strings.HasSuffix(string(r.Stdout), "a\n42\n") {
		t.Fatalf("exit %d overflow %v cut %v sent %v", r.ExitCode, r.StdoutOverflow, r.OutputCut, sent)
	}
}

func pinnedKernel(t *testing.T) string {
	v, _, err := PinnedKernel()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A host that gives the VM no PMU at all, as KVM does on hybrid Intel CPUs
// from Linux 6.2 on (pmu=off reproduces it anywhere): runs still work, and
// instructions are missing with the reason, never 0.
func TestNoPMUInVM(t *testing.T) {
	dir := assetsDir(t)
	ctx := context.Background()
	s, err := Start(ctx, SessionOptions{Assets: dir, Executor: "node", CPUs: 2, MemoryMB: 1024, cpu: "host,pmu=off"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Hello.Perf || !strings.Contains(s.Hello.PerfErr, "no virtual PMU") {
		t.Fatalf("hello: %+v", s.Hello)
	}
	r, _, err := s.Exec(ctx, agent.Exec{Command: "echo ok", Dir: "/work"}, nil)
	if err != nil || r.ExitCode != 0 || string(r.Stdout) != "ok\n" {
		t.Fatalf("exec: %+v %v", r, err)
	}
	if r.PeakMemory == nil {
		t.Fatalf("metrics: %+v", r)
	}
	// Without a PMU in the VM, counts come from the host when the host
	// allows it, and are missing with the reason otherwise.
	t.Logf("counting %q: %s", s.Counting, s.CountNote)
	switch s.Counting {
	case "host":
		if r.Instructions == nil || *r.Instructions <= 0 {
			t.Fatalf("host counting gave %v", r.Instructions)
		}
	case "":
		if r.Instructions != nil || !strings.Contains(s.CountNote, "no virtual PMU") || !strings.Contains(s.CountNote, "host-side counting") {
			t.Fatalf("no counting: %v %q", r.Instructions, s.CountNote)
		}
	default:
		t.Fatalf("counting %q in a VM without a PMU", s.Counting)
	}
}

// Host-side counts follow the work done in the guest: ten times the loop,
// roughly ten times the instructions (the agent's share is small).
func TestHostCountingInVMScalesWithWork(t *testing.T) {
	dir := assetsDir(t)
	ctx := context.Background()
	s, err := Start(ctx, SessionOptions{Assets: dir, Executor: "node", CPUs: 2, MemoryMB: 1024, cpu: "host,pmu=off"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Counting != "host" {
		t.Skipf("host-side counting unavailable: %s", s.CountNote)
	}
	count := func(n int) int64 {
		r, _, err := s.Exec(ctx, agent.Exec{Command: fmt.Sprintf("node -e 'let x=0; for (let i=0;i<%d;i++) x+=i; console.log(x>0)'", n), Dir: "/work"}, nil)
		if err != nil || r.ExitCode != 0 || r.Instructions == nil {
			t.Fatalf("exec: %+v %v", r, err)
		}
		return *r.Instructions
	}
	small, big := count(10_000_000), count(100_000_000)
	t.Logf("10M iterations: %d instructions; 100M: %d", small, big)
	if big < 5*small {
		t.Fatalf("counts do not follow the work: %d vs %d", small, big)
	}
}

// A RunVM runs many times on one boot; fresh runs see nothing earlier runs
// wrote, and the workspace stays sealed.
func TestRunVMFreshRuns(t *testing.T) {
	dir := assetsDir(t)
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "solve.sh"), []byte("#!/bin/sh\nls -A . /tmp /run | tr '\\n' ' '\necho x > memo; echo x > /tmp/memo; echo x > /work/memo 2>/dev/null || echo sealed\n"), 0o755)
	e := &Executor{Assets: dir, ProxyPipe: testProxyPipe()}
	ctx := context.Background()
	v, err := e.StartRun(ctx, executor.Spec{Executor: "node", Dir: repo})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	var outs []string
	for range 3 {
		r, err := v.Run(ctx, RunOptions{Command: "./solve.sh", Fresh: true, Timeout: 10 * time.Second})
		if err != nil || r.Err != nil || r.ProcWall <= 0 {
			t.Fatalf("%+v %v", r, err)
		}
		outs = append(outs, string(r.Stdout))
	}
	if outs[1] != outs[2] || strings.Contains(outs[2], "memo") || !strings.Contains(outs[2], "sealed") {
		t.Fatalf("runs:\n%q\n%q\n%q", outs[0], outs[1], outs[2])
	}
	// A run VM runs one build, in that build's mode (benchmarks: speed).
	w, err := e.StartRun(ctx, executor.Spec{Executor: "node", Dir: repo, Mode: "speed"})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if r, err := w.Run(ctx, RunOptions{Command: `echo "$AOC_MODE"`, Fresh: true, Timeout: 10 * time.Second}); err != nil || strings.TrimSpace(string(r.Stdout)) != "speed" {
		t.Fatalf("AOC_MODE in a run VM: %q %v", r.Stdout, err)
	}
	// Benchmarks run real inputs: AOC_INPUT_KIND=input and no params; a
	// sample run in a run VM gets its params.
	show := `env | grep -E '^AOC_(INPUT_KIND|PARAM_)' | sort | tr '\n' ' '`
	if r, err := w.Run(ctx, RunOptions{Command: show, Fresh: true, Timeout: 10 * time.Second}); err != nil || strings.TrimSpace(string(r.Stdout)) != "AOC_INPUT_KIND=input" {
		t.Fatalf("input env in a benchmark run: %q %v", r.Stdout, err)
	}
	if r, err := w.Run(ctx, RunOptions{Command: show, Fresh: true, Timeout: 10 * time.Second, InputKind: "sample", Params: map[string]string{"steps": "6"}}); err != nil || strings.TrimSpace(string(r.Stdout)) != "AOC_INPUT_KIND=sample AOC_PARAM_STEPS=6" {
		t.Fatalf("input env in a sample run: %q %v", r.Stdout, err)
	}
}
