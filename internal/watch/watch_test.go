package watch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// Short timings: the behaviour is the same at 300 ms and 30 minutes.
const (
	debounce = 40 * time.Millisecond
	// wait is how long a test waits for the step it is about: generous,
	// so a loaded machine is slow, not wrong.
	wait = 10 * time.Second
)

// tracer records a Loop's steps (its trace) for tests to wait on.
type tracer struct {
	mu      sync.Mutex
	steps   []step
	stepped chan struct{} // closed and replaced on each step
}

func newTracer() *tracer { return &tracer{stepped: make(chan struct{})} }

func (tr *tracer) trace(s step) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps = append(tr.steps, s)
	close(tr.stepped)
	tr.stepped = make(chan struct{})
}

// mark is where the steps after it start: what a wait looks at.
func (tr *tracer) mark() int {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return len(tr.steps)
}

// all is a copy of the steps so far.
func (tr *tracer) all() []step {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return slices.Clone(tr.steps)
}

// waitFor waits until ok accepts the steps so far (all of them, and the
// ones since mark) and returns the mark after them.
func (tr *tracer) waitFor(t *testing.T, since int, what string, ok func(all, recent []step) bool) int {
	t.Helper()
	deadline := time.After(wait)
	for {
		tr.mu.Lock()
		if ok(tr.steps, tr.steps[since:]) {
			n := len(tr.steps)
			tr.mu.Unlock()
			return n
		}
		ch := tr.stepped
		tr.mu.Unlock()
		select {
		case <-ch:
		case <-deadline:
			t.Fatalf("the loop did not get to %s in %s", what, wait)
		}
	}
}

// idle reports whether every run started so far has ended.
func idle(all []step) bool {
	started, done := 0, 0
	for _, s := range all {
		switch {
		case s.kind == stepKick, s.kind == stepBatch && s.started:
			started++
		case s.kind == stepRunDone:
			done++
		}
	}
	return started == done
}

// batched reports whether the batches in steps took in every path.
func batched(steps []step, paths ...string) bool {
	seen := map[string]bool{}
	for _, s := range steps {
		if s.kind == stepBatch {
			for _, p := range s.paths {
				seen[p] = true
			}
		}
	}
	for _, p := range paths {
		if !seen[p] {
			return false
		}
	}
	return true
}

// waitSaved waits until the loop has decided on batches with every path
// (saved since mark) and every run it started has ended; it returns the
// mark after.
func (tr *tracer) waitSaved(t *testing.T, since int, paths ...string) int {
	t.Helper()
	return tr.waitFor(t, since, fmt.Sprintf("the saves of %v, run", paths), func(all, recent []step) bool {
		return batched(recent, paths...) && idle(all)
	})
}

// waitKicked waits for a kick since mark and the end of every run started.
func (tr *tracer) waitKicked(t *testing.T, since int) int {
	t.Helper()
	return tr.waitFor(t, since, "a kick, run", func(all, recent []step) bool {
		return slices.ContainsFunc(recent, func(s step) bool { return s.kind == stepKick }) && idle(all)
	})
}

// sync makes sure the loop has decided on every save made before it, and
// finished what they started: it saves two editor files in dir (noise,
// never relevant) one after the other, each once the loop took in the one
// before. A poller reports a snapshot's changes in no particular order, so
// one marker could come before an earlier save of the same snapshot; the
// second marker's snapshot is taken only after all of those were sent.
// Inotify keeps the order anyway. It returns the mark after.
func (tr *tracer) sync(t *testing.T, root, dir string) int {
	t.Helper()
	m := tr.mark()
	for i := 0; i < 2; i++ {
		rel := marker(dir)
		writeFile(t, root, rel, "sync")
		m = tr.waitSaved(t, m, rel)
	}
	return m
}

type runLog struct {
	mu        sync.Mutex
	started   int
	cancelled int
	finished  int
	overlap   bool
	active    int
	reasons   []string      // why each cancelled run was cancelled (runs.CancelOf)
	changed   chan struct{} // closed and replaced on each change
	// hold, if set, keeps a cancelled run from returning until it is
	// closed: a run that takes a while to wind down.
	hold chan struct{}
}

func (l *runLog) note() {
	if l.changed != nil {
		close(l.changed)
	}
	l.changed = make(chan struct{})
}

// runner returns a Run that finishes when it receives from gate (a closed
// gate: at once) unless cancelled first, recording overlaps.
func (l *runLog) runner(gate <-chan struct{}) func(ctx context.Context) {
	return func(ctx context.Context) {
		l.mu.Lock()
		l.started++
		l.active++
		if l.active > 1 {
			l.overlap = true
		}
		l.note()
		l.mu.Unlock()
		defer func() { l.mu.Lock(); l.active--; l.note(); l.mu.Unlock() }()
		select {
		case <-ctx.Done():
			_, why := runs.CancelOf(ctx)
			l.mu.Lock()
			l.cancelled++
			l.reasons = append(l.reasons, why)
			hold := l.hold
			l.note()
			l.mu.Unlock()
			if hold != nil {
				<-hold
			}
		case <-gate:
			l.mu.Lock()
			l.finished++
			l.mu.Unlock()
		}
	}
}

func (l *runLog) counts() (started, cancelled, finished int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.started, l.cancelled, l.finished
}

// waitFor waits until ok accepts the counts, with no run active.
func (l *runLog) waitFor(t *testing.T, what string, ok func(started, cancelled, finished int) bool) {
	t.Helper()
	deadline := time.After(wait)
	for {
		l.mu.Lock()
		if l.changed == nil {
			l.note()
		}
		done := ok(l.started, l.cancelled, l.finished)
		ch := l.changed
		l.mu.Unlock()
		if done {
			return
		}
		select {
		case <-ch:
		case <-deadline:
			s, c, f := l.counts()
			t.Fatalf("runs did not get to %s in %s: started %d, cancelled %d, finished %d", what, wait, s, c, f)
		}
	}
}

// closed is a gate that is open.
func closed() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

func serve(t *testing.T, l *Loop) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- l.Serve(ctx) }()
	return sync.OnceValue(func() error { cancel(); return <-errc }) // may be called again
}

// A burst of saves within the debounce is one run. The gaps between saves
// are a fifth of the debounce, which is long here so a loaded machine does
// not stretch a gap past it; if one still took half the debounce or more,
// the machine stalled (the loop may have too, longer), and a split burst
// is tried again.
func TestLoopDebouncesABurst(t *testing.T) {
	const debounce = 500 * time.Millisecond
	for try := 1; ; try++ {
		if loopBurst(t, debounce) {
			return
		}
		if try == 5 {
			t.Fatalf("no burst in %d tries: the machine stalled for half the %s debounce each time", try, debounce)
		}
		t.Logf("try %d: the machine stalled mid-burst and the burst split; again", try)
	}
}

// loopBurst sends five saves a fifth of debounce apart, then one more,
// and checks they ran twice. It reports false, checking nothing, when the
// burst split after a gap took half the debounce.
func loopBurst(t *testing.T, debounce time.Duration) bool {
	t.Helper()
	ch := make(chan string)
	var log runLog
	tr := newTracer()
	stop := serve(t, &Loop{Changes: ch, Debounce: debounce, Idle: time.Minute, Run: log.runner(closed()), trace: tr.trace})
	defer stop()
	var prev time.Time
	stalled := false
	for i := range 5 {
		if i > 0 {
			time.Sleep(debounce / 5) // deliberate: the gaps of a burst
		}
		ch <- "d03/main.go"
		now := time.Now()
		if i > 0 && now.Sub(prev) >= debounce/2 {
			stalled = true
		}
		prev = now
	}
	m := tr.waitSaved(t, 0, "d03/main.go")
	if b := tr.all()[0]; b.kind != stepBatch || len(b.paths) != 5 || !b.started {
		if stalled {
			return false
		}
		t.Fatalf("a burst of 5 saves was not one batch that ran: %+v", tr.all())
	}
	if s, _, f := log.counts(); s != 1 || f != 1 {
		t.Fatalf("a burst of 5 saves gave %d runs (%d finished)", s, f)
	}
	ch <- "d03/main.go"
	tr.waitSaved(t, m, "d03/main.go")
	stop() // awaits every run: nothing more can start
	if s, _, _ := log.counts(); s != 2 {
		t.Fatalf("a later save gave %d runs in all, want 2", s)
	}
	return true
}

// A newer save cancels the run in progress; the next run starts after the
// cancelled one returned, so runs never overlap.
func TestLoopNewerSaveCancelsTheRunInProgress(t *testing.T) {
	ch := make(chan string)
	var log runLog
	gate := make(chan struct{}) // a send lets the run in progress finish
	stop := serve(t, &Loop{Changes: ch, Debounce: debounce, Idle: time.Minute, Run: log.runner(gate)})
	ch <- "a"
	log.waitFor(t, "the first run under way", func(s, c, f int) bool { return s == 1 })
	ch <- "a"
	log.waitFor(t, "the second run under way", func(s, c, f int) bool { return s == 2 })
	if s, c, f := log.counts(); s != 2 || c != 1 || f != 0 {
		t.Fatalf("started %d, cancelled %d, finished %d; want 2, 1, 0", s, c, f)
	}
	gate <- struct{}{}
	log.waitFor(t, "the second run finished", func(s, c, f int) bool { return f == 1 })
	if _, c, f := log.counts(); c != 1 || f != 1 || log.overlap {
		t.Fatalf("cancelled %d finished %d overlap %v", c, f, log.overlap)
	}
	if log.reasons[0] != runs.ReasonWatcher {
		t.Fatalf("superseded run cancelled as %q", log.reasons[0])
	}
	// Stopping cancels a run in progress too, and waits for it: while the
	// cancelled run winds down, stop has not returned.
	hold := make(chan struct{})
	log.mu.Lock()
	log.hold = hold
	log.mu.Unlock()
	ch <- "a"
	log.waitFor(t, "the third run under way", func(s, c, f int) bool { return s == 3 })
	stopped := make(chan error, 1)
	go func() { stopped <- stop() }()
	log.waitFor(t, "the third run cancelled", func(s, c, f int) bool { return c == 2 })
	select {
	case err := <-stopped:
		t.Fatalf("stop returned (%v) before the cancelled run did", err)
	default:
	}
	close(hold)
	if err := <-stopped; !errors.Is(err, context.Canceled) {
		t.Fatalf("stop: %v", err)
	}
	log.mu.Lock()
	active := log.active
	log.mu.Unlock()
	if s, c, f := log.counts(); s != 3 || c != 2 || f != 1 || log.overlap || active != 0 {
		t.Fatalf("after stop: started %d cancelled %d finished %d overlap %v active %d", s, c, f, log.overlap, active)
	}
}

// Saves that change nothing run nothing; a kick runs without a save.
func TestLoopRelevanceAndKick(t *testing.T) {
	ch := make(chan string)
	kick := make(chan struct{}, 1)
	var log runLog
	var asked atomic.Int32
	tr := newTracer()
	stop := serve(t, &Loop{Changes: ch, Debounce: debounce, Idle: time.Minute, Kick: kick, Run: log.runner(closed()), trace: tr.trace,
		Relevant: func(p []string) bool { asked.Add(1); return p[0] == "code" }})
	ch <- "bin/solve"
	m := tr.waitSaved(t, 0, "bin/solve")
	if s, _, _ := log.counts(); s != 0 || asked.Load() != 1 {
		t.Fatalf("an irrelevant save ran (%d runs, %d asks)", s, asked.Load())
	}
	kick <- struct{}{}
	tr.waitKicked(t, m)
	stop() // awaits every run: nothing more can start
	if s, _, _ := log.counts(); s != 1 {
		t.Fatalf("a kick gave %d runs", s)
	}
}

// Without saves the loop ends by itself, after the run in progress.
func TestLoopStopsWhenIdle(t *testing.T) {
	ch := make(chan string)
	kick := make(chan struct{}, 1)
	kick <- struct{}{}
	var log runLog
	gate := make(chan struct{})
	time.AfterFunc(300*time.Millisecond, func() { close(gate) }) // the run outlasts Idle
	start := time.Now()
	err := (&Loop{Changes: ch, Debounce: debounce, Idle: 150 * time.Millisecond, Kick: kick, Run: log.runner(gate)}).Serve(context.Background())
	if !errors.Is(err, ErrIdle) {
		t.Fatalf("err %v", err)
	}
	if _, c, f := log.counts(); f != 1 || c != 0 || time.Since(start) < 300*time.Millisecond {
		t.Fatalf("the last run was not awaited: finished %d cancelled %d after %s", f, c, time.Since(start))
	}
	// A save resets the idle time: three saves 100 ms apart keep a loop
	// with 300 ms of Idle alive for 600 ms at least; without the reset it
	// would end after 300.
	go func() {
		for i := 0; i < 3; i++ {
			time.Sleep(100 * time.Millisecond) // deliberate: the gaps between saves
			ch <- "a"
		}
	}()
	start = time.Now()
	err = (&Loop{Changes: ch, Debounce: debounce, Idle: 300 * time.Millisecond, Run: log.runner(closed())}).Serve(context.Background())
	if !errors.Is(err, ErrIdle) || time.Since(start) < 600*time.Millisecond {
		t.Fatalf("idle after %s (%v): saves did not keep it alive", time.Since(start), err)
	}
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// until reads changes from ch until each of want was reported (at most
// wait) and returns every path read.
func until(t *testing.T, ch <-chan string, want ...string) map[string]bool {
	t.Helper()
	got := map[string]bool{}
	deadline := time.After(wait)
	for {
		missing := slices.DeleteFunc(slices.Clone(want), func(p string) bool { return got[p] })
		if len(missing) == 0 {
			return got
		}
		select {
		case p, ok := <-ch:
			if !ok {
				t.Fatalf("the watch ended before reporting %v (got %v)", missing, got)
			}
			got[p] = true
		case <-deadline:
			t.Fatalf("not reported in %s: %v (got %v)", wait, missing, got)
		}
	}
}

// drain reads ch until every change made before it was reported, and
// returns what was: like tracer.sync, it saves two marker files in dir,
// one after the other, each once the one before was reported.
func drain(t *testing.T, ch <-chan string, root, dir string) map[string]bool {
	t.Helper()
	got := map[string]bool{}
	for i := 0; i < 2; i++ {
		rel := marker(dir)
		writeFile(t, root, rel, "drain")
		for p := range until(t, ch, rel) {
			if !strings.HasPrefix(path.Base(p), ".marker-") {
				got[p] = true
			}
		}
	}
	return got
}

var markers atomic.Int64

// marker is a new editor file's path in dir (noise: never relevant), a
// name no other marker had.
func marker(dir string) string {
	return path.Join(dir, fmt.Sprintf(".marker-%d.swp", markers.Add(1)))
}

// Both ways of noticing saves see the day's files (also in a directory
// created later) and the root's named files, and nothing else in the root.
func TestNotify(t *testing.T) {
	for _, poll := range watchModes() {
		name := map[bool]string{true: "polling", false: "inotify"}[poll]
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, root, "aoc.toml", "a")
			writeFile(t, root, "d03/main.go", "a")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ch, how, err := Notify(ctx, Spec{Root: root, Dirs: []string{"d03"}, Files: []string{"aoc.toml", "go.mod"}}, 20*time.Millisecond, poll)
			if err != nil || how != name {
				t.Fatalf("%s %v", how, err)
			}
			writeFile(t, root, "d03/main.go", "bb")
			writeFile(t, root, "aoc.toml", "bb")
			writeFile(t, root, "bin/solve", "x")
			writeFile(t, root, "README.md", "x")
			writeFile(t, root, "d03/fast/main.go", "x")
			got := until(t, ch, "d03/main.go", "aoc.toml", "d03/fast/main.go")
			for p := range drain(t, ch, root, "d03") {
				got[p] = true
			}
			for _, not := range []string{"bin/solve", "README.md"} {
				if got[not] {
					t.Errorf("reported %s", not)
				}
			}
			writeFile(t, root, "d03/fast/main.go", "changed")
			until(t, ch, "d03/fast/main.go") // a file in a new directory
			drain(t, ch, root, "d03")
			os.Remove(filepath.Join(root, "d03", "main.go"))
			until(t, ch, "d03/main.go") // a removed file
			cancel()
			for range ch {
			}
		})
	}
}

// A session runs once at start, then on each save that changes the code:
// not for the same bytes saved again, not for editor files; new settings
// run once; it stops when the last holder lets go.
func TestSession(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"true\"\n")
	writeFile(t, root, "d03/main.go", "package main\n")
	var mu sync.Mutex
	var seen []Settings
	cycle := func(ctx context.Context, set Settings, state func(string)) (Result, bool) {
		state(StateSamples)
		mu.Lock()
		seen = append(seen, set)
		mu.Unlock()
		return Result{Samples: 1, Passed: 1, Input: &RunResult{Verdict: "unverified", Answer: "42"}}, true
	}
	tr := newTracer()
	s, err := Start(context.Background(), Settings{Year: 2026, Day: 3, Part: 1, Repo: root}, cycle,
		Options{Debounce: debounce, Idle: time.Minute, Poll: 20 * time.Millisecond, trace: tr.trace})
	if err != nil {
		t.Fatal(err)
	}
	events, unsub := s.Subscribe()
	defer unsub()
	detach := s.Attach()
	runs := func() int { mu.Lock(); defer mu.Unlock(); return len(seen) }
	want := func(n int, what string) {
		t.Helper()
		if got := runs(); got != n {
			t.Fatalf("%s: %d runs, want %d", what, got, n)
		}
	}
	m := tr.waitKicked(t, 0)
	want(1, "turned on")
	writeFile(t, root, "d03/main.go", "package main // edited\n")
	m = tr.waitSaved(t, m, "d03/main.go")
	want(2, "an edit")
	writeFile(t, root, "d03/main.go", "package main // edited\n") // the same bytes
	writeFile(t, root, "d03/.main.go.swp", "x")
	m = tr.waitSaved(t, m, "d03/main.go", "d03/.main.go.swp")
	want(2, "the same bytes, an editor file")
	if !s.Update(Settings{Part: 2, SamplesOnly: true}) || s.Update(Settings{Part: 2, SamplesOnly: true, Solution: "main"}) {
		t.Fatal("Update: a change must report true, the same settings false")
	}
	m = tr.waitKicked(t, m)
	want(3, "new settings")
	mu.Lock()
	last := seen[2]
	mu.Unlock()
	if last.Part != 2 || !last.SamplesOnly || last.Year != 2026 || last.Day != 3 {
		t.Fatalf("settings %+v", last)
	}
	// The mode is a setting like the others ("" and auto are the same).
	if s.Update(Settings{Part: 2, SamplesOnly: true, Mode: "auto"}) || !s.Update(Settings{Part: 2, SamplesOnly: true, Mode: "draw"}) {
		t.Fatal("Update: auto is no change, draw is")
	}
	tr.waitKicked(t, m)
	want(4, "a new mode")
	if mu.Lock(); seen[3].Mode != "draw" {
		t.Fatalf("mode %+v", seen[3])
	}
	mu.Unlock()
	st := s.Status()
	if st.Mode != "draw" || st.Runs != 4 || st.Last == nil || st.Last.Input.Answer != "42" || st.State != StateIdle || st.Clients != 1 || st.LastSave == nil {
		t.Fatalf("status %+v", st)
	}
	var results int
	for len(events) > 0 {
		if ev := <-events; ev.Result != nil {
			results++
		}
	}
	if results != 4 {
		t.Fatalf("%d result events", results)
	}
	s.SetDashboard(true)
	detach()
	// Letting go decides at once whether to stop (stopIfUnheld): nothing
	// to wait for.
	s.mu.Lock()
	by := s.stoppedBy
	s.mu.Unlock()
	if by != "" {
		t.Fatalf("stopped (%q) while the dashboard holds it", by)
	}
	s.SetDashboard(false)
	select {
	case <-s.Done():
	case <-time.After(wait):
		t.Fatal("not stopped after the last holder let go")
	}
	if s.Stopped() != "turned off" {
		t.Fatalf("stopped: %q", s.Stopped())
	}
	if _, err := Start(context.Background(), Settings{Day: 4, Part: 1, Repo: root}, cycle, Options{}); !errors.Is(err, ErrNoCode) {
		t.Fatalf("a day without code: %v", err)
	}
}

// A session runs only code that differs from its baseline: not when turned
// on with the template untouched, not on a save of code a command already
// ran, not on undoing edits back to the template; it does on a real change
// and on new settings whose baseline differs. The status says why it is idle.
func TestSessionBaseline(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "aoc.toml", "schema = 1\nexecutor = \"go\"\nrun = \"true\"\n")
	writeFile(t, root, "d03/main.go", "package main // template\n")
	hash := func() string { return repofiles.DayHash(root, 3) }
	template := hash()

	var mu sync.Mutex
	base := map[int]Baseline{1: {Code: template, Template: true}, 2: {Code: template, Template: true}}
	var ran []Settings
	cycle := func(ctx context.Context, set Settings, state func(string)) (Result, bool) {
		mu.Lock()
		defer mu.Unlock()
		ran = append(ran, set)
		if set.Part == 1 { // recorded as run #N; part 2's runs record nothing
			base[1] = Baseline{Code: hash(), Run: len(ran)}
		}
		return Result{Samples: 1, Passed: 1}, true
	}
	commandRan := false
	baseline := func(set Settings) Baseline {
		mu.Lock()
		defer mu.Unlock()
		if commandRan {
			return Baseline{Code: hash(), Run: 7}
		}
		return base[set.Part]
	}
	// A longer debounce: undoing the edits (a remove and a write) must be
	// one batch on a loaded machine, or the remove alone would run.
	tr := newTracer()
	s, err := Start(context.Background(), Settings{Year: 2026, Day: 3, Part: 1, Repo: root}, cycle,
		Options{Debounce: 250 * time.Millisecond, Idle: time.Minute, Poll: 20 * time.Millisecond, Baseline: baseline, trace: tr.trace})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	runs := func() int { mu.Lock(); defer mu.Unlock(); return len(ran) }
	settled := func(n int, why *Baseline) {
		t.Helper()
		if st := s.Status(); runs() != n || (why == nil) != (st.Unchanged == nil) || (why != nil && *st.Unchanged != *why) {
			t.Fatalf("%d runs, unchanged %+v; want %d, %+v", runs(), st.Unchanged, n, why)
		}
	}

	// Turned on right after scaffolding: nothing to run.
	m := tr.waitKicked(t, 0)
	settled(0, &Baseline{Code: template, Template: true})
	// A real change runs, and becomes the baseline (run #1).
	writeFile(t, root, "d03/main.go", "package main // edited\n")
	m = tr.waitSaved(t, m, "d03/main.go")
	settled(1, nil)
	// A command already ran the code being saved (run #7, say an `aoc run`
	// between the edit and the watcher's turn): the save runs nothing.
	mu.Lock()
	commandRan = true
	mu.Unlock()
	writeFile(t, root, "d03/helper.go", "package main\n")
	m = tr.waitSaved(t, m, "d03/helper.go")
	settled(1, &Baseline{Code: hash(), Run: 7})
	mu.Lock()
	commandRan = false
	base[1] = Baseline{Code: hash(), Run: 7}
	mu.Unlock()

	// Part 2 has no runs: its baseline is the template, which the code is
	// not, so switching to it runs; undoing the edits back to the template
	// then runs nothing.
	s.Update(Settings{Part: 2})
	m = tr.waitKicked(t, m)
	settled(2, nil)
	os.Remove(filepath.Join(root, "d03", "helper.go"))
	writeFile(t, root, "d03/main.go", "package main // template\n")
	tr.waitSaved(t, m, "d03/helper.go", "d03/main.go")
	settled(2, &Baseline{Code: template, Template: true})
}
