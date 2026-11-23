package submit

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/fakeaoc"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/unlock"
)

type rig struct {
	s     *Submitter
	srv   *fakeaoc.Server
	clk   *clock.Fake
	w     *unlock.Watcher
	right string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	clk := clock.NewFake(calendar.Unlock(2026, 2).Add(time.Hour))
	srv := fakeaoc.New(2026, 12, clk)
	fake := httptest.NewServer(srv)
	t.Cleanup(fake.Close)
	dir := t.TempDir()
	gw, err := gateway.New(gateway.Options{BaseURL: fake.URL, DataDir: dir, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	st := inputs.Store{Root: dir}
	log := submissions.Log{Root: dir}
	w := &unlock.Watcher{Year: 2026, Calendar: calendar.Calendar{}, Clock: clk, Gateway: gw, Inputs: st, Submissions: log}
	if _, err := w.Sync(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	p := srv.Puzzles[2]
	r := &rig{srv: srv, clk: clk, w: w, right: p.Answer(p.Input(gateway.DefaultTestCookie), 1)}
	r.s = &Submitter{
		Gateway: gw, Submissions: log, Inputs: st, Clock: clk,
		AfterAccept: func(ctx context.Context, year, day, part int) { w.Sync(ctx, day) },
	}
	return r
}

func (r *rig) submit(t *testing.T, answer string) (submissions.Record, error) {
	t.Helper()
	p, err := r.s.Preview(2026, 2, 1, answer, "")
	if err != nil {
		t.Fatal(err)
	}
	return r.s.Submit(context.Background(), p)
}

// Milestone 2 "done when" (part): a submission round-trips against the fake
// server — wrong answer, cooldown, known-wrong refusal, accept, part 2 story.
func TestSubmissionRoundTrip(t *testing.T) {
	r := newRig(t)
	rec, err := r.submit(t, "1")
	if err != nil || rec.Outcome != submissions.Wrong || rec.Hint != "too_low" || rec.WaitSecs != 60 {
		t.Fatalf("%+v %v", rec, err)
	}
	// Cooldown is enforced locally: nothing is sent.
	before := len(r.srv.Requests())
	if _, err := r.submit(t, r.right); !errors.Is(err, ErrRefused) {
		t.Fatalf("cooldown not enforced: %v", err)
	}
	r.clk.Advance(61 * time.Second)
	// The same wrong answer, or one below a "too low" answer, is refused.
	for _, a := range []string{"1", "0"} {
		p, _ := r.s.Preview(2026, 2, 1, a, "")
		if p.CanSubmit() {
			t.Fatalf("%s should be refused: %+v", a, p)
		}
	}
	if len(r.srv.Requests()) != before {
		t.Fatal("refused submissions reached the server")
	}
	p, _ := r.s.Preview(2026, 2, 1, r.right, "")
	if !p.CanSubmit() || len(p.Wrong) != 1 || p.Bounds != "> 1" {
		t.Fatalf("preview %+v", p)
	}
	rec, err = r.s.Submit(context.Background(), p)
	if err != nil || rec.Outcome != submissions.Accepted {
		t.Fatalf("%+v %v", rec, err)
	}
	e, _, _ := r.s.Inputs.Personal(2026, 2)
	if !e.Answers.P1.Proven() || e.Answers.P1.Value != r.right || e.Answers.P1.Source == "" {
		t.Fatalf("accepted answer not proven: %+v", e.Answers.P1)
	}
	page, _, _ := r.w.Gateway.Cached("puzzle", 2026, 2)
	if puzzle.Parse(page.BodyBytes).Parts() != 2 {
		t.Fatal("part 2 story not fetched after acceptance")
	}
	if p, _ := r.s.Preview(2026, 2, 1, "5", ""); p.CanSubmit() || !strings.Contains(p.Refusal, "already solved") {
		t.Fatalf("resubmitting a solved part: %+v", p)
	}
}

func TestClassify(t *testing.T) {
	cases := map[string]submissions.Record{
		"<p>That's the right answer! ...</p>": {Outcome: submissions.Accepted},
		"That's not the right answer; your answer is too high.  Please wait 5 minutes before trying again.":                               {Outcome: submissions.Wrong, Hint: "too_high", WaitSecs: 300},
		"You gave an answer too recently; you have to wait after submitting an answer before trying again.  You have 1m 5s left to wait.": {Outcome: submissions.TooSoon, WaitSecs: 65},
		"You don't seem to be solving the right level.  Did you already complete it?":                                                     {Outcome: submissions.WrongLevel},
		"<html>something else</html>": {Outcome: submissions.Unknown},
		"That's not the right answer.  Curiously, it's the right answer for someone else; you might be logged in to the wrong account or just unlucky. In any case, you need to be using your puzzle input.  Please wait one minute before trying again.": {Outcome: submissions.Wrong, Hint: "someone_else", WaitSecs: 60},
	}
	for body, want := range cases {
		got := Classify([]byte(body))
		if got.Outcome != want.Outcome || got.Hint != want.Hint || got.WaitSecs != want.WaitSecs {
			t.Errorf("%q: got %+v want %+v", body, got, want)
		}
	}
}

// The run list's marker: an answer submitted before and wrong, or outside
// the bounds AoC's hints set; other parts and days do not count.
func TestKnownRefuses(t *testing.T) {
	recs := []submissions.Record{
		{Day: 3, Part: 1, Answer: "150", Outcome: submissions.Wrong, Hint: "too_high"},
		{Day: 3, Part: 1, Answer: "100", Outcome: submissions.Wrong, Hint: "too_low"},
		{Day: 3, Part: 1, Answer: "abc", Outcome: submissions.Wrong},
		{Day: 3, Part: 2, Answer: "120", Outcome: submissions.Wrong},
		{Day: 4, Part: 1, Answer: "130", Outcome: submissions.Wrong},
	}
	k := KnownFor(recs, 3, 1)
	for answer, want := range map[string]string{
		"150": KnownWrong, "abc": KnownWrong, " 100 ": KnownWrong, "99": OutOfBounds, "151": OutOfBounds,
		"120": "", "130": "", "101": "", "xyz": "",
	} {
		if got := k.Refuses(answer); got != want {
			t.Errorf("%q: %q, want %q", answer, got, want)
		}
	}
	if k.Bounds() != "> 100 and < 150" || len(k.Wrong) != 3 {
		t.Fatalf("bounds %q wrong %d", k.Bounds(), len(k.Wrong))
	}
}
