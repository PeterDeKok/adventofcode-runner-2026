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
	if b := bestWall(recs, st, 2026, 2, 1); b == nil || *b != 300 {
		t.Fatalf("best %v, want 300 (the older run without a mode)", b)
	}
	if b := bestWall(recs[:2], st, 2026, 2, 0); b != nil {
		t.Fatalf("debug and draw runs only: %v, want none", *b)
	}
}
