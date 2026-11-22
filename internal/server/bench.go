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
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// benchRunner runs the benchmark worker in the background of aoc serve.
type benchRunner struct {
	mu      sync.Mutex
	running bool
	note    string   // e.g. another worker holds the queue
	log     []string // tail of the worker's log
	subs    map[chan string]bool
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
}

// mineJobState is "running" or "queued" while a benchmark of your own code
// for the day is, else "".
func mineJobState(q bench.Queue, year, day int) string {
	for _, st := range []string{bench.Running, bench.Queued} {
		js, _ := q.List(st)
		for _, j := range js {
			if j.Mine != nil && j.Year == year && len(j.Days) == 1 && j.Days[0] == day {
				return st
			}
		}
	}
	return ""
}

// handleBenchJob queues a manual job and starts the worker.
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
	if req.Mine {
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
		if st := mineJobState(a.BenchQueue(), j.Year, req.Days[0]); st != "" {
			apiError(w, http.StatusConflict, fmt.Errorf("a benchmark of this day is %s already", st))
			return
		}
	}
	j, err := a.BenchQueue().Add(j)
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
	err := e.Work(ctx, s.App.BenchQueue(), func(j bench.Job) {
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
