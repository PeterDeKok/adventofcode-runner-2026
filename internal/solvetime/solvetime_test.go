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
	if err != nil || !wrote || !r.At.Equal(clk.Now()) || r.Trigger != Dashboard || r.ActionAt != nil {
		t.Fatalf("first start: %+v %v %v", r, wrote, err)
	}
	clk.Advance(time.Hour)
	for _, tr := range []string{New, Run, Command, Dashboard} {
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

func TestEachTriggerStartsTheDay(t *testing.T) {
	now := unlock2.Add(3 * time.Minute)
	for _, tr := range []string{Dashboard, New, Run, Command} {
		dir := t.TempDir()
		r, wrote, err := Start(dir, 2026, 2, tr, "samples confirm", now)
		if err != nil || !wrote || r.Trigger != tr || !r.At.Equal(now) {
			t.Fatalf("%s: %+v %v %v", tr, r, wrote, err)
		}
		if (tr == Command) != (r.Command == "samples confirm") {
			t.Errorf("%s: command %q", tr, r.Command)
		}
	}
}

// Code made or run before unlock starts the day at the unlock; looking at a
// locked day does not start it at all.
func TestStartBeforeUnlock(t *testing.T) {
	early := unlock2.Add(-4 * time.Minute)
	for _, tr := range []string{New, Run} {
		dir := t.TempDir()
		r, wrote, err := Start(dir, 2026, 2, tr, "", early)
		if err != nil || !wrote || !r.At.Equal(unlock2) || r.ActionAt == nil || !r.ActionAt.Equal(early) {
			t.Fatalf("%s before unlock: %+v %v %v", tr, r, wrote, err)
		}
	}
	for _, tr := range []string{Dashboard, Command} {
		dir := t.TempDir()
		if r, wrote, err := Start(dir, 2026, 2, tr, "story", early); err != nil || wrote || !r.At.IsZero() {
			t.Fatalf("%s before unlock: %+v %v %v", tr, r, wrote, err)
		}
		if _, ok, _ := Read(dir, 2026, 2); ok {
			t.Fatalf("%s before unlock wrote a start", tr)
		}
		// The same action after unlock does.
		if _, wrote, _ := Start(dir, 2026, 2, tr, "story", unlock2); !wrote {
			t.Fatalf("%s at unlock", tr)
		}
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
