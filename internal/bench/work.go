package bench

import (
	"context"
	"errors"
)

// Work runs queued jobs, oldest first, until none is left. Jobs that must
// wait (the benchmark gate failed) go back to the queue and are skipped for
// the rest of this pass. It returns ErrBusy when another worker runs.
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
	if e.Mode != nil {
		if queued, _ := q.List(Queued); len(queued) > 0 {
			if err := e.Mode.On(ctx); err != nil {
				e.logf("benchmark mode: %v\n", err)
			} else {
				e.logf("benchmark mode on\n")
				defer func() {
					// Restore even when interrupted.
					if err := e.Mode.Off(context.Background()); err != nil {
						e.logf("benchmark mode: %v\n", err)
					} else {
						e.logf("benchmark mode off\n")
					}
				}()
			}
		}
	}
	skip := map[string]bool{}
	for {
		j, ok, err := w.Next(e.Clock.Now(), skip)
		if err != nil || !ok {
			return err
		}
		e.logf("job %s\n", j)
		e.progress(Progress{Job: j.ID, Phase: PhaseStarting})
		sum, err := e.Do(ctx, j)
		if ctx.Err() != nil {
			// Interrupted: back in the queue, as if never started.
			w.Defer(j, interrupted(ctx))
			return ctx.Err()
		}
		if errors.Is(err, ErrDeferred) {
			skip[j.ID] = true
			if derr := w.Defer(j, err.Error()); derr != nil {
				return derr
			}
			j.Deferred = err.Error()
			if onJob != nil {
				onJob(j)
			}
			continue
		}
		j.Summary = &sum
		if err != nil {
			j.Error = err.Error()
		}
		if ferr := w.Finish(j, e.Clock.Now()); ferr != nil {
			return ferr
		}
		if onJob != nil {
			onJob(j)
		}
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
