package server

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submit"
)

// The day view marks runs whose code gave different answers on their
// input, from runs and benchmarks alike; the submit preview warns; a
// benchmark whose runs disagreed is marked, its time unreliable.
func TestDayViewMarksDisagreements(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 2).Add(time.Hour))
	for _, line := range []string{"fetch 2", "run 2 -p 1"} {
		var resp commandResponse
		r.api("POST", "/api/command", map[string]string{"line": line}, &resp)
		if resp.Code != 0 {
			t.Fatalf("%s: %+v", line, resp)
		}
	}
	a := r.s.App
	recs, _, _ := a.Runs.Read(2026, 2)
	var first runs.Record
	for _, x := range recs {
		if x.Personal {
			first = x
		}
	}
	if first.Code == "" || first.Answer == "" {
		t.Fatalf("no personal run with code: %+v", recs)
	}
	var dv dayView
	r.api("GET", "/api/day/2", nil, &dv)
	for _, x := range dv.Runs {
		if x.Differs != "" {
			t.Fatalf("one run differs from nothing: %+v", x)
		}
	}

	// The same code printed something else (a run, then a failed one).
	other := first
	other.ID, other.At, other.Answer = "again", first.At.Add(time.Minute), first.Answer+"1"
	a.Runs.Append(other)
	failed := first
	failed.ID, failed.At, failed.Answer, failed.Verdict = "broke", first.At.Add(2*time.Minute), "", runs.Failed
	a.Runs.Append(failed)
	r.api("GET", "/api/day/2", nil, &dv)
	n := len(recs)
	want := fmt.Sprintf("#%d %s · #%d %s", n, first.Answer, n+1, other.Answer)
	marked := 0
	for _, x := range dv.Runs {
		switch {
		case x.ID == first.ID || x.ID == "again":
			if x.Differs != want {
				t.Fatalf("%s: %q, want %q", x.ID, x.Differs, want)
			}
			marked++
		case x.Differs != "":
			t.Fatalf("marked: %+v", x)
		}
	}
	if marked != 2 {
		t.Fatalf("%d marked", marked)
	}
	pv := dv.Parts[0]
	if pv.Preview == nil || !hasWarning(pv.Preview.Warnings, submit.WarnNondeterministic) {
		t.Fatalf("preview: %+v", pv.Preview)
	}

	// A benchmark of that code whose runs disagreed too.
	res := bench.LocalResult{Schema: bench.LocalSchema, At: first.At.Add(time.Hour), Year: 2026, Day: 2, Part: 1, Input: first.Input, Personal: true,
		Tree: "t", Verdict: runs.Unverified, WallNS: []int64{1e6, 2e6, 3e6}, Code: first.Code, Answers: []string{"5", "5", "6"}}
	if err := store.AppendJSON(filepath.Join(a.DataDir(), "bench", "mine", "2026", "d02.jsonl"), res); err != nil {
		t.Fatal(err)
	}
	r.api("GET", "/api/day/2", nil, &dv)
	if len(dv.Benchmarks) != 1 || !dv.Benchmarks[0].Nondeterministic || dv.Benchmarks[0].Differs != "5 ×2 · 6 ×1" {
		t.Fatalf("benchmarks: %+v", dv.Benchmarks)
	}
	var p submit.Preview
	r.api("GET", "/api/day/2/preview?part=1&answer="+first.Answer+"&run="+first.ID, nil, &p)
	if !hasWarning(p.Warnings, submit.WarnNondeterministic) {
		t.Fatalf("bench warning: %+v", p.Warnings)
	}
	for _, w := range p.Warnings {
		if w.Code == submit.WarnNondeterministic && !strings.HasSuffix(w.Text, ", bench×2 5, bench×1 6)") {
			t.Fatalf("%q", w.Text)
		}
	}
}

func hasWarning(ws []submit.Warning, code string) bool {
	for _, w := range ws {
		if w.Code == code {
			return true
		}
	}
	return false
}
