package profile

import (
	"fmt"
	"math"
	"sort"
)

// Baseline is what a profile run is compared with.
type Baseline struct {
	// Kind: BaselineCommitted, BaselinePrevious, or "" for none.
	Kind string `json:"kind,omitempty"`
	// Run is the baseline profile run's id; Label says what it is
	// ("HEAD 1a2b3c4, profiled now", "previous profile run of 9 Dec 14:02").
	Run   string `json:"run,omitempty"`
	Label string `json:"label,omitempty"`
	// Note says why there is no diff ("the working tree equals HEAD").
	Note string `json:"note,omitempty"`
}

// Baseline kinds.
const (
	BaselineCommitted = "committed" // the last committed code of the part
	BaselinePrevious  = "previous"  // the previous profile run of the part
)

// Diff is the change from the baseline, per solve call (the two loops
// made different numbers of calls, so totals are not compared).
type Diff struct {
	MedianBefore int64   `json:"median_before_ns"`
	MedianAfter  int64   `json:"median_after_ns"`
	AllocsBefore float64 `json:"allocs_before,omitempty"`
	AllocsAfter  float64 `json:"allocs_after,omitempty"`
	BytesBefore  float64 `json:"bytes_before,omitempty"`
	BytesAfter   float64 `json:"bytes_after,omitempty"`
	HasAllocs    bool    `json:"has_allocs"`
	// Funcs and Paths are the largest changes of CPU per call, largest
	// first.
	Funcs []Delta `json:"funcs"`
	Paths []Delta `json:"paths"`
}

// Delta is one function's or path's CPU per solve call before and after.
type Delta struct {
	Name     string `json:"name"`
	BeforeNS int64  `json:"before_ns"`
	AfterNS  int64  `json:"after_ns"`
}

// Change is the relative change, -1 (gone) .. +Inf (new).
func (d Delta) Change() float64 {
	if d.BeforeNS == 0 {
		return math.Inf(1)
	}
	return float64(d.AfterNS-d.BeforeNS) / float64(d.BeforeNS)
}

// Text is the delta as a fact: "neighbors −62% (12.1 ms → 4.6 ms per call)".
func (d Delta) Text() string {
	switch {
	case d.BeforeNS == 0:
		return fmt.Sprintf("%s new (%s per call)", d.Name, Dur(d.AfterNS))
	case d.AfterNS == 0:
		return fmt.Sprintf("%s gone (was %s per call)", d.Name, Dur(d.BeforeNS))
	}
	return fmt.Sprintf("%s %s (%s → %s per call)", d.Name, signedPct(d.Change()), Dur(d.BeforeNS), Dur(d.AfterNS))
}

// MaxDeltas is how many function and path changes a diff keeps.
const MaxDeltas = 8

// Compare is the change from base to cur. Changes below 1% of either
// solve call are left out.
func Compare(base, cur *Report) *Diff {
	d := &Diff{MedianBefore: base.Meta.MedianNS, MedianAfter: cur.Meta.MedianNS}
	if base.HasAllocs && cur.HasAllocs {
		d.HasAllocs = true
		d.AllocsBefore, d.AllocsAfter, d.BytesBefore, d.BytesAfter = base.AllocsPerCall, cur.AllocsPerCall, base.BytesPerCall, cur.BytesPerCall
	}
	perCall := func(r *Report, ns int64) int64 {
		if r.Meta.CPUCalls == 0 {
			return 0
		}
		return ns / int64(r.Meta.CPUCalls)
	}
	floor := func(ns int64) bool {
		return ns*100 >= max(perCall(base, base.TotalNS), perCall(cur, cur.TotalNS))
	}
	collect := func(before, after map[string]int64) []Delta {
		var out []Delta
		for n := range union(before, after) {
			b, a := perCall(base, before[n]), perCall(cur, after[n])
			if b == a || !(floor(b) || floor(a)) || !floor(abs(a-b)) {
				continue
			}
			out = append(out, Delta{Name: n, BeforeNS: b, AfterNS: a})
		}
		sort.Slice(out, func(i, j int) bool {
			x, y := abs(out[i].AfterNS-out[i].BeforeNS), abs(out[j].AfterNS-out[j].BeforeNS)
			if x != y {
				return x > y
			}
			return out[i].Name < out[j].Name
		})
		if len(out) > MaxDeltas {
			out = out[:MaxDeltas]
		}
		return out
	}
	fb, fa := map[string]int64{}, map[string]int64{}
	for _, f := range base.Funcs {
		fb[f.Display] = f.CumNS
	}
	for _, f := range cur.Funcs {
		fa[f.Display] = f.CumNS
	}
	d.Funcs = collect(fb, fa)
	pb, pa := map[string]int64{}, map[string]int64{}
	for _, p := range base.Paths {
		pb[p.Text()] = p.NS
	}
	for _, p := range cur.Paths {
		pa[p.Text()] = p.NS
	}
	d.Paths = collect(pb, pa)
	return d
}

func union(a, b map[string]int64) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// Headline is the diff in one line: "solve per call 12.1 ms → 4.6 ms
// (−62%) · allocations 1204 → 3 per call".
func (d *Diff) Headline() string {
	s := "solve per call " + Dur(d.MedianBefore) + " → " + Dur(d.MedianAfter)
	if d.MedianBefore > 0 {
		s += " (" + signedPct(float64(d.MedianAfter-d.MedianBefore)/float64(d.MedianBefore)) + ")"
	}
	if d.HasAllocs {
		s += fmt.Sprintf(" · allocations %s → %s per call", count(d.AllocsBefore), count(d.AllocsAfter))
	}
	return s
}
