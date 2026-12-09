package bench

import (
	"context"
	"errors"
)

// Work runs queued jobs, oldest first, until none is left. Jobs that must
// wait (the benchmark gate failed) go back to the queue and are skipped for
// the rest of this pass. It returns ErrBusy when another worker runs.
//
// Each job waits for its turn first (Turn): the daemon's command slot,
// held for the job and given back after it, so waiting interactive work
// goes between jobs. Benchmark mode is on while a job runs; it goes off
// before the turn is given to waiting work (Waiting) and when the queue is
// empty, and on again for the next job.
//
// Cancelling ctx puts the job in progress back in the queue, as if never
// started; a cancel cause (context.WithCancelCause) becomes part of its
// note: "interrupted (daemon restart)". Benchmark mode is switched off on
// every way out.
func (e *Engine) Work(ctx context.Context, q Queue, onJob func(Job)) error {
	e.defaults()
	w, err := q.Lock()
	if err != nil {
		return err
	}
	defer w.Unlock()
	modeOn := false
	setMode := func(ctx context.Context, on bool) {
		if e.Mode == nil || modeOn == on {
			return
		}
		switch {
		case on:
			if err := e.Mode.On(ctx); err != nil {
				e.logf("benchmark mode: %v\n", err)
				return
			}
			e.logf("benchmark mode on\n")
		default:
			if err := e.Mode.Off(ctx); err != nil {
				e.logf("benchmark mode: %v\n", err)
			} else {
				e.logf("benchmark mode off\n")
			}
		}
		modeOn = on
	}
	// Restore even when interrupted.
	defer setMode(context.Background(), false)
	skip := map[string]bool{}
	for {
		release := func() {}
		if e.Turn != nil {
			if release, err = e.Turn(ctx); err != nil {
				return err
			}
		}
		j, ok, err := w.Next(e.Clock.Now(), skip)
		if err != nil || !ok {
			setMode(context.Background(), false)
			release()
			return err
		}
		setMode(ctx, true)
		e.logf("job %s\n", j)
		e.progress(Progress{Job: j.ID, Phase: PhaseStarting})
		sum, err := e.Do(ctx, j)
		if ctx.Err() != nil {
			// Interrupted: back in the queue, as if never started.
			w.Defer(j, interrupted(ctx))
			setMode(context.Background(), false)
			release()
			return ctx.Err()
		}
		if errors.Is(err, ErrDeferred) {
			skip[j.ID] = true
			if derr := w.Defer(j, err.Error()); derr != nil {
				release()
				return derr
			}
			j.Deferred = err.Error()
		} else {
			j.Summary = &sum
			if err != nil {
				j.Error = err.Error()
			}
			if ferr := w.Finish(j, e.Clock.Now()); ferr != nil {
				release()
				return ferr
			}
		}
		if onJob != nil {
			onJob(j)
		}
		if e.Waiting != nil && e.Waiting() {
			setMode(context.Background(), false) // what waits runs as usual
		}
		release()
	}
}

// interrupted is the note of a job whose worker was cancelled.
func interrupted(ctx context.Context) string {
	if c := context.Cause(ctx); c != nil && c != ctx.Err() {
		return "interrupted (" + c.Error() + ")"
	}
	return "interrupted"
}

// Phases of a running job, in order (Progress.Phase).
const (
	PhaseStarting   = "starting"   // taken from the queue: copying, checking out, planning
	PhaseBuilding   = "building"   // a build VM per build
	PhaseQualifying = "qualifying" // the first run, judged before any timing
	PhaseMeasuring  = "measuring"  // the measured runs, each after its warmups in its own VM
)

// Progress is where a running job is. Done and Total count rounds of the
// phase: one call (qualifying) or one measured run, after its warmups, of
// every entry still measured.
type Progress struct {
	Job   string `json:"job"`
	Phase string `json:"phase"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
	// SoFarNS is the median of the measured runs so far, when the job
	// measures a single entry (one part on one input): a median across
	// entries would mean nothing.
	SoFarNS int64 `json:"so_far_ns,omitempty"`
}

func (e *Engine) progress(p Progress) {
	if e.OnProgress == nil {
		return
	}
	if p.Job == "" {
		p.Job = e.job
	}
	e.OnProgress(p)
}
