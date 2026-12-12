package watch

import (
	"context"
	"errors"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// ErrIdle ends a loop that saw no save for its Idle time.
var ErrIdle = errors.New("no saves for a while")

// ErrClosed ends a loop whose change notifications stopped.
var ErrClosed = errors.New("the file watcher stopped")

// Loop turns saves into runs:
//   - saves within Debounce of each other are one save (an editor's
//     write-rename-chmod, a formatter run on save, "save all");
//   - a save that changes nothing (Relevant says no) runs nothing, so build
//     output or a touched file cannot start runs that start runs;
//   - a newer save cancels the run in progress, and the next run starts only
//     after the cancelled one has returned: runs never overlap;
//   - Idle without a relevant save (or a Kick) ends the loop with ErrIdle,
//     after the run in progress, if any, finished.
type Loop struct {
	Changes  <-chan string
	Debounce time.Duration
	Idle     time.Duration
	// Relevant reports whether a batch of changed paths changes the code
	// (nil: every batch does).
	Relevant func(paths []string) bool
	// Kick starts a run without a save (the first run, new settings).
	Kick <-chan struct{}
	// Run is one run; ctx ends when a newer save arrives or the loop stops.
	Run func(ctx context.Context)
	// Saved, if set, is called for each relevant save, before its run.
	Saved func()

	// trace, if set, is told each step of the loop as it finishes; tests
	// wait on it instead of sleeping. Nil outside tests.
	trace func(step)
}

// step is one finished step of a Loop, for its trace.
type step struct {
	kind stepKind
	// paths is the batch decided on (stepBatch); started whether it was
	// relevant and so started a run.
	paths   []string
	started bool
}

type stepKind int

const (
	// stepBatch: the debounce ended and a batch of saves was decided on.
	stepBatch stepKind = iota
	// stepKick: a kick started a run.
	stepKick
	// stepRunDone: a run returned, or was dropped because it was cancelled
	// before it began. Runs end in the order they started.
	stepRunDone
)

func (l *Loop) step(s step) {
	if l.trace != nil {
		l.trace(s)
	}
}

// Serve runs the loop until ctx ends (ctx.Err()), the notifications stop
// (ErrClosed) or the loop goes idle (ErrIdle). A run in progress is
// cancelled when ctx ends and awaited in every case.
func (l *Loop) Serve(ctx context.Context) error {
	debounce := time.NewTimer(time.Hour)
	debounce.Stop()
	idle := time.NewTimer(l.Idle)
	defer idle.Stop()
	defer debounce.Stop()

	// A run this loop cancels says why: the watcher (a newer save
	// supersedes it, or the loop ends); ctx's own cause comes first
	// (the daemon stopping).
	superseded := runs.CancelledBy(runs.ReasonWatcher)
	cancel := context.CancelCauseFunc(func(error) {})
	done := make(chan struct{})
	close(done)
	start := func() {
		cancel(superseded)
		prev := done
		rctx, c := context.WithCancelCause(ctx)
		cancel = c
		d := make(chan struct{})
		done = d
		go func() {
			defer close(d)
			<-prev // the cancelled run returns first: runs never overlap
			if rctx.Err() == nil {
				l.Run(rctx)
			}
			l.step(step{kind: stepRunDone})
		}()
	}
	stop := func(err error) error {
		cancel(superseded)
		<-done
		return err
	}

	var pending []string
	changes := l.Changes
	for {
		select {
		case <-ctx.Done():
			return stop(ctx.Err())
		case p, ok := <-changes:
			if !ok {
				return stop(ErrClosed)
			}
			pending = append(pending, p)
			debounce.Reset(l.Debounce) // Go 1.23 timers: no stale tick after a Reset
		case <-debounce.C:
			batch := pending
			pending = nil
			if l.Relevant != nil && !l.Relevant(batch) {
				l.step(step{kind: stepBatch, paths: batch})
				continue
			}
			if l.Saved != nil {
				l.Saved()
			}
			idle.Reset(l.Idle)
			start()
			l.step(step{kind: stepBatch, paths: batch, started: true})
		case <-l.Kick:
			idle.Reset(l.Idle)
			start()
			l.step(step{kind: stepKick})
		case <-idle.C:
			<-done // let the last run finish: its result is wanted
			return stop(ErrIdle)
		}
	}
}
