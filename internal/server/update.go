package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"syscall"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/update"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/version"
)

// updateView is GET /api/update.
type updateView struct {
	Version   string    `json:"version"` // one-line version
	Current   string    `json:"current"` // this process's version
	Release   bool      `json:"release"` // may update itself
	Mode      string    `json:"mode"`    // auto | notify | off
	Latest    string    `json:"latest"`  // latest release seen
	CheckedAt time.Time `json:"checked_at"`
	Available bool      `json:"available"`
	Major     bool      `json:"major"`
	Error     string    `json:"error,omitempty"`
	// Why an available update is not installed automatically now.
	Waiting string `json:"waiting,omitempty"`
	// An update was installed (by any aoc process) that this server does not
	// run yet: it needs a restart.
	Restart   string   `json:"restart,omitempty"`
	CanReExec bool     `json:"can_restart"`
	Windows   []string `json:"windows"`
}

func (s *Server) updater() (*update.Updater, error) {
	u, err := s.App.Updater()
	if err != nil {
		return nil, err
	}
	if s.UpdateExe != "" {
		u.Exe = s.UpdateExe
	}
	return u, nil
}

func (s *Server) updateView() (updateView, error) {
	u, err := s.updater()
	if err != nil {
		return updateView{}, err
	}
	st, err := u.Load()
	if err != nil {
		return updateView{}, err
	}
	v := updateView{
		Version: version.String(), Current: u.Current, Release: u.Release, Mode: string(u.Policy.Mode),
		Latest: st.Latest, CheckedAt: st.CheckedAt, Available: u.Available(st), Major: st.Major, Error: st.Error,
		CanReExec: s.ReExec != nil,
	}
	for _, w := range u.Policy.Windows {
		v.Windows = append(v.Windows, w.String())
	}
	if v.Available {
		if d := u.Decide(st, s.Running() != nil); !d.Install {
			v.Waiting = d.Reason
		}
	}
	if st.AppliedTo != "" && st.AppliedTo != u.Current && st.AppliedAt.After(s.started) {
		v.Restart = st.AppliedTo
	}
	return v, nil
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	v, err := s.updateView()
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	u, err := s.updater()
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	if _, err := u.Check(r.Context(), true); err != nil {
		apiError(w, http.StatusBadGateway, err)
		return
	}
	s.handleUpdate(w, r)
}

// handleUpdateApply installs the latest release on the user's request:
// quiet windows do not apply, a running command does, and a major version
// needs {"major": true} (the dashboard asks first).
func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Major bool `json:"major"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&req)
	u, err := s.updater()
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	st, err := u.Load()
	switch {
	case err != nil:
		apiError(w, http.StatusInternalServerError, err)
		return
	case !u.Available(st):
		apiError(w, http.StatusConflict, update.ErrNoUpdate)
		return
	case st.Major && !req.Major:
		apiError(w, http.StatusConflict, errors.New(st.Latest+" is a new major version; confirm to install it"))
		return
	case s.Running() != nil:
		apiError(w, http.StatusConflict, errors.New("a command is running; cancel it or wait"))
		return
	}
	if _, err := u.Apply(r.Context(), st.Latest); err != nil {
		apiError(w, http.StatusBadGateway, err)
		return
	}
	s.events.publish(`{"kind":"update","day":0}`)
	s.handleUpdate(w, r)
}

// handleRestart re-executes the server with the same arguments and session
// token, so open dashboards reconnect and keep working. Refused while a
// command runs.
func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	if s.ReExec == nil {
		apiError(w, http.StatusNotImplemented, errors.New("restart `aoc serve` by hand"))
		return
	}
	if s.Running() != nil {
		apiError(w, http.StatusConflict, errors.New("a command is running; cancel it or wait"))
		return
	}
	writeJSON(w, map[string]bool{"restarting": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	go func() {
		time.Sleep(200 * time.Millisecond) // let the response go out
		if err := s.ReExec(s.Token); err != nil {
			s.App.Log.Error("restart failed", "err", err)
		}
	}()
}

// ReExec replaces the process with a fresh copy of the (updated) binary,
// passing the session token on so the dashboard stays authorised.
func ReExec(token string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	env := append(os.Environ(), "AOC_SERVE_TOKEN="+token)
	return syscall.Exec(exe, os.Args, env)
}
