package submit

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

// wrig is a day with invented inputs, samples and runs, and no gateway:
// Preview never needs one.
type wrig struct {
	t        *testing.T
	s        *Submitter
	personal inputs.Entry
	samples  []inputs.Entry // in "sample N" order
	code     string         // the day's code now
	n        int
}

const wyear, wday = 2026, 3

func newWrig(t *testing.T) *wrig {
	t.Helper()
	dir := t.TempDir()
	st := inputs.Store{Root: dir}
	r := &wrig{t: t, code: "c1"}
	r.s = &Submitter{
		Inputs: st, Submissions: submissions.Log{Root: dir}, Runs: runs.Log{Root: dir},
		Clock:    clock.NewFake(calendar.Unlock(wyear, wday).Add(time.Hour)),
		CodeHash: func(year, day int) string { return r.code },
	}
	var err error
	if r.personal, err = st.Add(wyear, wday, []byte("invented personal input\n"), inputs.Answers{Kind: inputs.KindInput, Personal: true}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct{ in, p1, p2 string }{{"sample a\n", "7", ""}, {"sample b\n", "11", ""}} {
		a := inputs.Answers{Kind: inputs.KindSample, P1: &inputs.Answer{Value: s.p1, Provenance: inputs.Confirmed}}
		e, err := st.Add(wyear, wday, []byte(s.in), a)
		if err != nil {
			t.Fatal(err)
		}
		r.samples = append(r.samples, e)
	}
	sort.Slice(r.samples, func(i, j int) bool { return r.samples[i].ID < r.samples[j].ID })
	return r
}

// run appends a run and returns its id.
func (r *wrig) run(rec runs.Record) string {
	r.t.Helper()
	r.n++
	rec.ID, rec.Year, rec.Day = "run"+string(rune('a'+r.n)), wyear, wday
	if rec.Part == 0 {
		rec.Part = 1
	}
	if rec.InputKind == "" {
		rec.InputKind, rec.Input, rec.Personal = inputs.KindInput, r.personal.ID, true
	}
	if err := r.s.Runs.Append(rec); err != nil {
		r.t.Fatal(err)
	}
	return rec.ID
}

// clean records passing sample runs of code for part 1, then a personal run.
func (r *wrig) clean(code, answer string) string {
	r.run(runs.Record{InputKind: inputs.KindSample, Input: r.samples[0].ID, Answer: "7", Verdict: runs.Correct, Code: code})
	r.run(runs.Record{InputKind: inputs.KindSample, Input: r.samples[1].ID, Answer: "11", Verdict: runs.Correct, Code: code})
	return r.run(runs.Record{Answer: answer, Verdict: runs.Unverified, Code: code})
}

func (r *wrig) preview(part int, answer, run string) Preview {
	r.t.Helper()
	p, err := r.s.Preview(wyear, wday, part, answer, run)
	if err != nil {
		r.t.Fatal(err)
	}
	if !p.CanSubmit() {
		r.t.Fatalf("refused: %s", p.Refusal)
	}
	return p
}

func codes(ws []Warning) string {
	var s []string
	for _, w := range ws {
		s = append(s, w.Code)
	}
	return strings.Join(s, ",")
}

func texts(ws []Warning) string {
	var s []string
	for _, w := range ws {
		s = append(s, w.Text)
	}
	return strings.Join(s, " | ")
}

// The usual case asks nothing extra: a clean run of the current code.
func TestNoWarnings(t *testing.T) {
	r := newWrig(t)
	id := r.clean("c1", "1234")
	p := r.preview(1, "1234", id)
	if len(p.Warnings) != 0 || len(p.Hints) != 0 || p.RunID != id || p.RunSeq != 3 {
		t.Fatalf("%+v", p)
	}
	// Typed, and what the current code says: no warning either.
	if p := r.preview(1, "1234", ""); len(p.Warnings) != 0 || p.RunID != "" {
		t.Fatalf("typed: %+v", p)
	}
}

func TestWarnCodeChanged(t *testing.T) {
	r := newWrig(t)
	id := r.clean("c1", "1234")
	r.code = "c2"
	p := r.preview(1, "1234", id)
	if codes(p.Warnings) != WarnCodeChanged || texts(p.Warnings) != "from run #3: the code changed since" {
		t.Fatalf("%+v", p.Warnings)
	}
	// Unknown current code (no contract): nothing to compare with.
	r.code = ""
	if p := r.preview(1, "1234", id); len(p.Warnings) != 0 {
		t.Fatalf("%+v", p.Warnings)
	}
}

func TestWarnUncleanRun(t *testing.T) {
	cases := map[string]struct {
		setup func(r *wrig) string
		want  string
	}{
		"failed": {func(r *wrig) string {
			r.clean("c1", "1")
			return r.run(runs.Record{Answer: "1234", Verdict: runs.Failed, Code: "c1"})
		}, "run #4 is not clean: it failed"},
		"timed out": {func(r *wrig) string {
			r.clean("c1", "1")
			return r.run(runs.Record{Answer: "1234", Verdict: runs.TimedOut, Code: "c1"})
		}, "run #4 is not clean: it timed out"},
		"sample wrong, other not run": {func(r *wrig) string {
			r.run(runs.Record{InputKind: inputs.KindSample, Input: r.samples[0].ID, Answer: "8", Verdict: runs.Wrong, Code: "c1"})
			return r.run(runs.Record{Answer: "1234", Verdict: runs.Unverified, Code: "c1"})
		}, "run #2 is not clean: samples of its code: sample 1 wrong, sample 2 not run (unverified)"},
		"sample failed on that code, passed on another": {func(r *wrig) string {
			r.clean("c0", "1")
			r.run(runs.Record{InputKind: inputs.KindSample, Input: r.samples[0].ID, Answer: "7", Verdict: runs.Correct, Code: "c1"})
			r.run(runs.Record{InputKind: inputs.KindSample, Input: r.samples[1].ID, Verdict: runs.Failed, Code: "c1"})
			return r.run(runs.Record{Answer: "1234", Verdict: runs.Unverified, Code: "c1"})
		}, "run #6 is not clean: samples of its code: sample 2 failed"},
		"a cancelled sample run is not its last": {func(r *wrig) string {
			r.run(runs.Record{InputKind: inputs.KindSample, Input: r.samples[0].ID, Answer: "7", Verdict: runs.Correct, Code: "c1"})
			r.run(runs.Record{InputKind: inputs.KindSample, Input: r.samples[1].ID, Verdict: runs.Failed, Code: "c1"})
			r.run(runs.Record{InputKind: inputs.KindSample, Input: r.samples[1].ID, Verdict: runs.Cancelled, Reason: runs.ReasonWatcher, Code: "c1"})
			return r.run(runs.Record{Answer: "1234", Verdict: runs.Unverified, Code: "c1"})
		}, "run #4 is not clean: samples of its code: sample 2 failed"},
		"another solution's samples do not count": {func(r *wrig) string {
			r.clean("c1", "1")
			return r.run(runs.Record{Answer: "1234", Verdict: runs.Unverified, Code: "c1", Solution: "fast"})
		}, "run #4 is not clean: samples of its code: sample 1 not run (unverified), sample 2 not run (unverified)"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newWrig(t)
			id := c.setup(r)
			p := r.preview(1, "1234", id)
			if codes(p.Warnings) != WarnUnclean || texts(p.Warnings) != c.want {
				t.Fatalf("%+v", p.Warnings)
			}
		})
	}
	// Part 2 has no sample answers: nothing checked the code.
	r := newWrig(t)
	id := r.run(runs.Record{Part: 2, Answer: "99", Verdict: runs.Unverified, Code: "c1"})
	if p := r.preview(2, "99", id); texts(p.Warnings) != "run #1 is not clean: no sample answer checks its code (unverified)" {
		t.Fatalf("%+v", p.Warnings)
	}
}

func TestWarnTypedDiffers(t *testing.T) {
	r := newWrig(t)
	r.clean("c0", "555") // older code: not what the current code says
	r.clean("c1", "1234")
	p := r.preview(1, "999", "")
	if codes(p.Warnings) != WarnTyped || texts(p.Warnings) != `typed by hand: run #6 of the current code says "1234"` {
		t.Fatalf("%+v", p.Warnings)
	}
	// A run id whose answer is not the one given is no source: typed.
	if p := r.preview(1, "999", r.clean("c1", "1234")); p.RunID != "" || codes(p.Warnings) != WarnTyped {
		t.Fatalf("%+v", p)
	}
	if _, err := r.s.Preview(wyear, wday, 1, "999", "nosuchrun"); err == nil {
		t.Fatal("an unknown run id was accepted")
	}
}

func TestWarnSampleAnswer(t *testing.T) {
	r := newWrig(t)
	r.clean("c1", "1234")
	if p := r.preview(1, "11", ""); !strings.Contains(codes(p.Warnings), WarnSample) || !strings.Contains(texts(p.Warnings), "equals the answer of sample 2") {
		t.Fatalf("%+v", p.Warnings)
	}
	// What a run printed for a sample counts too (a sample without answers).
	r.run(runs.Record{InputKind: inputs.KindSample, Input: "f00d" + strings.Repeat("0", 60), Answer: "4242", Verdict: runs.Unverified, Code: "c1"})
	if p := r.preview(1, "4242", ""); !strings.Contains(texts(p.Warnings), "equals what run #4 printed for a sample") {
		t.Fatalf("%+v", p.Warnings)
	}
	// Another part's sample answers do not count.
	if p := r.preview(2, "7", ""); strings.Contains(codes(p.Warnings), WarnSample) {
		t.Fatalf("%+v", p.Warnings)
	}
}

func TestWarnSameAsPart1(t *testing.T) {
	r := newWrig(t)
	if err := r.s.Inputs.Accept(r.personal, 1, "1234", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if p := r.preview(2, "1234", ""); codes(p.Warnings) != WarnSamePart1 || texts(p.Warnings) != "same as your accepted part 1 answer" {
		t.Fatalf("%+v", p.Warnings)
	}
	if p := r.preview(2, "1235", ""); len(p.Warnings) != 0 {
		t.Fatalf("%+v", p.Warnings)
	}
}

func TestHints(t *testing.T) {
	r := newWrig(t)
	for answer, want := range map[string]string{"0": HintZero, "-0": HintZero, "-12": HintNegative, "12": "", "abc": ""} {
		if p := r.preview(1, answer, ""); codes(p.Hints) != want {
			t.Errorf("%q: hints %+v", answer, p.Hints)
		}
	}
	// The year's other answers: numbers, so text is unusual (and the reverse).
	log := r.s.Submissions
	for _, d := range []int{1, 2} {
		log.Append(submissions.Record{Year: wyear, Day: d, Part: 1, Answer: "100", Outcome: submissions.Accepted, At: time.Now()})
	}
	p := r.preview(1, "ABCDEF", "")
	if codes(p.Hints) != HintKind || texts(p.Hints) != "text, where this year's other 2 answers are numbers" || len(p.Warnings) != 0 {
		t.Fatalf("%+v", p)
	}
	if p := r.preview(1, "17", ""); len(p.Hints) != 0 {
		t.Fatalf("%+v", p.Hints)
	}
	r2 := newWrig(t)
	for _, d := range []int{1, 2} {
		r2.s.Submissions.Append(submissions.Record{Year: wyear, Day: d, Part: 1, Answer: "XYZ", Outcome: submissions.Accepted, At: time.Now()})
	}
	if p := r2.preview(1, "17", ""); texts(p.Hints) != "a number, where this year's other 2 answers are text" {
		t.Fatalf("%+v", p.Hints)
	}
}

// Refused answers get no warnings: the refusal is all there is to say.
func TestRefusalHasNoWarnings(t *testing.T) {
	r := newWrig(t)
	r.s.Submissions.Append(submissions.Record{Year: wyear, Day: wday, Part: 1, Answer: "0", Outcome: submissions.Wrong, At: time.Now().Add(-time.Hour)})
	p, _ := r.s.Preview(wyear, wday, 1, "0", "")
	if p.CanSubmit() || len(p.Warnings)+len(p.Hints) != 0 {
		t.Fatalf("%+v", p)
	}
}

// Submit re-checks: a warning the user did not acknowledge (it appeared
// after the preview) stops it before anything is sent.
func TestSubmitStopsAtANewWarning(t *testing.T) {
	r := newRig(t)
	code := "c1"
	dir := r.s.Inputs.Root
	r.s.Runs, r.s.CodeHash = runs.Log{Root: dir}, func(int, int) string { return code }
	pe, _, _ := r.s.Inputs.Personal(2026, 2)
	r.s.Runs.Append(runs.Record{ID: "r1", Year: 2026, Day: 2, Part: 1, Input: pe.ID, InputKind: inputs.KindInput, Personal: true, Answer: r.right, Verdict: runs.Unverified, Code: "c1"})
	p, err := r.s.Preview(2026, 2, 1, r.right, "r1")
	if err != nil || codes(p.Warnings) != WarnUnclean { // the fake day's sample never ran
		t.Fatalf("%+v %v", p, err)
	}
	code = "c2" // saved while the question was open
	before := len(r.srv.Requests())
	if _, err := r.s.Submit(context.Background(), p); !errors.Is(err, ErrNewWarning) || !strings.Contains(err.Error(), "code changed") {
		t.Fatalf("submitted past a new warning: %v", err)
	}
	if len(r.srv.Requests()) != before {
		t.Fatal("a stopped submission reached the server")
	}
	// Acknowledged (it is in the preview the user saw): sent.
	if p, err = r.s.Preview(2026, 2, 1, r.right, "r1"); err != nil {
		t.Fatal(err)
	}
	if rec, err := r.s.Submit(context.Background(), p); err != nil || rec.Outcome != submissions.Accepted {
		t.Fatalf("%+v %v", rec, err)
	}
}

func TestUnacknowledged(t *testing.T) {
	p := Preview{Warnings: []Warning{{Code: WarnSample}, {Code: WarnTyped}}}
	if got := codes(p.Unacknowledged([]string{WarnTyped, "other"})); got != WarnSample {
		t.Fatalf("%s", got)
	}
	if len(p.Unacknowledged([]string{WarnTyped, WarnSample})) != 0 {
		t.Fatal("all acknowledged")
	}
}

// The same code gave different answers on your input: whichever one is
// submitted, AoC's verdict would be luck.
func TestWarnNondeterministic(t *testing.T) {
	r := newWrig(t)
	r.clean("c1", "1234")                                                          // #3
	id := r.run(runs.Record{Answer: "1235", Verdict: runs.Unverified, Code: "c1"}) // #4
	p := r.preview(1, "1235", id)
	if codes(p.Warnings) != WarnNondeterministic || texts(p.Warnings) != "this code gave different answers on your input (#3 1234, #4 1235)" {
		t.Fatalf("%+v", p.Warnings)
	}
	// Across modes it is the same finding (debug code changed the answer),
	// and each run says its mode.
	dbg := r.run(runs.Record{Answer: "1236", Verdict: runs.Unverified, Code: "c1", Variant: "debug"}) // #5
	if p := r.preview(1, "1236", dbg); texts(p.Warnings) != "this code gave different answers on your input (#3 speed 1234, #4 speed 1235, #5 debug 1236)" {
		t.Fatalf("across modes: %+v", p.Warnings)
	}
	// Typed: the current code's runs are what it is judged by.
	if p := r.preview(1, "1234", ""); codes(p.Warnings) != WarnTyped+","+WarnNondeterministic {
		t.Fatalf("typed: %+v", p.Warnings)
	}
	// Once the code changed, a typed answer is about the new code: quiet.
	r.code = "c2"
	if p := r.preview(1, "77", ""); strings.Contains(codes(p.Warnings), WarnNondeterministic) {
		t.Fatalf("new code: %+v", p.Warnings)
	}
}

// Different code, runs before code hashes, failed runs and samples do not
// make the warning.
func TestWarnNondeterministicNeedsTheSameCodeOnYourInput(t *testing.T) {
	cases := map[string]func(r *wrig) string{
		"different code": func(r *wrig) string {
			r.clean("c0", "1")
			return r.clean("c1", "1234")
		},
		"no code hash": func(r *wrig) string {
			r.run(runs.Record{Answer: "1", Verdict: runs.Unverified})
			return r.run(runs.Record{Answer: "1234", Verdict: runs.Unverified})
		},
		"failed and timed out": func(r *wrig) string {
			r.run(runs.Record{Answer: "1", Verdict: runs.Failed, Code: "c1"})
			r.run(runs.Record{Answer: "2", Verdict: runs.TimedOut, Code: "c1"})
			return r.clean("c1", "1234")
		},
		"a sample's runs": func(r *wrig) string {
			r.run(runs.Record{InputKind: inputs.KindSample, Input: r.samples[0].ID, Answer: "8", Verdict: runs.Wrong, Code: "c1"})
			return r.clean("c1", "1234")
		},
		"another solution": func(r *wrig) string {
			r.run(runs.Record{Answer: "1", Verdict: runs.Unverified, Code: "c1", Solution: "fast"})
			return r.clean("c1", "1234")
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := newWrig(t)
			id := setup(r)
			if p := r.preview(1, "1234", id); strings.Contains(codes(p.Warnings), WarnNondeterministic) {
				t.Fatalf("%+v", p.Warnings)
			}
		})
	}
}

// A benchmark of the code is a dozen runs: when they disagreed, or agreed
// on something else than a run, the warning says so.
func TestWarnNondeterministicFromABenchmark(t *testing.T) {
	r := newWrig(t)
	id := r.clean("c1", "1234")
	at := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	bench := []runs.Sighting{
		{Code: "c1", Input: r.personal.ID, Personal: true, Part: 1, Answer: "1234", At: at, Count: 9},
		{Code: "c1", Input: r.personal.ID, Personal: true, Part: 1, Answer: "1233", At: at, Count: 4},
		{Code: "c0", Input: r.personal.ID, Personal: true, Part: 1, Answer: "5", At: at, Count: 13}, // older code
	}
	r.s.Benchmarks = func(year, day int) []runs.Sighting { return bench }
	p := r.preview(1, "1234", id)
	if codes(p.Warnings) != WarnNondeterministic || texts(p.Warnings) != "this code gave different answers on your input (#3 bench×9 1234, bench×4 1233)" {
		t.Fatalf("%+v", p.Warnings)
	}
	// A benchmark that agreed with the run says nothing (and nothing says
	// "deterministic" either).
	bench = bench[:1]
	if p := r.preview(1, "1234", id); len(p.Warnings) != 0 {
		t.Fatalf("%+v", p.Warnings)
	}
}

// The warning goes through the acknowledgement like any other: one that
// appears after the preview (a second run disagreed meanwhile) stops the
// submission; acknowledged, it is sent.
func TestSubmitStopsAtANewNondeterministicWarning(t *testing.T) {
	r := newRig(t)
	dir := r.s.Inputs.Root
	r.s.Runs, r.s.CodeHash = runs.Log{Root: dir}, func(int, int) string { return "c1" }
	pe, _, _ := r.s.Inputs.Personal(2026, 2)
	run := func(id, answer string) {
		r.s.Runs.Append(runs.Record{ID: id, Year: 2026, Day: 2, Part: 1, Input: pe.ID, InputKind: inputs.KindInput, Personal: true, Answer: answer, Verdict: runs.Unverified, Code: "c1"})
	}
	run("r1", r.right)
	p, err := r.s.Preview(2026, 2, 1, r.right, "r1")
	if err != nil || codes(p.Warnings) != WarnUnclean {
		t.Fatalf("%+v %v", p, err)
	}
	run("r2", r.right+"0") // [run again] printed something else
	before := len(r.srv.Requests())
	if _, err := r.s.Submit(context.Background(), p); !errors.Is(err, ErrNewWarning) || !strings.Contains(err.Error(), "different answers") {
		t.Fatalf("submitted past a new warning: %v", err)
	}
	if len(r.srv.Requests()) != before {
		t.Fatal("a stopped submission reached the server")
	}
	if p, err = r.s.Preview(2026, 2, 1, r.right, "r1"); err != nil || codes(p.Warnings) != WarnUnclean+","+WarnNondeterministic {
		t.Fatalf("%+v %v", p, err)
	}
	if len(p.Unacknowledged([]string{WarnUnclean})) != 1 || len(p.Unacknowledged([]string{WarnUnclean, WarnNondeterministic})) != 0 {
		t.Fatalf("%+v", p.Warnings)
	}
	if rec, err := r.s.Submit(context.Background(), p); err != nil || rec.Outcome != submissions.Accepted {
		t.Fatalf("%+v %v", rec, err)
	}
}
