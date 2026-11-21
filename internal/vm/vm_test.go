package vm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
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
	r, _, err := s.Exec(ctx, agent.Exec{Command: "node --version; touch /usr/x 2>&1 || echo ro; echo ok > /work/w && cat /work/w", Dir: "/work"})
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
	if s.Hello.Perf != (r.Instructions != nil) {
		t.Fatalf("instructions %v with perf %v", r.Instructions, s.Hello.Perf)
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
	r, _, err := s.Exec(ctx, agent.Exec{Command: "echo ok", Dir: "/work"})
	if err != nil || r.ExitCode != 0 || string(r.Stdout) != "ok\n" {
		t.Fatalf("exec: %+v %v", r, err)
	}
	if r.Instructions != nil || r.PeakMemory == nil {
		t.Fatalf("metrics: %+v", r)
	}
}
