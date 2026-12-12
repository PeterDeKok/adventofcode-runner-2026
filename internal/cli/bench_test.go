package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/stale"
)

// A benchmark whose runs printed different answers keeps its numbers, but
// marked unreliable and explained; a steady one reads as before.
func TestLocalTableMarksNondeterministic(t *testing.T) {
	at := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	steady := bench.Version{Solution: "main", Part: 1, Code: "abc", MedianNS: 2e6, LoNS: 1e6, HiNS: 3e6, Runs: 10, Verdict: "correct", Canonical: true, Personal: true, At: at}
	out := localTable([]bench.Version{steady})
	if strings.Contains(out, "!") || strings.Contains(out, "nondeterministic") {
		t.Fatalf("steady:\n%s", out)
	}
	odd := steady
	odd.Part, odd.Verdict, odd.Nondeterministic, odd.Differs = 2, "unverified", true, "7291 ×8 · 7290 ×5"
	out = localTable([]bench.Version{steady, odd})
	lines := strings.Split(out, "\n")
	if len(lines) < 5 || !strings.Contains(lines[3], "2ms !") || !strings.Contains(lines[3], "3ms !") ||
		lines[4] != "  ⚠ nondeterministic: its runs printed different answers (7291 ×8 · 7290 ×5); the times are unreliable" ||
		!strings.Contains(out, "! unreliable: the code did different work between runs") || strings.Contains(lines[2], "!") {
		t.Fatalf("odd:\n%s", out)
	}
}

// A benchmark that wanted the harness and got process timing says so
// under its row, with the reason; a harness one is marked ⏱.
func TestLocalTableMarksTimingFallback(t *testing.T) {
	at := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	solved := bench.Version{Solution: "main", Part: 1, Code: "abc", MedianNS: 23_000, LoNS: 20_000, HiNS: 30_000, Runs: 10, Verdict: "correct", Canonical: true, Personal: true, At: at, Timing: runs.TimingHarness}
	fell := solved
	fell.Part, fell.MedianNS, fell.Timing, fell.TimingNote = 2, 2e6, runs.TimingProcess, "timing harness: no func solve in d01; timed as a process"
	out := localTable([]bench.Version{solved, fell})
	lines := strings.Split(out, "\n")
	if !strings.Contains(lines[2], "23µs ⏱") || !strings.Contains(lines[3], "2ms ~") ||
		lines[4] != "  ~ timing harness: no func solve in d01; timed as a process" ||
		!strings.Contains(out, "~ the timing harness was asked for, but this is the process's time") {
		t.Fatalf("\n%s", out)
	}
	if out := localTable([]bench.Version{solved}); strings.Contains(out, "~") {
		t.Fatalf("no fallback:\n%s", out)
	}
}

// A benchmark of an older protocol keeps its numbers, marked ° and
// explained; a current one is not marked.
func TestLocalTableMarksOlderMethod(t *testing.T) {
	at := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	cur := bench.Version{Solution: "main", Part: 1, Code: "abc", MedianNS: 2e6, LoNS: 1e6, HiNS: 3e6, Runs: 10, Verdict: "correct", Canonical: true, Personal: true, At: at}
	if out := localTable([]bench.Version{cur}); strings.Contains(out, "°") {
		t.Fatalf("current:\n%s", out)
	}
	old := cur
	old.Code, old.OlderMethod = "def", true
	out := localTable([]bench.Version{cur, old})
	lines := strings.Split(out, "\n")
	if !strings.Contains(lines[3], "correct °") || strings.Contains(lines[2], "°") || !strings.Contains(out, "° older method") {
		t.Fatalf("older:\n%s", out)
	}
}

// A run's line: a speed run that fell back says why, plainly; a debug run
// in a harness repo only says it is process-timed.
func TestMetricsLineTimingFallback(t *testing.T) {
	r := runs.Record{Variant: "speed", Timing: runs.TimingProcess, TimingNote: "timing harness: the VM's guest agent (from an older aoc) does not report solve times; timed as a process",
		Metrics: runs.Metrics{WallNS: runs.I64(2e6)}}
	if s := metricsLine(r); !strings.Contains(s, "\n  ⚠ timing harness: the VM's guest agent") {
		t.Fatalf("speed: %q", s)
	}
	r.Variant, r.TimingNote = "debug", "debug"+runs.DebugTimingNote
	if s := metricsLine(r); !strings.Contains(s, "[debug, process-timed]") || strings.Contains(s, "⚠") || strings.Contains(s, "speed runs only") {
		t.Fatalf("debug: %q", s)
	}
	r.Variant, r.Timing, r.TimingNote = "speed", runs.TimingHarness, ""
	r.Metrics.SolveNS = runs.I64(1500)
	if s := metricsLine(r); strings.Contains(s, "⚠") || strings.Contains(s, "process-timed") {
		t.Fatalf("harness: %q", s)
	}
}

// aoc bench -stale lists each stale part with its reasons, then the parts
// not current but left out with why (+: -all benchmarks it anyway), then
// the parts not solved; -all (dry run) says what its job is.
func TestPrintStale(t *testing.T) {
	s := app.Stale{Year: 2026, Parts: 1, Summary: "1 part over 1 day, 2 measurements", Estimate: 30,
		AllParts: 2, AllSummary: "2 parts over 2 days (1 stale, 1 benched anyway), 4 measurements", AllEstimate: 60,
		Report: stale.Report{
			Units: []stale.Unit{{Day: 4, Part: 2, Reasons: []string{stale.Shared, stale.Input}, Why: "lib changed since its benchmark; 1 input without a benchmark of this code", Measurements: 2}},
			Excluded: []stale.Excluded{{Day: 5, Part: 1, Solution: "fast", Code: stale.OwnUnknown, Why: "cannot tell"},
				{Day: 8, Part: 1, Code: stale.NeverBenched, Why: "never benchmarked on your input", Anyway: true, Measurements: 2},
				{Day: 9, Part: 2, Code: stale.NotSolved, Why: "not solved: no accepted answer for your input"}},
			Unknown: 1, Anyway: 1, AnywayMeasurements: 2,
		}}
	show := func(s app.Stale) string {
		var out strings.Builder
		printStale(&Ctx{Env: Env{Stdout: &out}}, s)
		return out.String()
	}
	out := show(s)
	for _, want := range []string{"stale benchmarks, 2026: 1 part over 1 day, 2 measurements, ~30 s\n",
		"  d04 p2         lib changed since its benchmark; 1 input without a benchmark of this code (2 measurements)\n",
		"not current, left out: 2 parts; + -all benchmarks it anyway (1 part, 2 measurements)\n    d05 p1 (fast)  cannot tell\n  + d08 p1         never benchmarked on your input\n",
		"not solved, never benchmarked by -stale:\n    d09 p2         not solved", "1 part unknown",
		"aoc bench -stale -all: 2 parts over 2 days (1 stale, 1 benched anyway), 4 measurements, ~60 s\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	s.All = true
	if out := show(s); !strings.Contains(out, "\n-all: 2 parts over 2 days (1 stale, 1 benched anyway), 4 measurements, ~60 s\n") || strings.Contains(out, "aoc bench -stale -all") {
		t.Fatalf("-all:\n%s", out)
	}
	if s.Confirm() != "Benchmark 2 parts over 2 days (1 stale, 1 benched anyway), 4 measurements, ~60 s?" || s.Count() != 2 {
		t.Fatalf("confirm %q", s.Confirm())
	}
}
