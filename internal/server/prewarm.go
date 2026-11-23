package server

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/vm"
)

// PrewarmLead is how long before an unlock the dev VM is booted, so the
// first run of a new day does not wait for one.
const PrewarmLead = 2 * time.Minute

// prewarm boots the dev VM before each unlock of the event: for the solution
// repo and the executor the day's main solution declares. The VM then shuts
// down after app.DevIdle unused, like any other.
func (s *Server) prewarm(ctx context.Context, year int) {
	a := s.App
	for {
		d, at, ok := a.Calendar.NextUnlock(year, a.Clock.Now())
		if !ok {
			return
		}
		if wait := at.Add(-PrewarmLead).Sub(a.Clock.Now()); wait > 0 {
			select {
			case <-ctx.Done():
				return
			case <-a.Clock.After(wait):
			}
		}
		if err := s.warmFor(ctx, year, d); errors.Is(err, errNoDevVM) {
			// nothing to say
		} else if err != nil {
			a.Log.Info("dev VM not pre-warmed", "day", d, "why", err)
		} else {
			a.Log.Info("dev VM pre-warmed", "day", d)
		}
		// Past this unlock before looking for the next one.
		select {
		case <-ctx.Done():
			return
		case <-a.Clock.After(at.Sub(a.Clock.Now()) + time.Second):
		}
	}
}

// errNoDevVM: runs are native here; nothing to warm.
var errNoDevVM = errors.New("runs are native here")

// warmFor boots the dev VM a day's main solution would run in.
func (s *Server) warmFor(ctx context.Context, year, day int) error {
	a := s.App
	if a.RunMode() != app.RunDev || vm.Platform() != nil {
		return errNoDevVM
	}
	home, _ := os.UserHomeDir()
	c, err := contract.Find(a.Config.RepoFor(year, "", home))
	if err != nil {
		return err
	}
	plan, err := c.Resolve(day, 1, contract.Main, vm.GuestInput)
	if err != nil && plan.Executor == "" {
		return err
	}
	return a.Dev().Warm(ctx, plan.Executor, c.Dir)
}
