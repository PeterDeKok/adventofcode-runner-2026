// Package unlock fetches puzzle data automatically: a few seconds after each
// day unlocks it fetches the story and the personal input (once), proposes the
// story's samples, and re-fetches the story after part 1 is accepted so the
// part 2 story appears. It runs inside the daemon (aoc daemon start, or aoc serve in the foreground).
package unlock

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/clock"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/gateway"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/inputs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/puzzle"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/submissions"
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

	Delay time.Duration // after unlock before fetching (0: DelayFn, else 3s)
	// DelayFn, when Delay is 0, gives the wait at each check (the measured
	// clock skew plus a margin).
	DelayFn  func() time.Duration
	Retry    time.Duration // first retry after a failed fetch, doubling per failure (default 1m)
	MaxRetry time.Duration // cap on the retry delay (default 30m)
	Poll     time.Duration // local re-check interval, no network involved (default 1m)

	// OnChange, if set, is called after new data for a day was stored (also
	// right after its story, before the input).
	OnChange func(day int)

	fails   map[int]int       // consecutive failures per day
	retryAt map[int]time.Time // no request for that day before this time
	paused  bool              // auto-fetch paused on a rejected cookie (logged once)
}

func (w *Watcher) defaults() {

	if w.Retry == 0 {
		w.Retry = time.Minute
	}
	if w.MaxRetry == 0 {
		w.MaxRetry = 30 * time.Minute
	}
	if w.Poll == 0 {
		w.Poll = time.Minute
	}
	if w.fails == nil {
		w.fails, w.retryAt = map[int]int{}, map[int]time.Time{}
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

// delay is the wait after unlock: Delay, else DelayFn, else 3 s.
func (w *Watcher) delay() time.Duration {
	switch {
	case w.Delay > 0:
		return w.Delay
	case w.DelayFn != nil:
		return w.DelayFn()
	}
	return 3 * time.Second
}

// FetchAt is when the watcher fetches a day.
func (w *Watcher) FetchAt(day int) time.Time { return calendar.Unlock(w.Year, day).Add(w.delay()) }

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
		if w.OnChange != nil {
			w.OnChange(day) // the story is readable while the input follows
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

	if _, err := RecordShown(w.Inputs, w.Year, day, page, w.Clock.Now()); err != nil {
		return res, err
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
		if _, err := RecordShown(w.Inputs, w.Year, day, page, w.Clock.Now()); err != nil {
			return res, err
		}
	}
	return res, nil
}

// RecordShown records the answers a puzzle page shows as "Your puzzle answer
// was …" (days solved in the browser, or imported pages) as accepted answers
// of the personal input. It returns how many it recorded; answers already
// recorded are left alone, and a different recorded answer is an error.
func RecordShown(st inputs.Store, year, day int, page gateway.Response, now time.Time) (int, error) {
	shown := puzzle.Parse(page.BodyBytes).Answers
	if len(shown) == 0 {
		return 0, nil
	}
	e, ok, err := st.Personal(year, day)
	if err != nil || !ok {
		return 0, err
	}
	n := 0
	for i, v := range shown {
		part := i + 1
		if part > 2 || v == "" {
			break
		}
		if cur := e.Answers.Part(part); cur != nil && cur.Proven() {
			if cur.Value != v {
				return n, fmt.Errorf("day %d part %d: the puzzle page shows %q but %q is recorded", day, part, v, cur.Value)
			}
			continue
		}
		if err := st.Accept(e, part, v, page.Body, now); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// NeedsPart2 reports whether Sync would fetch the day's page again for its
// part 2 story (needsPart2), from what is stored: no request.
func (w *Watcher) NeedsPart2(day int) (bool, error) {
	w.defaults()
	page, ok, err := w.Gateway.Cached("puzzle", w.Year, day)
	if err != nil || !ok {
		return false, err
	}
	return w.needsPart2(day, page)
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
		if m.FetchedAt.After(at) {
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
//
// A day whose fetch failed is retried with exponential backoff (Retry,
// doubling, capped at MaxRetry). When adventofcode.com rejects the session
// cookie, fetching stops for every day until the cookie changes or a manual
// request succeeds; only local checks continue, every Poll.
func (w *Watcher) Tick(ctx context.Context) time.Time {
	w.defaults()
	now := w.Clock.Now()
	next := now.Add(w.Poll)
	if st, bad := w.Gateway.AuthRejected(); bad {
		if !w.paused {
			w.Log.Error("auto-fetch paused: adventofcode.com rejected the session cookie; run `aoc cookie set`",
				"year", w.Year, "rejected_at", st.RejectedAt)
			w.paused = true
		}
		return next
	}
	if w.paused {
		w.Log.Info("auto-fetch resumed", "year", w.Year)
		w.paused = false
		clear(w.fails)
		clear(w.retryAt)
	}
	for d := 1; d <= w.Calendar.DaysIn(w.Year); d++ {
		due := calendar.Unlock(w.Year, d).Add(w.delay())
		if now.Before(due) {
			if due.Before(next) {
				next = due
			}
			break // later days unlock later still
		}
		if at, ok := w.retryAt[d]; ok && now.Before(at) {
			if at.Before(next) {
				next = at
			}
			continue
		}
		res, err := w.Sync(ctx, d)
		if err != nil {
			if ctx.Err() != nil {
				return next
			}
			switch {
			case errors.Is(err, gateway.ErrAuth):
				w.Log.Error("auto-fetch paused: adventofcode.com rejected the session cookie; run `aoc cookie set`",
					"year", w.Year, "day", d, "err", err)
				w.paused = true
				return w.Clock.Now().Add(w.Poll)
			case errors.Is(err, gateway.ErrNoCookie) || errors.Is(err, gateway.ErrNoContact):
				// Local configuration problem: no request was sent, so keep
				// checking every Poll and pick up the fix promptly.
				w.Log.Error("fetch failed", "year", w.Year, "day", d, "err", err)
				return next
			}
			w.fails[d]++
			delay := w.backoff(w.fails[d])
			w.retryAt[d] = w.Clock.Now().Add(delay)
			w.Log.Warn("fetch failed; will retry", "year", w.Year, "day", d, "in", delay, "failures", w.fails[d], "err", err)
			if w.retryAt[d].Before(next) {
				next = w.retryAt[d]
			}
			continue
		}
		delete(w.fails, d)
		delete(w.retryAt, d)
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

// backoff is the delay after n consecutive failures.
func (w *Watcher) backoff(n int) time.Duration {
	d := w.Retry
	for i := 1; i < n && d < w.MaxRetry; i++ {
		d *= 2
	}
	return min(d, w.MaxRetry)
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
