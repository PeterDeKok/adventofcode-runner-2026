package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// benchRunner runs the benchmark worker in the background of aoc serve.
type benchRunner struct {
	mu      sync.Mutex
	running bool
	note    string   // e.g. another worker holds the queue
	log     []string // tail of the worker's log
}

const benchLogLines = 30

func (b *benchRunner) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, l := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		b.log = append(b.log, l)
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
}

// handleBenchJob queues a manual job and starts the worker.
func (s *Server) handleBenchJob(w http.ResponseWriter, r *http.Request) {
	a := s.App
	if a.Config.Profile.Team.Repo == "" {
		apiError(w, http.StatusBadRequest, errors.New("no team configured"))
		return
	}
	if v := s.benchView(); v.VM != "" {
		apiError(w, http.StatusBadRequest, errors.New(v.VM))
		return
	}
	var req benchJobRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	for _, d := range req.Days {
		if err := a.Calendar.Check(s.year(r), d); err != nil {
			apiError(w, http.StatusBadRequest, err)
			return
		}
	}
	j, err := a.BenchQueue().Add(bench.Job{Created: a.Clock.Now(), Trigger: bench.TriggerManual, Year: s.year(r),
		Members: req.Members, Days: req.Days, Force: req.Force})
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	s.StartBenchWorker()
	s.events.publish(`{"kind":"bench","day":0}`)
	writeJSON(w, j)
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

// workBench works the queue until it is empty (the scheduler's "bench" job:
// one run at a time).
func (s *Server) workBench(ctx context.Context) error {
	if queued, _ := s.App.BenchQueue().List(bench.Queued); len(queued) == 0 {
		return nil
	}
	s.bench.mu.Lock()
	s.bench.running, s.bench.note, s.bench.log = true, "", nil
	s.bench.mu.Unlock()
	defer func() {
		s.bench.mu.Lock()
		s.bench.running = false
		s.bench.mu.Unlock()
		s.events.publish(`{"kind":"bench","day":0}`)
	}()
	e := s.App.BenchEngine(&s.bench)
	err := e.Work(ctx, s.App.BenchQueue(), func(bench.Job) { s.events.publish(`{"kind":"bench","day":0}`) })
	if errors.Is(err, bench.ErrBusy) {
		s.bench.mu.Lock()
		s.bench.note = "another benchmark worker is running; it will pick the job up"
		s.bench.mu.Unlock()
		return nil
	}
	return err
}
