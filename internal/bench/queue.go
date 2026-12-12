// Package bench is the benchmark job system (milestone 7): a queue of job
// files, and the engine that clones and pins teammates' code, runs it in VMs
// against every input with a proven answer, and pushes the results to the
// team's stats repo.
//
// Teammates' code runs only in VMs (security invariant 3). Results carry
// input hashes and timings, never inputs, answers or solution output
// (security invariant 4).
package bench

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// JobSchema is the current job file schema.
const JobSchema = 1

// Triggers.
const (
	TriggerManual = "manual" // aoc bench run, or the dashboard
	TriggerTimer  = "timer"  // the systemd timer
	TriggerCommit = "commit" // a member pushed new commits
)

// Job is one benchmark job: jobs/<state>/<id>.json, where the directory is
// its state (queued, running, done).
type Job struct {
	Schema  int       `json:"schema" doc:"format version"`
	ID      string    `json:"id" doc:"job id (sortable: creation time, then random)"`
	Created time.Time `json:"created" doc:"when it was queued"`
	Trigger string    `json:"trigger" doc:"manual | timer | commit"`
	Year    int       `json:"year" doc:"event year"`
	Members []string  `json:"members,omitempty" doc:"member handles (empty: every member)"`
	Days    []int     `json:"days,omitempty" doc:"days (empty: every unlocked day)"`
	Force   bool      `json:"force,omitempty" doc:"re-run entries that already have results"`
	NoPush  bool      `json:"no_push,omitempty" doc:"commit results to the local stats clone only"`
	Mine    *Mine     `json:"mine,omitempty" doc:"a benchmark of your own working tree instead of members' commits"`

	Started  time.Time `json:"started,omitzero" doc:"when a worker took it"`
	Finished time.Time `json:"finished,omitzero" doc:"when it ended"`
	Deferred string    `json:"deferred,omitempty" doc:"why it is waiting (e.g. the benchmark gate failed)"`
	Error    string    `json:"error,omitempty" doc:"why it failed"`
	Summary  *Summary  `json:"summary,omitempty" doc:"what it did"`
}

// Summary counts what a job did.
type Summary struct {
	Entries  int            `json:"entries" doc:"member × day × part × input entries in scope"`
	Cached   int            `json:"cached" doc:"entries skipped: a result with the same key exists"`
	Reused   time.Time      `json:"reused,omitzero" doc:"when the newest of the results the cached entries reuse was measured (your own benchmarks)"`
	Ran      int            `json:"ran" doc:"entries run"`
	Verdicts map[string]int `json:"verdicts,omitempty" doc:"verdict -> count, for entries run"`
	Skipped  []string       `json:"skipped,omitempty" doc:"members or days skipped, with the reason"`
	Commit   string         `json:"commit,omitempty" doc:"stats repo commit with the results"`
	Pushed   bool           `json:"pushed,omitempty" doc:"the commit was pushed"`
	Bench    string         `json:"bench,omitempty" doc:"canonical, or non-canonical: <failed gate checks>"`
	Broken   []string       `json:"broken,omitempty" doc:"parts a stale re-bench found failing after a shared-code change (\"d04 p2: build failed (exit 1) after a shared-code change\")"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "bench-job",
		Path:     "jobs/queued|running|done/<id>.json",
		Encoding: "JSON",
		Schema:   JobSchema,
		Doc:      "A benchmark job. Its directory is its state; a worker moves it queued -> running -> done. Every trigger (CLI, timer, new commits) creates the same kind of job.",
		Example:  Job{Summary: &Summary{}},
	})
}

// Job states (directories).
const (
	Queued  = "queued"
	Running = "running"
	Done    = "done"
)

// Queue is the job directory (<data>/jobs).
type Queue struct{ Root string }

func (q Queue) path(state, id string) string { return filepath.Join(q.Root, state, id+".json") }

// NewID returns a sortable job id: the time to the nanosecond, then
// random ("20261204T060000123456789Z-a1b2c3"), so jobs queued within one
// second keep their order. (Ids from before the nanoseconds end in "05Z-".)
func NewID(now time.Time) string {
	var b [3]byte
	rand.Read(b[:])
	now = now.UTC()
	return now.Format("20060102T150405") + fmt.Sprintf("%09d", now.Nanosecond()) + "Z-" + hex.EncodeToString(b[:])
}

// Add queues a job.
func (q Queue) Add(j Job) (Job, error) {
	if j.ID == "" {
		j.ID = NewID(j.Created)
	}
	j.Schema = JobSchema
	return j, q.write(Queued, j)
}

func (q Queue) write(state string, j Job) error {
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFileAtomic(q.path(state, j.ID), append(b, '\n'))
}

func (q Queue) read(state, id string) (Job, error) {
	var j Job
	b, err := os.ReadFile(q.path(state, id))
	if err != nil {
		return j, err
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return j, err
	}
	return j, store.CheckSchema(q.path(state, id), j.Schema, JobSchema)
}

// List returns the jobs in a state, oldest first.
func (q Queue) List(state string) ([]Job, error) {
	es, err := os.ReadDir(filepath.Join(q.Root, state))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Job
	for _, e := range es {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		j, err := q.read(state, id)
		if err != nil {
			continue // torn or newer: skipped
		}
		out = append(out, j)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out, nil
}

// Worker holds the queue's worker lock: one worker at a time.
type Worker struct {
	q    Queue
	lock *store.Lock
}

// ErrBusy means another worker is running.
var ErrBusy = errors.New("another benchmark worker is running")

// Lock takes the worker lock (non-blocking) and puts jobs a crashed worker
// left running back in the queue.
func (q Queue) Lock() (*Worker, error) {
	if err := os.MkdirAll(q.Root, 0o755); err != nil {
		return nil, err
	}
	l, err := store.TryLockFile(filepath.Join(q.Root, "worker.lock"))
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, ErrBusy
	}
	q.Requeue("requeued: its worker stopped")
	return &Worker{q: q, lock: l}, nil
}

// Requeue puts every running job back in the queue with the note, as if
// never started, and returns them. Only the holder of the worker lock may
// call it (Lock, Recover; or a daemon whose own worker did not stop).
func (q Queue) Requeue(why string) []Job {
	stale, _ := q.List(Running)
	var out []Job
	for _, j := range stale {
		j.Deferred, j.Started = why, time.Time{}
		if err := q.write(Queued, j); err == nil {
			os.Remove(q.path(Running, j.ID))
			out = append(out, j)
		}
	}
	return out
}

// Recover puts jobs that no live worker holds back in the queue with the
// note: a worker that holds the lock is alive, so with the lock free every
// running job is an orphan (its worker's process ended). It returns ErrBusy
// when a worker runs, and the jobs it put back.
func (q Queue) Recover(why string) ([]Job, error) {
	if err := os.MkdirAll(q.Root, 0o755); err != nil {
		return nil, err
	}
	l, err := store.TryLockFile(filepath.Join(q.Root, "worker.lock"))
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, ErrBusy
	}
	defer l.Unlock()
	return q.Requeue(why), nil
}

// Unlock releases the worker lock.
func (w *Worker) Unlock() { w.lock.Unlock() }

// Next takes the oldest queued job (skipping ids in skip) and moves it to
// running; ok is false when there is none.
func (w *Worker) Next(now time.Time, skip map[string]bool) (Job, bool, error) {
	js, err := w.q.List(Queued)
	if err != nil {
		return Job{}, false, err
	}
	for _, j := range js {
		if skip[j.ID] {
			continue
		}
		j.Started, j.Deferred = now.UTC(), ""
		if err := w.q.write(Running, j); err != nil {
			return j, false, err
		}
		if err := os.Remove(w.q.path(Queued, j.ID)); err != nil {
			return j, false, err
		}
		return j, true, nil
	}
	return Job{}, false, nil
}

// Finish moves a running job to done.
func (w *Worker) Finish(j Job, now time.Time) error {
	j.Finished = now.UTC()
	if err := w.q.write(Done, j); err != nil {
		return err
	}
	return os.Remove(w.q.path(Running, j.ID))
}

// Defer moves a running job back to the queue with the reason.
func (w *Worker) Defer(j Job, why string) error {
	j.Deferred, j.Started = why, time.Time{}
	if err := w.q.write(Queued, j); err != nil {
		return err
	}
	return os.Remove(w.q.path(Running, j.ID))
}

// ErrNotQueued means the job is not waiting in the queue (running or done).
var ErrNotQueued = errors.New("job is not queued")

// Cancel removes a queued job: it moves to done, marked cancelled.
func (q Queue) Cancel(id string, now time.Time) error {
	if strings.ContainsAny(id, "/\\.") {
		return ErrNotQueued
	}
	j, err := q.read(Queued, id)
	if err != nil {
		return ErrNotQueued
	}
	j.Error, j.Finished = "cancelled", now.UTC()
	if err := q.write(Done, j); err != nil {
		return err
	}
	return os.Remove(q.path(Queued, id))
}

// String renders a job in one line.
func (j Job) String() string {
	scope := "all members"
	if len(j.Members) > 0 {
		scope = strings.Join(j.Members, ",")
	}
	days := "all days"
	if len(j.Days) > 0 {
		var ds []string
		for _, d := range j.Days {
			ds = append(ds, fmt.Sprint(d))
		}
		days = "days " + strings.Join(ds, ",")
	}
	if j.Mine != nil {
		scope = "your code"
		if len(j.Mine.Solutions) > 0 {
			scope += " (" + strings.Join(j.Mine.Solutions, ",") + ")"
		}
	}
	return fmt.Sprintf("%s  %-6s %d  %s, %s", j.ID, j.Trigger, j.Year, scope, days)
}

// Label names what a job measures in a few words: "2015 day 1" for your own
// code, "2026 days 1,2 (team)" for members' code.
func (j Job) Label() string {
	var ds []string
	for _, d := range j.Days {
		ds = append(ds, fmt.Sprint(d))
	}
	s := fmt.Sprintf("%d all days", j.Year)
	switch len(ds) {
	case 0:
	case 1:
		s = fmt.Sprintf("%d day %s", j.Year, ds[0])
	default:
		s = fmt.Sprintf("%d days %s", j.Year, strings.Join(ds, ","))
	}
	if j.Mine == nil {
		s += " (team)"
	}
	return s
}

// What names a job as a queue shows it: Label with the part, solution and
// force flag, "2026 day 4 part 1 · fast · forced".
func (j Job) What() string {
	s := j.Label()
	if j.Mine != nil {
		if len(j.Mine.Parts) == 1 {
			s += fmt.Sprintf(" part %d", j.Mine.Parts[0])
		}
		if len(j.Mine.Only) > 0 {
			stale, anyway := 0, 0
			for _, t := range j.Mine.Only {
				if t.Anyway {
					anyway++
				} else {
					stale++
				}
			}
			if stale > 0 {
				s += fmt.Sprintf(" · %d stale part%s", stale, map[bool]string{true: "", false: "s"}[stale == 1])
			}
			if anyway > 0 {
				s += fmt.Sprintf(" · %d benched anyway", anyway)
			}
		}
		if len(j.Mine.Solutions) > 0 {
			s += " · " + strings.Join(j.Mine.Solutions, ",")
		}
	} else if len(j.Members) > 0 {
		s += " · " + strings.Join(j.Members, ",")
	}
	if j.Force {
		s += " · forced"
	}
	return s
}

// Requested is the answer to a benchmark request: the job that will do it,
// its place (0: running, 1: next in line), and whether it was there already.
type Requested struct {
	Job       Job
	Position  int
	Duplicate bool
}

// Note is what a request says: "queued (#2)", "already queued (#1)" or
// "already running".
func (r Requested) Note() string {
	switch {
	case r.Position == 0:
		return "already running"
	case r.Duplicate:
		return fmt.Sprintf("already queued (#%d)", r.Position)
	}
	return fmt.Sprintf("queued (#%d)", r.Position)
}

// Request queues a job unless an equal one is running or a queued one
// covers it (Covers), in which case it reports that one. A request never
// waits for or is refused by a running job: it queues behind it. Your own
// code is told apart by the day's code hash at request time (Mine.Code).
func (q Queue) Request(j Job) (Requested, error) {
	if m := j.Mine; m != nil && m.Code == "" && len(j.Days) > 0 {
		cp := *m
		cp.Code = repofiles.DayHash(m.Repo, j.Days[0])
		if len(j.Days) > 1 {
			// Several days: one hash of every day's code.
			var hs []string
			for _, d := range j.Days {
				hs = append(hs, fmt.Sprintf("%d=%s", d, repofiles.DayHash(m.Repo, d)))
			}
			sum := sha256.Sum256([]byte(strings.Join(hs, "\n")))
			cp.Code = hex.EncodeToString(sum[:8])
		}
		j.Mine = &cp
	}
	if err := os.MkdirAll(q.Root, 0o755); err != nil {
		return Requested{}, err
	}
	// Requests take turns, so two equal ones cannot both be queued.
	l, err := store.LockFile(filepath.Join(q.Root, "request.lock"))
	if err != nil {
		return Requested{}, err
	}
	defer l.Unlock()
	// Queued before running: a job a worker takes meanwhile moves from
	// the first to the second, so it is seen either way.
	queued, err := q.List(Queued)
	if err != nil {
		return Requested{}, err
	}
	running, err := q.List(Running)
	if err != nil {
		return Requested{}, err
	}
	for _, r := range running {
		if sameRequest(r, j) {
			return Requested{Job: r, Position: 0, Duplicate: true}, nil
		}
	}
	for i, x := range queued {
		if Covers(x, j) {
			return Requested{Job: x, Position: i + 1, Duplicate: true}, nil
		}
	}
	// Last in line, also when the clock has not moved since the last one.
	if n := len(queued); n > 0 && !j.Created.After(queued[n-1].Created) {
		j.Created, j.ID = queued[n-1].Created.Add(time.Nanosecond), ""
	}
	added, err := q.Add(j)
	if err != nil {
		return Requested{}, err
	}
	return Requested{Job: added, Position: len(queued) + 1}, nil
}

// Covers reports whether a queued job does what a request asks: the same
// year, days, force flag, members (the team's) or repo, code and solutions
// (your own), and every part the request asks for.
func Covers(queued, req Job) bool {
	if !sameScope(queued, req) {
		return false
	}
	if queued.Mine == nil {
		return true
	}
	have := partSet(queued.Mine.Parts)
	for p := range partSet(req.Mine.Parts) {
		if !have[p] {
			return false
		}
	}
	return true
}

// sameRequest: the same scope and the same parts.
func sameRequest(a, b Job) bool {
	return sameScope(a, b) && (a.Mine == nil || maps.Equal(partSet(a.Mine.Parts), partSet(b.Mine.Parts)))
}

// sameScope compares two jobs on everything but the parts.
func sameScope(a, b Job) bool {
	if a.Year != b.Year || a.Force != b.Force || a.NoPush != b.NoPush || (a.Mine == nil) != (b.Mine == nil) || !sameSet(a.Days, b.Days) {
		return false
	}
	if a.Mine == nil {
		return sameSet(a.Members, b.Members)
	}
	return a.Mine.Repo == b.Mine.Repo && a.Mine.Code == b.Mine.Code && a.Mine.NoTeam == b.Mine.NoTeam && sameSet(a.Mine.Solutions, b.Mine.Solutions) &&
		sameSet(a.Mine.Only, b.Mine.Only) && sameSet(a.Mine.Redo, b.Mine.Redo)
}

// partSet is the parts a job measures (none listed: both).
func partSet(ps []int) map[int]bool {
	if len(ps) == 0 {
		return map[int]bool{1: true, 2: true}
	}
	out := map[int]bool{}
	for _, p := range ps {
		out[p] = true
	}
	return out
}

// sameSet compares two lists as sets.
func sameSet[T comparable](a, b []T) bool {
	set := func(xs []T) map[T]bool {
		m := map[T]bool{}
		for _, x := range xs {
			m[x] = true
		}
		return m
	}
	return maps.Equal(set(a), set(b))
}
