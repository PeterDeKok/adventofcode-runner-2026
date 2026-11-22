package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/app"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/cli"
	"github.com/PeterDeKok/adventofcode-runner-2026/internal/secrets"
)

// The dashboard's Settings view edits the same settings as `aoc setup`,
// minus the CLI-only ones (cli.Field.CLIOnly): nothing the dashboard saves
// changes which code runs or where credentials go. A save that changes the
// profile restarts the daemon in place; the cookie travels through the
// hand-over, so the agent is not asked again.

// draftSecrets is what a settings draft in the daemon sees: the held cookie
// for reading (no second agent approval to move it to another store), the
// configured store for writing.
type draftSecrets struct {
	k   *keeper
	raw secrets.Secrets
}

func (d draftSecrets) Get(name string) (string, error) {
	if v, err := d.k.Get(name); err == nil && v != "" {
		return v, nil
	}
	return d.raw.Get(name)
}
func (d draftSecrets) Has(name string) (bool, error) {
	if ok, _ := d.k.Has(name); ok {
		return true, nil
	}
	return secrets.Has(d.raw, name)
}
func (d draftSecrets) Set(name, v string) error { return d.raw.Set(name, v) }
func (d draftSecrets) Delete(name string) error { return d.raw.Delete(name) }

// draftApp opens a second app on the same settings for a draft: Apply
// changes its profile and secrets, never the running daemon's.
func (s *Server) draftApp() (*app.App, error) {
	a, err := app.Open(app.Options{Getenv: s.App.Getenv, Clock: s.App.Clock, Log: s.App.Log})
	if err != nil {
		return nil, err
	}
	a.Secrets = draftSecrets{k: &s.keeper, raw: app.OpenSecrets(a.Config, a.Getenv)}
	return a, nil
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	a, err := s.draftApp()
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, cli.NewWebDraft(r.Context(), a).View())
}

type settingsRequest struct {
	Values map[string]string `json:"values"`
}

type settingsResponse struct {
	Results    []cli.Result     `json:"results"`
	Error      string           `json:"error,omitempty"`
	Restarting bool             `json:"restarting,omitempty"`
	Settings   cli.SettingsPage `json:"settings"`
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var req settingsRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	// One change at a time, and never under a running command.
	if !s.claim([]string{"settings"}) {
		apiError(w, http.StatusConflict, errors.New("busy: a command is running"))
		return
	}
	defer s.release()

	a, err := s.draftApp()
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	d := cli.NewWebDraft(r.Context(), a)
	if err := d.SetWeb(req.Values); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	res, err := cli.Apply(r.Context(), d)
	resp := settingsResponse{Results: res}
	if err != nil {
		resp.Error = err.Error()
	} else {
		switch {
		case d.P.Secret.Store == secrets.KindNone:
			s.keeper.set(CookieOff, "", "")
		case d.Cookie != "":
			s.keeper.set(CookieUnlocked, d.Cookie, "")
		}
		if d.ProfileChanged() {
			resp.Restarting = s.restartSoon()
			if !resp.Restarting {
				s.App.Config.Profile = d.P // tests, and daemons that cannot restart
			}
		}
	}
	if a, err := s.draftApp(); err == nil {
		resp.Settings = cli.NewWebDraft(r.Context(), a).View()
	}
	writeJSON(w, resp)
	s.events.publish(`{"kind":"change","day":0}`)
}

// restartSoon restarts the daemon in place after the response is out.
func (s *Server) restartSoon() bool {
	if s.ReExec == nil {
		return false
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		if err := s.ReExec(s.Token); err != nil {
			s.App.Log.Error("restart after settings", "err", err)
		}
	}()
	return true
}
