package app

import (
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
)

// Security invariant 3: teammates' code only ever runs in VMs. The benchmark
// engine the tool builds has no other machine than the VM executor, sized by
// the fixed benchmark profile.
func TestBenchmarksRunOnlyInVMs(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"AOC_DATA_DIR": dir + "/d", "AOC_CONFIG_DIR": dir + "/c", "AOC_CACHE_DIR": dir + "/x", "HOME": dir}
	a, err := Open(Options{Getenv: func(k string) string { return env[k] }})
	if err != nil {
		t.Fatal(err)
	}
	e := a.BenchEngine(nil)
	m, ok := e.Machine.(bench.VMMachine)
	if !ok {
		t.Fatalf("benchmark machine is %T, want bench.VMMachine", e.Machine)
	}
	if m.RunCPUs != bench.Profile.CPUs || m.RunMemMB != bench.Profile.MemoryMB || e.Profile != bench.Profile.String() {
		t.Fatalf("VM profile: %d CPUs, %d MB, %q", m.RunCPUs, m.RunMemMB, e.Profile)
	}
	if e.Warmups != 2 || e.Reps != 10 {
		t.Fatalf("statistics: %d warmups, %d reps", e.Warmups, e.Reps)
	}
}
