package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/bench"
)

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// turnWaits reports each time benchTurn waits for the slot, for the test.
func turnWaits(t *testing.T) chan struct{} {
	ch := make(chan struct{}, 64)
	benchTurnWaits = func() {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	t.Cleanup(func() { benchTurnWaits = nil })
	return ch
}

// waitTurnWaits waits for benchTurn to wait for the slot.
func waitTurnWaits(t *testing.T, waits chan struct{}, what string) {
	t.Helper()
	select {
	case <-waits:
	case <-time.After(10 * time.Second):
		t.Fatalf("never: %s", what)
	}
}

// A benchmark job holds the command slot: a command that runs code waits
// for it (not refused) and goes before the next job; a command that runs
// no code is not held up; a command given up while it waits runs nothing.
func TestBenchTurnYieldsToWaitingCommands(t *testing.T) {
	r, _ := benchRig(t, &benchMachine{})
	ctx := context.Background()
	release, err := r.s.benchTurn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res := r.s.RunCommand(ctx, []string{"status"}); res.Busy || res.Cancel {
		t.Fatalf("a command without code during a job: %+v", res)
	}

	cmd := make(chan commandResponse, 1)
	go func() { cmd <- r.s.RunCommand(ctx, []string{"run", "1", "-p", "1"}) }()
	eventually(t, "the run waits", r.s.slotWaiters)
	waits := turnWaits(t)
	runsAtTurn := make(chan int, 1)
	go func() {
		rel, err := r.s.benchTurn(ctx)
		if err != nil {
			t.Error(err)
			return
		}
		recs, _, _ := r.s.App.Runs.Read(2026, 1)
		runsAtTurn <- len(recs)
		rel()
	}()
	// Both wait for the slot (the run is counted, the job said so): neither
	// can go on before the release.
	waitTurnWaits(t, waits, "the next job waits")
	select {
	case res := <-cmd:
		t.Fatalf("ran beside the job: %+v", res)
	case <-runsAtTurn:
		t.Fatal("the next job went before the waiting run")
	default:
	}
	if st := r.s.Running(); st != nil {
		t.Fatalf("the job shows as a running command: %+v", st)
	}
	release()
	release() // twice is harmless
	select {
	case res := <-cmd:
		if res.Busy || res.Cancel || res.Code != 0 {
			t.Fatalf("the waiting run: %+v", res)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the waiting run never ran")
	}
	select {
	case n := <-runsAtTurn:
		if n != 1 {
			t.Fatalf("%d runs recorded when the next job started, want the waiting one", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the next job never got its turn")
	}

	// Given up while waiting: cancelled, nothing ran, nothing waits.
	release, _ = r.s.benchTurn(ctx)
	cctx, cancel := context.WithCancel(ctx)
	go func() { cmd <- r.s.RunCommand(cctx, []string{"run", "1", "-p", "1"}) }()
	eventually(t, "the second run waits", r.s.slotWaiters)
	cancel()
	if res := <-cmd; !res.Cancel || res.Code != 130 {
		t.Fatalf("given up: %+v", res)
	}
	if r.s.slotWaiters() {
		t.Fatal("still counted as waiting")
	}
	release()
	if recs, _, _ := r.s.App.Runs.Read(2026, 1); len(recs) != 1 {
		t.Fatalf("%d runs recorded, want 1", len(recs))
	}
}

// Watch runs wait for a job too (and count as waiting work), and a job
// waits for a watch run already in progress instead of cancelling it.
func TestBenchTurnAndWatchRuns(t *testing.T) {
	r, _ := benchRig(t, &benchMachine{})
	ctx := context.Background()
	release, _ := r.s.benchTurn(ctx)
	var states []string
	turned := make(chan func(), 1)
	go func() {
		_, done, err := r.s.watchTurn(ctx, func(s string) { states = append(states, s) })
		if err != nil {
			t.Error(err)
			return
		}
		turned <- done
	}()
	eventually(t, "the watch run waits", r.s.slotWaiters)
	select {
	case <-turned:
		t.Fatal("a watch run beside the job")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	var done func()
	select {
	case done = <-turned:
	case <-time.After(10 * time.Second):
		t.Fatal("the watch run never ran")
	}
	if strings.Join(states, ",") != "queued" || r.s.slotWaiters() {
		t.Fatalf("states %v, waiting %v", states, r.s.slotWaiters())
	}
	// The watch run is in progress: the next job waits for it.
	waits := turnWaits(t)
	next := make(chan func(), 1)
	go func() {
		rel, _ := r.s.benchTurn(ctx)
		next <- rel
	}()
	waitTurnWaits(t, waits, "the job waits for the watch run in progress")
	select {
	case <-next:
		t.Fatal("the job did not wait for the watch run in progress")
	default:
	}
	done()
	select {
	case rel := <-next:
		rel()
	case <-time.After(10 * time.Second):
		t.Fatal("the job never got its turn")
	}
}

// Asking for a benchmark while one runs or waits queues it, unless the same
// request is queued or running already: the answer says which, and the day
// view lists the queue.
func TestBenchRequestsQueueWithoutDuplicates(t *testing.T) {
	r, _ := benchRig(t, &benchMachine{})
	ask := func(part int, force bool) benchRequested {
		t.Helper()
		var got benchRequested
		r.api("POST", "/api/bench/jobs", map[string]any{"mine": true, "days": []int{1}, "part": part, "force": force}, &got)
		return got
	}
	notes := func(rs ...benchRequested) string {
		var ns []string
		for _, x := range rs {
			ns = append(ns, x.Note)
		}
		return strings.Join(ns, ", ")
	}
	p2 := ask(2, false)
	p2again := ask(2, false)
	p1 := ask(1, false)
	both := ask(0, false)
	forced := ask(1, true)
	if got := notes(p2, p2again, p1, both, forced); got != "queued (#1), already queued (#1), queued (#2), queued (#3), queued (#4)" {
		t.Fatalf("answers: %s", got)
	}
	if !p2again.Duplicate || p2again.ID != p2.ID || p2.Duplicate {
		t.Fatalf("duplicate: %+v / %+v", p2, p2again)
	}
	st, _ := r.benchStatus()
	if st == nil || st.State != bench.Queued || st.Position != 1 || len(st.Queue) != 4 {
		t.Fatalf("day view: %+v", st)
	}
	var whats []string
	for _, q := range st.Queue {
		if !q.Day {
			t.Fatalf("not marked as the day's: %+v", q)
		}
		whats = append(whats, q.What)
	}
	if got := strings.Join(whats, " | "); got != "2026 day 1 part 2 | 2026 day 1 part 1 | 2026 day 1 | 2026 day 1 part 1 · forced" {
		t.Fatalf("queue: %s", got)
	}
}
