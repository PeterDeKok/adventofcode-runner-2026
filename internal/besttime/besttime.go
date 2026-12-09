// Package besttime decides a part's runtime, the one time every view shows
// for it: the day view's best, the year overview, the header's total, the
// calendar blocks, the README's stats table and a commit's Runtime. One
// rule in one place, so they cannot disagree.
//
// The rule: only the day's code as it is now counts (its code hash). The
// newest benchmark median of that code on your input, a solve time (the
// timing harness) before a process time; a benchmark that failed the gate
// counts and says so (Canonical false), and so does one measured by an
// older benchmark protocol (OlderMethod); a nondeterministic one never
// counts (its runs did different work, so its times are unreliable), and
// an older benchmark of the same code takes its place. Without any, the
// fastest correct speed run of that code on your input, a dev run and not
// a benchmark (Source Run): a solve time beats any process time. A profile
// run (aoc profile, runs.VariantProfile) never counts.
package besttime

import (
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
)

// Where a part's time comes from.
const (
	Bench = "bench" // a benchmark median
	Run   = "run"   // the fastest correct speed run: a dev run, not a benchmark
)

// Best is a part's runtime and where it comes from.
type Best struct {
	NS     int64
	Timing string // runs.TimingHarness: the solve call alone; runs.TimingProcess: the process, start to exit
	Source string // Bench or Run
	// Canonical: a benchmark measured with the benchmark gate passed
	// (false: non-canonical, shown with ≈; always false for a run).
	Canonical bool
	// OlderMethod: a benchmark measured by an older benchmark protocol
	// (bench.Protocol; each warmup in its own VM): not comparable with
	// current ones until the code is benchmarked again.
	OlderMethod bool
	Samples     int   // a benchmark's measured runs
	PeakRSS     int64 // bytes; 0 unknown
	// Run is the run's #N in the day's log (recs as given, from 1), and
	// Executor where it ran (runs.Record.Mode); Source Run only.
	Run      int
	Executor string
}

// Part is the runtime of a part of a solution ("" is main) for the day's
// code hash; recs are the day's runs and benches its local benchmarks, as
// read (oldest first). Nil: the code hash is unknown, or nothing of this
// code is timed.
func Part(recs []runs.Record, benches []bench.LocalResult, st inputs.Store, year, day, part int, solution, hash string) *Best {
	if hash == "" {
		return nil
	}
	solution = norm(solution)
	answers := map[string]inputs.Answers{}
	answersOf := func(id string) inputs.Answers {
		a, ok := answers[id]
		if !ok {
			if e, err := st.Find(year, day, id); err == nil {
				a = e.Answers
			}
			answers[id] = a
		}
		return a
	}
	for _, timing := range []string{runs.TimingHarness, runs.TimingProcess} {
		for i := len(benches) - 1; i >= 0; i-- { // newest first
			b := benches[i]
			ns, how := b.Headline()
			if how != timing || !usableBench(b, part, solution, hash) || len(ns) == 0 || !benchCorrect(b, answersOf(b.Input)) {
				continue
			}
			return &Best{NS: team.Median(ns), Timing: timing, Source: Bench, Canonical: b.Bench == "canonical", OlderMethod: b.OlderMethod(),
				Samples: len(ns), PeakRSS: b.PeakRSS}
		}
	}
	var best *Best
	for i, r := range recs {
		ns, timing, ok := r.Metrics.Headline()
		if !ok || !r.Personal || r.Part != part || norm(r.Solution) != solution || r.Code != hash ||
			contract.RunMode(r.Variant) != contract.ModeSpeed || r.Profiled() {
			continue
		}
		if runs.Rejudge(r, answersOf(r.Input)).Verdict != runs.Correct {
			continue
		}
		var bestNS int64
		bestTiming := ""
		if best != nil {
			bestNS, bestTiming = best.NS, best.Timing
		}
		if runs.Faster(ns, timing, bestNS, bestTiming) {
			best = &Best{NS: ns, Timing: timing, Source: Run, Run: i + 1, Executor: r.Mode}
			if r.Metrics.PeakRSS != nil {
				best.PeakRSS = *r.Metrics.PeakRSS
			}
		}
	}
	return best
}

func norm(solution string) string {
	if solution == "" {
		return contract.Main
	}
	return solution
}

// usableBench: a benchmark of exactly this code, part and solution on your
// input, whose runs agreed.
func usableBench(b bench.LocalResult, part int, solution, hash string) bool {
	return b.Personal && b.Part == part && norm(b.Solution) == solution && b.Code == hash && !b.Nondeterministic()
}

// benchCorrect: the benchmark printed your input's proven answer: judged
// correct when measured, or unverified then (no proven answer yet) and
// matching the one proven since.
func benchCorrect(b bench.LocalResult, a inputs.Answers) bool {
	switch b.Verdict {
	case runs.Correct:
		return true
	case runs.Unverified:
		if len(b.Answers) == 0 {
			return false
		}
		v, _, _ := runs.Judge(b.Answers[0], a, b.Part)
		return v == runs.Correct
	}
	return false
}
