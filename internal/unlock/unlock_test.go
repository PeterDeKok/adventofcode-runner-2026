package unlock

import (
	"context"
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
)

type rig struct {
	t   *testing.T
	clk *clock.Fake
	srv *fakeaoc.Server
	gw  *gateway.Gateway
	w   *Watcher
}

func newRig(t *testing.T, start time.Time, interval time.Duration) *rig {
	t.Helper()
	clk := clock.NewFake(start)
	cal := calendar.Calendar{Days: map[int]int{2026: 3}}
	srv := fakeaoc.New(2026, 3, clk)
	fake := httptest.NewServer(srv)
	t.Cleanup(fake.Close)
	dir := t.TempDir()
	gw, err := gateway.New(gateway.Options{BaseURL: fake.URL, DataDir: dir, Clock: clk, Calendar: cal, MinInterval: interval})
	if err != nil {
		t.Fatal(err)
	}
	w := &Watcher{
		Year: 2026, Calendar: cal, Clock: clk, Gateway: gw,
		Inputs: inputs.Store{Root: dir}, Submissions: submissions.Log{Root: dir},
	}
	return &rig{t: t, clk: clk, srv: srv, gw: gw, w: w}
}

// step advances the fake clock and waits until the watcher blocks again.
func (r *rig) step(d time.Duration) {
	r.t.Helper()
	r.clk.Advance(d)
	if !r.clk.BlockUntil(1, 5*time.Second) {
		r.t.Fatal("watcher did not block again")
	}
}

// until steps one second at a time until cond holds (at most limit steps).
func (r *rig) until(limit int, cond func() bool) {
	r.t.Helper()
	for range limit {
		if cond() {
			return
		}
		r.step(time.Second)
	}
	if !cond() {
		r.t.Fatal("condition not reached")
	}
}

// Milestone 1 "done when": against the fake server, a day goes locked ->
// unlocked -> story and input cached without user action, and nothing is
// fetched early.
func TestDayGoesFromLockedToCachedWithoutUserAction(t *testing.T) {
	unlock1 := calendar.Unlock(2026, 1)
	r := newRig(t, unlock1.Add(-10*time.Minute), 5*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.w.Run(ctx) }()
	defer func() { cancel(); <-done }()

	if !r.clk.BlockUntil(1, 5*time.Second) {
		t.Fatal("watcher never waited")
	}
	// Locked: walk the clock up to the moment the fetch is due.
	lastQuiet := unlock1.Add(r.w.Delay - time.Second)
	for r.clk.Now().Before(lastQuiet) {
		r.step(min(30*time.Second, lastQuiet.Sub(r.clk.Now())))
		if n := len(r.srv.Requests()); n != 0 {
			t.Fatalf("%d request(s) before unlock at %v", n, r.clk.Now())
		}
	}
	if _, ok, _ := r.gw.Cached("puzzle", 2026, 1); ok {
		t.Fatal("story cached while locked")
	}

	// Unlocked: story, input and samples arrive with no user action.
	r.until(60, func() bool {
		_, ok, _ := r.w.Inputs.Personal(2026, 1)
		return ok
	})
	page, ok, _ := r.gw.Cached("puzzle", 2026, 1)
	if !ok || !strings.Contains(string(page.BodyBytes), "Invented Puzzle 1") {
		t.Fatal("story not cached")
	}
	samples, _ := r.w.Inputs.Samples(2026, 1)
	if len(samples) != 1 || samples[0].Answers.P1 == nil || samples[0].Answers.P1.Provenance != inputs.Suggested {
		t.Fatalf("sample suggestions: %+v", samples)
	}
	for _, req := range r.srv.Requests() {
		if req.At.Before(unlock1) {
			t.Fatalf("request at %v, before unlock", req.At)
		}
		if strings.Contains(req.Path, "/day/2") || strings.Contains(req.Path, "/day/3") {
			t.Fatalf("locked day requested: %s", req.Path)
		}
	}

	// Steady state: nothing more is fetched while nothing changes.
	before := len(r.srv.Requests())
	r.step(10 * time.Minute)
	r.step(10 * time.Minute)
	if after := len(r.srv.Requests()); after != before {
		t.Fatalf("%d extra requests in steady state", after-before)
	}

	// Part 1 accepted (by another process): the story is re-fetched once and
	// part 2 appears.
	r.srv.Solve(gateway.DefaultTestCookie, 1, 1)
	if err := r.w.Submissions.Append(submissions.Record{Year: 2026, Day: 1, Part: 1, Answer: "x", Outcome: submissions.Accepted, At: r.clk.Now()}); err != nil {
		t.Fatal(err)
	}
	r.until(120, func() bool {
		p, _, _ := r.gw.Cached("puzzle", 2026, 1)
		return puzzle.Parse(p.BodyBytes).Parts() == 2
	})
	samples, _ = r.w.Inputs.Samples(2026, 1)
	if len(samples) != 1 || samples[0].Answers.P2 == nil {
		t.Fatalf("part 2 sample not suggested: %+v", samples)
	}
	before = len(r.srv.Requests())
	r.step(5 * time.Minute)
	if after := len(r.srv.Requests()); after != before {
		t.Fatal("part 2 story fetched more than once")
	}
}

// After downtime every unlocked day is caught up. A rejected cookie pauses
// auto-fetch until a manual request (`aoc fetch`) succeeds.
func TestCatchUpAfterDowntimeAndManualRetry(t *testing.T) {
	// No throttle here: Tick is called synchronously, and the throttle waits on
	// the fake clock.
	r := newRig(t, calendar.Unlock(2026, 3).Add(time.Hour), 0)
	r.srv.Sessions = map[string]fakeaoc.Member{} // input fetch fails: not logged in
	r.w.Tick(context.Background())
	n := len(r.srv.Requests())
	r.w.Tick(context.Background())
	if len(r.srv.Requests()) != n {
		t.Fatal("auto-fetch kept going after the cookie was rejected")
	}
	r.srv.Sessions = map[string]fakeaoc.Member{gateway.DefaultTestCookie: {ID: 1}}
	if _, _, err := r.gw.Input(context.Background(), 2026, 1); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	r.clk.BlockUntil(1, 5*time.Second)
	r.until(120, func() bool {
		for d := 1; d <= 3; d++ {
			if _, ok, _ := r.w.Inputs.Personal(2026, d); !ok {
				return false
			}
		}
		return true
	})
}
