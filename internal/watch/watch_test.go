package watch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
	settle   = 250 * time.Millisecond // comfortably past a debounce
)

type runLog struct {
	mu        sync.Mutex
	started   int
	cancelled int
	finished  int
	overlap   bool
	active    int
	reasons   []string // why each cancelled run was cancelled (runs.CancelOf)
}

// runner returns a Run that takes d unless cancelled, recording overlaps.
func (l *runLog) runner(d time.Duration) func(ctx context.Context) {
	return func(ctx context.Context) {
		l.mu.Lock()
		l.started++
		l.active++
		if l.active > 1 {
			l.overlap = true
		}
		l.mu.Unlock()
		defer func() { l.mu.Lock(); l.active--; l.mu.Unlock() }()
		select {
		case <-ctx.Done():
			_, why := runs.CancelOf(ctx)
			l.mu.Lock()
			l.cancelled++
			l.reasons = append(l.reasons, why)
			l.mu.Unlock()
		case <-time.After(d):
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

func serve(t *testing.T, l *Loop) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- l.Serve(ctx) }()
	return func() error { cancel(); return <-errc }
}

// A burst of saves within the debounce is one run.
func TestLoopDebouncesABurst(t *testing.T) {
	ch := make(chan string)
	var log runLog
	stop := serve(t, &Loop{Changes: ch, Debounce: debounce, Idle: time.Minute, Run: log.runner(0)})
	for i := 0; i < 5; i++ {
		ch <- "d03/main.go"
		time.Sleep(debounce / 4)
	}
	time.Sleep(settle)
	if s, _, f := log.counts(); s != 1 || f != 1 {
		t.Fatalf("a burst of 5 saves gave %d runs (%d finished)", s, f)
	}
	ch <- "d03/main.go"
	time.Sleep(settle)
	if s, _, _ := log.counts(); s != 2 {
		t.Fatalf("a later save gave no run (%d)", s)
	}
	stop()
}

// A newer save cancels the run in progress; the next run starts after the
// cancelled one returned, so runs never overlap.
func TestLoopNewerSaveCancelsTheRunInProgress(t *testing.T) {
	ch := make(chan string)
	var log runLog
	stop := serve(t, &Loop{Changes: ch, Debounce: debounce, Idle: time.Minute, Run: log.runner(400 * time.Millisecond)})
	ch <- "a"
	time.Sleep(settle) // the first run is under way
	ch <- "a"
	time.Sleep(settle)
	if s, c, _ := log.counts(); s != 2 || c != 1 {
		t.Fatalf("started %d, cancelled %d; want 2 and 1", s, c)
	}
	time.Sleep(400 * time.Millisecond)
	if _, c, f := log.counts(); c != 1 || f != 1 || log.overlap {
		t.Fatalf("cancelled %d finished %d overlap %v", c, f, log.overlap)
	}
	if log.reasons[0] != runs.ReasonWatcher {
		t.Fatalf("superseded run cancelled as %q", log.reasons[0])
	}
	// Stopping cancels a run in progress too, and waits for it.
	ch <- "a"
	time.Sleep(settle)
	if err := stop(); !errors.Is(err, context.Canceled) {
		t.Fatalf("stop: %v", err)
	}
	if s, c, f := log.counts(); s != 3 || c != 2 || f != 1 {
		t.Fatalf("after stop: started %d cancelled %d finished %d", s, c, f)
	}
}

// Saves that change nothing run nothing; a kick runs without a save.
func TestLoopRelevanceAndKick(t *testing.T) {
	ch := make(chan string)
	kick := make(chan struct{}, 1)
	var log runLog
	var asked atomic.Int32
	stop := serve(t, &Loop{Changes: ch, Debounce: debounce, Idle: time.Minute, Kick: kick, Run: log.runner(0),
		Relevant: func(p []string) bool { asked.Add(1); return p[0] == "code" }})
	ch <- "bin/solve"
	time.Sleep(settle)
	if s, _, _ := log.counts(); s != 0 || asked.Load() != 1 {
		t.Fatalf("an irrelevant save ran (%d runs, %d asks)", s, asked.Load())
	}
	kick <- struct{}{}
	time.Sleep(settle)
	if s, _, _ := log.counts(); s != 1 {
		t.Fatalf("a kick gave %d runs", s)
	}
	stop()
}

// Without saves the loop ends by itself, after the run in progress.
func TestLoopStopsWhenIdle(t *testing.T) {
	ch := make(chan string)
	kick := make(chan struct{}, 1)
	kick <- struct{}{}
	var log runLog
	start := time.Now()
	err := (&Loop{Changes: ch, Debounce: debounce, Idle: 150 * time.Millisecond, Kick: kick, Run: log.runner(300 * time.Millisecond)}).Serve(context.Background())
	if !errors.Is(err, ErrIdle) {
		t.Fatalf("err %v", err)
	}
	if _, c, f := log.counts(); f != 1 || c != 0 || time.Since(start) < 300*time.Millisecond {
		t.Fatalf("the last run was not awaited: finished %d cancelled %d after %s", f, c, time.Since(start))
	}
	// A save resets the idle time.
	go func() {
		for i := 0; i < 3; i++ {
			time.Sleep(100 * time.Millisecond)
			ch <- "a"
		}
	}()
	start = time.Now()
	err = (&Loop{Changes: ch, Debounce: debounce, Idle: 150 * time.Millisecond, Run: log.runner(0)}).Serve(context.Background())
	if !errors.Is(err, ErrIdle) || time.Since(start) < 400*time.Millisecond {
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

// collect gathers paths for a while.
func collect(ch <-chan string, d time.Duration) map[string]bool {
	got := map[string]bool{}
	end := time.After(d)
	for {
		select {
		case p, ok := <-ch:
			if !ok {
				return got
			}
			got[p] = true
		case <-end:
			return got
		}
	}
}

// Both ways of noticing saves see the day's files (also in a directory
// created later) and the root's named files, and nothing else in the root.
func TestNotify(t *testing.T) {
	modes := []bool{true}
	if runtime.GOOS == "linux" {
		modes = append(modes, false)
	}
	for _, poll := range modes {
		name := "inotify"
		if poll {
			name = "polling"
		}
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
			time.Sleep(50 * time.Millisecond) // polling: the first snapshot is taken
			writeFile(t, root, "d03/main.go", "bb")
			writeFile(t, root, "aoc.toml", "bb")
			writeFile(t, root, "bin/solve", "x")
			writeFile(t, root, "README.md", "x")
			writeFile(t, root, "d03/fast/main.go", "x")
			got := collect(ch, 300*time.Millisecond)
			for _, want := range []string{"d03/main.go", "aoc.toml", "d03/fast/main.go"} {
				if !got[want] {
					t.Errorf("missed %s (got %v)", want, got)
				}
			}
			for _, not := range []string{"bin/solve", "README.md"} {
				if got[not] {
					t.Errorf("reported %s", not)
				}
			}
			writeFile(t, root, "d03/fast/main.go", "changed")
			if got := collect(ch, 300*time.Millisecond); !got["d03/fast/main.go"] {
				t.Errorf("a file in a new directory: %v", got)
			}
			os.Remove(filepath.Join(root, "d03", "main.go"))
			if got := collect(ch, 300*time.Millisecond); !got["d03/main.go"] {
				t.Errorf("a removed file: %v", got)
			}
			cancel()
			if _, ok := <-ch; ok {
				for range ch {
				}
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
	s, err := Start(context.Background(), Settings{Year: 2026, Day: 3, Part: 1, Repo: root}, cycle,
		Options{Debounce: debounce, Idle: time.Minute, Poll: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	events, unsub := s.Subscribe()
	defer unsub()
	detach := s.Attach()
	runs := func() int { mu.Lock(); defer mu.Unlock(); return len(seen) }
	waitRuns := func(n int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for runs() < n && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(settle) // and no more than n
		if got := runs(); got != n {
			t.Fatalf("%d runs, want %d", got, n)
		}
	}
	waitRuns(1)
	writeFile(t, root, "d03/main.go", "package main // edited\n")
	waitRuns(2)
	writeFile(t, root, "d03/main.go", "package main // edited\n") // the same bytes
	writeFile(t, root, "d03/.main.go.swp", "x")
	waitRuns(2)
	if !s.Update(Settings{Part: 2, SamplesOnly: true}) || s.Update(Settings{Part: 2, SamplesOnly: true, Solution: "main"}) {
		t.Fatal("Update: a change must report true, the same settings false")
	}
	waitRuns(3)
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
	waitRuns(4)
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
	select {
	case <-s.Done():
		t.Fatal("stopped while the dashboard holds it")
	case <-time.After(100 * time.Millisecond):
	}
	s.SetDashboard(false)
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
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
	s, err := Start(context.Background(), Settings{Year: 2026, Day: 3, Part: 1, Repo: root}, cycle,
		Options{Debounce: debounce, Idle: time.Minute, Poll: 20 * time.Millisecond, Baseline: baseline})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	runs := func() int { mu.Lock(); defer mu.Unlock(); return len(ran) }
	settled := func(n int, why *Baseline) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			st := s.Status()
			if runs() == n && (why == nil) == (st.Unchanged == nil) && (why == nil || *st.Unchanged == *why) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(settle) // and no more than n
		if st := s.Status(); runs() != n || (why == nil) != (st.Unchanged == nil) || (why != nil && *st.Unchanged != *why) {
			t.Fatalf("%d runs, unchanged %+v; want %d, %+v", runs(), st.Unchanged, n, why)
		}
	}

	// Turned on right after scaffolding: nothing to run.
	settled(0, &Baseline{Code: template, Template: true})
	// A real change runs, and becomes the baseline (run #1).
	writeFile(t, root, "d03/main.go", "package main // edited\n")
	settled(1, nil)
	// A command already ran the code being saved (run #7, say an `aoc run`
	// between the edit and the watcher's turn): the save runs nothing.
	mu.Lock()
	commandRan = true
	mu.Unlock()
	writeFile(t, root, "d03/helper.go", "package main\n")
	settled(1, &Baseline{Code: hash(), Run: 7})
	mu.Lock()
	commandRan = false
	base[1] = Baseline{Code: hash(), Run: 7}
	mu.Unlock()

	// Part 2 has no runs: its baseline is the template, which the code is
	// not, so switching to it runs; undoing the edits back to the template
	// then runs nothing.
	s.Update(Settings{Part: 2})
	settled(2, nil)
	os.Remove(filepath.Join(root, "d03", "helper.go"))
	writeFile(t, root, "d03/main.go", "package main // template\n")
	settled(2, &Baseline{Code: template, Template: true})
}
