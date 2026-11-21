// Package unlock fetches puzzle data automatically: a few seconds after each
// day unlocks it fetches the story and the personal input (once), proposes the
// story's samples, and re-fetches the story after part 1 is accepted so the
// part 2 story appears. It runs inside `aoc watch` and, later, `aoc serve`.
package unlock

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/PeterDeKok/adventofcode-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-2026/internal/submissions"
)

// Watcher keeps a year's puzzle data current.
type Watcher struct {
	Year        int
	Calendar    calendar.Calendar
	Clock       clock.Clock
	Gateway     *gateway.Gateway
	Inputs      inputs.Store
	Submissions submissions.Log
	Log         *slog.Logger

	Delay time.Duration // after unlock before fetching (default 5s)
	Retry time.Duration // after a failed fetch (default 1m)
	Poll  time.Duration // local re-check interval, no network involved (default 1m)

	// OnChange, if set, is called after new data for a day was stored.
	OnChange func(day int)
}

func (w *Watcher) defaults() {
	if w.Delay == 0 {
		w.Delay = 5 * time.Second
	}
	if w.Retry == 0 {
		w.Retry = time.Minute
	}
	if w.Poll == 0 {
		w.Poll = time.Minute
	}
	if w.Log == nil {
		w.Log = slog.New(slog.DiscardHandler)
	}
	if w.Clock == nil {
		w.Clock = clock.Real{}
	}
}

// Result says what Sync did.
type Result struct {
	FetchedStory, FetchedInput, RefreshedStory bool
	Samples                                    int
}

func (r Result) changed() bool { return r.FetchedStory || r.FetchedInput || r.RefreshedStory }

// Sync makes sure one unlocked day has its story, personal input and samples,
// and that the part 2 story was fetched after part 1 was accepted. It makes no
// request for data that is already cached.
func (w *Watcher) Sync(ctx context.Context, day int) (Result, error) {
	w.defaults()
	var res Result
	page, ok, err := w.Gateway.Cached("puzzle", w.Year, day)
	if err != nil {
		return res, err
	}
	if !ok {
		if page, err = w.Gateway.Puzzle(ctx, w.Year, day); err != nil {
			return res, err
		}
		res.FetchedStory = true
		n, err := w.suggest(page)
		res.Samples += n
		if err != nil {
			return res, err
		}
	}

	if _, ok, err := w.Inputs.Personal(w.Year, day); err != nil {
		return res, err
	} else if !ok {
		body, raw, err := w.Gateway.Input(ctx, w.Year, day)
		if err != nil {
			return res, err
		}
		if _, err := w.Inputs.Add(w.Year, day, body, inputs.Answers{Kind: inputs.KindInput, Personal: true}); err != nil {
			return res, fmt.Errorf("storing input from %s: %w", raw.Body, err)
		}
		res.FetchedInput = true
	}

	refresh, err := w.needsPart2(day, page)
	if err != nil {
		return res, err
	}
	if refresh {
		if page, err = w.Gateway.RefreshPuzzle(ctx, w.Year, day); err != nil {
			return res, err
		}
		res.RefreshedStory = true
		n, err := w.suggest(page)
		res.Samples += n
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

// needsPart2: part 1 was accepted, the cached page has no part 2 story, and
// the page has not been fetched since the acceptance (so a page that still
// lacks part 2 is not fetched over and over).
func (w *Watcher) needsPart2(day int, page gateway.Response) (bool, error) {
	if puzzle.Parse(page.BodyBytes).Parts() >= 2 {
		return false, nil
	}
	recs, _, err := w.Submissions.Read(w.Year)
	if err != nil {
		return false, err
	}
	at, ok := submissions.AcceptedAt(recs, day, 1)
	if !ok {
		return false, nil
	}
	hist, err := w.Gateway.History("puzzle", w.Year, day)
	if err != nil {
		return false, err
	}
	for _, m := range hist {
		if !m.FetchedAt.Before(at) {
			return false, nil
		}
	}
	return true, nil
}

func (w *Watcher) suggest(page gateway.Response) (int, error) {
	s, err := w.Inputs.Suggest(w.Year, page.Day, puzzle.Parse(page.BodyBytes).Samples(), page.Body, w.Clock.Now())
	return len(s), err
}

// Tick syncs every day whose unlock (plus Delay) has passed and returns when
// it wants to run again.
func (w *Watcher) Tick(ctx context.Context) time.Time {
	w.defaults()
	now := w.Clock.Now()
	next := now.Add(w.Poll)
	for d := 1; d <= w.Calendar.DaysIn(w.Year); d++ {
		due := calendar.Unlock(w.Year, d).Add(w.Delay)
		if now.Before(due) {
			if due.Before(next) {
				next = due
			}
			break // later days unlock later still
		}
		res, err := w.Sync(ctx, d)
		if err != nil {
			if ctx.Err() != nil {
				return next
			}
			lvl := slog.LevelWarn
			if errors.Is(err, gateway.ErrNoCookie) || errors.Is(err, gateway.ErrNoContact) {
				lvl = slog.LevelError
			}
			w.Log.Log(ctx, lvl, "fetch failed; will retry", "year", w.Year, "day", d, "err", err)
			if r := w.Clock.Now().Add(w.Retry); r.Before(next) {
				next = r
			}
			continue
		}
		if res.changed() {
			w.Log.Info("fetched", "year", w.Year, "day", d, "story", res.FetchedStory,
				"input", res.FetchedInput, "part2", res.RefreshedStory, "samples", res.Samples)
			if w.OnChange != nil {
				w.OnChange(d)
			}
		}
	}
	return next
}

// Run ticks until ctx is done.
func (w *Watcher) Run(ctx context.Context) error {
	w.defaults()
	if w.Calendar.DaysIn(w.Year) == 0 {
		return fmt.Errorf("no puzzle days configured for %d", w.Year)
	}
	for {
		next := w.Tick(ctx)
		wait := next.Sub(w.Clock.Now())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-w.Clock.After(wait):
		}
	}
}
