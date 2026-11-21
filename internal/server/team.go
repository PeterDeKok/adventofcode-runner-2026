package server

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/team"
)

// teamSyncer runs stats repo syncs one at a time.
type teamSyncer struct {
	mu      sync.Mutex // held while a sync runs
	running atomic.Bool
	checked atomic.Bool // update check for min_version done
}

type teamResponse struct {
	team.View
	Syncing bool `json:"syncing"`
	// Interval is how often the service syncs (0: only on demand).
	Interval int64 `json:"interval_ns"`
}

func (s *Server) teamView(r *http.Request) teamResponse {
	year := s.year(r)
	d, _ := s.App.Config.TeamSync()
	return teamResponse{View: cli.TeamView(s.App, year), Syncing: s.team.running.Load(), Interval: int64(d)}
}

func (s *Server) handleTeam(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.teamView(r))
}

// handleTeamSync syncs now and returns the new view. A sync already running
// is waited for rather than started twice.
func (s *Server) handleTeamSync(w http.ResponseWriter, r *http.Request) {
	if s.App.Config.Profile.Team.Repo == "" {
		writeJSON(w, s.teamView(r))
		return
	}
	s.SyncTeam(r.Context())
	writeJSON(w, s.teamView(r))
}

// SyncTeam syncs the stats repo once and tells dashboards. Failures are part
// of the view (no access, offline), not errors.
func (s *Server) SyncTeam(ctx context.Context) {
	s.team.mu.Lock()
	defer s.team.mu.Unlock()
	s.team.running.Store(true)
	s.events.publish(`{"kind":"team","day":0}`)
	st, err := s.App.Team().Sync(ctx)
	s.team.running.Store(false)
	if err != nil {
		s.App.Log.Info("team sync", "state", st.State, "err", err)
	}
	s.events.publish(`{"kind":"team","day":0}`)
	if v := cli.TeamView(s.App, s.Year); v.NeedUpdate != "" && s.team.checked.CompareAndSwap(false, true) && s.OnTeamNeedsUpdate != nil {
		s.OnTeamNeedsUpdate()
	}
}

// RunTeamSync syncs at start and then every interval until ctx ends.
func (s *Server) RunTeamSync(ctx context.Context, every time.Duration) {
	for {
		s.SyncTeam(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.App.Clock.After(every):
		}
	}
}
