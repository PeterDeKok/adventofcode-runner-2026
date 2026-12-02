package server

import (
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// "Best" is the fastest correct personal run in speed: debug and draw runs
// time their logging and drawing too. Runs without a mode count as speed.
func TestBestWallCountsSpeedRunsOnly(t *testing.T) {
	st := inputs.Store{Root: t.TempDir()}
	e, err := st.Add(2026, 2, []byte("invented input\n"), inputs.Answers{Kind: inputs.KindInput, Personal: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Accept(e, 1, "7", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	rec := func(variant string, ns int64) runs.Record {
		return runs.Record{Day: 2, Part: 1, Input: e.ID, Personal: true, Answer: "7", Verdict: runs.Unverified, Variant: variant,
			Metrics: runs.Metrics{WallNS: runs.I64(ns)}}
	}
	recs := []runs.Record{rec("debug", 10), rec("draw", 20), rec("", 300), rec("speed", 400)}
	if b, how := bestTime(recs, st, 2026, 2, 1); b == nil || *b != 300 || how != runs.TimingProcess {
		t.Fatalf("best %v %s, want 300 (the older run without a mode)", b, how)
	}
	if b, _ := bestTime(recs[:2], st, 2026, 2, 0); b != nil {
		t.Fatalf("debug and draw runs only: %v, want none", *b)
	}
	// A harness-timed run's solve time beats any process time, and is
	// compared with other solve times.
	solved := func(wall, solve int64) runs.Record {
		r := rec("speed", wall)
		r.Metrics.SolveNS, r.Timing = runs.I64(solve), runs.TimingHarness
		return r
	}
	recs = append(recs, solved(900, 40), solved(800, 25), solved(700, 60))
	if b, how := bestTime(recs, st, 2026, 2, 1); b == nil || *b != 25 || how != runs.TimingHarness {
		t.Fatalf("best %v %s, want the solve time 25", b, how)
	}
}

// A part's best follows one rule everywhere (timedTier): solve times
// first, from runs or benchmarks; process times only without any.
func TestPartBestPrefersHarness(t *testing.T) {
	st := inputs.Store{Root: t.TempDir()}
	e, err := st.Add(2026, 2, []byte("invented input\n"), inputs.Answers{Kind: inputs.KindInput, Personal: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Accept(e, 1, "7", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	proc := func(ns int64) runs.Record {
		return runs.Record{Day: 2, Part: 1, Input: e.ID, Personal: true, Answer: "7", Verdict: runs.Correct, Variant: "speed",
			Metrics: runs.Metrics{WallNS: runs.I64(ns)}}
	}
	solved := func(wall, solve int64) runs.Record {
		r := proc(wall)
		r.Metrics.SolveNS, r.Timing = runs.I64(solve), runs.TimingHarness
		return r
	}
	bv := func(ns int64, timing string) bench.Version {
		return bench.Version{Solution: "main", Part: 1, MedianNS: ns, Runs: 10, Verdict: runs.Correct, Personal: true, Canonical: true, Timing: timing}
	}
	check := func(name string, recs []runs.Record, bs []bench.Version, want *bestView) {
		t.Helper()
		got := partBest(recs, bs, st, 2026, 2, 1, "main")
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Fatalf("%s: %+v, want %+v", name, got, want)
		}
	}
	// An old process run and fresh harness benchmarks: the harness median.
	check("process run + harness bench", []runs.Record{proc(2_200_000)}, []bench.Version{bv(23_000, runs.TimingHarness), bv(30_000, runs.TimingHarness)},
		&bestView{NS: 23_000, Timing: runs.TimingHarness, Source: "bench"})
	// A harness run beats a faster process run (and any benchmark).
	check("harness run vs faster process run", []runs.Record{proc(900), solved(2_000_000, 5_500)}, []bench.Version{bv(1_000, runs.TimingHarness)},
		&bestView{NS: 5_500, Timing: runs.TimingHarness, Source: "run"})
	// Only process times: the fastest process run, labelled process.
	check("only process", []runs.Record{proc(3_000_000), proc(2_200_000)}, []bench.Version{bv(1_900_000, "")},
		&bestView{NS: 2_200_000, Timing: runs.TimingProcess, Source: "run"})
	// No runs: a process benchmark median, labelled; a fallback benchmark
	// (process, with a note) counts as process.
	fell := bv(1_800_000, runs.TimingProcess)
	check("process bench", nil, []bench.Version{bv(1_900_000, ""), fell},
		&bestView{NS: 1_800_000, Timing: runs.TimingProcess, Source: "bench"})
	// Another solution's benchmarks and unreliable ones do not count.
	other, odd := bv(10, runs.TimingHarness), bv(20, runs.TimingHarness)
	other.Solution, odd.Nondeterministic = "fast", true
	check("other solution", nil, []bench.Version{other, odd}, nil)

	// The year overview's time follows the same tiers (benchmark first
	// within one), and its totals say when they mix.
	tm := solvedTime([]bench.Version{bv(1_900_000, "")}, []runs.Record{proc(2_200_000), solved(2_000_000, 5_500)}, st, 2026, 2, 1)
	if tm.NS != 5_500 || tm.Source != "run" || tm.Timing != runs.TimingHarness {
		t.Fatalf("year time: %+v", tm)
	}
	tm = solvedTime([]bench.Version{bv(23_000, runs.TimingHarness), bv(1_900_000, "")}, []runs.Record{proc(2_200_000)}, st, 2026, 2, 1)
	if tm.NS != 23_000 || tm.Source != "bench" || tm.Timing != runs.TimingHarness {
		t.Fatalf("year time: %+v", tm)
	}
	tm = solvedTime(nil, []runs.Record{proc(2_200_000)}, st, 2026, 2, 1)
	if tm.NS != 2_200_000 || tm.Source != "run" || tm.Timing != "" {
		t.Fatalf("year time: %+v", tm)
	}
	h, p := partTime{Timing: runs.TimingHarness}, partTime{}
	if timingOf([]partTime{h, h}) != runs.TimingHarness || timingOf([]partTime{h, p}) != "mixed" || timingOf([]partTime{p}) != "" {
		t.Fatal("timingOf")
	}
}
