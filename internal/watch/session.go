package watch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// Defaults.
const (
	DefaultDebounce = 300 * time.Millisecond
	DefaultIdle     = 30 * time.Minute
	DefaultPoll     = 500 * time.Millisecond
)

// Settings say what a watcher runs. One watcher serves one repo and day;
// part, solution, samples-only and mode can change while it runs.
type Settings struct {
	Year        int    `json:"year"`
	Day         int    `json:"day"`
	Part        int    `json:"part"`
	Solution    string `json:"solution,omitempty"` // "" or "main": the main solution
	SamplesOnly bool   `json:"samples_only,omitempty"`
	Repo        string `json:"repo"`
	// Mode is the run mode choice (contract.Modes; "" is auto), the
	// dashboard's switch or aoc run -watch -mode.
	Mode string `json:"mode,omitempty"`
}

// Result is one finished run after a save: the samples, then (unless a
// confirmed sample failed or samples-only is on) the personal input.
type Result struct {
	At   time.Time `json:"at"`
	Part int       `json:"part"`
	Code string    `json:"code,omitempty"` // repofiles hash of the code it ran
	// Samples counts the part's samples that ran; Passed the correct ones.
	Samples int `json:"samples"`
	Passed  int `json:"passed"`
	// Blocked: a confirmed sample failed, so the input did not run.
	Blocked bool `json:"blocked,omitempty"`
	// SampleNote describes the first failing sample ("sample 2: got 7, want 5").
	SampleNote string     `json:"sample_note,omitempty"`
	Input      *RunResult `json:"input,omitempty"`
	// Error is set when nothing could run (no contract, no input fetched).
	Error string `json:"error,omitempty"`
}

// RunResult is the personal input's run.
type RunResult struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"`
	Answer  string `json:"answer,omitempty"`
	Reason  string `json:"reason,omitempty"`
	WallNS  *int64 `json:"wall_ns,omitempty"`
	SolveNS *int64 `json:"solve_ns,omitempty"` // the timing harness's solve time, when it measured one
}

// States of a watcher.
const (
	StateIdle    = "idle"    // waiting for a save
	StateQueued  = "queued"  // a save came in; waiting for a command to finish
	StateSamples = "samples" // running (building and) the samples
	StateInput   = "input"   // running the personal input
)

// Status is a watcher as clients see it.
type Status struct {
	Settings
	State    string     `json:"state"`
	Started  time.Time  `json:"started"`
	LastSave *time.Time `json:"last_save,omitempty"`
	Runs     int        `json:"runs"` // finished runs since it started
	Last     *Result    `json:"last,omitempty"`
	// Dashboard: the dashboard turned it on (it then outlives CLI clients);
	// Clients: `aoc run -watch` processes attached.
	Dashboard bool   `json:"dashboard"`
	Clients   int    `json:"clients"`
	How       string `json:"how"` // inotify | polling
	IdleNS    int64  `json:"idle_ns"`
	// Unchanged: the last save (or turning watch on) ran nothing, because
	// the code is what it was last checked against. Cleared by a run.
	Unchanged *Baseline `json:"unchanged,omitempty"`
}

// Baseline is what the code was last checked against: the code hash of the
// day and part's latest run (Run is its #N in the day's run list), or, with
// no runs yet, of the untouched template (Template). Code "" is no baseline:
// the code always runs.
type Baseline struct {
	Code     string `json:"code"`
	Run      int    `json:"run,omitempty"`
	Template bool   `json:"template,omitempty"`
}

// Turn waits until a watch run may start and returns the context it runs
// with (the daemon's commands that run code take precedence and cancel it);
// release ends the turn.
type Turn func(ctx context.Context, state func(string)) (run context.Context, release func(), err error)

// Event is what subscribers receive: a status change, a finished run
// (with the status after it), or the end of the watcher.
type Event struct {
	Status  *Status `json:"status,omitempty"`
	Result  *Result `json:"result,omitempty"`
	Stopped string  `json:"stopped,omitempty"`
}

// Cycle runs once after a save with the settings at that moment; state
// reports progress (StateQueued, StateSamples, StateInput). Every call tells
// the subscribers, even with the state unchanged: a cycle repeats its state
// when it recorded a run, so a dashboard shows that run before the cycle
// ends (a slow second sample or input can take minutes). ok is false when
// ctx ended before a result: a cancelled run reports nothing.
type Cycle func(ctx context.Context, set Settings, state func(string)) (res Result, ok bool)

// Options tune a session (zero values: the defaults).
type Options struct {
	Debounce, Idle, Poll time.Duration
	ForcePoll            bool
	Now                  func() time.Time
	// Turn, if set, is waited for before each run (and before its baseline
	// is looked up, so a command that just ran counts).
	Turn Turn
	// Baseline, if set, is what the code must differ from for a run: equal
	// code runs nothing, whether watch was just turned on or a file saved.
	Baseline func(Settings) Baseline

	// trace, if set, is the session's Loop's trace (tests). Nil outside
	// tests.
	trace func(step)
}

// ErrNoCode means the day has no directory to watch yet.
var ErrNoCode = errors.New("no code for this day yet")

// Session is one running watcher.
type Session struct {
	cycle    Cycle
	now      func() time.Time
	root     string
	turn     Turn
	baseline func(Settings) Baseline

	mu        sync.Mutex
	set       Settings
	st        Status
	subs      map[chan Event]struct{}
	sums      map[string]string  // code files' content hashes at the last save
	c         *contract.Contract // the day's code: repofiles.DayScope
	day       int
	kick      chan struct{}
	stopOnce  sync.Once
	cancel    context.CancelCauseFunc
	done      chan struct{}
	stoppedBy string
}

// Watched is what a day's watcher looks at: the whole repo, except what
// the day's code hash leaves out (repofiles.WatchSkip: other days'
// directories, ignored build output; and hidden directories, such as .git
// and editor state). Which saves count is decided by the same hash's scope
// (repofiles.DayScope), so a save that changes the hash is a save the
// watcher sees: shared code anywhere outside other days' directories too.
func Watched(c *contract.Contract, day int) Spec {
	return Spec{Root: c.Dir, Dirs: []string{""}, Skip: repofiles.WatchSkip(c, day)}
}

// Start begins watching the settings' repo and day. It checks the code at
// once, then after each save, and runs cycle when the code differs from its
// baseline (Options.Baseline): turning watch on with code that was already
// run, or still the template, runs nothing until a real change. It ends when ctx ends, Stop is called, the last holder lets go, or
// after Idle without saves.
func Start(ctx context.Context, set Settings, cycle Cycle, o Options) (*Session, error) {
	c, err := contract.Find(set.Repo)
	if err != nil {
		return nil, err
	}
	spec := Watched(c, set.Day)
	if dd := c.DayDir(set.Day); !isDir(filepath.Join(c.Dir, filepath.FromSlash(dd))) {
		return nil, fmt.Errorf("%w: %s does not exist (aoc new %d)", ErrNoCode, dd, set.Day)
	}
	if o.Debounce <= 0 {
		o.Debounce = DefaultDebounce
	}
	if o.Idle <= 0 {
		o.Idle = DefaultIdle
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	set.Repo = c.Dir
	ctx, cancel := context.WithCancelCause(ctx)
	changes, how, err := Notify(ctx, spec, o.Poll, o.ForcePoll)
	if err != nil {
		cancel(nil)
		return nil, err
	}
	s := &Session{
		cycle: cycle, now: o.Now, root: c.Dir, turn: o.Turn, baseline: o.Baseline, set: set, subs: map[chan Event]struct{}{},
		kick: make(chan struct{}, 1), cancel: cancel, done: make(chan struct{}),
		c: c, day: set.Day,
	}
	s.st = Status{Settings: set, State: StateIdle, Started: o.Now().UTC(), How: how, IdleNS: int64(o.Idle)}
	s.sums = s.codeSums(nil)
	l := &Loop{Changes: changes, Debounce: o.Debounce, Idle: o.Idle, Relevant: s.relevant, Kick: s.kick, Run: s.run,
		Saved: func() {
			t := s.now().UTC()
			s.update(func(st *Status) { st.LastSave = &t })
		}, trace: o.trace}
	s.kick <- struct{}{}
	go func() {
		err := l.Serve(ctx)
		s.mu.Lock()
		reason := s.stoppedBy
		s.mu.Unlock()
		switch {
		case reason != "":
		case errors.Is(err, ErrIdle):
			reason = fmt.Sprintf("no saves for %s", o.Idle.Round(time.Second))
		case err != nil && !errors.Is(err, context.Canceled):
			reason = err.Error()
		default:
			reason = "stopped"
		}
		s.mu.Lock()
		s.stoppedBy = reason
		subs := s.subs
		s.subs = nil
		s.mu.Unlock()
		for ch := range subs {
			select {
			case ch <- Event{Stopped: reason}:
			default:
			}
			close(ch)
		}
		cancel(nil)
		close(s.done)
	}()
	return s, nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// codeSums hashes the day's code files (all of them when only is nil): the
// files its code hash covers (repofiles.DayScope), so the watcher and the
// hash agree on what the day's code is.
func (s *Session) codeSums(only map[string]bool) map[string]string {
	files, _ := repofiles.List(s.root)
	out := map[string]string{}
	for _, f := range repofiles.DayScope(s.c, s.day, files) {
		if only == nil || only[f] {
			if sum := repofiles.FileSum(filepath.Join(s.root, filepath.FromSlash(f))); sum != "" {
				out[f] = sum
			}
		}
	}
	return out
}

// Noise is a file name editors and tools write next to code: never a save
// of the code itself, even in a repo whose .gitignore misses it.
func Noise(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasSuffix(name, "~") || name == "4913" ||
		strings.HasPrefix(name, "#") || strings.HasSuffix(name, ".swp") || strings.HasSuffix(name, ".tmp")
}

// relevant reports whether a batch of saves changed the code: a code file
// (what a VM would get) whose content differs from the last save, appeared
// or went away. A save that wrote the same bytes, a touched file, build
// output and editor files are not changes, which also keeps a run's own
// writes from starting another run.
func (s *Session) relevant(paths []string) bool {
	full := false // the kernel lost events: compare everything
	var only map[string]bool
	for _, p := range paths {
		switch {
		case p == Overflow:
			full = true
		case !Noise(path.Base(p)):
			if only == nil {
				only = map[string]bool{}
			}
			only[p] = true
		}
	}
	if full {
		only = nil
	} else if only == nil {
		return false
	}
	cur := s.codeSums(only)
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	check := func(p string) {
		sum, now := cur[p]
		old, had := s.sums[p]
		switch {
		case now && (!had || old != sum):
			s.sums[p] = sum
			changed = true
		case !now && had:
			delete(s.sums, p)
			changed = true
		}
	}
	for p := range only {
		check(p)
	}
	if full {
		for p := range s.sums {
			check(p)
		}
		for p := range cur {
			check(p)
		}
	}
	return changed
}

// run is one cycle with the current settings, unless the code is what it
// was last checked against. ctx is the loop's (a newer save, or the end);
// the cycle runs with the turn's, which a command may also cancel.
func (s *Session) run(ctx context.Context) {
	s.mu.Lock()
	set := s.set
	s.mu.Unlock()
	state := func(state string) {
		if ctx.Err() == nil {
			s.update(func(st *Status) { st.State = state })
		}
	}
	rctx := ctx
	if s.turn != nil {
		tctx, release, err := s.turn(ctx, state)
		if err != nil {
			state(StateIdle)
			return
		}
		defer release()
		rctx = tctx
	}
	if b, same := s.unchanged(set); same {
		if ctx.Err() == nil {
			s.update(func(st *Status) { st.State, st.Unchanged = StateIdle, &b })
		}
		return
	}
	s.update(func(st *Status) { st.Unchanged = nil })
	res, ok := s.cycle(rctx, set, state)
	if !ok {
		state(StateIdle)
		return
	}
	if res.At.IsZero() {
		res.At = s.now().UTC()
	}
	if res.Part == 0 {
		res.Part = set.Part
	}
	s.mu.Lock()
	s.st.State = StateIdle
	s.st.Runs++
	r := res
	s.st.Last = &r
	st := s.st
	s.publishLocked(Event{Status: &st, Result: &r})
	s.mu.Unlock()
}

// unchanged looks up the baseline and reports whether the code is still it.
func (s *Session) unchanged(set Settings) (Baseline, bool) {
	if s.baseline == nil {
		return Baseline{}, false
	}
	b := s.baseline(set)
	return b, b.Code != "" && repofiles.DayHash(s.root, set.Day) == b.Code
}

// update changes the status and tells subscribers.
func (s *Session) update(f func(*Status)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.st)
	st := s.st
	s.publishLocked(Event{Status: &st})
}

func (s *Session) publishLocked(ev Event) {
	for ch := range s.subs {
		select {
		case ch <- ev:
		default: // a slow subscriber misses a status; results are rare enough
		}
	}
}

// Subscribe returns events from now on; the channel closes when the
// watcher ends (after an Event with Stopped). cancel unsubscribes.
func (s *Session) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 32)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subs == nil { // already ended
		ch <- Event{Stopped: s.stoppedBy}
		close(ch)
		return ch, func() {}
	}
	s.subs[ch] = struct{}{}
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.subs[ch]; ok {
			delete(s.subs, ch)
			close(ch)
		}
	}
}

// Status is the watcher's state now.
func (s *Session) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

// Update changes part, solution, samples-only or mode; a change checks the code
// at once against the new settings' baseline (the result on screen should
// match the settings). It reports whether
// anything changed.
func (s *Session) Update(set Settings) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if set.Part == s.set.Part && solution(set.Solution) == solution(s.set.Solution) && set.SamplesOnly == s.set.SamplesOnly &&
		mode(set.Mode) == mode(s.set.Mode) {
		return false
	}
	s.set.Part, s.set.Solution, s.set.SamplesOnly, s.set.Mode = set.Part, set.Solution, set.SamplesOnly, set.Mode
	s.st.Settings = s.set
	st := s.st
	s.publishLocked(Event{Status: &st})
	select {
	case s.kick <- struct{}{}:
	default:
	}
	return true
}

func mode(m string) string {
	if m == "" {
		return contract.ModeAuto
	}
	return m
}

func solution(s string) string {
	if s == contract.Main {
		return ""
	}
	return s
}

// SetDashboard records whether the dashboard holds the watcher. Turning it
// off with no CLI attached stops the watcher.
func (s *Session) SetDashboard(on bool) {
	s.update(func(st *Status) { st.Dashboard = on })
	if !on {
		s.stopIfUnheld("turned off")
	}
}

// Attach registers a CLI client; detach lets go, and the watcher stops when
// nothing holds it any more (neither the dashboard nor another client).
func (s *Session) Attach() (detach func()) {
	s.update(func(st *Status) { st.Clients++ })
	var once sync.Once
	return func() {
		once.Do(func() {
			s.update(func(st *Status) { st.Clients-- })
			s.stopIfUnheld("the last client detached")
		})
	}
}

func (s *Session) stopIfUnheld(why string) {
	s.mu.Lock()
	unheld := !s.st.Dashboard && s.st.Clients <= 0
	s.mu.Unlock()
	if unheld {
		s.StopWith(why)
	}
}

// Stop ends the watcher (a run in progress is cancelled: recorded as
// cancelled by the watcher).
func (s *Session) Stop() { s.StopWith("stopped") }

// StopWith ends the watcher, saying why to its subscribers.
func (s *Session) StopWith(why string) {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		if s.stoppedBy == "" {
			s.stoppedBy = why
		}
		s.mu.Unlock()
		s.cancel(runs.CancelledBy(runs.ReasonWatcher))
	})
}

// Done is closed once the watcher has ended.
func (s *Session) Done() <-chan struct{} { return s.done }

// Stopped says why the watcher ended ("" while it runs).
func (s *Session) Stopped() string {
	select {
	case <-s.done:
	default:
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stoppedBy
}
