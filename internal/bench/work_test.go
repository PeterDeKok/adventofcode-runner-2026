package bench

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A worker cancelled mid-benchmark (a daemon restart) puts its job back in
// the queue as if never started, says why, and switches benchmark mode off.
func TestWorkInterruptedRequeuesAndModeOff(t *testing.T) {
	r := newRig(t)
	q := Queue{Root: t.TempDir()}
	j, _ := q.Add(Job{Created: r.e.Clock.Now(), Trigger: TriggerManual, Year: 2026, Members: []string{"ada"}, Days: []int{1}})
	mode := &fakeMode{m: r.m}
	r.e.Mode = mode
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	// The restart arrives during the third run.
	r.m.alter = func(_ string, out []byte) []byte {
		if r.m.runs == 3 {
			cancel(errors.New("daemon restart"))
		}
		return out
	}
	var got []Job
	err := r.e.Work(ctx, q, func(j Job) { got = append(got, j) })
	if !errors.Is(err, context.Canceled) || len(got) != 0 {
		t.Fatalf("work: %v, jobs reported %+v", err, got)
	}
	if mode.on != 1 || mode.off != 1 || r.m.gateOK {
		t.Fatalf("benchmark mode on %d off %d (still on: %v)", mode.on, mode.off, r.m.gateOK)
	}
	running, _ := q.List(Running)
	queued, _ := q.List(Queued)
	if len(running) != 0 || len(queued) != 1 || queued[0].ID != j.ID {
		t.Fatalf("running %+v queued %+v", running, queued)
	}
	if queued[0].Deferred != "interrupted (daemon restart)" || !queued[0].Started.IsZero() {
		t.Fatalf("requeued job: %+v", queued[0])
	}
}

// At daemon start, jobs left running by a worker that is gone go back in
// the queue; a live worker's job is left alone.
func TestRecoverOrphans(t *testing.T) {
	q := Queue{Root: t.TempDir()}
	now := time.Date(2026, 11, 24, 13, 38, 42, 0, time.UTC)
	q.Add(Job{Created: now, Trigger: TriggerManual, Year: 2015, Days: []int{1}, Mine: &Mine{Repo: "/r"}})
	w, err := q.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := w.Next(now, nil); !ok {
		t.Fatal("no job")
	}
	// The worker is alive: nothing is recovered.
	if js, err := q.Recover("interrupted (daemon restart)"); !errors.Is(err, ErrBusy) || len(js) != 0 {
		t.Fatalf("recover beside a live worker: %v %+v", err, js)
	}
	if running, _ := q.List(Running); len(running) != 1 {
		t.Fatal("a live worker's job was moved")
	}
	// Its process ends (the lock goes with it) without finishing the job.
	w.Unlock()
	js, err := q.Recover("interrupted (daemon restart)")
	if err != nil || len(js) != 1 {
		t.Fatalf("recover: %v %+v", err, js)
	}
	queued, _ := q.List(Queued)
	running, _ := q.List(Running)
	if len(running) != 0 || len(queued) != 1 || queued[0].Deferred != "interrupted (daemon restart)" || !queued[0].Started.IsZero() {
		t.Fatalf("after recovery: running %+v queued %+v", running, queued)
	}
	if queued[0].Label() != "2015 day 1" {
		t.Fatalf("label %q", queued[0].Label())
	}
	// The lock is free again for the worker.
	w, err = q.Lock()
	if err != nil {
		t.Fatal(err)
	}
	w.Unlock()
}

// A job reports where it is: started, built, each round of runs, and the
// median so far when it measures one entry.
func TestProgress(t *testing.T) {
	r := newRig(t)
	q := Queue{Root: t.TempDir()}
	j, _ := q.Add(Job{Created: r.e.Clock.Now(), Trigger: TriggerManual, Year: 2026, Members: []string{"ada"}, Days: []int{1}})
	var ps []Progress
	r.e.OnProgress = func(p Progress) { ps = append(ps, p) }
	if err := r.e.Work(context.Background(), q, nil); err != nil {
		t.Fatal(err)
	}
	var seq []string
	for _, p := range ps {
		if p.Job != j.ID {
			t.Fatalf("progress of another job: %+v", p)
		}
		seq = append(seq, p.Phase+" "+string(rune('0'+p.Done))+"/"+string(rune('0'+p.Total)))
	}
	want := "starting 0/0,building 0/1,qualifying 0/1,measuring 0/3,measuring 1/3,measuring 2/3,measuring 3/3"
	if strings.Join(seq, ",") != want {
		t.Fatalf("progress:\n%s\nwant\n%s", strings.Join(seq, ","), want)
	}
	// ada day 1 has 4 entries (2 parts × 2 inputs): no median so far.
	for _, p := range ps {
		if p.SoFarNS != 0 {
			t.Fatalf("a median across entries: %+v", p)
		}
	}

	// One entry measured (another failed): the median of its runs so far.
	e := &Engine{Warmups: 2, Reps: 10}
	one := []*entry{{live: true, walls: []int64{300, 100, 200}}, {verdict: "failed"}}
	if p := e.roundProgress(4, one); p.Phase != PhaseMeasuring || p.Done != 3 || p.Total != 10 || p.SoFarNS != 200 {
		t.Fatalf("one entry: %+v", p)
	}
	// Warmups are part of each measured round: no phase of their own.
	if p := e.roundProgress(1, one[:1]); p.Phase != PhaseMeasuring || p.Done != 0 || p.Total != 10 {
		t.Fatalf("first measured round: %+v", p)
	}
	if p := e.roundProgress(11, one[:1]); p.Phase != PhaseMeasuring || p.Done != 10 {
		t.Fatalf("all done: %+v", p)
	}
}
