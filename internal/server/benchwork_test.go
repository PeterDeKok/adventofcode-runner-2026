package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/agent"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/executor"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/repofiles"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/stale"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/store"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// benchMachine stands in for the VMs: every run prints the same answer
// after the test lets it (step), or at once when step is nil. With deaf
// set, a run ignores cancellation (a VM that does not answer).
type benchMachine struct {
	step chan struct{}
	deaf bool
	mu   sync.Mutex
	runs int
}

func (m *benchMachine) Supports(string) bool  { return true }
func (m *benchMachine) GuestInput() string    { return "/aoc-input" }
func (m *benchMachine) Version(string) string { return "fake" }
func (m *benchMachine) Gate() (bool, string)  { return true, "" }
func (m *benchMachine) Build(context.Context, executor.Spec) executor.Result {
	return executor.Result{}
}
func (m *benchMachine) StartRun(context.Context, executor.Spec) (bench.Session, error) {
	return benchSession{m}, nil
}

type benchSession struct{ m *benchMachine }

func (s benchSession) Run(ctx context.Context, o vm.RunOptions) (executor.Result, error) {
	if s.m.step != nil {
		if s.m.deaf {
			<-s.m.step
		} else {
			select {
			case <-s.m.step:
			case <-ctx.Done():
				return executor.Result{Err: ctx.Err()}, nil
			}
		}
	}
	s.m.mu.Lock()
	s.m.runs++
	n := s.m.runs
	s.m.mu.Unlock()
	return executor.Result{Stdout: []byte("42\n"), Wall: time.Millisecond, ProcWall: time.Duration(n) * time.Millisecond}, nil
}
func (s benchSession) Close() error { return nil }

type countMode struct {
	mu      sync.Mutex
	on, off int
}

func (f *countMode) On(context.Context) error  { f.mu.Lock(); f.on++; f.mu.Unlock(); return nil }
func (f *countMode) Off(context.Context) error { f.mu.Lock(); f.off++; f.mu.Unlock(); return nil }
func (f *countMode) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.on, f.off
}

// benchRig is a server whose benchmark worker measures your own code (the
// go-toml example) for day 1 on a fake machine, with a fake benchmark mode
// (never the sudo helper).
func benchRig(t *testing.T, m *benchMachine) (*rig, *countMode) {
	t.Helper()
	r := newRig(t, calendar.Unlock(2026, 2).Add(time.Hour))
	a := r.s.App
	os.MkdirAll(a.VMAssets(), 0o755)
	b, _ := json.Marshal(vm.Assets{Schema: vm.AssetsSchema, Protocol: agent.Version})
	os.WriteFile(filepath.Join(a.VMAssets(), "vm.json"), b, 0o644)
	if _, err := a.Inputs.Add(2026, 1, []byte("input\n"), inputs.Answers{Kind: inputs.KindInput, Personal: true}); err != nil {
		t.Fatal(err)
	}
	mode := &countMode{}
	r.s.benchEngine = func(log io.Writer) *bench.Engine {
		e := a.BenchEngine(log)
		e.Machine, e.Mode, e.Warmups, e.Reps = m, mode, 1, 3
		return e
	}
	return r, mode
}

func (r *rig) benchStatus() (*benchStatus, int) {
	r.t.Helper()
	var v struct {
		BenchJob    string          `json:"bench_job"`
		BenchStatus *benchStatus    `json:"bench_status"`
		Benchmarks  json.RawMessage `json:"benchmarks"`
	}
	r.api("GET", "/api/day/1", nil, &v)
	var bs []any
	json.Unmarshal(v.Benchmarks, &bs)
	if v.BenchStatus != nil && v.BenchStatus.State != "failed" && v.BenchStatus.State != "cached" && v.BenchJob != v.BenchStatus.State {
		r.t.Fatalf("bench_job %q beside status %+v", v.BenchJob, v.BenchStatus)
	}
	return v.BenchStatus, len(bs)
}

func describe(st *benchStatus, benchmarks int) string {
	if st == nil {
		return fmt.Sprintf("none (%d benchmarks)", benchmarks)
	}
	switch st.State {
	case "queued":
		return fmt.Sprintf("queued #%d", st.Position)
	case "running":
		return fmt.Sprintf("running %s %d/%d", st.Phase, st.Done, st.Total)
	}
	return st.State + ": " + st.Error
}

// The day view follows a benchmark through events alone: queued, each
// phase and measured run, done. A dashboard reloads the day on each bench
// event; here each event is followed by that reload.
func TestBenchEventsFollowTheJob(t *testing.T) {
	old := benchEventEvery
	benchEventEvery = 20 * time.Millisecond
	t.Cleanup(func() { benchEventEvery = old })
	m := &benchMachine{step: make(chan struct{})}
	r, mode := benchRig(t, m)
	events := r.s.events.subscribe()
	defer r.s.events.unsubscribe(events)
	var seen []string
	next := func() string {
		t.Helper()
		select {
		case ev := <-events:
			if ev != `{"kind":"bench","day":0}` {
				t.Fatalf("event %s", ev)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no event; so far: %s", strings.Join(seen, ", "))
		}
		d := describe(r.benchStatus())
		if len(seen) == 0 || seen[len(seen)-1] != d {
			seen = append(seen, d)
		}
		return d
	}

	r.api("POST", "/api/bench/jobs", map[string]any{"mine": true, "days": []int{1}, "part": 1}, nil)
	if d := next(); d != "queued #1" {
		t.Fatalf("after queueing: %s", d)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	worked := make(chan error, 1)
	go func() { worked <- r.s.workBench(ctx) }()
	for next() != "running qualifying 0/1" {
	}
	// 1 qualifying run, then 3 measured rounds of 1 warmup and 1 measured
	// call, released one at a time; progress moves per round.
	for _, want := range []string{"running measuring 0/3", "", "running measuring 1/3", "", "running measuring 2/3", "", "running measuring 3/3"} {
		m.step <- struct{}{}
		if want == "" {
			continue
		}
		for next() != want {
		}
	}
	for !strings.HasPrefix(next(), "none") {
	}
	if err := <-worked; err != nil {
		t.Fatal(err)
	}
	want := "queued #1, running starting 0/0, running qualifying 0/1, running measuring 0/3, running measuring 1/3, running measuring 2/3, running measuring 3/3, none (1 benchmarks)"
	if got := strings.Join(seen, ", "); got != want {
		t.Fatalf("the day view went\n  %s\nwant\n  %s", got, want)
	}
	if on, off := mode.counts(); on != 1 || off != 1 {
		t.Fatalf("benchmark mode on %d off %d", on, off)
	}
}

// Progress events are throttled, and the newest state is never lost: the
// first call fires at once, the rest of the burst sets one trailing call.
func TestBenchProgressThrottled(t *testing.T) {
	var trailing []func()
	var th throttle
	th.after = func(_ time.Duration, f func()) { trailing = append(trailing, f) }
	n := 0
	for i := 0; i < 100; i++ {
		th.do(time.Hour, func() { n++ })
	}
	if n != 1 || len(trailing) != 1 {
		t.Fatalf("%d events at once, %d trailing calls set; want 1 and 1", n, len(trailing))
	}
	trailing[0]()
	if n != 2 {
		t.Fatalf("%d events, want the first and one trailing", n)
	}
	// The trailing call starts a new interval: the next call waits again.
	th.do(time.Hour, func() { n++ })
	if n != 2 || len(trailing) != 2 {
		t.Fatalf("after the trailing call: %d events, %d trailing calls set", n, len(trailing))
	}
}

// startBench queues a benchmark of day 1 and starts the worker; it returns
// when the first run is under way.
func startBench(t *testing.T, r *rig, m *benchMachine) chan error {
	t.Helper()
	r.api("POST", "/api/bench/jobs", map[string]any{"mine": true, "days": []int{1}, "part": 1}, nil)
	worked := make(chan error, 1)
	go func() { worked <- r.s.workBench(context.Background()) }()
	waitFor(t, func() bool {
		st, _ := r.benchStatus()
		return st != nil && st.Phase == bench.PhaseQualifying
	})
	return worked
}

// A restart stops the benchmark worker before it execs: the job is back in
// the queue (the new image runs it again) and benchmark mode is off.
func TestReExecStopsTheBenchmark(t *testing.T) {
	m := &benchMachine{step: make(chan struct{})}
	r, mode := benchRig(t, m)
	worked := startBench(t, r, m)
	var st DaemonStatus
	r.api("GET", "/api/daemon", nil, &st)
	if st.Bench != "2026 day 1" {
		t.Fatalf("daemon status bench %q", st.Bench)
	}

	var atExec []bench.Job
	var offAtExec int
	old := execSelf
	execSelf = func(string, []string, []string) error {
		atExec, _ = r.s.App.BenchQueue().List(bench.Queued)
		if running, _ := r.s.App.BenchQueue().List(bench.Running); len(running) != 0 {
			t.Errorf("still running at exec: %+v", running)
		}
		_, offAtExec = mode.counts()
		return errors.New("no exec in tests")
	}
	t.Cleanup(func() { execSelf = old })
	if err := reExec(r.s, r.s.Token); err == nil || err.Error() != "no exec in tests" {
		t.Fatalf("reExec: %v", err)
	}
	if len(atExec) != 1 || atExec[0].Deferred != "interrupted (daemon restart)" || !atExec[0].Started.IsZero() {
		t.Fatalf("queued at exec: %+v", atExec)
	}
	if offAtExec != 1 {
		t.Fatalf("benchmark mode off %d times before exec", offAtExec)
	}
	if err := <-worked; !errors.Is(err, context.Canceled) {
		t.Fatalf("worker: %v", err)
	}
	// The day view says so.
	if bs, _ := r.benchStatus(); bs == nil || bs.State != "queued" || bs.Position != 1 || bs.Deferred != "interrupted (daemon restart)" {
		t.Fatalf("day view: %+v", bs)
	}
}

// A worker that does not stop within the grace (a VM that does not
// answer): its job is put back and benchmark mode switched off anyway.
func TestStopBenchGraceRunsOut(t *testing.T) {
	m := &benchMachine{step: make(chan struct{}), deaf: true}
	r, mode := benchRig(t, m)
	worked := startBench(t, r, m)
	stopped := make(chan struct{})
	go func() { r.s.stopBench(errDaemonRestart, reExecGrace); close(stopped) }()
	waitFor(t, func() bool { return r.clk.Waiters() > 0 })
	select {
	case <-stopped:
		t.Fatal("stopped before the grace ran out")
	case <-time.After(50 * time.Millisecond):
	}
	r.clk.Advance(reExecGrace)
	<-stopped
	q := r.s.App.BenchQueue()
	queued, _ := q.List(bench.Queued)
	running, _ := q.List(bench.Running)
	if len(running) != 0 || len(queued) != 1 || queued[0].Deferred != "interrupted (daemon restart)" {
		t.Fatalf("running %+v queued %+v", running, queued)
	}
	if _, off := mode.counts(); off != 1 {
		t.Fatalf("benchmark mode off %d times", off)
	}
	close(m.step) // the VM answers after all; the worker ends
	<-worked
}

// At start, a job a previous daemon left running is put back in the queue.
func TestRecoverBenchAtStart(t *testing.T) {
	r, _ := benchRig(t, &benchMachine{})
	q := r.s.App.BenchQueue()
	j, _ := q.Add(bench.Job{Created: r.clk.Now(), Trigger: bench.TriggerManual, Year: 2015, Days: []int{1}, Mine: &bench.Mine{Repo: "/r"}})
	w, _ := q.Lock()
	w.Next(r.clk.Now(), nil)
	w.Unlock() // the old daemon is gone; its job stays in running/
	got := r.s.recoverBench()
	queued, _ := q.List(bench.Queued)
	if len(got) != 1 || len(queued) != 1 || queued[0].ID != j.ID || queued[0].Deferred != "interrupted (daemon restart)" {
		t.Fatalf("recovered %+v, queued %+v", got, queued)
	}
	if again := r.s.recoverBench(); len(again) != 0 {
		t.Fatalf("recovered twice: %+v", again)
	}
}

// The day view's status: place in line, deferral and retry, a failure.
func TestBenchStatusInDayView(t *testing.T) {
	r, _ := benchRig(t, &benchMachine{})
	q := r.s.App.BenchQueue()
	now := r.clk.Now()
	q.Add(bench.Job{Created: now, Trigger: bench.TriggerTimer, Year: 2026})
	j, _ := q.Add(bench.Job{Created: now.Add(time.Second), Trigger: bench.TriggerManual, Year: 2026, Days: []int{1}, Mine: &bench.Mine{Repo: "/r", Parts: []int{2}}})
	if st, _ := r.benchStatus(); st == nil || st.State != "queued" || st.Position != 2 || st.Part != 2 || st.Deferred != "" {
		t.Fatalf("queued: %+v", st)
	}
	// Deferred: why, and the worker's next pass.
	r.s.sched = newScheduler(t.TempDir(), r.clk)
	r.s.sched.add(Job{Name: "bench", Every: func(time.Time) time.Duration { return 5 * time.Minute }, Run: func(context.Context) error { return nil }})
	r.s.sched.last["bench"] = now
	w, _ := q.Lock()
	w.Next(now, nil)
	jj, _, _ := w.Next(now, nil)
	w.Defer(jj, "benchmark gate failed: on battery")
	if st, _ := r.benchStatus(); st == nil || st.Deferred != "benchmark gate failed: on battery" || !st.Retry.Equal(now.Add(5*time.Minute)) || st.Position != 1 {
		t.Fatalf("deferred: %+v", st)
	}
	// Failed: shown with the error, for a day.
	jj, _, _ = w.Next(now, map[string]bool{})
	if jj.ID != j.ID {
		t.Fatalf("next %s", jj.ID)
	}
	jj.Error = "contract: no aoc.toml"
	w.Finish(jj, now)
	w.Unlock()
	if st, _ := r.benchStatus(); st == nil || st.State != "failed" || st.Error != "contract: no aoc.toml" {
		t.Fatalf("failed: %+v", st)
	}
	r.clk.Advance(failedBenchShown + time.Minute)
	if st, _ := r.benchStatus(); st != nil {
		t.Fatalf("an old failure: %+v", st)
	}
}

// The same code benchmarked again finishes at once with nothing measured:
// the day view says so (cached, and when the reused result was measured)
// instead of showing nothing. force measures it again; both results are
// kept, the history shows the version once, with the newest.
func TestBenchCachedThenForced(t *testing.T) {
	m := &benchMachine{}
	r, _ := benchRig(t, m)
	bench1 := func(force bool) {
		t.Helper()
		r.api("POST", "/api/bench/jobs", map[string]any{"mine": true, "days": []int{1}, "part": 1, "force": force}, nil)
		if err := r.s.workBench(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	bench1(false)
	if st, n := r.benchStatus(); st != nil || n != 1 {
		t.Fatalf("first: %s", describe(st, n))
	}
	first, _ := bench.ReadLocal(r.s.App.DataDir(), 2026, 1)
	runsBefore := m.runs
	r.clk.Advance(time.Hour)
	bench1(false)
	st, n := r.benchStatus()
	if st == nil || st.State != "cached" || st.Part != 1 || !st.Reused.Equal(first[0].At) || st.Finished.IsZero() || n != 1 || m.runs != runsBefore {
		t.Fatalf("again: %+v (%d benchmarks, %d runs, was %d)", st, n, m.runs, runsBefore)
	}
	r.clk.Advance(time.Hour)
	bench1(true)
	if st, n := r.benchStatus(); st != nil || n != 1 || m.runs == runsBefore {
		t.Fatalf("forced: %s, %d runs", describe(st, n), m.runs)
	}
	rs, _ := bench.ReadLocal(r.s.App.DataDir(), 2026, 1)
	if len(rs) != 2 || rs[0].Key != rs[1].Key {
		t.Fatalf("both kept: %+v", rs)
	}
	var v struct {
		Benchmarks []bench.Version `json:"benchmarks"`
	}
	r.api("GET", "/api/day/1", nil, &v)
	if len(v.Benchmarks) != 1 || !v.Benchmarks[0].At.Equal(rs[1].At) {
		t.Fatalf("history: %+v", v.Benchmarks)
	}
	// A cached notice goes after a day, like a failure. (Job ids sort by
	// the second they were queued in, then at random.)
	r.clk.Advance(time.Minute)
	bench1(false)
	if st, _ := r.benchStatus(); st == nil || st.State != "cached" || !st.Reused.Equal(rs[1].At) {
		t.Fatalf("cached after force: %+v", st)
	}
	r.clk.Advance(failedBenchShown + time.Minute)
	if st, _ := r.benchStatus(); st != nil {
		t.Fatalf("an old notice: %+v", st)
	}
}

// Asked to run while running (a benchmark queued just as the worker found
// the queue empty), a job runs once more right after.
func TestRunNowWhileRunningRunsAgain(t *testing.T) {
	r := newRig(t, calendar.Unlock(2026, 2))
	s := newScheduler(t.TempDir(), r.clk)
	release := make(chan struct{})
	var mu sync.Mutex
	runs := 0
	s.add(Job{Name: "bench", Every: func(time.Time) time.Duration { return 5 * time.Minute }, Run: func(context.Context) error {
		mu.Lock()
		runs++
		first := runs == 1
		mu.Unlock()
		if first {
			<-release
		}
		return nil
	}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if !s.RunNow(ctx, "bench") {
		t.Fatal("not started")
	}
	if s.RunNow(ctx, "bench") || s.RunNow(ctx, "bench") {
		t.Fatal("a second run beside the first")
	}
	close(release)
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return runs == 2 && !s.states()[0].Running })
	// Not running and not asked again: nothing can start a third run.
	s.mu.Lock()
	again := s.again["bench"]
	s.mu.Unlock()
	mu.Lock()
	defer mu.Unlock()
	if runs != 2 || again {
		t.Fatalf("%d runs, asked again %v; want 2 runs and no more (asking twice meanwhile is one more run)", runs, again)
	}
}

// A cached job from before jobs recorded when the reused result was measured
// (Summary.Reused): the day view takes the newest of your results for the
// part measured before the job, so the notice still names a time.
func TestBenchCachedFromBeforeReused(t *testing.T) {
	m := &benchMachine{}
	r, _ := benchRig(t, m)
	bench1 := func() {
		t.Helper()
		r.api("POST", "/api/bench/jobs", map[string]any{"mine": true, "days": []int{1}, "part": 1}, nil)
		if err := r.s.workBench(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	bench1()
	first, _ := bench.ReadLocal(r.s.App.DataDir(), 2026, 1)
	r.clk.Advance(time.Hour)
	bench1()
	done, _ := r.s.App.BenchQueue().List(bench.Done)
	last := done[len(done)-1]
	path := filepath.Join(r.s.App.DataDir(), "jobs", "done", last.ID+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var j map[string]any
	json.Unmarshal(raw, &j)
	delete(j["summary"].(map[string]any), "reused")
	raw, _ = json.Marshal(j)
	os.WriteFile(path, raw, 0o600)

	st, _ := r.benchStatus()
	if st == nil || st.State != "cached" || !st.Reused.Equal(first[0].At) {
		t.Fatalf("legacy cached job: %+v (want reused %s)", st, first[0].At)
	}
}

// The stale re-bench in the dashboard: the year overview counts the stale
// parts for the header, GET /api/bench/stale is what the confirm shows,
// and POST /api/bench/jobs with stale queues one job over those parts.
func TestBenchStale(t *testing.T) {
	r, _ := benchRig(t, &benchMachine{})
	a := r.s.App
	in, _, _ := a.Inputs.Personal(2026, 1)
	if err := a.Inputs.Accept(in, 1, "42", "", a.Clock.Now()); err != nil {
		t.Fatal(err)
	}
	c, err := contract.Find(a.Config.RepoFor(2026, "", ""))
	if err != nil {
		t.Fatal(err)
	}
	store.AppendJSON(filepath.Join(a.DataDir(), "bench", "mine", "2026", "d01.jsonl"), bench.LocalResult{Schema: bench.LocalSchema, Year: 2026, Day: 1, Part: 1,
		Input: in.ID, Personal: true, Code: "before-a-lib-change", OwnCode: repofiles.ContractOwnHash(c, 1), Verdict: runs.Correct, Bench: "canonical",
		WallNS: []int64{1, 1, 1}, Protocol: bench.Protocol, Answers: []string{"42"}})
	var ov struct {
		Stale      int `json:"stale"`
		NotCurrent int `json:"not_current"`
	}
	r.api("GET", "/api/year", nil, &ov)
	if ov.Stale != 1 || ov.NotCurrent != 1 {
		t.Fatalf("year overview: %+v", ov)
	}
	var st app.Stale
	r.api("GET", "/api/bench/stale", nil, &st)
	if st.Parts != 1 || st.Summary != "1 part over 1 day, 1 measurement" || len(st.Units) != 1 || st.Units[0].Reasons[0] != stale.Shared {
		t.Fatalf("stale: %+v", st)
	}
	var got benchRequested
	r.api("POST", "/api/bench/jobs", map[string]any{"mine": true, "stale": true}, &got)
	if got.Mine == nil || len(got.Mine.Only) != 1 || !got.Mine.Only[0].Shared || got.Note != "queued (#1)" {
		t.Fatalf("job: %+v", got)
	}
	r.api("POST", "/api/bench/jobs", map[string]any{"mine": true, "stale": true}, &got)
	if !got.Duplicate {
		t.Fatalf("again: %+v", got)
	}
}
