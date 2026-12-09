package runs

import (
	"fmt"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"strings"
	"time"
)

// The determinism check is passive: it compares answers that were printed
// anyway and reports only when the same code gave different answers on the
// same input. Nothing here ever starts a run, and nothing says "this code is
// deterministic": two equal answers prove nothing, and a badge saying so
// would be a false sense of safety.

// Sighting is one answer some code printed for an input: a run from the log
// (Seq is its #N within the day), or a benchmark's runs (Seq 0, Count how
// many of its runs printed it).
type Sighting struct {
	Code     string    // the day's code hash; never "" (older records are not compared)
	Input    string    // input id
	Personal bool      // the input is your own
	Part     int       //
	Solution string    // "" for main
	Answer   string    //
	At       time.Time // when it was printed (a benchmark: when it was measured)
	Seq      int       // a run's #N; 0 for a benchmark
	Count    int       // runs that printed it (1 for a run)
	// Variant is the run's mode ("" counts as speed; benchmarks: speed).
	// Modes are compared with each other: debug and draw code must not
	// change the answer, so a difference across modes is a finding too.
	Variant string
	// Params are a sample run's params (inputs.ParamsText; "" none).
	Params string
}

// Group is what the check compares within: one code, one input, one part,
// one solution, one set of sample params. The code hash covers every
// solution of the day, so two solutions under one hash are different
// programs and never compared; a sample run with other params answered
// another question, so it is not compared either.
type Group struct {
	Code, Input, Solution string
	Part                  int
	Params                string // inputs.ParamsText of a sample run's params
}

// Key is the group a sighting belongs to.
func (s Sighting) Key() Group {
	return Group{Code: s.Code, Input: s.Input, Solution: s.Solution, Part: s.Part, Params: s.Params}
}

// Sightings are the run log's answers that can be compared: runs with a
// code hash (older ones have none and are never compared) that printed an
// answer and neither failed, timed out nor was cancelled. recs is the day's whole log, so
// Seq matches the dashboard's #N.
func Sightings(recs []Record) []Sighting {
	var out []Sighting
	for i, r := range recs {
		if r.Code == "" || r.Answer == "" || r.Verdict == Failed || r.Verdict == TimedOut || r.Cancelled() || r.Profiled() {
			continue
		}
		out = append(out, Sighting{Code: r.Code, Input: r.Input, Personal: r.Personal, Part: r.Part, Solution: r.Solution,
			Answer: r.Answer, At: r.At, Seq: i + 1, Count: 1, Variant: contract.RunMode(r.Variant), Params: inputs.ParamsText(r.Params)})
	}
	return out
}

// Printed is one of a group's answers and who printed it.
type Printed struct {
	Answer string
	Runs   []int // the runs' #N, oldest first
	// Modes are the runs' modes, one per entry of Runs.
	Modes []string
	Bench int // benchmark runs that printed it (always speed)
}

// Disagreement is a group whose sightings do not all agree: its answers in
// the order they were first printed.
type Disagreement struct {
	Group
	Answers []Printed
}

// Disagreements groups sightings and keeps the groups with more than one
// distinct answer, each answer in the order the sightings name it first
// (the runs' log order, then the benchmarks': timestamps are not used,
// they are not monotonic under a test clock). Agreement is not reported:
// it is not evidence.
func Disagreements(ss []Sighting) map[Group]Disagreement {
	all := map[Group]*Disagreement{}
	for _, s := range ss {
		k := s.Key()
		d := all[k]
		if d == nil {
			d = &Disagreement{Group: k}
			all[k] = d
		}
		i := 0
		for i < len(d.Answers) && d.Answers[i].Answer != s.Answer {
			i++
		}
		if i == len(d.Answers) {
			d.Answers = append(d.Answers, Printed{Answer: s.Answer})
		}
		if s.Seq > 0 {
			d.Answers[i].Runs = append(d.Answers[i].Runs, s.Seq)
			d.Answers[i].Modes = append(d.Answers[i].Modes, contract.RunMode(s.Variant))
		} else {
			d.Answers[i].Bench += max(s.Count, 1)
		}
	}
	out := map[Group]Disagreement{}
	for k, d := range all {
		if len(d.Answers) > 1 {
			out[k] = *d
		}
	}
	return out
}

// maxRefs is how many runs one answer names before "+N".
const maxRefs = 3

// Text is the disagreement in a few words, each answer after who printed
// it: "#4 7291 · #6 7290", or with more runs and a benchmark,
// "#4 #5 7291 · #6 bench×8 7290". When the runs were in different modes,
// each run says its mode, so a debug build that changes the answer shows:
// "#4 speed 8305 · #6 debug 8306". sep joins the answers.
func (d Disagreement) Text(sep string) string {
	modes := map[string]bool{}
	for _, p := range d.Answers {
		for _, m := range p.Modes {
			modes[m] = true
		}
		if p.Bench > 0 {
			modes[contract.ModeSpeed] = true
		}
	}
	label := len(modes) > 1
	var items []string
	for _, p := range d.Answers {
		var refs []string
		for i, n := range p.Runs {
			if i == maxRefs {
				refs = append(refs, fmt.Sprintf("+%d", len(p.Runs)-maxRefs))
				break
			}
			refs = append(refs, fmt.Sprintf("#%d", n))
			// One label per stretch of runs in the same mode.
			if label && i < len(p.Modes) && (i+1 == min(len(p.Runs), maxRefs) || i+1 >= len(p.Modes) || p.Modes[i+1] != p.Modes[i]) {
				refs = append(refs, p.Modes[i])
			}
		}
		if p.Bench > 0 {
			refs = append(refs, fmt.Sprintf("bench×%d", p.Bench))
		}
		items = append(items, strings.Join(refs, " ")+" "+p.Answer)
	}
	return strings.Join(items, sep)
}
