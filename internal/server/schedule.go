package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/formats"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
)

// Job is a scheduled daemon job.
type Job struct {
	Name string
	// Every returns the interval at now (0: not scheduled right now).
	Every func(now time.Time) time.Duration
	Run   func(ctx context.Context) error
}

// JobState is a job as shown in the daemon status.
type JobState struct {
	Name    string    `json:"name"`
	Every   string    `json:"every,omitempty"`
	LastRun time.Time `json:"last_run,omitzero"`
	NextRun time.Time `json:"next_run,omitzero"`
	Running bool      `json:"running"`
	LastErr string    `json:"last_error,omitempty"`
}

// scheduleSchema is the current daemon/schedule.json schema.
const scheduleSchema = 1

type scheduleFile struct {
	Schema int                  `json:"schema" doc:"format version"`
	Last   map[string]time.Time `json:"last" doc:"job -> when it last finished (the daemon catches up on missed runs after a suspend or restart)"`
}

func init() {
	formats.Register(formats.Format{
		Name:     "daemon-schedule",
		Path:     "daemon/schedule.json",
		Encoding: "JSON",
		Schema:   scheduleSchema,
		Doc:      "When each scheduled daemon job last ran, so intervals survive restarts and suspends.",
		Example:  scheduleFile{},
	})
}

// scheduler runs jobs by wall clock, one run of each job at a time.
type scheduler struct {
	path  string
	clock clock.Clock

	mu      sync.Mutex
	jobs    []Job
	last    map[string]time.Time
	running map[string]bool
	again   map[string]bool // asked to run while running: runs once more after
	errs    map[string]string
	kick    chan struct{}

	// passed, if set, is told each pass of loop once its due jobs are
	// started: the clock's time it looked at and the jobs it started.
	// Tests wait on it instead of sleeping. Nil outside tests.
	passed func(now time.Time, started []string)
}

func newScheduler(dataDir string, clk clock.Clock) *scheduler {
	s := &scheduler{path: filepath.Join(dataDir, "daemon", "schedule.json"), clock: clk,
		last: map[string]time.Time{}, running: map[string]bool{}, again: map[string]bool{}, errs: map[string]string{}, kick: make(chan struct{}, 1)}
	if b, err := os.ReadFile(s.path); err == nil {
		var f scheduleFile
		if json.Unmarshal(b, &f) == nil && f.Schema == scheduleSchema && f.Last != nil {
			s.last = f.Last
		}
	}
	return s
}

func (s *scheduler) add(j Job) {
	s.mu.Lock()
	s.jobs = append(s.jobs, j)
	s.mu.Unlock()
}

// Now asks for a pass right away (e.g. a job was queued).
func (s *scheduler) Now() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// RunNow runs a job immediately regardless of its interval. A job that is
// running runs once more when it ends: what it was asked for may have come
// too late for the run in progress (a benchmark queued just as the worker
// found the queue empty).
func (s *scheduler) RunNow(ctx context.Context, name string) bool {
	s.mu.Lock()
	var job *Job
	for i := range s.jobs {
		if s.jobs[i].Name == name {
			job = &s.jobs[i]
		}
	}
	if job == nil {
		s.mu.Unlock()
		return false
	}
	if s.running[name] {
		s.again[name] = true
		s.mu.Unlock()
		return false
	}
	s.running[name] = true
	s.mu.Unlock()
	go s.run(ctx, *job)
	return true
}

// loop checks every tick (and on Now) which jobs are due.
func (s *scheduler) loop(ctx context.Context, tick time.Duration) {
	for {
		now := s.clock.Now()
		s.mu.Lock()
		var due []Job
		for _, j := range s.jobs {
			every := j.Every(now)
			if every <= 0 || s.running[j.Name] {
				continue
			}
			if last, ok := s.last[j.Name]; !ok || !now.Before(last.Add(every)) {
				s.running[j.Name] = true
				due = append(due, j)
			}
		}
		s.mu.Unlock()
		for _, j := range due {
			go s.run(ctx, j)
		}
		if s.passed != nil {
			var names []string
			for _, j := range due {
				names = append(names, j.Name)
			}
			s.passed(now, names)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.clock.After(tick):
		case <-s.kick:
		}
	}
}

func (s *scheduler) run(ctx context.Context, j Job) {
	err := j.Run(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running[j.Name] = false
	if ctx.Err() != nil {
		return // interrupted: not a run
	}
	if s.again[j.Name] {
		s.again[j.Name], s.running[j.Name] = false, true
		go s.run(ctx, j)
	}
	s.last[j.Name] = s.clock.Now().UTC()
	s.errs[j.Name] = ""
	if err != nil {
		s.errs[j.Name] = err.Error()
	}
	b, _ := json.MarshalIndent(scheduleFile{Schema: scheduleSchema, Last: s.last}, "", "  ")
	store.WriteFileAtomic(s.path, append(b, '\n'))
}

func (s *scheduler) states() []JobState {
	if s == nil {
		return []JobState{}
	}
	now := s.clock.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []JobState{}
	for _, j := range s.jobs {
		st := JobState{Name: j.Name, LastRun: s.last[j.Name], Running: s.running[j.Name], LastErr: s.errs[j.Name]}
		if every := j.Every(now); every > 0 {
			st.Every = every.String()
			st.NextRun = st.LastRun.Add(every)
			if st.LastRun.IsZero() || st.NextRun.Before(now) {
				st.NextRun = now
			}
		}
		out = append(out, st)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}
