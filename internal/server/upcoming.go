package server

import (
	"net/http"
	"sort"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/calendar"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/readiness"
)

// The pre-unlock check (internal/readiness) as the daemon knows it: the
// dashboard's strip and the locked day's ready check read it from the
// state, `aoc status` from GET /api/upcoming. The browser adds only what
// the daemon cannot know (its notification permission, and whether it can
// still reach the daemon at all).

// upcoming is the check for the current event's day whose window is open
// (nil: none). rv is the ready check it shares its cookie and runs facts
// with.
func (s *Server) upcoming(rv readyView) *readiness.Upcoming {
	a := s.App
	now := a.Clock.Now()
	year, day, from, to, ok := readiness.Window(a.Calendar, now)
	if !ok {
		return nil
	}
	at := calendar.Unlock(year, day)
	p := a.Config.Profile
	u := &readiness.Upcoming{Year: year, Day: day, At: at, From: from, To: to, NotifyUnlock: p.NotifyUnlock, Problems: []readiness.Problem{}}
	if managed(p) {
		u.Dir = p.DayDir(day)
	}
	if _, ok, _ := a.Cache().Cached("puzzle", year, day); ok {
		u.Story = true
		return u // nothing left to get in the way
	}
	f := readiness.Facts{Year: year, Day: day, Unlock: at, Now: now, Cookie: rv.Cookie, Runs: rv.Runs, WarmBy: warmBy(at), Dir: u.Dir}
	_, f.HasCode = s.dayCode(year, day)
	if e := s.earlyCode(year, day, now, now.Before(at)); e != nil {
		f.EarlyCode = e.State
	}
	if d, err := a.Config.FetchDelay(); err == nil && d == 0 && s.AutoFetch {
		f.ClockUnmeasured = !a.Cache().ClockMeasured(now)
	}
	f.Watching = s.watching()
	u.Problems = readiness.Problems(f)
	return u
}

// dayCode is the year's contract and whether the day has its code there.
func (s *Server) dayCode(year, day int) (*contract.Contract, bool) { return s.App.DayCode(year, day) }

// watching lists the watchers that run now, any year or day.
func (s *Server) watching() []readiness.Watcher {
	s.watches.mu.Lock()
	defer s.watches.mu.Unlock()
	var out []readiness.Watcher
	for _, w := range s.watches.m {
		if w.Stopped() != "" {
			continue
		}
		st := w.Status()
		out = append(out, readiness.Watcher{Year: st.Year, Day: st.Day, Part: st.Part, Solution: st.Solution})
	}
	sort.Slice(out, func(i, j int) bool { // the newest day first: the one to move
		if out[i].Year != out[j].Year {
			return out[i].Year > out[j].Year
		}
		return out[i].Day > out[j].Day
	})
	return out
}

// handleUpcoming is the check alone, for `aoc status` and `aoc run`
// ({"upcoming": null} outside a window).
func (s *Server) handleUpcoming(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"upcoming": s.upcoming(s.ready()), "now": s.App.Clock.Now().UTC().Truncate(time.Millisecond)})
}
