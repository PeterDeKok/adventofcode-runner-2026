// Package stale decides which benchmarks of your own code are worth
// measuring again (aoc bench -stale): the parts whose benchmark is no longer
// of the current code only because shared code changed, the real inputs
// that have no benchmark of the current code, and, asked for, benchmarks
// of an older method. Everything else is listed with why it is left out,
// never dropped silently. A pure function of what the caller gathered, so
// the CLI, the dashboard's header total and the commit dialog agree.
package stale

import (
	"fmt"
	"sort"
	"strings"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// Why a unit (day, part, solution) is stale; a unit can have several.
const (
	Shared = "shared" // A: its benchmark differs from the current code only in shared code
	Input  = "input"  // B: a real input has no benchmark of the current code
	Older  = "older"  // C: the current code's benchmark is of an older method (asked for)
)

// Why a unit is left out.
const (
	NotSolved        = "not_solved"       // 1: no accepted answer for your input
	NotVerified      = "not_verified"     // 2: the reference benchmark did not give the answer
	OwnChanged       = "own_changed"      // 3: the day's own code changed since
	OwnUnknown       = "own_unknown"      // 3: whether it did cannot be told
	Nondeterministic = "nondeterministic" // 5: the reference benchmark's runs disagreed
	Uncommitted      = "uncommitted"      // 6 (commit time only): the day's own code differs from HEAD
)

// Options are what was asked for.
type Options struct {
	// Older adds benchmarks of an older method (C, -older).
	Older bool
	// Commit applies exclusion 6: the commit dialog's offer re-benches only
	// days whose own code is as HEAD has it.
	Commit bool
}

// Day is what is known of one day.
type Day struct {
	Day int
	// Code and Own are the day's code hash and its own code's hash now
	// (repofiles: DayScope and OwnScope).
	Code, Own string
	Benches   []bench.LocalResult // as read, oldest first
	Inputs    []inputs.Entry      // every stored entry of the day
	// OwnChangedSince tells for a benchmark without own_code whether the
	// day's own code changed since a commit (err: cannot tell).
	OwnChangedSince func(commit string) (bool, error)
	// Uncommitted: the day's own code differs from HEAD (exclusion 6).
	Uncommitted bool
}

// Unit is a stale day, part and solution.
type Unit struct {
	Day      int      `json:"day"`
	Part     int      `json:"part"`
	Solution string   `json:"solution,omitempty"` // "" main
	Reasons  []string `json:"reasons"`
	Why      string   `json:"why"`
	// Measurements are the entries a re-bench runs: one per input.
	Measurements int `json:"measurements"`
	// Redo are the inputs measured again (C).
	Redo []string `json:"redo,omitempty"`
	// Since is the reference benchmark's commit, for A ("" unknown).
	Since string `json:"since,omitempty"`
}

// Excluded is a unit left out, and why.
type Excluded struct {
	Day      int    `json:"day"`
	Part     int    `json:"part"`
	Solution string `json:"solution,omitempty"`
	Code     string `json:"code"`
	Why      string `json:"why"`
}

// Report is the outcome.
type Report struct {
	Units    []Unit     `json:"units"`
	Excluded []Excluded `json:"excluded"`
	// Unknown counts the units whose own code cannot be told unchanged
	// (OwnUnknown).
	Unknown      int   `json:"unknown"`
	Days         []int `json:"days"`
	Measurements int   `json:"measurements"`
}

// Plan applies the rule to every day.
func Plan(days []Day, o Options) Report {
	r := Report{Units: []Unit{}, Excluded: []Excluded{}, Days: []int{}}
	for _, d := range days {
		for _, sol := range solutions(d.Benches) {
			for part := 1; part <= 2; part++ {
				u, ex, ok := unit(d, part, sol, o)
				switch {
				case ex != nil:
					r.Excluded = append(r.Excluded, *ex)
					if ex.Code == OwnUnknown {
						r.Unknown++
					}
				case ok:
					r.Units = append(r.Units, u)
					r.Measurements += u.Measurements
					if n := len(r.Days); n == 0 || r.Days[n-1] != d.Day {
						r.Days = append(r.Days, d.Day)
					}
				}
			}
		}
	}
	return r
}

// solutions are the ones with at least one benchmark, main first.
func solutions(bs []bench.LocalResult) []string {
	seen := map[string]bool{}
	var out []string
	for _, b := range bs {
		if s := norm(b.Solution); !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i] == contract.Main) != (out[j] == contract.Main) {
			return out[i] == contract.Main
		}
		return out[i] < out[j]
	})
	return out
}

func norm(s string) string {
	if s == "" {
		return contract.Main
	}
	return s
}

// unit decides one day, part and solution: stale (ok), excluded (ex), or
// neither (never benchmarked on your input, or already current).
func unit(d Day, part int, sol string, o Options) (Unit, *Excluded, bool) {
	u := Unit{Day: d.Day, Part: part, Solution: sol}
	if sol == contract.Main {
		u.Solution = ""
	}
	exclude := func(code, why string) (Unit, *Excluded, bool) {
		return Unit{}, &Excluded{Day: d.Day, Part: part, Solution: u.Solution, Code: code, Why: why}, false
	}
	var personal *inputs.Entry
	var real []inputs.Entry
	answers := map[string]inputs.Answers{}
	for _, e := range d.Inputs {
		if e.Answers.Kind != inputs.KindInput {
			continue
		}
		real = append(real, e)
		answers[e.ID] = e.Answers
		if e.Answers.Personal && personal == nil {
			personal = &e
		}
	}
	// The reference: the newest benchmark on your input; the current
	// code's newest per input.
	var ref *bench.LocalResult
	cur := map[string]*bench.LocalResult{}
	for i := range d.Benches {
		b := &d.Benches[i]
		if b.Part != part || norm(b.Solution) != sol {
			continue
		}
		if b.Personal {
			ref = b
		}
		if d.Code != "" && b.Code == d.Code {
			cur[b.Input] = b
		}
	}
	if ref == nil {
		return Unit{}, nil, false // never benchmarked on your input: nothing went stale
	}
	if personal == nil {
		return exclude(NotSolved, "not solved: your input is not stored")
	}
	if a := personal.Answers; !a.Part(part).Proven() {
		return exclude(NotSolved, "not solved: no accepted answer for your input")
	}
	var missing, older []string
	for _, e := range real {
		b := cur[e.ID]
		switch {
		case b == nil && e.ID != personal.ID:
			missing = append(missing, e.ID)
		case b != nil && o.Older && b.OlderMethod():
			older = append(older, e.ID)
		}
	}
	base := cur[personal.ID]
	if base == nil {
		// No benchmark of the current code on your input: stale only when
		// the day's own code is as the reference measured it.
		changed, known := ownChanged(d, *ref)
		switch {
		case !known:
			return exclude(OwnUnknown, "cannot tell whether the day's own code changed since its benchmark (measured from uncommitted code, before benchmarks recorded their own code)")
		case changed:
			return exclude(OwnChanged, "the day's own code changed since its benchmark: b benchmarks it")
		}
		base = ref
		u.Reasons = append(u.Reasons, Shared)
		u.Since = ref.Commit
		if ref.Dirty {
			u.Since = ""
		}
		u.Measurements = len(real)
	} else {
		u.Measurements = len(missing) + len(older)
	}
	if len(missing) > 0 {
		u.Reasons = append(u.Reasons, Input)
	}
	if len(older) > 0 {
		u.Reasons = append(u.Reasons, Older)
		u.Redo = older
	}
	if len(u.Reasons) == 0 {
		return Unit{}, nil, false // already current
	}
	if ok, why := verified(*base, answers[base.Input]); !ok {
		return exclude(NotVerified, "its benchmark is not verified: "+why)
	}
	if base.Nondeterministic() {
		return exclude(Nondeterministic, "its benchmark is nondeterministic ("+base.Differs()+"): its times are unreliable")
	}
	if o.Commit && d.Uncommitted {
		return exclude(Uncommitted, "the day's own code has uncommitted changes: commit it first")
	}
	u.Why = why(u, len(missing))
	return u, nil, true
}

// ownChanged tells whether the day's own code changed since the
// benchmark: by its own_code, else, for an older result of a clean commit,
// by git. known false: neither can tell.
func ownChanged(d Day, b bench.LocalResult) (changed, known bool) {
	if b.OwnCode != "" {
		return b.OwnCode != d.Own, d.Own != ""
	}
	if b.Commit == "" || b.Dirty || d.OwnChangedSince == nil {
		return false, false
	}
	c, err := d.OwnChangedSince(b.Commit)
	if err != nil {
		return false, false
	}
	return c, true
}

// verified: the benchmark gave the answer, or ran on an input whose answer
// is not known (by design for inputs that are not yours). An unverified
// benchmark whose answer equals the one proven since counts as verified,
// as it does for the part's best time.
func verified(b bench.LocalResult, a inputs.Answers) (bool, string) {
	switch b.Verdict {
	case runs.Correct:
		return true, ""
	case runs.Unverified:
		if !a.Part(b.Part).Proven() {
			return true, ""
		}
		if len(b.Answers) > 0 {
			if v, _, _ := runs.Judge(b.Answers[0], a, b.Part); v == runs.Correct {
				return true, ""
			}
		}
		return false, "unverified, and the input's answer is known"
	}
	w := strings.ReplaceAll(b.Verdict, "_", " ")
	if b.Reason != "" {
		w += " (" + b.Reason + ")"
	}
	return false, w
}

// why is a unit's reasons in words ("shared code" for A; the report's
// Word may say "lib" instead: Words).
func why(u Unit, missing int) string {
	var ws []string
	for _, r := range u.Reasons {
		switch r {
		case Shared:
			ws = append(ws, "shared code changed since its benchmark")
		case Input:
			ws = append(ws, fmt.Sprintf("%d input%s without a benchmark of this code", missing, plural(missing)))
		case Older:
			ws = append(ws, fmt.Sprintf("%d benchmark%s of an older method", len(u.Redo), plural(len(u.Redo))))
		}
	}
	return strings.Join(ws, "; ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Words rewrites "shared code" as "lib" in the units' reasons, for when
// only files under lib/ changed (the caller knows from git).
func (r *Report) Words(word string) {
	if word == "" || word == "shared code" {
		return
	}
	for i := range r.Units {
		r.Units[i].Why = strings.Replace(r.Units[i].Why, "shared code changed", word+" changed", 1)
	}
}

// Parts is the number of stale units.
func (r Report) Parts() int { return len(r.Units) }

// Job is the benchmark that re-measures the report: its days, the units
// (Only) and the entries measured again (Redo).
func (r Report) Job() (days []int, only []bench.Target, redo []bench.Redo) {
	days = append([]int{}, r.Days...)
	for _, u := range r.Units {
		t := bench.Target{Day: u.Day, Part: u.Part, Solution: u.Solution}
		for _, why := range u.Reasons {
			t.Shared = t.Shared || why == Shared
		}
		only = append(only, t)
		for _, in := range u.Redo {
			redo = append(redo, bench.Redo{Day: u.Day, Part: u.Part, Solution: u.Solution, Input: in})
		}
	}
	return days, only, redo
}

// Summary is the report in one line: "4 parts over 3 days, 9
// measurements" ("nothing is stale" when empty).
func (r Report) Summary() string {
	if len(r.Units) == 0 {
		return "nothing is stale"
	}
	return fmt.Sprintf("%d part%s over %d day%s, %d measurement%s", len(r.Units), plural(len(r.Units)), len(r.Days), plural(len(r.Days)), r.Measurements, plural(r.Measurements))
}

// Name is a unit's or exclusion's day, part and solution: "d04 p2", "d04
// p2 (fast)".
func Name(day, part int, solution string) string {
	s := fmt.Sprintf("d%02d p%d", day, part)
	if solution != "" && solution != contract.Main {
		s += " (" + solution + ")"
	}
	return s
}
