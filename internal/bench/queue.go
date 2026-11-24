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
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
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

// NewID returns a sortable job id.
func NewID(now time.Time) string {
	var b [3]byte
	rand.Read(b[:])
	return now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b[:])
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
