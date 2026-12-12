package stale

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// Invented inputs: yours (both parts accepted) and a friend's (part 1
// attested, part 2 not known).
func entries() []inputs.Entry {
	return []inputs.Entry{
		{ID: "mine", Answers: inputs.Answers{Kind: inputs.KindInput, Personal: true,
			P1: &inputs.Answer{Value: "11", Provenance: inputs.Accepted}, P2: &inputs.Answer{Value: "22", Provenance: inputs.Accepted}}},
		{ID: "friend", Answers: inputs.Answers{Kind: inputs.KindInput, P1: &inputs.Answer{Value: "33", Provenance: inputs.Attested}}},
		{ID: "sample", Answers: inputs.Answers{Kind: inputs.KindSample, P1: &inputs.Answer{Value: "1", Provenance: inputs.Confirmed}}},
	}
}

func b(part int, input, code, own, verdict string, answers ...string) bench.LocalResult {
	return bench.LocalResult{Part: part, Input: input, Personal: input == "mine", Code: code, OwnCode: own, Verdict: verdict,
		Protocol: bench.Protocol, Answers: answers}
}

// One table: each reason and each exclusion, part 1 of a day whose
// current code is "new" with own code "own".
func TestPlan(t *testing.T) {
	ok := func(part int, input string) bench.LocalResult {
		ans := map[string]string{"mine": "11", "friend": "33"}[input]
		if part == 2 {
			ans = map[string]string{"mine": "22", "friend": "44"}[input]
		}
		v := runs.Correct
		if input == "friend" && part == 2 {
			v = runs.Unverified
		}
		return b(part, input, "old", "own", v, ans, ans)
	}
	older := func(r bench.LocalResult) bench.LocalResult { r.Protocol = 1; return r }
	cases := []struct {
		name    string
		benches []bench.LocalResult
		day     func(*Day)
		o       Options
		reasons []string // nil: not stale
		measure int
		code    string // the exclusion, if any
	}{
		{name: "A: only shared code changed", benches: []bench.LocalResult{ok(1, "mine"), ok(1, "friend")},
			reasons: []string{Shared, Input}, measure: 2},
		{name: "A without other inputs benched before", benches: []bench.LocalResult{ok(1, "mine")},
			reasons: []string{Shared, Input}, measure: 2},
		{name: "already current", benches: []bench.LocalResult{b(1, "mine", "new", "own", runs.Correct, "11"), b(1, "friend", "new", "own", runs.Correct, "33")}},
		{name: "B: an input without a bench of the current code", benches: []bench.LocalResult{b(1, "mine", "new", "own", runs.Correct, "11")},
			reasons: []string{Input}, measure: 1},
		{name: "C off: older method is current", benches: []bench.LocalResult{older(b(1, "mine", "new", "own", runs.Correct, "11")), b(1, "friend", "new", "own", runs.Correct, "33")}},
		{name: "C on: older method", benches: []bench.LocalResult{older(b(1, "mine", "new", "own", runs.Correct, "11")), b(1, "friend", "new", "own", runs.Correct, "33")},
			o: Options{Older: true}, reasons: []string{Older}, measure: 1},
		{name: "1: not solved", benches: []bench.LocalResult{ok(1, "mine")}, day: func(d *Day) { d.Inputs[0].Answers.P1 = nil }, code: NotSolved},
		{name: "1: no personal input", benches: []bench.LocalResult{ok(1, "mine")}, day: func(d *Day) { d.Inputs = d.Inputs[1:] }, code: NotSolved},
		{name: "2: wrong", benches: []bench.LocalResult{b(1, "mine", "old", "own", runs.Wrong, "12")}, code: NotVerified},
		{name: "2: failed", benches: []bench.LocalResult{b(1, "mine", "old", "own", runs.Failed)}, code: NotVerified},
		{name: "2: timed out", benches: []bench.LocalResult{b(1, "mine", "old", "own", runs.TimedOut)}, code: NotVerified},
		{name: "2: unverified on a known answer", benches: []bench.LocalResult{b(1, "mine", "old", "own", runs.Unverified, "12")}, code: NotVerified},
		{name: "2: unverified, the answer proven since", benches: []bench.LocalResult{b(1, "mine", "old", "own", runs.Unverified, "11")},
			reasons: []string{Shared, Input}, measure: 2},
		{name: "2: current bench wrong (B)", benches: []bench.LocalResult{b(1, "mine", "new", "own", runs.Wrong, "12")}, code: NotVerified},
		{name: "3: own code changed", benches: []bench.LocalResult{b(1, "mine", "old", "older-own", runs.Correct, "11")}, code: OwnChanged},
		{name: "3: old result, clean commit, own code unchanged", benches: []bench.LocalResult{func() bench.LocalResult {
			r := b(1, "mine", "old", "", runs.Correct, "11")
			r.Commit = "c1"
			return r
		}()}, reasons: []string{Shared, Input}, measure: 2},
		{name: "3: old result, clean commit, own code changed", benches: []bench.LocalResult{func() bench.LocalResult {
			r := b(1, "mine", "old", "", runs.Correct, "11")
			r.Commit = "c2"
			return r
		}()}, code: OwnChanged},
		{name: "3: old result, dirty", benches: []bench.LocalResult{func() bench.LocalResult {
			r := b(1, "mine", "old", "", runs.Correct, "11")
			r.Commit, r.Dirty = "c1", true
			return r
		}()}, code: OwnUnknown},
		{name: "3: old result, no commit", benches: []bench.LocalResult{b(1, "mine", "old", "", runs.Correct, "11")}, code: OwnUnknown},
		{name: "3: old result, git cannot tell", benches: []bench.LocalResult{func() bench.LocalResult {
			r := b(1, "mine", "old", "", runs.Correct, "11")
			r.Commit = "gone"
			return r
		}()}, code: OwnUnknown},
		{name: "5: nondeterministic", benches: []bench.LocalResult{b(1, "mine", "old", "own", runs.Correct, "11", "12")}, code: Nondeterministic},
		{name: "6: uncommitted, commit time", benches: []bench.LocalResult{ok(1, "mine")}, day: func(d *Day) { d.Uncommitted = true }, o: Options{Commit: true}, code: Uncommitted},
		{name: "6 does not apply outside commit time", benches: []bench.LocalResult{ok(1, "mine")}, day: func(d *Day) { d.Uncommitted = true },
			reasons: []string{Shared, Input}, measure: 2},
		{name: "the newest bench is the reference", benches: []bench.LocalResult{ok(1, "mine"), b(1, "mine", "old", "own", runs.Failed)}, code: NotVerified},
		{name: "never benched on your input", benches: []bench.LocalResult{ok(1, "friend")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := Day{Day: 4, Code: "new", Own: "own", Benches: c.benches, Inputs: entries(),
				OwnChangedSince: func(commit string) (bool, error) {
					switch commit {
					case "c1":
						return false, nil
					case "c2":
						return true, nil
					}
					return false, errors.New("unknown revision")
				}}
			if c.day != nil {
				c.day(&d)
			}
			r := Plan([]Day{d}, c.o)
			var got []string
			var measure int
			for _, u := range r.Units {
				if u.Part == 1 {
					got, measure = u.Reasons, u.Measurements
				}
			}
			code := ""
			for _, x := range r.Excluded {
				if x.Part == 1 {
					code = x.Code
					if x.Why == "" {
						t.Fatal("an exclusion without its reason")
					}
				}
			}
			if !reflect.DeepEqual(got, c.reasons) || measure != c.measure || code != c.code {
				t.Fatalf("reasons %v, %d measurements, excluded %q; want %v, %d, %q (%+v)", got, measure, code, c.reasons, c.measure, c.code, r)
			}
			if (c.code == OwnUnknown) != (r.Unknown == 1) {
				t.Fatalf("unknown %d", r.Unknown)
			}
		})
	}
}

// The job: the report's days, every unit (Shared marked) and the entries
// of an older method only.
func TestJob(t *testing.T) {
	older := b(2, "mine", "new", "own", runs.Correct, "22")
	older.Protocol = 1
	friend := b(2, "friend", "new", "own", runs.Unverified, "44")
	days := []Day{
		{Day: 2, Code: "new", Own: "own", Inputs: entries(), Benches: []bench.LocalResult{b(1, "mine", "old", "own", runs.Correct, "11"), older, friend}},
		{Day: 5, Code: "new", Own: "own", Inputs: entries(), Benches: []bench.LocalResult{func() bench.LocalResult {
			r := b(1, "mine", "old", "own", runs.Correct, "11")
			r.Solution = "fast"
			return r
		}()}},
	}
	r := Plan(days, Options{Older: true})
	ds, only, redo := r.Job()
	if !reflect.DeepEqual(ds, []int{2, 5}) {
		t.Fatalf("days %v", ds)
	}
	want := []bench.Target{{Day: 2, Part: 1, Shared: true}, {Day: 2, Part: 2}, {Day: 5, Part: 1, Solution: "fast", Shared: true}}
	if !reflect.DeepEqual(only, want) {
		t.Fatalf("only %+v", only)
	}
	if !reflect.DeepEqual(redo, []bench.Redo{{Day: 2, Part: 2, Input: "mine"}}) {
		t.Fatalf("redo %+v", redo)
	}
	if r.Measurements != 5 || r.Summary() != "3 parts over 2 days, 5 measurements" {
		t.Fatalf("%d, %q", r.Measurements, r.Summary())
	}
	r.Words("lib")
	if !strings.HasPrefix(r.Units[0].Why, "lib changed since its benchmark") {
		t.Fatalf("why %q", r.Units[0].Why)
	}
	if Plan(nil, Options{}).Summary() != "nothing is stale" {
		t.Fatal("empty summary")
	}
}
