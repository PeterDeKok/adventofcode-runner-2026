package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/stale"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// benchRunner runs the benchmark worker in the background of aoc serve.
type benchRunner struct {
	mu      sync.Mutex
	running bool
	note    string   // e.g. another worker holds the queue
	log     []string // tail of the worker's log
	subs    map[chan string]bool

	// While the worker runs: how to stop it (stopBench), closed when it
	// has stopped, and its benchmark mode (to switch off if it does not).
	cancel context.CancelCauseFunc
	done   chan struct{}
	mode   bench.Mode
	// prog is where the running job is (nil: between jobs).
	prog *bench.Progress
	// events throttles the progress events.
	events throttle
}

// benchEventEvery is the least time between two progress events: a
// benchmark of fast code finishes a round every few milliseconds.
var benchEventEvery = 500 * time.Millisecond

// throttle calls fire at most once per every; a call inside that time is
// not lost but deferred to its end (the newest state always goes out).
type throttle struct {
	mu      sync.Mutex
	last    time.Time
	pending bool
	// after, if set, stands in for time.AfterFunc (tests: the trailing
	// call is theirs to make). Nil outside tests.
	after func(time.Duration, func())
}

func (t *throttle) do(every time.Duration, fire func()) {
	t.mu.Lock()
	now := time.Now()
	if wait := every - now.Sub(t.last); wait > 0 {
		if !t.pending {
			t.pending = true
			trailing := func() {
				t.mu.Lock()
				t.pending, t.last = false, time.Now()
				t.mu.Unlock()
				fire()
			}
			if t.after != nil {
				t.after(wait, trailing)
			} else {
				time.AfterFunc(wait, trailing)
			}
		}
		t.mu.Unlock()
		return
	}
	t.last = now
	t.mu.Unlock()
	fire()
}

// follow returns a channel with every log line from now on, and a function
// that stops it.
func (b *benchRunner) follow() (chan string, func()) {
	ch := make(chan string, 256)
	b.mu.Lock()
	if b.subs == nil {
		b.subs = map[chan string]bool{}
	}
	b.subs[ch] = true
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
}

const benchLogLines = 30

func (b *benchRunner) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, l := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		b.log = append(b.log, l)
		for ch := range b.subs {
			select {
			case ch <- l:
			default: // a slow follower misses lines, the worker never waits
			}
		}
	}
	if len(b.log) > benchLogLines {
		b.log = b.log[len(b.log)-benchLogLines:]
	}
	return len(p), nil
}

type benchView struct {
	Configured bool        `json:"configured"`
	Machine    string      `json:"machine"`
	GateOK     bool        `json:"gate_ok"`
	Gate       string      `json:"gate,omitempty"`
	VM         string      `json:"vm,omitempty"` // why VMs cannot run here
	Worker     bool        `json:"worker"`       // this server's worker is running
	Note       string      `json:"note,omitempty"`
	Log        []string    `json:"log"`
	Queued     []bench.Job `json:"queued"`
	Running    []bench.Job `json:"running"`
	Done       []bench.Job `json:"done"`
}

func (s *Server) benchView() benchView {
	a := s.App
	e := a.BenchEngine(nil)
	ok, why := e.Machine.Gate()
	v := benchView{Configured: a.Config.Profile.Team.Repo != "", Machine: e.MachineID, GateOK: ok, Gate: why,
		Log: []string{}, Queued: []bench.Job{}, Running: []bench.Job{}, Done: []bench.Job{}}
	if as, err := vm.LoadAssets(a.VMAssets()); err != nil {
		v.VM = "no VM assets (aoc vm build, or a release fetches them)"
	} else if as.Protocol != agent.Version {
		v.VM = "the VM images are for another aoc version: rebuild or fetch them"
	} else if note := s.imagesNote(); note != "" {
		v.VM = note
	}
	q := a.BenchQueue()
	v.Queued, _ = q.List(bench.Queued)
	v.Running, _ = q.List(bench.Running)
	v.Done, _ = q.List(bench.Done)
	if len(v.Done) > 10 {
		v.Done = v.Done[len(v.Done)-10:]
	}
	for _, l := range []*[]bench.Job{&v.Queued, &v.Running, &v.Done} {
		if *l == nil {
			*l = []bench.Job{}
		}
	}
	s.bench.mu.Lock()
	v.Worker, v.Note = s.bench.running, s.bench.note
	v.Log = append(v.Log, s.bench.log...)
	s.bench.mu.Unlock()
	return v
}

func (s *Server) handleBench(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.benchView()) }

type benchJobRequest struct {
	Members []string `json:"members"`
	Days    []int    `json:"days"`
	Force   bool     `json:"force"`
	// Mine benchmarks your own working tree (the profile's repo) instead.
	Mine     bool   `json:"mine,omitempty"`
	Part     int    `json:"part,omitempty"`     // with mine: 0 both
	Solution string `json:"solution,omitempty"` // with mine: "" main, "all"
	// Stale (with mine) re-benchmarks the year's stale parts (aoc bench
	// -stale): Older adds benchmarks of an older method, Commit leaves out
	// days with uncommitted own code (the commit dialog's offer), All
	// adds the left-out parts that are solved (aoc bench -stale -all, the
	// dialog's [a]).
	Stale  bool `json:"stale,omitempty"`
	Older  bool `json:"older,omitempty"`
	Commit bool `json:"commit,omitempty"`
	All    bool `json:"all,omitempty"`
}

// handleBenchStale is the stale re-bench the confirm shows (nothing is
// queued): ?older=1 adds benchmarks of an older method, ?commit=1 applies
// the commit-time exclusion.
func (s *Server) handleBenchStale(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	st, err := s.App.StaleBench(s.year(r), stale.Options{Older: q.Get("older") == "1", Commit: q.Get("commit") == "1"})
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, st)
}

// benchStatus is the day view's benchmark of your own code: the one queued
// or running for the day, else the last one when it failed or found
// nothing to measure (cached: the same code was measured already).
type benchStatus struct {
	Job   string `json:"job"`
	State string `json:"state"` // queued | running | failed | cached
	Part  int    `json:"part,omitempty"`
	// Solution is the job's solution ("" main, "all": every one).
	Solution string `json:"solution,omitempty"`
	// Queued: its place in line (1: next), and why it waits, when it went
	// back in the queue; Retry is the worker's next pass.
	Position int       `json:"position,omitempty"`
	Deferred string    `json:"deferred,omitempty"`
	Retry    time.Time `json:"retry,omitzero"`
	// Running: the phase, rounds done of total, and the median so far.
	Phase   string `json:"phase,omitempty"`
	Done    int    `json:"done,omitempty"`
	Total   int    `json:"total,omitempty"`
	SoFarNS int64  `json:"so_far_ns,omitempty"`
	// Failed: why, and when (also when a cached one finished).
	Error    string    `json:"error,omitempty"`
	Finished time.Time `json:"finished,omitzero"`
	// Cached: every entry had a result with the same key, so nothing was
	// measured; Reused is when the newest of those results was measured.
	Reused time.Time `json:"reused,omitzero"`
	// Queue is every queued job, in line (queued or running only): what
	// waits besides this one, this day's or not.
	Queue []queuedJob `json:"queue,omitempty"`
}

// queuedJob is a queued benchmark job as the day view lists it.
type queuedJob struct {
	Job      string `json:"job"`
	Position int    `json:"position"` // 1: next
	What     string `json:"what"`     // "2026 day 4 part 1"
	Day      bool   `json:"day"`      // a benchmark of this day's code
	Deferred string `json:"deferred,omitempty"`
}

// queueOf lists the queued jobs for the day view.
func queueOf(queued []bench.Job, year, day int) []queuedJob {
	var out []queuedJob
	for i, j := range queued {
		out = append(out, queuedJob{Job: j.ID, Position: i + 1, What: j.What(), Day: isMineFor(j, year, day), Deferred: j.Deferred})
	}
	return out
}

// failedBenchShown is how long a failed (or cached) benchmark stays in the
// day view (until then, or until the next one is queued).
const failedBenchShown = 24 * time.Hour

func isMineFor(j bench.Job, year, day int) bool {
	return j.Mine != nil && j.Year == year && len(j.Days) == 1 && j.Days[0] == day
}

// mineJobStatus is the status of the benchmark of your own code for a day
// (nil: none to show).
func (s *Server) mineJobStatus(year, day int) *benchStatus {
	q := s.App.BenchQueue()
	mk := func(j bench.Job, state string) *benchStatus {
		st := &benchStatus{Job: j.ID, State: state}
		if len(j.Mine.Parts) == 1 {
			st.Part = j.Mine.Parts[0]
		}
		if len(j.Mine.Solutions) == 1 {
			st.Solution = j.Mine.Solutions[0]
		}
		return st
	}
	running, _ := q.List(bench.Running)
	queued, _ := q.List(bench.Queued)
	for _, j := range running {
		if isMineFor(j, year, day) {
			st := mk(j, bench.Running)
			st.Queue = queueOf(queued, year, day)
			st.Phase = bench.PhaseStarting
			s.bench.mu.Lock()
			if p := s.bench.prog; p != nil && p.Job == j.ID {
				st.Phase, st.Done, st.Total, st.SoFarNS = p.Phase, p.Done, p.Total, p.SoFarNS
			}
			s.bench.mu.Unlock()
			return st
		}
	}
	for i, j := range queued {
		if isMineFor(j, year, day) {
			st := mk(j, bench.Queued)
			st.Position, st.Deferred = i+1, j.Deferred
			st.Queue = queueOf(queued, year, day)
			if j.Deferred != "" {
				for _, js := range s.sched.states() {
					if js.Name == "bench" && !js.Running {
						st.Retry = js.NextRun
					}
				}
			}
			return st
		}
	}
	done, _ := q.List(bench.Done)
	for i := len(done) - 1; i >= 0; i-- {
		j := done[i]
		if !isMineFor(j, year, day) {
			continue
		}
		if j.Error == "cancelled" || s.App.Clock.Now().Sub(j.Finished) > failedBenchShown {
			return nil
		}
		if j.Error == "" {
			// Nothing measured, because this code was measured already:
			// said, or the day view would show nothing at all.
			if sm := j.Summary; sm != nil && sm.Ran == 0 && sm.Cached > 0 {
				st := mk(j, "cached")
				st.Finished, st.Reused = j.Finished, sm.Reused
				if st.Reused.IsZero() {
					st.Reused = s.newestMine(year, day, st.Part, j.Started)
				}
				return st
			}
			return nil
		}
		st := mk(j, "failed")
		st.Error, st.Finished = j.Error, j.Finished
		return st
	}
	return nil
}

// newestMine is when the newest of your own results for the day (and part,
// when set) measured before a time was measured: what a cached job from
// before jobs recorded Summary.Reused reused. Zero: none.
func (s *Server) newestMine(year, day, part int, before time.Time) time.Time {
	rs, _ := bench.ReadLocal(s.App.DataDir(), year, day)
	var at time.Time
	for _, r := range rs {
		if (part == 0 || r.Part == part) && !r.At.After(before) && r.At.After(at) {
			at = r.At
		}
	}
	return at
}

// benchRequested is the answer to a benchmark request: the job that does
// it, its place (0: running), whether it was there already, and the note
// the dashboard shows ("queued (#2)", "already queued (#1)").
type benchRequested struct {
	bench.Job
	Position  int    `json:"position"`
	Duplicate bool   `json:"duplicate,omitempty"`
	Note      string `json:"note"`
}

// handleBenchJob queues a manual job (or finds the equal one queued or
// running) and starts the worker.
func (s *Server) handleBenchJob(w http.ResponseWriter, r *http.Request) {
	a := s.App
	var req benchJobRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	if !req.Mine && a.Config.Profile.Team.Repo == "" {
		apiError(w, http.StatusBadRequest, errors.New("no team configured"))
		return
	}
	if v := s.benchView(); v.VM != "" {
		apiError(w, http.StatusBadRequest, errors.New(v.VM))
		return
	}
	for _, d := range req.Days {
		if err := a.Calendar.Check(s.year(r), d); err != nil {
			apiError(w, http.StatusBadRequest, err)
			return
		}
	}
	j := bench.Job{Created: a.Clock.Now(), Trigger: bench.TriggerManual, Year: s.year(r),
		Members: req.Members, Days: req.Days, Force: req.Force}
	if req.Mine && req.Stale {
		st, err := a.StaleBench(j.Year, stale.Options{Older: req.Older, Commit: req.Commit, All: req.All})
		if err != nil {
			apiError(w, http.StatusBadRequest, err)
			return
		}
		if st.Count() == 0 {
			apiError(w, http.StatusBadRequest, errors.New(st.What()))
			return
		}
		if j, err = a.StaleJob(st); err != nil {
			apiError(w, http.StatusBadRequest, err)
			return
		}
	} else if req.Mine {
		if len(req.Days) != 1 || len(req.Members) > 0 || req.Part < 0 || req.Part > 2 {
			apiError(w, http.StatusBadRequest, errors.New("a benchmark of your code is for one day (and part 1, 2 or both)"))
			return
		}
		home, _ := os.UserHomeDir()
		dir, err := filepath.Abs(a.Config.RepoFor(j.Year, "", home))
		if err != nil {
			apiError(w, http.StatusBadRequest, err)
			return
		}
		j.Mine = &bench.Mine{Repo: dir}
		if req.Part > 0 {
			j.Mine.Parts = []int{req.Part}
		}
		if req.Solution != "" && req.Solution != "main" {
			j.Mine.Solutions = []string{req.Solution}
		}
	}
	got, err := a.BenchQueue().Request(j)
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	s.StartBenchWorker()
	s.events.publish(`{"kind":"bench","day":0}`)
	writeJSON(w, benchRequested{Job: got.Job, Position: got.Position, Duplicate: got.Duplicate, Note: got.Note()})
}

func (s *Server) handleBenchCancel(w http.ResponseWriter, r *http.Request) {
	if err := s.App.BenchQueue().Cancel(r.PathValue("id"), s.App.Clock.Now()); err != nil {
		apiError(w, http.StatusConflict, errors.New("only queued jobs can be cancelled here"))
		return
	}
	s.events.publish(`{"kind":"bench","day":0}`)
	writeJSON(w, map[string]bool{"cancelled": true})
}

// StartBenchWorker asks the daemon's scheduler to work the queue now.
// Outside a daemon (tests) there is no worker.
func (s *Server) StartBenchWorker() {
	if s.sched != nil && s.ctx != nil {
		s.sched.RunNow(s.ctx, "bench")
	}
}

// errDaemonRestart is why a restart interrupts the benchmark worker: the
// job's note in the queue says so.
var (
	errDaemonRestart = errors.New("daemon restart")
	errDaemonStop    = errors.New("daemon stop")
)

// workBench works the queue until it is empty (the scheduler's "bench" job:
// one run at a time). stopBench interrupts it.
func (s *Server) workBench(ctx context.Context) error {
	if queued, _ := s.App.BenchQueue().List(bench.Queued); len(queued) == 0 {
		return nil
	}
	// An image build changes the images under it and loads the machine:
	// the queue waits for the next round.
	if s.imagesBuilding() {
		s.bench.mu.Lock()
		s.bench.note = "waiting for the VM images being built"
		s.bench.mu.Unlock()
		return nil
	}
	// The VMs boot the guest agent of this aoc (one from before make
	// install has no solve times for the timing harness).
	if err := cli.SyncVMAgent(s.App); err != nil {
		s.App.Log.Warn("VM guest agent: refresh failed", "err", err)
	}
	ctx, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	e := s.newBenchEngine(&s.bench)
	// A job at a time holds the command slot; what waits goes between jobs.
	e.Turn, e.Waiting = s.benchTurn, s.slotWaiters
	s.bench.mu.Lock()
	s.bench.running, s.bench.note, s.bench.log = true, "", nil
	s.bench.cancel, s.bench.done, s.bench.mode, s.bench.prog = cancel, done, e.Mode, nil
	s.bench.mu.Unlock()
	defer func() {
		cancel(nil)
		s.bench.mu.Lock()
		s.bench.running, s.bench.cancel, s.bench.mode, s.bench.prog = false, nil, nil, nil
		s.bench.mu.Unlock()
		close(done) // after Work returned: benchmark mode is off again
		s.events.publish(`{"kind":"bench","day":0}`)
	}()
	e.OnProgress = func(p bench.Progress) {
		s.bench.mu.Lock()
		s.bench.prog = &p
		s.bench.mu.Unlock()
		if p.Phase == bench.PhaseStarting {
			s.events.publish(`{"kind":"bench","day":0}`) // queued -> running: never held back
			return
		}
		s.bench.events.do(benchEventEvery, func() { s.events.publish(`{"kind":"bench","day":0}`) })
	}
	err := e.Work(ctx, s.App.BenchQueue(), func(j bench.Job) {
		s.bench.mu.Lock()
		s.bench.prog = nil
		s.bench.mu.Unlock()
		// Your own benchmark done: the year's README table, when kept.
		if j.Mine != nil && j.Deferred == "" && s.App.Config.Profile.ReadmeStats {
			if _, err := s.App.UpdateReadme(j.Year); err != nil {
				fmt.Fprintf(&s.bench, "README stats: %v\n", err)
			}
		}
		s.events.publish(`{"kind":"bench","day":0}`)
	})
	if errors.Is(err, bench.ErrBusy) {
		s.bench.mu.Lock()
		s.bench.note = "another benchmark worker is running; it will pick the job up"
		s.bench.mu.Unlock()
		return nil
	}
	return err
}

// newBenchEngine is the engine the worker uses (tests substitute a
// machine and mode).
func (s *Server) newBenchEngine(log io.Writer) *bench.Engine {
	if s.benchEngine != nil {
		return s.benchEngine(log)
	}
	return s.App.BenchEngine(log)
}

// stopBench interrupts the benchmark worker, if it runs, and waits up to
// grace for it: its job goes back in the queue as if never started, and
// benchmark mode goes off. A worker that does not stop in time (a VM that
// does not answer) is left to the exec or exit that follows, and its job
// and benchmark mode are seen to here: the process holds the worker lock,
// so every running job is that worker's.
func (s *Server) stopBench(cause error, grace time.Duration) {
	s.bench.mu.Lock()
	cancel, done, mode := s.bench.cancel, s.bench.done, s.bench.mode
	s.bench.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel(cause)
	select {
	case <-done:
		return
	case <-s.App.Clock.After(grace):
	}
	fmt.Fprintf(&s.bench, "the benchmark worker did not stop within %s\n", grace)
	s.App.BenchQueue().Requeue("interrupted (" + cause.Error() + ")")
	if mode != nil {
		ctx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		if err := mode.Off(ctx); err != nil {
			fmt.Fprintf(&s.bench, "benchmark mode: %v\n", err)
		}
	}
}

// recoverBench puts back in the queue the jobs a previous daemon left
// running (it was killed, or restarted by an older version that did not
// stop its worker). It runs at start, before the worker can.
func (s *Server) recoverBench() []bench.Job {
	js, err := s.App.BenchQueue().Recover("interrupted (daemon restart)")
	if err != nil {
		return nil // a worker outside this daemon holds the queue: they are its
	}
	for _, j := range js {
		s.App.Log.Info("bench: job put back in the queue", "job", j.ID, "was", "running without a worker")
	}
	return js
}

// runningBench names the job the worker runs ("" none), e.g. "2015 day 1".
func (s *Server) runningBench() string {
	js, _ := s.App.BenchQueue().List(bench.Running)
	if len(js) == 0 {
		return ""
	}
	return js[0].Label()
}

// waitBench hands a queued job to the worker and relays the worker's log to
// w until that job is done (cli.DaemonBenchWait). The job carries on when
// the wait is cancelled.
func (s *Server) waitBench(ctx context.Context, id string, w io.Writer) (bench.Job, error) {
	lines, stop := s.bench.follow()
	defer stop()
	s.events.publish(`{"kind":"bench","day":0}`)
	s.StartBenchWorker()
	q := s.App.BenchQueue()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case l := <-lines:
			fmt.Fprintln(w, l)
		case <-tick.C:
			done, _ := q.List(bench.Done)
			for i := len(done) - 1; i >= 0; i-- {
				if done[i].ID == id {
					for { // what the worker wrote before finishing
						select {
						case l := <-lines:
							fmt.Fprintln(w, l)
							continue
						default:
						}
						break
					}
					return done[i], nil
				}
			}
		case <-ctx.Done():
			return bench.Job{}, fmt.Errorf("stopped waiting; the benchmark carries on (aoc bench jobs, or the dashboard)")
		}
	}
}
