package server

import (
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// The day view's best and the year overview's time (and with it the
// header's total and the calendar block) come from one rule
// (besttime.Part), so they never disagree: the benchmark of the code now,
// else its fastest correct dev run; other code never counts.
func TestDayAndYearTakeTheSameTime(t *testing.T) {
	st := inputs.Store{Root: t.TempDir()}
	e, err := st.Add(2026, 2, []byte("invented input\n"), inputs.Answers{Kind: inputs.KindInput, Personal: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Accept(e, 1, "7", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	const now = "hash-now"
	run := func(code string, wall int64) runs.Record {
		return runs.Record{Day: 2, Part: 1, Input: e.ID, Personal: true, Answer: "7", Verdict: runs.Correct, Variant: "speed", Code: code,
			Metrics: runs.Metrics{WallNS: runs.I64(wall)}}
	}
	bn := func(code string, solve int64, gate string, answers ...string) bench.LocalResult {
		return bench.LocalResult{Day: 2, Part: 1, Input: e.ID, Personal: true, Verdict: runs.Correct, Bench: gate, Code: code,
			WallNS: []int64{9 * solve, 9 * solve, 9 * solve}, SolveNS: []int64{solve, solve, solve}, Timing: runs.TimingHarness, Answers: answers,
			Protocol: bench.Protocol}
	}
	older := bn(now, 6_300_000, "canonical")
	older.Protocol = 1
	for _, tc := range []struct {
		name    string
		recs    []runs.Record
		benches []bench.LocalResult
		want    *bestView
	}{
		{"a faster dev run does not beat the benchmark of the same code",
			[]runs.Record{run(now, 4_760_000)}, []bench.LocalResult{bn(now, 6_300_000, "canonical")},
			&bestView{NS: 6_300_000, Timing: runs.TimingHarness, Source: "bench", Canonical: true}},
		{"a benchmark of old code does not count: the dev run of the code now",
			[]runs.Record{run(now, 4_760_000), run("hash-old", 1_000)}, []bench.LocalResult{bn("hash-old", 1_000, "canonical")},
			&bestView{NS: 4_760_000, Timing: runs.TimingProcess, Source: "run"}},
		{"non-canonical counts, marked",
			nil, []bench.LocalResult{bn(now, 6_300_000, "non-canonical: turbo on")},
			&bestView{NS: 6_300_000, Timing: runs.TimingHarness, Source: "bench"}},
		{"nondeterministic does not: an older benchmark of the same code",
			nil, []bench.LocalResult{bn(now, 6_300_000, "canonical", "7", "7"), bn(now, 10, "canonical", "7", "8")},
			&bestView{NS: 6_300_000, Timing: runs.TimingHarness, Source: "bench", Canonical: true}},
		{"an older method's benchmark counts, marked °",
			nil, []bench.LocalResult{older},
			&bestView{NS: 6_300_000, Timing: runs.TimingHarness, Source: "bench", Canonical: true, OlderMethod: true}},
		{"nothing of the code now", []runs.Record{run("hash-old", 10)}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := partBest(tc.recs, tc.benches, st, 2026, 2, 1, "main", now)
			if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Fatalf("day view: %+v, want %+v", got, tc.want)
			}
			yt := solvedTime(tc.benches, tc.recs, st, 2026, 2, 1, now)
			want := partTime{Day: 2, Part: 1}
			if tc.want != nil {
				want.NS, want.Source, want.Canonical, want.OlderMethod = tc.want.NS, tc.want.Source, tc.want.Canonical, tc.want.OlderMethod
				if tc.want.Timing == runs.TimingHarness {
					want.Timing = runs.TimingHarness
				}
			}
			if yt != want {
				t.Fatalf("year: %+v, want %+v", yt, want)
			}
		})
	}
	h, p := partTime{Timing: runs.TimingHarness}, partTime{}
	if timingOf([]partTime{h, h}) != runs.TimingHarness || timingOf([]partTime{h, p}) != "mixed" || timingOf([]partTime{p}) != "" {
		t.Fatal("timingOf")
	}
}
