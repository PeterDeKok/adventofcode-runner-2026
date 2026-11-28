package server

import (
	"context"
	"errors"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
)

// PrewarmLead is how long before an unlock the dev VM is booted, so the
// first run of a new day does not wait for one.
const PrewarmLead = 2 * time.Minute

// prewarm boots the dev VM before each unlock of the event: for the solution
// repo and the executor the day's main solution declares. The VM then shuts
// down after app.DevIdle unused, like any other.
// The VM images are built first if they are not ready (the builder does so
// from imageBuildLead before an unlock already).
func (s *Server) prewarm(ctx context.Context, c *cli.Ctx, year int) {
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
		s.buildImages(ctx, c, year, true)
		if err := s.warmFor(ctx, year, d); errors.Is(err, app.ErrNoDevVM) {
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

// warmFor boots the dev VM a day's main solution would run in.
func (s *Server) warmFor(ctx context.Context, year, day int) error {
	return s.App.WarmDev(ctx, year, day)
}

// warmBy is when the daemon's prewarm has booted the dev VM for an unlock,
// give or take the boot: before it, a cold VM is expected (the ready check
// says nothing); after it, a cold one is worth fixing.
func warmBy(unlock time.Time) time.Time { return unlock.Add(-PrewarmLead + 30*time.Second) }
