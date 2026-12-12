package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/profile"
)

// The profile variant (aoc profile): the same overlay build as the timing
// harness, with a main that calls solve in a loop with runtime/pprof on.
//
//   - CPU loop: runtime.MemProfileRate = 0 and the CPU profiler on; solve
//     is called until about SAMPLES CPU samples are collected (100 per
//     second of CPU: SAMPLES×10 ms of the process's CPU time, getrusage,
//     not of wall time, so a loaded machine gets as many samples as an
//     idle one), or until the next call would pass 60% of the budget. At
//     least one call.
//   - Allocation window: runtime.MemProfileRate = 1 (every allocation
//     recorded), up to 1 s or 100 calls; skipped when one call, about ten
//     times slower with every allocation recorded, would not fit.
//   - Trace window: runtime/trace for up to 1 s, 5 calls or 32 MiB of
//     trace; a trace over 48 MiB is removed (the run's files are capped
//     at 64 MiB).
//
// Every call's answer is compared with the first call's: a difference
// stops the run (exit 4) with "solve is not repeatable". A solve error
// exits 3, as the timing harness does. The answer is printed once at the
// end; profile-meta.json says what the loop did.

// DefaultSamples is the CPU sample target (aoc profile -samples).
const DefaultSamples = 1000

// ProfileBuildFailed is what the profile build prints when the harness
// did not compile: a profile run has no fallback.
const ProfileBuildFailed = "aoc profile: the profile harness did not build (see the build output)"

// ProfileOptions are a profile run's knobs.
type ProfileOptions struct {
	Samples int           // CPU sample target (DefaultSamples when 0)
	Budget  time.Duration // how long the harness may loop in all
	// Base are the baseline's profiles on the host, by profile.BaseCPU and
	// profile.BaseAllocs: the run diffs against them with go tool pprof
	// -diff_base. A guest gets copies with the build's files.
	Base map[string]string
}

// ErrNoProfile wraps why a solution cannot be profiled.
var ErrNoProfile = errors.New("cannot profile")

// ApplyProfile returns the plan of a profile run: the contract's build,
// then the profile harness, go tool pprof (built from the toolchain, so
// the run can read its profiles where it ran) and the -m=2 rebuild for the
// compiler diagnostics; the run loops solve, then dumps the profiles as
// text into $AOC_OUT for the host (package profile). Nothing is written
// into the repo: the harness files are where Apply puts them.
func (s *Session) ApplyProfile(c *contract.Contract, plan contract.Plan, day, part int, solution, input string, w Where, o ProfileOptions) (Applied, error) {
	a := Applied{Plan: plan}
	if plan.Executor != "go" {
		return a, fmt.Errorf("%w: profiling goes through the timing harness, Go solutions only (executor %q)", ErrNoProfile, plan.Executor)
	}
	rel := c.SolutionDir(day, solution)
	p := s.prepare(filepath.Join(c.Dir, rel), rel, contract.Tags(contract.ModeSpeed), true, w)
	if p.err != nil {
		return a, fmt.Errorf("%w: %s in %s (a profile calls solve(part int, input string) (R, error) in a loop)", ErrNoProfile, p.err, rel)
	}
	q := contract.ShellQuote
	bin, pprof, diag := p.join(p.aux, "bin"), p.join(p.aux, "pprof"), p.join(p.aux, "diag.txt")
	overlay := q(p.join(p.aux, "overlay.json"))
	files := map[string][]byte{}
	for k, v := range p.files {
		files[k] = v
	}
	base := map[string]string{} // base name -> path as the run sees it
	for _, n := range []string{profile.BaseCPU, profile.BaseAllocs} {
		host, ok := o.Base[n]
		if !ok {
			continue
		}
		if w.Guest == "" {
			base[n] = host
			continue
		}
		b, err := os.ReadFile(host)
		if err != nil {
			continue // no diff for it; the report says what it has
		}
		files[p.join(p.auxRel, n)] = b
		base[n] = p.join(p.aux, n)
	}
	if len(files) > 0 {
		a.Aux = files
	}
	build := strings.Join([]string{
		fmt.Sprintf(`cd %s || exit 1`, q(p.pkg)),
		fmt.Sprintf(`go build -overlay %s -o %s . || { echo %s >&2; exit 1; }`, overlay, q(bin), q(ProfileBuildFailed)),
		fmt.Sprintf(`go build -o %s cmd/pprof || echo %s >&2`, q(pprof), q("aoc profile: go tool pprof did not build here; the report will have no facts")),
		`M=$(go list -m 2>/dev/null | head -n 1)`,
		fmt.Sprintf(`go build -overlay %s -gcflags="${M:+$M/...=}-m=2 -d=ssa/check_bce/debug=1" -o /dev/null . 2> %s || true`, overlay, q(diag)),
	}, "\n")
	a.Plan.Build = afterUserBuild(plan.Build, "{\n"+build+"\n}")
	a.Plan.BuildKey = contract.BuildKey(a.Plan.Build, "profile")
	samples := o.Samples
	if samples <= 0 {
		samples = DefaultSamples
	}
	budget := o.Budget
	if budget <= 0 {
		budget = 5 * time.Minute
	}
	pp := func(args, out string) string {
		return fmt.Sprintf(`%s -symbolize=none %s > %s 2>/dev/null`, q(pprof), args, out)
	}
	run := []string{
		fmt.Sprintf(`[ -x %s ] || { echo %s >&2; exit 1; }`, q(bin), q(ProfileBuildFailed)),
		`[ -n "$AOC_OUT" ] || { echo "aoc profile: no AOC_OUT" >&2; exit 1; }`,
		fmt.Sprintf(`%s %d %d %d %s || exit $?`, q(bin), samples, budget.Milliseconds(), part, q(input)),
		`cd "$AOC_OUT" || exit 1`,
		fmt.Sprintf(`head -c 16777216 %s > %s 2>/dev/null`, q(diag), profile.RawDiag),
		fmt.Sprintf(`if [ -x %s ]; then`, q(pprof)),
		"  " + pp("-unit=ns -traces "+profile.CPUFile, profile.RawCPU),
		fmt.Sprintf(`  if [ -f %s ]; then`, profile.AllocsFile),
		"    " + pp("-sample_index=alloc_objects -traces "+profile.AllocsFile, profile.RawAllocObjects),
		"    " + pp("-sample_index=alloc_space -unit=B -traces "+profile.AllocsFile, profile.RawAllocSpace),
		"  fi",
	}
	if b, ok := base[profile.BaseCPU]; ok {
		run = append(run, fmt.Sprintf(`  [ -f %s ] && %s`, q(b), pp("-top -nodecount=25 -diff_base "+q(b)+" "+profile.CPUFile, profile.RawDiffCPU)))
	}
	if b, ok := base[profile.BaseAllocs]; ok {
		run = append(run, fmt.Sprintf(`  [ -f %s ] && [ -f %s ] && %s`, q(b), profile.AllocsFile,
			pp("-top -nodecount=25 -sample_index=alloc_objects -diff_base "+q(b)+" "+profile.AllocsFile, profile.RawDiffAllocs)))
	}
	run = append(run, "fi", "exit 0")
	a.Plan.Run = strings.Join(run, "\n")
	a.Active = true
	return a, nil
}

// profileSource is the profile variant's harness file. Like
// harnessSource, every package-level name and import carries the prefix,
// and it refers to the solution's solve and nothing else of it.
func profileSource(id string) []byte {
	p := IdentPrefix + id + "_"
	r := strings.NewReplacer("PFX_", p, "HARNESSVERSION", version,
		"CPUFILE", profile.CPUFile, "ALLOCSFILE", profile.AllocsFile, "TRACEFILE", profile.TraceFile, "METAFILE", profile.MetaFile)
	return []byte(r.Replace(`// Code generated by aoc (profile harness); DO NOT EDIT.
// Built next to the solution with go build -overlay; never in the repo.

package main

import (
	PFX_json "encoding/json"
	PFX_fmt "fmt"
	PFX_os "os"
	PFX_filepath "path/filepath"
	PFX_runtime "runtime"
	PFX_pprof "runtime/pprof"
	PFX_trace "runtime/trace"
	PFX_sort "sort"
	PFX_strconv "strconv"
	PFX_syscall "syscall"
	PFX_time "time"
)

// PFX_meta is METAFILE.
type PFX_meta struct {
	Harness    string ` + "`json:\"harness\"`" + `
	Go         string ` + "`json:\"go\"`" + `
	Calls      int    ` + "`json:\"calls\"`" + `
	CPUCalls   int    ` + "`json:\"cpu_calls\"`" + `
	AllocCalls int    ` + "`json:\"alloc_calls\"`" + `
	TraceCalls int    ` + "`json:\"trace_calls\"`" + `
	MedianNS   int64  ` + "`json:\"median_ns\"`" + `
	MinNS      int64  ` + "`json:\"min_ns\"`" + `
	LoopNS     int64  ` + "`json:\"loop_ns\"`" + `
	Target     int    ` + "`json:\"target\"`" + `
	Stop       string ` + "`json:\"stop\"`" + `
	Repeatable string ` + "`json:\"repeatable\"`" + `
	AllocNote  string ` + "`json:\"alloc_note,omitempty\"`" + `
	TraceNote  string ` + "`json:\"trace_note,omitempty\"`" + `
	TraceBytes int64  ` + "`json:\"trace_bytes,omitempty\"`" + `
}

// PFX_state is the loop's: the first answer, and the calls so far.
type PFX_state struct {
	part  int
	input string
	first string
	calls int
}

// PFX_call calls solve once and compares its answer with the first call's.
func (PFX_s *PFX_state) PFX_call() int64 {
	PFX_t0 := PFX_time.Now()
	PFX_answer, PFX_err := solve(PFX_s.part, PFX_s.input)
	PFX_ns := PFX_time.Since(PFX_t0).Nanoseconds()
	PFX_s.calls++
	if PFX_err != nil {
		PFX_fail(3, PFX_fmt.Sprintf("part %d: %v", PFX_s.part, PFX_err))
	}
	PFX_got := PFX_fmt.Sprint(PFX_answer)
	if PFX_s.calls == 1 {
		PFX_s.first = PFX_got
	} else if PFX_got != PFX_s.first {
		PFX_fail(4, PFX_fmt.Sprintf("solve is not repeatable: iteration %d gave a different answer (package-level state, or the input changed in place?)", PFX_s.calls))
	}
	return PFX_ns
}

// PFX_cpu is the process's CPU time so far (user and system, every
// thread): what the CPU profiler samples, 100 times per second of it.
func PFX_cpu() PFX_time.Duration {
	var PFX_ru PFX_syscall.Rusage
	if PFX_err := PFX_syscall.Getrusage(PFX_syscall.RUSAGE_SELF, &PFX_ru); PFX_err != nil {
		PFX_fail(1, "getrusage: "+PFX_err.Error())
	}
	return PFX_time.Duration(PFX_ru.Utime.Nano() + PFX_ru.Stime.Nano())
}

// PFX_fail stops the profilers (their files stay readable) and exits.
func PFX_fail(PFX_code int, PFX_msg string) {
	PFX_pprof.StopCPUProfile()
	PFX_trace.Stop()
	_, _ = PFX_fmt.Fprintln(PFX_os.Stderr, PFX_msg)
	PFX_os.Exit(PFX_code)
}

// PFX_counter counts what the trace writes.
type PFX_counter struct {
	f *PFX_os.File
	n int64
}

func (PFX_c *PFX_counter) Write(PFX_b []byte) (int, error) {
	PFX_n, PFX_err := PFX_c.f.Write(PFX_b)
	PFX_c.n += int64(PFX_n)
	return PFX_n, PFX_err
}

// main: SAMPLES BUDGET_MS PART INPUT; the files go to $AOC_OUT.
func main() {
	PFX_runtime.MemProfileRate = 0 // the allocation window sets it to 1
	if len(PFX_os.Args) != 5 {
		PFX_fail(2, "usage: SAMPLES BUDGET_MS PART INPUT (aoc profile harness)")
	}
	PFX_samples, PFX_e1 := PFX_strconv.Atoi(PFX_os.Args[1])
	PFX_budgetMS, PFX_e2 := PFX_strconv.Atoi(PFX_os.Args[2])
	PFX_part, PFX_e3 := PFX_strconv.Atoi(PFX_os.Args[3])
	if PFX_e1 != nil || PFX_e2 != nil || PFX_e3 != nil || PFX_samples < 1 || PFX_budgetMS < 1 {
		PFX_fail(2, "usage: SAMPLES BUDGET_MS PART INPUT (aoc profile harness)")
	}
	PFX_raw, PFX_err := PFX_os.ReadFile(PFX_os.Args[4])
	if PFX_err != nil {
		PFX_fail(1, PFX_err.Error())
	}
	PFX_out := PFX_os.Getenv("AOC_OUT")
	if PFX_out == "" {
		PFX_fail(2, "aoc profile harness: no AOC_OUT")
	}
	PFX_s := &PFX_state{part: PFX_part, input: string(PFX_raw)}
	PFX_m := PFX_meta{Harness: "HARNESSVERSION", Go: PFX_runtime.Version(), Target: PFX_samples, Stop: "samples"}
	PFX_start := PFX_time.Now()
	PFX_deadline := PFX_start.Add(PFX_time.Duration(PFX_budgetMS) * PFX_time.Millisecond)
	PFX_cpuEnd := PFX_start.Add(PFX_time.Duration(PFX_budgetMS) * PFX_time.Millisecond * 6 / 10)
	PFX_target := PFX_time.Duration(PFX_samples) * 10 * PFX_time.Millisecond

	// The CPU loop.
	PFX_f, PFX_err := PFX_os.Create(PFX_filepath.Join(PFX_out, "CPUFILE"))
	if PFX_err != nil {
		PFX_fail(1, PFX_err.Error())
	}
	if PFX_err := PFX_pprof.StartCPUProfile(PFX_f); PFX_err != nil {
		PFX_fail(1, PFX_err.Error())
	}
	var PFX_times []int64
	PFX_stride, PFX_skip := 1, 0
	// The target is CPU time. It is read (a syscall) only once the wall
	// clock says the target could have been reached, and after that once
	// the CPU still missing could have accrued: not on every call.
	PFX_loop, PFX_cpu0 := PFX_time.Now(), PFX_cpu()
	PFX_check := PFX_loop.Add(PFX_target)
	for {
		PFX_ns := PFX_s.PFX_call()
		PFX_m.CPUCalls++
		if PFX_skip == 0 {
			PFX_times = append(PFX_times, PFX_ns)
			if len(PFX_times) == 1<<16 { // keep every other one: a median needs no more
				PFX_kept := PFX_times[:0]
				for PFX_i := 0; PFX_i < len(PFX_times); PFX_i += 2 {
					PFX_kept = append(PFX_kept, PFX_times[PFX_i])
				}
				PFX_times, PFX_stride = PFX_kept, PFX_stride*2
			}
		}
		PFX_skip = (PFX_skip + 1) % PFX_stride
		if PFX_now := PFX_time.Now(); !PFX_now.Before(PFX_check) {
			PFX_left := PFX_target - (PFX_cpu() - PFX_cpu0)
			if PFX_left <= 0 {
				break
			}
			PFX_check = PFX_now.Add(PFX_left)
		}
		if PFX_time.Now().Add(PFX_time.Duration(PFX_ns)).After(PFX_cpuEnd) {
			PFX_m.Stop = "time limit"
			break
		}
	}
	PFX_m.LoopNS = PFX_time.Since(PFX_loop).Nanoseconds()
	PFX_pprof.StopCPUProfile()
	if PFX_err := PFX_f.Close(); PFX_err != nil {
		PFX_fail(1, PFX_err.Error())
	}
	PFX_sort.Slice(PFX_times, func(PFX_i, PFX_j int) bool { return PFX_times[PFX_i] < PFX_times[PFX_j] })
	PFX_m.MedianNS, PFX_m.MinNS = PFX_times[len(PFX_times)/2], PFX_times[0]
	PFX_est := PFX_time.Duration(PFX_m.MedianNS)

	// The allocation window: every allocation recorded.
	if PFX_time.Now().Add(10 * PFX_est).After(PFX_deadline) {
		PFX_m.AllocNote = "skipped: a call with every allocation recorded would not fit in the time limit"
	} else {
		PFX_runtime.MemProfileRate = 1
		PFX_w0 := PFX_time.Now()
		for PFX_m.AllocCalls == 0 || (PFX_time.Since(PFX_w0) < PFX_time.Second && PFX_m.AllocCalls < 100 && !PFX_time.Now().Add(10*PFX_est).After(PFX_deadline)) {
			PFX_s.PFX_call()
			PFX_m.AllocCalls++
		}
		PFX_runtime.MemProfileRate = 0
		PFX_runtime.GC() // publishes the window's allocations
		PFX_a, PFX_err := PFX_os.Create(PFX_filepath.Join(PFX_out, "ALLOCSFILE"))
		if PFX_err != nil {
			PFX_fail(1, PFX_err.Error())
		}
		if PFX_err := PFX_pprof.Lookup("allocs").WriteTo(PFX_a, 0); PFX_err != nil {
			PFX_fail(1, PFX_err.Error())
		}
		if PFX_err := PFX_a.Close(); PFX_err != nil {
			PFX_fail(1, PFX_err.Error())
		}
	}

	// The trace window: bounded in time, calls and size.
	PFX_tpath := PFX_filepath.Join(PFX_out, "TRACEFILE")
	if PFX_time.Now().Add(2 * PFX_est).After(PFX_deadline) {
		PFX_m.TraceNote = "skipped: another call would not fit in the time limit"
	} else {
		PFX_tf, PFX_err := PFX_os.Create(PFX_tpath)
		if PFX_err != nil {
			PFX_fail(1, PFX_err.Error())
		}
		PFX_c := &PFX_counter{f: PFX_tf}
		if PFX_err := PFX_trace.Start(PFX_c); PFX_err != nil {
			PFX_fail(1, PFX_err.Error())
		}
		PFX_w0 := PFX_time.Now()
		for PFX_m.TraceCalls == 0 || (PFX_time.Since(PFX_w0) < PFX_time.Second && PFX_m.TraceCalls < 5 && PFX_c.n < 32<<20 && !PFX_time.Now().Add(PFX_est).After(PFX_deadline)) {
			PFX_s.PFX_call()
			PFX_m.TraceCalls++
		}
		PFX_trace.Stop()
		_ = PFX_tf.Close()
		PFX_m.TraceBytes = PFX_c.n
		if PFX_c.n > 48<<20 {
			_ = PFX_os.Remove(PFX_tpath)
			PFX_m.TraceNote = PFX_fmt.Sprintf("trace.out removed: %d MiB is over the 48 MiB a run's files leave for it", PFX_c.n>>20)
			PFX_m.TraceBytes = 0
		}
	}

	PFX_m.Calls = PFX_s.calls
	PFX_m.Repeatable = "consistent"
	if PFX_s.calls < 2 {
		PFX_m.Repeatable = "unchecked"
	}
	PFX_b, _ := PFX_json.Marshal(PFX_m)
	if PFX_err := PFX_os.WriteFile(PFX_filepath.Join(PFX_out, "METAFILE"), append(PFX_b, '\n'), 0o644); PFX_err != nil {
		PFX_fail(1, PFX_err.Error())
	}
	if _, PFX_err := PFX_fmt.Println(PFX_s.first); PFX_err != nil {
		PFX_os.Exit(1)
	}
}
`))
}
