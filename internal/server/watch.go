package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/contract"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/watch"
)

// Watchers: one per repo and day, kept by the daemon so they survive a
// closed tab and the CLI and the dashboard see the same one.
//
//	POST /api/watch          the dashboard's toggle: {"day", "part",
//	                         "solution", "samples_only", "mode", "on"}; on starts the
//	                         watcher (or takes new settings) and holds it,
//	                         off stops it for everyone
//	POST /api/watch/follow   `aoc run -watch`: start or join, then NDJSON:
//	                         {"created", "status"} first, then watch.Event
//	                         lines; closing the request lets go
//
// A watcher stops when the dashboard turns it off, after 30 minutes without
// saves, or when nothing holds it any more: the dashboard did not turn it
// on and the last attached CLI let go (ctrl-c).
//
// Watch runs and commands take turns: a command that runs code (run, test,
// bench) cancels a watch run in progress (it is not recorded), and a watch
// run waits while such a command runs.

type watchKey struct {
	year, day int
	repo      string
}

type watchers struct {
	mu sync.Mutex
	m  map[watchKey]*watch.Session
	// opts are the sessions' timings (tests shorten them).
	opts watch.Options
	// detached, if set, is told when a follower has let go of its watcher
	// (tests wait on it instead of sleeping). Nil outside tests.
	detached func(*watch.Session)
}

// watchRun is a watch run in progress, which a command can cancel.
type watchRun struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
}

// repoKey resolves a repo to the directory its contract is in, so the
// dashboard and the CLI (which may name a subdirectory) share a watcher.
func repoKey(repo string) string {
	if c, err := contract.Find(repo); err == nil {
		return c.Dir
	}
	if abs, err := filepath.Abs(repo); err == nil {
		return abs
	}
	return repo
}

// watchFor is the running watcher for a repo and day, if any.
func (s *Server) watchFor(year, day int, repo string) *watch.Session {
	s.watches.mu.Lock()
	defer s.watches.mu.Unlock()
	w := s.watches.m[watchKey{year, day, repoKey(repo)}]
	if w == nil || w.Stopped() != "" {
		return nil
	}
	return w
}

// startWatch returns the watcher for the settings' repo and day, with the
// settings applied, starting one if there is none.
func (s *Server) startWatch(set watch.Settings) (*watch.Session, bool, error) {
	if set.Part != 1 && set.Part != 2 {
		return nil, false, errors.New("part must be 1 or 2")
	}
	if err := contract.CheckMode(set.Mode); err != nil {
		return nil, false, err
	}
	if err := s.App.Calendar.Check(set.Year, set.Day); err != nil {
		return nil, false, err
	}
	if set.Solution != "" && set.Solution != contract.Main {
		c, err := contract.Find(set.Repo)
		if err != nil {
			return nil, false, err
		}
		if ok, err := c.HasSolution(set.Day, set.Solution); err != nil || !ok {
			return nil, false, fmt.Errorf("day %d has no solution %q", set.Day, set.Solution)
		}
	}
	key := watchKey{set.Year, set.Day, repoKey(set.Repo)}
	s.watches.mu.Lock()
	defer s.watches.mu.Unlock()
	if w := s.watches.m[key]; w != nil && w.Stopped() == "" {
		w.Update(set)
		return w, false, nil
	}
	ex, err := cli.WatchExecutor(s.App)
	if err != nil {
		return nil, false, err
	}
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	opts := s.watches.opts
	opts.Now = s.App.Clock.Now // the fake clock in rehearsals, like the runs' times
	opts.Turn = s.watchTurn
	home, _ := os.UserHomeDir()
	opts.Baseline = cli.WatchBaseline(s.App, home)
	w, err := watch.Start(ctx, set, cli.WatchCycle(s.App, ex), opts)
	if err != nil {
		return nil, false, err
	}
	if s.watches.m == nil {
		s.watches.m = map[watchKey]*watch.Session{}
	}
	s.watches.m[key] = w
	// Dashboards follow the watcher through events; the registry forgets
	// it once it ended.
	events, _ := w.Subscribe()
	go func() {
		for range events {
			s.events.publish(fmt.Sprintf(`{"kind":"watch","day":%d}`, set.Day))
		}
		s.watches.mu.Lock()
		if s.watches.m[key] == w {
			delete(s.watches.m, key)
		}
		s.watches.mu.Unlock()
		s.events.publish(fmt.Sprintf(`{"kind":"watch","day":%d}`, set.Day))
	}()
	return w, true, nil
}

// watchTurn waits until no command that runs code is running and no
// benchmark job holds the slot (a waiting watch run goes before the next
// job), then registers the watch run so such a command can cancel it.
func (s *Server) watchTurn(ctx context.Context, state func(string)) (context.Context, func(), error) {
	queued := false
	defer func() {
		if queued {
			s.cmdMu.Lock()
			s.slotWaiting--
			s.cmdMu.Unlock()
		}
	}()
	for {
		s.cmdMu.Lock()
		if !s.benchSlot && (s.running == nil || !cli.RunsCode(s.running.Args)) {
			rctx, cancel := context.WithCancelCause(ctx)
			run := &watchRun{cancel: cancel, done: make(chan struct{})}
			if s.watchRuns == nil {
				s.watchRuns = map[*watchRun]struct{}{}
			}
			s.watchRuns[run] = struct{}{}
			s.cmdMu.Unlock()
			return rctx, func() {
				s.cmdMu.Lock()
				delete(s.watchRuns, run)
				s.cmdMu.Unlock()
				cancel(nil)
				close(run.done)
			}, nil
		}
		first := !queued
		if first {
			queued = true
			s.slotWaiting++
		}
		ch := s.slotWaitLocked()
		s.cmdMu.Unlock()
		if first {
			state(watch.StateQueued)
		}
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-ch:
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// preemptWatchRuns cancels the watch runs in progress (a command runs the
// code anyway: the watch run is superseded, runs.ReasonWatcher) and waits
// for them; called with the command slot taken, so no new one starts
// meanwhile.
func (s *Server) preemptWatchRuns() {
	s.cmdMu.Lock()
	var wr []*watchRun
	for r := range s.watchRuns {
		wr = append(wr, r)
		r.cancel(runs.CancelledBy(runs.ReasonWatcher))
	}
	s.cmdMu.Unlock()
	for _, r := range wr {
		<-r.done
	}
}

// watchRequest is the dashboard's toggle and the CLI's follow request.
type watchRequest struct {
	watch.Settings
	On bool `json:"on"`
}

// settings fills in what the request leaves out: the year from the query
// (the dashboard), the repo from the profile.
func (s *Server) watchSettings(r *http.Request, req watchRequest) watch.Settings {
	set := req.Settings
	if set.Year == 0 {
		set.Year = s.year(r)
	}
	if set.Repo == "" {
		home, _ := os.UserHomeDir()
		set.Repo = s.App.Config.RepoFor(set.Year, "", home)
	}
	return set
}

func (s *Server) handleWatch(w http.ResponseWriter, r *http.Request) {
	var req watchRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	set := s.watchSettings(r, req)
	if !req.On {
		if sess := s.watchFor(set.Year, set.Day, set.Repo); sess != nil {
			sess.StopWith("turned off in the dashboard")
			<-sess.Done()
		}
		writeJSON(w, map[string]any{"watch": nil})
		return
	}
	sess, _, err := s.startWatch(set)
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	sess.SetDashboard(true)
	st := sess.Status()
	writeJSON(w, map[string]any{"watch": &st})
}

func (s *Server) handleWatchFollow(w http.ResponseWriter, r *http.Request) {
	var req watchRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	sess, created, err := s.startWatch(s.watchSettings(r, req))
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	events, unsub := sess.Subscribe()
	defer unsub()
	detach := sess.Attach()
	defer func() {
		detach()
		if s.watches.detached != nil {
			s.watches.detached(sess)
		}
	}()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	st := sess.Status()
	enc.Encode(map[string]any{"created": created, "status": &st})
	rc.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if enc.Encode(ev) != nil {
				return
			}
			rc.Flush()
		}
	}
}

// watchView is the day's watcher for the dashboard (nil: none).
func (s *Server) watchView(year, day int, repo string) *watch.Status {
	if sess := s.watchFor(year, day, repo); sess != nil {
		st := sess.Status()
		return &st
	}
	return nil
}
