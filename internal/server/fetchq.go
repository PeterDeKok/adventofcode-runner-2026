package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
)

// On-demand fetching: opening a day that is unlocked but not stored (any
// year; the watcher only covers the current event) queues it here. One
// worker drains the queue through the gateway, which spaces the requests.
// The state is shown on the day and its tile, so "fetching" is only ever
// shown while it is true.

type fetchKey struct{ year, day int }

type fetchState struct {
	State string    `json:"state"`           // queued | fetching | failed
	Error string    `json:"error,omitempty"` // failed: why
	At    time.Time `json:"at"`
}

type fetchQueue struct {
	mu      sync.Mutex
	order   []fetchKey
	states  map[fetchKey]fetchState
	running bool
}

func (q *fetchQueue) get(k fetchKey) (fetchState, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	st, ok := q.states[k]
	return st, ok
}

// enqueue adds a day unless it is queued or being fetched; a failed one is
// retried. It reports whether the worker has to start.
func (q *fetchQueue) enqueue(k fetchKey, now time.Time) (fetchState, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.states == nil {
		q.states = map[fetchKey]fetchState{}
	}
	if st, ok := q.states[k]; ok && st.State != "failed" {
		return st, false
	}
	st := fetchState{State: "queued", At: now}
	q.states[k] = st
	q.order = append(q.order, k)
	start := !q.running
	q.running = true
	return st, start
}

func (q *fetchQueue) next(now time.Time) (fetchKey, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.order) == 0 {
		q.running = false
		return fetchKey{}, false
	}
	k := q.order[0]
	q.order = q.order[1:]
	q.states[k] = fetchState{State: "fetching", At: now}
	return k, true
}

func (q *fetchQueue) done(k fetchKey, err error, now time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if err != nil {
		q.states[k] = fetchState{State: "failed", Error: err.Error(), At: now}
		return
	}
	delete(q.states, k) // stored now: the view shows the story
}

// fetchStatus is the on-demand fetch state of a day ("" when none).
func (s *Server) fetchStatus(year, day int) *fetchState {
	if st, ok := s.fetches.get(fetchKey{year, day}); ok {
		return &st
	}
	return nil
}

func (s *Server) handleFetchDay(w http.ResponseWriter, r *http.Request) {
	a := s.App
	year := s.year(r)
	day, err := strconv.Atoi(r.PathValue("day"))
	if err == nil {
		err = a.Calendar.Check(year, day)
	}
	if err != nil {
		apiError(w, http.StatusNotFound, err)
		return
	}
	if !calendar.Unlocked(year, day, a.Clock.Now()) {
		apiError(w, http.StatusConflict, fmt.Errorf("day %d of %d is not unlocked yet", day, year))
		return
	}
	if why := s.cannotFetch(); why != "" {
		apiError(w, http.StatusConflict, errors.New(why))
		return
	}
	_, story, _ := a.Cache().Cached("puzzle", year, day)
	_, input, _ := a.Inputs.Personal(year, day)
	if story && input {
		writeJSON(w, map[string]any{"state": "stored"})
		return
	}
	// The unlock watcher has the day: it waits for its moment after unlock
	// (never earlier) and fetches once; a second fetch now would ask too
	// early or twice.
	if af := s.autoFetch(year, day, a.Clock.Now(), story, input); af != nil {
		writeJSON(w, map[string]any{"state": "auto", "at": af.At})
		return
	}
	st, start := s.fetches.enqueue(fetchKey{year, day}, a.Clock.Now())
	if start {
		go s.drainFetches()
	}
	s.events.publish(fmt.Sprintf(`{"kind":"change","day":%d}`, day))
	writeJSON(w, st)
}

// queueSync queues a day's sync in the daemon's own time (app.AcceptedHook:
// the part 2 story after an accepted answer). A day queued, being fetched
// or failed already is left as it is: a failure waits for a fetch by hand.
func (s *Server) queueSync(year, day int) {
	if why := s.cannotFetch(); why != "" {
		s.App.Log.Warn("not fetching the part 2 story", "year", year, "day", day, "why", why)
		return
	}
	if _, ok := s.fetches.get(fetchKey{year, day}); ok {
		return
	}
	_, start := s.fetches.enqueue(fetchKey{year, day}, s.App.Clock.Now())
	if start {
		go s.drainFetches()
	}
	s.events.publish(fmt.Sprintf(`{"kind":"change","day":%d}`, day))
}

// part2Missing reports whether part 1 was accepted but its part 2 story
// was never fetched since (a fetch that was cut short, an answer accepted
// in the browser): the day view then queues it.
func (s *Server) part2Missing(year, day int) bool {
	w, err := s.App.Watcher(year)
	if err != nil {
		return false
	}
	ok, _ := w.NeedsPart2(day)
	return ok
}

// cannotFetch says why no request can be sent now ("" when one can).
func (s *Server) cannotFetch() string {
	switch s.ready().Cookie {
	case "locked":
		return "the session cookie is locked: unlock it first"
	case "missing":
		return "no session cookie stored: aoc setup"
	case "off":
		return "the cookie store is none: aoc fetches nothing"
	case "rejected":
		return "adventofcode.com rejected the session cookie: aoc cookie set"
	}
	return ""
}

func (s *Server) drainFetches() {
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		k, ok := s.fetches.next(s.App.Clock.Now())
		if !ok {
			return
		}
		s.events.publish(fmt.Sprintf(`{"kind":"change","day":%d}`, k.day))
		err := func() error {
			w, err := s.App.Watcher(k.year)
			if err != nil {
				return err
			}
			_, err = w.Sync(ctx, k.day)
			return err
		}()
		if err != nil {
			s.App.Log.Warn("on-demand fetch failed", "year", k.year, "day", k.day, "err", err)
		}
		s.fetches.done(k, err, s.App.Clock.Now())
		s.Notify(k.day)
	}
}

func (s *Server) handleGateway(w http.ResponseWriter, r *http.Request) {
	a := s.App
	v := map[string]any{"cookie": s.ready().Cookie}
	if gw, err := a.Gateway(); err != nil {
		v["error"] = err.Error()
	} else {
		v["status"] = gw.Status()
	}
	if st, ok, _ := a.Cache().AuthRejection(); ok {
		v["auth_rejected_at"] = st.RejectedAt
	}
	s.fetches.mu.Lock()
	queued := len(s.fetches.order)
	s.fetches.mu.Unlock()
	v["fetch_queue"] = queued
	writeJSON(w, v)
}
