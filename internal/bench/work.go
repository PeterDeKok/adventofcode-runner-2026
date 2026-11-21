package bench

import (
	"context"
	"errors"
)

// Work runs queued jobs, oldest first, until none is left. Jobs that must
// wait (the benchmark gate failed) go back to the queue and are skipped for
// the rest of this pass. It returns ErrBusy when another worker runs.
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
		sum, err := e.Do(ctx, j)
		if ctx.Err() != nil {
			// Interrupted: back in the queue, as if never started.
			w.Defer(j, "interrupted")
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
