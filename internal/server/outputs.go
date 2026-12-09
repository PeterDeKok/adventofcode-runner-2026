package server

import (
	"context"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// outputViews remembers which recordings a dashboard read lately: pruning
// leaves them alone, so a viewer's page offsets stay valid while it is
// open (a viewer asks for pages as it scrolls, which renews it).
type outputViews struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// viewHold is how long a read keeps a recording from being pruned.
const viewHold = 30 * time.Minute

func (v *outputViews) touch(path string, now time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.seen == nil {
		v.seen = map[string]time.Time{}
	}
	v.seen[path] = now
	for p, at := range v.seen {
		if now.Sub(at) > viewHold {
			delete(v.seen, p)
		}
	}
}

func (v *outputViews) busy(path string, now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	at, ok := v.seen[path]
	return ok && now.Sub(at) <= viewHold
}

// pruneEvery is how often the daemon trims old recordings.
const pruneEvery = time.Hour

// OutputBusy reports recordings a dashboard is viewing (runs.PruneOutputs'
// busy), on the wall clock.
func (s *Server) OutputBusy(path string) bool { return s.outputs.busy(path, time.Now()) }

// pruneOutputs trims old recordings in the background (runs.PruneYears):
// soon after the start, then hourly. Wall time throughout: it is about
// files' ages, not the puzzle calendar.
func (s *Server) pruneOutputs(ctx context.Context) {
	t := time.NewTimer(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		res, err := runs.PruneYears(s.App.Runs.Root, runs.PruneKeep, s.OutputBusy, time.Now())
		if err != nil {
			s.App.Log.Info("pruning run output", "err", err)
		}
		if res.Trimmed > 0 {
			s.App.Log.Info("run output pruned", "recordings", res.Trimmed, "freed", runs.HumanBytes(res.Saved), "in_use", res.Busy)
		}
		t.Reset(pruneEvery)
	}
}
