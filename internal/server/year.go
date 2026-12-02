package server

import (
	"context"
	"net/http"
	"sort"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/commit"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// The year overview: stars and how fast the year's solutions are. A part's
// time is your benchmark median (main solution, your input, correct) where
// there is one, else the fastest correct run; each says which it is.

type partTime struct {
	Day       int    `json:"day"`
	Part      int    `json:"part"`
	NS        int64  `json:"ns"`
	Source    string `json:"source"`              // bench | run
	Timing    string `json:"timing,omitempty"`    // harness: NS is the solve call alone (aoc's timing harness); absent: the process
	Canonical bool   `json:"canonical,omitempty"` // a benchmark that passed the gate
	// Nondeterministic: the benchmark's runs gave different answers, so
	// its time is unreliable (the code did different work between runs).
	Nondeterministic bool `json:"nondeterministic,omitempty"`
}

// boxStats summarise a set of times (nanoseconds); quartiles interpolate.
type boxStats struct {
	N      int   `json:"n"`
	Min    int64 `json:"min"`
	Q1     int64 `json:"q1"`
	Median int64 `json:"median"`
	Q3     int64 `json:"q3"`
	Max    int64 `json:"max"`
	Total  int64 `json:"total"`
	// Timing: harness when every time is a solve time; mixed when solve
	// and process times are summed together (not one measure); absent:
	// all process times (timingOf).
	Timing string `json:"timing,omitempty"`
}

type yearOverview struct {
	Year        int        `json:"year"`
	Days        int        `json:"days"`
	Stars       int        `json:"stars"`
	StarsMax    int        `json:"stars_max"`
	Times       []partTime `json:"times"`   // every solved part with a time, by day and part
	Untimed     []partTime `json:"untimed"` // solved parts without a correct run or benchmark (ns 0)
	Benchmarked int        `json:"benchmarked"`
	Part1       *boxStats  `json:"part1"`
	Part2       *boxStats  `json:"part2"`
	All         *boxStats  `json:"all"`
	Slowest     *partTime  `json:"slowest"`
	// Solves are the stars' solve times (accepted submissions only), with
	// your private-leaderboard rank when the team data has it; RankWhy
	// says why it does not.
	Solves  []solveView `json:"solves"`
	RankWhy string      `json:"rank_why,omitempty"`
	// Commits are each day's commits in the repo, from git (nil: no repo,
	// or not a git one); Uncommitted counts the solved parts without a
	// solution commit, and Unborn says the repo has no commits at all:
	// what the catch-up (aoc commit -all) would commit.
	Commits     []commit.DayStatus `json:"commits"`
	Uncommitted int                `json:"uncommitted"`
	Unborn      bool               `json:"unborn,omitempty"`
	// Per day (index day-1): the executor of the day's main solution, part
	// 1 ("" when the day has no code or declares none), and how many runs
	// the day has recorded, any solution.
	Langs []string `json:"langs"`
	Runs  []int    `json:"runs"`
}

func box(ns []int64) *boxStats {
	if len(ns) == 0 {
		return nil
	}
	s := append([]int64(nil), ns...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	q := func(p float64) int64 {
		x := p * float64(len(s)-1)
		i := int(x)
		if i+1 >= len(s) {
			return s[len(s)-1]
		}
		return s[i] + int64((x-float64(i))*float64(s[i+1]-s[i]))
	}
	b := &boxStats{N: len(s), Min: s[0], Q1: q(0.25), Median: q(0.5), Q3: q(0.75), Max: s[len(s)-1]}
	for _, v := range s {
		b.Total += v
	}
	return b
}

func (s *Server) handleYear(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.yearOverview(r.Context(), s.year(r)))
}

func (s *Server) yearOverview(ctx context.Context, year int) yearOverview {
	a := s.App
	v := yearOverview{Year: year, Days: a.Calendar.DaysIn(year), Times: []partTime{}, Untimed: []partTime{}}
	v.StarsMax = 2 * v.Days
	v.Langs, v.Runs = make([]string, v.Days), make([]int, v.Days)
	subs, _, _ := a.Submissions.Read(year)
	var p1, p2, all []int64
	var t1, t2 []partTime
	if days, unborn, err := a.CommitStatus(ctx, year); err == nil {
		v.Commits, v.Unborn = days, unborn
	}
	for d := 1; d <= v.Days; d++ {
		local := localBench(a.DataDir(), year, d)
		recs, _, _ := a.Runs.Read(year, d)
		v.Runs[d-1] = len(recs)
		if c, code := s.dayCode(year, d); c != nil && code {
			if set, err := c.Settings(d, 1, contract.Main); err == nil {
				v.Langs[d-1] = set.Executor
			}
		}
		for p := 1; p <= 2; p++ {
			_, solved := a.Inputs.Solved(year, d, p)
			if _, ok := submissions.AcceptedAt(subs, d, p); !ok && !solved {
				continue
			}
			v.Stars++
			if v.Commits != nil && v.Commits[d-1].Committed(p) == "" {
				v.Uncommitted++
			}
			t := solvedTime(local, recs, a.Inputs, year, d, p)
			if t.NS == 0 {
				v.Untimed = append(v.Untimed, t)
				continue
			}
			if t.Source == "bench" {
				v.Benchmarked++
			}
			v.Times = append(v.Times, t)
			all = append(all, t.NS)
			if p == 1 {
				p1, t1 = append(p1, t.NS), append(t1, t)
			} else {
				p2, t2 = append(p2, t.NS), append(t2, t)
			}
			if v.Slowest == nil || t.NS > v.Slowest.NS {
				c := t
				v.Slowest = &c
			}
		}
	}
	v.Part1, v.Part2, v.All = box(p1), box(p2), box(all)
	for _, x := range []struct {
		b  *boxStats
		ts []partTime
	}{{v.Part1, t1}, {v.Part2, t2}, {v.All, v.Times}} {
		if x.b != nil {
			x.b.Timing = timingOf(x.ts)
		}
	}
	v.Solves, v.RankWhy = s.yearSolves(year, v.Days, subs)
	return v
}

// solvedTime is a solved part's time, the one the year overview, the
// header's total and the calendar block all take. Like every best time it
// follows timedTier: solve times (the timing harness) first, process times
// only when the part has none. Within a timing: the main solution's newest
// correct personal benchmark median, else its fastest correct personal
// speed run (bestTime). NS 0: no timed run.
func solvedTime(local []bench.Version, recs []runs.Record, st inputs.Store, year, d, p int) partTime {
	t := partTime{Day: d, Part: p}
	run, runTiming := bestTime(mainOnly(recs), st, year, d, p)
	for _, timing := range timedTier {
		if timing == runs.TimingHarness {
			t.Timing = timing // partTime.Timing: harness or absent
		} else {
			t.Timing = ""
		}
		for _, b := range local { // newest version first
			if usableBench(b, contract.Main, p) && benchTiming(b) == timing {
				t.NS, t.Source, t.Canonical, t.Nondeterministic = b.MedianNS, "bench", b.Canonical, b.Nondeterministic
				return t
			}
		}
		if run != nil && runTiming == timing {
			t.NS, t.Source = *run, "run"
			return t
		}
	}
	t.Timing = ""
	return t
}

// timingOf sums up the timings of a set of times: harness when all are
// solve times, mixed when solve and process times are added together
// (not one measure: the views say so), "" when all are process times.
func timingOf(ts []partTime) string {
	h := 0
	for _, t := range ts {
		if t.Timing == runs.TimingHarness {
			h++
		}
	}
	switch {
	case h == 0:
		return ""
	case h == len(ts):
		return runs.TimingHarness
	}
	return "mixed"
}

// localBench is the day's local benchmark versions, newest first, as the year overview reads them.
func localBench(dataDir string, year, d int) []bench.Version {
	rs, err := bench.ReadLocal(dataDir, year, d)
	if err != nil {
		return nil
	}
	return bench.History(rs, 50)
}

// mainOnly keeps the main solution's runs.
func mainOnly(recs []runs.Record) []runs.Record {
	var out []runs.Record
	for _, r := range recs {
		if r.Solution == "" || r.Solution == contract.Main {
			out = append(out, r)
		}
	}
	return out
}
