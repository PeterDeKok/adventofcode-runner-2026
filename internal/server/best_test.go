package server

import (
	"testing"
	"time"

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
