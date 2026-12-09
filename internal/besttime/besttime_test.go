package besttime

import (
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

const year, day = 2026, 2

// store holds an invented personal input whose part 1 answer is "7" and
// whose part 2 has no proven answer yet.
func store(t *testing.T) (inputs.Store, string) {
	t.Helper()
	st := inputs.Store{Root: t.TempDir()}
	e, err := st.Add(year, day, []byte("invented input\n"), inputs.Answers{Kind: inputs.KindInput, Personal: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Accept(e, 1, "7", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	return st, e.ID
}

func TestPart(t *testing.T) {
	st, in := store(t)
	const now, old = "hash-now", "hash-old"
	// run is a correct personal speed run of part 1, main, of the code now.
	run := func(wall int64, mod ...func(*runs.Record)) runs.Record {
		r := runs.Record{Day: day, Part: 1, Input: in, Personal: true, Answer: "7", Verdict: runs.Correct, Variant: "speed", Code: now, Mode: "vm-dev",
			Metrics: runs.Metrics{WallNS: runs.I64(wall)}}
		for _, m := range mod {
			m(&r)
		}
		return r
	}
	solve := func(ns int64) func(*runs.Record) {
		return func(r *runs.Record) { r.Metrics.SolveNS, r.Timing = runs.I64(ns), runs.TimingHarness }
	}
	// bn is a canonical, correct, deterministic personal benchmark of part
	// 1, main, of the code now, measured as process times.
	bn := func(ns int64, mod ...func(*bench.LocalResult)) bench.LocalResult {
		b := bench.LocalResult{Day: day, Part: 1, Input: in, Personal: true, Verdict: runs.Correct, Bench: "canonical", Code: now,
			WallNS: []int64{ns, ns, ns}, Answers: []string{"7", "7", "7"}, PeakRSS: 4096, Protocol: bench.Protocol}
		for _, m := range mod {
			m(&b)
		}
		return b
	}
	harness := func(ns int64) func(*bench.LocalResult) {
		return func(b *bench.LocalResult) { b.Timing, b.SolveNS = runs.TimingHarness, []int64{ns, ns, ns} }
	}
	code := func(h string) func(*bench.LocalResult) { return func(b *bench.LocalResult) { b.Code = h } }
	odd := func(b *bench.LocalResult) { b.Answers = []string{"7", "8", "7"} }
	gate := func(b *bench.LocalResult) { b.Bench = "non-canonical: turbo on" }

	for _, tc := range []struct {
		name    string
		recs    []runs.Record
		benches []bench.LocalResult
		noHash  bool
		sol     string
		part    int
		want    *Best
	}{
		{name: "no code hash: nothing", recs: []runs.Record{run(500)}, benches: []bench.LocalResult{bn(900)}, noHash: true},
		{name: "a benchmark of the code now beats a faster run of it",
			recs: []runs.Record{run(500)}, benches: []bench.LocalResult{bn(900)},
			want: &Best{NS: 900, Timing: runs.TimingProcess, Source: Bench, Canonical: true, Samples: 3, PeakRSS: 4096}},
		{name: "a benchmark of other code never counts: the run of the code now",
			recs: []runs.Record{run(500)}, benches: []bench.LocalResult{bn(100, code(old)), bn(200, code(""))},
			want: &Best{NS: 500, Timing: runs.TimingProcess, Source: Run, Run: 1, Executor: "vm-dev"}},
		{name: "runs of other code never count",
			recs: []runs.Record{run(100, func(r *runs.Record) { r.Code = old }), run(100, func(r *runs.Record) { r.Code = "" })}},
		{name: "the newest benchmark of the code, not the fastest",
			benches: []bench.LocalResult{bn(100), bn(300)},
			want:    &Best{NS: 300, Timing: runs.TimingProcess, Source: Bench, Canonical: true, Samples: 3, PeakRSS: 4096}},
		{name: "a nondeterministic benchmark is skipped for an older one of the same code",
			benches: []bench.LocalResult{bn(300), bn(100, odd)},
			want:    &Best{NS: 300, Timing: runs.TimingProcess, Source: Bench, Canonical: true, Samples: 3, PeakRSS: 4096}},
		{name: "only nondeterministic benchmarks: the run",
			recs: []runs.Record{run(500)}, benches: []bench.LocalResult{bn(100, odd)},
			want: &Best{NS: 500, Timing: runs.TimingProcess, Source: Run, Run: 1, Executor: "vm-dev"}},
		{name: "a non-canonical benchmark counts and says so",
			recs: []runs.Record{run(500)}, benches: []bench.LocalResult{bn(900, gate)},
			want: &Best{NS: 900, Timing: runs.TimingProcess, Source: Bench, Samples: 3, PeakRSS: 4096}},
		{name: "a benchmark of an older protocol counts and says so",
			recs: []runs.Record{run(500)}, benches: []bench.LocalResult{bn(900, func(b *bench.LocalResult) { b.Protocol = 0 })},
			want: &Best{NS: 900, Timing: runs.TimingProcess, Source: Bench, Canonical: true, OlderMethod: true, Samples: 3, PeakRSS: 4096}},
		{name: "a solve-time benchmark before a newer process one",
			benches: []bench.LocalResult{bn(900, harness(40)), bn(800)},
			want:    &Best{NS: 40, Timing: runs.TimingHarness, Source: Bench, Canonical: true, Samples: 3, PeakRSS: 4096}},
		{name: "any benchmark before a run, even a solve-time run",
			recs: []runs.Record{run(500, solve(20))}, benches: []bench.LocalResult{bn(900)},
			want: &Best{NS: 900, Timing: runs.TimingProcess, Source: Bench, Canonical: true, Samples: 3, PeakRSS: 4096}},
		{name: "runs: a solve time beats any process time; debug, draw, wrong and others' runs do not count",
			recs: []runs.Record{
				run(10, func(r *runs.Record) { r.Variant = "debug" }),
				run(10, func(r *runs.Record) { r.Variant = "draw" }),
				run(10, func(r *runs.Record) { r.Answer, r.Verdict = "6", runs.Wrong }),
				run(10, func(r *runs.Record) { r.Personal = false }),
				run(10, func(r *runs.Record) { r.Solution = "fast" }),
				run(10, func(r *runs.Record) { r.Part = 2 }),
				run(300),
				run(900, solve(60), func(r *runs.Record) { r.Mode = "native"; r.Metrics.PeakRSS = runs.I64(2048) }),
				run(800, solve(70)),
			},
			want: &Best{NS: 60, Timing: runs.TimingHarness, Source: Run, Run: 8, Executor: "native", PeakRSS: 2048}},
		{name: "a run from before modes counts as speed; unverified then, correct now",
			recs: []runs.Record{run(400, func(r *runs.Record) { r.Variant, r.Verdict = "", runs.Unverified })},
			want: &Best{NS: 400, Timing: runs.TimingProcess, Source: Run, Run: 1, Executor: "vm-dev"}},
		{name: "benchmarks: wrong, failed, empty, others' input and another solution do not count",
			benches: []bench.LocalResult{
				bn(10, func(b *bench.LocalResult) { b.Verdict = runs.Wrong }),
				bn(10, func(b *bench.LocalResult) { b.Verdict = runs.Failed }),
				bn(10, func(b *bench.LocalResult) { b.WallNS = nil }),
				bn(10, func(b *bench.LocalResult) { b.Personal = false }),
				bn(10, func(b *bench.LocalResult) { b.Solution = "fast" }),
			}},
		{name: "an unverified benchmark counts once its answer is proven",
			benches: []bench.LocalResult{bn(700, func(b *bench.LocalResult) { b.Verdict = runs.Unverified })},
			want:    &Best{NS: 700, Timing: runs.TimingProcess, Source: Bench, Canonical: true, Samples: 3, PeakRSS: 4096}},
		{name: "an unverified benchmark without a proven answer does not",
			part: 2, benches: []bench.LocalResult{bn(700, func(b *bench.LocalResult) { b.Part, b.Verdict = 2, runs.Unverified })}},
		{name: "main is main, named or not",
			sol: "main", benches: []bench.LocalResult{bn(700, func(b *bench.LocalResult) { b.Solution = "main" })},
			want: &Best{NS: 700, Timing: runs.TimingProcess, Source: Bench, Canonical: true, Samples: 3, PeakRSS: 4096}},
		{name: "another solution's own times",
			sol: "fast", recs: []runs.Record{run(500), run(450, func(r *runs.Record) { r.Solution = "fast" })}, benches: []bench.LocalResult{bn(100)},
			want: &Best{NS: 450, Timing: runs.TimingProcess, Source: Run, Run: 2, Executor: "vm-dev"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hash := now
			if tc.noHash {
				hash = ""
			}
			part := tc.part
			if part == 0 {
				part = 1
			}
			got := Part(tc.recs, tc.benches, st, year, day, part, tc.sol, hash)
			if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A profile run (aoc profile) never counts: not as the part's runtime, not
// even when it is the only, fastest, correct run of the code now, and not
// as a solve time either. Its loop is profiled, not a benchmark.
func TestProfileRunsNeverCount(t *testing.T) {
	st, in := store(t)
	prof := runs.Record{Day: day, Part: 1, Input: in, Personal: true, Answer: "7", Verdict: runs.Correct, Variant: runs.VariantProfile,
		Code: "now", Mode: "vm-dev", Metrics: runs.Metrics{WallNS: runs.I64(1), SolveNS: runs.I64(1)}, Timing: runs.TimingHarness}
	if b := Part([]runs.Record{prof}, nil, st, year, day, 1, "", "now"); b != nil {
		t.Fatalf("a profile run counted: %+v", b)
	}
	speed := prof
	speed.Variant, speed.Metrics = "speed", runs.Metrics{WallNS: runs.I64(5000)}
	speed.Timing = ""
	b := Part([]runs.Record{speed, prof}, nil, st, year, day, 1, "", "now")
	if b == nil || b.NS != 5000 || b.Run != 1 {
		t.Fatalf("best %+v, want the speed run", b)
	}
}
