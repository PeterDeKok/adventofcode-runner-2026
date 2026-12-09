package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/profile"
)

func TestProfilePrefixIsTheHarnessPrefix(t *testing.T) {
	if profile.HarnessPrefix != IdentPrefix {
		t.Fatalf("profile.HarnessPrefix %q, IdentPrefix %q", profile.HarnessPrefix, IdentPrefix)
	}
}

// busy is an invented solution that spends its time in a map, a helper of
// its own and allocations, and gives the same answer every call.
const busy = `package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func neighbours(m map[int]int, k int) int {
	s := 0
	for d := -2; d <= 2; d++ {
		s += m[k+d]
	}
	return s
}

func solve(part int, input string) (int, error) {
	m := map[int]int{}
	var keep []string
	for i, f := range strings.Fields(input) {
		n, err := strconv.Atoi(f)
		if err != nil {
			return 0, err
		}
		m[i] = n
		keep = append(keep, fmt.Sprint(n*part))
	}
	s := 0
	for i := range 20000 {
		s += neighbours(m, i%len(m))
	}
	return s + len(keep), nil
}

func main() {
	part, _ := strconv.Atoi(os.Args[1])
	b, _ := os.ReadFile(os.Args[2])
	a, err := solve(part, string(b))
	if err != nil {
		os.Exit(3)
	}
	fmt.Println(a)
}
`

// profileRun applies the profile variant to day 1, builds and runs it
// natively with an AOC_OUT, as the runner does.
func profileRun(t *testing.T, dir string, o ProfileOptions) (executor.Result, string) {
	t.Helper()
	c, err := contract.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(t.TempDir(), "input.txt")
	os.WriteFile(in, []byte("3 1 4 1 5 9 2 6 5 3 5 8 9 7 9\n"), 0o644)
	plan, err := c.Resolve(1, 2, "", in, contract.ModeSpeed)
	if err != nil {
		t.Fatal(err)
	}
	var s Session
	t.Cleanup(s.Close)
	a, err := s.ApplyProfile(c, plan, 1, 2, "", in, Where{}, o)
	if err != nil {
		t.Fatal(err)
	}
	if a.Aux != nil {
		t.Fatalf("native profile build has aux files: %v", a.Aux)
	}
	ex := executor.Native{}
	ctx := context.Background()
	b := ex.Run(ctx, executor.Spec{Executor: "go", Dir: dir, Command: a.Plan.Build, Timeout: 3 * time.Minute, Phase: "build"})
	if b.Err != nil {
		t.Fatalf("build: %v\n%s", b.Err, b.Stderr)
	}
	out := t.TempDir()
	r := ex.Run(ctx, executor.Spec{Executor: "go", Dir: dir, Command: a.Plan.Run, Timeout: 2 * time.Minute, Phase: "run", Files: out})
	return r, out
}

func TestProfileHarnessNative(t *testing.T) {
	needGo(t)
	dir := repo(t, map[string]string{"main.go": busy})
	r, out := profileRun(t, dir, ProfileOptions{Samples: 30, Budget: time.Minute})
	if r.Err != nil {
		t.Fatalf("run: %v\n%s", r.Err, r.Stderr)
	}
	if got := executor.Answer(r.Stdout); got != "470636" {
		t.Fatalf("answer %q (stdout %q)", got, r.Stdout)
	}
	for _, n := range []string{profile.CPUFile, profile.AllocsFile, profile.TraceFile, profile.MetaFile, profile.RawCPU, profile.RawAllocObjects, profile.RawAllocSpace, profile.RawDiag} {
		if st, err := os.Stat(filepath.Join(out, n)); err != nil || st.Size() == 0 {
			t.Errorf("%s: %v", n, err)
		}
	}
	var m profile.Meta
	b, _ := os.ReadFile(filepath.Join(out, profile.MetaFile))
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.Harness != version || m.CPUCalls < 2 || m.AllocCalls < 1 || m.TraceCalls < 1 || m.Calls != m.CPUCalls+m.AllocCalls+m.TraceCalls ||
		m.Repeatable != profile.Consistent || m.Target != 30 || m.MedianNS <= 0 || m.Stop != "samples" {
		t.Fatalf("meta %+v", m)
	}
	// The loop ran for about the sample target: 30 samples, 300 ms.
	if m.LoopNS < int64(300*time.Millisecond) {
		t.Fatalf("loop %v", time.Duration(m.LoopNS))
	}
	raw, _ := os.ReadFile(filepath.Join(out, profile.RawCPU))
	if !strings.Contains(string(raw), "main.neighbours") {
		t.Fatalf("cpu traces:\n%.2000s", raw)
	}
	diag, _ := os.ReadFile(filepath.Join(out, profile.RawDiag))
	if !strings.Contains(string(diag), "solve") || !strings.Contains(string(diag), "./main.go:") {
		t.Fatalf("diag:\n%.2000s", diag)
	}
	// Nothing of it in the repo: no harness file, no profile, no default.pgo
	// (bin/ is the contract's own build, as for any run).
	assertRepoUntouched(t, dir, map[string]bool{"aoc.toml": true, "go.mod": true, "d01": true, "d01/main.go": true, "bin": true, "bin/d01": true})

	// A second run diffs against the first one's profiles.
	base := map[string]string{profile.BaseCPU: filepath.Join(out, profile.CPUFile), profile.BaseAllocs: filepath.Join(out, profile.AllocsFile)}
	r, out2 := profileRun(t, dir, ProfileOptions{Samples: 10, Budget: time.Minute, Base: base})
	if r.Err != nil {
		t.Fatalf("run: %v\n%s", r.Err, r.Stderr)
	}
	for _, n := range []string{profile.RawDiffCPU, profile.RawDiffAllocs} {
		if b, err := os.ReadFile(filepath.Join(out2, n)); err != nil || !strings.Contains(string(b), "flat%") {
			t.Errorf("%s: %v %q", n, err, b)
		}
	}
}

// assertRepoUntouched: the repo holds exactly want (relative, slash).
func assertRepoUntouched(t *testing.T, dir string, want map[string]bool) {
	t.Helper()
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		if rel == "." {
			return nil
		}
		if !want[filepath.ToSlash(rel)] {
			t.Errorf("written into the repo: %s", rel)
		}
		return nil
	})
}

func TestProfileHarnessRefusesUnrepeatableSolve(t *testing.T) {
	needGo(t)
	// Package-level state carried between calls: the answer changes.
	src := strings.Replace(busy, "func solve(part int, input string) (int, error) {\n", "var calls int\n\nfunc solve(part int, input string) (int, error) {\n\tcalls++\n\tif calls == 3 {\n\t\treturn -1, nil\n\t}\n", 1)
	dir := repo(t, map[string]string{"main.go": src})
	r, _ := profileRun(t, dir, ProfileOptions{Samples: 20, Budget: time.Minute})
	if r.ExitCode != 4 || !strings.Contains(string(r.Stderr), "solve is not repeatable: iteration 3 gave a different answer") {
		t.Fatalf("exit %d: %s", r.ExitCode, r.Stderr)
	}
	if strings.Contains(string(r.Stdout)+string(r.Stderr), "-1") {
		t.Fatal("the differing answer was printed")
	}
}

func TestApplyProfileRefuses(t *testing.T) {
	dir := repo(t, map[string]string{"main.go": "package main\n\nfunc main() {}\n"})
	c, _ := contract.Load(dir)
	plan, _ := c.Resolve(1, 1, "", "/in", contract.ModeSpeed)
	var s Session
	defer s.Close()
	if _, err := s.ApplyProfile(c, plan, 1, 1, "", "/in", Where{}, ProfileOptions{}); !errors.Is(err, ErrNoProfile) || !strings.Contains(err.Error(), "no func solve") {
		t.Fatalf("no solve: %v", err)
	}
	plan.Executor = "node"
	if _, err := s.ApplyProfile(c, plan, 1, 1, "", "/in", Where{}, ProfileOptions{}); !errors.Is(err, ErrNoProfile) {
		t.Fatalf("node: %v", err)
	}
}

// In a guest the harness files and the baseline's profiles go with the
// build as aux files inside the workspace copy; the run names them by
// their guest paths.
func TestApplyProfileGuest(t *testing.T) {
	dir := repo(t, map[string]string{"main.go": busy})
	c, _ := contract.Load(dir)
	plan, _ := c.Resolve(1, 1, "", "/aoc/input", contract.ModeSpeed)
	baseCPU := filepath.Join(t.TempDir(), "cpu.pprof")
	os.WriteFile(baseCPU, []byte("base"), 0o644)
	var s Session
	defer s.Close()
	a, err := s.ApplyProfile(c, plan, 1, 1, "", "/aoc/input", Where{Guest: "/work"}, ProfileOptions{Samples: 500, Budget: time.Minute,
		Base: map[string]string{profile.BaseCPU: baseCPU, profile.BaseAllocs: "/missing"}})
	if err != nil {
		t.Fatal(err)
	}
	var cpu string
	for n, b := range a.Aux {
		if strings.HasSuffix(n, "/"+profile.BaseCPU) {
			cpu = string(b)
		}
		if strings.HasSuffix(n, profile.BaseAllocs) {
			t.Fatal("a missing baseline profile was sent")
		}
	}
	if cpu != "base" {
		t.Fatalf("aux %v", a.Aux)
	}
	for _, s := range []string{"/work/.aoc-harness-", " 500 60000 1 /aoc/input", "-diff_base /work/.aoc-harness-", "raw-cpu-traces.txt"} {
		if !strings.Contains(a.Plan.Run, s) {
			t.Fatalf("run lacks %q:\n%s", s, a.Plan.Run)
		}
	}
	if strings.Contains(a.Plan.Run, "raw-diff-allocs") {
		t.Fatal("diff against a missing baseline")
	}
	if !strings.Contains(a.Plan.Build, "-m=2 -d=ssa/check_bce/debug=1") || !strings.Contains(a.Plan.Build, "cmd/pprof") {
		t.Fatalf("build:\n%s", a.Plan.Build)
	}
}
