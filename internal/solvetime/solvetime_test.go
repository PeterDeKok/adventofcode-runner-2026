package solvetime

import (
	"sync"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
)

func TestFormat(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{0, "0:00:00"},
		{999 * time.Millisecond, "0:00:00"},
		{12*time.Minute + 34*time.Second, "0:12:34"},
		{time.Hour - time.Millisecond, "0:59:59"}, // truncated, not rounded up
		{10*time.Hour + 5*time.Second, "10:00:05"},
		{24*time.Hour - time.Second, "23:59:59"},
		{24 * time.Hour, ">24h"},
		{400 * time.Hour, ">24h"},
		{-time.Second, None},
	} {
		if got := Format(c.d); got != c.want {
			t.Errorf("Format(%v) = %q, want %q", c.d, got, c.want)
		}
	}
	if FormatPtr(nil) != "—" {
		t.Error("no start shows a dash")
	}
}

var unlock2 = calendar.Unlock(2026, 2) // 2026-12-02T05:00:00Z

func TestFirstStartWins(t *testing.T) {
	dir := t.TempDir()
	clk := clock.NewFake(unlock2.Add(7 * time.Minute))
	r, wrote, err := Start(dir, 2026, 2, Dashboard, "", clk.Now())
	if err != nil || !wrote || !r.At.Equal(clk.Now()) || r.Trigger != Dashboard {
		t.Fatalf("first start: %+v %v %v", r, wrote, err)
	}
	clk.Advance(time.Hour)
	for _, tr := range allTriggers {
		again, wrote, err := Start(dir, 2026, 2, tr, "story", clk.Now())
		if err != nil || wrote || !again.At.Equal(r.At) || again.Trigger != Dashboard {
			t.Fatalf("%s after the first: %+v %v %v", tr, again, wrote, err)
		}
	}
	got, ok, err := Read(dir, 2026, 2)
	if err != nil || !ok || got.Schema != Schema || !got.At.Equal(r.At) {
		t.Fatalf("read back: %+v %v %v", got, ok, err)
	}
	// Another day is its own.
	if _, ok, _ := Read(dir, 2026, 3); ok {
		t.Fatal("day 3 has no start")
	}
}

var allTriggers = []string{Dashboard, New, Run, Submit, Sample, Edit, Command}

// Every trigger counts from the unlock on, at the moment given; nothing
// before the unlock counts at all, not even as the unlock: there is nothing
// to work on yet. The command that did it is kept.
func TestEachTriggerBeforeAtAfterUnlock(t *testing.T) {
	for _, tr := range allTriggers {
		for _, c := range []struct {
			name  string
			at    time.Time
			wrote bool
		}{
			{"before", unlock2.Add(-4 * time.Minute), false},
			{"a nanosecond before", unlock2.Add(-1), false},
			{"at", unlock2, true},
			{"after", unlock2.Add(3 * time.Minute), true},
		} {
			dir := t.TempDir()
			r, wrote, err := Start(dir, 2026, 2, tr, "samples confirm", c.at)
			if err != nil || wrote != c.wrote {
				t.Fatalf("%s %s unlock: %+v %v %v", tr, c.name, r, wrote, err)
			}
			_, ok, _ := Read(dir, 2026, 2)
			if !c.wrote {
				if ok || !r.At.IsZero() {
					t.Fatalf("%s %s unlock recorded %+v", tr, c.name, r)
				}
				continue
			}
			if !ok || r.Trigger != tr || !r.At.Equal(c.at) || r.Command != "samples confirm" {
				t.Fatalf("%s %s unlock: %+v %v", tr, c.name, r, ok)
			}
		}
	}
	// No command, none recorded (the dashboard, an edit).
	dir := t.TempDir()
	if r, _, _ := Start(dir, 2026, 2, Edit, "", unlock2); r.Command != "" {
		t.Fatalf("edit: %+v", r)
	}
}

// A start before unlock that was ignored leaves the day to the first
// action after it.
func TestIgnoredEarlyThenStarted(t *testing.T) {
	dir := t.TempDir()
	clk := clock.NewFake(unlock2.Add(-time.Minute))
	if _, wrote, _ := Start(dir, 2026, 2, New, "new", clk.Now()); wrote {
		t.Fatal("aoc new before unlock started the day")
	}
	if Waiting(dir, 2026, 2, clk.Now()) {
		t.Fatal("a locked day is not waiting for a start")
	}
	clk.Advance(time.Minute + 30*time.Second)
	if !Waiting(dir, 2026, 2, clk.Now()) {
		t.Fatal("unlocked without a start: waiting")
	}
	r, wrote, _ := Start(dir, 2026, 2, Run, "", clk.Now())
	if !wrote || !r.At.Equal(unlock2.Add(30*time.Second)) || r.Trigger != Run {
		t.Fatalf("after unlock: %+v %v", r, wrote)
	}
	if Waiting(dir, 2026, 2, clk.Now()) {
		t.Fatal("started: not waiting")
	}
}

// A day with a star before starts were recorded keeps no start: "yours"
// stays unknown rather than being measured from today.
func TestNoStartForADaySolvedBefore(t *testing.T) {
	dir := t.TempDir()
	log := submissions.Log{Root: dir}
	log.Append(submissions.Record{Year: 2026, Day: 2, Part: 1, Answer: "x", Outcome: submissions.Wrong, At: unlock2.Add(time.Minute)})
	if _, wrote, _ := Start(dir, 2026, 2, Run, "", unlock2.Add(time.Hour)); !wrote {
		t.Fatal("a wrong answer is no star: the day can still start")
	}
	dir = t.TempDir()
	log = submissions.Log{Root: dir}
	log.Append(submissions.Record{Year: 2026, Day: 2, Part: 1, Answer: "x", Outcome: submissions.Accepted, At: unlock2.Add(time.Minute)})
	if r, wrote, err := Start(dir, 2026, 2, Dashboard, "", unlock2.Add(48*time.Hour)); err != nil || wrote || !r.At.IsZero() {
		t.Fatalf("solved before: %+v %v %v", r, wrote, err)
	}
	if Waiting(dir, 2026, 2, unlock2.Add(48*time.Hour)) {
		t.Fatal("a solved day is not waiting")
	}
}

func TestConcurrentStartsOneWinner(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, wrote, err := Start(dir, 2026, 2, Run, "", unlock2.Add(time.Duration(i)*time.Second))
			if err != nil {
				t.Error(err)
			}
			if wrote {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d starts written", wins)
	}
}

func TestStars(t *testing.T) {
	subs := []submissions.Record{
		{Day: 2, Part: 1, Outcome: submissions.Wrong, At: unlock2.Add(10 * time.Minute)},
		{Day: 2, Part: 1, Outcome: submissions.Accepted, At: unlock2.Add(12*time.Minute + 34*time.Second)},
		{Day: 2, Part: 2, Outcome: submissions.Accepted, At: unlock2.Add(30 * time.Hour)},
		{Day: 3, Part: 1, Outcome: submissions.Accepted, At: unlock2.Add(25 * time.Hour)},
	}
	// No start: official only.
	st := Stars(subs, 2026, 2, nil)
	if len(st) != 2 || Format(st[0].Official) != "0:12:34" || st[0].Yours != nil || Format(st[1].Official) != ">24h" {
		t.Fatalf("no start: %+v", st)
	}
	start := &Record{At: unlock2.Add(4*time.Minute + 24*time.Second)}
	st = Stars(subs, 2026, 2, start)
	if FormatPtr(st[0].Yours) != "0:08:10" || FormatPtr(st[1].Yours) != ">24h" || !st[0].At.Equal(subs[1].At) {
		t.Fatalf("with a start: %+v", st)
	}
	// A start after the star is no time at all.
	late := &Record{At: unlock2.Add(time.Hour)}
	if st = Stars(subs, 2026, 2, late); st[0].Yours != nil || st[1].Yours == nil {
		t.Fatalf("late start: %+v", st)
	}
	if st = Stars(subs, 2026, 4, nil); len(st) != 0 {
		t.Fatalf("unsolved day: %+v", st)
	}
}
