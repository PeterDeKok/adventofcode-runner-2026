package daycode

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
)

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestWindowIsTheGameDay(t *testing.T) {
	from, to := Window(2026, 2)
	if !from.Equal(utc("2026-12-02T04:55:00Z")) || !to.Equal(utc("2026-12-03T05:00:00Z")) {
		t.Fatalf("window %v .. %v", from, to)
	}
	var cal calendar.Calendar
	for _, c := range []struct {
		now  string
		day  int
		open bool
	}{
		{"2026-11-23T12:00:00Z", 1, true},  // before the event: day 1 next
		{"2026-12-02T04:54:00Z", 1, true},  // day 1's calendar day still runs
		{"2026-12-02T05:00:00Z", 2, true},  // day 2 unlocked: day 1 is over
		{"2026-12-12T23:00:00Z", 12, true}, // the last day
		{"2026-12-13T05:00:00Z", 0, false}, // the event is over
	} {
		d, ok := Next(cal, 2026, utc(c.now))
		if d != c.day || ok != c.open {
			t.Errorf("Next(%s) = %d %v, want %d %v", c.now, d, ok, c.day, c.open)
		}
	}
	if _, ok := Next(cal, 2015, utc("2026-12-02T05:00:00Z")); ok {
		t.Error("another year has no game day")
	}
}

// rig runs a Creator on a fake clock with a stub Create.
type rig struct {
	t       *testing.T
	clk     *clock.Fake
	c       *Creator
	mu      sync.Mutex
	created []int
	changes chan int
	cancel  func()
	done    chan struct{}
}

func newRig(t *testing.T, year int, now string, fail error) *rig {
	r := &rig{t: t, clk: clock.NewFake(utc(now)), changes: make(chan int, 16), done: make(chan struct{})}
	r.c = &Creator{Year: year, Clock: r.clk, DataDir: t.TempDir(),
		Create: func(day int) (Result, error) {
			r.mu.Lock()
			r.created = append(r.created, day)
			r.mu.Unlock()
			if fail != nil {
				return Result{}, fail
			}
			return Result{Repo: "/repo", Dir: "d02", Files: []string{"d02/main.go"}}, nil
		},
		OnChange: func(day int) { r.changes <- day },
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go func() { r.c.Run(ctx); close(r.done) }()
	t.Cleanup(func() { cancel(); <-r.done })
	return r
}

// to advances the clock to s, letting the loop catch up first.
func (r *rig) to(s string) {
	r.t.Helper()
	if !r.clk.BlockUntil(1, 2*time.Second) {
		r.t.Fatal("the loop is not waiting")
	}
	r.clk.Advance(utc(s).Sub(r.clk.Now()))
}

func (r *rig) change() int {
	r.t.Helper()
	select {
	case d := <-r.changes:
		return d
	case <-time.After(2 * time.Second):
		r.t.Fatal("no change")
	}
	return 0
}

func (r *rig) createdDays() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]int(nil), r.created...)
}

func (r *rig) record(day int) Record {
	r.t.Helper()
	rec, ok, err := Read(r.c.DataDir, 2026, day)
	if err != nil || !ok {
		r.t.Fatalf("day %d: no record (%v)", day, err)
	}
	return rec
}

func TestAnnouncedThenCreatedFiveMinutesBeforeUnlock(t *testing.T) {
	r := newRig(t, 2026, "2026-11-30T12:00:00Z", nil)
	r.to("2026-12-01T04:54:00Z")
	if _, ok := r.c.Pending(); ok {
		t.Fatal("announced too early")
	}
	r.to("2026-12-01T04:54:30Z")
	if d := r.change(); d != 1 {
		t.Fatalf("announced day %d", d)
	}
	p, ok := r.c.Pending()
	if !ok || p.Day != 1 || !p.At.Equal(utc("2026-12-01T04:55:00Z")) {
		t.Fatalf("pending %+v %v", p, ok)
	}
	if at, ok := r.c.Planned(1, r.clk.Now()); !ok || !at.Equal(p.At) {
		t.Fatalf("planned %v %v", at, ok)
	}
	if len(r.createdDays()) != 0 {
		t.Fatal("created during the grace period")
	}
	r.to("2026-12-01T04:55:00Z")
	r.change()
	rec := r.record(1)
	if rec.State != Created || !rec.At.Equal(utc("2026-12-01T04:55:00Z")) || rec.Files[0] != "d02/main.go" {
		t.Fatalf("record %+v", rec)
	}
	if _, ok := r.c.Pending(); ok {
		t.Fatal("still pending")
	}
	// Day 2 next, the next morning; day 1 is never done twice.
	r.to("2026-12-02T04:54:30Z")
	if d := r.change(); d != 2 {
		t.Fatalf("announced day %d", d)
	}
	r.to("2026-12-02T04:55:00Z")
	r.change()
	if got := r.createdDays(); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("created %v", got)
	}
}

func TestSkipCancelsThatDayOnly(t *testing.T) {
	r := newRig(t, 2026, "2026-12-01T04:54:40Z", nil)
	r.change() // announced at once: inside the grace period's lead-in
	if err := r.c.Skip(1); err != nil {
		t.Fatal(err)
	}
	r.change()
	if rec := r.record(1); rec.State != Skipped {
		t.Fatalf("record %+v", rec)
	}
	if err := r.c.Skip(1); err == nil {
		t.Fatal("skipped twice")
	}
	r.to("2026-12-01T05:30:00Z")
	if len(r.createdDays()) != 0 {
		t.Fatal("created a skipped day")
	}
	r.to("2026-12-02T04:54:30Z")
	r.change()
	r.to("2026-12-02T04:55:00Z")
	r.change()
	if got := r.createdDays(); len(got) != 1 || got[0] != 2 {
		t.Fatalf("created %v", got)
	}
	if err := r.c.Skip(1); err == nil {
		t.Fatal("skipped a past day")
	}
}

func TestSkipAheadOfTheAnnouncement(t *testing.T) {
	r := newRig(t, 2026, "2026-11-30T12:00:00Z", nil)
	if err := r.c.Skip(1); err != nil {
		t.Fatal(err)
	}
	r.change()
	r.to("2026-12-01T06:00:00Z")
	if _, ok := r.c.Pending(); ok || len(r.createdDays()) != 0 {
		t.Fatal("a skipped day was announced or created")
	}
}

func TestDaemonStartingLateActsAfterTheGracePeriod(t *testing.T) {
	// The afternoon of day 3: still day 3's calendar day.
	r := newRig(t, 2026, "2026-12-03T19:00:00Z", nil)
	if d := r.change(); d != 3 {
		t.Fatalf("announced day %d", d)
	}
	p, _ := r.c.Pending()
	if !p.At.Equal(utc("2026-12-03T19:00:30Z")) {
		t.Fatalf("at %v", p.At)
	}
	r.to("2026-12-03T19:00:30Z")
	r.change()
	if got := r.createdDays(); len(got) != 1 || got[0] != 3 {
		t.Fatalf("created %v (days 1 and 2 are past)", got)
	}
}

func TestRestartLeavesARecordedDayAlone(t *testing.T) {
	dir := t.TempDir()
	if _, err := Write(dir, Record{Year: 2026, Day: 3, State: Created, At: utc("2026-12-03T04:55:00Z")}); err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(utc("2026-12-03T08:00:00Z"))
	called := false
	c := &Creator{Year: 2026, Clock: clk, DataDir: dir, Create: func(int) (Result, error) { called = true; return Result{}, nil }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	if !clk.BlockUntil(1, 2*time.Second) {
		t.Fatal("not waiting")
	}
	if _, ok := c.Pending(); ok || called {
		t.Fatal("acted on a recorded day")
	}
	if _, ok := c.Planned(3, clk.Now()); !ok {
		t.Fatal("the day's window is still open")
	}
	cancel()
	<-done
}

func TestOtherYearsAndPastYearsNeverAct(t *testing.T) {
	clk := clock.NewFake(utc("2026-12-03T05:00:00Z"))
	c := &Creator{Year: 2015, Clock: clk, DataDir: t.TempDir(), Create: func(int) (Result, error) {
		t.Fatal("created")
		return Result{}, nil
	}}
	done := make(chan struct{})
	go func() { c.Run(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("2015's loop did not end")
	}
	if _, ok := c.Planned(3, clk.Now()); ok {
		t.Fatal("planned in a past year")
	}
	if err := c.Skip(3); err == nil {
		t.Fatal("skip in a past year")
	}
}

func TestFailureIsRecordedNotRetried(t *testing.T) {
	r := newRig(t, 2026, "2026-12-01T04:54:30Z", errors.New("disk full"))
	r.change()
	r.to("2026-12-01T04:55:00Z")
	r.change()
	if rec := r.record(1); rec.State != Failed || rec.Error != "disk full" {
		t.Fatalf("record %+v", rec)
	}
	r.to("2026-12-01T12:00:00Z")
	if got := r.createdDays(); len(got) != 1 {
		t.Fatalf("retried: %v", got)
	}
}

func TestNothingNewIsExists(t *testing.T) {
	clk := clock.NewFake(utc("2026-12-01T04:55:00Z"))
	c := &Creator{Year: 2026, Clock: clk, DataDir: t.TempDir(), Create: func(int) (Result, error) { return Result{Dir: "d01"}, nil }}
	c.create(1)
	rec, ok, _ := Read(c.DataDir, 2026, 1)
	if !ok || rec.State != Exists || rec.Dir != "d01" {
		t.Fatalf("%+v", rec)
	}
}

// aoc new records the day it created; nothing when it wrote nothing, and
// never over a record already there (the daemon's, or an earlier one).
func TestRecordNewWritesOnceAndOnlyWhenItWrote(t *testing.T) {
	dir := t.TempDir()
	at := utc("2026-12-02T04:00:00Z")
	if ok, err := RecordNew(dir, 2026, 2, Result{Dir: "d02"}, at); ok || err != nil {
		t.Fatalf("nothing written, recorded anyway: %v %v", ok, err)
	}
	if _, ok, _ := Read(dir, 2026, 2); ok {
		t.Fatal("a record for a day nothing was written for")
	}
	res := Result{Repo: "/r", Dir: "d02", Files: []string{"d02/main.go"}}
	if ok, err := RecordNew(dir, 2026, 2, res, at); !ok || err != nil {
		t.Fatalf("first: %v %v", ok, err)
	}
	if ok, err := RecordNew(dir, 2026, 2, res, at.Add(time.Hour)); ok || err != nil {
		t.Fatalf("second: %v %v", ok, err)
	}
	r, ok, err := Read(dir, 2026, 2)
	if !ok || err != nil || r.State != Created || r.By != ByNew || !r.At.Equal(at) || r.Files[0] != "d02/main.go" {
		t.Fatalf("record %+v %v %v", r, ok, err)
	}
	if ok, _ := Write(dir, Record{Year: 2026, Day: 2, State: Skipped, At: at}); ok {
		t.Fatal("replaced a record")
	}
}

// A day created by hand before its window is left alone by the daemon, and
// cannot be skipped any more.
func TestCreatedByHandBeforeTheWindow(t *testing.T) {
	dir := t.TempDir()
	clk := clock.NewFake(utc("2026-12-02T04:00:00Z")) // 55 min before day 2's window
	called := false
	c := &Creator{Year: 2026, Clock: clk, DataDir: dir, Create: func(int) (Result, error) { called = true; return Result{}, nil }}
	Write(dir, Record{Year: 2026, Day: 1, State: Skipped, At: clk.Now()}) // day 1's calendar day still runs
	if ok, err := RecordNew(dir, 2026, 2, Result{Files: []string{"d02/main.go"}}, clk.Now()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	if !clk.BlockUntil(1, 2*time.Second) {
		t.Fatal("not waiting")
	}
	clk.Advance(2 * time.Hour) // past day 2's unlock: its window came and went
	if !clk.BlockUntil(1, 2*time.Second) {
		t.Fatal("not waiting")
	}
	if p, ok := c.Pending(); (ok && p.Day == 2) || called {
		t.Fatal("acted on a day created by hand")
	}
	if err := c.Skip(2); err == nil {
		t.Fatal("skipped a day created by hand")
	}
	cancel()
	<-done
}
